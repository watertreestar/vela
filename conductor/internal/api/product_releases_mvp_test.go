package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"vela/conductor/internal/domain"
	"vela/conductor/internal/nomad"
	"vela/conductor/internal/store"
)

func releaseTestStore(t *testing.T) *store.JSONStore {
	t.Helper()
	dir := t.TempDir()
	st, err := store.NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	return st
}
func releaseTestRequest(s Server, method, path, body string, actor authPrincipal, handler http.HandlerFunc) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r = r.WithContext(context.WithValue(r.Context(), authPrincipalContextKey{}, actor))
	r.SetPathValue("id", "release")
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}
func releaseTestFixture(t *testing.T, st *store.JSONStore, channel string, targets []string) domain.ProductRelease {
	t.Helper()
	now := time.Now().UTC()
	release := domain.ProductRelease{ID: "release", ProductID: "product", Version: "1.0.0", TargetChannel: channel, TargetPlatforms: targets, CreatedBy: "creator", CreatedRole: roleQA, ReleaseStatus: domain.ReleaseStatusOpen, Revision: 1, CreatedAt: now, UpdatedAt: now, ProductNotes: &domain.ProductReleaseProductNotes{ReleaseTitle: "Version 1", ReleaseNotesMarkdown: "Notes", Confirmed: true}, EngineeringNotes: &domain.ProductReleaseEngineeringNotes{NoMigrationRequired: true, NoBreakingChanges: true, Confirmed: true}}
	for _, target := range targets {
		id := "qa-" + target
		finalID := id + "-final"
		checksumID := id + "-checksum"
		lock := domain.BuildLock{BuildID: id, ProductID: release.ProductID, Target: target, Version: release.Version, ReleaseChannel: "preview", Config: map[string]any{"ports": map[string]any{"web": 8080}}}
		build := domain.Build{ID: id, Kind: domain.BuildKindCandidate, ProductID: release.ProductID, Target: target, Version: release.Version, ReleaseChannel: "preview", Status: domain.BuildSucceeded, Attempt: 1, BuildLock: lock, ArtifactUploadID: finalID, ChecksumUploadID: checksumID, ArtifactSHA256: strings.Repeat("a", 64), ArtifactSize: 10, ArtifactVerifiedAt: &now, ArtifactVerificationStatus: "verified", QAQualification: &domain.BuildQAQualification{Status: domain.QAQualificationReleaseEligible, EligibleChannels: []string{channel}, VerifiedBy: "verifier"}, CreatedAt: now, UpdatedAt: now}
		if err := st.SaveBuild(build); err != nil {
			t.Fatal(err)
		}
		for _, u := range []domain.UploadRecord{{ID: finalID, BuildID: id, Attempt: 1, Kind: "final", FileName: target + ".bin", URI: "local-upload://" + finalID, Size: 10, SHA256: build.ArtifactSHA256, RetentionDays: 30, CreatedAt: now}, {ID: checksumID, BuildID: id, Attempt: 1, Kind: "checksum", ParentUploadID: finalID, FileName: target + ".sha256", Size: 65, SHA256: strings.Repeat("b", 64), RetentionDays: 30, CreatedAt: now}} {
			if err := st.SaveUploadRecord(u); err != nil {
				t.Fatal(err)
			}
		}
		hash, err := domain.CanonicalBuildLockHash(lock)
		if err != nil {
			t.Fatal(err)
		}
		release.BoundBuilds = append(release.BoundBuilds, domain.ProductReleaseBoundBuild{Target: target, SourceQABuildID: id, SourceQASHA256: build.ArtifactSHA256, BuildLockHash: hash, DriftStatus: domain.ReleaseDriftNone, RepackageStatus: domain.ReleaseRepackageNotStarted})
	}
	release.RecomputeDerivedStates()
	if err := st.CreateProductRelease(release); err != nil {
		t.Fatal(err)
	}
	return release
}
func persistSuccessfulRepackage(t *testing.T, st *store.JSONStore, s Server, releaseID, target string, mismatch bool) domain.Build {
	t.Helper()
	release, err := st.ReadProductRelease(releaseID)
	if err != nil {
		t.Fatal(err)
	}
	var bound domain.ProductReleaseBoundBuild
	for _, b := range release.BoundBuilds {
		if b.Target == target {
			bound = b
		}
	}
	build, err := st.ReadBuild(bound.RepackagedBuildID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	build.Status = domain.BuildSucceeded
	build.ArtifactUploadID = build.ID + "-final"
	build.ChecksumUploadID = build.ID + "-checksum"
	build.ArtifactSHA256 = strings.Repeat("c", 64)
	build.ArtifactSize = 20
	build.ArtifactVerifiedAt = &now
	build.ArtifactVerificationStatus = "verified"
	build.SmokeVerified = true
	build.BuildLockHash = bound.BuildLockHash
	if mismatch {
		build.BuildLockHash = "wrong"
	}
	for _, u := range []domain.UploadRecord{{ID: build.ArtifactUploadID, BuildID: build.ID, Attempt: build.Attempt, Kind: "final", FileName: target + "-release.bin", URI: "local-upload://" + build.ID, Size: 20, SHA256: build.ArtifactSHA256, RetentionDays: 30, CreatedAt: now}, {ID: build.ChecksumUploadID, BuildID: build.ID, Attempt: build.Attempt, Kind: "checksum", ParentUploadID: build.ArtifactUploadID, Size: 65, SHA256: strings.Repeat("d", 64), RetentionDays: 30, CreatedAt: now}} {
		if err := st.SaveUploadRecord(u); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SaveBuild(build); err != nil {
		t.Fatal(err)
	}
	err = s.CompleteProductReleaseRepackage(build)
	if mismatch && err == nil {
		t.Fatal("mismatched lock evidence accepted")
	}
	if !mismatch && err != nil {
		t.Fatal(err)
	}
	return build
}

func TestReleaseNotesIndependentRevisionAndRunningGuard(t *testing.T) {
	st := releaseTestStore(t)
	releaseTestFixture(t, st, "beta", []string{"linux"})
	s := NewServer(st, nomad.DryRunScheduler{}, nil)
	var wg sync.WaitGroup
	results := make(chan int, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		w := releaseTestRequest(s, http.MethodPut, "/notes", `{"expectedProductNotesRevision":0,"releaseTitle":"Edited","releaseNotesMarkdown":"new","confirmed":true}`, authPrincipal{ID: "pm", Role: roleProduct}, s.putProductReleaseProductNotes)
		results <- w.Code
	}()
	go func() {
		defer wg.Done()
		w := releaseTestRequest(s, http.MethodPut, "/notes", `{"expectedEngineeringNotesRevision":0,"noMigrationRequired":true,"noBreakingChanges":true,"confirmed":true}`, authPrincipal{ID: "op", Role: roleOperator}, s.putProductReleaseEngineeringNotes)
		results <- w.Code
	}()
	wg.Wait()
	close(results)
	for status := range results {
		if status != http.StatusOK {
			t.Fatalf("independent notes block conflicted: %d", status)
		}
	}
	current, err := st.ReadProductRelease("release")
	if err != nil {
		t.Fatal(err)
	}
	if current.ProductNotesRevision != 1 || current.EngineeringNotesRevision != 1 || current.DocsStatus != domain.ReleaseDocsApproved {
		t.Fatalf("lost block revision: %+v", current)
	}
	stale := releaseTestRequest(s, http.MethodPut, "/notes", `{"expectedProductNotesRevision":0}`, authPrincipal{ID: "pm", Role: roleProduct}, s.putProductReleaseProductNotes)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "RELEASE_REVISION_CONFLICT") {
		t.Fatalf("stale overwrite accepted: %d %s", stale.Code, stale.Body.String())
	}
	if _, err := st.UpdateProductRelease("release", current.Revision, func(r *domain.ProductRelease) error {
		r.BoundBuilds[0].RepackageStatus = domain.ReleaseRepackageRunning
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	blocked := releaseTestRequest(s, http.MethodPut, "/notes", `{"expectedProductNotesRevision":1,"releaseTitle":"Changed"}`, authPrincipal{ID: "pm", Role: roleProduct}, s.putProductReleaseProductNotes)
	if blocked.Code != http.StatusConflict || !strings.Contains(blocked.Body.String(), "REPACKAGE_ALREADY_RUNNING") {
		t.Fatalf("running docs mutation accepted: %d %s", blocked.Code, blocked.Body.String())
	}
}

func TestQAQualificationHoldRevocationAndExpiration(t *testing.T) {
	st := releaseTestStore(t)
	releaseTestFixture(t, st, "beta", []string{"linux"})
	s := NewServer(st, nil, nil)
	request := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/qa", strings.NewReader(body))
		r.SetPathValue("id", "qa-linux")
		r = r.WithContext(context.WithValue(r.Context(), authPrincipalContextKey{}, authPrincipal{ID: "qa", Role: roleQA}))
		w := httptest.NewRecorder()
		s.qualifyCandidateBuild(w, r)
		return w
	}
	qualified := request(`{"status":"release_eligible","eligibleChannels":["beta"],"summary":"passed"}`)
	if qualified.Code != http.StatusOK {
		t.Fatalf("qualification: %d %s", qualified.Code, qualified.Body.String())
	}
	for _, id := range []string{"qa-linux-final", "qa-linux-checksum"} {
		u, err := st.ReadUpload(id)
		if err != nil || !u.RetentionHold || len(u.HeldByBuildIDs) != 1 {
			t.Fatalf("atomic QA hold missing: %+v %v", u, err)
		}
	}
	rejected := request(`{"status":"rejected","summary":"regression found"}`)
	if rejected.Code != http.StatusConflict || !strings.Contains(rejected.Body.String(), "BUILD_IN_USE_BY_RELEASE") {
		t.Fatalf("referenced QA revocation accepted: %d %s", rejected.Code, rejected.Body.String())
	}
	if _, err := st.UpdateProductRelease("release", 1, func(r *domain.ProductRelease) error { r.ReleaseStatus = domain.ReleaseStatusCanceled; return nil }); err != nil {
		t.Fatal(err)
	}
	rejected = request(`{"status":"rejected","summary":"regression found"}`)
	if rejected.Code != http.StatusOK {
		t.Fatalf("unreferenced revocation failed: %d %s", rejected.Code, rejected.Body.String())
	}
	u, err := st.ReadUpload("qa-linux-final")
	if err != nil || u.RetentionHold {
		t.Fatalf("QA hold not released: %+v %v", u, err)
	}
	past := time.Now().Add(-time.Hour)
	u.ExpiresAt = &past
	if err := st.SaveUploadRecord(u); err != nil {
		t.Fatal(err)
	}
	expired := request(`{"status":"release_eligible","eligibleChannels":["beta"]}`)
	if expired.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expired candidate requalified: %d %s", expired.Code, expired.Body.String())
	}
}

func TestRepackageIntegrityPartialRetryAndStableSeparationOfDuties(t *testing.T) {
	st := releaseTestStore(t)
	release := releaseTestFixture(t, st, "stable", []string{"linux", "windows"})
	s := NewServerWithAuth(st, nomad.DryRunScheduler{}, nil, AuthConfig{Enabled: true, AdminToken: "admin", RunnerToken: "runner"})
	s.executionHMACKey = "execution-secret"
	start := releaseTestRequest(s, http.MethodPost, "/repackage", `{"expectedRevision":1}`, authPrincipal{ID: "qa", Role: roleQA}, s.repackageProductRelease)
	if start.Code != http.StatusAccepted {
		t.Fatalf("repackage: %d %s", start.Code, start.Body.String())
	}
	linux := persistSuccessfulRepackage(t, st, s, release.ID, "linux", false)
	persistSuccessfulRepackage(t, st, s, release.ID, "windows", true)
	current, err := st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.RepackageStatus != domain.ReleaseRepackageFailed {
		t.Fatalf("mismatch must fail release: %+v", current)
	}
	retry := releaseTestRequest(s, http.MethodPost, "/repackage", fmt.Sprintf(`{"expectedRevision":%d,"targets":["windows"]}`, current.Revision), authPrincipal{ID: "qa", Role: roleQA}, s.repackageProductRelease)
	if retry.Code != http.StatusAccepted {
		t.Fatalf("partial retry: %d %s", retry.Code, retry.Body.String())
	}
	current, err = st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range current.BoundBuilds {
		if b.Target == "linux" && b.RepackagedBuildID != linux.ID {
			t.Fatal("successful target was rebuilt")
		}
	}
	persistSuccessfulRepackage(t, st, s, release.ID, "windows", false)
	current, err = st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.ReleaseStatus != domain.ReleaseStatusPendingFinalApproval {
		t.Fatal(current.ReleaseStatus)
	}
	for _, actor := range []string{"creator", "verifier"} {
		denied := releaseTestRequest(s, http.MethodPost, "/publish", fmt.Sprintf(`{"expectedRevision":%d}`, current.Revision), authPrincipal{ID: actor, Role: roleAdmin}, s.publishProductRelease)
		if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "RELEASE_APPROVAL_SOD_VIOLATION") {
			t.Fatalf("SoD bypass by %s: %d %s", actor, denied.Code, denied.Body.String())
		}
	}
	published := releaseTestRequest(s, http.MethodPost, "/publish", fmt.Sprintf(`{"expectedRevision":%d,"comment":"signed off"}`, current.Revision), authPrincipal{ID: "independent-admin", Role: roleAdmin}, s.publishProductRelease)
	if published.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", published.Code, published.Body.String())
	}
	pointers, err := st.ListChannelPointers(release.ProductID, "stable")
	if err != nil || len(pointers) != 2 {
		t.Fatalf("atomic pointer set: %+v %v", pointers, err)
	}
	for _, p := range pointers {
		for _, id := range []string{p.UploadID, p.ChecksumUploadID} {
			u, err := st.ReadUpload(id)
			if err != nil || u.RetentionDays != 0 || u.ExpiresAt != nil || u.RetentionStatus != "permanent" || !u.RetentionHold {
				t.Fatalf("stable output not permanent: %+v %v", u, err)
			}
		}
	}
}

