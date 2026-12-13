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

create table if not exists gitlab_hub_state (
  id integer primary key check (id = 1),
  payload jsonb not null
);

create table if not exists oci_registry_providers (
  id text primary key,
  payload jsonb not null,
  updated_at timestamptz not null
);

create table if not exists local_users (
  id text primary key,
  username text unique not null,
  role text not null,
  enabled boolean not null default true,
  payload jsonb not null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index if not exists local_users_role_enabled_idx on local_users(role, enabled);

create table if not exists product_config_files (
  product_id text not null,
  scope text not null,
  scope_name text not null default '',
  path text not null,
  content text not null,
  render_template boolean not null default true,
  sha256 text not null,
  updated_by text not null default '',
  updated_at timestamptz not null,
  primary key (product_id, scope, scope_name, path)
);

create index if not exists product_config_files_product_idx on product_config_files(product_id, scope, scope_name);
