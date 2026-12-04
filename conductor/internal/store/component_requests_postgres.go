package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"vela/conductor/internal/domain"
)

const componentLedgerKey = "component-delivery-ledger-v1"

func (s *PostgresStore) readComponentLedger() (componentLedger, error) {
	var payload []byte
	err := s.db.QueryRow(`select payload from system_settings where key = $1`, componentLedgerKey).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return componentLedger{Requests: []domain.ComponentBuildRequest{}, Versions: []domain.ComponentVersion{}}, nil
	}
	if err != nil {
		return componentLedger{}, err
	}
	var ledger componentLedger
	err = json.Unmarshal(payload, &ledger)
	return ledger, err
}

// All catalog writers lock the same new ledger row first. Creating/locking this
// row also serializes the first writers without mutating the historical catalog.
func (s *PostgresStore) lockComponentLedger() (*sql.Tx, componentLedger, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, componentLedger{}, err
	}
	if _, err = tx.Exec(`insert into system_settings (key,payload,updated_at) values ($1,'{"requests":[],"versions":[]}'::jsonb,$2) on conflict (key) do nothing`, componentLedgerKey, time.Now().UTC()); err != nil {
		_ = tx.Rollback()
		return nil, componentLedger{}, err
	}
	var payload []byte
	if err = tx.QueryRow(`select payload from system_settings where key = $1 for update`, componentLedgerKey).Scan(&payload); err != nil {
		_ = tx.Rollback()
		return nil, componentLedger{}, err
	}
	var ledger componentLedger
	if err = json.Unmarshal(payload, &ledger); err != nil {
		_ = tx.Rollback()
		return nil, componentLedger{}, err
	}
	return tx, ledger, nil
}

func saveComponentLedger(tx *sql.Tx, ledger componentLedger) error {
	payload, err := json.Marshal(ledger)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(`update system_settings set payload=$1::jsonb,updated_at=$2 where key=$3`, string(payload), time.Now().UTC(), componentLedgerKey); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) CreateComponentBuildRequest(request domain.ComponentBuildRequest) (domain.ComponentBuildRequest, bool, error) {
	tx, ledger, err := s.lockComponentLedger()
	if err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	defer tx.Rollback()
	request, created, err := createComponentRequest(&ledger, request)
	if err != nil || !created {
		return request, false, err
	}
	if err := saveComponentLedger(tx, ledger); err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	return request, true, nil
}

func (s *PostgresStore) ReadComponentBuildRequest(id string) (domain.ComponentBuildRequest, error) {
	ledger, err := s.readComponentLedger()
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	index, err := componentRequestIndex(ledger, id)
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	return ledger.Requests[index], nil
}

func (s *PostgresStore) ListComponentBuildRequests() ([]domain.ComponentBuildRequest, error) {
	ledger, err := s.readComponentLedger()
	sortComponentRequests(ledger.Requests)
	return ledger.Requests, err
}

func (s *PostgresStore) UpdateComponentBuildRequest(id string, revision int, update func(*domain.ComponentBuildRequest) error) (domain.ComponentBuildRequest, error) {
	tx, ledger, err := s.lockComponentLedger()
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	defer tx.Rollback()
	request, err := updateComponentRequest(&ledger, id, revision, update)
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	if err := saveComponentLedger(tx, ledger); err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	return request, nil
}

func (s *PostgresStore) CommitComponentBuildOutputs(id string, revision int, versions []domain.ComponentVersion) (domain.ComponentBuildRequest, error) {
	tx, ledger, err := s.lockComponentLedger()
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	defer tx.Rollback()
	var payload []byte
	err = tx.QueryRow(`select payload from system_settings where key = 'component-versions-v1'`).Scan(&payload)
	var legacy []domain.ComponentVersion
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.ComponentBuildRequest{}, err
	}
	if err == nil {
		if err := json.Unmarshal(payload, &legacy); err != nil {
			return domain.ComponentBuildRequest{}, err
		}
	}
	request, err := commitComponentOutputs(&ledger, legacy, id, revision, versions)
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	if err := saveComponentLedger(tx, ledger); err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	return request, nil
}
