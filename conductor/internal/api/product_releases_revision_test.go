package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/nomad"
	"vela/conductor/internal/store"
)

func TestPublishedDocumentRepackagePreservesPointerUntilIndependentApproval(t *testing.T) {
	st := releaseTestStore(t)
	release := releaseTestFixture(t, st, "stable", []string{"linux"})
	s := NewServerWithAuth(st, nomad.DryRunScheduler{}, nil, AuthConfig{Enabled: true, AdminToken: "admin", RunnerToken: "runner"})
	s.executionHMACKey = "execution-key"
	start := releaseTestRequest(s, http.MethodPost, "/repackage", `{"expectedRevision":1}`, authPrincipal{ID: "qa", Role: roleQA}, s.repackageProductRelease)
	if start.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", start.Code, start.Body.String())
	}
	oldBuild := persistSuccessfulRepackage(t, st, s, release.ID, "linux", false)
	current, err := st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	publish := releaseTestRequest(s, http.MethodPost, "/publish", fmt.Sprintf(`{"expectedRevision":%d}`, current.Revision), authPrincipal{ID: "independent", Role: roleAdmin}, s.publishProductRelease)
	if publish.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", publish.Code, publish.Body.String())
	}
	current, err = st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	patch := releaseTestRequest(s, http.MethodPatch, "/notes", fmt.Sprintf(`{"expectedRevision":%d,"reason":"corrected release instructions","productNotes":{"releaseTitle":"Version 1 revised","releaseNotesMarkdown":"Revised notes","confirmed":true}}`, current.Revision), authPrincipal{ID: "product", Role: roleProduct}, s.patchProductReleaseNotes)
	if patch.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", patch.Code, patch.Body.String())
	}
	current, err = st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	repack := releaseTestRequest(s, http.MethodPost, "/repackage-notes", fmt.Sprintf(`{"expectedRevision":%d}`, current.Revision), authPrincipal{ID: "qa", Role: roleQA}, s.repackagePublishedNotes)
	if repack.Code != http.StatusAccepted {
		t.Fatalf("notes repackage: %d %s", repack.Code, repack.Body.String())
	}
	pointer, err := st.ReadChannelPointer(release.ProductID, "linux", "stable")
	if err != nil || pointer.CurrentBuildID != oldBuild.ID {
		t.Fatalf("pointer advanced before new bytes: %+v %v", pointer, err)
	}
	newBuild := persistSuccessfulRepackage(t, st, s, release.ID, "linux", false)
	pointer, err = st.ReadChannelPointer(release.ProductID, "linux", "stable")
	if err != nil || pointer.CurrentBuildID != oldBuild.ID {
		t.Fatalf("stable pointer advanced before signoff: %+v %v", pointer, err)
	}
	if newBuild.ParentBuildID != oldBuild.ParentBuildID {
		t.Fatal("document revision changed QA lineage")
	}
	current, err = st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	publish = releaseTestRequest(s, http.MethodPost, "/publish", fmt.Sprintf(`{"expectedRevision":%d}`, current.Revision), authPrincipal{ID: "independent", Role: roleAdmin}, s.publishProductRelease)
	if publish.Code != http.StatusOK {
		t.Fatalf("revised publish: %d %s", publish.Code, publish.Body.String())
	}
	pointer, err = st.ReadChannelPointer(release.ProductID, "linux", "stable")
	if err != nil || pointer.CurrentBuildID != newBuild.ID || len(pointer.History) != 2 || pointer.History[1].ChecksumUploadID != oldBuild.ChecksumUploadID || pointer.History[1].ArtifactURI == "" || pointer.History[1].ReleaseDocsSHA256 == "" {
		t.Fatalf("incomplete revision rollback history: %+v %v", pointer, err)
	}
	request := httptest.NewRequest(http.MethodPost, "/rollback", strings.NewReader(fmt.Sprintf(`{"targetBuildId":%q,"reason":"restore prior instructions"}`, oldBuild.ID)))
	request.SetPathValue("productId", release.ProductID)
	request.SetPathValue("target", "linux")
	request.SetPathValue("channel", "stable")
	request = request.WithContext(context.WithValue(request.Context(), authPrincipalContextKey{}, authPrincipal{ID: "independent", Role: roleAdmin}))
	response := httptest.NewRecorder()
	s.rollbackProductChannel(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("rollback: %d %s", response.Code, response.Body.String())
	}
	pointer, err = st.ReadChannelPointer(release.ProductID, "linux", "stable")
	if err != nil || pointer.CurrentBuildID != oldBuild.ID || pointer.ChecksumUploadID != oldBuild.ChecksumUploadID || pointer.History[0].Action != "rollback" {
		t.Fatalf("rollback restored incomplete pointer: %+v %v", pointer, err)
	}
}

