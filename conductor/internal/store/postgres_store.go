package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

type PostgresStore struct {
	db          *sql.DB
	productsDir string
}

func NewPostgresStore(databaseURL string, productsDir string) (*PostgresStore, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}

	store := &PostgresStore{db: db, productsDir: productsDir}
	if err := store.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := store.seedProducts(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func postgresMigrationDDL() string {
	return `
create table if not exists products (
  id text primary key,
  manifest jsonb not null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table if not exists builds (
  id text primary key,
  product_id text not null,
  target text not null,
  profile text,
  customer text,
  version text,
  release_channel text,
  status text not null,
  attempt integer not null default 0,
  runner_id text,
  nomad_job_id text,
  artifact_uri text,
  download_url text,
  error text,
  payload jsonb not null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index if not exists builds_status_target_idx on builds(status, target);
create index if not exists builds_created_at_idx on builds(created_at desc);

create table if not exists uploads (
  id text primary key,
  build_id text,
  attempt integer,
  kind text,
  parent_upload_id text,
  runner_id text,
  file_name text not null,
  uri text not null,
  download_url text not null,
  sha256 text not null,
  size_bytes bigint not null,
  payload jsonb not null,
  created_at timestamptz not null default now()
);

alter table uploads add column if not exists build_id text;
alter table uploads add column if not exists attempt integer;
alter table uploads add column if not exists kind text;
alter table uploads add column if not exists parent_upload_id text;
alter table uploads add column if not exists runner_id text;
create unique index if not exists uploads_output_kind_per_attempt_idx on uploads(build_id, attempt, kind) where kind in ('final', 'checksum');

create table if not exists manifest_revisions (
  id text not null,
  product_id text not null,
  hash text not null,
  summary text not null,
  manifest jsonb not null,
  created_at timestamptz not null default now(),
  primary key (product_id, id)
);

create index if not exists manifest_revisions_product_created_idx on manifest_revisions(product_id, created_at desc);

create table if not exists audit_events (
  id text primary key,
  action text not null,
  actor_id text not null,
  actor_role text,
  resource_type text not null,
  resource_id text not null,
  product_id text,
  build_id text,
  upload_id text,
  request_id text,
  correlation_id text,
  status text not null,
  summary text not null,
  metadata jsonb not null default '{}'::jsonb,
  payload jsonb not null,
  created_at timestamptz not null
);

create index if not exists audit_events_created_idx on audit_events(created_at desc);
create index if not exists audit_events_resource_idx on audit_events(resource_type, resource_id, created_at desc);
create index if not exists audit_events_build_idx on audit_events(build_id, created_at desc);
create index if not exists audit_events_product_idx on audit_events(product_id, created_at desc);
create index if not exists audit_events_upload_idx on audit_events(upload_id, created_at desc);

create table if not exists auth_sessions (
  id text primary key,
  subject text not null,
  role text not null,
  expires_at timestamptz not null,
  revoked_at timestamptz,
  payload jsonb not null,
  created_at timestamptz not null
);

create index if not exists auth_sessions_subject_idx on auth_sessions(subject, created_at desc);
create index if not exists auth_sessions_expires_idx on auth_sessions(expires_at);

create table if not exists notifications (
  id text primary key,
  type text not null,
  severity text not null,
  resource_type text,
  resource_id text,
  product_id text,
  build_id text,
  upload_id text,
  runner_id text,
  read_at timestamptz,
  metadata jsonb not null default '{}'::jsonb,
  payload jsonb not null,
  created_at timestamptz not null
);

create index if not exists notifications_created_idx on notifications(created_at desc);
create index if not exists notifications_unread_idx on notifications(created_at desc) where read_at is null;
create index if not exists notifications_resource_idx on notifications(resource_type, resource_id, created_at desc);
create index if not exists notifications_build_idx on notifications(build_id, created_at desc);
create index if not exists notifications_product_idx on notifications(product_id, created_at desc);

-- Existing notifications.read_at is an immutable legacy baseline for every
-- current and future reader. No backfill rewrites notification/outbox payloads.
create table if not exists notification_reader_states (
  notification_id text not null references notifications(id),
  reader_key text not null,
  read_at timestamptz,
  compacted boolean not null default false,
  primary key (notification_id, reader_key),
  check ((compacted and read_at is null) or (not compacted and read_at is not null))
);
create index if not exists notification_reader_expiry_idx
  on notification_reader_states(read_at) where not compacted;

create table if not exists notification_deliveries (
  id text primary key,
  notification_id text not null,
  route_id text not null,
  status text not null,
  created_at timestamptz not null,
  updated_at timestamptz not null,
  payload jsonb not null
);

create index if not exists notification_deliveries_notification_idx on notification_deliveries(notification_id, created_at desc);
create index if not exists notification_deliveries_route_idx on notification_deliveries(route_id, created_at desc);
create index if not exists notification_deliveries_status_idx on notification_deliveries(status, created_at desc);

create table if not exists secret_references (
  id text primary key,
  name text not null,
  secret_ref text not null unique,
  status text not null,
  payload jsonb not null,
  created_at timestamptz not null,
  updated_at timestamptz not null
);

create index if not exists secret_references_status_idx on secret_references(status, name);

create table if not exists system_settings (
  key text primary key,
  payload jsonb not null,
  updated_at timestamptz not null
);

create table if not exists product_releases (
  id text primary key,
  product_id text not null,
  version text not null,
  target_channel text not null,
  docs_status text not null,
  artifacts_status text not null,
  repackage_status text not null,
  release_status text not null,
  revision integer not null default 1,
  payload jsonb not null,
  created_at timestamptz not null,
  updated_at timestamptz not null,
  published_at timestamptz
);

create index if not exists product_releases_product_channel_idx on product_releases(product_id, target_channel, created_at desc);
create index if not exists product_releases_status_idx on product_releases(release_status, updated_at desc);
create unique index if not exists product_releases_open_version_channel_idx on product_releases(product_id, version, target_channel) where release_status in ('open', 'pending_final_approval');

create table if not exists channel_pointers (
  product_id text not null,
  target text not null,
  channel text not null,
  current_product_release_id text not null,
  current_build_id text not null,
  current_version text not null,
  payload jsonb not null,
  updated_at timestamptz not null,
  primary key (product_id, target, channel)
);

create index if not exists channel_pointers_product_idx on channel_pointers(product_id, channel);
` + GitLabHubDDL + OCIRegistrySchema + LocalUsersDDL + ProductConfigFilesDDL
}

func (s *PostgresStore) migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, postgresMigrationDDL())
	return err
}

