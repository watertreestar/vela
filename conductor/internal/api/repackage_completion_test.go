package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/nomad"
)

func TestRunnerRepackageCompletionRejectsForgedEvidenceAndPersistsFailure(t *testing.T) {
	for _, forged := range []string{"lock", "documents", "smoke", "valid"} {
		t.Run(forged, func(t *testing.T) {
			st := releaseTestStore(t)
			release := releaseTestFixture(t, st, "beta", []string{"linux"})
			artifacts, err := artifact.NewStore(config.Config{DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local"})
			if err != nil {
				t.Fatal(err)
			}
			s := NewServerWithOptions(st, nomad.DryRunScheduler{}, artifacts, ServerOptions{Auth: testAuthConfig(), RunnerExecutionHMACKey: "test-runner-execution-key"})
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
			hash, err := domain.CanonicalBuildLockHash(build.BuildLock)
			if err != nil {
				t.Fatal(err)
			}
			if build.BuildLockHash != hash {
				t.Fatal("runner payload lacks expected canonical lock hash")
			}
			headers := runnerExecutionHeaders(t, build, time.Now().UTC())
			handler := s.Routes()
			prefix := "/api/runner/tasks/" + build.ID
			assertStatus(t, doRequestWithHeaders(t, handler, http.MethodPost, prefix+"/claim", `{}`, headers), http.StatusOK)
			payload := []byte("real final package bytes")
			assertStatus(t, runnerMultipartRequest(t, handler, prefix+"/artifacts/final", "release.tar.gz", payload, headers), http.StatusCreated)
			digest := sha256.Sum256(payload)
			assertStatus(t, runnerMultipartRequest(t, handler, prefix+"/artifacts/checksum", "release.tar.gz.sha256", []byte(hex.EncodeToString(digest[:])+"  release.tar.gz\n"), headers), http.StatusCreated)
			input := domain.RunnerCompleteRequest{Status: domain.BuildSucceeded, BuildLockHash: hash, ReleaseDocsSHA256: build.ReleaseDocsSHA256, SmokeVerified: true}
			switch forged {
			case "lock":
				input.BuildLockHash = strings.Repeat("0", 64)
			case "documents":
				input.ReleaseDocsSHA256 = strings.Repeat("0", 64)
			case "smoke":
				input.SmokeVerified = false
			}
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			response := doRequestWithHeaders(t, handler, http.MethodPost, prefix+"/complete", string(raw), headers)
			completed, err := st.ReadBuild(build.ID)
			if err != nil {
				t.Fatal(err)
			}
			current, err = st.ReadProductRelease(release.ID)
			if err != nil {
				t.Fatal(err)
			}
			if forged == "valid" {
				assertStatus(t, response, http.StatusOK)
				if completed.Status != domain.BuildSucceeded || !completed.SmokeVerified || completed.ArtifactVerificationStatus != "verified" || current.BoundBuilds[0].RepackageStatus != domain.ReleaseRepackageSucceeded || current.BoundBuilds[0].FinalUploadID != completed.ArtifactUploadID {
					t.Fatalf("valid completion did not adopt output: %+v %+v", completed, current)
				}
			} else {
				assertStatus(t, response, http.StatusUnprocessableEntity)
				if !strings.Contains(response.Body.String(), "REPACKAGE_INTEGRITY_MISMATCH") || completed.Status != domain.BuildFailed || completed.Error != "REPACKAGE_INTEGRITY_MISMATCH" || current.BoundBuilds[0].RepackageStatus != domain.ReleaseRepackageFailed || current.BoundBuilds[0].FinalUploadID != "" {
					t.Fatalf("forged %s completion escaped failure fencing: %s %+v %+v", forged, response.Body.String(), completed, current)
				}
			}
		})
	}
}
