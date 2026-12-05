package domain

import (
	"strings"
	"testing"
	"time"
)

func TestProductReleaseValidationAndDerivedStates(t *testing.T) {
	now := time.Now().UTC()
	rel := ProductRelease{
		ID:              "rel_1",
		ProductID:       "lsap",
		Version:         "2.4.0",
		TargetChannel:   ReleaseChannelStable,
		TargetPlatforms: []string{"windows", "linux"},
		CreatedBy:       "qa-alice",
		DocsStatus:      ReleaseDocsDrafting,
		ArtifactsStatus: ReleaseArtifactsUnbound,
		RepackageStatus: ReleaseRepackageNotStarted,
		ReleaseStatus:   ReleaseStatusOpen,
		Revision:        1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := rel.Validate(); err != nil {
		t.Fatalf("expected valid release, got %v", err)
	}

	// Reject latest version and invalid channel
	bad := rel
	bad.Version = "latest"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected latest version to fail validation")
	}
	bad = rel
	bad.TargetChannel = "bate"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected invalid channel to fail validation")
	}

	// Partial bind -> ready -> repackage -> signoff gate
	rel.BoundBuilds = []ProductReleaseBoundBuild{{
		Target:          "windows",
		SourceQABuildID: "bld_win_1",
		SourceQASHA256:  strings.Repeat("a", 64),
		BuildLockHash:   strings.Repeat("1", 64),
		DriftStatus:     ReleaseDriftNone,
		RepackageStatus: ReleaseRepackageRunning,
	}}
	rel.RecomputeDerivedStates()
	if rel.ArtifactsStatus != ReleaseArtifactsPartiallyBound || rel.RepackageStatus != ReleaseRepackageRunning {
		t.Fatalf("unexpected partial states: artifacts=%s repackage=%s", rel.ArtifactsStatus, rel.RepackageStatus)
	}

	rel.ProductNotes = &ProductReleaseProductNotes{Confirmed: true}
	rel.EngineeringNotes = &ProductReleaseEngineeringNotes{Confirmed: true}
	rel.BoundBuilds[0].RepackageStatus = ReleaseRepackageSucceeded
	rel.BoundBuilds[0].RepackagedBuildID = "bld_win_repack_1"
	rel.BoundBuilds[0].FinalUploadID = "upl_win_1"
	rel.BoundBuilds[0].FinalSHA256 = strings.Repeat("b", 64)
	rel.BoundBuilds = append(rel.BoundBuilds, ProductReleaseBoundBuild{
		Target:            "linux",
		SourceQABuildID:   "bld_lin_1",
		SourceQASHA256:    strings.Repeat("c", 64),
		BuildLockHash:     strings.Repeat("2", 64),
		DriftStatus:       ReleaseDriftDetected,
		RepackageStatus:   ReleaseRepackageSucceeded,
		RepackagedBuildID: "bld_lin_repack_1",
		FinalUploadID:     "upl_lin_1",
		FinalSHA256:       strings.Repeat("d", 64),
	})
	rel.RecomputeDerivedStates()
	if rel.ArtifactsStatus != ReleaseArtifactsReady || rel.RepackageStatus != ReleaseRepackageSucceeded {
		t.Fatalf("unexpected ready states: artifacts=%s repackage=%s", rel.ArtifactsStatus, rel.RepackageStatus)
	}
	if ok, reason := rel.CanEnterFinalSignoff(); ok || !strings.Contains(reason, "drift") {
		t.Fatalf("expected unacknowledged drift to block signoff, got ok=%v reason=%q", ok, reason)
	}
	rel.BoundBuilds[1].DriftStatus = ReleaseDriftAcknowledged
	if ok, reason := rel.CanEnterFinalSignoff(); !ok {
		t.Fatalf("expected signoff ready, got blocked: %s", reason)
	}
}

func TestCanonicalBuildLockHashAndDocsDigest(t *testing.T) {
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	lockA := BuildLock{
		BuildID:        "qa-build-1",
		ProductID:      "lsap",
		Target:         "windows",
		Profile:        "prod",
		Version:        "2.4.0",
		ReleaseChannel: "preview",
		Config:         map[string]any{"ports": map[string]any{"web": 48000}},
		Components: []ResolvedComponent{
			{ID: "ui", Version: "1.9.0", SHA256: strings.Repeat("a", 64), SourceIdentity: &ComponentSourceIdentity{CommitSHA: strings.Repeat("1", 40), ResolvedAt: t1}},
			{ID: "server", Version: "2.4.0", SHA256: strings.Repeat("b", 64), SourceIdentity: &ComponentSourceIdentity{CommitSHA: strings.Repeat("2", 40), ResolvedAt: t1}},
		},
	}
	lockB := lockA
	lockB.BuildID = "repack-build-2"
	lockB.ReleaseChannel = "stable"
	lockB.Components = []ResolvedComponent{
		{ID: "server", Version: "2.4.0", SHA256: strings.Repeat("b", 64), SourceIdentity: &ComponentSourceIdentity{CommitSHA: strings.Repeat("2", 40), ResolvedAt: t2}},
		{ID: "ui", Version: "1.9.0", SHA256: strings.Repeat("a", 64), SourceIdentity: &ComponentSourceIdentity{CommitSHA: strings.Repeat("1", 40), ResolvedAt: t2}},
	}
	hashA, err := CanonicalBuildLockHash(lockA)
	if err != nil {
		t.Fatal(err)
	}
	hashB, err := CanonicalBuildLockHash(lockB)
	if err != nil {
		t.Fatal(err)
	}
	if hashA != hashB {
		t.Fatalf("expected identical BuildLock hashes for equivalent QA/repackage locks: %s != %s", hashA, hashB)
	}

	docsA := ReleaseDocsSnapshot{ProductReleaseID: "rel_1", Version: "2.4.0", TargetChannel: "stable", ReleaseTitle: "2.4.0", ReleaseNotesMarkdown: "notes", GeneratedAt: t1}
	docsB := docsA
	docsB.GeneratedAt = t2
	dA, err := docsA.CanonicalSHA256()
	if err != nil {
		t.Fatal(err)
	}
	dB, err := docsB.CanonicalSHA256()
	if err != nil {
		t.Fatal(err)
	}
	if dA != dB {
		t.Fatalf("expected canonical docs digest to ignore GeneratedAt: %s != %s", dA, dB)
	}
}

func TestComputeComponentDrift(t *testing.T) {
	baseline := map[string]string{
		"server": "commit:" + strings.Repeat("1", 40),
		"ui":     "commit:" + strings.Repeat("2", 40),
	}
	same := []ResolvedComponent{
		{ID: "server", SourceIdentity: &ComponentSourceIdentity{CommitSHA: strings.Repeat("1", 40)}},
		{ID: "ui", SourceIdentity: &ComponentSourceIdentity{CommitSHA: strings.Repeat("2", 40)}},
	}
	status, diffs := ComputeComponentDrift(baseline, same)
	if status != ReleaseDriftNone || len(diffs) != 0 {
		t.Fatalf("expected no drift, got %s %+v", status, diffs)
	}

	changed := []ResolvedComponent{
		{ID: "server", SourceIdentity: &ComponentSourceIdentity{CommitSHA: strings.Repeat("9", 40)}},
		{ID: "worker", SHA256: strings.Repeat("f", 64)},
	}
	status, diffs = ComputeComponentDrift(baseline, changed)
	if status != ReleaseDriftDetected || len(diffs) != 3 {
		t.Fatalf("expected 3 drift diffs (changed server, removed ui, added worker), got %s %+v", status, diffs)
	}
}
