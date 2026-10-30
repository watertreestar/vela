package artifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestResolveArtifactSourceFromLocalRootLocksWildcardAndSHA(t *testing.T) {
	dataDir := t.TempDir()
	artifactRoot := t.TempDir()
	artifactDir := filepath.Join(artifactRoot, "artifact", "engine", "1.2.3")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(artifactDir, "engine-1.2.2.tar.gz")
	newPath := filepath.Join(artifactDir, "engine-1.2.3.tar.gz")
	if err := os.WriteFile(oldPath, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-time.Hour)
	newTime := time.Now()
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newPath, newTime, newTime); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(config.Config{
		DataDir:       dataDir,
		APIBaseURL:    "http://api.test",
		ArtifactStore: "local",
		ArtifactRoot:  artifactRoot,
	})
	if err != nil {
		t.Fatal(err)
	}

	resolution, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:       "artifact-repository",
		Repository: "s3",
		Path:       "artifact/engine/{{version}}/engine-*.tar.gz",
	}, "1.2.3")
	if err != nil {
		t.Fatalf("ResolveArtifactSource returned error: %v", err)
	}
	if !resolved {
		t.Fatal("expected artifact source to be resolved")
	}
	if resolution.URI != "s3://artifact/engine/1.2.3/engine-1.2.3.tar.gz" {
		t.Fatalf("unexpected resolved uri: %s", resolution.URI)
	}
	hash := sha256.Sum256([]byte("new"))
	if resolution.SHA256 != hex.EncodeToString(hash[:]) {
		t.Fatalf("unexpected sha256: %s", resolution.SHA256)
	}
}

func TestResolveArtifactSourceWithoutResolverBackendKeepsFallbackAvailable(t *testing.T) {
	store, err := NewStore(config.Config{
		DataDir:       t.TempDir(),
		APIBaseURL:    "http://api.test",
		ArtifactStore: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind: "artifact-repository",
		Path: "artifact/engine/{{version}}/engine.tar.gz",
	}, "1.2.3")
	if err != nil {
		t.Fatalf("ResolveArtifactSource returned error: %v", err)
	}
	if resolved {
		t.Fatal("expected unresolved source when ARTIFACT_ROOT and S3 are not configured")
	}
}

func TestResolveArtifactSourceFromGitLabGenericPackage(t *testing.T) {
	payload := []byte("gitlab package artifact")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/projects/42/packages/generic/engine/1.2.3/engine.tar.gz" {
			t.Fatalf("unexpected gitlab request path: %s", r.URL.Path)
		}
		if r.Header.Get("PRIVATE-TOKEN") != "gitlab-token" {
			t.Fatalf("gitlab token header missing: %#v", r.Header)
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	store, err := NewStore(config.Config{
		DataDir:              t.TempDir(),
		APIBaseURL:           "http://api.test",
		ArtifactStore:        "local",
		GitLabPackageBaseURL: server.URL,
		GitLabPackageToken:   "gitlab-token",
	})
	if err != nil {
		t.Fatal(err)
	}

	resolution, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:       "artifact-repository",
		Repository: "gitlab",
		Path:       "42/engine/{{version}}/engine.tar.gz",
	}, "1.2.3")
	if err != nil {
		t.Fatalf("ResolveArtifactSource returned error: %v", err)
	}
	if !resolved {
		t.Fatal("expected GitLab artifact source to resolve")
	}
	if resolution.URI != server.URL+"/api/v4/projects/42/packages/generic/engine/1.2.3/engine.tar.gz" {
		t.Fatalf("unexpected GitLab resolved uri: %s", resolution.URI)
	}
	hash := sha256.Sum256(payload)
	if resolution.SHA256 != hex.EncodeToString(hash[:]) {
		t.Fatalf("unexpected GitLab sha256: %s", resolution.SHA256)
	}
}

