package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func seedRunningBuildForCleanup(t *testing.T, st interface {
	SaveBuild(domain.Build) error
}, build domain.Build) domain.Build {
	t.Helper()
	now := time.Now().UTC()
	if build.CreatedAt.IsZero() {
		build.CreatedAt = now
	}
	if build.UpdatedAt.IsZero() {
		build.UpdatedAt = now
	}
	if err := st.SaveBuild(build); err != nil {
		t.Fatal(err)
	}
	return build
}

func TestCompleteRunnerTaskCleansJobVariableOnAllTerminalPaths(t *testing.T) {
	t.Run("succeeded", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		sched := &fakeScheduler{}
		handler := NewServer(st, sched, nil).Routes()
		seedRunningBuildForCleanup(t, st, domain.Build{
			ID:         "build-clean-ok",
			ProductID:  "lsap",
			Target:     "linux",
			Profile:    "qa",
			Version:    "1.0.0",
			Status:     domain.BuildRunning,
			NomadJobID: "pkg-lsap-build-clean-ok-a1",
		})

		resp := doRequest(t, handler, http.MethodPost, "/api/runner/tasks/build-clean-ok/complete", `{"status":"succeeded","artifactUri":"s3://bucket/out.tar.gz"}`)
		assertStatus(t, resp, http.StatusOK)
		if len(sched.cleaned) != 1 || sched.cleaned[0] != "pkg-lsap-build-clean-ok-a1" {
			t.Fatalf("expected CleanupJobVariable on build succeeded, got %#v", sched.cleaned)
		}
	})

	t.Run("failed", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		sched := &fakeScheduler{}
		handler := NewServer(st, sched, nil).Routes()
		seedRunningBuildForCleanup(t, st, domain.Build{
			ID:         "build-clean-fail",
			ProductID:  "lsap",
			Target:     "linux",
			Profile:    "qa",
			Version:    "1.0.0",
			Status:     domain.BuildRunning,
			NomadJobID: "pkg-lsap-build-clean-fail-a1",
		})

		resp := doRequest(t, handler, http.MethodPost, "/api/runner/tasks/build-clean-fail/complete", `{"status":"failed","error":"packaging failed"}`)
		assertStatus(t, resp, http.StatusOK)
		if len(sched.cleaned) != 1 || sched.cleaned[0] != "pkg-lsap-build-clean-fail-a1" {
			t.Fatalf("expected CleanupJobVariable on build failed, got %#v", sched.cleaned)
		}
	})

	t.Run("windows_signing_integrity_failure", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		sched := &fakeScheduler{}
		handler := NewServer(st, sched, nil).Routes()
		seedRunningBuildForCleanup(t, st, domain.Build{
			ID:                      "build-clean-sign-fail",
			ProductID:               "lsap",
			Target:                  "windows",
			Profile:                 "qa",
			Version:                 "1.0.0",
			Status:                  domain.BuildRunning,
			NomadJobID:              "pkg-lsap-build-clean-sign-fail-a1",
			WindowsSigningRequested: true,
		})

		resp := doRequest(t, handler, http.MethodPost, "/api/runner/tasks/build-clean-sign-fail/complete", `{"status":"succeeded","windowsSigned":false}`)
		assertStatus(t, resp, http.StatusUnprocessableEntity)
		if len(sched.cleaned) != 1 || sched.cleaned[0] != "pkg-lsap-build-clean-sign-fail-a1" {
			t.Fatalf("expected CleanupJobVariable on signing integrity failure, got %#v", sched.cleaned)
		}
	})

	t.Run("repackage_integrity_mismatch", func(t *testing.T) {
		st := releaseTestStore(t)
		release := releaseTestFixture(t, st, "beta", []string{"linux"})
		artifacts, err := artifact.NewStore(config.Config{DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local"})
		if err != nil {
			t.Fatal(err)
		}
		sched := &fakeScheduler{}
		s := NewServerWithOptions(st, sched, artifacts, ServerOptions{Auth: testAuthConfig(), RunnerExecutionHMACKey: "test-runner-execution-key"})
		started := releaseTestRequest(s, http.MethodPost, "/repackage", `{"expectedRevision":1}`, authPrincipal{ID: "qa", Role: roleQA}, s.repackageProductRelease)
		assertStatus(t, started, http.StatusAccepted)
		current, err := st.ReadProductRelease(release.ID)
		if err != nil {
			t.Fatal(err)
		}
		build, err := st.ReadBuild(current.BoundBuilds[0].RepackagedBuildID)
		if err != nil {
			t.Fatal(err)
		}
		headers := runnerExecutionHeaders(t, build, time.Now().UTC())
		handler := s.Routes()
		prefix := "/api/runner/tasks/" + build.ID
		assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPost, prefix+"/claim", `{}`, headers), http.StatusOK)
		payload := []byte("repackage payload bytes")
		assertStatus(t, runnerMultipartRequest(t, handler, prefix+"/artifacts/final", "release.tar.gz", payload, headers), http.StatusCreated)
		digest := sha256.Sum256(payload)
		assertStatus(t, runnerMultipartRequest(t, handler, prefix+"/artifacts/checksum", "release.tar.gz.sha256", []byte(hex.EncodeToString(digest[:])+"  release.tar.gz\n"), headers), http.StatusCreated)

		forged, err := json.Marshal(domain.RunnerCompleteRequest{
			Status:            domain.BuildSucceeded,
			BuildLockHash:     strings.Repeat("0", 64),
			ReleaseDocsSHA256: build.ReleaseDocsSHA256,
			SmokeVerified:     true,
		})
		if err != nil {
			t.Fatal(err)
		}
		resp := doRequestWithHeaders(t, handler, http.MethodPost, prefix+"/complete", string(forged), headers)
		assertStatus(t, resp, http.StatusUnprocessableEntity)
		if len(sched.cleaned) != 1 || sched.cleaned[0] != build.NomadJobID {
			t.Fatalf("expected CleanupJobVariable(%q) on repackage integrity mismatch, got %#v", build.NomadJobID, sched.cleaned)
		}
	})

	t.Run("cleanup_error_is_best_effort", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		sched := &fakeScheduler{cleanupErr: errors.New("nomad temporarily unreachable")}
		handler := NewServer(st, sched, nil).Routes()
		seedRunningBuildForCleanup(t, st, domain.Build{
			ID:         "build-clean-best-effort",
			ProductID:  "lsap",
			Target:     "linux",
			Profile:    "qa",
			Version:    "1.0.0",
			Status:     domain.BuildRunning,
			NomadJobID: "pkg-lsap-build-clean-best-effort-a1",
		})

		resp := doRequest(t, handler, http.MethodPost, "/api/runner/tasks/build-clean-best-effort/complete", `{"status":"succeeded","artifactUri":"s3://bucket/out.tar.gz"}`)
		assertStatus(t, resp, http.StatusOK)
		if len(sched.cleaned) != 1 || sched.cleaned[0] != "pkg-lsap-build-clean-best-effort-a1" {
			t.Fatalf("expected best-effort CleanupJobVariable call, got %#v", sched.cleaned)
		}
	})
}

