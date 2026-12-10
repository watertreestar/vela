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
  Nomad --> WindowsRunner[Windows Runner<br/>raw_exec + Bun + Inno Setup + optional SignTool]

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
  Runner->>Runner: Linux Dagger/tar (.tar.gz) or Windows Inno Setup + optional SignTool (.exe)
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
  [*] --> pending_approval
  pending_approval --> queued: approve
  pending_approval --> rejected: reject
  pending_approval --> canceled: cancel
  queued --> running: runner claim
  queued --> canceled: cancel
  running --> canceled: cancel
  running --> succeeded: runner complete
  running --> failed: runner failed
  succeeded --> preview_validated: validate preview
  preview_validated --> published: promote release
  failed --> queued: retry
  canceled --> queued: retry
  queued --> failed: nomad allocation failed
  running --> failed: heartbeat timeout / allocation failed
  rejected --> [*]
  published --> [*]
```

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
  Final --> Windows[Render Windows setup<br/>ISS/WiX, config files]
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

## Current MVP Coverage

| Requirement | Current status | Notes |
|---|---:|---|
| Product list | Implemented | `GET /api/products`, UI product list |
| Manifest/config management | Implemented | JSON editor, schema validation, dry-run resolver preview, revisions and restore |
| Version selection | Implemented basic | Product manifest has `versions` |
| Build parameters | Implemented | target/profile/customer/channel/version/config/modules/component sources |
| Build records | Implemented | PostgreSQL default storage, JSON fallback available |
| Preview/release gate | Implemented | preview artifact must be validated before release promotion |
| Download address | Implemented | `artifactUri`, `downloadUrl`, build download endpoint |
| Logs | Implemented | runner/system logs and heartbeat |
| Runner claims task | Implemented | `POST /api/runner/tasks/claim` |
| Linux packaging | Implemented MVP | Runner downloads components, renders config, runs optional `LSAPCTL_BUILD_CMD`, creates `tar.gz` |
| Windows packaging | Implemented MVP | Runner supports `WINDOWS_PACKAGER_CMD`; fallback marks placeholder setup output |
| Component repo selection | Implemented MVP | UI and API support repository/manual/fixed/previous-build source kinds |
| Manual upload | Implemented MVP | Upload endpoint, PostgreSQL upload records, local file storage adapter |
| Config override without script changes | Implemented MVP | Resolver merges target/profile/customer/build overrides into build lock |

Release gate enforcement is centralized through the build release check API. The same check set powers the admin dashboard, `validate-preview`, and `publish`, so the UI can show exactly why a build is blocked before the conductor rejects the action. Preview validation checks artifact availability, Build Lock presence, Build Lock target/profile/version consistency, and required component locks. Release publishing adds fixed build versions, fixed component versions, exact component URIs without wildcards, artifact availability, and no recorded build error.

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
