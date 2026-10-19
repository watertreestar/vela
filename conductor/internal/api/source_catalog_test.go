package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestSourceCatalogRoutesProxyGitLabAndResolvePreview(t *testing.T) {
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "server-only-token" {
			t.Fatalf("missing server-side GitLab authentication")
		}
		switch r.URL.Path {
		case "/api/v4/projects":
			_, _ = w.Write([]byte(`[{"id":42,"name":"Engine","path":"engine","path_with_namespace":"platform/engine"}]`))
		case "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"name":"Engine","path":"engine","path_with_namespace":"platform/engine"}`))
		case "/api/v4/projects/42/packages":
			_, _ = w.Write([]byte(`[{"id":7,"name":"engine","version":"2.3.1","package_type":"generic","status":"default"}]`))
		case "/api/v4/projects/42/packages/7/package_files":
			_, _ = w.Write([]byte(`[{"id":11,"package_id":7,"file_name":"engine-linux.tar.gz","size":123}]`))
		case "/api/v4/projects/42/packages/generic/engine/2.3.1/engine-linux.tar.gz":
			_, _ = w.Write([]byte("component payload"))
		default:
			t.Fatalf("unexpected GitLab path: %s", r.URL.Path)
		}
	}))
	defer gitlab.Close()

	dataStore, _ := newTestServerStore(t)
	artifacts, err := artifact.NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: gitlab.URL, GitLabPackageToken: "server-only-token", GitLabProviderID: "corp-gitlab",
		GitLabPackageAllowedProjects: []string{"platform/*", "42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithAuth(dataStore, nil, artifacts, testAuthConfig()).Routes()

	response := doRequest(t, handler, http.MethodGet, "/api/source-providers", "")
	assertStatus(t, response, http.StatusUnauthorized)

	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers", "", bearer("viewer-token"))
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "server-only-token") {
		t.Fatalf("unexpected provider response: %d %s", response.Code, response.Body.String())
	}
	var providers []domain.SourceProvider
	if err := json.NewDecoder(response.Body).Decode(&providers); err != nil {
		t.Fatal(err)
	}
	if len(providers) != 1 || providers[0].ID != "corp-gitlab" || !providers[0].AuthConfigured {
		t.Fatalf("unexpected providers: %#v", providers)
	}

	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/projects?search=engine", "", bearer("viewer-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"pathWithNamespace":"platform/engine"`) {
		t.Fatalf("unexpected project response: %d %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/packages?project=42", "", bearer("viewer-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"version":"2.3.1"`) {
		t.Fatalf("unexpected package response: %d %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/package-files?project=42&packageId=7", "", bearer("viewer-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"fileName":"engine-linux.tar.gz"`) {
		t.Fatalf("unexpected package file response: %d %s", response.Code, response.Body.String())
	}

	resolveBody := `{"source":{"kind":"gitlab-package","providerId":"corp-gitlab","project":"42","packageName":"engine","packageVersion":"2.3.1","file":"engine-linux.tar.gz"}}`
	response = doRequestWithHeaders(t, handler, http.MethodPost, "/api/component-sources/resolve", resolveBody, bearer("viewer-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected resolve response: %d %s", response.Code, response.Body.String())
	}
	var resolution domain.ArtifactResolution
	if err := json.NewDecoder(response.Body).Decode(&resolution); err != nil {
		t.Fatal(err)
	}
	if resolution.SHA256 == "" || resolution.SourceIdentity == nil || resolution.SourceIdentity.ProviderID != "corp-gitlab" {
		t.Fatalf("unexpected source resolution: %#v", resolution)
	}

	events, err := dataStore.ListAuditEvents(domain.AuditEventFilter{ResourceID: "corp-gitlab", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, event := range events {
		actions[event.Action] = true
	}
	for _, expected := range []string{"source.provider.projects.list", "source.provider.packages.list", "source.provider.package_files.list", "component_source.resolve"} {
		if !actions[expected] {
			t.Fatalf("missing source catalog audit action %s in %#v", expected, actions)
		}
	}
}

func TestSourceCatalogRoutesValidateProviderAndParameters(t *testing.T) {
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer gitlab.Close()
	dataStore, _ := newTestServerStore(t)
	artifacts, err := artifact.NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: gitlab.URL, GitLabProviderID: "corp-gitlab",
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithAuth(dataStore, nil, artifacts, testAuthConfig()).Routes()

	response := doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/other/projects", "", bearer("viewer-token"))
	assertStatus(t, response, http.StatusNotFound)
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/package-files?project=42&packageId=bad", "", bearer("viewer-token"))
	assertStatus(t, response, http.StatusBadRequest)
	response = doRequestWithHeaders(t, handler, http.MethodPost, "/api/component-sources/resolve", `{"source":{}}`, bearer("viewer-token"))
	assertStatus(t, response, http.StatusBadRequest)
}
