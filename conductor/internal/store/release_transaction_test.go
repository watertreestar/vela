package store

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

func TestReleaseLedgerAbortDoesNotLeakNestedMutations(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	r := sampleProductRelease("release", "1.0.0", "beta", time.Now().UTC())
	r.EngineeringNotes = &domain.ProductReleaseEngineeringNotes{BaselineComponentCommits: map[string]string{"api": "original"}}
	if err := st.CreateProductRelease(r); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveUploadRecord(domain.UploadRecord{ID: "source", RetentionDays: 30}); err != nil {
		t.Fatal(err)
	}
	err = st.ReleaseTransaction(func(tx *ReleaseTransaction) error {
		release, err := tx.Release(r.ID)
		if err != nil {
			return err
		}
		release.EngineeringNotes.BaselineComponentCommits["api"] = "leaked"
		if err := tx.Hold([]string{"source"}, r.ID, "", true); err != nil {
			return err
		}
		tx.Pointers = append(tx.Pointers, domain.ChannelPointer{ProductID: "p"})
		return errors.New("abort all")
	})
	if err == nil {
		t.Fatal("expected abort")
	}
	got, err := st.ReadProductRelease(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.EngineeringNotes.BaselineComponentCommits["api"] != "original" {
		t.Fatal("nested mutation escaped rollback")
	}
	upload, err := st.ReadUpload("source")
	if err != nil {
		t.Fatal(err)
	}
	if upload.RetentionHold {
		t.Fatal("hold escaped rollback")
	}
	pointers, err := st.ListChannelPointers("", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(pointers) != 0 {
		t.Fatal("pointer escaped rollback")
	}
}

func TestReleaseLedgerRecoversCommittedPartialProjection(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	r := sampleProductRelease("release", "1.0.0", "stable", time.Now().UTC())
	r.ReleaseStatus = domain.ReleaseStatusPublished
	pointer := domain.ChannelPointer{ProductID: r.ProductID, Target: "linux", Channel: "stable", CurrentProductReleaseID: r.ID, CurrentBuildID: "final", CurrentVersion: r.Version, UploadID: "upload", ChecksumUploadID: "checksum", SHA256: "digest"}
	upload := domain.UploadRecord{ID: "upload", RetentionHold: true, HeldByReleaseIDs: []string{r.ID}, RetentionStatus: "permanent"}
	journal := map[string]json.RawMessage{}
	for path, value := range map[string]any{st.productReleasesPath(): []domain.ProductRelease{r}, st.channelPointersPath(): []domain.ChannelPointer{pointer}, st.uploadsFile: []domain.UploadRecord{upload}} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		journal[path] = raw
	}
	if err := writeJSONAtomic(st.releaseJournalPath(), journal); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after only the first materialized projection.
	if err := writeJSONAtomic(st.productReleasesPath(), []domain.ProductRelease{r}); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := restarted.ReadChannelPointer(r.ProductID, "linux", "stable")
	if err != nil || got.UploadID != "upload" {
		t.Fatalf("pointer not recovered: %+v %v", got, err)
	}
	u, err := restarted.ReadUpload("upload")
	if err != nil || !u.RetentionHold || u.RetentionStatus != "permanent" {
		t.Fatalf("hold not recovered: %+v %v", u, err)
	}
	if _, err := os.Stat(st.releaseJournalPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("committed journal not cleared: %v", err)
	}
}

func TestReleaseLedgerIndependentBlockCASAndOpenUniqueness(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	r := sampleProductRelease("release", "1.0.0", "beta", now)
	if err := st.CreateProductRelease(r); err != nil {
		t.Fatal(err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for _, block := range []string{"product", "engineering"} {
		wg.Add(1)
		go func(block string) {
			defer wg.Done()
			err := st.ReleaseTransaction(func(tx *ReleaseTransaction) error {
				current, err := tx.Release(r.ID)
				if err != nil {
					return err
				}
				if block == "product" {
					if current.ProductNotesRevision != 0 {
						return errors.New("conflict")
					}
					current.ProductNotes = &domain.ProductReleaseProductNotes{ReleaseTitle: "version"}
					current.ProductNotesRevision++
				} else {
					if current.EngineeringNotesRevision != 0 {
						return errors.New("conflict")
					}
					current.EngineeringNotes = &domain.ProductReleaseEngineeringNotes{NoBreakingChanges: true}
					current.EngineeringNotesRevision++
				}
				tx.Touch(current)
				return nil
			})
			if err != nil {
				t.Errorf("independent %s update conflicted: %v", block, err)
			} else {
				wins.Add(1)
			}
		}(block)
	}
	wg.Wait()
	if wins.Load() != 2 {
		t.Fatalf("both independent blocks should win: %d", wins.Load())
	}
	current, err := st.ReadProductRelease(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != 3 || current.ProductNotesRevision != 1 || current.EngineeringNotesRevision != 1 {
		t.Fatalf("lost concurrent block: %+v", current)
	}
	if _, err := st.UpdateProductRelease(r.ID, current.Revision, func(r *domain.ProductRelease) error { r.ReleaseStatus = domain.ReleaseStatusPublished; return nil }); err != nil {
		t.Fatal(err)
	}
	second := sampleProductRelease("second", "1.0.0", "beta", now)
	if err := st.CreateProductRelease(second); err != nil {
		t.Fatalf("published row must not reserve open version/channel: %v", err)
	}
}

func TestReleaseHoldPreventsUploadMetadataDeletion(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveUploadRecord(domain.UploadRecord{ID: "held", RetentionDays: 30}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUploadRetentionHold([]string{"held"}, "release", "qa-build", true); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUploadRecord("held"); err == nil {
		t.Fatal("held upload metadata was deleted")
	}
	if err := st.SetUploadRetentionHold([]string{"held"}, "release", "", false); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUploadRecord("held"); err == nil {
		t.Fatal("QA-owned hold was ignored")
	}
	if err := st.SetUploadRetentionHold([]string{"held"}, "", "qa-build", false); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUploadRecord("held"); err != nil {
		t.Fatal(err)
	}
}