func (s *PostgresStore) ReadArtifactStorageSettings() (domain.ArtifactStorageSettings, bool, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from system_settings where key = 'artifact-storage'`).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ArtifactStorageSettings{}, false, nil
		}
		return domain.ArtifactStorageSettings{}, false, err
	}
	var settings domain.ArtifactStorageSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return domain.ArtifactStorageSettings{}, false, err
	}
	return settings, true, nil
}

func (s *PostgresStore) WriteArtifactStorageSettings(settings domain.ArtifactStorageSettings) error {
	payload, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into system_settings (key, payload, updated_at) values ('artifact-storage', $1::jsonb, $2)
on conflict (key) do update set payload = excluded.payload, updated_at = excluded.updated_at`, string(payload), settings.UpdatedAt)
	return err
}

func (s *PostgresStore) ReadSecretBackendSettings() (domain.SecretBackendSettings, bool, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from system_settings where key = 'secret-backend'`).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.SecretBackendSettings{}, false, nil
		}
		return domain.SecretBackendSettings{}, false, err
	}
	var settings domain.SecretBackendSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return domain.SecretBackendSettings{}, false, err
	}
	return settings, true, nil
}

func (s *PostgresStore) WriteSecretBackendSettings(settings domain.SecretBackendSettings) error {
	payload, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into system_settings (key, payload, updated_at) values ('secret-backend', $1::jsonb, $2)
on conflict (key) do update set payload = excluded.payload, updated_at = excluded.updated_at`, string(payload), settings.UpdatedAt)
	return err
}

func (s *PostgresStore) ReadAuthSettings() (domain.AuthSettings, bool, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from system_settings where key = 'auth'`).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AuthSettings{}, false, nil
		}
		return domain.AuthSettings{}, false, err
	}
	var settings domain.AuthSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return domain.AuthSettings{}, false, err
	}
	return settings, true, nil
}

func (s *PostgresStore) WriteAuthSettings(settings domain.AuthSettings) error {
	payload, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into system_settings (key, payload, updated_at) values ('auth', $1::jsonb, $2)
on conflict (key) do update set payload = excluded.payload, updated_at = excluded.updated_at`, string(payload), settings.UpdatedAt)
	return err
}

func (s *PostgresStore) ReadAutomationWorkflow() (domain.AutomationWorkflow, bool, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from system_settings where key = 'automation-workflow'`).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AutomationWorkflow{}, false, nil
		}
		return domain.AutomationWorkflow{}, false, err
	}
	var workflow domain.AutomationWorkflow
	if err := json.Unmarshal(raw, &workflow); err != nil {
		return domain.AutomationWorkflow{}, false, err
	}
	return workflow, true, nil
}

func (s *PostgresStore) WriteAutomationWorkflow(workflow domain.AutomationWorkflow) error {
	payload, err := json.Marshal(workflow)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into system_settings (key, payload, updated_at) values ('automation-workflow', $1::jsonb, $2) on conflict (key) do update set payload = excluded.payload, updated_at = excluded.updated_at`, string(payload), workflow.UpdatedAt)
	return err
}

