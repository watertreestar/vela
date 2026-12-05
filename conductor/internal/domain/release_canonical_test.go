package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestCanonicalValueCrossLanguageUnicodeAndNumbers(t *testing.T) {
	value := map[string]any{"é": "<>&\u2028", "a": []any{nil, true, false, 1.5, float64(0)}}
	stream := "o2:s1:aa5:ztfn3ff8000000000000n0000000000000000s2:és6:<>&\u2028"
	expected := sha256.Sum256([]byte(stream))
	got, err := CanonicalValueSHA256(value)
	if err != nil {
		t.Fatal(err)
	}
	if got != hex.EncodeToString(expected[:]) {
		t.Fatalf("canonical Go/TypeScript wire mismatch: %s", got)
	}
	if _, err := CanonicalValueSHA256(map[string]any{"unsafe": uint64(9007199254740992)}); err == nil {
		t.Fatal("unsafe integer must not silently round")
	}
}

func TestDerivedDocumentStateAndVersionConstraints(t *testing.T) {
	r := ProductRelease{}
	r.RecomputeDerivedStates()
	if r.DocsStatus != ReleaseDocsDrafting {
		t.Fatal(r.DocsStatus)
	}
	r.ProductNotes = &ProductReleaseProductNotes{Confirmed: true}
	r.RecomputeDerivedStates()
	if r.DocsStatus != ReleaseDocsPendingReview {
		t.Fatal(r.DocsStatus)
	}
	r.EngineeringNotes = &ProductReleaseEngineeringNotes{Confirmed: true}
	r.RecomputeDerivedStates()
	if r.DocsStatus != ReleaseDocsApproved {
		t.Fatal(r.DocsStatus)
	}
	r.ProductNotes.Confirmed = false
	r.RecomputeDerivedStates()
	if r.DocsStatus != ReleaseDocsPendingReview {
		t.Fatal(r.DocsStatus)
	}
	for _, version := range []string{"latest", "Latest", "v/1", "1 2", "_1"} {
		if releaseVersionPattern.MatchString(version) && version != "latest" && version != "Latest" {
			t.Fatalf("invalid version accepted: %q", version)
		}
	}
}

func TestEngineeringNotesExclusiveDeclarations(t *testing.T) {
	for _, notes := range []ProductReleaseEngineeringNotes{
		{Confirmed: true},
		{Confirmed: true, MigrationGuide: "migrate", NoMigrationRequired: true, NoBreakingChanges: true},
		{Confirmed: true, NoMigrationRequired: true, NoBreakingChanges: true, BreakingChanges: []string{"breaking"}},
		{Confirmed: true, NoMigrationRequired: true, BreakingChanges: []string{" "}},
	} {
		if err := ValidateReleaseNotes(nil, &notes); err == nil {
			t.Fatalf("incomplete or contradictory notes accepted: %+v", notes)
		}
	}
	if err := ValidateReleaseNotes(nil, &ProductReleaseEngineeringNotes{Confirmed: true, NoMigrationRequired: true, NoBreakingChanges: true}); err != nil {
		t.Fatal(err)
	}
}
