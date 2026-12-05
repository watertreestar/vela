package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

// ReleaseTransaction owns one serializable release-governance operation. Never
// call the outer Store from its callback: all dependent records live here.
// The callback is discarded on error, including mutations through nested maps.
type ReleaseTransaction struct {
	Releases      []domain.ProductRelease            `json:"releases"`
	Pointers      []domain.ChannelPointer            `json:"pointers"`
	Builds        []domain.Build                     `json:"builds"`
	Uploads       []domain.UploadRecord              `json:"uploads"`
	Policies      []domain.ChannelAccessPolicy       `json:"policies"`
	Audit         []domain.AuditEvent                `json:"audit"`
	Notifications []domain.Notification              `json:"notifications"`
	Deliveries    []domain.NotificationDelivery      `json:"deliveries"`
	Routing       domain.NotificationRoutingSettings `json:"-"`
	Outbox        []ReleaseNotificationOutbox        `json:"outbox"`
}

type ReleaseNotificationOutbox struct {
	ID             string                   `json:"id"`
	NotificationID string                   `json:"notificationId"`
	Route          domain.NotificationRoute `json:"route"`
	Status         string                   `json:"status"`
	UpdatedAt      time.Time                `json:"updatedAt"`
}

func (t *ReleaseTransaction) Release(id string) (*domain.ProductRelease, error) {
	for i := range t.Releases {
		if t.Releases[i].ID == id {
			return &t.Releases[i], nil
		}
	}
	return nil, apperr.New(apperr.KindNotFound, "RELEASE_NOT_FOUND", "product release was not found")
}
func (t *ReleaseTransaction) Build(id string) (*domain.Build, error) {
	for i := range t.Builds {
		if t.Builds[i].ID == id {
			return &t.Builds[i], nil
		}
	}
	return nil, apperr.NotFound("build", id)
}
func (t *ReleaseTransaction) Upload(id string) (*domain.UploadRecord, error) {
	for i := range t.Uploads {
		if t.Uploads[i].ID == id {
			return &t.Uploads[i], nil
		}
	}
	return nil, apperr.NotFound("upload", id)
}
func (t *ReleaseTransaction) Pointer(product, target, channel string) (*domain.ChannelPointer, error) {
	for i := range t.Pointers {
		p := &t.Pointers[i]
		if p.ProductID == product && p.Target == target && p.Channel == channel {
			return p, nil
		}
	}
	return nil, apperr.New(apperr.KindNotFound, "CHANNEL_POINTER_NOT_FOUND", "channel pointer was not found")
}
func (t *ReleaseTransaction) Hold(ids []string, releaseID, buildID string, hold bool) error {
	for _, id := range ids {
		if id == "" {
			continue
		}
		upload, err := t.Upload(id)
		if err != nil {
			return err
		}
		applyUploadHold(upload, releaseID, buildID, hold)
	}
	return nil
}
func (t *ReleaseTransaction) CheckRevision(r *domain.ProductRelease, expected int) error {
	if expected != r.Revision {
		return apperr.Conflict("RELEASE_REVISION_CONFLICT", "release was modified by another request")
	}
	return nil
}
func (t *ReleaseTransaction) Touch(r *domain.ProductRelease) {
	r.Revision++
	r.UpdatedAt = time.Now().UTC()
	r.RecomputeDerivedStates()
}

func (s *JSONStore) releaseJournalPath() string {
	return filepath.Join(s.dataDir, "release_transaction.json")
}
func (s *JSONStore) channelPoliciesPath() string {
	return filepath.Join(s.dataDir, "channel_policies.json")
}
func (s *JSONStore) releaseTransactionPaths() []string {
	return []string{s.productReleasesPath(), s.channelPointersPath(), s.buildsFile, s.uploadsFile, s.channelPoliciesPath(), s.auditFile, s.notificationsFile, s.notificationDeliveriesFile, filepath.Join(s.dataDir, "release_notification_outbox.json")}
}

// A committed journal is the linearization point. Readers and writers recover
// it under the same mutex before touching projections. A crash during any
// projection can therefore never expose a half-published pointer or lost hold.
func (s *JSONStore) recoverReleaseTransactionLocked() error {
	raw, err := os.ReadFile(s.releaseJournalPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var journal map[string]json.RawMessage
	if err := json.Unmarshal(raw, &journal); err != nil {
		return err
	}
	allowed := map[string]bool{}
	for _, path := range s.releaseTransactionPaths() {
		allowed[path] = true
	}
	for path := range journal {
		if !allowed[path] {
			return fmt.Errorf("invalid release journal projection %q", path)
		}
	}
	for _, path := range s.releaseTransactionPaths() {
		if value, ok := journal[path]; ok {
			if err := writeJSONAtomic(path, value); err != nil {
				return err
			}
		}
	}
	return os.Remove(s.releaseJournalPath())
}

func (s *JSONStore) ReleaseTransaction(update func(*ReleaseTransaction) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.recoverReleaseTransactionLocked(); err != nil {
		return err
	}
	var state ReleaseTransaction
	targets := []any{&state.Releases, &state.Pointers, &state.Builds, &state.Uploads, &state.Policies, &state.Audit, &state.Notifications, &state.Deliveries, &state.Outbox}
	paths := s.releaseTransactionPaths()
	before := make([][]byte, len(paths))
	for i, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil {
			if err := json.Unmarshal(raw, targets[i]); err != nil {
				return err
			}
		}
		before[i], err = json.Marshal(targets[i])
		if err != nil {
			return err
		}
	}
	if err := readReleaseProjection(s.notificationRoutesFile, &state.Routing); err != nil {
		return err
	}
	if err := update(&state); err != nil {
		return err
	}
	state.EnsureNotificationOutbox()
	journal := map[string]json.RawMessage{}
	for i, path := range paths {
		after, err := json.Marshal(targets[i])
		if err != nil {
			return err
		}
		if string(before[i]) != string(after) {
			journal[path] = after
		}
	}
	if len(journal) == 0 {
		return nil
	}
	if err := writeJSONAtomic(s.releaseJournalPath(), journal); err != nil {
		return err
	}
	return s.recoverReleaseTransactionLocked()
}
