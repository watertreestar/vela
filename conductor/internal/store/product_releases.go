package store

import (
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
		for _, b := range rel.BoundBuilds {
			if b.SourceQABuildID == filter.BuildID || b.RepackagedBuildID == filter.BuildID {
				return true
			}
		}
		return false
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
	var history []domain.ChannelPointerHistory
	if existing != nil {
		history = append(history, existing.History...)
		if len(history) > 0 && history[0].ReplacedAt == nil {
			replaced := now
			history[0].ReplacedAt = &replaced
		}
	}
	entry := domain.ChannelPointerHistory{ProductReleaseID: incoming.CurrentProductReleaseID, BuildID: incoming.CurrentBuildID, SourceQABuildID: incoming.SourceQABuildID, Version: incoming.CurrentVersion, UploadID: incoming.UploadID, ChecksumUploadID: incoming.ChecksumUploadID, ArtifactURI: incoming.ArtifactURI, SHA256: incoming.SHA256, Size: incoming.Size, DisplayFileName: incoming.DisplayFileName, ReleaseDocs: incoming.ReleaseDocs, ReleaseDocsSHA256: incoming.ReleaseDocsSHA256, Action: "publish", ActorID: incoming.UpdatedBy, ActivatedAt: now}
	incoming.History = append([]domain.ChannelPointerHistory{entry}, history...)
	incoming.UpdatedAt = now
	return incoming
}
func applyUploadHold(record *domain.UploadRecord, releaseID, buildID string, hold bool) {
	if releaseID = strings.TrimSpace(releaseID); releaseID != "" {
		record.HeldByReleaseIDs = toggleStringSlice(record.HeldByReleaseIDs, releaseID, hold)
	}
	if buildID = strings.TrimSpace(buildID); buildID != "" {
		record.HeldByBuildIDs = toggleStringSlice(record.HeldByBuildIDs, buildID, hold)
	}
	record.RetentionHold = len(record.HeldByReleaseIDs) > 0 || len(record.HeldByBuildIDs) > 0
	switch {
	case record.RetentionDays == 0:
		record.RetentionStatus = "permanent"
	case record.RetentionHold:
		record.RetentionStatus = "held"
	case record.ExpiresAt != nil && !record.ExpiresAt.After(time.Now().UTC()):
		record.RetentionStatus = "expired"
	default:
		record.RetentionStatus = "active"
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
	if err := s.recoverReleaseTransactionLocked(); err != nil {
		return nil, err
	}
	var items []domain.ProductRelease
	err := readReleaseProjection(s.productReleasesPath(), &items)
	return items, err
}
func (s *JSONStore) writeProductReleasesLocked(items []domain.ProductRelease) error {
	if err := s.recoverReleaseTransactionLocked(); err != nil {
		return err
	}
	return writeJSONAtomic(s.productReleasesPath(), items)
}
func (s *JSONStore) readChannelPointersLocked() ([]domain.ChannelPointer, error) {
	if err := s.recoverReleaseTransactionLocked(); err != nil {
		return nil, err
	}
	var items []domain.ChannelPointer
	err := readReleaseProjection(s.channelPointersPath(), &items)
	return items, err
}
func (s *JSONStore) writeChannelPointersLocked(items []domain.ChannelPointer) error {
	if err := s.recoverReleaseTransactionLocked(); err != nil {
		return err
	}
	return writeJSONAtomic(s.channelPointersPath(), items)
}
func readReleaseProjection(path string, result any) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, result)
}

type releaseTransactor interface {
	ReleaseTransaction(func(*ReleaseTransaction) error) error
}

