# Vela

[简体中文](./README.md) | **English**

Enterprise packaging and release control plane for Linux and Windows offline installer builds.

Define products declaratively, layer configuration files online, lock every artifact and variable into an immutable `BuildLock`, and dispatch audited packaging builds without maintaining scattered per-product build scripts.

---

## Key Capabilities

- **Dual-Target Offline Installer Delivery**:
  - **Linux (`.tar.gz`)**: Ships with `lsapctl` as the sole package lifecycle CLI, supporting automatic offline Docker image loading (`docker load`), protected data directories (`preservePaths`, defaulting to `data` and `logs`), backup/restore (`restore`), and declarative in-place `upgrade` with automatic rollback on failure.
  - **Windows (`.exe`)**: Built-in **Inno Setup & NSIS** dual installer engines, customizable installer metadata and `.ico` icon upload, zero-script auto-generation when no custom script is supplied, and **optional per-build/release code signing** (fail-closed when requested without a configured signing command, with explicit signed/unsigned audit records).
- **Self-Service Product Modeling & Layered Config Files**:
  - **Guided 4-Step Product Editor** (Basics → Single-Platform Packaging → Component Sources → Workloads & Runtime Defaults) with platform enable/stash-on-disable, live required-field validation, and jump-to-field navigation.
  - **Self-Service Component Management**: Supports OCI images, component catalog versions, GitLab Generic Packages / Job Artifacts / Container Registry, S3 / Astrum, fixed URLs, and manual uploads, with explicit in-package placement (`targetPath`) and safe archive extraction (`extract`).
  - **4-Layer Online Config File Overrides**: `Product Default → Profile (QA/Prod) → Customer → Per-Build Override`, with `{{variable}}` template rendering, `secret:<name>` reference scanning, and read-only fallback for legacy on-disk templates.
- **Immutable BuildLock & Release Governance**:
  - Every build locks exact component digests (SHA-256 / OCI Digest), placement paths, rendered config files, and runtime parameters into an immutable `BuildLock`.
  - End-to-end release governance: Candidate Build → QA Qualification (`beta` / `rc` / `stable` gates) → `ProductRelease` (dual-track product & engineering notes + controlled `release_repackage`) → atomic `ChannelPointer` promotion and signed release evidence archival.