func TestRepackageCopiesExactQALockAndDocumentSnapshot(t *testing.T) {
	st := releaseTestStore(t)
	release := releaseTestFixture(t, st, "beta", []string{"linux"})
	source, err := st.ReadBuild("qa-linux")
	if err != nil {
		t.Fatal(err)
	}
	build, err := newReleaseRepackageBuild(source, release, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	expected := source.BuildLock
	expected.BuildID = build.ID
	if !reflect.DeepEqual(expected, build.BuildLock) {
		t.Fatal("repackage changed QA lock fields")
	}
	build.BuildLock.Config["new"] = "value"
	if _, ok := source.BuildLock.Config["new"]; ok {
		t.Fatal("source lock aliases derived lock")
	}
	if build.ReleaseDocs == nil || build.ReleaseDocsSHA256 == "" || build.ParentBuildID != source.ID {
		t.Fatal("missing immutable release document/QA evidence")
	}
}

func TestChannelPoliciesPublicMetadataAndDistributionTokenScope(t *testing.T) {
	st := releaseTestStore(t)
	s := NewServerWithAuth(st, nil, nil, AuthConfig{Enabled: true, AdminToken: "admin", ViewerToken: "viewer", RunnerToken: "runner"})
	s.secretResolver = func(ref string) (string, error) {
		if ref != "secret:channel" {
			t.Fatalf("unexpected ref: %s", ref)
		}
		return "distribution-token", nil
	}
	now := time.Now().UTC()
	if err := st.CreateSecretReference(domain.SecretReference{ID: "channel-secret", SecretRef: "secret:channel", Name: "channel", Status: "enabled", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseTransaction(func(tx *store.ReleaseTransaction) error {
		tx.Pointers = append(tx.Pointers, domain.ChannelPointer{ProductID: "product", Target: "linux", Channel: "beta", CurrentProductReleaseID: "release", CurrentBuildID: "internal-build", CurrentVersion: "1.0.0", UploadID: "internal-upload", ArtifactURI: "s3://private-bucket/key", SHA256: "sha", ReleaseDocs: &domain.ReleaseDocsSnapshot{ReleaseTitle: "Public release", ReleaseNotesMarkdown: "Public notes"}})
		tx.Policies = append(tx.Policies, domain.ChannelAccessPolicy{ProductID: "product", Channel: "beta", AccessMode: "token", TokenSecretRef: "secret:channel"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	get := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/latest", nil)
		r.SetPathValue("productId", "product")
		r.SetPathValue("target", "linux")
		r.SetPathValue("channel", "beta")
		r.Header.Set("X-Release-Token", token)
		w := httptest.NewRecorder()
		s.getPublicChannelLatest(w, r)
		return w
	}
	if w := get("bad"); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "CHANNEL_TOKEN_INVALID") {
		t.Fatalf("bad token: %d %s", w.Code, w.Body.String())
	}
	w := get("distribution-token")
	if w.Code != http.StatusOK {
		t.Fatalf("token latest: %d %s", w.Code, w.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"artifactUri", "uploadId", "buildLock", "sourceQaBuildId", "tokenSecretRef", "currentBuildId"} {
		if _, ok := payload[key]; ok {
			t.Fatalf("internal field escaped public projection: %s", key)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/api/product-releases", nil)
	r.Header.Set("Authorization", "Bearer distribution-token")
	denied := httptest.NewRecorder()
	s.Routes().ServeHTTP(denied, r)
	if denied.Code != http.StatusUnauthorized {
		t.Fatalf("distribution token accepted as platform login: %d", denied.Code)
	}
	if err := st.ReleaseTransaction(func(tx *store.ReleaseTransaction) error {
		tx.Policies[0].AccessMode = "public"
		tx.Policies[0].TokenSecretRef = ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if public := get(""); public.Code != http.StatusOK {
		t.Fatalf("anonymous public latest: %d %s", public.Code, public.Body.String())
	}
}
