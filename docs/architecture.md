# Vela Architecture

> **延伸专题**：关于 Nomad、Bun Runner 与 Dagger 的职责边界、Linux 双路径（`USE_DAGGER_FOR_LINUX=true/false`）以及 Windows `raw_exec` 分工，详见 [Nomad 与 Dagger 架构专题](nomad-and-dagger-architecture.md)。

## Architecture

```mermaid
flowchart LR
  User[Product / Release User] --> UI[Vela Studio<br/>React + Ant Design]
  UI --> API[Conductor API<br/>Go Control Plane]

  API --> Store[(PostgreSQL / JSONStore<br/>builds, releases, manifests, audit)]
  API --> ProductRepo[(Product Manifests<br/>products/*)]
  API --> Nomad[Nomad Scheduler<br/>ACL + Task Variables]
  API --> S3[(S3 / RustFS / Astrum<br/>inputs + installers + evidence)]

  Nomad --> LinuxRunner[Linux Runner<br/>Docker + Bun + optional Dagger]
  Nomad --> WindowsRunner[Windows Runner<br/>raw_exec + Bun + Inno Setup / NSIS + optional SignTool]

  LinuxRunner --> API
  WindowsRunner --> API

  SourceRepos[GitLab / OCI / S3 / Astrum] --> S3
  Upload[Manual Uploads] --> API
```

## Data Flow

```mermaid
sequenceDiagram
  participant User
  participant UI
  participant API
  participant Store
  participant Nomad
  participant Runner
  participant S3

  User->>UI: select product, target, version, profile, signing & config overrides
  UI->>API: POST /api/builds
  API->>Store: save candidate build (dispatching/queued or pending_approval)
  API->>Nomad: write task variable + submit batch job
  API-->>UI: build record

  Nomad->>Runner: start Linux (docker) or Windows (raw_exec) runner
  Runner->>API: POST /api/runner/tasks/{id}/claim
  API->>Store: status=running, runnerId=...
  API-->>Runner: build lock + final config + locked components

  Runner->>API: POST /api/runner/tasks/{id}/heartbeat
  Runner->>API: download locked private components through build-scoped proxy
  Runner->>Runner: render config, templates & lsapctl-runtime.json
  Runner->>Runner: Linux Dagger/tar (.tar.gz) or Windows Inno Setup / NSIS + optional SignTool (.exe)
  Runner->>API: POST /api/runner/tasks/{id}/artifacts/final & checksum
  API->>S3: store package + checksum
  Runner->>API: POST /api/runner/tasks/{id}/complete
  API->>Store: status=succeeded, artifactUri, signing status

  User->>UI: qualify candidate for QA + create Product Release
  UI->>API: POST /api/product-releases & trigger BuildLock Repackage
  API->>Nomad: submit controlled release_repackage job
  User->>UI: dual-sign docs & final approve release
  API->>Store: atomic ChannelPointer update (beta / rc / stable)
```

## Build State Machine

```mermaid
stateDiagram-v2
  [*] --> pending_approval: candidateApprovalRequired=true
  [*] --> dispatching: direct candidate or release_repackage
  pending_approval --> dispatching: approve
  pending_approval --> rejected: reject
  pending_approval --> canceled: cancel
  dispatching --> queued: nomad batch job submitted
  dispatching --> failed: dispatch / nomad submit failed
  dispatching --> canceled: cancel
  queued --> running: build-scoped runner claim
  queued --> canceled: cancel
  queued --> failed: nomad allocation failed
  running --> canceled: cancel
  running --> succeeded: runner complete + readback verified
  running --> failed: runner failed / heartbeat timeout / integrity mismatch
  failed --> dispatching: retry
  canceled --> dispatching: retry
  rejected --> [*]
  succeeded --> [*]
```

After a candidate Build reaches `succeeded`, release governance transitions out of the Build state machine into:

1. **QA Qualification** (`POST /api/builds/{id}/qa-qualification`): records `release_eligible` (with `eligibleChannels`: `beta` / `rc` / `stable`) or `rejected`.
2. **ProductRelease** (`POST /api/product-releases`): tracks dual-track release documents (product notes + engineering notes), binds qualified candidate Builds, and executes controlled BuildLock Repackage (`kind: release_repackage`) before final approval.
3. **ChannelPointer** (`beta` / `rc` / `stable`): atomically points each product channel to the approved `ProductRelease` artifact.

## Configuration Resolution

```mermaid
flowchart TD
  Base[Product Base Manifest] --> Merge[Config Resolver]
  Target[Target Defaults<br/>linux/windows] --> Merge
  Profile[Profile Overlay<br/>qa/prod] --> Merge
  Customer[Customer Overlay] --> Merge
  Pipeline[Build Variables] --> Merge
  Manual[UI Overrides] --> Merge

  Merge --> Final[Final Build Manifest]
  Final --> Linux[Render Linux manifest<br/>compose.yml, config files]
  Final --> Windows[Render Windows setup<br/>Inno Setup setup.iss / NSIS setup.nsi, metadata & config files]
  Final --> Runner[Runner Execution Context]
```

