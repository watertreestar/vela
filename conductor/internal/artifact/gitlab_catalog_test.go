package artifact

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/config"
)

func gitLabArtifactArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var payload bytes.Buffer
	archive := zip.NewWriter(&payload)
	for name, contents := range files {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return payload.Bytes()
}

func TestGitLabCatalogListsOnlyAllowedProjectsPackagesAndFiles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "catalog-token" {
			t.Fatalf("GitLab catalog request did not use configured token")
		}
		switch r.URL.Path {
		case "/api/v4/projects":
			if r.URL.Query().Get("membership") != "true" || r.URL.Query().Get("simple") != "true" || r.URL.Query().Get("search") != "engine" {
				t.Fatalf("unexpected project query: %s", r.URL.RawQuery)
			}
			w.Header().Set("X-Next-Page", "2")
			_, _ = w.Write([]byte(`[
				{"id":42,"name":"Engine","path":"engine","path_with_namespace":"platform/engine","web_url":"https://gitlab.test/platform/engine"},
				{"id":99,"name":"Private","path":"private","path_with_namespace":"outside/private"}
			]`))
		case "/api/v4/projects/42", "/api/v4/projects/platform/engine":
			_, _ = w.Write([]byte(`{"id":42,"name":"Engine","path":"engine","path_with_namespace":"platform/engine"}`))
		case "/api/v4/projects/42/packages":
			if r.URL.Query().Get("package_type") != "generic" || r.URL.Query().Get("package_name") != "engine" {
				t.Fatalf("unexpected package query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[
				{"id":7,"name":"engine","version":"2.3.1","package_type":"generic","status":"default","created_at":"2026-10-19T01:00:00Z"},
				{"id":8,"name":"ignored","version":"1.0.0","package_type":"maven","status":"default"}
			]`))
		case "/api/v4/projects/42/packages/7/package_files":
			_, _ = w.Write([]byte(`[{"id":11,"package_id":7,"file_name":"engine-linux.tar.gz","size":123,"file_sha256":"abc","created_at":"2026-10-19T01:01:00Z"}]`))
		default:
			t.Fatalf("unexpected GitLab catalog path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: server.URL, GitLabPackageToken: "catalog-token", GitLabProviderID: "corp-gitlab",
		GitLabPackageAllowedProjects: []string{"platform/*"},
	})
	if err != nil {
		t.Fatal(err)
	}

	providers := store.SourceProviders()
	encoded, err := json.Marshal(providers)
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 1 || !providers[0].Enabled || !providers[0].AuthConfigured || strings.Contains(string(encoded), "catalog-token") {
		t.Fatalf("unexpected or secret-bearing provider response: %s", encoded)
	}

	projects, err := store.ListGitLabProjects("corp-gitlab", "engine", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects.Items) != 1 || projects.Items[0].ID != 42 || projects.NextPage != 2 {
		t.Fatalf("unexpected filtered project page: %#v", projects)
	}
	packages, err := store.ListGitLabPackages("corp-gitlab", "platform/engine", "engine", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(packages.Items) != 1 || packages.Items[0].Version != "2.3.1" {
		t.Fatalf("unexpected package page: %#v", packages)
	}
	files, err := store.ListGitLabPackageFiles("corp-gitlab", "42", 7, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(files.Items) != 1 || files.Items[0].FileName != "engine-linux.tar.gz" || files.Items[0].Size != 123 {
		t.Fatalf("unexpected package file page: %#v", files)
	}
}

func TestGitLabCatalogRejectsProviderMismatchAndDisallowedProject(t *testing.T) {
	var packageRequests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/projects/99":
			_, _ = w.Write([]byte(`{"id":99,"name":"Private","path":"private","path_with_namespace":"outside/private"}`))
		default:
			packageRequests.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: server.URL, GitLabProviderID: "corp-gitlab",
		GitLabPackageAllowedProjects: []string{"platform/*"},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = store.ListGitLabProjects("other", "", 1, 20)
	var appErr *apperr.AppError
	if !errors.As(err, &appErr) || appErr.Kind != apperr.KindNotFound {
		t.Fatalf("expected provider not found error, got %v", err)
	}
	_, err = store.ListGitLabPackages("corp-gitlab", "99", "", 1, 20)
	if !errors.As(err, &appErr) || appErr.Code != "GITLAB_PROJECT_FORBIDDEN" {
		t.Fatalf("expected project allowlist error, got %v", err)
	}
	if packageRequests.Load() != 0 {
		t.Fatalf("package endpoint was called for a disallowed project")
	}
}

func TestGitLabProviderTokenResolvesFromSecretBackend(t *testing.T) {
	t.Setenv("PACKAGING_SECRET_GITLAB_CORP_READER", "secret-backend-token")
	var expected atomic.Value
	expected.Store("secret-backend-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != expected.Load().(string) {
			t.Fatalf("provider did not use the current Secret Backend token")
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: server.URL, GitLabPackageToken: "legacy-token", GitLabProviderID: "corp-gitlab",
		GitLabProviderSecretRef: "secret:gitlab/corp-reader", SecretBackend: "env", SecretEnvPrefix: "PACKAGING_SECRET_",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListGitLabProjects("corp-gitlab", "", 1, 20); err != nil {
		t.Fatal(err)
	}
	expected.Store("rotated-secret-backend-token")
	t.Setenv("PACKAGING_SECRET_GITLAB_CORP_READER", "rotated-secret-backend-token")
	if _, err := store.ListGitLabProjects("corp-gitlab", "", 1, 20); err != nil {
		t.Fatalf("provider credential rotation was not picked up without restart: %v", err)
	}
}

func TestGitLabJobArtifactCatalogFiltersAndPagesExactFiles(t *testing.T) {
	archive := gitLabArtifactArchive(t, map[string]string{
		"dist/z-last.zip":  "last",
		"dist/a-first.zip": "first",
		"../unsafe.txt":    "unsafe",
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"path_with_namespace":"platform/engine"}`))
		case "/api/v4/projects/42/pipelines":
			if r.URL.Query().Get("status") != "success" || r.URL.Query().Get("ref") != "main" || r.URL.Query().Get("sha") != "abc123" {
				t.Fatalf("unexpected pipeline query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[
				{"id":101,"iid":12,"project_id":42,"sha":"abc123","ref":"main","status":"success"},
				{"id":102,"iid":13,"project_id":42,"sha":"def456","ref":"main","status":"failed"}
			]`))
		case "/api/v4/projects/42/pipelines/101":
			_, _ = w.Write([]byte(`{"id":101,"project_id":42,"sha":"abc123","ref":"main","status":"success"}`))
		case "/api/v4/projects/42/pipelines/101/jobs":
			if r.URL.Query().Get("scope[]") != "success" {
				t.Fatalf("job request did not scope successful jobs: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[
				{"id":201,"name":"package","stage":"build","status":"success","pipeline":{"id":101},"commit":{"id":"abc123"},"artifacts_file":{"filename":"artifacts.zip","size":99},"artifacts_expire_at":"2999-01-01T00:00:00Z"},
				{"id":202,"name":"failed","status":"failed","pipeline":{"id":101},"commit":{"id":"abc123"},"artifacts_file":{"filename":"failed.zip","size":2}},
				{"id":203,"name":"empty","status":"success","pipeline":{"id":101},"commit":{"id":"abc123"},"artifacts_file":{}},
				{"id":204,"name":"expired","status":"success","pipeline":{"id":101},"commit":{"id":"abc123"},"artifacts_file":{"filename":"old.zip","size":2},"artifacts_expire_at":"2000-01-01T00:00:00Z"},
				{"id":205,"name":"erased","status":"success","pipeline":{"id":101},"commit":{"id":"abc123"},"artifacts_file":{"filename":"gone.zip","size":2},"erased_at":"2026-01-01T00:00:00Z"},
				{"id":206,"name":"wrong-commit","status":"success","pipeline":{"id":101},"commit":{"id":"other"},"artifacts_file":{"filename":"other.zip","size":2}}
			]`))
		case "/api/v4/projects/42/jobs/201":
			_, _ = w.Write([]byte(`{"id":201,"name":"package","status":"success","pipeline":{"id":101},"commit":{"id":"abc123"},"artifacts_file":{"filename":"artifacts.zip","size":99},"artifacts_expire_at":"2999-01-01T00:00:00Z"}`))
		case "/api/v4/projects/42/jobs/201/artifacts":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(archive)
		default:
			t.Fatalf("unexpected GitLab path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: server.URL, GitLabProviderID: "corp-gitlab", GitLabPackageAllowedProjects: []string{"42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	pipelines, err := store.ListGitLabPipelines("corp-gitlab", "42", "main", "abc123", 1, 20)
	if err != nil || len(pipelines.Items) != 1 || pipelines.Items[0].ID != 101 {
		t.Fatalf("unexpected successful pipelines: %#v err=%v", pipelines, err)
	}
	jobs, err := store.ListGitLabPipelineJobs("corp-gitlab", "42", 101, 1, 20)
	if err != nil || len(jobs.Items) != 1 || jobs.Items[0].ID != 201 {
		t.Fatalf("unexpected selectable jobs: %#v err=%v", jobs, err)
	}
	first, err := store.ListGitLabJobArtifactFiles("corp-gitlab", "42", 201, 1, 1)
	if err != nil || len(first.Items) != 1 || first.Items[0].Path != "dist/a-first.zip" || first.NextPage != 2 {
		t.Fatalf("unexpected first artifact page: %#v err=%v", first, err)
	}
	second, err := store.ListGitLabJobArtifactFiles("corp-gitlab", "42", 201, 2, 1)
	if err != nil || len(second.Items) != 1 || second.Items[0].Path != "dist/z-last.zip" || second.NextPage != 0 {
		t.Fatalf("unexpected second artifact page: %#v err=%v", second, err)
	}
}
