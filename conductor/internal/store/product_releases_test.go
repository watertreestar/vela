package store

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func sampleProductRelease(id string, version string, channel string, now time.Time) domain.ProductRelease {
	return domain.ProductRelease{
		ID:              id,
		ProductID:       "lsap",
		Version:         version,
		TargetChannel:   channel,
		TargetPlatforms: []string{"windows", "linux"},
		CreatedBy:       "qa-alice",
		DocsStatus:      domain.ReleaseDocsDrafting,
		ArtifactsStatus: domain.ReleaseArtifactsUnbound,
		RepackageStatus: domain.ReleaseRepackageNotStarted,
		ReleaseStatus:   domain.ReleaseStatusOpen,
		Revision:        1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

func TestProductReleaseCRUDRestartAndConcurrentCAS(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rel := sampleProductRelease("rel_240_stable", "2.4.0", domain.ReleaseChannelStable, now)
	if err := st.CreateProductRelease(rel); err != nil {
		t.Fatalf("create failed: %v", err)
	}
	// Duplicate active (product, version, channel) must be rejected
	dup := sampleProductRelease("rel_240_stable_dup", "2.4.0", domain.ReleaseChannelStable, now)
	if err := st.CreateProductRelease(dup); err == nil {
		t.Fatal("expected duplicate version+channel error")
	}

	// Concurrent CAS on revision=1: exactly 1 writer wins
	var succeeded atomic.Int32
	var conflicts atomic.Int32
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, updateErr := st.UpdateProductRelease(rel.ID, 1, func(current *domain.ProductRelease) error {
				current.ProductNotes = &domain.ProductReleaseProductNotes{
					ReleaseTitle:         "LSAP 2.4.0",
					ReleaseNotesMarkdown: "updated",
					UpdatedBy:            "pm-bob",
					UpdatedAt:            now.Add(time.Duration(idx) * time.Second),
				}
				current.ProductNotesRevision++
				current.UpdatedAt = now.Add(time.Minute)
				return nil
			})
			if updateErr == nil {
				succeeded.Add(1)
				return
			}
			var appErr *apperr.AppError
			if errors.As(updateErr, &appErr) && appErr.Code == "PRODUCT_RELEASE_REVISION_CONFLICT" {
				conflicts.Add(1)
			} else {
				t.Errorf("unexpected error: %v", updateErr)
			}
		}(i)
	}
	wg.Wait()
	if succeeded.Load() != 1 || conflicts.Load() != 9 {
		t.Fatalf("expected 1 CAS winner and 9 conflicts, got succeeded=%d conflicts=%d", succeeded.Load(), conflicts.Load())
	}

	// Restart persistence check
	restarted, err := NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := restarted.ReadProductRelease(rel.ID)
	if err != nil {
		t.Fatalf("read after restart failed: %v", err)
	}
	if got.Revision != 2 || got.ProductNotes == nil || got.ProductNotes.ReleaseTitle != "LSAP 2.4.0" {
		t.Fatalf("unexpected persisted release: %+v", got)
	}
}