- **Enterprise Security, Identity & Observability**:
  - Built-in local user accounts + standard OIDC/PKCE Token Broker + fine-grained RBAC (`admin` / `operator` / `qa` / `product` / `viewer`) + multi-reader per-user Inbox notifications.
  - Governed Secret References (`env` / `file` / `sops` / `vault` / `nomad` backends; secret values are never stored in Vela's database, sent to the browser, or written to logs).
  - Security baseline (same-origin CORS lockdown, security headers, webhook SSRF protection, HMAC-signed audit archives with S3 Object Lock WORM retention) + Prometheus, Grafana, and Alertmanager rules.

---

## Architecture Overview

```mermaid
flowchart LR
  User[Product / Eng / QA / Ops] --> Studio[Vela Studio<br/>React 18 + Ant Design 5 + Strict TS]
  Studio --> Conductor[Conductor API<br/>Go Control Plane]

  Conductor --> PG[(PostgreSQL 18<br/>Default Store / JSON Fallback)]
  Conductor --> Nomad[Nomad Scheduler<br/>ACL + Task Variables]
  Conductor --> Store[(S3 / RustFS / Astrum<br/>Inputs / Installers / Evidence)]

  Nomad --> LinuxRunner[Linux Runner<br/>Docker + Bun + Optional Dagger]
  Nomad --> WinRunner[Windows Runner<br/>raw_exec + Bun + Inno / NSIS + Optional SignTool]

  LinuxRunner --> Conductor
  WinRunner --> Conductor
```

Further architecture & runtime reading:
- [Architecture, Data Flow & State Machines](docs/architecture.md)
- [Nomad & Dagger Architecture Deep Dive (ZH)](docs/nomad-and-dagger-architecture.md)
- [lsapctl Runtime & Upgrade Contract](docs/lsapctl-runtime.md)

---

## Repository Structure

| Directory | Description |
|---|---|
| `conductor/` | Go control-plane API service (manifests, BuildLock resolver, release governance, RBAC/OIDC, Nomad scheduling, S3/Astrum/GitLab integrations) |
| `studio/` | Strict TypeScript React 18 + Ant Design 5 web console |
| `runner/` | TypeScript / Bun thin task runner (build-scoped task claim, digest-verified downloads, config rendering, Linux `.tar.gz` & Windows `.exe` packaging) |
| `lsapctl/` | Go lifecycle CLI embedded in Linux packages (`doctor`/`install`/`start`/`stop`/`restart`/`status`/`restore`/`upgrade`/`uninstall`) |
| `products/` | Sample product manifests and default templates (e.g., `products/lsap/product.json`) |
| `infra/` | Infrastructure & operations assets: `deploy/` (production Compose & backup units), `postgres/` (initial DDL), `nomad/`, `dagger/`, `prometheus/`, `grafana/` |
| `scripts/` | Python 3 unified verification CLI (`verify_cli.py`), UI quality gate (`ui_quality_gate.py`), Git hooks (`git_hooks_cli.py`), PG backup CLI (`pg_backup_cli.py`), and live checks |
| `docs/` | Architecture docs, API & OpenAPI 3.1 spec, production runbook, and dual requirement specs (`docs/requirements/`) |

---

## Quick Start

### 1. Production / Staging Deployment (Docker Compose)

The official production stack lives in `infra/deploy/docker-compose.prod.yml` (PostgreSQL 18 + Conductor + same-origin Nginx-hosted Studio):

```bash
# 1. Copy and populate private environment file (replace every CHANGE_ME; never commit to Git)
cp infra/deploy/.env.production.example /etc/vela/prod.env
chmod 600 /etc/vela/prod.env

# 2. Validate compose configuration and start services
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env config --quiet
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env up -d --build

# 3. Verify health
curl -fsS http://127.0.0.1:8080/api/health
```

See [Production Deployment, Backup & Rollback Runbook (ZH)](docs/production-deployment-runbook.md) for the pre-flight checklist, Nginx/Caddy TLS termination, scheduled PostgreSQL backup/restore drills, and rollback procedures.

### 2. Local Development

#### Backing Services (PostgreSQL / RustFS / Optional Nomad)

```bash
# Start local PostgreSQL (or connect to an existing PG 16+/18 instance)
docker compose up -d postgres

# Local S3-compatible artifact testing uses RustFS
docker compose up -d rustfs

# Optional: local Linux Nomad node (mounts Docker socket, sets meta.node_class=linux-packager)
docker compose --profile nomad-container up -d nomad
```

#### Start Conductor API (Go)

```bash
cd conductor
go run ./cmd/server
```

Listens on `:8080` by default with PostgreSQL storage and `DRY_RUN=true`. Set `DRY_RUN=false`, `NOMAD_ADDR`, and `PACKAGING_RUNNER_IMAGE` to submit real Nomad jobs.

#### Start Studio Console (Node.js 22+)

```bash
cd studio
npm ci
npm run dev
```

#### Run / Build Runner (Bun) and `lsapctl`

```bash
# Run the runner once locally against a queued build
cd runner
bun install --frozen-lockfile
bun package-runner.ts

# Build the Linux runner container image (from repo root)
docker build -f runner/Dockerfile -t packaging-runner:local .

# Build lsapctl
cd lsapctl
go build -o ../dist/lsapctl .
./../dist/lsapctl --help
```

---

## Verification & CI Trust Chain

Vela enforces tiered cumulative verification through `scripts/verify_cli.py` (local and fixture checks never substitute for live environment acceptance):

```bash
# Install cross-platform local Git hooks (pre-commit / pre-push)
python scripts/git_hooks_cli.py install

# Tiered verification: static -> unit -> e2e -> live (cumulative by default)
python scripts/verify_cli.py check --suite static --json
python scripts/verify_cli.py check --suite unit --json
python scripts/verify_cli.py check --suite e2e --json

# Run a single suite only (does not imply other suites passed)
python scripts/verify_cli.py check --suite static --only-suite --json

# Studio checks
cd studio
npm run typecheck
npm test -- --run
npm run build
npm run test:e2e
```

Both CI pipelines (`.github/workflows/vela-ci.yml` and `.gitlab-ci.yml`) treat `scripts/verify_cli.py` and `scripts/git_hooks_cli.py check` as the single source of truth:
- **static**: `git diff --check`, TypeScript ratchet (zero new non-TS business files), Go `go vet`, Studio `tsc --noEmit`, `ui_quality_gate.py`, Runner typecheck/bundle, Prometheus & Alertmanager config validation.
- **unit**: Conductor unit & core `-race` suites, `lsapctl -race`, Studio Vitest, Runner `bun test`, Python `unittest`, Fixture Golden.
- **e2e**: Studio production build, Playwright Desktop + Mobile Chrome E2E, Nomad lifecycle & Runner Auth protocol fixtures.
- **live**: Controlled isolated verification against real PostgreSQL, S3/RustFS Object Lock, GitLab, Nomad Linux/Windows runners, Inno Setup + SignTool, OIDC, and notification routing (see [Production Readiness Acceptance](docs/production-readiness.md)).

---

## Documentation Index

### Architecture & Runtime
- [Architecture, Data Flow & State Machines](docs/architecture.md)
- [Nomad & Dagger Architecture Deep Dive (ZH)](docs/nomad-and-dagger-architecture.md)
- [lsapctl Runtime, Offline Image Loading & Upgrade Contract](docs/lsapctl-runtime.md)
- [Nomad Runner Lifecycle](docs/nomad-runner-lifecycle.md)
- [Build Execution Graph](docs/build-execution-graph.md)
- [Development Summary (ZH)](docs/development-summary.md)

### Deployment, Security & Operations
- [Production Deployment, Backup & Rollback Runbook (ZH)](docs/production-deployment-runbook.md)
- [Production Readiness & Live Acceptance](docs/production-readiness.md)
- [Operation Guide (ZH)](docs/operation-guide.md)
- [Local Acceptance Guide](docs/local-acceptance.md)
- [Secret Reference Management](docs/secret-reference-management.md)
- [Auth-Enabled Runner E2E Contract](docs/runner-auth-e2e.md)

### API & Schema Contracts
- [API Overview & Authentication](docs/api.md)
- [OpenAPI 3.1 Specification](docs/openapi.yaml)
- [Product Manifest JSON Schema](docs/product-manifest.schema.json)
- [Component Output Manifest Contract](docs/component-output-manifest.md)
- [GitLab Component Integration](docs/gitlab-component-integration.md)
- [Error Handling & Error Codes](docs/error-handling.md)

### Plans & Requirement Specifications
- [Milestone / Phase Status Board](plans.md)
- [Guided Product Editor UX](docs/requirements/product-editor-guided-ux.human.md) ([AI Spec](docs/requirements/product-editor-guided-ux.ai-spec.md))
- [P0 Dual-Target Packaging Delivery](docs/requirements/p0-dual-target-packaging-delivery.human.md) ([AI Spec](docs/requirements/p0-dual-target-packaging-delivery.ai-spec.md))
- [Custom Components, Online Config Files & Upgrade Locking](docs/requirements/product-components-config-files-and-packaging.human.md) ([AI Spec](docs/requirements/product-components-config-files-and-packaging.ai-spec.md))
- [Optional Windows Signing, Manifest UX & CI Trust Chain](docs/requirements/optional-signing-manifest-ux-and-ci-trust.human.md) ([AI Spec](docs/requirements/optional-signing-manifest-ux-and-ci-trust.ai-spec.md))
- [Product Releases & GitLab Hub](docs/requirements/release-and-gitlab-hub.human.md) ([AI Spec](docs/requirements/release-and-gitlab-hub.ai-spec.md))

---

## Key Environment Variables

See [`infra/deploy/.env.production.example`](infra/deploy/.env.production.example) for the complete production environment template. Core settings:

| Variable | Default | Description |
|---|---|---|
| `PORT` | `8080` | Conductor API listen port |
| `STORE_DRIVER` | `postgres` | Storage driver (`postgres` default; `json` for local fallback only) |
| `DATABASE_URL` | `postgres://packaging:packaging@127.0.0.1:5432/packaging?sslmode=disable` | PostgreSQL connection URI |
| `DRY_RUN` | `true` | Set `false` to submit real Nomad packaging jobs |
| `AUTH_ENABLED` | `false` | Must be `true` in production to enforce sessions, OIDC, and RBAC |
| `AUTH_SESSION_STORE_ENABLED` | `false` | Persists issued platform sessions in the store to enable server-side revocation |
| `AUTH_SESSION_HMAC_KEY` | — | Session signing key (required in production, >= 32 random bytes) |
| `AUTH_RUNNER_TOKEN` | — | Runner bearer token (delivered strictly via Nomad Task Variables, never env/logs) |
| `RUNNER_EXECUTION_HMAC_KEY` | — | Per-dispatch runner execution capability signing key (Conductor-only) |
| `CORS_ALLOWED_ORIGINS` | empty | Same-origin only by default when `DRY_RUN=false` |
| `NOTIFICATION_ALLOW_PRIVATE_NETWORKS` | `false` | Blocks webhook egress to loopback/RFC1918/metadata IPs by default (SSRF protection) |
| `ARTIFACT_STORE` | `local` / `s3` | Bootstrap fallback; day-two changes are hot-applied via Studio Settings |
| `SECRET_BACKEND` | `env` | `env`, `file`, `sops`, `vault`, or `nomad`; hot-verified and switched via Studio |
| `PACKAGING_RUNNER_COMMAND` | `bun /app/package-runner.ts` | Linux Nomad runner command |
| `WINDOWS_RUNNER_COMMAND` | `bun C:\packaging-runner\package-runner.ts` | Windows Nomad runner command |
| `WINDOWS_SIGNING_CMD` | — | Optional Windows signing command; fail-closed if signing is requested without it |

---

## Development Conventions

- **Automation Scripts**: Use Python 3 across platforms; do not add generic PowerShell automation scripts.
- **Strict TypeScript**: All new or refactored modules in `studio/` and `runner/` must use `.ts` / `.tsx` with `strict` enabled (enforced by the zero-new-JS ratchet gate).
- **Naming Style**:
  - Go identifiers: `MixedCaps` (e.g., `RequestID`, `BuildLock`);
  - API JSON fields: `camelCase` (e.g., `productId`, `correlationId`);
  - Structured logs & Prometheus metrics: `snake_case` (e.g., `request_id`, `duration_ms`);
  - Error codes: `SCREAMING_SNAKE_CASE` (e.g., `BUILD_STATE_CONFLICT`);
  - Gate & validation IDs: dotted `kebab-case` (e.g., `release.fixed-version`).
- Full repository guidelines and acceptance gates are documented in [`AGENTS.md`](AGENTS.md).
