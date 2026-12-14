# Vela Implementation Plan

> **Document Status**: Historical implementation roadmap updated to align with the current repository architecture and technology stack. For the live architecture and API contract, see [Architecture](architecture.md), [Nomad & Dagger Architecture](nomad-and-dagger-architecture.md), and [OpenAPI Specification](openapi.yaml).

## Goal

Build an internal packaging system that manages product packaging configuration and delegates builds to controlled runners.

The system uses:

- Go Conductor as the control plane API.
- React + Ant Design 5 for the web console (Vela Studio).
- Nomad as the execution scheduler for Linux (Docker) and Windows (`raw_exec`) builder nodes.
- Bun Runner with optional Dagger (`USE_DAGGER_FOR_LINUX=true` default) for Linux packaging, and host-native Inno Setup + optional SignTool on Windows `raw_exec` runners (Windows packaging does not run inside Dagger).
- Pluggable artifact storage (local filesystem, S3-compatible / RustFS, or Astrum) plus governed upstream component sources (GitLab, OCI registries, manual uploads).

## Phase 1 - MVP Control Plane

Deliverables:

- Product manifest model.
- Build request API.
- Build listing and detail API.
- Dry-run Nomad submission mode for local development.
- JSON file storage for initial persistence.
- Product detail and build request UI.

Scope:

- Linux and Windows targets are represented in the model.
- Actual Windows builder execution is deferred to later phases.
- S3-compatible / Astrum object storage is represented in build metadata and runner environment, with server-side credential proxying added in later phases.

## Phase 2 - Runner Integration

Deliverables:

- Nomad job template per target (Docker for Linux, `raw_exec` for Windows).
- Linux runner image with Bun, Docker CLI, precompiled `velactl`, and optional Dagger.
- Windows runner (`raw_exec`) with Bun, Inno Setup, and optional SignTool signing tools.
- Build log collection.
- Artifact upload metadata.

## Phase 3 - Product Matrix

Deliverables:

- Multiple products under `products/<product>`.
- Profile and customer overlays.
- Manifest schema validation.
- Build variables preview before submission.
- Version pinning and latest resolution.

## Phase 4 - Release Governance

Deliverables:

- Approval workflow.
- Release channels such as QA, staging, and production.
- Checksums and signatures.
- Build reproducibility report.
- Retention policy.

## Phase 5 - Production Hardening

Deliverables:

- PostgreSQL storage.
- Authentication and authorization.
- Secret management integration.
- Audit log.
- Runner capacity and queue monitoring.
- Retry, cancel, and timeout policies.

## Phase 6 - GitLab Component Supply Chain

Goal:

- Consume workload components from GitLab without repeated manual uploads or copied download URLs.
- Keep GitLab responsible for component CI and Vela responsible for immutable component selection, product assembly, approval, and release governance.

High-level delivery order:

1. Productize the existing GitLab Generic Package exact-file resolver and migrate eligible product defaults.
2. Add first-class GitLab providers, server-side credentials, project allowlists, and independent component versions.
3. Add GitLab CI Job Artifact resolution for Preview builds.
4. Add Container Registry digest resolution and online/offline image delivery.
5. Add webhook/pipeline orchestration and end-to-end provenance.
6. Complete production security, observability, credential rotation, and supply-chain gates.

The detailed data model, API/Studio boundaries, compatibility rules, acceptance criteria, and per-phase dependencies are defined in [GitLab Component Integration](gitlab-component-integration.md).

## MVP Local Flow

1. Start the Go API.
2. Start the studio.
3. Create a build from the UI.
4. Conductor persists the build record.
5. Conductor submits a Nomad job or records a dry-run payload when `DRY_RUN=true`.

## Production Flow

1. User selects product, target, profile, customer, version, signing option, and overrides in Vela Studio.
2. Conductor validates the manifest, resolves immutable component digests into a Build Lock, and creates a build record (`dispatching` or `pending_approval`).
3. Conductor writes a task-scoped Nomad Variable (bearing the Runner token and `X-Runner-Execution` HMAC capability) and submits a Nomad batch job.
4. Nomad schedules a Linux Docker runner or Windows `raw_exec` runner.
5. Runner claims the build via `POST /api/runner/tasks/{id}/claim` and downloads locked components through Conductor's build-scoped proxy (keeping S3/Astrum, GitLab, and OCI credentials server-side).
6. Linux runners render templates and package `.tar.gz` via Dagger (or local fallback when `USE_DAGGER_FOR_LINUX=false`); Windows runners compile `setup.exe` directly via host Inno Setup + optional SignTool (never via Dagger).
7. Runner uploads the final artifact and SHA-256 checksum to Conductor (`artifacts/final` and `artifacts/checksum`), Conductor verifies readback integrity into configured artifact storage (local, S3/RustFS, or Astrum), and marks the build `succeeded` ready for QA qualification and `ProductRelease` / `ChannelPointer` promotion.
