<div align="center">

<img src="docs/assets/vela-hero-en.png" alt="Vela — Enterprise Offline Packaging & Release Control Plane for Linux and Windows" width="100%" />

<br />

# Vela

**Enterprise Offline Packaging & Release Control Plane for Linux and Windows Delivery**

[简体中文](./README.md) · **English**

<p>
  <a href="https://github.com/watertreestar/vela/actions/workflows/vela-ci.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/watertreestar/vela/vela-ci.yml?branch=main&style=flat-square&logo=githubactions&logoColor=white&label=CI" alt="CI Status" />
  </a>
  <img src="https://img.shields.io/badge/Targets-Linux%20.tar.gz%20%7C%20Windows%20.exe-2458d5?style=flat-square" alt="Targets" />
  <img src="https://img.shields.io/badge/Installers-velactl%20%7C%20Inno%20Setup%20%7C%20NSIS-0e7490?style=flat-square" alt="Installers" />
  <img src="https://img.shields.io/badge/Control%20Plane-Go%201.25+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Studio-React%2018%20%2B%20Ant%20Design%205-3178C6?style=flat-square&logo=typescript&logoColor=white" alt="Studio" />
  <img src="https://img.shields.io/badge/Database-PostgreSQL%2018-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL" />
  <img src="https://img.shields.io/badge/Deploy-Docker%20Compose-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker Compose" />
</p>

<p>
  <a href="#why-vela">Why Vela</a> ·
  <a href="#feature-matrix">Feature Matrix</a> ·
  <a href="#end-to-end-delivery-flow">Delivery Flow</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#technical-documentation">Documentation</a>
</p>

</div>

---

## Why Vela

On-premises and air-gapped software teams often struggle with the same operational drag: fragile per-product packaging scripts, code edits just to tweak a customer port or config file, blurred boundaries between test builds and official releases, and risky Linux field upgrades with no rollback safety net.

**Vela turns packaging and release governance into one unified control plane**:

| Traditional Scripted Packaging | Vela Productized Delivery |
|---|---|
| Per-product Shell / Inno scripts that require code changes for config tweaks | **Declarative product modeling & 4-layer online config files** — self-service packaging without editing build scripts |
| Unverified inputs and drifting artifact versions make field issues hard to reproduce | **Immutable `BuildLock`** pinning every component SHA-256 / OCI Digest, target path, and rendered configuration |
| Ad-hoc `install.sh` / `upgrade.sh` scripts risk wiping customer data on upgrade | **Embedded `velactl` CLI** with offline `docker load`, `data`/`logs` protection, and automatic rollback on failed upgrades |
| Tightly coupled Windows scripts and mandatory signing block internal test builds | **Inno Setup & NSIS dual engines + optional code signing** with zero-script auto-generation and fail-closed auditing |
| Test artifacts leak into production without clear QA sign-off or audit trails | **Multi-channel QA gates, `ProductRelease` governance, and atomic channel promotion** with signed evidence archives |

---

## Feature Matrix

### 1. Product Modeling & Layered Configuration

| Feature | Status | Product Value |
|---|:---:|---|
| **Guided 4-Step Product Editor** | ✅ | Basics → Single-Platform Packaging → Component Sources → Workloads & Defaults, with live validation, jump-to-field fixes, and draft stashing when toggling platforms |
| **Multi-Source Component Management** | ✅ | Supports OCI images, component catalog versions, GitLab Packages / Job Artifacts / Registry, S3 / Astrum, fixed URLs, and manual uploads |
| **Custom Placement & Safe Extraction** | ✅ | Declare exact in-package paths (`targetPath`) and optional `.tar.gz`/`.tgz`/`.zip` extraction with traversal and symlink-escape protection |
| **4-Layer Online Config Files** | ✅ | `Product Default → Profile (QA/Prod) → Customer → Per-Build Override`, with `{{variable}}` rendering, live preview, and read-only on-disk template fallback |

### 2. Dual-Target Offline Installer Delivery

| Feature | Status | Product Value |
|---|:---:|---|
| **Linux Offline Packages (`.tar.gz`)** | ✅ | Ships with **`velactl`** as the sole lifecycle CLI (`doctor`, `install`, `start`, `stop`, `restart`, `status`, `restore`, `upgrade`, `uninstall`) |
| **Automatic Offline Docker Load** | ✅ | `velactl install` and `upgrade` automatically import bundled offline image tarballs via `docker load -i` for air-gapped hosts |
| **Protected Runtime Data Paths** | ✅ | Preserves `data` and `logs` (customizable via `preservePaths`) across reinstalls/upgrades and skips them during default backups to prevent disk exhaustion |
| **In-Place Upgrade & Auto-Rollback** | ✅ | `velactl upgrade` enforces SHA-256 checks, downgrade/cross-product guards, and automatically rolls back to the pre-upgrade snapshot on any failure |
| **Windows Dual-Engine Installers (`.exe`)** | ✅ | Built-in **Inno Setup** and **NSIS** engines with zero-script auto-generation that packages every locked component and config file |
| **Windows Branding & Optional Signing** | ✅ | Customize App Name, App ID, Publisher, Copyright, License, and `.ico` upload; enable or skip code signing per build or release with explicit audit status |

