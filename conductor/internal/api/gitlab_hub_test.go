package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	storepkg "vela/conductor/internal/store"
)

type hubHTTPFixture struct {
	status        atomic.Value
	triggerCalls  atomic.Int32
	seenVariables atomic.Value
}

func newHubHTTPFixture(t *testing.T) (*hubHTTPFixture, *artifact.Store) {
	t.Helper()
	f := &hubHTTPFixture{}
	f.status.Store("running")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "fixture-token" {
			t.Error("missing provider token")
		}
		switch r.URL.Path {
		case "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"name":"Project","path_with_namespace":"org/project"}`))
		case "/api/v4/projects/42/repository/branches":
			_, _ = w.Write([]byte(`[{"name":"main","commit":{"id":"abc"}}]`))
		case "/api/v4/projects/42/repository/tags":
			_, _ = w.Write([]byte(`[]`))
		case "/api/v4/projects/42/pipeline":
			f.triggerCalls.Add(1)
			var body struct {
				Ref       string `json:"ref"`
				Variables []struct {
					Key   string `json:"key"`
					Value string `json:"value"`
				} `json:"variables"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			values := map[string]string{}
			for _, item := range body.Variables {
				values[item.Key] = item.Value
			}
			f.seenVariables.Store(values)
			_, _ = w.Write([]byte(`{"id":7,"project_id":42,"sha":"abc","ref":"` + body.Ref + `","status":"running","source":"api","created_at":"2026-12-05T00:00:00Z","updated_at":"2026-12-05T00:00:00Z"}`))
		case "/api/v4/projects/42/pipelines/7":
			_, _ = w.Write([]byte(`{"id":7,"project_id":42,"sha":"abc","ref":"main","status":"` + f.status.Load().(string) + `","source":"api","created_at":"2026-12-05T00:00:00Z","updated_at":"2026-12-05T00:00:01Z"}`))
		case "/api/v4/projects/42/pipelines/7/jobs":
			_, _ = w.Write([]byte(`[{"id":8,"pipeline":{"id":7},"name":"test","stage":"test","status":"failed","commit":{"id":"abc"}}]`))
		case "/api/v4/projects/42/pipelines/7/cancel":
			_, _ = w.Write([]byte(`{"id":7,"project_id":42,"sha":"abc","ref":"main","status":"canceled","updated_at":"2026-12-05T00:00:02Z"}`))
		case "/api/v4/projects/42/pipelines/7/retry":
			_, _ = w.Write([]byte(`{"id":7,"project_id":42,"sha":"abc","ref":"main","status":"pending","updated_at":"2026-12-05T00:00:03Z"}`))
		case "/api/v4/projects/42/jobs/8":
			_, _ = w.Write([]byte(`{"id":8,"pipeline":{"id":7}}`))
		case "/api/v4/projects/42/jobs/8/trace":
			_, _ = w.Write([]byte("first\nlast\n"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(server.Close)
	provider, err := artifact.NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: server.URL, GitLabProviderID: "corp", GitLabPackageAllowedProjects: []string{"42"}, GitLabPackageToken: "fixture-token"})
	if err != nil {
		t.Fatal(err)
	}
	return f, provider
}
func hubTestOptions() ServerOptions {
	return ServerOptions{Auth: AuthConfig{Enabled: true, AdminToken: "admin-token", OperatorToken: "operator-token", QAToken: "qa-token", ProductToken: "product-token", ViewerToken: "viewer-token"}, GitLabWebhookSecret: "fixture-webhook", GitLabAutomationRules: []GitLabAutomationRule{{ProviderID: "corp", Project: "42", Refs: []string{"main", "release/*"}, AllowTrigger: true, VariableKeys: []string{"MODE"}}}}
}
func createHubHTTPProject(t *testing.T, handler http.Handler) domain.ManagedGitLabProject {
	t.Helper()
	response := doRequestWithHeaders(t, handler, http.MethodPost, "/api/gitlab-projects", `{"providerId":"corp","projectId":42,"name":"Project","stack":"go","allowedTriggerRefs":["main"],"defaultVariables":{"MODE":"release"},"enabled":true}`, bearer("admin-token"))
	assertStatus(t, response, 201)
	var project domain.ManagedGitLabProject
	if err := json.Unmarshal(response.Body.Bytes(), &project); err != nil {
		t.Fatal(err)
	}
	return project
}

func TestGitLabHubCRUDRefsAndControlledActions(t *testing.T) {
	fixture, provider := newHubHTTPFixture(t)
	st, _ := newTestServerStore(t)
	server := NewServerWithOptions(st, nil, provider, hubTestOptions())
	handler := server.Routes()
	project := createHubHTTPProject(t, handler)
	base := "/api/gitlab-projects/" + project.ID
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodGet, base+"/refs", "", bearer("product-token")), 200)
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodGet, "/api/gitlab-projects", "", bearer("viewer-token")), 200)
	for _, body := range []string{`{"ref":"feature/not-allowed"}`, `{"ref":"main","variables":{"CI_TOKEN":"bad"}}`, `{"ref":"main","variables":{"OTHER":"bad"}}`} {
		assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPost, base+"/pipelines", body, bearer("qa-token")), 403)
	}
	if fixture.triggerCalls.Load() != 0 {
		t.Fatal("rejected trigger reached provider")
	}
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPost, base+"/pipelines", `{"ref":"main"}`, bearer("viewer-token")), 403)
	response := doRequestWithHeaders(t, handler, http.MethodPost, base+"/pipelines", `{"ref":"main","variables":{"MODE":"test"}}`, bearer("qa-token"))
	assertStatus(t, response, 202)
	var run domain.PipelineRun
	if err := json.Unmarshal(response.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	if run.Source != "vela_manual" || run.TriggeredBy != "qa" || fixture.seenVariables.Load().(map[string]string)["MODE"] != "test" {
		t.Fatalf("manual identity/default merge lost: %#v", run)
	}
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodGet, base+"/pipelines/7/jobs", "", bearer("viewer-token")), 200)
	response = doRequestWithHeaders(t, handler, http.MethodGet, base+"/jobs/8/log-tail?lines=1", "", bearer("viewer-token"))
	assertStatus(t, response, 200)
	if !strings.Contains(response.Body.String(), `"tail":"last\n"`) {
		t.Fatalf("unexpected trace: %s", response.Body.String())
	}
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPost, base+"/pipelines/99/cancel", `{}`, bearer("qa-token")), 404)
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPost, base+"/pipelines/7/cancel", `{}`, bearer("qa-token")), 200)
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPost, base+"/pipelines/7/retry", `{}`, bearer("qa-token")), 200)
	run, err := st.ReadPipelineRun("corp", 42, 7)
	if err != nil || run.Status != "pending" || run.Source != "vela_manual" {
		t.Fatalf("retry state=%#v %v", run, err)
	}
	project.Name = "Changed"
	raw, _ := json.Marshal(project)
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPut, base, string(raw), bearer("admin-token")), 200)
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodDelete, base, "", bearer("admin-token")), 204)
	if _, err := st.ReadPipelineRun("corp", 42, 7); err != nil {
		t.Fatal("project deletion erased history")
	}
}

func TestGitLabHubWebhookPollerTerminalDedupAndRestartRecovery(t *testing.T) {
	fixture, provider := newHubHTTPFixture(t)
	st, _ := newTestServerStore(t)
	options := hubTestOptions()
	server := NewServerWithOptions(st, nil, provider, options)
	handler := server.Routes()
	project := createHubHTTPProject(t, handler)
	assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPost, "/api/gitlab-projects/"+project.ID+"/pipelines", `{"ref":"main"}`, bearer("qa-token")), 202)
	fixture.status.Store("failed")
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				if err := server.refreshGitLabHub(context.Background()); err != nil {
					t.Error(err)
				}
			} else {
				body := `{"object_kind":"pipeline","project":{"id":42,"path_with_namespace":"org/project"},"object_attributes":{"id":7,"status":"running","ref":"main","sha":"abc"}}`
				response := doRequestWithHeaders(t, handler, http.MethodPost, "/api/integrations/gitlab/events/corp", body, gitLabHeaders("fixture-webhook", "hub-event"))
				if response.Code != 202 && response.Code != 200 {
					t.Errorf("webhook status=%d %s", response.Code, response.Body.String())
				}
			}
		}()
	}
	wg.Wait()
	if err := server.refreshGitLabHub(context.Background()); err != nil {
		t.Fatal(err)
	}
	run, err := st.ReadPipelineRun("corp", 42, 7)
	if err != nil || run.Status != "failed" || run.JobsSummary["failed"] != 1 || len(run.FailedJobs) != 1 || run.Source != "vela_manual" || run.NotifiedTerminalStatus != "failed" {
		t.Fatalf("run=%#v %v", run, err)
	}
	notices, err := st.ListNotifications(domain.NotificationFilter{})
	if err != nil || len(notices) != 1 {
		t.Fatalf("duplicate terminal notice: %#v %v", notices, err)
	}
	if builds, err := st.ListBuilds(); err != nil || len(builds) != 0 {
		t.Fatalf("hub incorrectly created component/preview build: %#v %v", builds, err)
	}
	// A second terminal pipeline is claimed but not yet dispatched when the
	// server restarts. No external route exists in this fixture.
	run.PipelineID = 9
	run.NotifiedTerminalStatus = ""
	if _, err := st.UpsertPipelineRun(run, false); err != nil {
		t.Fatal(err)
	}
	if err := server.claimHubTerminal(project, run); err != nil {
		t.Fatal(err)
	}
	restarted := NewServerWithOptions(st, nil, provider, options)
	if err := restarted.refreshGitLabHub(context.Background()); err != nil {
		t.Fatal(err)
	}
	notices, err = st.ListNotifications(domain.NotificationFilter{})
	if err != nil || len(notices) != 2 {
		t.Fatalf("restart did not recover pending notification: %#v %v", notices, err)
	}
}

func TestGitLabHubProviderGovernanceAndSingleCoordinator(t *testing.T) {
	_, provider := newHubHTTPFixture(t)
	st, _ := newTestServerStore(t)
	now := time.Now().UTC()
	if err := st.CreateSecretReference(domain.SecretReference{ID: "disabled-provider", Name: "Provider", SecretRef: "secret:gitlab/provider", Status: "disabled", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	options := hubTestOptions()
	options.GitLabProviderSecretRef = "secret:gitlab/provider"
	server := NewServerWithOptions(st, nil, provider, options)
	response := doRequestWithHeaders(t, server.Routes(), http.MethodPost, "/api/gitlab-projects", `{"providerId":"corp","projectId":42,"name":"Project","stack":"go","enabled":true}`, bearer("admin-token"))
	if response.Code < 400 || !strings.Contains(response.Body.String(), "SECRET_REFERENCE_DISABLED") {
		t.Fatalf("governance bypass: %d %s", response.Code, response.Body.String())
	}
	server.gitLabHub.running.Store(true)
	if err := server.RunGitLabHub(context.Background()); err == nil {
		t.Fatal("second poller accepted")
	}
	server.gitLabHub.running.Store(false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := server.RunGitLabHub(ctx); err != nil {
		t.Fatal(err)
	}
}

// Compile-time coverage makes the shared persistence and manager delegation contracts explicit.
var _ storepkg.GitLabHubStore = (*storepkg.JSONStore)(nil)
var _ storepkg.GitLabHubStore = (*storepkg.PostgresStore)(nil)
var _ gitLabHubProvider = (*artifact.Manager)(nil)
