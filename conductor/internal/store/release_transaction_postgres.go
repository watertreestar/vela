package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"

	"vela/conductor/internal/domain"
)

// The release transaction locks the small governance tables and the participating
// build/upload catalogs in one fixed order. Existing build/upload writers use
// ordinary PostgreSQL row writes and therefore serialize with this lock too.
func (s *PostgresStore) ReleaseTransaction(update func(*ReleaseTransaction) error) error {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`lock table builds, uploads, product_releases, channel_pointers, system_settings, audit_events, notifications, notification_deliveries in share row exclusive mode`); err != nil {
		return err
	}
	var state ReleaseTransaction
	if err := loadReleaseRows(tx, `select payload from product_releases order by id`, &state.Releases); err != nil {
		return err
	}
	if err := loadReleaseRows(tx, `select payload from channel_pointers order by product_id, target, channel`, &state.Pointers); err != nil {
		return err
	}
	if err := loadReleaseRows(tx, `select payload from builds order by id`, &state.Builds); err != nil {
		return err
	}
	if err := loadReleaseRows(tx, `select payload from uploads order by id`, &state.Uploads); err != nil {
		return err
	}
	if err := loadReleaseRows(tx, `select payload from audit_events order by id`, &state.Audit); err != nil {
		return err
	}
	if err := loadReleaseRows(tx, `select payload from notifications order by id`, &state.Notifications); err != nil {
		return err
	}
	if err := loadReleaseRows(tx, `select payload from notification_deliveries order by id`, &state.Deliveries); err != nil {
		return err
	}
	var routingRaw, outboxRaw []byte
	if err := tx.QueryRow(`select payload from system_settings where key='notification-routing'`).Scan(&routingRaw); err != nil && err != sql.ErrNoRows {
		return err
	}
	if len(routingRaw) > 0 {
		if err := json.Unmarshal(routingRaw, &state.Routing); err != nil {
			return err
		}
	}
	if err := tx.QueryRow(`select payload from system_settings where key='release_notification_outbox'`).Scan(&outboxRaw); err != nil && err != sql.ErrNoRows {
		return err
	}
	if len(outboxRaw) > 0 {
		if err := json.Unmarshal(outboxRaw, &state.Outbox); err != nil {
			return err
		}
	}
	var policies []byte
	if err := tx.QueryRow(`select payload from system_settings where key = 'release_channel_policies'`).Scan(&policies); err != nil && err != sql.ErrNoRows {
		return err
	}
	if len(policies) > 0 {
		if err := json.Unmarshal(policies, &state.Policies); err != nil {
			return err
		}
	}
	beforeRaw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	var before ReleaseTransaction
	if err := json.Unmarshal(beforeRaw, &before); err != nil {
		return err
	}
	if err := update(&state); err != nil {
		return err
	}
	state.EnsureNotificationOutbox()
	for _, r := range state.Releases {
		if unchangedRelease(before.Releases, r) {
			continue
		}
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`insert into product_releases (id,product_id,version,target_channel,docs_status,artifacts_status,repackage_status,release_status,revision,payload,created_at,updated_at,published_at) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13) on conflict (id) do update set docs_status=excluded.docs_status,artifacts_status=excluded.artifacts_status,repackage_status=excluded.repackage_status,release_status=excluded.release_status,revision=excluded.revision,payload=excluded.payload,updated_at=excluded.updated_at,published_at=excluded.published_at`, r.ID, r.ProductID, r.Version, r.TargetChannel, r.DocsStatus, r.ArtifactsStatus, r.RepackageStatus, r.ReleaseStatus, r.Revision, string(raw), r.CreatedAt, r.UpdatedAt, r.PublishedAt); err != nil {
			return err
		}
	}
	for _, b := range state.Builds {
		if unchangedBuild(before.Builds, b) {
			continue
		}
		if err := s.saveBuild(ctx, tx, b); err != nil {
			return err
		}
	}
	for _, u := range state.Uploads {
		if unchangedUpload(before.Uploads, u) {
			continue
		}
		raw, err := json.Marshal(u)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`update uploads set payload=$2::jsonb where id=$1`, u.ID, string(raw)); err != nil {
			return err
		}
	}
	for _, p := range state.Pointers {
		if unchangedPointer(before.Pointers, p) {
			continue
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`insert into channel_pointers (product_id,target,channel,current_product_release_id,current_build_id,current_version,payload,updated_at) values ($1,$2,$3,$4,$5,$6,$7::jsonb,$8) on conflict (product_id,target,channel) do update set current_product_release_id=excluded.current_product_release_id,current_build_id=excluded.current_build_id,current_version=excluded.current_version,payload=excluded.payload,updated_at=excluded.updated_at`, p.ProductID, p.Target, p.Channel, p.CurrentProductReleaseID, p.CurrentBuildID, p.CurrentVersion, string(raw), p.UpdatedAt); err != nil {
			return err
		}
	}
	if !reflect.DeepEqual(before.Policies, state.Policies) {
		raw, err := json.Marshal(state.Policies)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`insert into system_settings(key,payload,updated_at) values ('release_channel_policies',$1::jsonb,now()) on conflict(key) do update set payload=excluded.payload,updated_at=excluded.updated_at`, string(raw)); err != nil {
			return err
		}
	}
	for _, a := range state.Audit {
		if existingAudit(before.Audit, a.ID) {
			continue
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		metadata, err := json.Marshal(a.Metadata)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`insert into audit_events(id,action,actor_id,actor_role,resource_type,resource_id,product_id,build_id,upload_id,request_id,correlation_id,status,summary,metadata,payload,created_at) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15::jsonb,$16)`, a.ID, a.Action, a.ActorID, a.ActorRole, a.ResourceType, a.ResourceID, a.ProductID, a.BuildID, a.UploadID, a.RequestID, a.CorrelationID, a.Status, a.Summary, string(metadata), string(raw), a.Time); err != nil {
			return err
		}
	}
	for _, n := range state.Notifications {
		unchanged := false
		for _, old := range before.Notifications {
			if old.ID == n.ID {
				unchanged = reflect.DeepEqual(old, n)
				break
			}
		}
		if unchanged {
			continue
		}
		raw, err := json.Marshal(n)
		if err != nil {
			return err
		}
		metadata, err := json.Marshal(n.Metadata)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`insert into notifications(id,type,severity,resource_type,resource_id,product_id,build_id,upload_id,runner_id,read_at,metadata,payload,created_at) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12::jsonb,$13) on conflict(id) do update set metadata=excluded.metadata,payload=excluded.payload`, n.ID, n.Type, n.Severity, n.ResourceType, n.ResourceID, n.ProductID, n.BuildID, n.UploadID, n.RunnerID, n.ReadAt, string(metadata), string(raw), n.CreatedAt); err != nil {
			return err
		}
	}
	if !reflect.DeepEqual(before.Outbox, state.Outbox) {
		raw, err := json.Marshal(state.Outbox)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`insert into system_settings(key,payload,updated_at) values ('release_notification_outbox',$1::jsonb,now()) on conflict(key) do update set payload=excluded.payload,updated_at=excluded.updated_at`, string(raw)); err != nil {
			return err
		}
	}
	for _, d := range state.Deliveries {
		unchanged := false
		for _, old := range before.Deliveries {
			if old.ID == d.ID {
				unchanged = reflect.DeepEqual(old, d)
				break
			}
		}
		if unchanged {
			continue
		}
		raw, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`insert into notification_deliveries(id,notification_id,route_id,status,created_at,updated_at,payload) values ($1,$2,$3,$4,$5,$6,$7::jsonb) on conflict(id) do update set status=excluded.status,updated_at=excluded.updated_at,payload=excluded.payload`, d.ID, d.NotificationID, d.RouteID, d.Status, d.CreatedAt, d.UpdatedAt, string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func loadReleaseRows[T any](tx *sql.Tx, query string, result *[]T) error {
	rows, err := tx.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var item T
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		*result = append(*result, item)
	}
	return rows.Err()
}
func unchangedRelease(items []domain.ProductRelease, item domain.ProductRelease) bool {
	for _, old := range items {
		if old.ID == item.ID {
			return reflect.DeepEqual(old, item)
		}
	}
	return false
}
func unchangedBuild(items []domain.Build, item domain.Build) bool {
	for _, old := range items {
		if old.ID == item.ID {
			return reflect.DeepEqual(old, item)
		}
	}
	return false
}
func unchangedUpload(items []domain.UploadRecord, item domain.UploadRecord) bool {
	for _, old := range items {
		if old.ID == item.ID {
			return reflect.DeepEqual(old, item)
		}
	}
	return false
}
func unchangedPointer(items []domain.ChannelPointer, item domain.ChannelPointer) bool {
	for _, old := range items {
		if old.ProductID == item.ProductID && old.Target == item.Target && old.Channel == item.Channel {
			return reflect.DeepEqual(old, item)
		}
	}
	return false
}
func existingAudit(items []domain.AuditEvent, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}
func existingNotification(items []domain.Notification, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}
