package artifact

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vela/conductor/internal/config"
)

func TestGitLabAutomationUsesProviderTokenAndValidatedProject(t *testing.T) {
	triggerCalls := 0
	statusCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "provider-token" {
			t.Errorf("missing provider token")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"name":"workloads","path":"workloads","path_with_namespace":"platform/workloads"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v4/projects/42/pipeline":
			triggerCalls++
			var payload struct {
				Ref       string `json:"ref"`
				Variables []struct {
					Key   string `json:"key"`
					Value string `json:"value"`
				} `json:"variables"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload.Ref != "main" || len(payload.Variables) != 1 || payload.Variables[0].Key != "VELA_PRODUCT" || payload.Variables[0].Value != "lsap" {
				t.Errorf("unexpected trigger payload: %#v", payload)
			}
			_, _ = w.Write([]byte(`{"id":101,"project_id":42,"sha":"abc123","ref":"main","status":"created","web_url":"https://gitlab.test/pipelines/101"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v4/projects/42/statuses/abc123":
			statusCalls++
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["state"] != "pending" || payload["name"] != "vela/preview" {
				t.Errorf("unexpected status payload: %#v", payload)
			}
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected GitLab request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: server.URL,
		GitLabPackageToken: "provider-token", GitLabProviderID: "corp", GitLabPackageAllowedProjects: []string{"42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := store.TriggerGitLabPipeline("corp", "42", "main", map[string]string{" VELA_PRODUCT ": "lsap"})
	if err != nil {
		t.Fatal(err)
	}
	if pipeline.ID != 101 || pipeline.SHA != "abc123" || triggerCalls != 1 {
		t.Fatalf("unexpected pipeline: %#v, calls=%d", pipeline, triggerCalls)
	}
	if err := store.SetGitLabCommitStatus("corp", "42", "abc123", "pending", "vela/preview", "waiting", ""); err != nil {
		t.Fatal(err)
	}
	if statusCalls != 1 {
		t.Fatalf("expected one status update, got %d", statusCalls)
	}
}

func TestGitLabAutomationRejectsProjectOutsideAllowlistAndHTTPFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/99") {
			_, _ = w.Write([]byte(`{"id":99,"path_with_namespace":"other/project"}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/pipeline") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"id":42,"path_with_namespace":"platform/workloads"}`))
	}))
	defer server.Close()
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: server.URL,
		GitLabProviderID: "corp", GitLabPackageAllowedProjects: []string{"42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ResolveGitLabProject("corp", "99"); err == nil {
		t.Fatal("expected project outside allowlist to be rejected")
	}
	if _, err := store.TriggerGitLabPipeline("corp", "42", "main", nil); err == nil {
		t.Fatal("expected non-2xx pipeline response to fail")
	}
}
