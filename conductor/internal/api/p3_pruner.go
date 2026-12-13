package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"vela/conductor/internal/domain"
)

const (
	defaultAuthSessionPruneBatchLimit = 500
	defaultUploadPruneBatchLimit      = 100
)

// PruneExpiredAuthSessions deletes expired or revoked auth sessions older than now-grace.
func (s Server) PruneExpiredAuthSessions(now time.Time, grace time.Duration, limit int) (int, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if grace < 0 {
		grace = 0
	}
	if limit <= 0 {
		limit = defaultAuthSessionPruneBatchLimit
	}
	return s.store.PruneAuthSessionsBefore(now.UTC().Add(-grace), limit)
}

// RunAuthSessionPruner periodically removes expired/revoked auth sessions until ctx is canceled.
func (s Server) RunAuthSessionPruner(ctx context.Context, interval time.Duration, grace time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return
		}
		if pruned, err := s.PruneExpiredAuthSessions(time.Now().UTC(), grace, defaultAuthSessionPruneBatchLimit); err != nil {
			log.Printf("auth session prune: %v", err)
		} else if pruned > 0 {
			log.Printf("pruned %d expired/revoked auth session(s)", pruned)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func isUploadPruneCandidate(record domain.UploadRecord, now time.Time) bool {
	if record.RetentionDays <= 0 {
		return false
	}
	if record.RetentionHold || len(record.HeldByReleaseIDs) > 0 || len(record.HeldByBuildIDs) > 0 {
		return false
	}
	if record.ExpiresAt == nil || record.ExpiresAt.After(now) {
		return false
	}
	return true
}

// PruneExpiredUploads physically deletes expired, unprotected uploads up to limit per pass.
// Storage bytes are deleted before the database record so storage failures never leave orphan objects.
func (s Server) PruneExpiredUploads(now time.Time, limit int) (int, error) {
	if s.artifacts == nil {
		return 0, fmt.Errorf("artifact store is unavailable")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if limit <= 0 {
		limit = defaultUploadPruneBatchLimit
	}

	records, err := s.store.ListUploads()
	if err != nil {
		return 0, err
	}

	pruned := 0
	attempted := 0
	var failures []error
	for _, record := range records {
		if attempted >= limit {
			break
		}
		if !isUploadPruneCandidate(record, now) {
			continue
		}
		attempted++

		// Delete storage bytes FIRST; if storage deletion fails (e.g. Object Lock or backend unreachable),
		// keep the DB record intact so we never leak orphan objects.
		if err := s.deleteArtifactUpload(record); err != nil {
			log.Printf("prune expired upload %s: storage delete failed (keeping DB record): %v", record.ID, err)
			failures = append(failures, fmt.Errorf("delete upload storage %s: %w", record.ID, err))
			continue
		}

		// Store DeleteUploadRecord re-checks retention holds under lock before removing metadata.
		if err := s.store.DeleteUploadRecord(record.ID); err != nil {
			log.Printf("prune expired upload %s: metadata delete failed: %v", record.ID, err)
			failures = append(failures, fmt.Errorf("delete upload record %s: %w", record.ID, err))
			continue
		}

		pruned++
		auditErr := s.store.SaveAuditEvent(domain.AuditEvent{
			ID:           "aud_" + randomID(),
			Time:         time.Now().UTC(),
			Action:       "upload.prune",
			ActorID:      "system",
			ActorRole:    "system",
			ResourceType: "upload",
			ResourceID:   record.ID,
			BuildID:      record.BuildID,
			UploadID:     record.ID,
			Status:       "success",
			Summary:      "expired upload pruned",
			Metadata: map[string]string{
				"fileName":      record.FileName,
				"retentionDays": strconv.Itoa(record.RetentionDays),
				"expiresAt":     record.ExpiresAt.UTC().Format(time.RFC3339),
			},
		})
		if auditErr != nil {
			log.Printf("prune expired upload %s: audit event failed: %v", record.ID, auditErr)
		}
	}

	return pruned, errors.Join(failures...)
}

// RunUploadPruner periodically removes expired, unprotected uploads until ctx is canceled.
func (s Server) RunUploadPruner(ctx context.Context, interval time.Duration, batchLimit int) {
	if interval <= 0 {
		interval = time.Hour
	}
	if batchLimit <= 0 {
		batchLimit = defaultUploadPruneBatchLimit
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return
		}
		if pruned, err := s.PruneExpiredUploads(time.Now().UTC(), batchLimit); err != nil {
			log.Printf("upload prune (deleted=%d): %v", pruned, err)
		} else if pruned > 0 {
			log.Printf("pruned %d expired upload(s)", pruned)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