func TestResolveFirstClassGitLabPackageCapturesSourceIdentity(t *testing.T) {
	payload := []byte("first class gitlab package")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v4/projects/42" {
			_, _ = w.Write([]byte(`{"id":42,"name":"engine","path":"engine","path_with_namespace":"platform/engine"}`))
			return
		}
		if r.URL.Path != "/api/v4/projects/42/packages/generic/engine/2.3.1/engine-linux.tar.gz" {
			t.Fatalf("unexpected gitlab request path: %s", r.URL.Path)
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	store, err := NewStore(config.Config{
		DataDir:                      t.TempDir(),
		APIBaseURL:                   "http://api.test",
		ArtifactStore:                "local",
		GitLabPackageBaseURL:         server.URL,
		GitLabProviderID:             "corp-gitlab",
		GitLabPackageAllowedProjects: []string{"42"},
	})
	if err != nil {
		t.Fatal(err)
	}

	resolution, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:           "gitlab-package",
		ProviderID:     "corp-gitlab",
		Project:        "42",
		PackageName:    "engine",
		PackageVersion: "{{version}}",
		File:           "engine-linux.tar.gz",
	}, "2.3.1")
	if err != nil || !resolved {
		t.Fatalf("expected first-class GitLab package to resolve, resolved=%v err=%v", resolved, err)
	}
	identity := resolution.SourceIdentity
	if identity == nil || identity.ProviderID != "corp-gitlab" || identity.ProjectID != "42" || identity.ProjectPath != "platform/engine" || identity.PackageVersion != "2.3.1" || identity.File != "engine-linux.tar.gz" {
		t.Fatalf("unexpected GitLab source identity: %#v", identity)
	}
	if identity.ResolvedAt.IsZero() {
		t.Fatal("expected source identity resolution time")
	}
}

