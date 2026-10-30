package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"vela/conductor/internal/domain"
)

func (s *JSONStore) ReadStorageProviders() ([]domain.StorageProviderSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload, err := os.ReadFile(filepath.Join(filepath.Dir(s.artifactStorageFile), "storage_providers.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var providers []domain.StorageProviderSnapshot
	err = json.Unmarshal(payload, &providers)
	return providers, err
}
func (s *JSONStore) WriteStorageProviders(providers []domain.StorageProviderSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(filepath.Join(filepath.Dir(s.artifactStorageFile), "storage_providers.json"), providers)
}
func (s *PostgresStore) ReadStorageProviders() ([]domain.StorageProviderSnapshot, error) {
	var payload []byte
	err := s.db.QueryRow(`select payload from system_settings where key = 'storage-providers'`).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var providers []domain.StorageProviderSnapshot
	err = json.Unmarshal(payload, &providers)
	return providers, err
}
func (s *PostgresStore) WriteStorageProviders(providers []domain.StorageProviderSnapshot) error {
	payload, err := json.Marshal(providers)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into system_settings (key, payload, updated_at) values ('storage-providers', $1::jsonb, $2) on conflict (key) do update set payload = excluded.payload, updated_at = excluded.updated_at`, string(payload), time.Now().UTC())
	return err
}