func (s *PostgresStore) ReadNotificationRoutingSettings() (domain.NotificationRoutingSettings, bool, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from system_settings where key = 'notification-routing'`).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotificationRoutingSettings{}, false, nil
		}
		return domain.NotificationRoutingSettings{}, false, err
	}
	var settings domain.NotificationRoutingSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return domain.NotificationRoutingSettings{}, false, err
	}
	return settings, true, nil
}

func (s *PostgresStore) WriteNotificationRoutingSettings(settings domain.NotificationRoutingSettings) error {
	payload, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into system_settings (key, payload, updated_at) values ('notification-routing', $1::jsonb, $2)
on conflict (key) do update set payload = excluded.payload, updated_at = excluded.updated_at`, string(payload), settings.UpdatedAt)
	return err
}

func (s *PostgresStore) ReadGitLabProviderSettings() (domain.GitLabProviderSettings, bool, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from system_settings where key = 'gitlab-provider'`).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.GitLabProviderSettings{}, false, nil
		}
		return domain.GitLabProviderSettings{}, false, err
	}
	var settings domain.GitLabProviderSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return domain.GitLabProviderSettings{}, false, err
	}
	return settings, true, nil
}

func (s *PostgresStore) WriteGitLabProviderSettings(settings domain.GitLabProviderSettings) error {
	payload, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into system_settings (key, payload, updated_at) values ('gitlab-provider', $1::jsonb, $2)
on conflict (key) do update set payload = excluded.payload, updated_at = excluded.updated_at`, string(payload), settings.UpdatedAt)
	return err
}

