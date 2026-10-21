package artifact

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/config"
)

func TestGitLabProviderReadinessUsesPackageEndpointAndCache(t *testing.T) {
	var calls atomic.Int32
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v4/projects/42/packages" || r.URL.Query().Get("package_type") != "generic" {
			t.Fatalf("unexpected readiness request: %s", r.URL.String())
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "gitlab+deploy-token-7" || password != "deploy-password" {
			t.Fatalf("unexpected readiness auth: %q %q %v", username, password, ok)
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer gitlab.Close()
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: gitlab.URL,
		GitLabPackageToken: "deploy-password", GitLabProviderAuthMode: "deploy-token",
		GitLabProviderUsername: "gitlab+deploy-token-7", GitLabProviderID: "corp",
		GitLabPackageAllowedProjects: []string{"42"}, GitLabReadinessCacheTTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	first := store.GitLabProviderReadiness(context.Background(), false)
	second := store.GitLabProviderReadiness(context.Background(), false)
	if first.Status != "degraded" || !first.Reachable || !first.Authenticated || first.ProviderID != "corp" || first.CircuitState != "closed" || first.RequestsTotal == 0 {
		t.Fatalf("unexpected readiness: %#v", first)
	}
	if second.CheckedAt != first.CheckedAt || calls.Load() != 1 {
		t.Fatalf("readiness was not cached: calls=%d first=%v second=%v", calls.Load(), first.CheckedAt, second.CheckedAt)
	}
}

func TestGitLabProviderReadinessReportsAuthenticationFailure(t *testing.T) {
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer gitlab.Close()
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: gitlab.URL,
		GitLabPackageToken: "bad", GitLabPackageAllowedProjects: []string{"platform/app"},
	})
	if err != nil {
		t.Fatal(err)
	}
	readiness := store.GitLabProviderReadiness(context.Background(), true)
	if readiness.Status != "not_ready" || !readiness.Reachable || readiness.Authenticated || readiness.ErrorCode != "GITLAB_PROVIDER_AUTH_FAILED" {
		t.Fatalf("unexpected readiness failure: %#v", readiness)
	}
}
