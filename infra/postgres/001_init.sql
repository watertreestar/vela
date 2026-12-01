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
  file_name text not null,
  uri text not null,
  download_url text not null,
  sha256 text not null,
  size_bytes bigint not null,
  payload jsonb not null,
  created_at timestamptz not null default now()
);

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
