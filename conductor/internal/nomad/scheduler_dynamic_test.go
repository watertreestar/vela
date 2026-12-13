package nomad

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	nomadapi "github.com/hashicorp/nomad/api"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
)

type mutableAuthProvider struct {
	mu      sync.RWMutex
	enabled bool
	token   string
}

func (p *mutableAuthProvider) AuthEnabled() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.enabled
}

func (p *mutableAuthProvider) AuthRunnerToken() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.token
}

func (p *mutableAuthProvider) Set(enabled bool, token string) {
	p.mu.Lock()
	p.enabled = enabled
	p.token = token
	p.mu.Unlock()
}

type fakeNomadServer struct {
	mu               sync.Mutex
	vars             map[string]map[string]string
	createdVars      []string
	deletedVars      []string
	deregisteredJobs []string
	registeredJobs   []*nomadapi.Job
	registerRawBody  []string
	failRegister     bool
	failDeleteStatus int
	server           *httptest.Server
}

func newFakeNomadServer(t *testing.T) *fakeNomadServer {
	t.Helper()
	fake := &fakeNomadServer{
		vars: map[string]map[string]string{},
	}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/var/") && r.Method == http.MethodPut:
			varPath := strings.TrimPrefix(r.URL.Path, "/v1/var/")
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Path  string            `json:"Path"`
				Items map[string]string `json:"Items"`
			}
			_ = json.Unmarshal(body, &payload)
			fake.mu.Lock()
			fake.createdVars = append(fake.createdVars, varPath)
			items := map[string]string{}
			for k, v := range payload.Items {
				items[k] = v
			}
			fake.vars[varPath] = items
			fake.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Path":  varPath,
				"Items": items,
			})
		case strings.HasPrefix(r.URL.Path, "/v1/var/") && r.Method == http.MethodDelete:
			varPath := strings.TrimPrefix(r.URL.Path, "/v1/var/")
			fake.mu.Lock()
			fake.deletedVars = append(fake.deletedVars, varPath)
			failStatus := fake.failDeleteStatus
			_, existed := fake.vars[varPath]
			if failStatus == 0 && existed {
				delete(fake.vars, varPath)
			}
			fake.mu.Unlock()
			if failStatus != 0 {
				w.WriteHeader(failStatus)
				_, _ = w.Write([]byte("delete error"))
				return
			}
			if !existed {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("variable not found"))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/v1/jobs" && (r.Method == http.MethodPost || r.Method == http.MethodPut):
			body, _ := io.ReadAll(r.Body)
			fake.mu.Lock()
			fail := fake.failRegister
			fake.mu.Unlock()
			if fail {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("register failed"))
				return
			}
			var payload struct {
				Job *nomadapi.Job `json:"Job"`
			}
			_ = json.Unmarshal(body, &payload)
			fake.mu.Lock()
			fake.registeredJobs = append(fake.registeredJobs, payload.Job)
			fake.registerRawBody = append(fake.registerRawBody, string(body))
			fake.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"EvalID": "eval-1"})
		case strings.HasPrefix(r.URL.Path, "/v1/job/") && r.Method == http.MethodDelete:
			jobID := strings.TrimPrefix(r.URL.Path, "/v1/job/")
			fake.mu.Lock()
			fake.deregisteredJobs = append(fake.deregisteredJobs, jobID)
			fake.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"EvalID": "eval-stop"})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("unexpected route: " + r.Method + " " + r.URL.Path))
		}
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func TestNewSchedulerWithDepsValidatesLiveAuthProvider(t *testing.T) {
	auth := &mutableAuthProvider{enabled: true, token: ""}
	_, err := NewSchedulerWithDeps(config.Config{
		DryRun:                 false,
		AuthEnabled:            false,
		RunnerExecutionHMACKey: "hmac-key",
		RunnerAuthTokenFile:    "vela-runner-auth",
	}, SchedulerDeps{AuthProvider: auth})
	if err == nil || !strings.Contains(err.Error(), "AUTH_RUNNER_TOKEN") {
		t.Fatalf("expected missing AUTH_RUNNER_TOKEN error when AuthProvider enables auth, got %v", err)
	}
}