func (s *PostgresStore) seedProducts(ctx context.Context) error {
	entries, err := os.ReadDir(s.productsDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		file := filepath.Join(s.productsDir, entry.Name(), "product.json")
		content, err := os.ReadFile(file)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		var product domain.Product
		if err := json.Unmarshal(content, &product); err != nil {
			return err
		}
		if product.ID == "" {
			product.ID = entry.Name()
		}
		content, err = json.Marshal(product)
		if err != nil {
			return err
		}
		_, err = s.db.ExecContext(ctx, `
insert into products (id, manifest, updated_at)
values ($1, $2::jsonb, now())
on conflict (id) do nothing
`, product.ID, string(content))
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresStore) ListProducts() ([]domain.Product, error) {
	rows, err := s.db.Query(`select manifest from products order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	products := []domain.Product{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var product domain.Product
		if err := json.Unmarshal(raw, &product); err != nil {
			return nil, err
		}
		products = append(products, product)
	}
	return products, rows.Err()
}

func (s *PostgresStore) ReadProduct(id string) (domain.Product, error) {
	raw, err := s.ReadProductManifest(id)
	if err != nil {
		return domain.Product{}, err
	}
	var product domain.Product
	if err := json.Unmarshal(raw, &product); err != nil {
		return domain.Product{}, err
	}
	if product.ID == "" {
		product.ID = id
	}
	return product, nil
}

func (s *PostgresStore) ReadProductManifest(id string) (json.RawMessage, error) {
	var raw []byte
	if err := s.db.QueryRow(`select manifest from products where id = $1`, id).Scan(&raw); err != nil {
		if err == sql.ErrNoRows {
			return nil, apperr.NotFound("product", id)
		}
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func (s *PostgresStore) WriteProductManifest(id string, raw json.RawMessage) (domain.Product, error) {
	var product domain.Product
	if err := json.Unmarshal(raw, &product); err != nil {
		return domain.Product{}, err
	}
	if product.ID == "" {
		product.ID = id
	}
	if product.ID != id {
		return domain.Product{}, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("manifest id %q does not match product %q", product.ID, id)).
			WithField("id").
			WithParam("manifestId", product.ID).
			WithParam("productId", id)
	}
	content, err := json.Marshal(product)
	if err != nil {
		return domain.Product{}, err
	}
	_, err = s.db.Exec(`
insert into products (id, manifest, updated_at)
values ($1, $2::jsonb, now())
on conflict (id) do update set manifest = excluded.manifest, updated_at = now()
`, id, string(content))
	if err != nil {
		return domain.Product{}, err
	}
	if err := s.saveManifestRevision(id, content, "manifest saved"); err != nil {
		return domain.Product{}, err
	}
	return product, nil
}

func (s *PostgresStore) ListManifestRevisions(productID string) ([]domain.ManifestRevision, error) {
	rows, err := s.db.Query(`
select id, product_id, hash, summary, created_at
from manifest_revisions
where product_id = $1
order by created_at desc
`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	revisions := []domain.ManifestRevision{}
	for rows.Next() {
		var revision domain.ManifestRevision
		if err := rows.Scan(&revision.ID, &revision.ProductID, &revision.Hash, &revision.Summary, &revision.CreatedAt); err != nil {
			return nil, err
		}
		revisions = append(revisions, revision)
	}
	return revisions, rows.Err()
}

func (s *PostgresStore) ReadManifestRevision(productID string, revisionID string) (domain.ManifestRevision, error) {
	var revision domain.ManifestRevision
	var raw []byte
	if err := s.db.QueryRow(`
select id, product_id, hash, summary, manifest, created_at
from manifest_revisions
where product_id = $1 and id = $2
`, productID, revisionID).Scan(&revision.ID, &revision.ProductID, &revision.Hash, &revision.Summary, &raw, &revision.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return domain.ManifestRevision{}, apperr.NotFound("manifest_revision", revisionID)
		}
		return domain.ManifestRevision{}, err
	}
	revision.Manifest = json.RawMessage(raw)
	return revision, nil
}

func (s *PostgresStore) RestoreManifestRevision(productID string, revisionID string) (domain.Product, error) {
	revision, err := s.ReadManifestRevision(productID, revisionID)
	if err != nil {
		return domain.Product{}, err
	}
	return s.WriteProductManifest(productID, revision.Manifest)
}

func (s *PostgresStore) saveManifestRevision(productID string, raw json.RawMessage, summary string) error {
	hash := sha256.Sum256(raw)
	now := nowUTC()
	id := fmt.Sprintf("%s-%s", now.Format("20060102150405"), hex.EncodeToString(hash[:])[:10])
	_, err := s.db.Exec(`
insert into manifest_revisions (id, product_id, hash, summary, manifest, created_at)
values ($1, $2, $3, $4, $5::jsonb, $6)
on conflict (product_id, id) do nothing
`, id, productID, hex.EncodeToString(hash[:]), summary, string(raw), now)
	return err
}

func (s *PostgresStore) ReadOverlay(productID string, kind string, name string) (map[string]any, error) {
	return readOverlayFile(s.productsDir, productID, kind, name)
}

func (s *PostgresStore) ListOverlays(productID string, kind string) ([]OverlayRecord, error) {
	return listOverlayFiles(s.productsDir, productID, kind)
}

func (s *PostgresStore) WriteOverlay(productID string, kind string, name string, raw json.RawMessage) (OverlayRecord, error) {
	return writeOverlayFile(s.productsDir, productID, kind, name, raw)
}

func (s *PostgresStore) ListBuilds() ([]domain.Build, error) {
	rows, err := s.db.Query(`select payload from builds order by created_at desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	builds := []domain.Build{}
	for rows.Next() {
		build, err := scanBuildPayload(rows)
		if err != nil {
			return nil, err
		}
		builds = append(builds, build)
	}
	return builds, rows.Err()
}

func (s *PostgresStore) ReadBuild(id string) (domain.Build, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from builds where id = $1`, id).Scan(&raw); err != nil {
		if err == sql.ErrNoRows {
			return domain.Build{}, apperr.NotFound("build", id)
		}
		return domain.Build{}, err
	}
	var build domain.Build
	if err := json.Unmarshal(raw, &build); err != nil {
		return domain.Build{}, err
	}
	return build, nil
}

func (s *PostgresStore) SaveBuild(build domain.Build) error {
	return s.saveBuild(context.Background(), nil, build)
}

func (s *PostgresStore) UpdateBuild(id string, update func(*domain.Build) error) (domain.Build, error) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Build{}, err
	}
	defer tx.Rollback()

	build, err := s.readBuildForUpdate(ctx, tx, id)
	if err != nil {
		return domain.Build{}, err
	}
	if err := update(&build); err != nil {
		return domain.Build{}, err
	}
	if err := s.saveBuild(ctx, tx, build); err != nil {
		return domain.Build{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Build{}, err
	}
	return build, nil
}

func (s *PostgresStore) ClaimBuild(target string, runnerID string, requestID string, correlationID string) (domain.Build, bool, error) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Build{}, false, err
	}
	defer tx.Rollback()

	query := `
select payload from builds
where status = $1 and ($2 = '' or target = $2)
order by created_at asc
for update skip locked
limit 1`
	var raw []byte
	err = tx.QueryRowContext(ctx, query, domain.BuildQueued, target).Scan(&raw)
	if err == sql.ErrNoRows {
		return domain.Build{}, false, nil
	}
	if err != nil {
		return domain.Build{}, false, err
	}
	var build domain.Build
	if err := json.Unmarshal(raw, &build); err != nil {
		return domain.Build{}, false, err
	}
	build.Status = domain.BuildRunning
	build.RunnerID = runnerID
	build.Attempt++
	build.UpdatedAt = nowUTC()
	build.Logs = append(build.Logs, domain.BuildLog{
		Time:          nowUTC(),
		Source:        runnerID,
		Message:       fmt.Sprintf("claimed by runner %s", runnerID),
		RequestID:     requestID,
		CorrelationID: correlationID,
	})
	if err := s.saveBuild(ctx, tx, build); err != nil {
		return domain.Build{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Build{}, false, err
	}
	return build, true, nil
}

func (s *PostgresStore) RetryBuild(id string) (domain.Build, error) {
	return s.UpdateBuild(id, func(build *domain.Build) error {
		if build.Status != domain.BuildFailed && build.Status != domain.BuildCanceled {
			return apperr.Conflict("BUILD_STATE_CONFLICT", "only failed or canceled builds can be retried")
		}
		build.Status = domain.BuildQueued
		build.Error = ""
		build.RunnerID = ""
		build.UpdatedAt = nowUTC()
		build.Logs = append(build.Logs, domain.BuildLog{
			Time:    nowUTC(),
			Source:  "system",
			Message: "build queued for retry",
		})
		return nil
	})
}

func (s *PostgresStore) CancelBuild(id string) (domain.Build, error) {
	now := nowUTC()
	return s.UpdateBuild(id, func(build *domain.Build) error {
		switch build.Status {
		case domain.BuildQueued, domain.BuildRunning, domain.BuildPendingApproval:
			build.Status = domain.BuildCanceled
			build.CanceledAt = &now
			build.UpdatedAt = now
			build.Logs = append(build.Logs, domain.BuildLog{
				Time:    now,
				Source:  "system",
				Message: "build canceled",
			})
			return nil
		default:
			return apperr.Conflict("BUILD_STATE_CONFLICT", "only pending, queued, or running builds can be canceled")
		}
	})
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func uploadAttempt(record domain.UploadRecord) any {
	if record.Kind == "" {
		return nil
	}
	return record.Attempt
}

func (s *PostgresStore) SaveUploadRecord(record domain.UploadRecord) error {
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
insert into uploads (id, build_id, attempt, kind, parent_upload_id, runner_id, file_name, uri, download_url, sha256, size_bytes, payload, created_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb, $13)
on conflict (id) do update set
  build_id = excluded.build_id,
  attempt = excluded.attempt,
  kind = excluded.kind,
  parent_upload_id = excluded.parent_upload_id,
  runner_id = excluded.runner_id,
  file_name = excluded.file_name,
  uri = excluded.uri,
  download_url = excluded.download_url,
  sha256 = excluded.sha256,
  size_bytes = excluded.size_bytes,
  payload = excluded.payload
`, record.ID, nullIfEmpty(record.BuildID), uploadAttempt(record), nullIfEmpty(record.Kind), nullIfEmpty(record.ParentUploadID), nullIfEmpty(record.RunnerID), record.FileName, record.URI, record.DownloadURL, record.SHA256, record.Size, string(payload), record.CreatedAt)
	return err
}

func (s *PostgresStore) DeleteUploadRecord(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var payload []byte
	if err := tx.QueryRow(`select payload from uploads where id = $1 for update`, id).Scan(&payload); err != nil {
		if err == sql.ErrNoRows {
			return apperr.NotFound("upload", id)
		}
		return err
	}
	var record domain.UploadRecord
	if err := json.Unmarshal(payload, &record); err != nil {
		return err
	}
	if record.RetentionHold || len(record.HeldByReleaseIDs) > 0 || len(record.HeldByBuildIDs) > 0 {
		return apperr.Conflict("BUILD_IN_USE_BY_RELEASE", "upload is retained by a QA build or release")
	}
	if _, err := tx.Exec(`delete from uploads where id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) ListUploads() ([]domain.UploadRecord, error) {
	rows, err := s.db.Query(`select payload from uploads order by created_at desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	records := []domain.UploadRecord{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var record domain.UploadRecord
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func (s *PostgresStore) ReadUpload(id string) (domain.UploadRecord, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from uploads where id = $1`, id).Scan(&raw); err != nil {
		if err == sql.ErrNoRows {
			return domain.UploadRecord{}, apperr.NotFound("upload", id)
		}
		return domain.UploadRecord{}, err
	}
	var record domain.UploadRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return domain.UploadRecord{}, err
	}
	return record, nil
}

func (s *PostgresStore) SaveAuditEvent(event domain.AuditEvent) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	metadata, err := json.Marshal(event.Metadata)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
insert into audit_events (
  id, action, actor_id, actor_role, resource_type, resource_id, product_id,
  build_id, upload_id, request_id, correlation_id, status, summary,
  metadata, payload, created_at
) values (
  $1, $2, $3, $4, $5, $6, $7,
  $8, $9, $10, $11, $12, $13,
  $14::jsonb, $15::jsonb, $16
) on conflict (id) do nothing
`, event.ID, event.Action, event.ActorID, event.ActorRole, event.ResourceType, event.ResourceID, event.ProductID,
		event.BuildID, event.UploadID, event.RequestID, event.CorrelationID, event.Status, event.Summary,
		string(metadata), string(payload), event.Time)
	return err
}

func (s *PostgresStore) ListAuditEvents(filter domain.AuditEventFilter) ([]domain.AuditEvent, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.Query(`
select payload
from audit_events
where ($1 = '' or resource_type = $1)
  and ($2 = '' or resource_id = $2)
  and ($3 = '' or build_id = $3)
  and ($4 = '' or product_id = $4)
  and ($5 = '' or upload_id = $5)
  and ($6 = '' or action = $6)
order by created_at desc
limit $7
`, filter.ResourceType, filter.ResourceID, filter.BuildID, filter.ProductID, filter.UploadID, filter.Action, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := []domain.AuditEvent{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var event domain.AuditEvent
		if err := json.Unmarshal(raw, &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *PostgresStore) SaveAuthSession(session domain.AuthSession) error {
	payload, err := json.Marshal(session)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
insert into auth_sessions (id, subject, role, expires_at, revoked_at, payload, created_at)
values ($1, $2, $3, $4, $5, $6::jsonb, $7)
on conflict (id) do update set
  subject = excluded.subject,
  role = excluded.role,
  expires_at = excluded.expires_at,
  revoked_at = excluded.revoked_at,
  payload = excluded.payload
`, session.ID, session.Subject, session.Role, session.ExpiresAt, session.RevokedAt, string(payload), session.IssuedAt)
	return err
}

func (s *PostgresStore) ReadAuthSession(id string) (domain.AuthSession, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from auth_sessions where id = $1`, id).Scan(&raw); err != nil {
		if err == sql.ErrNoRows {
			return domain.AuthSession{}, apperr.NotFound("auth_session", id)
		}
		return domain.AuthSession{}, err
	}
	var session domain.AuthSession
	if err := json.Unmarshal(raw, &session); err != nil {
		return domain.AuthSession{}, err
	}
	return session, nil
}

func (s *PostgresStore) RevokeAuthSession(id string, revokedAt time.Time) (domain.AuthSession, error) {
	session, err := s.ReadAuthSession(id)
	if err != nil {
		return domain.AuthSession{}, err
	}
	session.RevokedAt = &revokedAt
	payload, err := json.Marshal(session)
	if err != nil {
		return domain.AuthSession{}, err
	}
	result, err := s.db.Exec(`
update auth_sessions
set revoked_at = $2, payload = $3::jsonb
where id = $1
`, id, revokedAt, string(payload))
	if err != nil {
		return domain.AuthSession{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.AuthSession{}, err
	}
	if affected == 0 {
		return domain.AuthSession{}, apperr.NotFound("auth_session", id)
	}
	return session, nil
}

func (s *PostgresStore) PruneAuthSessionsBefore(before time.Time, limit int) (int, error) {
	if limit <= 0 {
		limit = 500
	}
	result, err := s.db.Exec(`
delete from auth_sessions
where ctid in (
  select ctid from auth_sessions
  where expires_at < $1 or (revoked_at is not null and revoked_at < $1)
  limit $2
)
`, before.UTC(), limit)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(affected), nil
}

func (s *PostgresStore) SaveNotification(notification domain.Notification) error {
	payload, err := json.Marshal(notification)
	if err != nil {
		return err
	}
	metadata, err := json.Marshal(notification.Metadata)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
insert into notifications (
  id, type, severity, resource_type, resource_id, product_id, build_id,
  upload_id, runner_id, read_at, metadata, payload, created_at
) values (
  $1, $2, $3, $4, $5, $6, $7,
  $8, $9, $10, $11::jsonb, $12::jsonb, $13
) on conflict (id) do nothing
`, notification.ID, notification.Type, notification.Severity, notification.ResourceType, notification.ResourceID,
		notification.ProductID, notification.BuildID, notification.UploadID, notification.RunnerID, notification.ReadAt,
		string(metadata), string(payload), notification.CreatedAt)
	return err
}

func (s *PostgresStore) ReadNotification(id string) (domain.Notification, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from notifications where id = $1`, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Notification{}, apperr.NotFound("notification", id)
		}
		return domain.Notification{}, err
	}
	var notification domain.Notification
	if err := json.Unmarshal(raw, &notification); err != nil {
		return domain.Notification{}, err
	}
	return notification, nil
}

func (s *PostgresStore) ListSecretReferences() ([]domain.SecretReference, error) {
	rows, err := s.db.Query(`select payload from secret_references order by name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	references := []domain.SecretReference{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var reference domain.SecretReference
		if err := json.Unmarshal(raw, &reference); err != nil {
			return nil, err
		}
		references = append(references, reference)
	}
	return references, rows.Err()
}

func (s *PostgresStore) ReadSecretReference(id string) (domain.SecretReference, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from secret_references where id = $1`, id).Scan(&raw); err != nil {
		if err == sql.ErrNoRows {
			return domain.SecretReference{}, apperr.NotFound("secret_reference", id)
		}
		return domain.SecretReference{}, err
	}
	var reference domain.SecretReference
	if err := json.Unmarshal(raw, &reference); err != nil {
		return domain.SecretReference{}, err
	}
	return reference, nil
}

func (s *PostgresStore) CreateSecretReference(reference domain.SecretReference) error {
	payload, err := json.Marshal(reference)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
insert into secret_references (id, name, secret_ref, status, payload, created_at, updated_at)
values ($1, $2, $3, $4, $5::jsonb, $6, $7)
`, reference.ID, reference.Name, reference.SecretRef, reference.Status, string(payload), reference.CreatedAt, reference.UpdatedAt)
	return mapSecretReferenceWriteError(err)
}

func (s *PostgresStore) UpdateSecretReference(reference domain.SecretReference, expectedUpdatedAt time.Time) error {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := readSecretReferenceForUpdate(tx, reference.ID)
	if err != nil {
		return err
	}
	if err := ensureSecretReferenceUnchanged(existing.UpdatedAt, expectedUpdatedAt, "secret reference changed concurrently"); err != nil {
		return err
	}
	payload, err := json.Marshal(reference)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`
update secret_references
set name = $2, secret_ref = $3, status = $4, payload = $5::jsonb, updated_at = $6
where id = $1
`, reference.ID, reference.Name, reference.SecretRef, reference.Status, string(payload), reference.UpdatedAt)
	if err := mapSecretReferenceWriteError(err); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) UpdateSecretReferenceVerification(id string, expectedUpdatedAt time.Time, result SecretReferenceVerification) (domain.SecretReference, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return domain.SecretReference{}, err
	}
	defer func() { _ = tx.Rollback() }()
	reference, err := readSecretReferenceForUpdate(tx, id)
	if err != nil {
		return domain.SecretReference{}, err
	}
	if err := ensureSecretReferenceUnchanged(reference.UpdatedAt, expectedUpdatedAt, "secret reference changed during verification"); err != nil {
		return domain.SecretReference{}, err
	}
	if reference.Status != "enabled" {
		return domain.SecretReference{}, apperr.Conflict("SECRET_REFERENCE_DISABLED", "disabled secret references cannot be verified")
	}
	reference.LastCheckAt = &result.CheckedAt
	reference.UpdatedAt = result.CheckedAt
	if result.Succeeded {
		reference.LastSuccessAt = &result.CheckedAt
		reference.LastError = ""
	} else {
		reference.LastFailureAt = &result.CheckedAt
		reference.LastError = result.LastError
	}
	payload, err := json.Marshal(reference)
	if err != nil {
		return domain.SecretReference{}, err
	}
	if _, err := tx.Exec(`update secret_references set payload = $2::jsonb, updated_at = $3 where id = $1`, id, string(payload), reference.UpdatedAt); err != nil {
		return domain.SecretReference{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.SecretReference{}, err
	}
	return reference, nil
}

func (s *PostgresStore) DeleteSecretReference(id string, expectedUpdatedAt time.Time) error {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	reference, err := readSecretReferenceForUpdate(tx, id)
	if err != nil {
		return err
	}
	if err := ensureSecretReferenceUnchanged(reference.UpdatedAt, expectedUpdatedAt, "secret reference changed concurrently"); err != nil {
		return err
	}
	if _, err := tx.Exec(`delete from secret_references where id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func readSecretReferenceForUpdate(tx *sql.Tx, id string) (domain.SecretReference, error) {
	var raw []byte
	if err := tx.QueryRow(`select payload from secret_references where id = $1 for update`, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.SecretReference{}, apperr.NotFound("secret_reference", id)
		}
		return domain.SecretReference{}, err
	}
	var reference domain.SecretReference
	if err := json.Unmarshal(raw, &reference); err != nil {
		return domain.SecretReference{}, err
	}
	return reference, nil
}

func mapSecretReferenceWriteError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperr.Conflict("SECRET_REFERENCE_CONFLICT", "secret reference is already registered")
	}
	return err
}

func (s *PostgresStore) readBuildForUpdate(ctx context.Context, tx *sql.Tx, id string) (domain.Build, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `select payload from builds where id = $1 for update`, id).Scan(&raw); err != nil {
		if err == sql.ErrNoRows {
			return domain.Build{}, apperr.NotFound("build", id)
		}
		return domain.Build{}, err
	}
	var build domain.Build
	if err := json.Unmarshal(raw, &build); err != nil {
		return domain.Build{}, err
	}
	return build, nil
}

func (s *PostgresStore) saveBuild(ctx context.Context, tx *sql.Tx, build domain.Build) error {
	payload, err := json.Marshal(build)
	if err != nil {
		return err
	}
	query := `
insert into builds (
  id, product_id, target, profile, customer, version, release_channel,
  status, attempt, runner_id, nomad_job_id, artifact_uri, download_url,
  error, payload, created_at, updated_at
) values (
  $1, $2, $3, $4, $5, $6, $7,
  $8, $9, $10, $11, $12, $13,
  $14, $15::jsonb, $16, $17
) on conflict (id) do update set
  product_id = excluded.product_id,
  target = excluded.target,
  profile = excluded.profile,
  customer = excluded.customer,
  version = excluded.version,
  release_channel = excluded.release_channel,
  status = excluded.status,
  attempt = excluded.attempt,
  runner_id = excluded.runner_id,
  nomad_job_id = excluded.nomad_job_id,
  artifact_uri = excluded.artifact_uri,
  download_url = excluded.download_url,
  error = excluded.error,
  payload = excluded.payload,
  updated_at = excluded.updated_at`
	args := []any{
		build.ID, build.ProductID, build.Target, build.Profile, build.Customer, build.Version, build.ReleaseChannel,
		build.Status, build.Attempt, build.RunnerID, build.NomadJobID, build.ArtifactURI, build.DownloadURL,
		build.Error, string(payload), build.CreatedAt, build.UpdatedAt,
	}
	if tx != nil {
		_, err = tx.ExecContext(ctx, query, args...)
	} else {
		_, err = s.db.ExecContext(ctx, query, args...)
	}
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanBuildPayload(row rowScanner) (domain.Build, error) {
	var raw []byte
	if err := row.Scan(&raw); err != nil {
		return domain.Build{}, err
	}
	var build domain.Build
	if err := json.Unmarshal(raw, &build); err != nil {
		return domain.Build{}, err
	}
	return build, nil
}

func sortBuildsNewestFirst(builds []domain.Build) {
	sort.Slice(builds, func(i, j int) bool {
		return builds[i].CreatedAt.After(builds[j].CreatedAt)
	})
}

func (s *PostgresStore) ReadProductRelease(id string) (domain.ProductRelease, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from product_releases where id = $1`, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ProductRelease{}, productReleaseNotFoundError()
		}
		return domain.ProductRelease{}, err
	}
	var release domain.ProductRelease
	if err := json.Unmarshal(raw, &release); err != nil {
		return domain.ProductRelease{}, err
	}
	return release, nil
}

func (s *PostgresStore) ListProductReleases(filter domain.ProductReleaseFilter) ([]domain.ProductRelease, error) {
	clauses := []string{}
	args := []any{}
	addClause := func(column string, value string) {
		if value == "" {
			return
		}
		args = append(args, value)
		clauses = append(clauses, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	addClause("product_id", filter.ProductID)
	addClause("target_channel", filter.Channel)
	addClause("release_status", filter.ReleaseStatus)
	addClause("docs_status", filter.DocsStatus)
	query := `select payload from product_releases`
	if len(clauses) > 0 {
		query += ` where ` + strings.Join(clauses, ` and `)
	}
	query += ` order by updated_at desc, id desc`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.ProductRelease{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var item domain.ProductRelease
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		if productReleaseMatchesFilter(item, filter) {
			result = append(result, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortProductReleases(result)
	if filter.Limit > 0 && len(result) > filter.Limit {
		result = result[:filter.Limit]
	}
	return result, nil
}

func (s *PostgresStore) ReadChannelPointer(productID string, target string, channel string) (domain.ChannelPointer, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from channel_pointers where product_id = $1 and target = $2 and channel = $3`, productID, target, channel).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ChannelPointer{}, channelPointerNotFoundError()
		}
		return domain.ChannelPointer{}, err
	}
	var pointer domain.ChannelPointer
	if err := json.Unmarshal(raw, &pointer); err != nil {
		return domain.ChannelPointer{}, err
	}
	return pointer, nil
}

