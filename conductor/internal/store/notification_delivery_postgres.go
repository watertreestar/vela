package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func (s *PostgresStore) CreateNotificationDelivery(delivery domain.NotificationDelivery) error {
	payload, err := json.Marshal(delivery)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into notification_deliveries (id, notification_id, route_id, status, created_at, updated_at, payload) values ($1, $2, $3, $4, $5, $6, $7::jsonb)`, delivery.ID, delivery.NotificationID, delivery.RouteID, delivery.Status, delivery.CreatedAt, delivery.UpdatedAt, string(payload))
	return err
}

func (s *PostgresStore) ReadNotificationDelivery(id string) (domain.NotificationDelivery, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from notification_deliveries where id = $1`, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotificationDelivery{}, apperr.NotFound("notification delivery", id)
		}
		return domain.NotificationDelivery{}, err
	}
	var delivery domain.NotificationDelivery
	if err := json.Unmarshal(raw, &delivery); err != nil {
		return domain.NotificationDelivery{}, err
	}
	return delivery, nil
}

func (s *PostgresStore) UpdateNotificationDelivery(delivery domain.NotificationDelivery) error {
	payload, err := json.Marshal(delivery)
	if err != nil {
		return err
	}
	result, err := s.db.Exec(`update notification_deliveries set status = $2, updated_at = $3, payload = $4::jsonb where id = $1`, delivery.ID, delivery.Status, delivery.UpdatedAt, string(payload))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return apperr.NotFound("notification delivery", delivery.ID)
	}
	return nil
}

func (s *PostgresStore) ListNotificationDeliveries(filter domain.NotificationDeliveryFilter) ([]domain.NotificationDelivery, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.Query(`select payload from notification_deliveries where ($1 = '' or notification_id = $1) and ($2 = '' or payload->>'buildId' = $2) and ($3 = '' or route_id = $3) and ($4 = '' or status = $4) order by created_at desc limit $5`, filter.NotificationID, filter.BuildID, filter.RouteID, filter.Status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.NotificationDelivery{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var delivery domain.NotificationDelivery
		if err := json.Unmarshal(raw, &delivery); err != nil {
			return nil, err
		}
		result = append(result, delivery)
	}
	return result, rows.Err()
}