func TestManagedSourceBindingResolvesToConcreteLockedSource(t *testing.T) {
	payload := []byte("managed source package")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v4/projects/42" {
			_, _ = w.Write([]byte(`{"id":42,"name":"engine","path":"engine","path_with_namespace":"platform/engine"}`))
			return
		}
		if r.URL.Path != "/api/v4/projects/42/packages/generic/engine/2.3.1/engine-2.3.1.tar.gz" {
			t.Fatalf("unexpected managed source request path: %s", r.URL.Path)
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	bindingsFile := filepath.Join(t.TempDir(), "source-bindings.json")
	bindings := `{"portable.engine":{"kind":"gitlab-package","providerId":"corp-gitlab","project":"42","packageName":"engine","packageVersion":"{{version}}","file":"engine-{{version}}.tar.gz"}}`
	if err := os.WriteFile(bindingsFile, []byte(bindings), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		ComponentSourceBindingsFile: bindingsFile, GitLabPackageBaseURL: server.URL,
		GitLabProviderID: "corp-gitlab", GitLabPackageAllowedProjects: []string{"42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolution, handled, err := store.ResolveArtifactSource(domain.ComponentSource{Kind: "managed", SourceRef: "portable.engine"}, "2.3.1")
	if err != nil || !handled {
		t.Fatalf("expected managed source to resolve, handled=%v err=%v", handled, err)
	}
	if resolution.Source == nil || resolution.Source.Kind != "gitlab-package" || resolution.Source.PackageVersion != "2.3.1" || resolution.Source.File != "engine-2.3.1.tar.gz" {
		t.Fatalf("expected concrete source in resolution, got %#v", resolution.Source)
	}
	if resolution.SourceIdentity == nil || resolution.SourceIdentity.ProviderID != "corp-gitlab" || resolution.SHA256 == "" {
		t.Fatalf("expected immutable provider identity, got %#v", resolution)
	}

	_, handled, err = store.ResolveArtifactSource(domain.ComponentSource{Kind: "managed", SourceRef: "portable.missing"}, "2.3.1")
	if err == nil || !handled {
		t.Fatalf("expected missing source binding to fail closed, handled=%v err=%v", handled, err)
	}
}

func TestComponentSourceBindingsRejectNestedManagedSource(t *testing.T) {
	bindingsFile := filepath.Join(t.TempDir(), "source-bindings.json")
	if err := os.WriteFile(bindingsFile, []byte(`{"portable.engine":{"kind":"managed","sourceRef":"other"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", ComponentSourceBindingsFile: bindingsFile})
	if err == nil || !strings.Contains(err.Error(), "concrete source kind") {
		t.Fatalf("expected nested managed source to be rejected, got %v", err)
	}
}

func TestGitLabProductionPolicyRequiresProviderSecretReference(t *testing.T) {
	_, err := NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: "https://gitlab.example.test",
		GitLabPackageToken: "legacy-token", GitLabRequireSecretRefs: true,
	})
	if err == nil || !strings.Contains(err.Error(), "GITLAB_PROVIDER_SECRET_REF") {
		t.Fatalf("expected legacy inline token to be rejected by production policy, got %v", err)
	}
}

func TestResolveFirstClassGitLabPackageRejectsUnknownProvider(t *testing.T) {
	store, err := NewStore(config.Config{
		DataDir:              t.TempDir(),
		APIBaseURL:           "http://api.test",
		ArtifactStore:        "local",
		GitLabPackageBaseURL: "https://gitlab.example.test",
		GitLabProviderID:     "corp-gitlab",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:           "gitlab-package",
		ProviderID:     "other-gitlab",
		Project:        "42",
		PackageName:    "engine",
		PackageVersion: "1.0.0",
		File:           "engine.tar.gz",
	}, "1.0.0")
	if err == nil || !strings.Contains(err.Error(), "provider is not configured") || !resolved {
		t.Fatalf("expected unknown provider rejection, resolved=%v err=%v", resolved, err)
	}
}

func TestResolveGitLabJobArtifactLocksImmutableIdentityAndRejectsDrift(t *testing.T) {
	payload := []byte("job artifact payload")
	pipelineStatus := "success"
	pipelineSHA := "abc123"
	pipelineRef := "main"
	jobStatus := "success"
	jobPipelineID := int64(101)
	jobCommit := "abc123"
	expiresAt := "2999-01-01T00:00:00Z"
	rawStatus := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"path_with_namespace":"platform/engine"}`))
		case "/api/v4/projects/42/pipelines/101":
			_, _ = fmt.Fprintf(w, `{"id":101,"project_id":42,"sha":%q,"ref":%q,"status":%q}`, pipelineSHA, pipelineRef, pipelineStatus)
		case "/api/v4/projects/42/jobs/201":
			_, _ = fmt.Fprintf(w, `{"id":201,"name":"package","status":%q,"pipeline":{"id":%d},"commit":{"id":%q},"artifacts_file":{"filename":"artifacts.zip","size":%d},"artifacts_expire_at":%q}`,
				jobStatus, jobPipelineID, jobCommit, len(payload), expiresAt)
		case "/api/v4/projects/42/jobs/201/artifacts/dist/engine.tar.gz":
			w.WriteHeader(rawStatus)
			if rawStatus == http.StatusOK {
				_, _ = w.Write(payload)
			}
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
	source := domain.ComponentSource{
		Kind: "gitlab-job-artifact", ProviderID: "corp-gitlab", Project: "42", Ref: "main", CommitSHA: "abc123",
		PipelineID: 101, JobID: 201, ArtifactPath: "dist/engine.tar.gz",
	}
	resolution, handled, err := store.ResolveArtifactSource(source, "1.0.0")
	if err != nil || !handled {
		t.Fatalf("expected job artifact resolution, handled=%v err=%v", handled, err)
	}
	digest := sha256.Sum256(payload)
	identity := resolution.SourceIdentity
	if resolution.SHA256 != hex.EncodeToString(digest[:]) || identity == nil || identity.ProviderID != "corp-gitlab" ||
		identity.ProjectID != "42" || identity.CommitSHA != "abc123" || identity.PipelineID != 101 || identity.JobID != 201 ||
		identity.ArtifactPath != "dist/engine.tar.gz" || identity.ExpiresAt == nil || identity.ExpiresAt.Year() != 2999 {
		t.Fatalf("unexpected locked job artifact: %#v", resolution)
	}

	tests := []struct {
		name string
		code string
		edit func(*domain.ComponentSource)
	}{
		{name: "pipeline is not successful", code: "GITLAB_PIPELINE_NOT_SUCCESSFUL", edit: func(*domain.ComponentSource) { pipelineStatus = "failed" }},
		{name: "pipeline commit drift", code: "GITLAB_PIPELINE_COMMIT_MISMATCH", edit: func(value *domain.ComponentSource) { value.CommitSHA = "different" }},
		{name: "pipeline ref drift", code: "GITLAB_PIPELINE_REF_MISMATCH", edit: func(value *domain.ComponentSource) { value.Ref = "release" }},
		{name: "job is not successful", code: "GITLAB_JOB_NOT_SUCCESSFUL", edit: func(*domain.ComponentSource) { jobStatus = "failed" }},
		{name: "job pipeline drift", code: "GITLAB_JOB_PIPELINE_MISMATCH", edit: func(*domain.ComponentSource) { jobPipelineID = 102 }},
		{name: "job commit drift", code: "GITLAB_JOB_COMMIT_MISMATCH", edit: func(*domain.ComponentSource) { jobCommit = "different" }},
		{name: "artifact expired", code: "GITLAB_JOB_ARTIFACT_EXPIRED", edit: func(*domain.ComponentSource) { expiresAt = "2000-01-01T00:00:00Z" }},
		{name: "raw artifact missing", code: "GITLAB_JOB_ARTIFACT_EXPIRED", edit: func(*domain.ComponentSource) { rawStatus = http.StatusNotFound }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pipelineStatus, pipelineSHA, pipelineRef = "success", "abc123", "main"
			jobStatus, jobPipelineID, jobCommit = "success", 101, "abc123"
			expiresAt, rawStatus = "2999-01-01T00:00:00Z", http.StatusOK
			candidate := source
			test.edit(&candidate)
			_, handled, err := store.ResolveArtifactSource(candidate, "1.0.0")
			var appErr *apperr.AppError
			if !handled || !errors.As(err, &appErr) || appErr.Code != test.code {
				t.Fatalf("expected handled %s, got handled=%v err=%v", test.code, handled, err)
			}
		})
	}

	invalidPath := source
	invalidPath.ArtifactPath = "/dist/engine.tar.gz"
	_, handled, err = store.ResolveArtifactSource(invalidPath, "1.0.0")
	if !handled || err == nil || !strings.Contains(err.Error(), "normalized archive path") {
		t.Fatalf("expected non-normalized artifact path rejection, handled=%v err=%v", handled, err)
	}
}

func TestResolveArtifactSourceFromGitLabRejectsWildcard(t *testing.T) {
	store, err := NewStore(config.Config{
		DataDir:              t.TempDir(),
		APIBaseURL:           "http://api.test",
		ArtifactStore:        "local",
		GitLabPackageBaseURL: "https://gitlab.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:       "artifact-repository",
		Repository: "gitlab:42",
		Path:       "engine/{{version}}/engine-*.tar.gz",
	}, "1.2.3")
	if err == nil {
		t.Fatal("expected GitLab wildcard to fail")
	}
	if !resolved {
		t.Fatal("GitLab wildcard is handled by resolver and should return resolved=true with an error")
	}
}

func TestResolveArtifactSourceFromGitLabEnforcesProjectAllowlist(t *testing.T) {
	store, err := NewStore(config.Config{
		DataDir:                      t.TempDir(),
		APIBaseURL:                   "http://api.test",
		ArtifactStore:                "local",
		GitLabPackageBaseURL:         "https://gitlab.example.test",
		GitLabPackageAllowedProjects: []string{"platform/*", "42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:       "artifact-repository",
		Repository: "gitlab:other/private",
		Path:       "engine/{{version}}/engine.tar.gz",
	}, "1.2.3")
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("expected project allowlist rejection, got %v", err)
	}
	if !resolved {
		t.Fatal("GitLab allowlist rejection should be handled by the resolver")
	}
	if !gitLabProjectAllowed("platform%2Fengine", store.gitlabAllowedProjects) {
		t.Fatal("expected encoded project under allowed prefix to pass")
	}
}

func TestResolveArtifactSourceFromGitLabRequiresMatchingSHA256Sidecar(t *testing.T) {
	payload := []byte("verified gitlab package")
	digest := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			_, _ = fmt.Fprintf(w, "%s  engine.tar.gz\n", hex.EncodeToString(digest[:]))
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	store, err := NewStore(config.Config{
		DataDir:                      t.TempDir(),
		APIBaseURL:                   "http://api.test",
		ArtifactStore:                "local",
		GitLabPackageBaseURL:         server.URL,
		GitLabPackageRequireSHA256:   true,
		GitLabPackageAllowedProjects: []string{"42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolution, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:       "artifact-repository",
		Repository: "gitlab:42",
		Path:       "engine/{{version}}/engine.tar.gz",
	}, "1.2.3")
	if err != nil || !resolved {
		t.Fatalf("expected verified GitLab source, resolved=%v err=%v", resolved, err)
	}
	if resolution.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("unexpected verified digest: %s", resolution.SHA256)
	}
}

func TestResolveArtifactSourceFromGitLabRejectsSHA256Mismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			_, _ = fmt.Fprintln(w, strings.Repeat("0", 64), " engine.tar.gz")
			return
		}
		_, _ = w.Write([]byte("tampered package"))
	}))
	defer server.Close()
	store, err := NewStore(config.Config{
		DataDir:                    t.TempDir(),
		APIBaseURL:                 "http://api.test",
		ArtifactStore:              "local",
		GitLabPackageBaseURL:       server.URL,
		GitLabPackageRequireSHA256: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:       "artifact-repository",
		Repository: "gitlab:42",
		Path:       "engine/1.2.3/engine.tar.gz",
	}, "1.2.3")
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch, got %v", err)
	}
	if !resolved {
		t.Fatal("GitLab checksum mismatch should be handled by the resolver")
	}
}

