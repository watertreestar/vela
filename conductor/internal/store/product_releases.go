package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func productReleaseMatchesFilter(rel domain.ProductRelease, filter domain.ProductReleaseFilter) bool {
	if filter.ProductID != "" && rel.ProductID != filter.ProductID {
		return false
	}
	if filter.Channel != "" && rel.TargetChannel != filter.Channel {
		return false
	}
	if filter.ReleaseStatus != "" && rel.ReleaseStatus != filter.ReleaseStatus {
		return false
	}
	if filter.DocsStatus != "" && rel.DocsStatus != filter.DocsStatus {
		return false
	}
	if filter.BuildID != "" {
		matched := false
		for _, bound := range rel.BoundBuilds {
			if bound.SourceQABuildID == filter.BuildID || bound.RepackagedBuildID == filter.BuildID {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func sortProductReleases(items []domain.ProductRelease) {
	sort.Slice(items, func(i, j int) bool {
		if !items[i].UpdatedAt.Equal(items[j].UpdatedAt) {
			return items[i].UpdatedAt.After(items[j].UpdatedAt)
		}
		return items[i].ID > items[j].ID
	})
}

func sortChannelPointers(items []domain.ChannelPointer) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].ProductID != items[j].ProductID {
			return items[i].ProductID < items[j].ProductID
		}
		if items[i].Channel != items[j].Channel {
			return items[i].Channel < items[j].Channel
		}
		return items[i].Target < items[j].Target
	})
}

func mergeChannelPointerHistory(existing *domain.ChannelPointer, incoming domain.ChannelPointer, now time.Time) domain.ChannelPointer {
	merged := incoming
	var history []domain.ChannelPointerHistory
	if existing != nil {
		history = append(history, existing.History...)
		replacedAt := now
		if len(history) > 0 && history[0].ReplacedAt == nil {
			history[0].ReplacedAt = &replacedAt
		}
	}
	entry := domain.ChannelPointerHistory{
		ProductReleaseID: incoming.CurrentProductReleaseID,
		BuildID:          incoming.CurrentBuildID,
		SourceQABuildID:  incoming.SourceQABuildID,
		Version:          incoming.CurrentVersion,
		UploadID:         incoming.UploadID,
		SHA256:           incoming.SHA256,
		DisplayFileName:  incoming.DisplayFileName,
		Action:           "publish",
		ActorID:          incoming.UpdatedBy,
		ActivatedAt:      now,
	}
	merged.History = append([]domain.ChannelPointerHistory{entry}, history...)
	merged.UpdatedAt = now
	return merged
}

func applyUploadHold(record *domain.UploadRecord, releaseID string, buildID string, hold bool) {
	if releaseID = strings.TrimSpace(releaseID); releaseID != "" {
		record.HeldByReleaseIDs = toggleStringSlice(record.HeldByReleaseIDs, releaseID, hold)
	}
	if buildID = strings.TrimSpace(buildID); buildID != "" {
		record.HeldByBuildIDs = toggleStringSlice(record.HeldByBuildIDs, buildID, hold)
	}
	record.RetentionHold = len(record.HeldByReleaseIDs) > 0 || len(record.HeldByBuildIDs) > 0
	if record.RetentionDays == 0 {
		record.RetentionStatus = "permanent"
	} else if record.RetentionHold {
		record.RetentionStatus = "held"
	}
}

func toggleStringSlice(values []string, target string, present bool) []string {
	result := make([]string, 0, len(values)+1)
	found := false
	for _, value := range values {
		if value == target {
			found = true
			if present {
				result = append(result, value)
			}
			continue
		}
		result = append(result, value)
	}
	if present && !found {
		result = append(result, target)
	}
	sort.Strings(result)
	if len(result) == 0 {
		return nil
	}
	return result
}

// --- JSONStore implementation ---