func TestReleasePublishFailureRollsBackEveryPointerAndPermanentHold(t *testing.T) {
	st := releaseTestStore(t)
	release := releaseTestFixture(t, st, "stable", []string{"linux", "windows"})
	s := NewServer(st, nomad.DryRunScheduler{}, nil)
	start := releaseTestRequest(s, http.MethodPost, "/repackage", `{"expectedRevision":1}`, authPrincipal{ID: "qa", Role: roleQA}, s.repackageProductRelease)
	if start.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", start.Code, start.Body.String())
	}
	persistSuccessfulRepackage(t, st, s, release.ID, "linux", false)
	persistSuccessfulRepackage(t, st, s, release.ID, "windows", false)
	current, err := st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	var linuxFinal string
	if err := st.ReleaseTransaction(func(tx *store.ReleaseTransaction) error {
		for i := range tx.Uploads {
			if tx.Uploads[i].BuildID == current.BoundBuilds[1].RepackagedBuildID && tx.Uploads[i].Kind == "checksum" {
				past := time.Now().Add(-time.Hour)
				tx.Uploads[i].RetentionHold = false
				tx.Uploads[i].HeldByReleaseIDs = nil
				tx.Uploads[i].RetentionDays = 1
				tx.Uploads[i].ExpiresAt = &past
			}
		}
		linuxFinal = current.BoundBuilds[0].FinalUploadID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	failed := releaseTestRequest(s, http.MethodPost, "/publish", fmt.Sprintf(`{"expectedRevision":%d}`, current.Revision), authPrincipal{ID: "admin", Role: roleAdmin}, s.publishProductRelease)
	if failed.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expired second target accepted: %d %s", failed.Code, failed.Body.String())
	}
	pointers, err := st.ListChannelPointers(release.ProductID, "stable")
	if err != nil || len(pointers) != 0 {
		t.Fatalf("partial pointer publication escaped rollback: %+v %v", pointers, err)
	}
	upload, err := st.ReadUpload(linuxFinal)
	if err != nil || upload.RetentionDays == 0 {
		t.Fatalf("first target became permanent despite aborted publication: %+v %v", upload, err)
	}
}

func TestCancelReleasesOwnHoldsWithoutRemovingQAHolds(t *testing.T) {
	st := releaseTestStore(t)
	release := releaseTestFixture(t, st, "beta", []string{"linux"})
	s := NewServer(st, nil, nil)
	if err := st.SetUploadRetentionHold([]string{"qa-linux-final", "qa-linux-checksum"}, release.ID, "qa-linux", true); err != nil {
		t.Fatal(err)
	}
	canceled := releaseTestRequest(s, http.MethodPost, "/cancel", `{"expectedRevision":1}`, authPrincipal{ID: "qa", Role: roleQA}, s.cancelProductRelease)
	if canceled.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", canceled.Code, canceled.Body.String())
	}
	for _, id := range []string{"qa-linux-final", "qa-linux-checksum"} {
		u, err := st.ReadUpload(id)
		if err != nil || !u.RetentionHold || len(u.HeldByReleaseIDs) != 0 || len(u.HeldByBuildIDs) != 1 {
			t.Fatalf("cancel harmed QA retention: %+v %v", u, err)
		}
	}
}
