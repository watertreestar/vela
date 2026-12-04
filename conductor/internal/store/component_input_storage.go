package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"vela/conductor/internal/domain"
)

func (s *JSONStore) ReadComponentInputStorageSettings() (domain.ArtifactStorageSettings, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload, err := os.ReadFile(filepath.Join(filepath.Dir(s.artifactStorageFile), "component_input_storage.json"))
	if errors.Is(err, os.ErrNotExist) {
		return domain.ArtifactStorageSettings{}, false, nil
	}
	if err != nil {
		return domain.ArtifactStorageSettings{}, false, err
	}
	var settings domain.ArtifactStorageSettings
	if err := json.Unmarshal(payload, &settings); err != nil {
		return domain.ArtifactStorageSettings{}, false, err
	}
	return settings, true, nil
}

func (s *JSONStore) WriteComponentInputStorageSettings(settings domain.ArtifactStorageSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(filepath.Join(filepath.Dir(s.artifactStorageFile), "component_input_storage.json"), settings)
}

func (s *PostgresStore) ReadComponentInputStorageSettings() (domain.ArtifactStorageSettings, bool, error) {
	var payload []byte
	err := s.db.QueryRow(`select payload from system_settings where key = 'component-input-storage'`).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ArtifactStorageSettings{}, false, nil
	}
	if err != nil {
		return domain.ArtifactStorageSettings{}, false, err
	}
	var settings domain.ArtifactStorageSettings
	if err := json.Unmarshal(payload, &settings); err != nil {
		return domain.ArtifactStorageSettings{}, false, err
	}
	return settings, true, nil
}

func (s *PostgresStore) WriteComponentInputStorageSettings(settings domain.ArtifactStorageSettings) error {
	payload, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into system_settings (key,payload,updated_at) values ('component-input-storage',$1::jsonb,$2) on conflict (key) do update set payload=excluded.payload,updated_at=excluded.updated_at`, string(payload), settings.UpdatedAt)
	return err
}