func (s *JSONStore) productReleasesPath() string {
	if s.productReleasesFile != "" {
		return s.productReleasesFile
	}
	return filepath.Join(s.dataDir, "product_releases.json")
}

func (s *JSONStore) channelPointersPath() string {
	if s.channelPointersFile != "" {
		return s.channelPointersFile
	}
	return filepath.Join(s.dataDir, "channel_pointers.json")
}

func (s *JSONStore) readProductReleasesLocked() ([]domain.ProductRelease, error) {
	raw, err := os.ReadFile(s.productReleasesPath())
	if errors.Is(err, os.ErrNotExist) {
		return []domain.ProductRelease{}, nil
	}
	if err != nil {
		return nil, err
	}
	var items []domain.ProductRelease
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *JSONStore) writeProductReleasesLocked(items []domain.ProductRelease) error {
	return writeJSONAtomic(s.productReleasesPath(), items)
}

func (s *JSONStore) readChannelPointersLocked() ([]domain.ChannelPointer, error) {
	raw, err := os.ReadFile(s.channelPointersPath())
	if errors.Is(err, os.ErrNotExist) {
		return []domain.ChannelPointer{}, nil
	}
	if err != nil {
		return nil, err
	}
	var items []domain.ChannelPointer
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *JSONStore) writeChannelPointersLocked(items []domain.ChannelPointer) error {
	return writeJSONAtomic(s.channelPointersPath(), items)
}

