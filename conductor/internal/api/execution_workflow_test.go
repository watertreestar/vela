package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestAuthDisabledLegacyClaimAcceptsNoAuthorizationOrCapability(t *testing.T) {
	store, _ := newTestServerStore(t)
	now := time.Now().UTC()
	build := domain.Build{ID: "legacy-local", ProductID: "lsap", Target: "linux", Status: domain.BuildQueued, CreatedAt: now, UpdatedAt: now}
	if err := store.SaveBuild(build); err != nil {
		t.Fatal(err)
	}

	response := doRequest(t, NewServer(store, &fakeScheduler{}, nil).Routes(), http.MethodPost, "/api/runner/tasks/claim", `{"runnerId":"local-runner","target":"linux"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("expected auth-disabled legacy claim without authorization or capability, got %d: %s", response.Code, response.Body.String())
	}
	var claimed domain.Build
	decodeJSON(t, response, &claimed)
	if claimed.ID != build.ID || claimed.RunnerID != "local-runner" || claimed.Status != domain.BuildRunning {
		t.Fatalf("unexpected legacy claim result: %#v", claimed)
	}
}

func TestAuthEnabledExecutionAuthorizationFencesBuildAndClaims(t *testing.T) {
	store, _ := newTestServerStore(t)
	now := time.Now().UTC()
	expires := now.Add(time.Hour)
	first := domain.Build{ID: "execution-a", ProductID: "lsap", Target: "linux", Status: domain.BuildQueued, Attempt: 1, RunnerID: "nomad-execution-a-a1", ExecutionJTI: "jti-a", ExecutionExpiresAt: &expires, CreatedAt: now, UpdatedAt: now}
	second := first
	second.ID, second.RunnerID, second.ExecutionJTI = "execution-b", "nomad-execution-b-a1", "jti-b"
	for _, build := range []domain.Build{first, second} {
		if err := store.SaveBuild(build); err != nil {
			t.Fatal(err)
		}
	}
	server := NewServerWithAuth(store, &fakeScheduler{}, nil, testAuthConfig()).Routes()
	issue := func(build domain.Build) string {
		token, err := issueExecutionCapability("test-runner-execution-key", domain.ExecutionClaims{BuildID: build.ID, Attempt: build.Attempt, Target: build.Target, RunnerID: build.RunnerID, JTI: build.ExecutionJTI, IssuedAt: now.Add(-time.Minute), ExpiresAt: expires})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	headers := bearer("runner-token")
	headers["X-Runner-Execution"] = issue(first)
	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/runner/tasks/execution-b/claim", `{}`, headers)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected cross-build capability rejection, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/runner/tasks/execution-a/claim", `{"runnerId":"untrusted","target":"windows"}`, headers)
	if response.Code != http.StatusOK {
		t.Fatalf("expected exact capability claim, got %d: %s", response.Code, response.Body.String())
	}
	var claimed domain.Build
	decodeJSON(t, response, &claimed)
	if claimed.RunnerID != first.RunnerID || claimed.Status != domain.BuildRunning {
		t.Fatalf("claim trusted body instead of capability: %#v", claimed)
	}
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/builds/execution-a/logs", `{"source":"forged","message":"ok"}`, headers)
	if response.Code != http.StatusOK {
		t.Fatalf("expected authorized log, got %d: %s", response.Code, response.Body.String())
	}
	updated, err := store.ReadBuild(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Logs[len(updated.Logs)-1].Source != first.RunnerID {
		t.Fatalf("log source trusted request body: %#v", updated.Logs)
	}
	updated.ExecutionJTI = "fenced"
	if err := store.SaveBuild(updated); err != nil {
		t.Fatal(err)
	}
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/runner/tasks/execution-a/heartbeat", `{}`, headers)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected JTI fence rejection, got %d: %s", response.Code, response.Body.String())
	}
}

func TestAuthEnabledRunnerDownloadsLockedLocalUploadWithFilenameURI(t *testing.T) {
	store, _ := newTestServerStore(t)
	dataDir := t.TempDir()
	artifacts, err := artifact.NewStore(config.Config{DataDir: dataDir, APIBaseURL: "http://api.test", ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServerWithAuth(store, &fakeScheduler{}, artifacts, testAuthConfig()).Routes()
	uploadResponse := uploadRequestWithFieldsAndHeaders(t, server, "component.bin", "component-data", nil, bearer("operator-token"))
	if uploadResponse.Code != http.StatusCreated {
		t.Fatalf("expected upload status 201, got %d: %s", uploadResponse.Code, uploadResponse.Body.String())
	}
	var upload domain.UploadRecord
	decodeJSON(t, uploadResponse, &upload)

	now := time.Now().UTC()
	expires := now.Add(time.Hour)
	build := domain.Build{
		ID: "locked-local-input", ProductID: "lsap", Target: "windows", Status: domain.BuildRunning,
		Attempt: 1, RunnerID: "nomad-locked-local-input-a1", ExecutionJTI: "locked-local-jti", ExecutionExpiresAt: &expires,
		BuildLock: domain.BuildLock{Components: []domain.ResolvedComponent{{
			ID: "ui", Type: "archive", URI: upload.URI, SHA256: upload.SHA256, Required: true,
			Source: domain.ComponentSource{Kind: "manual-upload", UploadID: upload.ID},
		}}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.SaveBuild(build); err != nil {
		t.Fatal(err)
	}
	capability, err := issueExecutionCapability("test-runner-execution-key", domain.ExecutionClaims{
		BuildID: build.ID, Attempt: build.Attempt, Target: build.Target, RunnerID: build.RunnerID,
		JTI: build.ExecutionJTI, IssuedAt: now.Add(-time.Minute), ExpiresAt: expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	headers := bearer("runner-token")
	headers["X-Runner-Execution"] = capability
	response := doRequestWithHeaders(t, server, http.MethodGet, "/api/runner/tasks/"+build.ID+"/inputs/"+upload.ID+"/download", "", headers)
	if response.Code != http.StatusOK || response.Body.String() != "component-data" {
		t.Fatalf("expected locked local upload download, got %d: %s", response.Code, response.Body.String())
	}
}

func TestAuthEnabledRunnerDownloadsLockedGitLabComponentThroughConductor(t *testing.T) {
	payload := []byte("private GitLab component")
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/projects/42/packages/generic/engine/2.3.1/engine.tar.gz" {
			t.Fatalf("unexpected GitLab path: %s", r.URL.Path)
		}
		if r.Header.Get("PRIVATE-TOKEN") != "conductor-only-token" {
			t.Fatalf("GitLab token missing from Conductor request")
		}
		_, _ = w.Write(payload)
	}))
	defer gitlab.Close()

	store, _ := newTestServerStore(t)
	artifacts, err := artifact.NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: gitlab.URL, GitLabPackageToken: "conductor-only-token", GitLabProviderID: "corp-gitlab",
	})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServerWithAuth(store, &fakeScheduler{}, artifacts, testAuthConfig()).Routes()
	now := time.Now().UTC()
	expires := now.Add(time.Hour)
	digest := sha256.Sum256(payload)
	build := domain.Build{
		ID: "locked-gitlab-input", ProductID: "lsap", Target: "linux", Status: domain.BuildRunning,
		Attempt: 1, RunnerID: "nomad-locked-gitlab-input-a1", ExecutionJTI: "locked-gitlab-jti", ExecutionExpiresAt: &expires,
		BuildLock: domain.BuildLock{Components: []domain.ResolvedComponent{{
			ID: "engine", Type: "archive", URI: gitlab.URL + "/api/v4/projects/42/packages/generic/engine/2.3.1/engine.tar.gz",
			SHA256: hex.EncodeToString(digest[:]), Required: true,
			Source:         domain.ComponentSource{Kind: "gitlab-package", ProviderID: "corp-gitlab", Project: "42", PackageName: "engine", PackageVersion: "2.3.1", File: "engine.tar.gz"},
			SourceIdentity: &domain.ComponentSourceIdentity{ProviderID: "corp-gitlab", ProjectID: "42", PackageName: "engine", PackageVersion: "2.3.1", File: "engine.tar.gz"},
		}}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.SaveBuild(build); err != nil {
		t.Fatal(err)
	}
	capability, err := issueExecutionCapability("test-runner-execution-key", domain.ExecutionClaims{
		BuildID: build.ID, Attempt: build.Attempt, Target: build.Target, RunnerID: build.RunnerID,
		JTI: build.ExecutionJTI, IssuedAt: now.Add(-time.Minute), ExpiresAt: expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	headers := bearer("runner-token")
	headers["X-Runner-Execution"] = capability
	response := doRequestWithHeaders(t, server, http.MethodGet, "/api/runner/tasks/"+build.ID+"/components/engine/download", "", headers)
	if response.Code != http.StatusOK || response.Body.String() != string(payload) {
		t.Fatalf("expected proxied GitLab component, got %d: %s", response.Code, response.Body.String())
	}
	build.BuildLock.Components[0].SHA256 = strings.Repeat("0", 64)
	if err := store.SaveBuild(build); err != nil {
		t.Fatal(err)
	}
	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/runner/tasks/"+build.ID+"/components/engine/download", "", headers)
	if response.Code != http.StatusBadGateway || strings.Contains(response.Body.String(), string(payload)) {
		t.Fatalf("expected changed component rejection without payload, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/runner/tasks/"+build.ID+"/components/missing/download", "", headers)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected unlocked component rejection, got %d: %s", response.Code, response.Body.String())
	}
}

func TestAuthEnabledRunnerDownloadsLockedGitLabJobArtifactThroughConductor(t *testing.T) {
	payload := []byte("private GitLab job artifact")
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/projects/42/jobs/201/artifacts/dist/engine.tar.gz" {
			t.Fatalf("unexpected GitLab path: %s", r.URL.Path)
		}
		if r.Header.Get("PRIVATE-TOKEN") != "conductor-only-token" {
			t.Fatal("GitLab token missing from Conductor request")
		}
		_, _ = w.Write(payload)
	}))
	defer gitlab.Close()

	store, _ := newTestServerStore(t)
	artifacts, err := artifact.NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: gitlab.URL, GitLabPackageToken: "conductor-only-token", GitLabProviderID: "corp-gitlab",
	})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServerWithAuth(store, &fakeScheduler{}, artifacts, testAuthConfig()).Routes()
	now := time.Now().UTC()
	executionExpires := now.Add(time.Hour)
	artifactExpires := now.Add(24 * time.Hour)
	digest := sha256.Sum256(payload)
	build := domain.Build{
		ID: "locked-gitlab-job-input", ProductID: "lsap", Target: "linux", Status: domain.BuildRunning,
		Attempt: 1, RunnerID: "nomad-locked-gitlab-job-input-a1", ExecutionJTI: "locked-gitlab-job-jti", ExecutionExpiresAt: &executionExpires,
		BuildLock: domain.BuildLock{Components: []domain.ResolvedComponent{{
			ID: "engine", Type: "archive", URI: gitlab.URL + "/api/v4/projects/42/jobs/201/artifacts/dist/engine.tar.gz",
			SHA256: hex.EncodeToString(digest[:]), Required: true,
			Source: domain.ComponentSource{
				Kind: "gitlab-job-artifact", ProviderID: "corp-gitlab", Project: "42", CommitSHA: "abc123", PipelineID: 101, JobID: 201, ArtifactPath: "dist/engine.tar.gz",
			},
			SourceIdentity: &domain.ComponentSourceIdentity{
				ProviderID: "corp-gitlab", ProjectID: "42", CommitSHA: "abc123", PipelineID: 101, JobID: 201,
				File: "dist/engine.tar.gz", ArtifactPath: "dist/engine.tar.gz", ExpiresAt: &artifactExpires,
			},
		}}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.SaveBuild(build); err != nil {
		t.Fatal(err)
	}
	capability, err := issueExecutionCapability("test-runner-execution-key", domain.ExecutionClaims{
		BuildID: build.ID, Attempt: build.Attempt, Target: build.Target, RunnerID: build.RunnerID,
		JTI: build.ExecutionJTI, IssuedAt: now.Add(-time.Minute), ExpiresAt: executionExpires,
	})
	if err != nil {
		t.Fatal(err)
	}
	headers := bearer("runner-token")
	headers["X-Runner-Execution"] = capability
	response := doRequestWithHeaders(t, server, http.MethodGet, "/api/runner/tasks/"+build.ID+"/components/engine/download", "", headers)
	if response.Code != http.StatusOK || response.Body.String() != string(payload) {
		t.Fatalf("expected proxied GitLab job artifact, got %d: %s", response.Code, response.Body.String())
	}
}