func TestResolveArtifactSourceFromGitLabEnforcesMaximumSize(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("too large"))
	}))
	defer server.Close()
	store, err := NewStore(config.Config{
		DataDir:               t.TempDir(),
		APIBaseURL:            "http://api.test",
		ArtifactStore:         "local",
		GitLabPackageBaseURL:  server.URL,
		GitLabPackageMaxBytes: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:       "artifact-repository",
		Repository: "gitlab:42",
		Path:       "engine/1.2.3/engine.tar.gz",
	}, "1.2.3")
	if err == nil || !strings.Contains(err.Error(), "maximum size") {
		t.Fatalf("expected maximum size rejection, got %v", err)
	}
	if !resolved {
		t.Fatal("GitLab size rejection should be handled by the resolver")
	}
}

func TestGitLabRequestsDoNotForwardTokenAcrossRedirectOrigins(t *testing.T) {
	var redirectedRequests int
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectedRequests++
		if r.Header.Get("PRIVATE-TOKEN") != "" {
			t.Fatal("GitLab token leaked to redirect target")
		}
		_, _ = w.Write([]byte("unexpected"))
	}))
	defer redirectTarget.Close()
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirectTarget.URL+"/stolen", http.StatusFound)
	}))
	defer gitlab.Close()
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: gitlab.URL, GitLabPackageToken: "private-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind: "gitlab-package", Project: "42", PackageName: "engine", PackageVersion: "1.0.0", File: "engine.tar.gz",
	}, "1.0.0")
	if err == nil || !strings.Contains(err.Error(), "redirect changed origin") || !resolved {
		t.Fatalf("expected cross-origin redirect rejection, resolved=%v err=%v", resolved, err)
	}
	if redirectedRequests != 0 {
		t.Fatalf("redirect target received %d requests", redirectedRequests)
	}
}