func TestPublishProductReleaseAtomicPointersRollbackAndRetentionHold(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	expiredAt := now.Add(-24 * time.Hour)
	for _, uid := range []string{"upl_win_1", "upl_lin_1", "upl_win_2"} {
		if err := st.SaveUploadRecord(domain.UploadRecord{
			ID:              uid,
			FileName:        uid + ".bin",
			URI:             "s3://bucket/" + uid,
			DownloadURL:     "/api/uploads/" + uid + "/download",
			SHA256:          strings.Repeat("a", 64),
			Size:            2048,
			DownloadPolicy:  "platform",
			RetentionDays:   30,
			ExpiresAt:       &expiredAt,
			RetentionStatus: "active",
			CreatedAt:       now.Add(-40 * 24 * time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Test RetentionHold add / partial release / full release
	if err := st.SetUploadRetentionHold([]string{"upl_win_1"}, "rel_1", "bld_1", true); err != nil {
		t.Fatal(err)
	}
	rec, err := st.ReadUpload("upl_win_1")
	if err != nil || !rec.RetentionHold || len(rec.HeldByReleaseIDs) != 1 || len(rec.HeldByBuildIDs) != 1 {
		t.Fatalf("expected hold set, got %+v err=%v", rec, err)
	}
	// Remove release hold while build hold still active -> stays held
	if err := st.SetUploadRetentionHold([]string{"upl_win_1"}, "rel_1", "", false); err != nil {
		t.Fatal(err)
	}
	rec, _ = st.ReadUpload("upl_win_1")
	if !rec.RetentionHold || len(rec.HeldByReleaseIDs) != 0 || len(rec.HeldByBuildIDs) != 1 {
		t.Fatalf("expected still held by build, got %+v", rec)
	}
	// Remove build hold -> fully released
	if err := st.SetUploadRetentionHold([]string{"upl_win_1"}, "", "bld_1", false); err != nil {
		t.Fatal(err)
	}
	rec, _ = st.ReadUpload("upl_win_1")
	if rec.RetentionHold {
		t.Fatalf("expected hold released, got %+v", rec)
	}

	// Atomic publish of release 1 (both windows & linux)
	rel1 := sampleProductRelease("rel_230_stable", "2.3.0", domain.ReleaseChannelStable, now)
	if err := st.CreateProductRelease(rel1); err != nil {
		t.Fatal(err)
	}
	winPtr1 := domain.ChannelPointer{
		ProductID: "lsap", Target: "windows", Channel: domain.ReleaseChannelStable,
		CurrentProductReleaseID: rel1.ID, CurrentBuildID: "bld_win_repack_230", SourceQABuildID: "bld_win_qa_230",
		CurrentVersion: "2.3.0", UploadID: "upl_win_1", ArtifactURI: "s3://bucket/upl_win_1",
		SHA256: strings.Repeat("1", 64), Size: 2048, DisplayFileName: "lsap-windows-x64-2.3.0-setup.exe",
		UpdatedBy: "approver-1",
	}
	linPtr1 := domain.ChannelPointer{
		ProductID: "lsap", Target: "linux", Channel: domain.ReleaseChannelStable,
		CurrentProductReleaseID: rel1.ID, CurrentBuildID: "bld_lin_repack_230", SourceQABuildID: "bld_lin_qa_230",
		CurrentVersion: "2.3.0", UploadID: "upl_lin_1", ArtifactURI: "s3://bucket/upl_lin_1",
		SHA256: strings.Repeat("2", 64), Size: 2048, DisplayFileName: "lsap-linux-x86_64-2.3.0.tar.gz",
		UpdatedBy: "approver-1",
	}
	// Failure in callback must not write pointers or uploads
	if _, _, err := st.PublishProductReleaseAtomic(rel1.ID, 1, func(*domain.ProductRelease) error {
		return errors.New("gate blocked")
	}, []domain.ChannelPointer{winPtr1, linPtr1}, []string{"upl_win_1", "upl_lin_1"}); err == nil {
		t.Fatal("expected publish error")
	}
	if ptrs, _ := st.ListChannelPointers("lsap", domain.ReleaseChannelStable); len(ptrs) != 0 {
		t.Fatalf("expected 0 pointers after aborted publish, got %d", len(ptrs))
	}

	published1, ptrs, err := st.PublishProductReleaseAtomic(rel1.ID, 1, func(r *domain.ProductRelease) error {
		publishedAt := now
		r.ReleaseStatus = domain.ReleaseStatusPublished
		r.PublishedAt = &publishedAt
		r.UpdatedAt = now
		return nil
	}, []domain.ChannelPointer{winPtr1, linPtr1}, []string{"upl_win_1", "upl_lin_1"})
	if err != nil {
		t.Fatalf("atomic publish failed: %v", err)
	}
	if published1.ReleaseStatus != domain.ReleaseStatusPublished || published1.Revision != 2 || len(ptrs) != 2 {
		t.Fatalf("unexpected publish outcome: rel=%+v ptrs=%d", published1, len(ptrs))
	}
	upWin, _ := st.ReadUpload("upl_win_1")
	if upWin.RetentionDays != 0 || upWin.ExpiresAt != nil || !upWin.RetentionHold {
		t.Fatalf("expected permanent retention after stable publish, got %+v", upWin)
	}

	// Publish release 2 for windows -> history should retain 2.3.0
	rel2 := sampleProductRelease("rel_240_stable", "2.4.0", domain.ReleaseChannelStable, now.Add(time.Hour))
	rel2.TargetPlatforms = []string{"windows"}
	if err := st.CreateProductRelease(rel2); err != nil {
		t.Fatal(err)
	}
	winPtr2 := winPtr1
	winPtr2.CurrentProductReleaseID = rel2.ID
	winPtr2.CurrentBuildID = "bld_win_repack_240"
	winPtr2.CurrentVersion = "2.4.0"
	winPtr2.UploadID = "upl_win_2"
	winPtr2.SHA256 = strings.Repeat("3", 64)
	if _, _, err := st.PublishProductReleaseAtomic(rel2.ID, 1, func(r *domain.ProductRelease) error {
		r.ReleaseStatus = domain.ReleaseStatusPublished
		return nil
	}, []domain.ChannelPointer{winPtr2}, []string{"upl_win_2"}); err != nil {
		t.Fatal(err)
	}

	ptr, err := st.ReadChannelPointer("lsap", "windows", domain.ReleaseChannelStable)
	if err != nil || ptr.CurrentVersion != "2.4.0" || len(ptr.History) != 2 || ptr.History[1].Version != "2.3.0" {
		t.Fatalf("unexpected pointer history: %+v err=%v", ptr, err)
	}

	// Rollback windows pointer to 2.3.0
	rolled, err := st.RollbackChannelPointer("lsap", "windows", domain.ReleaseChannelStable, func(p *domain.ChannelPointer) error {
		prev := p.History[1]
		nowRB := time.Now().UTC()
		p.History[0].ReplacedAt = &nowRB
		p.CurrentProductReleaseID = prev.ProductReleaseID
		p.CurrentBuildID = prev.BuildID
		p.CurrentVersion = prev.Version
		p.UploadID = prev.UploadID
		p.SHA256 = prev.SHA256
		p.UpdatedBy = "admin"
		p.UpdatedAt = nowRB
		p.History = append([]domain.ChannelPointerHistory{{
			ProductReleaseID: prev.ProductReleaseID,
			BuildID:          prev.BuildID,
			Version:          prev.Version,
			UploadID:         prev.UploadID,
			SHA256:           prev.SHA256,
			Action:           "rollback",
			Reason:           "hotfix rollback",
			ActorID:          "admin",
			ActivatedAt:      nowRB,
		}}, p.History...)
		return nil
	})
	if err != nil || rolled.CurrentVersion != "2.3.0" || rolled.History[0].Action != "rollback" {
		t.Fatalf("unexpected rollback result: %+v err=%v", rolled, err)
	}
}