func (s *PostgresStore) ListChannelPointers(productID string, channel string) ([]domain.ChannelPointer, error) {
	clauses := []string{}
	args := []any{}
	if productID != "" {
		args = append(args, productID)
		clauses = append(clauses, fmt.Sprintf("product_id = $%d", len(args)))
	}
	if channel != "" {
		args = append(args, channel)
		clauses = append(clauses, fmt.Sprintf("channel = $%d", len(args)))
	}
	query := `select payload from channel_pointers`
	if len(clauses) > 0 {
		query += ` where ` + strings.Join(clauses, ` and `)
	}
	query += ` order by product_id, channel, target`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.ChannelPointer{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var item domain.ChannelPointer
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortChannelPointers(result)
	return result, nil
}

func (s *PostgresStore) ListChannelAccessPolicies() ([]domain.ChannelAccessPolicy, error) {
	var raw []byte
	if err := s.db.QueryRow(`select payload from system_settings where key = 'release_channel_policies'`).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return []domain.ChannelAccessPolicy{}, nil
		}
		return nil, err
	}
	if len(raw) == 0 {
		return []domain.ChannelAccessPolicy{}, nil
	}
	var policies []domain.ChannelAccessPolicy
	if err := json.Unmarshal(raw, &policies); err != nil {
		return nil, err
	}
	if policies == nil {
		return []domain.ChannelAccessPolicy{}, nil
	}
	return policies, nil
}