func TestS3BucketObjectUsesRepositoryOrPathBucket(t *testing.T) {
	store := Store{bucket: "packaging-artifacts"}
	bucket, objectName := store.minioBucketObject("service-artifacts", "Publish/engine/app.tar.gz")
	if bucket != "service-artifacts" || objectName != "Publish/engine/app.tar.gz" {
		t.Fatalf("unexpected repository bucket split: bucket=%s object=%s", bucket, objectName)
	}
	bucket, objectName = store.minioBucketObject("s3", "artifact/Publish/engine/app.tar.gz")
	if bucket != "artifact" || objectName != "Publish/engine/app.tar.gz" {
		t.Fatalf("unexpected path bucket split: bucket=%s object=%s", bucket, objectName)
	}
	bucket, objectName = store.minioBucketObject("s3", "app.tar.gz")
	if bucket != "packaging-artifacts" || objectName != "app.tar.gz" {
		t.Fatalf("unexpected fallback bucket split: bucket=%s object=%s", bucket, objectName)
	}
}

func TestArtifactBackendAndEndpointCompatibility(t *testing.T) {
	for _, value := range []string{"s3", "minio"} {
		backend, err := normalizeArtifactBackend(value)
		if err != nil || backend != "s3" {
			t.Fatalf("normalizeArtifactBackend(%q) = %q, %v", value, backend, err)
		}
	}
	endpoint, secure, err := normalizeS3Endpoint("https://objects.example.test/", false)
	if err != nil || endpoint != "objects.example.test" || !secure {
		t.Fatalf("unexpected HTTPS S3 endpoint: endpoint=%q secure=%v err=%v", endpoint, secure, err)
	}
	endpoint, secure, err = normalizeS3Endpoint("127.0.0.1:9000", false)
	if err != nil || endpoint != "127.0.0.1:9000" || secure {
		t.Fatalf("unexpected HTTP S3 endpoint: endpoint=%q secure=%v err=%v", endpoint, secure, err)
	}
	if _, _, err := normalizeS3Endpoint("https://user:secret@objects.example.test/path", true); err == nil {
		t.Fatal("expected endpoint credentials and path to be rejected")
	}
}

