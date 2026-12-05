package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

// OCIRegistryStore is the small persistence contract shared by the API and OCI client.
type OCIRegistryStore interface {
	ListOCIRegistries() ([]domain.OCIRegistryProvider, error)
	ReadOCIRegistry(string) (domain.OCIRegistryProvider, error)
	CreateOCIRegistry(domain.OCIRegistryProvider) error
	UpdateOCIRegistry(domain.OCIRegistryProvider, time.Time) error
	DeleteOCIRegistry(string) error
}

func ociRegistryNotFound() error {
	return apperr.New(apperr.KindNotFound, "OCI_REGISTRY_NOT_FOUND", "OCI registry provider was not found")
}

func (s *JSONStore) readOCIRegistriesLocked() ([]domain.OCIRegistryProvider, error) {
	payload, err := os.ReadFile(filepath.Join(s.dataDir, "oci_registry_providers.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []domain.OCIRegistryProvider{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rows []domain.OCIRegistryProvider
	if err := json.Unmarshal(payload, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []domain.OCIRegistryProvider{}
	}
	return rows, nil
}

func (s *JSONStore) ListOCIRegistries() ([]domain.OCIRegistryProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.readOCIRegistriesLocked()
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows, err
}

func (s *JSONStore) ReadOCIRegistry(id string) (domain.OCIRegistryProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.readOCIRegistriesLocked()
	if err != nil {
		return domain.OCIRegistryProvider{}, err
	}
	for _, row := range rows {
		if row.ID == id {
			return row, nil
		}
	}
	return domain.OCIRegistryProvider{}, ociRegistryNotFound()
}

func normalizeStoredOCIProvider(provider domain.OCIRegistryProvider) (domain.OCIRegistryProvider, error) {
	provider, err := provider.Normalize()
	if err != nil {
		return provider, apperr.Validation("OCI_REGISTRY_INVALID", err.Error())
	}
	return provider, nil
}

func (s *JSONStore) CreateOCIRegistry(provider domain.OCIRegistryProvider) error {
	var err error
	provider, err = normalizeStoredOCIProvider(provider)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.readOCIRegistriesLocked()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.ID == provider.ID {
			return apperr.Conflict("OCI_REGISTRY_CONFLICT", "OCI registry id already exists")
		}
	}
	rows = append(rows, provider)
	return writeJSONAtomic(filepath.Join(s.dataDir, "oci_registry_providers.json"), rows)
}

func (s *JSONStore) UpdateOCIRegistry(provider domain.OCIRegistryProvider, expected time.Time) error {
	var err error
	provider, err = normalizeStoredOCIProvider(provider)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.readOCIRegistriesLocked()
	if err != nil {
		return err
	}
	for i := range rows {
		if rows[i].ID != provider.ID {
			continue
		}
		if !rows[i].UpdatedAt.Equal(expected) {
			return apperr.Conflict("OCI_REGISTRY_CONFLICT", "OCI registry changed concurrently")
		}
		rows[i] = provider
		return writeJSONAtomic(filepath.Join(s.dataDir, "oci_registry_providers.json"), rows)
	}
	return ociRegistryNotFound()
}

func (s *JSONStore) DeleteOCIRegistry(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.readOCIRegistriesLocked()
	if err != nil {
		return err
	}
	for i := range rows {
		if rows[i].ID == id {
			return writeJSONAtomic(filepath.Join(s.dataDir, "oci_registry_providers.json"), append(rows[:i], rows[i+1:]...))
		}
	}
	return ociRegistryNotFound()
}