### 3. Release Governance & Collaboration

| Feature | Status | Product Value |
|---|:---:|---|
| **Immutable `BuildLock` & Live Logs** | ✅ | Locks exact digests, configs, and runtime settings per build, paired with live SSE log streaming and visual execution graphs |
| **Multi-Channel QA Qualification** | ✅ | Guided gate checks across `beta`, `rc`, and `stable` channels, enforcing fixed versions and separation of duties for `stable` |
| **Product Releases (`ProductRelease`)** | ✅ | Dual-track Product & Engineering release notes, controlled `release_repackage`, and atomic channel pointer updates |
| **Multi-Reader Inbox Notifications** | ✅ | Per-account read tracking for build, approval, and release events with deep links directly to the target resource |

### 4. Security, Identity & Operations

| Feature | Status | Product Value |
|---|:---:|---|
| **Built-in Local Accounts + OIDC / PKCE** | ✅ | Local user management, mandatory first-login password rotation, enterprise OIDC discovery/broker, and revocable server-side sessions |
| **Fine-Grained RBAC** | ✅ | Dedicated roles (`admin`, `operator`, `qa`, `product`, `viewer`) plus build-scoped `runner` execution capabilities |
| **Zero-Storage Secret References** | ✅ | Govern `secret:<name>` metadata and rotation across `env`, `file`, `sops`, `vault`, and `nomad` backends — secret values never enter Vela's DB or browser |
| **Production Security & Observability** | ✅ | Same-origin CORS lockdown, security headers, webhook SSRF guard, signed WORM audit archives, plus Prometheus, Grafana, and Alertmanager rules |

---

## End-to-End Delivery Flow

```mermaid
flowchart LR
  A["1. Model Product<br/>4-step guided platform, component<br/>& 4-layer config setup"] --> B["2. Build & Lock<br/>Immutable BuildLock<br/>Linux .tar.gz & Windows .exe"]
  B --> C["3. QA Gate & Release<br/>Channel checks, dual-track notes<br/>Atomic beta / rc / stable"]
  C --> D["4. Field Delivery<br/>Linux velactl install & rollback upgrade<br/>Windows wizard & optional signing"]
```

---

## Quick Start

Launch the complete production-ready stack (PostgreSQL 18 + Conductor + same-origin Nginx-hosted Studio) with Docker Compose:

```bash
# 1. Create a private environment file (replace all CHANGE_ME placeholders)
cp infra/deploy/.env.production.example /etc/vela/prod.env
chmod 600 /etc/vela/prod.env

# 2. Start Vela
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env up -d --build

# 3. Verify health
curl -fsS http://127.0.0.1:8080/api/health
```

> For TLS reverse-proxy setup, scheduled PostgreSQL backups, and local developer setup, see the technical documentation links below.

---

## Technical Documentation

All architectural deep dives, environment references, CLI contracts, and operational runbooks live under `docs/`:

| Category | Links |
|---|---|
| **Architecture & Runners** | [Architecture & State Machines](docs/architecture.md) · [Nomad & Dagger Deep Dive (ZH)](docs/nomad-and-dagger-architecture.md) · [Nomad Runner Lifecycle](docs/nomad-runner-lifecycle.md) · [Runner Guide](runner/README.md) |
| **Embedded Linux CLI** | [`velactl` Runtime, Offline Image Loading & Upgrade Contract](docs/velactl-runtime.md) |
| **Deployment & Operations** | [Production Deployment, Backup & Rollback Runbook (ZH)](docs/production-deployment-runbook.md) · [Production Readiness & Live Gates](docs/production-readiness.md) · [Operations & Local Dev Guide (ZH)](docs/operation-guide.md) · [Local Acceptance](docs/local-acceptance.md) · [Production Env Template](infra/deploy/.env.production.example) |
| **Security & Governance** | [Secret Reference Management](docs/secret-reference-management.md) · [Auth-Enabled Runner E2E Contract](docs/runner-auth-e2e.md) |
| **API & Contracts** | [API Overview & Auth](docs/api.md) · [OpenAPI 3.1 Spec](docs/openapi.yaml) · [Product Manifest Schema](docs/product-manifest.schema.json) · [GitLab Integration](docs/gitlab-component-integration.md) · [Error Handling](docs/error-handling.md) |
| **Roadmap & Guidelines** | [Milestone / Phase Status Board](plans.md) · [Requirement Specifications](docs/requirements/) · [Repository Rules & Gates](AGENTS.md) |
