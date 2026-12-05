package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

// Real adapter HTTP boundaries, without real GitLab or repository credentials.
type componentExecutionFixture struct {
	mu                sync.Mutex
	objects           map[string][]byte
	marker            string
	triggerCount      int
	unknownSubmission bool
	cancelFails       bool
	jobCommit         string
	afterSubmit       func()
}

const componentFixtureCommit = "0123456789abcdef0123456789abcdef01234567"

func (f *componentExecutionFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case strings.HasPrefix(r.URL.Path, "/service/rest/v1/repositories/"):
		fmt.Fprint(w, `{"name":"components","format":"raw","type":"hosted","online":true,"storage":{"writePolicy":"ALLOW_ONCE"}}`)
	case strings.HasPrefix(r.URL.Path, "/repository/components/"):
		payload, ok := f.objects[strings.TrimPrefix(r.URL.Path, "/repository/components/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write(payload)
	case r.URL.Path == "/api/v4/projects/42":
		fmt.Fprint(w, `{"id":42,"name":"components","path":"components","path_with_namespace":"platform/components"}`)
	case strings.HasPrefix(r.URL.Path, "/api/v4/projects/42/repository/commits/"):
		fmt.Fprintf(w, `{"id":%q}`, componentFixtureCommit)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v4/projects/42/pipeline":
		var input struct {
			Variables []struct{ Key, Value string } `json:"variables"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		for _, variable := range input.Variables {
			if variable.Key == "VELA_COMPONENT_REQUEST_ID" {
				f.marker = variable.Value
			}
		}
		f.triggerCount++
		if f.afterSubmit != nil {
			f.afterSubmit()
		}
		if f.unknownSubmission {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		f.pipeline(w)
	case r.URL.Path == "/api/v4/projects/42/pipelines/101/variables":
		fmt.Fprintf(w, `[{"key":"VELA_COMPONENT_REQUEST_ID","value":%q}]`, f.marker)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v4/projects/42/pipelines/101/cancel":
		if f.cancelFails {
			w.WriteHeader(500)
			return
		}
		f.pipeline(w)
	case r.URL.Path == "/api/v4/projects/42/pipelines/101":
		f.pipeline(w)
	case r.URL.Path == "/api/v4/projects/42/pipelines":
		fmt.Fprint(w, "[")
		f.pipeline(w)
		fmt.Fprint(w, "]")
	case r.URL.Path == "/api/v4/projects/42/jobs/201":
		commit := f.jobCommit
		if commit == "" {
			commit = componentFixtureCommit
		}
		fmt.Fprintf(w, `{"id":201,"status":"success","pipeline":{"id":101,"project_id":42},"commit":{"id":%q}}`, commit)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
func (f *componentExecutionFixture) pipeline(w http.ResponseWriter) {
	fmt.Fprintf(w, `{"id":101,"project_id":42,"sha":%q,"ref":"main","status":"success"}`, componentFixtureCommit)
}

func newComponentExecutionFixture(t *testing.T) (Server, *artifact.Manager, *componentExecutionFixture, config.Config) {
	t.Helper()
	fixture := &componentExecutionFixture{objects: map[string][]byte{}}
	upstream := httptest.NewServer(http.HandlerFunc(fixture.serve))
	t.Cleanup(upstream.Close)
	cfg := config.Config{DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: upstream.URL, GitLabPackageToken: "fixture-token", GitLabProviderID: "corp", GitLabPackageAllowedProjects: []string{"42"}}
	manager, err := artifact.NewManager(cfg, func(string) (string, error) { return "fixture-secret", nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.CommitInputStorageSettings(domain.ArtifactStorageSettings{Backend: "astrum", Endpoint: upstream.URL, Repository: "components", AuthMode: "basic", Username: "reader", SecretRef: "secret:input", AllowedPrefix: "trusted"}, nil); err != nil {
		t.Fatal(err)
	}
	st, _ := newTestServerStore(t)
	now := time.Now().UTC()
	if err := st.CreateSecretReference(domain.SecretReference{ID: "input", Name: "Component input", SecretRef: "secret:input", Status: "enabled", CreatedAt: now, UpdatedAt: now, LastCheckAt: &now, LastSuccessAt: &now}); err != nil {
		t.Fatal(err)
	}
	auth := testAuthConfig()
	auth.QAToken = "qa-token"
	server := NewServerWithOptions(st, &fakeScheduler{}, manager, ServerOptions{Auth: auth, RunnerExecutionHMACKey: "test-runner-execution-key", GitLabAutomationRules: []GitLabAutomationRule{{ProviderID: "corp", Project: "42", Refs: []string{"main"}, AllowTrigger: true, ComponentIDs: []string{"ui", "api"}, Platforms: []string{"linux"}, VariableKeys: []string{"MODE"}}}})
	return server, manager, fixture, cfg
}
func createFixtureComponentRequest(t *testing.T, server Server, version string) domain.ComponentBuildRequest {
	t.Helper()
	response := doRequestWithHeaders(t, server.Routes(), "POST", "/api/component-build-requests", fmt.Sprintf(`{"providerId":"corp","project":"42","ref":"main","expected":[{"componentId":"ui","version":%q,"platform":"linux"},{"componentId":"api","version":%q,"platform":"linux"}]}`, version, version), map[string]string{"Authorization": "Bearer operator-token", "Idempotency-Key": "components-" + version})
	assertStatus(t, response, 202)
	var request domain.ComponentBuildRequest
	decodeJSON(t, response, &request)
	return request
}
func fixtureComponentOutputs(request domain.ComponentBuildRequest) domain.ComponentOutputManifest {
	manifest := domain.ComponentOutputManifest{SchemaVersion: domain.ComponentOutputManifestV1, RequestID: request.ID, GitLab: domain.GitLabOutputClaim{ProjectID: 42, Commit: componentFixtureCommit, PipelineID: 101, JobID: 201}}
	for _, expected := range request.Expected {
		bytes := []byte(expected.ComponentID + "-bytes")
		digest := sha256.Sum256(bytes)
		manifest.Outputs = append(manifest.Outputs, domain.ComponentOutput{ComponentID: expected.ComponentID, Version: expected.Version, Platform: expected.Platform, ObjectKey: request.OutputPrefix + "101/" + expected.ComponentID + ".tar", SHA256: hex.EncodeToString(digest[:]), Size: int64(len(bytes))})
	}
	return manifest
}
func (f *componentExecutionFixture) publish(request domain.ComponentBuildRequest, manifest domain.ComponentOutputManifest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, output := range manifest.Outputs {
		f.objects[output.ObjectKey] = []byte(output.ComponentID + "-bytes")
	}
	payload, _ := json.Marshal(manifest)
	f.objects[request.OutputPrefix+"101/outputs.json"] = payload
}
func reconcileFixtureComponent(t *testing.T, server Server) {
	t.Helper()
	if err := server.ReconcileComponentBuildRequests(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestComponentPullAdoptsCompleteSetAndSurvivesDefaultSwitch(t *testing.T) {
	server, manager, fixture, cfg := newComponentExecutionFixture(t)
	request := createFixtureComponentRequest(t, server, "1.0.0")
	reconcileFixtureComponent(t, server)
	reconcileFixtureComponent(t, server) // Pipeline success without a manifest is not ready.
	waiting, _ := server.store.ReadComponentBuildRequest(request.ID)
	if waiting.Status != "awaiting_outputs" {
		t.Fatalf("status=%s", waiting.Status)
	}
	manifest := fixtureComponentOutputs(request)
	fixture.publish(request, manifest)
	fixture.mu.Lock()
	delete(fixture.objects, manifest.Outputs[1].ObjectKey)
	fixture.mu.Unlock()
	reconcileFixtureComponent(t, server)
	rows, _ := server.store.ListComponentVersions()
	if len(rows) != 0 {
		t.Fatal("partial expected output set was published")
	}
	fixture.publish(request, manifest)
	// Restart with recovered provider inventory and no active input default.
	restored, err := artifact.NewManager(cfg, func(string) (string, error) { return "fixture-secret", nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.RestoreStorageProviders(manager.StorageProviders()); err != nil {
		t.Fatal(err)
	}
	server.artifacts = restored
	reconcileFixtureComponent(t, server)
	completed, _ := server.store.ReadComponentBuildRequest(request.ID)
	rows, _ = server.store.ListComponentVersions()
	if completed.Status != "succeeded" || len(rows) != 2 {
		t.Fatalf("completion=%s rows=%d", completed.Status, len(rows))
	}
	response := doRequestWithHeaders(t, server.Routes(), "GET", "/api/component-versions/"+rows[0].ID+"/download", "", bearer("qa-token"))
	assertStatus(t, response, 200)
	if response.Body.String() != rows[0].Output.ComponentID+"-bytes" || response.Header().Get("X-Artifact-Sha256") != rows[0].Output.SHA256 {
		t.Fatal("fixed verified download changed")
	}
	response = doRequestWithHeaders(t, server.Routes(), "GET", "/api/component-versions/"+rows[0].ID+"/download", "", bearer("viewer-token"))
	assertStatus(t, response, http.StatusForbidden)
	response = doRequest(t, server.Routes(), "GET", "/api/component-versions/"+rows[0].ID+"/download", "")
	assertStatus(t, response, 401)
}

func TestComponentPullRejectsWrongSourceDigestAndVersionConflict(t *testing.T) {
	for _, scenario := range []string{"commit", "digest", "size", "incomplete", "conflict"} {
		t.Run(scenario, func(t *testing.T) {
			server, _, fixture, _ := newComponentExecutionFixture(t)
			if scenario == "conflict" {
				old := createFixtureComponentRequest(t, server, "1.0.0")
				reconcileFixtureComponent(t, server)
				fixture.publish(old, fixtureComponentOutputs(old))
				reconcileFixtureComponent(t, server)
			}
			var request domain.ComponentBuildRequest
			if scenario == "conflict" {
				// Same versions in a new execution must not replace old provenance.
				response := doRequestWithHeaders(t, server.Routes(), "POST", "/api/component-build-requests", `{"providerId":"corp","project":"42","ref":"main","expected":[{"componentId":"ui","version":"1.0.0","platform":"linux"},{"componentId":"api","version":"1.0.0","platform":"linux"}]}`, bearer("operator-token"))
				assertStatus(t, response, 202)
				decodeJSON(t, response, &request)
			} else {
				request = createFixtureComponentRequest(t, server, "2.0.0")
			}
			reconcileFixtureComponent(t, server)
			manifest := fixtureComponentOutputs(request)
			code := "COMPONENT_SOURCE_MISMATCH"
			switch scenario {
			case "commit":
				fixture.mu.Lock()
				fixture.jobCommit = strings.Repeat("f", 40)
				fixture.mu.Unlock()
			case "digest":
				manifest.Outputs[0].SHA256 = strings.Repeat("0", 64)
				code = "COMPONENT_OUTPUT_INTEGRITY_MISMATCH"
			case "size":
				manifest.Outputs[0].Size++
				code = "COMPONENT_OUTPUT_INTEGRITY_MISMATCH"
			case "incomplete":
				manifest.Outputs = manifest.Outputs[:1]
				code = "COMPONENT_MANIFEST_INVALID"
			case "conflict":
				code = "COMPONENT_VERSION_CONFLICT"
			}
			fixture.publish(request, manifest)
			reconcileFixtureComponent(t, server)
			result, _ := server.store.ReadComponentBuildRequest(request.ID)
			if result.Status != "failed" || result.ErrorCode != code {
				t.Fatalf("result=%+v want %s", result, code)
			}
			rows, _ := server.store.ListComponentVersions()
			expected := 0
			if scenario == "conflict" {
				expected = 2
			}
			if len(rows) != expected {
				t.Fatal("failed request published component rows")
			}
		})
	}
}

func TestComponentUnknownSubmissionNeverRetriggersAndCancelWins(t *testing.T) {
	server, _, fixture, _ := newComponentExecutionFixture(t)
	fixture.unknownSubmission = true
	request := createFixtureComponentRequest(t, server, "1.0.0")
	reconcileFixtureComponent(t, server)
	unknown, _ := server.store.ReadComponentBuildRequest(request.ID)
	if unknown.Status != "submission_unknown" {
		t.Fatal(unknown.Status)
	}
	reconcileFixtureComponent(t, server) // Adopt exact request marker, never POST again.
	fixture.mu.Lock()
	count := fixture.triggerCount
	fixture.cancelFails = true
	fixture.mu.Unlock()
	if count != 1 {
		t.Fatalf("pipeline submitted %d times", count)
	}
	response := doRequestWithHeaders(t, server.Routes(), "POST", "/api/component-build-requests/"+request.ID+"/cancel", "", bearer("operator-token"))
	assertStatus(t, response, 200)
	fixture.publish(request, fixtureComponentOutputs(request))
	reconcileFixtureComponent(t, server)
	canceled, _ := server.store.ReadComponentBuildRequest(request.ID)
	rows, _ := server.store.ListComponentVersions()
	if canceled.Status != "canceled" || canceled.CancellationError == "" || len(rows) != 0 {
		t.Fatalf("cancellation lost: %+v rows=%d", canceled, len(rows))
	}
}

func TestComponentCancelDuringSubmissionReportsExternalFailure(t *testing.T) {
	server, _, fixture, _ := newComponentExecutionFixture(t)
	request := createFixtureComponentRequest(t, server, "1.0.0")
	fixture.cancelFails = true
	fixture.afterSubmit = func() {
		response := doRequestWithHeaders(t, server.Routes(), "POST", "/api/component-build-requests/"+request.ID+"/cancel", "", bearer("operator-token"))
		assertStatus(t, response, 200)
	}
	_ = server.ReconcileComponentBuildRequests(context.Background()) // Stale binding must lose to cancellation.
	result, _ := server.store.ReadComponentBuildRequest(request.ID)
	if result.Status != "canceled" || !strings.Contains(result.CancellationError, "101") {
		t.Fatalf("late cancellation failure missing: %+v", result)
	}
	fixture.publish(request, fixtureComponentOutputs(request))
	reconcileFixtureComponent(t, server)
	rows, _ := server.store.ListComponentVersions()
	if len(rows) != 0 {
		t.Fatal("late output resurrected a canceled request")
	}
}
