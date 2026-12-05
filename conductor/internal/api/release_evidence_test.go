package api

import (
	"net/http"
	"strings"
	"testing"

	"vela/conductor/internal/domain"
	"vela/conductor/internal/nomad"
	"vela/conductor/internal/store"
)

func TestReleaseEvidencePreservesPublishedLineageLocationsAndSignature(t *testing.T) {
	st := releaseTestStore(t)
	release := releaseTestFixture(t, st, "beta", []string{"linux"})
	s := NewServer(st, nomad.DryRunScheduler{}, nil)
	s.auditKey, s.auditKeyID = "archive-key", "lineage-key"
	response := releaseTestRequest(s, http.MethodPost, "/repackage", `{"expectedRevision":1}`, authPrincipal{ID: "qa", Role: roleQA}, s.repackageProductRelease)
	assertStatus(t, response, http.StatusAccepted)
	final := persistSuccessfulRepackage(t, st, s, release.ID, "linux", false)
	current, err := st.ReadProductRelease(release.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseTransaction(func(tx *store.ReleaseTransaction) error {
		if err := publishReleaseInTransaction(tx, &current, authPrincipal{ID: "qa", Role: roleQA}, false, "publish verified release", final.UpdatedAt); err != nil {
			return err
		}
		for i := range tx.Releases {
			if tx.Releases[i].ID == current.ID {
				tx.Releases[i] = current
			}
		}
		for i := range tx.Uploads {
			if tx.Uploads[i].ID == final.ArtifactUploadID {
				tx.Uploads[i].Location = &domain.UploadLocation{ProviderID: "fixed-provider", Backend: "s3", ObjectKey: "releases/final.tar.gz", VersionID: "fixed-object-version"}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	response = doRequest(t, s.Routes(), http.MethodGet, "/api/builds/"+final.ID+"/release-evidence/archive", "")
	assertStatus(t, response, http.StatusOK)
	var archive domain.ReleaseEvidenceArchive
	decodeJSON(t, response, &archive)
	lineage := archive.Report.ReleaseLineage
	if lineage == nil || lineage.Kind != domain.BuildKindReleaseRepackage || lineage.ParentBuildID != "qa-linux" || lineage.ProductReleaseID != release.ID || !lineage.SmokeVerified || lineage.BuildLockHash == "" || lineage.ReleaseDocsSHA256 != final.ReleaseDocsSHA256 {
		t.Fatalf("missing final package lineage: %+v", lineage)
	}
	if len(lineage.Releases) != 1 || lineage.Releases[0].ReleaseStatus != domain.ReleaseStatusPublished || len(lineage.ChannelPointers) != 1 || lineage.ChannelPointers[0].CurrentBuildID != final.ID {
		t.Fatalf("missing published release and current pointer snapshot: %+v", lineage)
	}
	var qaFound, outputFound bool
	for _, b := range lineage.Builds {
		if b.BuildID == "qa-linux" {
			qaFound = b.QAQualification != nil && b.QAQualification.Status == domain.QAQualificationReleaseEligible
		}
	}
	for _, u := range lineage.Uploads {
		if u.ID == final.ArtifactUploadID {
			outputFound = u.RetentionHold && u.Location != nil && u.Location.VersionID == "fixed-object-version"
		}
	}
	if !qaFound || !outputFound || archive.Report.OutputArtifact.Location == nil || archive.Report.OutputArtifact.Location.ProviderID != "fixed-provider" {
		t.Fatalf("QA qualification, held output or immutable physical location missing: %+v", lineage)
	}
	originalDigest, originalSignature := archive.Digest, archive.Signature
	lineage.Releases[0].ProductNotes.ReleaseTitle = "forged notes"
	forged, err := buildReleaseEvidenceArchive(archive.Report, archive.AutomationWorkflow, archive.AutomationNodeRuns, archive.NotificationDeliveries, s.auditKey, s.auditKeyID, archive.GeneratedAt)
	if err != nil {
		t.Fatal(err)
	}
	if forged.Digest == originalDigest || forged.Signature == originalSignature || strings.TrimSpace(originalSignature) == "" {
		t.Fatal("release lineage mutation was not covered by archive digest and signature")
	}
}
