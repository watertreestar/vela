package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

const notificationReaderReadAtSQL = `coalesce(n.read_at, s.read_at,
 case when s.compacted then timestamptz '1970-01-01 00:00:00+00' end)`

func scanNotificationReader(row interface{ Scan(...any) error }) (domain.Notification, error) {
	var raw []byte
	var readAt sql.NullTime
	if err := row.Scan(&raw, &readAt); err != nil {
		return domain.Notification{}, err
	}
	var n domain.Notification
	if err := json.Unmarshal(raw, &n); err != nil {
		return domain.Notification{}, err
	}
	n.ReadAt = nil
	if readAt.Valid {
		stamp := readAt.Time.UTC()
		n.ReadAt = &stamp
	}
	return n, nil
}

func notificationReaderQuery(filter domain.NotificationFilter) (string, []any) {
	key, pattern := "", ".*" // internal callers retain the legacy delivery view
	if filter.Reader != nil {
		key, pattern = filter.Reader.Key, filter.Reader.TypePattern()
	}
	query := ` from notifications n left join notification_reader_states s
 on s.notification_id = n.id and s.reader_key = $1
 where n.type ~ $2
 and ($3 = '' or n.type = $3)
 and ($4 = '' or n.severity = $4)
 and ($5 = '' or n.resource_type = $5)
 and ($6 = '' or n.resource_id = $6)
 and ($7 = '' or n.build_id = $7)
 and ($8 = '' or n.product_id = $8)
 and ($9 = '' or n.upload_id = $9)
 and ($10 = '' or n.runner_id = $10)
 and ($11 = '' or ($11 = 'read' and ` + notificationReaderReadAtSQL + ` is not null)
   or ($11 = 'unread' and ` + notificationReaderReadAtSQL + ` is null))

 and ($12::timestamptz is null or n.created_at < $12
   or (n.created_at = $12 and n.id < $13))`
	var before *time.Time
	id := ""
	if filter.Before != nil {
		before, id = &filter.Before.CreatedAt, filter.Before.ID
	}
	return query, []any{key, pattern,
		filter.Type, filter.Severity, filter.ResourceType, filter.ResourceID, filter.BuildID,
		filter.ProductID, filter.UploadID, filter.RunnerID, filter.ReadStatus, before, id}
}

func (s *PostgresStore) CountNotifications(filter domain.NotificationFilter) (int64, error) {
	query, args := notificationReaderQuery(filter)
	var count int64
	err := s.db.QueryRow(`select count(*)`+query, args...).Scan(&count)
	return count, err
}

func (s *PostgresStore) ListNotifications(filter domain.NotificationFilter) ([]domain.Notification, error) {
	query, args := notificationReaderQuery(filter)
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	args = append(args, limit)
	rows, err := s.db.Query(`select n.payload, `+notificationReaderReadAtSQL+query+
		` order by n.created_at desc, n.id desc limit $14`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Notification, 0)
	for rows.Next() {
		n, err := scanNotificationReader(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, n)
	}
	return result, rows.Err()
}

func (s *PostgresStore) NotificationStorageStats() (domain.NotificationStorageStats, error) {
	var stats domain.NotificationStorageStats
	err := s.db.QueryRow(`select (select count(*) from notifications),
 (select count(*) from notification_reader_states where not compacted),
 (select count(*) from notification_reader_states where compacted),
 pg_total_relation_size('notifications') + pg_total_relation_size('notification_reader_states')`).
		Scan(&stats.Notifications, &stats.Details, &stats.Tombstones, &stats.Bytes)
	return stats, err
}

func (s *PostgresStore) MarkNotificationRead(id string, reader domain.NotificationReader) (domain.Notification, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return domain.Notification{}, err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`insert into notification_reader_states (notification_id, reader_key, read_at)
 select id, $2, $3 from notifications where id = $1 and type ~ $4 and read_at is null
 on conflict (notification_id, reader_key) do nothing`, id, reader.Key, time.Now().UTC(), reader.TypePattern())
	if err != nil {
		return domain.Notification{}, err
	}
	n, err := scanNotificationReader(tx.QueryRow(`select n.payload, `+notificationReaderReadAtSQL+`
 from notifications n left join notification_reader_states s
 on s.notification_id = n.id and s.reader_key = $2
 where n.id = $1 and n.type ~ $3`, id, reader.Key, reader.TypePattern()))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Notification{}, apperr.NotFound("notification", id)
	}
	if err != nil {
		return domain.Notification{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Notification{}, err
	}
	return n, nil
}

func (s *PostgresStore) MarkAllNotificationsRead(reader domain.NotificationReader) ([]domain.Notification, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`with marked as (
 insert into notification_reader_states (notification_id, reader_key, read_at)
 select id, $1, $2 from notifications where type ~ $3 and read_at is null
 order by id on conflict (notification_id, reader_key) do nothing
 returning notification_id, read_at)
 select n.payload, marked.read_at from marked join notifications n on n.id = marked.notification_id
 order by n.created_at desc, n.id desc`, reader.Key, time.Now().UTC(), reader.TypePattern())
	if err != nil {
		return nil, err
	}
	changed := make([]domain.Notification, 0)
	for rows.Next() {
		n, err := scanNotificationReader(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		changed = append(changed, n)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return changed, nil
}

func (s *PostgresStore) PruneReadNotificationsBefore(before time.Time) (int, error) {
	result, err := s.db.Exec(`update notification_reader_states set read_at = null, compacted = true
 where not compacted and read_at <= $1`, before)
	if err != nil {
		return 0, err
	}
	count, err := result.RowsAffected()
	return int(count), err
}
