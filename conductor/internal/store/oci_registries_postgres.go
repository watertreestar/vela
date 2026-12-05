package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

// OCIRegistrySchema is included in the normal PostgreSQL schema migration.
const OCIRegistrySchema = `create table if not exists oci_registry_providers (
 id text primary key,
 payload jsonb not null,
 updated_at timestamptz not null
);`

func (s *PostgresStore) ListOCIRegistries() ([]domain.OCIRegistryProvider, error) {
	rows, err := s.db.Query(`select payload from oci_registry_providers order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	providers := []domain.OCIRegistryProvider{}
	for rows.Next() {
		var payload []byte
		var provider domain.OCIRegistryProvider
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &provider); err != nil {
			return nil, err
		}
		providers = append(providers, provider)
	}
	return providers, rows.Err()
}

func (s *PostgresStore) ReadOCIRegistry(id string) (domain.OCIRegistryProvider, error) {
	var payload []byte
	err := s.db.QueryRow(`select payload from oci_registry_providers where id=$1`, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.OCIRegistryProvider{}, ociRegistryNotFound()
	}
	if err != nil {
		return domain.OCIRegistryProvider{}, err
	}
	var provider domain.OCIRegistryProvider
	if err := json.Unmarshal(payload, &provider); err != nil {
		return provider, err
	}
	return provider, nil
}

func (s *PostgresStore) CreateOCIRegistry(provider domain.OCIRegistryProvider) error {
	var err error
	provider, err = normalizeStoredOCIProvider(provider)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(provider)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into oci_registry_providers(id,payload,updated_at) values($1,$2::jsonb,$3)`, provider.ID, string(payload), provider.UpdatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperr.Conflict("OCI_REGISTRY_CONFLICT", "OCI registry id already exists")
	}
	return err
}

func (s *PostgresStore) UpdateOCIRegistry(provider domain.OCIRegistryProvider, expected time.Time) error {
	var err error
	provider, err = normalizeStoredOCIProvider(provider)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(provider)
	if err != nil {
		return err
	}
	result, err := s.db.Exec(`update oci_registry_providers set payload=$2::jsonb,updated_at=$3 where id=$1 and updated_at=$4`, provider.ID, string(payload), provider.UpdatedAt, expected)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		if _, err := s.ReadOCIRegistry(provider.ID); err != nil {
			return err
		}
		return apperr.Conflict("OCI_REGISTRY_CONFLICT", "OCI registry changed concurrently")
	}
	return nil
}

func (s *PostgresStore) DeleteOCIRegistry(id string) error {
	result, err := s.db.Exec(`delete from oci_registry_providers where id=$1`, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ociRegistryNotFound()
	}
	return nil
}