func (s *JSONStore) CreateProductRelease(release domain.ProductRelease) error {
	if release.Revision == 0 {
		release.Revision = 1
	}
	if err := release.Validate(); err != nil {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readProductReleasesLocked()
	if err != nil {
		return err
	}
	for _, existing := range items {
		if existing.ID == release.ID {
			return apperr.Conflict("PRODUCT_RELEASE_ALREADY_EXISTS", "product release already exists")
		}
		if existing.ProductID == release.ProductID && existing.Version == release.Version &&
			existing.TargetChannel == release.TargetChannel && existing.ReleaseStatus != domain.ReleaseStatusCanceled {
			return apperr.Conflict("PRODUCT_RELEASE_DUPLICATE_VERSION_CHANNEL", "an active or published release already exists for this product, version, and channel")
		}
	}
	items = append(items, release)
	return s.writeProductReleasesLocked(items)
}

func (s *JSONStore) ReadProductRelease(id string) (domain.ProductRelease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readProductReleasesLocked()
	if err != nil {
		return domain.ProductRelease{}, err
	}
	for _, item := range items {
		if item.ID == id {
			return item, nil
		}
	}
	return domain.ProductRelease{}, apperr.NotFound("product release", id)
}

func (s *JSONStore) ListProductReleases(filter domain.ProductReleaseFilter) ([]domain.ProductRelease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readProductReleasesLocked()
	if err != nil {
		return nil, err
	}
	filtered := make([]domain.ProductRelease, 0, len(items))
	for _, item := range items {
		if productReleaseMatchesFilter(item, filter) {
			filtered = append(filtered, item)
		}
	}
	sortProductReleases(filtered)
	if filter.Limit > 0 && len(filtered) > filter.Limit {
		filtered = filtered[:filter.Limit]
	}
	return filtered, nil
}

func (s *JSONStore) UpdateProductRelease(id string, expectedRevision int, update func(*domain.ProductRelease) error) (domain.ProductRelease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readProductReleasesLocked()
	if err != nil {
		return domain.ProductRelease{}, err
	}
	for idx := range items {
		if items[idx].ID != id {
			continue
		}
		if expectedRevision > 0 && items[idx].Revision != expectedRevision {
			return domain.ProductRelease{}, apperr.Conflict("PRODUCT_RELEASE_REVISION_CONFLICT", "product release was modified by another request")
		}
		candidate := items[idx]
		if err := update(&candidate); err != nil {
			return domain.ProductRelease{}, err
		}
		candidate.Revision = items[idx].Revision + 1
		if err := candidate.Validate(); err != nil {
			return domain.ProductRelease{}, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
		items[idx] = candidate
		if err := s.writeProductReleasesLocked(items); err != nil {
			return domain.ProductRelease{}, err
		}
		return candidate, nil
	}
	return domain.ProductRelease{}, apperr.NotFound("product release", id)
}

func (s *JSONStore) PublishProductReleaseAtomic(
	id string,
	expectedRevision int,
	update func(*domain.ProductRelease) error,
	pointers []domain.ChannelPointer,
	permanentUploadIDs []string,
) (domain.ProductRelease, []domain.ChannelPointer, error) {
	for _, pointer := range pointers {
		if err := pointer.Validate(); err != nil {
			return domain.ProductRelease{}, nil, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	releases, err := s.readProductReleasesLocked()
	if err != nil {
		return domain.ProductRelease{}, nil, err
	}
	relIdx := -1
	for idx := range releases {
		if releases[idx].ID == id {
			relIdx = idx
			break
		}
	}
	if relIdx < 0 {
		return domain.ProductRelease{}, nil, apperr.NotFound("product release", id)
	}
	if expectedRevision > 0 && releases[relIdx].Revision != expectedRevision {
		return domain.ProductRelease{}, nil, apperr.Conflict("PRODUCT_RELEASE_REVISION_CONFLICT", "product release was modified by another request")
	}
	candidate := releases[relIdx]
	if err := update(&candidate); err != nil {
		return domain.ProductRelease{}, nil, err
	}
	candidate.Revision = releases[relIdx].Revision + 1
	if err := candidate.Validate(); err != nil {
		return domain.ProductRelease{}, nil, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
	}

	existingPointers, err := s.readChannelPointersLocked()
	if err != nil {
		return domain.ProductRelease{}, nil, err
	}
	now := time.Now().UTC()
	updatedPointers := make([]domain.ChannelPointer, 0, len(pointers))
	for _, incoming := range pointers {
		replaced := false
		for pIdx := range existingPointers {
			if existingPointers[pIdx].ProductID == incoming.ProductID &&
				existingPointers[pIdx].Target == incoming.Target &&
				existingPointers[pIdx].Channel == incoming.Channel {
				merged := mergeChannelPointerHistory(&existingPointers[pIdx], incoming, now)
				existingPointers[pIdx] = merged
				updatedPointers = append(updatedPointers, merged)
				replaced = true
				break
			}
		}
		if !replaced {
			merged := mergeChannelPointerHistory(nil, incoming, now)
			existingPointers = append(existingPointers, merged)
			updatedPointers = append(updatedPointers, merged)
		}
	}

	var uploads []domain.UploadRecord
	permanentSet := map[string]bool{}
	for _, uid := range permanentUploadIDs {
		if strings.TrimSpace(uid) != "" {
			permanentSet[uid] = true
		}
	}
	if len(permanentSet) > 0 {
		uploads, err = s.readUploadsLocked()
		if err != nil {
			return domain.ProductRelease{}, nil, err
		}
		for uIdx := range uploads {
			if !permanentSet[uploads[uIdx].ID] {
				continue
			}
			uploads[uIdx].RetentionDays = 0
			uploads[uIdx].ExpiresAt = nil
			uploads[uIdx].RetentionStatus = "permanent"
			applyUploadHold(&uploads[uIdx], candidate.ID, "", true)
		}
	}

	releases[relIdx] = candidate
	if len(permanentSet) > 0 {
		if err := s.writeUploadsLocked(uploads); err != nil {
			return domain.ProductRelease{}, nil, err
		}
	}
	if err := s.writeChannelPointersLocked(existingPointers); err != nil {
		return domain.ProductRelease{}, nil, err
	}
	if err := s.writeProductReleasesLocked(releases); err != nil {
		return domain.ProductRelease{}, nil, err
	}
	sortChannelPointers(updatedPointers)
	return candidate, updatedPointers, nil
}

func (s *JSONStore) ReadChannelPointer(productID string, target string, channel string) (domain.ChannelPointer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readChannelPointersLocked()
	if err != nil {
		return domain.ChannelPointer{}, err
	}
	for _, item := range items {
		if item.ProductID == productID && item.Target == target && item.Channel == channel {
			return item, nil
		}
	}
	return domain.ChannelPointer{}, apperr.NotFound("channel pointer", productID+"/"+target+"/"+channel)
}

func (s *JSONStore) ListChannelPointers(productID string, channel string) ([]domain.ChannelPointer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readChannelPointersLocked()
	if err != nil {
		return nil, err
	}
	filtered := make([]domain.ChannelPointer, 0, len(items))
	for _, item := range items {
		if productID != "" && item.ProductID != productID {
			continue
		}
		if channel != "" && item.Channel != channel {
			continue
		}
		filtered = append(filtered, item)
	}
	sortChannelPointers(filtered)
	return filtered, nil
}

func (s *JSONStore) RollbackChannelPointer(productID string, target string, channel string, update func(*domain.ChannelPointer) error) (domain.ChannelPointer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readChannelPointersLocked()
	if err != nil {
		return domain.ChannelPointer{}, err
	}
	for idx := range items {
		if items[idx].ProductID != productID || items[idx].Target != target || items[idx].Channel != channel {
			continue
		}
		candidate := items[idx]
		if err := update(&candidate); err != nil {
			return domain.ChannelPointer{}, err
		}
		if err := candidate.Validate(); err != nil {
			return domain.ChannelPointer{}, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
		items[idx] = candidate
		if err := s.writeChannelPointersLocked(items); err != nil {
			return domain.ChannelPointer{}, err
		}
		return candidate, nil
	}
	return domain.ChannelPointer{}, apperr.NotFound("channel pointer", productID+"/"+target+"/"+channel)
}

func (s *JSONStore) SetUploadRetentionHold(uploadIDs []string, releaseID string, buildID string, hold bool) error {
	targetSet := map[string]bool{}
	for _, id := range uploadIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			targetSet[trimmed] = true
		}
	}
	if len(targetSet) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.readUploadsLocked()
	if err != nil {
		return err
	}
	changed := false
	for idx := range records {
		if !targetSet[records[idx].ID] {
			continue
		}
		applyUploadHold(&records[idx], releaseID, buildID, hold)
		changed = true
	}
	if !changed {
		return nil
	}
	return s.writeUploadsLocked(records)
}

// --- PostgresStore implementation ---

func (s *PostgresStore) CreateProductRelease(release domain.ProductRelease) error {
	if release.Revision == 0 {
		release.Revision = 1
	}
	if err := release.Validate(); err != nil {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var duplicateCount int
	if err := tx.QueryRow(`
select count(*) from product_releases
where product_id = $1 and version = $2 and target_channel = $3 and release_status <> $4`,
		release.ProductID, release.Version, release.TargetChannel, domain.ReleaseStatusCanceled,
	).Scan(&duplicateCount); err != nil {
		return err
	}
	if duplicateCount > 0 {
		return apperr.Conflict("PRODUCT_RELEASE_DUPLICATE_VERSION_CHANNEL", "an active or published release already exists for this product, version, and channel")
	}

	payload, err := json.Marshal(release)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`
insert into product_releases (
  id, product_id, version, target_channel, docs_status, artifacts_status,
  repackage_status, release_status, revision, payload, created_at, updated_at, published_at
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11, $12, $13)`,
		release.ID, release.ProductID, release.Version, release.TargetChannel,
		release.DocsStatus, release.ArtifactsStatus, release.RepackageStatus,
		release.ReleaseStatus, release.Revision, string(payload),
		release.CreatedAt, release.UpdatedAt, release.PublishedAt,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) ReadProductRelease(id string) (domain.ProductRelease, error) {
	var raw []byte
	err := s.db.QueryRow(`select payload from product_releases where id = $1`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProductRelease{}, apperr.NotFound("product release", id)
	}
	if err != nil {
		return domain.ProductRelease{}, err
	}
	var rel domain.ProductRelease
	if err := json.Unmarshal(raw, &rel); err != nil {
		return domain.ProductRelease{}, err
	}
	return rel, nil
}

func (s *PostgresStore) ListProductReleases(filter domain.ProductReleaseFilter) ([]domain.ProductRelease, error) {
	rows, err := s.db.Query(`select payload from product_releases order by updated_at desc, id desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.ProductRelease{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var rel domain.ProductRelease
		if err := json.Unmarshal(raw, &rel); err != nil {
			return nil, err
		}
		if productReleaseMatchesFilter(rel, filter) {
			items = append(items, rel)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortProductReleases(items)
	if filter.Limit > 0 && len(items) > filter.Limit {
		items = items[:filter.Limit]
	}
	return items, nil
}

func (s *PostgresStore) UpdateProductRelease(id string, expectedRevision int, update func(*domain.ProductRelease) error) (domain.ProductRelease, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return domain.ProductRelease{}, err
	}
	defer tx.Rollback()

	var raw []byte
	var currentRev int
	err = tx.QueryRow(`select payload, revision from product_releases where id = $1 for update`, id).Scan(&raw, &currentRev)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProductRelease{}, apperr.NotFound("product release", id)
	}
	if err != nil {
		return domain.ProductRelease{}, err
	}
	if expectedRevision > 0 && currentRev != expectedRevision {
		return domain.ProductRelease{}, apperr.Conflict("PRODUCT_RELEASE_REVISION_CONFLICT", "product release was modified by another request")
	}
	var candidate domain.ProductRelease
	if err := json.Unmarshal(raw, &candidate); err != nil {
		return domain.ProductRelease{}, err
	}
	if err := update(&candidate); err != nil {
		return domain.ProductRelease{}, err
	}
	candidate.Revision = currentRev + 1
	if err := candidate.Validate(); err != nil {
		return domain.ProductRelease{}, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
	}
	updatedPayload, err := json.Marshal(candidate)
	if err != nil {
		return domain.ProductRelease{}, err
	}
	if _, err := tx.Exec(`
update product_releases set
  docs_status = $2,
  artifacts_status = $3,
  repackage_status = $4,
  release_status = $5,
  revision = $6,
  payload = $7::jsonb,
  updated_at = $8,
  published_at = $9
where id = $1`,
		candidate.ID, candidate.DocsStatus, candidate.ArtifactsStatus, candidate.RepackageStatus,
		candidate.ReleaseStatus, candidate.Revision, string(updatedPayload),
		candidate.UpdatedAt, candidate.PublishedAt,
	); err != nil {
		return domain.ProductRelease{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ProductRelease{}, err
	}
	return candidate, nil
}

func (s *PostgresStore) PublishProductReleaseAtomic(
	id string,
	expectedRevision int,
	update func(*domain.ProductRelease) error,
	pointers []domain.ChannelPointer,
	permanentUploadIDs []string,
) (domain.ProductRelease, []domain.ChannelPointer, error) {
	for _, pointer := range pointers {
		if err := pointer.Validate(); err != nil {
			return domain.ProductRelease{}, nil, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return domain.ProductRelease{}, nil, err
	}
	defer tx.Rollback()

	var raw []byte
	var currentRev int
	err = tx.QueryRow(`select payload, revision from product_releases where id = $1 for update`, id).Scan(&raw, &currentRev)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProductRelease{}, nil, apperr.NotFound("product release", id)
	}
	if err != nil {
		return domain.ProductRelease{}, nil, err
	}
	if expectedRevision > 0 && currentRev != expectedRevision {
		return domain.ProductRelease{}, nil, apperr.Conflict("PRODUCT_RELEASE_REVISION_CONFLICT", "product release was modified by another request")
	}
	var candidate domain.ProductRelease
	if err := json.Unmarshal(raw, &candidate); err != nil {
		return domain.ProductRelease{}, nil, err
	}
	if err := update(&candidate); err != nil {
		return domain.ProductRelease{}, nil, err
	}
	candidate.Revision = currentRev + 1
	if err := candidate.Validate(); err != nil {
		return domain.ProductRelease{}, nil, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
	}

	now := time.Now().UTC()
	updatedPointers := make([]domain.ChannelPointer, 0, len(pointers))
	for _, incoming := range pointers {
		var existingRaw []byte
		var existingPtr *domain.ChannelPointer
		scanErr := tx.QueryRow(`
select payload from channel_pointers
where product_id = $1 and target = $2 and channel = $3 for update`,
			incoming.ProductID, incoming.Target, incoming.Channel,
		).Scan(&existingRaw)
		if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
			return domain.ProductRelease{}, nil, scanErr
		}
		if scanErr == nil {
			var decoded domain.ChannelPointer
			if err := json.Unmarshal(existingRaw, &decoded); err != nil {
				return domain.ProductRelease{}, nil, err
			}
			existingPtr = &decoded
		}
		merged := mergeChannelPointerHistory(existingPtr, incoming, now)
		ptrPayload, err := json.Marshal(merged)
		if err != nil {
			return domain.ProductRelease{}, nil, err
		}
		if _, err := tx.Exec(`
insert into channel_pointers (
  product_id, target, channel, current_product_release_id, current_build_id,
  current_version, payload, updated_at
) values ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
on conflict (product_id, target, channel) do update set
  current_product_release_id = excluded.current_product_release_id,
  current_build_id = excluded.current_build_id,
  current_version = excluded.current_version,
  payload = excluded.payload,
  updated_at = excluded.updated_at`,
			merged.ProductID, merged.Target, merged.Channel,
			merged.CurrentProductReleaseID, merged.CurrentBuildID,
			merged.CurrentVersion, string(ptrPayload), merged.UpdatedAt,
		); err != nil {
			return domain.ProductRelease{}, nil, err
		}
		updatedPointers = append(updatedPointers, merged)
	}

	for _, uid := range permanentUploadIDs {
		uid = strings.TrimSpace(uid)
		if uid == "" {
			continue
		}
		var uRaw []byte
		if scanErr := tx.QueryRow(`select payload from uploads where id = $1 for update`, uid).Scan(&uRaw); scanErr != nil {
			if errors.Is(scanErr, sql.ErrNoRows) {
				continue
			}
			return domain.ProductRelease{}, nil, scanErr
		}
		var rec domain.UploadRecord
		if err := json.Unmarshal(uRaw, &rec); err != nil {
			return domain.ProductRelease{}, nil, err
		}
		rec.RetentionDays = 0
		rec.ExpiresAt = nil
		rec.RetentionStatus = "permanent"
		applyUploadHold(&rec, candidate.ID, "", true)
		encoded, err := json.Marshal(rec)
		if err != nil {
			return domain.ProductRelease{}, nil, err
		}
		if _, err := tx.Exec(`update uploads set payload = $2::jsonb where id = $1`, rec.ID, string(encoded)); err != nil {
			return domain.ProductRelease{}, nil, err
		}
	}

	relPayload, err := json.Marshal(candidate)
	if err != nil {
		return domain.ProductRelease{}, nil, err
	}
	if _, err := tx.Exec(`
update product_releases set
  docs_status = $2,
  artifacts_status = $3,
  repackage_status = $4,
  release_status = $5,
  revision = $6,
  payload = $7::jsonb,
  updated_at = $8,
  published_at = $9
where id = $1`,
		candidate.ID, candidate.DocsStatus, candidate.ArtifactsStatus, candidate.RepackageStatus,
		candidate.ReleaseStatus, candidate.Revision, string(relPayload),
		candidate.UpdatedAt, candidate.PublishedAt,
	); err != nil {
		return domain.ProductRelease{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ProductRelease{}, nil, err
	}
	sortChannelPointers(updatedPointers)
	return candidate, updatedPointers, nil
}

func (s *PostgresStore) ReadChannelPointer(productID string, target string, channel string) (domain.ChannelPointer, error) {
	var raw []byte
	err := s.db.QueryRow(`
select payload from channel_pointers
where product_id = $1 and target = $2 and channel = $3`,
		productID, target, channel,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ChannelPointer{}, apperr.NotFound("channel pointer", productID+"/"+target+"/"+channel)
	}
	if err != nil {
		return domain.ChannelPointer{}, err
	}
	var ptr domain.ChannelPointer
	if err := json.Unmarshal(raw, &ptr); err != nil {
		return domain.ChannelPointer{}, err
	}
	return ptr, nil
}

func (s *PostgresStore) ListChannelPointers(productID string, channel string) ([]domain.ChannelPointer, error) {
	rows, err := s.db.Query(`select payload from channel_pointers order by product_id asc, channel asc, target asc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.ChannelPointer{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var ptr domain.ChannelPointer
		if err := json.Unmarshal(raw, &ptr); err != nil {
			return nil, err
		}
		if productID != "" && ptr.ProductID != productID {
			continue
		}
		if channel != "" && ptr.Channel != channel {
			continue
		}
		items = append(items, ptr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortChannelPointers(items)
	return items, nil
}

func (s *PostgresStore) RollbackChannelPointer(productID string, target string, channel string, update func(*domain.ChannelPointer) error) (domain.ChannelPointer, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return domain.ChannelPointer{}, err
	}
	defer tx.Rollback()

	var raw []byte
	err = tx.QueryRow(`
select payload from channel_pointers
where product_id = $1 and target = $2 and channel = $3 for update`,
		productID, target, channel,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ChannelPointer{}, apperr.NotFound("channel pointer", productID+"/"+target+"/"+channel)
	}
	if err != nil {
		return domain.ChannelPointer{}, err
	}
	var candidate domain.ChannelPointer
	if err := json.Unmarshal(raw, &candidate); err != nil {
		return domain.ChannelPointer{}, err
	}
	if err := update(&candidate); err != nil {
		return domain.ChannelPointer{}, err
	}
	if err := candidate.Validate(); err != nil {
		return domain.ChannelPointer{}, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
	}
	encoded, err := json.Marshal(candidate)
	if err != nil {
		return domain.ChannelPointer{}, err
	}
	if _, err := tx.Exec(`
update channel_pointers set
  current_product_release_id = $4,
  current_build_id = $5,
  current_version = $6,
  payload = $7::jsonb,
  updated_at = $8
where product_id = $1 and target = $2 and channel = $3`,
		candidate.ProductID, candidate.Target, candidate.Channel,
		candidate.CurrentProductReleaseID, candidate.CurrentBuildID,
		candidate.CurrentVersion, string(encoded), candidate.UpdatedAt,
	); err != nil {
		return domain.ChannelPointer{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ChannelPointer{}, err
	}
	return candidate, nil
}

func (s *PostgresStore) SetUploadRetentionHold(uploadIDs []string, releaseID string, buildID string, hold bool) error {
	unique := map[string]bool{}
	ids := make([]string, 0, len(uploadIDs))
	for _, id := range uploadIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" && !unique[trimmed] {
			unique[trimmed] = true
			ids = append(ids, trimmed)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, id := range ids {
		var raw []byte
		if err := tx.QueryRow(`select payload from uploads where id = $1 for update`, id).Scan(&raw); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return err
		}
		var rec domain.UploadRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return err
		}
		applyUploadHold(&rec, releaseID, buildID, hold)
		encoded, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`update uploads set payload = $2::jsonb where id = $1`, id, string(encoded)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