func TestNomadSchedulerDynamicSecretsAndAuthHotReload(t *testing.T) {
	nomadSrv := newFakeNomadServer(t)
	t.Setenv("PACKAGING_SECRET_DB_PASSWORD", "env-secret-1")

	allowedDir := t.TempDir()
	secretFile := filepath.Join(allowedDir, "secrets.json")
	if err := os.WriteFile(secretFile, []byte(`{"db/password":"file-secret-2"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	secretMgr, err := secret.NewManager(config.Config{
		SecretBackend:        "env",
		SecretEnvPrefix:      "PACKAGING_SECRET_",
		SecretAllowedFileDir: allowedDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	authProvider := &mutableAuthProvider{enabled: false, token: "live-runner-token"}

	schedIface, err := NewSchedulerWithDeps(config.Config{
		NomadAddr:              nomadSrv.server.URL,
		APIBaseURL:             "http://packaging-api:8080",
		RunnerImage:            "packaging-runner:test",
		RunnerCommand:          "bun /app/package-runner.ts",
		RunnerAuthTokenFile:    "vela-runner-auth",
		RunnerExecutionHMACKey: "hmac-key",
		AuthEnabled:            false,
	}, SchedulerDeps{
		SecretResolver: secretMgr,
		AuthProvider:   authProvider,
	})
	if err != nil {
		t.Fatal(err)
	}
	sched := schedIface.(NomadScheduler)

	product := domain.Product{ID: "lsap", Name: "LSAP"}

	// Case 1: authEnabled=false, NO build secrets -> no Variable, no templates, no workload identity.
	plainBuild := domain.Build{ID: "b-plain", ProductID: "lsap", Target: "linux", Attempt: 1}
	jobID1, _, err := sched.Submit(plainBuild, product, "")
	if err != nil {
		t.Fatalf("plain submit failed: %v", err)
	}
	if len(nomadSrv.createdVars) != 0 {
		t.Fatalf("expected no Nomad variable when auth=false and no build secrets, got %#v", nomadSrv.createdVars)
	}
	task1 := nomadSrv.registeredJobs[0].TaskGroups[0].Tasks[0]
	if len(task1.Templates) != 0 || len(task1.Identities) != 0 {
		t.Fatalf("expected no templates or identities for plain build, got templates=%#v identities=%#v", task1.Templates, task1.Identities)
	}
	if _, ok := task1.Env["PACKAGING_BUILD_SECRETS_FILE"]; ok {
		t.Fatalf("did not expect PACKAGING_BUILD_SECRETS_FILE without secrets: %#v", task1.Env)
	}

	// Case 2: authEnabled=false, WITH build secrets -> creates Variable with ONLY build_secrets_json + template + identity; zero plaintext in job.
	secretBuild := domain.Build{
		ID:        "b-sec-noauth",
		ProductID: "lsap",
		Target:    "linux",
		Attempt:   1,
		FinalConfig: map[string]any{
			"db": map[string]any{"password": "secret:db/password"},
		},
	}
	jobID2, _, err := sched.Submit(secretBuild, product, "")
	if err != nil {
		t.Fatalf("secret submit (auth=false) failed: %v", err)
	}
	varPath2 := runnerVariablePath(jobID2)
	items2 := nomadSrv.vars[varPath2]
	if items2 == nil {
		t.Fatalf("expected Nomad variable at %s", varPath2)
	}
	if _, hasBearer := items2["runner_bearer"]; hasBearer {
		t.Fatalf("did not expect runner_bearer when auth=false: %#v", items2)
	}
	if _, hasCap := items2["execution_capability"]; hasCap {
		t.Fatalf("did not expect execution_capability when auth=false: %#v", items2)
	}
	var decoded2 map[string]string
	if err := json.Unmarshal([]byte(items2["build_secrets_json"]), &decoded2); err != nil {
		t.Fatalf("invalid build_secrets_json: %v (%q)", err, items2["build_secrets_json"])
	}
	if decoded2["PACKAGING_SECRET_DB_PASSWORD"] != "env-secret-1" {
		t.Fatalf("unexpected build_secrets_json payload: %#v", decoded2)
	}
	if strings.Contains(nomadSrv.registerRawBody[1], "env-secret-1") {
		t.Fatal("plaintext secret leaked into Nomad job registration body")
	}
	task2 := nomadSrv.registeredJobs[1].TaskGroups[0].Tasks[0]
	if task2.Env["PACKAGING_BUILD_SECRETS_FILE"] != defaultBuildSecretsFile {
		t.Fatalf("expected PACKAGING_BUILD_SECRETS_FILE, got %#v", task2.Env)
	}
	if len(task2.Templates) != 1 || *task2.Templates[0].DestPath != "secrets/"+defaultBuildSecretsFile || *task2.Templates[0].Perms != "0400" {
		t.Fatalf("unexpected templates for auth=false secret build: %#v", task2.Templates)
	}
	if len(task2.Identities) != 1 {
		t.Fatalf("expected workload identity for auth=false secret build: %#v", task2.Identities)
	}

	// Case 3: Hot-swap secretManager to file backend + custom prefix AND enable auth dynamically via authProvider!
	if err := secretMgr.ApplySettings(domain.SecretBackendSettings{
		Backend:    "file",
		SecretFile: secretFile,
		EnvPrefix:  "LIVE_SECRET_",
	}); err != nil {
		t.Fatal(err)
	}
	authProvider.Set(true, "rotated-runner-token")

	secretAuthBuild := domain.Build{
		ID:        "b-sec-auth",
		ProductID: "lsap",
		Target:    "windows",
		Attempt:   1,
		FinalConfig: map[string]any{
			"db": map[string]any{"password": "secret:db/password"},
		},
	}
	jobID3, _, err := sched.Submit(secretAuthBuild, product, "cap-token-3")
	if err != nil {
		t.Fatalf("secret+auth submit failed: %v", err)
	}
	varPath3 := runnerVariablePath(jobID3)
	items3 := nomadSrv.vars[varPath3]
	if items3["runner_bearer"] != "rotated-runner-token" || items3["execution_capability"] != "cap-token-3" {
		t.Fatalf("expected auth items in Nomad variable after live auth enable, got %#v", items3)
	}
	var decoded3 map[string]string
	if err := json.Unmarshal([]byte(items3["build_secrets_json"]), &decoded3); err != nil {
		t.Fatalf("invalid build_secrets_json: %v", err)
	}
	if decoded3["LIVE_SECRET_DB_PASSWORD"] != "file-secret-2" {
		t.Fatalf("expected hot-swapped file secret and prefix, got %#v", decoded3)
	}
	if strings.Contains(nomadSrv.registerRawBody[2], "file-secret-2") || strings.Contains(nomadSrv.registerRawBody[2], "rotated-runner-token") {
		t.Fatal("secret or runner token leaked into Nomad job registration body")
	}
	task3 := nomadSrv.registeredJobs[2].TaskGroups[0].Tasks[0]
	if task3.Env["SECRET_ENV_PREFIX"] != "LIVE_SECRET_" || task3.Env["RUNNER_AUTH_REQUIRED"] != "true" || task3.Env["PACKAGING_BUILD_SECRETS_FILE"] != defaultBuildSecretsFile {
		t.Fatalf("unexpected live env on task3: %#v", task3.Env)
	}
	if len(task3.Templates) != 3 {
		t.Fatalf("expected 3 templates (auth token, capability, build secrets), got %#v", task3.Templates)
	}
	for _, tmpl := range task3.Templates {
		if tmpl.Perms != nil {
			t.Fatalf("Windows template must omit Perms, got %#v", tmpl)
		}
	}

	// Case 4: Disable auth again and verify Stop & CleanupJobVariable STILL delete variables unconditionally and ignore 404!
	authProvider.Set(false, "rotated-runner-token")
	if err := sched.CleanupJobVariable(jobID2); err != nil {
		t.Fatalf("CleanupJobVariable(jobID2) failed: %v", err)
	}
	if _, stillExists := nomadSrv.vars[varPath2]; stillExists {
		t.Fatalf("expected variable %s to be deleted even when authEnabled=false", varPath2)
	}
	// Repeating cleanup on already-deleted variable returns 404 from Nomad -> ignored cleanly.
	if err := sched.CleanupJobVariable(jobID2); err != nil {
		t.Fatalf("expected 404 on repeated CleanupJobVariable to be ignored, got %v", err)
	}
	// Stop deletes variable unconditionally even when authEnabled=false.
	if err := sched.Stop(jobID3); err != nil {
		t.Fatalf("Stop(jobID3) failed: %v", err)
	}
	if _, stillExists := nomadSrv.vars[varPath3]; stillExists {
		t.Fatalf("expected Stop to delete variable %s even when authEnabled=false", varPath3)
	}
	// Stop on job without a variable (404 on delete) succeeds cleanly.
	if err := sched.Stop(jobID1); err != nil {
		t.Fatalf("expected Stop on job without variable to ignore 404, got %v", err)
	}

	// Case 5: Non-404 error from Nomad delete is returned by CleanupJobVariable.
	nomadSrv.mu.Lock()
	nomadSrv.failDeleteStatus = http.StatusInternalServerError
	nomadSrv.mu.Unlock()
	if err := sched.CleanupJobVariable(jobID3); err == nil {
		t.Fatal("expected HTTP 500 from variable delete to propagate error")
	}

	// Case 6: Submit cleans up created Variable if Jobs().Register fails.
	nomadSrv.mu.Lock()
	nomadSrv.failDeleteStatus = 0
	nomadSrv.failRegister = true
	nomadSrv.mu.Unlock()
	failBuild := domain.Build{
		ID:        "b-register-fail",
		ProductID: "lsap",
		Target:    "linux",
		Attempt:   1,
		FinalConfig: map[string]any{
			"db": map[string]any{"password": "secret:db/password"},
		},
	}
	if _, _, err := sched.Submit(failBuild, product, ""); err == nil {
		t.Fatal("expected Submit error when Jobs().Register fails")
	}
	if _, leaked := nomadSrv.vars[runnerVariablePath(jobID(failBuild))]; leaked {
		t.Fatal("expected created variable to be cleaned up when Jobs().Register fails")
	}
}

func TestDryRunSchedulerCleanupJobVariableReturnsNil(t *testing.T) {
	sched, err := NewScheduler(config.Config{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := sched.CleanupJobVariable("pkg-lsap-1-a1"); err != nil {
		t.Fatalf("expected DryRunScheduler.CleanupJobVariable to return nil, got %v", err)
	}
}
