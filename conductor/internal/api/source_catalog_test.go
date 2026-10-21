package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func sourceCatalogArtifactArchive(t *testing.T) []byte {
	t.Helper()
	var payload bytes.Buffer
	archive := zip.NewWriter(&payload)
	entry, err := archive.Create("dist/engine.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("component payload")); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return payload.Bytes()
}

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
		case "/api/v4/projects/42/registry/repositories":
			_, _ = w.Write([]byte(`[{"id":8,"name":"engine","path":"platform/engine","location":"registry.test/platform/engine","tags_count":2}]`))
		case "/api/v4/registry/repositories/8/tags":
			_, _ = w.Write([]byte(`[{"name":"2.3.1","path":"platform/engine:2.3.1","location":"registry.test/platform/engine:2.3.1"}]`))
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
	if providers[0].AuthMode != "private-token" || !providers[0].LegacyCredential {
		t.Fatalf("provider did not expose safe auth migration metadata: %#v", providers[0])
	}

	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/readiness", "", bearer("viewer-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"degraded"`) || strings.Contains(response.Body.String(), "server-only-token") {
		t.Fatalf("unexpected provider readiness response: %d %s", response.Code, response.Body.String())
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
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/registry-repositories?project=42", "", bearer("viewer-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"location":"registry.test/platform/engine"`) {
		t.Fatalf("unexpected registry repository response: %d %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/registry-tags?project=42&registryRepositoryId=8", "", bearer("viewer-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"name":"2.3.1"`) {
		t.Fatalf("unexpected registry tag response: %d %s", response.Code, response.Body.String())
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
	for _, expected := range []string{"source.provider.projects.list", "source.provider.packages.list", "source.provider.package_files.list", "source.provider.registry_repositories.list", "source.provider.registry_tags.list", "component_source.resolve"} {
		if !actions[expected] {
			t.Fatalf("missing source catalog audit action %s in %#v", expected, actions)
		}
	}

	response = doRequestWithHeaders(t, handler, http.MethodGet, "/metrics", "", bearer("viewer-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("metrics status = %d: %s", response.Code, response.Body.String())
	}
	for _, metric := range []string{
		`vela_gitlab_provider_configured{provider_id="corp-gitlab",auth_mode="private-token"} 1`,
		`vela_gitlab_provider_up{provider_id="corp-gitlab",auth_mode="private-token"} 1`,
		`vela_gitlab_provider_legacy_credential{provider_id="corp-gitlab",auth_mode="private-token"} 1`,
		`vela_gitlab_provider_circuit_open{provider_id="corp-gitlab",auth_mode="private-token"} 0`,
		`vela_gitlab_provider_requests_total{provider_id="corp-gitlab",auth_mode="private-token"}`,
		`vela_gitlab_catalog_cache_hits_total{provider_id="corp-gitlab",auth_mode="private-token"}`,
	} {
		if !strings.Contains(response.Body.String(), metric) {
			t.Fatalf("metrics missing %q:\n%s", metric, response.Body.String())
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
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/jobs?project=42&pipelineId=0", "", bearer("viewer-token"))
	assertStatus(t, response, http.StatusBadRequest)
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/job-artifact-files?project=42&jobId=bad", "", bearer("viewer-token"))
	assertStatus(t, response, http.StatusBadRequest)
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/registry-tags?project=42&registryRepositoryId=bad", "", bearer("viewer-token"))
	assertStatus(t, response, http.StatusBadRequest)
	response = doRequestWithHeaders(t, handler, http.MethodPost, "/api/component-sources/resolve", `{"source":{}}`, bearer("viewer-token"))
	assertStatus(t, response, http.StatusBadRequest)
}

func TestSourceCatalogRoutesExposeGitLabJobArtifactsAndAudit(t *testing.T) {
	archive := sourceCatalogArtifactArchive(t)
	payload := []byte("component payload")
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "server-only-token" {
			t.Fatal("missing server-side GitLab authentication")
		}
		switch r.URL.Path {
		case "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"path_with_namespace":"platform/engine"}`))
		case "/api/v4/projects/42/pipelines":
			_, _ = w.Write([]byte(`[{"id":101,"iid":12,"project_id":42,"sha":"abc123","ref":"main","status":"success"}]`))
		case "/api/v4/projects/42/pipelines/101":
			_, _ = w.Write([]byte(`{"id":101,"project_id":42,"sha":"abc123","ref":"main","status":"success"}`))
		case "/api/v4/projects/42/pipelines/101/jobs":
			_, _ = w.Write([]byte(`[{"id":201,"name":"package","status":"success","pipeline":{"id":101},"commit":{"id":"abc123"},"artifacts_file":{"filename":"artifacts.zip","size":99},"artifacts_expire_at":"2999-01-01T00:00:00Z"}]`))
		case "/api/v4/projects/42/jobs/201":
			_, _ = w.Write([]byte(`{"id":201,"name":"package","status":"success","pipeline":{"id":101},"commit":{"id":"abc123"},"artifacts_file":{"filename":"artifacts.zip","size":99},"artifacts_expire_at":"2999-01-01T00:00:00Z"}`))
		case "/api/v4/projects/42/jobs/201/artifacts":
			_, _ = w.Write(archive)
		case "/api/v4/projects/42/jobs/201/artifacts/dist/engine.tar.gz":
			_, _ = w.Write(payload)
		default:
			t.Fatalf("unexpected GitLab path: %s", r.URL.Path)
		}
	}))
	defer gitlab.Close()

	dataStore, _ := newTestServerStore(t)
	artifacts, err := artifact.NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: gitlab.URL, GitLabPackageToken: "server-only-token", GitLabProviderID: "corp-gitlab",
		GitLabPackageAllowedProjects: []string{"42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithAuth(dataStore, nil, artifacts, testAuthConfig()).Routes()
	tests := []struct {
		path string
		want string
	}{
		{path: "/api/source-providers/corp-gitlab/pipelines?project=42&ref=main&sha=abc123", want: `"id":101`},
		{path: "/api/source-providers/corp-gitlab/jobs?project=42&pipelineId=101", want: `"id":201`},
		{path: "/api/source-providers/corp-gitlab/job-artifact-files?project=42&jobId=201", want: `"path":"dist/engine.tar.gz"`},
	}
	for _, test := range tests {
		response := doRequestWithHeaders(t, handler, http.MethodGet, test.path, "", bearer("viewer-token"))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.want) {
			t.Fatalf("unexpected catalog response for %s: %d %s", test.path, response.Code, response.Body.String())
		}
	}
	resolveBody := `{"source":{"kind":"gitlab-job-artifact","providerId":"corp-gitlab","project":"42","ref":"main","commitSha":"abc123","pipelineId":101,"jobId":201,"artifactPath":"dist/engine.tar.gz"}}`
	response := doRequestWithHeaders(t, handler, http.MethodPost, "/api/component-sources/resolve", resolveBody, bearer("viewer-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"artifactPath":"dist/engine.tar.gz"`) {
		t.Fatalf("unexpected job artifact resolution: %d %s", response.Code, response.Body.String())
	}

	events, err := dataStore.ListAuditEvents(domain.AuditEventFilter{ResourceID: "corp-gitlab", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, event := range events {
		actions[event.Action] = true
	}
	for _, expected := range []string{"source.provider.pipelines.list", "source.provider.jobs.list", "source.provider.job_artifact_files.list", "component_source.resolve"} {
		if !actions[expected] {
			t.Fatalf("missing source catalog audit action %s in %#v", expected, actions)
		}
	}
}