func TestRetryBuildStopsSubmittedJobWhenUpdateBuildFails(t *testing.T) {
	st, _ := newTestServerStore(t)
	build := seedRunningBuildForCleanup(t, st, domain.Build{
		ID:        "build-retry-rollback",
		ProductID: "lsap",
		Target:    "linux",
		Profile:   "qa",
		Version:   "1.0.0",
		Status:    domain.BuildFailed,
		Attempt:   1,
	})

	sched := &fakeScheduler{
		onSubmit: func(prepared domain.Build, _ string) {
			// Simulate concurrent supersede between Submit and UpdateBuild so UpdateBuild fails with conflict.
			_, _ = st.UpdateBuild(prepared.ID, func(current *domain.Build) error {
				current.Status = domain.BuildCanceled
				return nil
			})
		},
	}
	handler := NewServer(st, sched, nil).Routes()

	resp := doRequest(t, handler, http.MethodPost, "/api/builds/"+build.ID+"/retry", "")
	if resp.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict when retry dispatch is superseded, got %d: %s", resp.Code, resp.Body.String())
	}
	if len(sched.submitted) != 1 {
		t.Fatalf("expected 1 Submit call, got %#v", sched.submitted)
	}
	expectedJobID := "job-" + build.ID
	if len(sched.stopped) != 1 || sched.stopped[0] != expectedJobID {
		t.Fatalf("expected Stop(%q) rollback when UpdateBuild fails after Submit, got %#v", expectedJobID, sched.stopped)
	}
}

func TestUpdateAuthSettingsRequiresRunnerTokenWhenNotDryRun(t *testing.T) {
	t.Run("non_dry_run_rejects_missing_runner_token", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		bootstrap := AuthConfig{
			Enabled:    false,
			AdminToken: "admin-token",
		}
		manager, err := NewAuthManager(bootstrap, nil)
		if err != nil {
			t.Fatal(err)
		}
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{
			Auth:                   bootstrap,
			AuthManager:            manager,
			RunnerExecutionHMACKey: "execution-key",
			DryRun:                 false,
		}).Routes()

		resp := doRequest(t, handler, http.MethodPut, "/api/settings/auth", `{"enabled":true}`)
		if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "AUTH_SETTINGS_INVALID") {
			t.Fatalf("expected 400 AUTH_SETTINGS_INVALID when AuthRunnerToken is missing and DryRun=false, got %d: %s", resp.Code, resp.Body.String())
		}
		if manager.Snapshot().Enabled {
			t.Fatal("failed auth update must not enable auth")
		}
	})

	t.Run("dry_run_allows_missing_runner_token", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		bootstrap := AuthConfig{
			Enabled:    false,
			AdminToken: "admin-token",
		}
		manager, err := NewAuthManager(bootstrap, nil)
		if err != nil {
			t.Fatal(err)
		}
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{
			Auth:                   bootstrap,
			AuthManager:            manager,
			RunnerExecutionHMACKey: "execution-key",
			DryRun:                 true,
		}).Routes()

		resp := doRequest(t, handler, http.MethodPut, "/api/settings/auth", `{"enabled":true}`)
		assertStatus(t, resp, http.StatusOK)
		if !manager.Snapshot().Enabled {
			t.Fatal("expected auth to be enabled in DryRun mode")
		}
	})

	t.Run("non_dry_run_succeeds_with_runner_token", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		bootstrap := AuthConfig{
			Enabled:     false,
			AdminToken:  "admin-token",
			RunnerToken: "runner-token",
		}
		manager, err := NewAuthManager(bootstrap, nil)
		if err != nil {
			t.Fatal(err)
		}
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{
			Auth:                   bootstrap,
			AuthManager:            manager,
			RunnerExecutionHMACKey: "execution-key",
			DryRun:                 false,
		}).Routes()

		resp := doRequest(t, handler, http.MethodPut, "/api/settings/auth", `{"enabled":true}`)
		assertStatus(t, resp, http.StatusOK)
		if !manager.Snapshot().Enabled {
			t.Fatal("expected auth to be enabled when AuthRunnerToken is configured")
		}
	})
}