func createProductRelease(s releaseTransactor, release domain.ProductRelease) error {
	if release.Revision == 0 {
		release.Revision = 1
	}
	if err := release.Validate(); err != nil {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
	}
	return s.ReleaseTransaction(func(t *ReleaseTransaction) error {
		for _, existing := range t.Releases {
			if existing.ID == release.ID {
				return apperr.Conflict("RELEASE_ALREADY_OPEN", "release id already exists")
			}
			if existing.ProductID == release.ProductID && existing.Version == release.Version && existing.TargetChannel == release.TargetChannel && (existing.ReleaseStatus == domain.ReleaseStatusOpen || existing.ReleaseStatus == domain.ReleaseStatusPendingFinalApproval) {
				return apperr.Conflict("RELEASE_ALREADY_OPEN", "an open release already exists for this version and channel")
			}
		}
		t.Releases = append(t.Releases, release)
		return nil
	})
}
func readProductRelease(s releaseTransactor, id string) (domain.ProductRelease, error) {
	var result domain.ProductRelease
	err := s.ReleaseTransaction(func(t *ReleaseTransaction) error {
		r, err := t.Release(id)
		if err != nil {
			return err
		}
		result = *r
		return nil
	})
	return result, err
}
func listProductReleases(s releaseTransactor, filter domain.ProductReleaseFilter) ([]domain.ProductRelease, error) {
	result := []domain.ProductRelease{}
	err := s.ReleaseTransaction(func(t *ReleaseTransaction) error {
		for _, r := range t.Releases {
			if productReleaseMatchesFilter(r, filter) {
				result = append(result, r)
			}
		}
		return nil
	})
	sortProductReleases(result)
	if filter.Limit > 0 && len(result) > filter.Limit {
		result = result[:filter.Limit]
	}
	return result, err
}
func updateProductRelease(s releaseTransactor, id string, expected int, update func(*domain.ProductRelease) error) (domain.ProductRelease, error) {
	var result domain.ProductRelease
	err := s.ReleaseTransaction(func(t *ReleaseTransaction) error {
		r, err := t.Release(id)
		if err != nil {
			return err
		}
		if expected > 0 {
			if err := t.CheckRevision(r, expected); err != nil {
				return err
			}
		}
		if err := update(r); err != nil {
			return err
		}
		t.Touch(r)
		if err := r.Validate(); err != nil {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
		result = *r
		return nil
	})
	return result, err
}
func publishProductRelease(s releaseTransactor, id string, expected int, update func(*domain.ProductRelease) error, pointers []domain.ChannelPointer, permanent []string) (domain.ProductRelease, []domain.ChannelPointer, error) {
	var result domain.ProductRelease
	output := []domain.ChannelPointer{}
	err := s.ReleaseTransaction(func(t *ReleaseTransaction) error {
		r, err := t.Release(id)
		if err != nil {
			return err
		}
		if err := t.CheckRevision(r, expected); err != nil {
			return err
		}
		if err := update(r); err != nil {
			return err
		}
		t.Touch(r)
		if err := r.Validate(); err != nil {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
		for _, p := range pointers {
			if err := p.Validate(); err != nil {
				return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
			}
			if err := t.Hold([]string{p.UploadID, p.ChecksumUploadID}, r.ID, "", true); err != nil {
				return err
			}
			output = append(output, t.ActivatePointer(p))
		}
		for _, id := range permanent {
			if id == "" {
				continue
			}
			u, err := t.Upload(id)
			if err != nil {
				return err
			}
			u.RetentionDays = 0
			u.ExpiresAt = nil
			u.RetentionStatus = "permanent"
			applyUploadHold(u, r.ID, "", true)
		}
		result = *r
		return nil
	})
	sortChannelPointers(output)
	return result, output, err
}
func (t *ReleaseTransaction) ActivatePointer(incoming domain.ChannelPointer) domain.ChannelPointer {
	for i := range t.Pointers {
		p := &t.Pointers[i]
		if p.ProductID == incoming.ProductID && p.Target == incoming.Target && p.Channel == incoming.Channel {
			merged := mergeChannelPointerHistory(p, incoming, time.Now().UTC())
			*p = merged
			return merged
		}
	}
	merged := mergeChannelPointerHistory(nil, incoming, time.Now().UTC())
	t.Pointers = append(t.Pointers, merged)
	return merged
}
func readChannelPointer(s releaseTransactor, product, target, channel string) (domain.ChannelPointer, error) {
	var result domain.ChannelPointer
	err := s.ReleaseTransaction(func(t *ReleaseTransaction) error {
		p, err := t.Pointer(product, target, channel)
		if err != nil {
			return err
		}
		result = *p
		return nil
	})
	return result, err
}
func listChannelPointers(s releaseTransactor, product, channel string) ([]domain.ChannelPointer, error) {
	result := []domain.ChannelPointer{}
	err := s.ReleaseTransaction(func(t *ReleaseTransaction) error {
		for _, p := range t.Pointers {
			if (product == "" || p.ProductID == product) && (channel == "" || p.Channel == channel) {
				result = append(result, p)
			}
		}
		return nil
	})
	sortChannelPointers(result)
	return result, err
}
func rollbackChannelPointer(s releaseTransactor, product, target, channel string, update func(*domain.ChannelPointer) error) (domain.ChannelPointer, error) {
	var result domain.ChannelPointer
	err := s.ReleaseTransaction(func(t *ReleaseTransaction) error {
		p, err := t.Pointer(product, target, channel)
		if err != nil {
			return err
		}
		if err := update(p); err != nil {
			return err
		}
		if err := p.Validate(); err != nil {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
		result = *p
		return nil
	})
	return result, err
}
func setUploadRetentionHold(s releaseTransactor, ids []string, release, build string, hold bool) error {
	return s.ReleaseTransaction(func(t *ReleaseTransaction) error { return t.Hold(ids, release, build, hold) })
}

func (s *JSONStore) CreateProductRelease(r domain.ProductRelease) error {
	return createProductRelease(s, r)
}
func (s *PostgresStore) CreateProductRelease(r domain.ProductRelease) error {
	return createProductRelease(s, r)
}
func (s *JSONStore) ReadProductRelease(id string) (domain.ProductRelease, error) {
	return readProductRelease(s, id)
}
func (s *PostgresStore) ReadProductRelease(id string) (domain.ProductRelease, error) {
	return readProductRelease(s, id)
}
func (s *JSONStore) ListProductReleases(f domain.ProductReleaseFilter) ([]domain.ProductRelease, error) {
	return listProductReleases(s, f)
}
func (s *PostgresStore) ListProductReleases(f domain.ProductReleaseFilter) ([]domain.ProductRelease, error) {
	return listProductReleases(s, f)
}
func (s *JSONStore) UpdateProductRelease(id string, e int, u func(*domain.ProductRelease) error) (domain.ProductRelease, error) {
	return updateProductRelease(s, id, e, u)
}
func (s *PostgresStore) UpdateProductRelease(id string, e int, u func(*domain.ProductRelease) error) (domain.ProductRelease, error) {
	return updateProductRelease(s, id, e, u)
}
func (s *JSONStore) PublishProductReleaseAtomic(id string, e int, u func(*domain.ProductRelease) error, p []domain.ChannelPointer, ids []string) (domain.ProductRelease, []domain.ChannelPointer, error) {
	return publishProductRelease(s, id, e, u, p, ids)
}
func (s *PostgresStore) PublishProductReleaseAtomic(id string, e int, u func(*domain.ProductRelease) error, p []domain.ChannelPointer, ids []string) (domain.ProductRelease, []domain.ChannelPointer, error) {
	return publishProductRelease(s, id, e, u, p, ids)
}
func (s *JSONStore) ReadChannelPointer(p, t, c string) (domain.ChannelPointer, error) {
	return readChannelPointer(s, p, t, c)
}
func (s *PostgresStore) ReadChannelPointer(p, t, c string) (domain.ChannelPointer, error) {
	return readChannelPointer(s, p, t, c)
}
func (s *JSONStore) ListChannelPointers(p, c string) ([]domain.ChannelPointer, error) {
	return listChannelPointers(s, p, c)
}
func (s *PostgresStore) ListChannelPointers(p, c string) ([]domain.ChannelPointer, error) {
	return listChannelPointers(s, p, c)
}
func (s *JSONStore) RollbackChannelPointer(p, t, c string, u func(*domain.ChannelPointer) error) (domain.ChannelPointer, error) {
	return rollbackChannelPointer(s, p, t, c, u)
}
func (s *PostgresStore) RollbackChannelPointer(p, t, c string, u func(*domain.ChannelPointer) error) (domain.ChannelPointer, error) {
	return rollbackChannelPointer(s, p, t, c, u)
}
func (s *JSONStore) SetUploadRetentionHold(ids []string, r, b string, h bool) error {
	return setUploadRetentionHold(s, ids, r, b, h)
}
func (s *PostgresStore) SetUploadRetentionHold(ids []string, r, b string, h bool) error {
	return setUploadRetentionHold(s, ids, r, b, h)
}