func TestParseS3URIAcceptsCanonicalAndLegacySchemes(t *testing.T) {
	for _, uri := range []string{
		"s3://artifact/releases/engine.tar.gz",
		"minio://artifact/releases/engine.tar.gz",
	} {
		bucket, objectName, err := parseS3URI(uri)
		if err != nil {
			t.Fatalf("parse %s: %v", uri, err)
		}
		if bucket != "artifact" || objectName != "releases/engine.tar.gz" {
			t.Fatalf("unexpected parsed S3 URI %s: bucket=%q object=%q", uri, bucket, objectName)
		}
	}
	for _, uri := range []string{"https://example.test/file", "s3://artifact", "s3://artifact/*.tar.gz"} {
		if _, _, err := parseS3URI(uri); err == nil {
			t.Fatalf("expected invalid S3 URI rejection: %s", uri)
		}
	}
}

func TestParseSHA256Sidecar(t *testing.T) {
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if got := parseSHA256Sidecar(hash + "  engine.tar.gz\n"); got != hash {
		t.Fatalf("unexpected parsed sidecar hash: %s", got)
	}
	if got := parseSHA256Sidecar("not-a-sha engine.tar.gz"); got != "" {
		t.Fatalf("invalid sidecar should not parse: %s", got)
	}
}

func TestAuditArchiveStoragePolicyMapsS3RetentionAndLegalHold(t *testing.T) {
	store := Store{
		backend:                   "s3",
		auditArchiveRetentionMode: "COMPLIANCE",
		auditArchiveRetentionDays: 365,
		auditArchiveLegalHold:     true,
	}
	now := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	policy := store.AuditArchiveStoragePolicy(now)
	if policy.RetentionMode != "COMPLIANCE" || policy.RetainUntil == nil {
		t.Fatalf("expected compliance retention policy, got %#v", policy)
	}
	if !policy.RetainUntil.Equal(now.Add(365 * 24 * time.Hour)) {
		t.Fatalf("unexpected retain-until: %s", policy.RetainUntil)
	}
	if policy.LegalHold != "ON" {
		t.Fatalf("expected legal hold ON, got %#v", policy)
	}
	options := store.auditArchivePutOptions("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", policy)
	if options.Mode != minio.Compliance || !options.RetainUntilDate.Equal(*policy.RetainUntil) || options.LegalHold != minio.LegalHoldEnabled {
		t.Fatalf("unexpected put options: %#v", options)
	}
}