Recommended precedence:

```text
UI overrides > pipeline variables > customer overlay > profile overlay > target defaults > product base
```

## Component Source Flow

```mermaid
flowchart LR
  Component[Component Definition] --> Source{Source Type}
  Source --> Repo[Repository Artifact<br/>GitLab/S3 latest or version]
  Source --> Upload[Manual Upload]
  Source --> Fixed[Fixed URL / Object Path]

  Repo --> Resolve[Version Resolver]
  Upload --> Resolve
  Fixed --> Resolve
  Resolve --> Lock[build-lock.json]
  Lock --> Package[Installer Build]
```

The lock file is critical. Every build should persist the exact resolved component versions and artifact object paths.

## Workload Rendering Flow

```mermaid
flowchart TD
  Manifest[Product Manifest workloads] --> Resolver[Build Resolver]
  Config[Final Config modules/customer/ports/installDir] --> Resolver
  Resolver --> Lock[Build Lock workloads with effective enabled flags]
  Lock --> Plan[pipeline-plan.json]
  Plan --> Docker[Render docker-compose.yml]
  Plan --> Systemd[Render systemd/*.service]
  Plan --> Runtime[Render lsapctl-runtime.json]
  Docker --> Package[Linux tar.gz]
  Systemd --> Package
  Runtime --> Package
```

Components define where artifacts come from. Workloads define how artifacts run after installation. Docker and systemd are both first-class workload runtimes.
`lsapctl` is the only package lifecycle manager; generated runtime files are inputs to `lsapctl`, not competing operational scripts.

## Current Platform Coverage

| Requirement | Current status | Notes |
|---|---:|---|
| Product management | Implemented | `GET/POST /api/products`, Studio guided 4-step product editor, single-platform packaging view, creation/cloning |
| Manifest & online config management | Implemented | Structured 4-step editor + JSON drawer, schema validation, dry-run resolver preview, revisions/restore, 4-layer online config files (`default`/`profile`/`customer`/`build`) |
| Version selection | Implemented | Product manifest `versions`, component version catalog, GitLab/OCI resolution |
| Build parameters | Implemented | target/profile/customer/channel/version/config/modules/component sources/per-build config overrides/Windows signing option |
| Build records | Implemented | PostgreSQL 18 default storage, JSON fallback available |
| QA qualification & Release governance | Implemented | Build release checks, QA qualification (`release_eligible`/`rejected`), `ProductRelease` dual-track docs + BuildLock Repackage, atomic `ChannelPointer` (`beta`/`rc`/`stable`) |
| Download address | Implemented | `artifactUri`, `downloadUrl`, governed build/upload/release download endpoints |
| Logs | Implemented | Runner/system logs, SSE streaming (`follow=true`), and heartbeat observability |
| Runner claims task | Implemented | Build-scoped `POST /api/runner/tasks/{id}/claim` with `X-Runner-Execution` HMAC capability (`POST /api/runner/tasks/claim` retained for auth-disabled local compatibility only) |
| Linux packaging | Implemented | Bun runner with Dagger (default) or local fallback, precompiled/built `lsapctl` (with offline `docker load`, `preservePaths`, `restore`, and `upgrade` auto-rollback), outputs verified `.tar.gz` + `.sha256` |
| Windows packaging | Implemented | Nomad `raw_exec` Bun runner with built-in Inno Setup & NSIS dual engines (`windows-installer.ts`), custom metadata/`.ico` icon, zero-script auto-generation, and optional SignTool signing |
| Component repo selection | Implemented | UI and API support GitLab, OCI registry, component-version catalog, S3/Astrum, manual upload, fixed sources, custom `targetPath` and safe `extract` |
| Manual upload & artifact storage | Implemented | Upload endpoints, PostgreSQL metadata, local / S3-compatible (RustFS) / Astrum storage adapters |
| Config override without script changes | Implemented | Resolver merges target/profile/customer/build overrides and online config files into immutable Build Lock |
| Production deployment & security | Implemented | `infra/deploy/docker-compose.prod.yml`, PostgreSQL backup/restore CLI, same-origin CORS, security headers, SSRF webhook egress guard |

Release gate enforcement is centralized through the build release-check API (`GET /api/builds/{id}/release-check`), QA qualification (`POST /api/builds/{id}/qa-qualification`), and `ProductRelease` governance endpoints, so Vela Studio can show exactly why a candidate Build or release channel transition is blocked before Conductor rejects the action. Candidate verification checks verified final + checksum artifact binding, Build Lock presence and target/profile/version consistency, and required component locks. Controlled release publication adds QA qualification for the target channel, fixed build and component versions, exact immutable component URIs/digests, controlled BuildLock Repackage verification, dual-track release document sign-off, Separation of Duties (for `stable`), and atomic `ChannelPointer` updates.

## Target Capability

The core goal is that users can change the following without changing build scripts:

- ports
- service versions
- default install directory
- customer name
- license
- database password policy
- module enablement
- component artifact source
- Linux/Windows packaging target

This requires a declarative packaging manifest and renderer pipeline, not hardcoded build scripts.
