package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"time"

	"vela/conductor/internal/domain"
)

var ErrComponentVersionConflict = errors.New("component version already registered with different content, location, or provenance")

// RegisteredAt is assigned by the caller; a replay retains the original time.
func registerComponent(rows []domain.ComponentVersion, v domain.ComponentVersion) ([]domain.ComponentVersion, bool, error) {
	if err := v.Validate(); err != nil {
		return nil, false, err
	}
	for _, old := range rows {
		if old.Output.ComponentID != v.Output.ComponentID || old.Output.Version != v.Output.Version || old.Output.Platform != v.Output.Platform {
			continue
		}
		candidate := v
		candidate.RegisteredAt = old.RegisteredAt
		if !reflect.DeepEqual(candidate, old) {
			return nil, false, ErrComponentVersionConflict
		}
		return rows, false, nil
	}
	return append(rows, v), true, nil
}
func sortComponents(rows []domain.ComponentVersion) {
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i].Output, rows[j].Output
		if a.ComponentID != b.ComponentID {
			return a.ComponentID < b.ComponentID
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return a.Platform < b.Platform
	})
}
func (s *JSONStore) readComponentVersions() ([]domain.ComponentVersion, error) {
	payload, err := os.ReadFile(filepath.Join(filepath.Dir(s.artifactStorageFile), "component_versions.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []domain.ComponentVersion{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rows []domain.ComponentVersion
	err = json.Unmarshal(payload, &rows)
	return rows, err
}
func (s *JSONStore) ListComponentVersions() ([]domain.ComponentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.readComponentVersions()
	sortComponents(rows)
	return rows, err
}
func (s *JSONStore) RegisterComponentVersion(v domain.ComponentVersion) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.readComponentVersions()
	if err != nil {
		return false, err
	}
	rows, created, err := registerComponent(rows, v)
	if err != nil || !created {
		return false, err
	}
	err = writeJSONAtomic(filepath.Join(filepath.Dir(s.artifactStorageFile), "component_versions.json"), rows)
	return err == nil, err
}

// First catalog slice uses one transactional system_settings document. This
// intentionally targets a small single-instance catalog, not a scalable registry.
func (s *PostgresStore) ListComponentVersions() ([]domain.ComponentVersion, error) {
	var payload []byte
	err := s.db.QueryRow(`select payload from system_settings where key = 'component-versions-v1'`).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return []domain.ComponentVersion{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rows []domain.ComponentVersion
	err = json.Unmarshal(payload, &rows)
	sortComponents(rows)
	return rows, err
}
func (s *PostgresStore) RegisterComponentVersion(v domain.ComponentVersion) (bool, error) {
	if err := v.Validate(); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`insert into system_settings (key,payload,updated_at) values ('component-versions-v1','[]'::jsonb,$1) on conflict (key) do nothing`, time.Now().UTC())
	if err != nil {
		return false, err
	}
	var payload []byte
	if err = tx.QueryRow(`select payload from system_settings where key = 'component-versions-v1' for update`).Scan(&payload); err != nil {
		return false, err
	}
	var rows []domain.ComponentVersion
	if err = json.Unmarshal(payload, &rows); err != nil {
		return false, err
	}
	rows, created, err := registerComponent(rows, v)
	if err != nil || !created {
		return false, err
	}
	payload, err = json.Marshal(rows)
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(`update system_settings set payload=$1::jsonb,updated_at=$2 where key='component-versions-v1'`, string(payload), time.Now().UTC()); err != nil {
		return false, err
	}
	err = tx.Commit()
	return err == nil, err
}