func TestAuditArchiveStoragePolicyIsEmptyForLocalStore(t *testing.T) {
	store := Store{
		backend:                   "local",
		auditArchiveRetentionMode: "COMPLIANCE",
		auditArchiveRetentionDays: 365,
		auditArchiveLegalHold:     true,
	}
	policy := store.AuditArchiveStoragePolicy(time.Now().UTC())
	if policy.RetentionMode != "" || policy.RetainUntil != nil || policy.LegalHold != "" {
		t.Fatalf("local store must not claim object-lock policy, got %#v", policy)
	}
}

func TestSaveReleaseEvidenceArchiveUsesSeparateLocalPath(t *testing.T) {
	store, err := NewStore(config.Config{
		DataDir:       t.TempDir(),
		APIBaseURL:    "http://api.test",
		ArtifactStore: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	uri, err := store.SaveReleaseEvidenceArchive(digest, []byte(`{"schemaVersion":"packaging.release.evidence/v1"}`), domain.AuditArchiveStoragePolicy{})
	if err != nil {
		t.Fatal(err)
	}

	if uri != "local-release-evidence://sha256/"+digest+".json" {
		t.Fatalf("unexpected release evidence uri: %s", uri)
	}
	if _, err := os.Stat(filepath.Join(store.dataDir, "release-evidence", "sha256", digest+".json")); err != nil {
		t.Fatalf("release evidence archive was not persisted: %v", err)
	}
}

func TestResolveArtifactSourceWithRustFSIntegration(t *testing.T) {
	if os.Getenv("PACKAGING_RUSTFS_INTEGRATION") != "1" {
		t.Skip("set PACKAGING_RUSTFS_INTEGRATION=1 to run against an S3-compatible RustFS endpoint")
	}
	endpoint := envOr("RUSTFS_ENDPOINT", "127.0.0.1:9000")
	accessKey := envOr("RUSTFS_ACCESS_KEY", "rustfsadmin")
	secretKey := envOr("RUSTFS_SECRET_KEY", "rustfsadmin")
	bucket := envOr("RUSTFS_BUCKET", fmt.Sprintf("packaging-it-%d", time.Now().UnixNano()))

	store, err := NewStore(config.Config{
		DataDir:       t.TempDir(),
		APIBaseURL:    "http://api.test",
		ArtifactStore: "s3",
		S3Endpoint:    endpoint,
		S3AccessKey:   accessKey,
		S3SecretKey:   secretKey,
		S3Bucket:      bucket,
		S3UseSSL:      envBool("RUSTFS_USE_SSL", false),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	oldKey := "Publish/engine/1.2.3/engine-old.tar.gz"
	newKey := "Publish/engine/1.2.3/engine-new.tar.gz"
	oldPayload := []byte("old rustfs artifact")
	newPayload := []byte("new rustfs artifact")
	if _, err := store.minioClient.PutObject(ctx, bucket, oldKey, bytes.NewReader(oldPayload), int64(len(oldPayload)), minio.PutObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := store.minioClient.PutObject(ctx, bucket, newKey, bytes.NewReader(newPayload), int64(len(newPayload)), minio.PutObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(newPayload)
	sidecar := []byte(hex.EncodeToString(hash[:]) + "  engine-new.tar.gz\n")
	if _, err := store.minioClient.PutObject(ctx, bucket, newKey+".sha256", bytes.NewReader(sidecar), int64(len(sidecar)), minio.PutObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.minioClient.RemoveObject(ctx, bucket, oldKey, minio.RemoveObjectOptions{})
		_ = store.minioClient.RemoveObject(ctx, bucket, newKey, minio.RemoveObjectOptions{})
		_ = store.minioClient.RemoveObject(ctx, bucket, newKey+".sha256", minio.RemoveObjectOptions{})
	})

	resolution, resolved, err := store.ResolveArtifactSource(domain.ComponentSource{
		Kind:       "artifact-repository",
		Repository: bucket,
		Path:       "Publish/engine/{{version}}/engine-*.tar.gz",
	}, "1.2.3")
	if !resolved || err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous RustFS wildcard rejection, resolved=%v err=%v", resolved, err)
	}
	resolution, resolved, err = store.ResolveArtifactSource(domain.ComponentSource{
		Kind: "artifact-repository", Repository: bucket, Path: newKey,
	}, "1.2.3")
	if err != nil || !resolved {
		t.Fatalf("exact RustFS artifact failed, resolved=%v err=%v", resolved, err)
	}
	if resolution.URI != "s3://"+bucket+"/"+newKey {
		t.Fatalf("unexpected RustFS resolved uri: %s", resolution.URI)
	}
	if resolution.SHA256 != hex.EncodeToString(hash[:]) {
		t.Fatalf("unexpected RustFS resolved sha256: %s", resolution.SHA256)
	}
}

func TestAuditArchiveObjectLockWithRustFSIntegration(t *testing.T) {
	if os.Getenv("PACKAGING_RUSTFS_OBJECT_LOCK_INTEGRATION") != "1" {
		t.Skip("set PACKAGING_RUSTFS_OBJECT_LOCK_INTEGRATION=1 to run against an S3-compatible object-lock bucket")
	}
	endpoint := envOr("RUSTFS_ENDPOINT", "127.0.0.1:9000")
	accessKey := envOr("RUSTFS_ACCESS_KEY", "rustfsadmin")
	secretKey := envOr("RUSTFS_SECRET_KEY", "rustfsadmin")
	bucket := envOr("RUSTFS_BUCKET", fmt.Sprintf("packaging-lock-%d", time.Now().UnixNano()))

	store, err := NewStore(config.Config{
		DataDir:                   t.TempDir(),
		APIBaseURL:                "http://api.test",
		ArtifactStore:             "s3",
		S3Endpoint:                endpoint,
		S3AccessKey:               accessKey,
		S3SecretKey:               secretKey,
		S3Bucket:                  bucket,
		S3UseSSL:                  envBool("RUSTFS_USE_SSL", false),
		AuditArchiveRetentionMode: envOr("RUSTFS_OBJECT_LOCK_RETENTION_MODE", "GOVERNANCE"),
		AuditArchiveRetentionDays: envInt("RUSTFS_OBJECT_LOCK_RETENTION_DAYS", 1),
		AuditArchiveLegalHold:     envBool("RUSTFS_OBJECT_LOCK_LEGAL_HOLD", true),
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	now := time.Now().UTC()
	policy := store.AuditArchiveStoragePolicy(now)
	uri, err := store.SaveAuditArchive(digest, []byte(`{"schemaVersion":"test"}`), policy)
	if err != nil {
		t.Fatal(err)
	}
	if uri != "s3://"+bucket+"/audit-archives/sha256/"+digest+".json" {
		t.Fatalf("unexpected archive uri: %s", uri)
	}
	mode, retainUntil, err := store.minioClient.GetObjectRetention(context.Background(), bucket, auditArchiveObjectName(digest), "")
	if err != nil {
		t.Fatal(err)
	}
	expectedMode := minio.RetentionMode(envOr("RUSTFS_OBJECT_LOCK_RETENTION_MODE", "GOVERNANCE"))
	if mode == nil || *mode != expectedMode || retainUntil == nil || retainUntil.Before(now) {
		t.Fatalf("unexpected object retention: mode=%v retainUntil=%v", mode, retainUntil)
	}
	legalHold, err := store.minioClient.GetObjectLegalHold(context.Background(), bucket, auditArchiveObjectName(digest), minio.GetObjectLegalHoldOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if envBool("RUSTFS_OBJECT_LOCK_LEGAL_HOLD", true) && (legalHold == nil || *legalHold != minio.LegalHoldEnabled) {
		t.Fatalf("unexpected legal hold: %v", legalHold)
	}
}

func envOr(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value == "true" || value == "1" || value == "yes"
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	var parsed int
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
