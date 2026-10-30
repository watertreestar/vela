package api

import (
	"net/http"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestRetryArchivesPreviousOutputAndAcceptsNewAttempt(t *testing.T) {
	for _, state := range []string{domain.BuildFailed, domain.BuildCanceled} {
		t.Run(state, func(t *testing.T) {
			store, _ := newTestServerStore(t)
			artifacts, err := artifact.NewStore(config.Config{DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local"})
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			old := saveTestUpload(t, artifacts, store, "old.tar.gz", []byte("old"))
			build := domain.Build{ID: "retry-output", ProductID: "lsap", Target: "linux", Status: state, Attempt: 1, RunnerID: "old-runner", ArtifactUploadID: old.ID, ChecksumUploadID: "old-checksum", ArtifactURI: old.URI, DownloadURL: old.DownloadURL, ArtifactSHA256: old.SHA256, ArtifactSize: old.Size, ArtifactVerifiedAt: &now, ArtifactVerificationStatus: "verified", ValidatedAt: &now, CanceledAt: &now, CreatedAt: now, UpdatedAt: now}
			if err := store.SaveBuild(build); err != nil {
				t.Fatal(err)
			}
			server := NewServerWithAuth(store, &fakeScheduler{}, artifacts, testAuthConfig()).Routes()
			response := doRequestWithHeaders(t, server, http.MethodPost, "/api/builds/retry-output/retry", `{}`, bearer("operator-token"))
			assertStatus(t, response, http.StatusOK)
			current, err := store.ReadBuild(build.ID)
			if err != nil {
				t.Fatal(err)
			}
			if current.Attempt != 2 || current.ArtifactUploadID != "" || current.ChecksumUploadID != "" || current.ArtifactURI != "" || current.DownloadURL != "" || current.ArtifactSHA256 != "" || current.ArtifactSize != 0 || current.ArtifactVerifiedAt != nil || current.ArtifactVerificationStatus != "" || current.ValidatedAt != nil || current.CanceledAt != nil {
				t.Fatalf("retry retained old output or validation: %#v", current)
			}
			if len(current.AttemptHistory) != 1 || current.AttemptHistory[0].ArtifactUploadID != old.ID || current.AttemptHistory[0].Status != state || current.AttemptHistory[0].RunnerID != "old-runner" || current.AttemptHistory[0].ArtifactSHA256 != old.SHA256 {
				t.Fatalf("missing previous attempt evidence: %#v", current.AttemptHistory)
			}
			if _, err := store.ReadUpload(old.ID); err != nil {
				t.Fatalf("retry removed old upload: %v", err)
			}
			headers := runnerExecutionHeaders(t, current, time.Now().UTC())
			response = doRequestWithHeaders(t, server, http.MethodPost, "/api/runner/tasks/retry-output/claim", `{}`, headers)
			assertStatus(t, response, http.StatusOK)
			response = runnerMultipartRequest(t, server, "/api/runner/tasks/retry-output/artifacts/final", "new.tar.gz", []byte("new"), headers)
			assertStatus(t, response, http.StatusCreated)
		})
	}
}

func TestPrepareDispatchDoesNotArchiveFirstOrConflictingAttempt(t *testing.T) {
	store, _ := newTestServerStore(t)
	build := domain.Build{ID: "first-dispatch", Status: domain.BuildPendingApproval, Target: "linux"}
	if err := store.SaveBuild(build); err != nil {
		t.Fatal(err)
	}
	server := NewServer(store, &fakeScheduler{}, nil)
	first, _, err := server.prepareDispatch(build.ID, domain.BuildPendingApproval)
	if err != nil {
		t.Fatal(err)
	}
	if first.Attempt != 1 || len(first.AttemptHistory) != 0 {
		t.Fatalf("unexpected first attempt: %#v", first)
	}
	if _, _, err := server.prepareDispatch(build.ID, domain.BuildPendingApproval); err == nil {
		t.Fatal("expected conflict")
	}
	current, err := store.ReadBuild(build.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Attempt != 1 || len(current.AttemptHistory) != 0 {
		t.Fatal("conflicting dispatch mutated history")
	}
}
