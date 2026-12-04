package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"vela/conductor/internal/domain"
)

var ErrComponentVersionConflict = errors.New("component version already registered with different content, location, or provenance")

// RegisteredAt is assigned by the caller; a replay retains the original time.
func registerComponent(rows []domain.ComponentVersion, v domain.ComponentVersion) ([]domain.ComponentVersion, bool, error) {
	if err := v.Validate(); err != nil {
		return nil, false, err
	}
	for _, old := range rows {
		if v.ID != "" && old.ID == v.ID && (old.Output.ComponentID != v.Output.ComponentID || old.Output.Version != v.Output.Version || old.Output.Platform != v.Output.Platform) {
			return nil, false, componentVersionConflict()
		}
	}
	for _, old := range rows {
		if old.Output.ComponentID != v.Output.ComponentID || old.Output.Version != v.Output.Version || old.Output.Platform != v.Output.Platform {
			continue
		}
		candidate := v
		candidate.RegisteredAt = old.RegisteredAt
		if !reflect.DeepEqual(candidate, old) {
			return nil, false, componentVersionConflict()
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
	if err != nil {
		return nil, err
	}
	ledger, err := s.readComponentLedger()
	if err != nil {
		return nil, err
	}
	rows = append(rows, ledger.Versions...)
	sortComponents(rows)
	return rows, nil
}

func (s *JSONStore) RegisterComponentVersion(v domain.ComponentVersion) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	legacy, err := s.readComponentVersions()
	if err != nil {
		return false, err
	}
	ledger, err := s.readComponentLedger()
	if err != nil {
		return false, err
	}
	_, created, err := registerComponent(append(legacy, ledger.Versions...), v)
	if err != nil || !created {
		return false, err
	}
	ledger.Versions = append(ledger.Versions, v)
	err = writeJSONAtomic(s.componentLedgerFile(), ledger)
	return err == nil, err
}

// Reading both generations in one statement gives consumers a single snapshot.
func (s *PostgresStore) ListComponentVersions() ([]domain.ComponentVersion, error) {
	result, err := s.db.Query(`select key,payload from system_settings where key in ('component-versions-v1','component-delivery-ledger-v1')`)
	if err != nil {
		return nil, err
	}
	defer result.Close()
	rows := []domain.ComponentVersion{}
	for result.Next() {
		var key string
		var payload []byte
		if err := result.Scan(&key, &payload); err != nil {
			return nil, err
		}
		if key == componentLedgerKey {
			var ledger componentLedger
			if err := json.Unmarshal(payload, &ledger); err != nil {
				return nil, err
			}
			rows = append(rows, ledger.Versions...)
		} else {
			var legacy []domain.ComponentVersion
			if err := json.Unmarshal(payload, &legacy); err != nil {
				return nil, err
			}
			rows = append(rows, legacy...)
		}
	}
	if err := result.Err(); err != nil {
		return nil, err
	}
	sortComponents(rows)
	return rows, nil
}

func (s *PostgresStore) RegisterComponentVersion(v domain.ComponentVersion) (bool, error) {
	tx, ledger, err := s.lockComponentLedger()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var payload []byte
	err = tx.QueryRow(`select payload from system_settings where key = 'component-versions-v1'`).Scan(&payload)
	var legacy []domain.ComponentVersion
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil {
		if err := json.Unmarshal(payload, &legacy); err != nil {
			return false, err
		}
	}
	_, created, err := registerComponent(append(legacy, ledger.Versions...), v)
	if err != nil || !created {
		return false, err
	}
	ledger.Versions = append(ledger.Versions, v)
	err = saveComponentLedger(tx, ledger)
	return err == nil, err
}
