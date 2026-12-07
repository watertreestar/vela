package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func (s *JSONStore) ReadComponentBuildPolicySettings() (domain.ComponentBuildPolicySettings, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload, err := os.ReadFile(filepath.Join(filepath.Dir(s.artifactStorageFile), "component_build_policy.json"))
	if errors.Is(err, os.ErrNotExist) {
		return domain.ComponentBuildPolicySettings{}, false, nil
	}
	if err != nil {
		return domain.ComponentBuildPolicySettings{}, false, err
	}
	var settings domain.ComponentBuildPolicySettings
	if err := json.Unmarshal(payload, &settings); err != nil {
		return domain.ComponentBuildPolicySettings{}, false, err
	}
	if settings.Policies == nil {
		settings.Policies = []domain.ComponentBuildPolicy{}
	}
	return settings, true, nil
}

func (s *JSONStore) WriteComponentBuildPolicySettings(settings domain.ComponentBuildPolicySettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if settings.Policies == nil {
		settings.Policies = []domain.ComponentBuildPolicy{}
	}
	return writeJSONAtomic(filepath.Join(filepath.Dir(s.artifactStorageFile), "component_build_policy.json"), settings)
}

func (s *PostgresStore) ReadComponentBuildPolicySettings() (domain.ComponentBuildPolicySettings, bool, error) {
	var payload []byte
	err := s.db.QueryRow(`select payload from system_settings where key = 'component-build-policy'`).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ComponentBuildPolicySettings{}, false, nil
	}
	if err != nil {
		return domain.ComponentBuildPolicySettings{}, false, err
	}
	var settings domain.ComponentBuildPolicySettings
	if err := json.Unmarshal(payload, &settings); err != nil {
		return domain.ComponentBuildPolicySettings{}, false, err
	}
	if settings.Policies == nil {
		settings.Policies = []domain.ComponentBuildPolicy{}
	}
	return settings, true, nil
}

func (s *PostgresStore) WriteComponentBuildPolicySettings(settings domain.ComponentBuildPolicySettings) error {
	if settings.Policies == nil {
		settings.Policies = []domain.ComponentBuildPolicy{}
	}
	payload, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`insert into system_settings (key,payload,updated_at) values ('component-build-policy',$1::jsonb,$2) on conflict (key) do update set payload=excluded.payload,updated_at=excluded.updated_at`,
		string(payload),
		settings.UpdatedAt,
	)
	return err
}

func (s *JSONStore) CreateProduct(id string, raw json.RawMessage) (domain.Product, error) {
	var product domain.Product
	if err := json.Unmarshal(raw, &product); err != nil {
		return domain.Product{}, err
	}
	if product.ID == "" {
		product.ID = id
	}
	if product.ID != id {
		return domain.Product{}, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("manifest id %q does not match product %q", product.ID, id)).
			WithField("id")
	}
	s.mu.Lock()
	file := filepath.Join(s.productsDir, id, "product.json")
	if _, err := os.Stat(file); err == nil {
		s.mu.Unlock()
		return domain.Product{}, apperr.Conflict("PRODUCT_ALREADY_EXISTS", fmt.Sprintf("product %q already exists", id))
	}
	dir := filepath.Join(s.productsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.mu.Unlock()
		return domain.Product{}, err
	}
	content, err := json.MarshalIndent(product, "", "  ")
	if err != nil {
		s.mu.Unlock()
		return domain.Product{}, err
	}
	if err := os.WriteFile(file, content, 0o644); err != nil {
		s.mu.Unlock()
		return domain.Product{}, err
	}
	s.mu.Unlock()
	if err := s.saveManifestRevision(id, content, "product created"); err != nil {
		return domain.Product{}, err
	}
	return product, nil
}

func (s *PostgresStore) CreateProduct(id string, raw json.RawMessage) (domain.Product, error) {
	var product domain.Product
	if err := json.Unmarshal(raw, &product); err != nil {
		return domain.Product{}, err
	}
	if product.ID == "" {
		product.ID = id
	}
	if product.ID != id {
		return domain.Product{}, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("manifest id %q does not match product %q", product.ID, id)).
			WithField("id")
	}
	content, err := json.Marshal(product)
	if err != nil {
		return domain.Product{}, err
	}
	result, err := s.db.Exec(`
insert into products (id, manifest, updated_at)
values ($1, $2::jsonb, now())
on conflict (id) do nothing
`, id, string(content))
	if err != nil {
		return domain.Product{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Product{}, err
	}
	if affected == 0 {
		return domain.Product{}, apperr.Conflict("PRODUCT_ALREADY_EXISTS", fmt.Sprintf("product %q already exists", id))
	}
	if err := s.saveManifestRevision(id, content, "product created"); err != nil {
		return domain.Product{}, err
	}
	return product, nil
}
