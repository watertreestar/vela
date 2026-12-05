# Vela API

Base URL:

```text
http://localhost:8080
```

## Authentication

Local development can keep `AUTH_ENABLED=false`. When `AUTH_ENABLED=true`, protected APIs require `Authorization: Bearer <token>`.

Supported token types:

- Static platform tokens: `AUTH_ADMIN_TOKEN`, `AUTH_OPERATOR_TOKEN`, `AUTH_QA_TOKEN`, `AUTH_PRODUCT_TOKEN`, `AUTH_VIEWER_TOKEN`, and the system-only `AUTH_RUNNER_TOKEN`.
- OIDC/JWKS bearer JWT for human users when `OIDC_ISSUER`, `OIDC_AUDIENCE`, and `OIDC_JWKS_URL` are configured.

OIDC tokens require RS256 and JWKS signature, issuer, audience, `exp`, and optional `nbf` validation. The role claim defaults to `roles`; mapping uses `OIDC_ADMIN_ROLE`, `OIDC_OPERATOR_ROLE`, `OIDC_QA_ROLE`, `OIDC_PRODUCT_ROLE`, and `OIDC_VIEWER_ROLE`, with precedence `admin > operator > qa > product > viewer`. These are action-specific roles, not permission inheritance: operator cannot qualify QA or edit product notes. The audit actor id is `oidc:<subject>` (default claim `sub`). Runner APIs use `AUTH_RUNNER_TOKEN` plus the per-dispatch `X-Runner-Execution` capability, both from Nomad-secrets files only. `runner_e2e_cli.py` accepts its human operator/admin bearer only through `PACKAGING_OPERATOR_TOKEN` and its Nomad read token only through `NOMAD_TOKEN`; reports redact secrets.

The admin studio can obtain that bearer token either from an implicit/bearer callback or through Authorization Code + PKCE when `VITE_OIDC_RESPONSE_TYPE=code` and `VITE_OIDC_TOKEN_URL` are configured. The API boundary remains `Authorization: Bearer <token>`. By default that token is the IdP token; with the optional broker below it becomes a short-lived platform session token.

When `OIDC_TOKEN_URL`, `OIDC_CLIENT_ID`, and `AUTH_SESSION_HMAC_KEY` are configured, the API also exposes an optional broker:

```http
POST /api/auth/oidc/token
```

Request:

```json
{
  "code": "authorization-code",
  "codeVerifier": "pkce-code-verifier",
  "redirectUri": "https://packaging.example.com/"
}
```

The broker exchanges the code with the configured IdP token endpoint, validates the returned OIDC JWT with the same JWKS/issuer/audience/role policy, and returns a platform bearer session token:

```json
{
  "token": "pps_...",
  "tokenType": "Bearer",
  "role": "operator",
  "subject": "oidc:alice",
  "sessionId": "ses_...",
  "expiresAt": "2026-06-24T12:00:00Z"
}
```

The returned platform token is accepted by protected APIs through `Authorization: Bearer <token>`. By default it is stateless and expires according to `AUTH_SESSION_TTL_SECONDS`. Set `AUTH_SESSION_STORE_ENABLED=true` to persist issued platform sessions server-side; then the token contains a session id and protected APIs reject the token when that session is revoked or expired in the store.

```http
POST /api/auth/logout
Authorization: Bearer <platform-session-token>
```

Logout revokes the persisted platform session when `AUTH_SESSION_STORE_ENABLED=true`. For static tokens or raw IdP access tokens it is a no-op for the server and can still be used by the studio as a unified "clear local token" action.

Studio reads browser-safe runtime login metadata from the public `GET /api/auth/config` endpoint. Authentication administrators use `GET /api/settings/auth`, `POST /api/settings/auth/discover`, `POST /api/settings/auth/test`, and `PUT /api/settings/auth` to discover, verify, and hot-apply OIDC/JWKS and session settings. Discovery reads the issuer's standard OpenID configuration, requires an exact issuer match, and returns only public endpoints. The managed contract accepts only `clientSecretRef` and `sessionHmacSecretRef`; raw values and static recovery tokens are excluded. Updates are admin-only, verify JWKS, enforce Secret Reference governance, and reject configurations that would remove every admin access path.

Secret Backend metadata is managed through `GET /api/settings/secret-backend`, `POST /api/settings/secret-backend/test`, and `PUT /api/settings/secret-backend`. The test endpoint authenticates the Vault token with `lookup-self` or the Nomad token with `acl/token/self`; when no Nomad token is configured it probes cluster reachability. It may additionally resolve a `testSecretRef`, but returns only readiness. Updates verify every enabled reference before hot-switching and persist no Vault/Nomad token or secret value.

## Operations

```http
GET /metrics
```

Returns Prometheus text exposition. When `AUTH_ENABLED=true`, any human platform role may read it; runner cannot.

Key metric families:

- `packaging_builds_total`, `packaging_preview_ready_builds_total`, `packaging_release_ready_builds_total`
- `packaging_release_gate_blockers_total`
- `packaging_uploads_total`, `packaging_upload_bytes_total`
- `packaging_runners_total`, `packaging_runner_running_builds`, `packaging_runner_last_heartbeat_age_seconds`
- `packaging_runner_cache_entries`, `packaging_runner_cache_bytes`, `packaging_runner_cache_files`, `packaging_runner_cache_scan_truncated`

Runner cache metrics are parsed from the latest runner `cache <stage>:` heartbeat/log summaries. The same snapshots are still written by the runner under `context/rendered/runner-cache-<stage>.json`.

## Artifact storage settings

```http
GET  /api/settings/artifact-storage
POST /api/settings/artifact-storage/test
PUT  /api/settings/artifact-storage
```

Viewer/QA/operator/admin can read the effective safe configuration; only admin can
test or update it. The mutation body selects `local`, `s3`, or `astrum`.
S3 uses connection metadata, bucket behavior, governed `accessKeySecretRef` /
`secretKeySecretRef` / optional `sessionTokenSecretRef`, or `credentialMode: iam`.
Astrum uses `endpoint`, `repository`, `authMode` (`basic` or `bearer`),
`username` for Basic auth, `secretRef`, and optional `allowedPrefix`.
Raw credential fields are rejected. `archiveRetentionMode`, `archiveRetentionDays`,
and `archiveLegalHold` manage S3 WORM policy for audit and Release Evidence archives.
When any WORM policy is enabled, testing requires the existing bucket to report
S3 Object Lock as enabled; a newly auto-created bucket is created with Object
Lock enabled. Testing is read-only and can return `bucket_missing` when
the Provider is reachable and the submitted policy permits creation during
apply. Updating tests first, creates only a confirmed-missing bucket when that
policy is enabled, persists the safe settings, writes an audit event, and
hot-applies the new Store without a restart. `origin` distinguishes managed
settings from the environment-variable bootstrap fallback.

Astrum output requires an online hosted raw repository with `ALLOW_ONCE`.
The credential must have repository read-config permission for
`GET /service/rest/v1/repositories/raw/hosted/{repository}` so Conductor can
verify the write policy, as well as the required content permissions.
`ALLOW_ONCE` prevents overwrite; it is not WORM. Unsupported archive retention
APIs reject on Astrum and never fall back to local storage. Output bootstrap
uses `ARTIFACT_STORE=astrum`, `ASTRUM_ENDPOINT`, `ASTRUM_REPOSITORY`,
`ASTRUM_AUTH_MODE` (default `basic`), `ASTRUM_USERNAME`, `ASTRUM_SECRET_REF`,
and optional `ARTIFACT_ALLOWED_PREFIX`. Managed settings override bootstrap.

## Component input storage and delivery

These routes use the same human bearer authentication as other protected APIs.
There is no separate delivery role and runner tokens cannot call them.

| Routes | Roles when authentication is enabled |
| --- | --- |
| `GET /api/settings/component-storage`, `GET /api/component-build-policy` | viewer, qa, operator, admin |
| `PUT /api/settings/component-storage`, `POST /api/settings/component-storage/test` | admin |
| `GET /api/component-build-requests`, `GET /api/component-build-requests/{id}` | viewer, qa, operator, admin |
| `POST /api/component-build-requests`, `POST /api/component-build-requests/{id}/cancel`, `POST /api/component-build-requests/{id}/retry` | qa, operator, admin |
| `POST /api/component-build-requests/{id}/bind-pipeline`, `POST /api/component-build-requests/{id}/fail` | admin |
| `GET /api/component-versions`, `GET /api/component-storage/objects` | viewer, qa, operator, admin |
| `GET /api/component-versions/{id}/download`, `GET /api/component-storage/download` | qa, operator, admin |

Input settings use the same JSON field names as artifact storage, but `backend`
is `""` (disabled), `astrum`, or `s3`. Input and output repositories and credentials
are independent. Input rejects public URLs, nonzero archive retention, legal hold,
and automatic bucket creation. S3 requires `credentialMode: secret-refs` or `iam`,
never output bootstrap credentials; Astrum rejects S3 fields, and S3 rejects
Astrum fields. Input tests are read-only and return `{"status":"ready"}`.
Read/update responses include safe settings, `origin`, and `updatedAt`; secret
values are never returned. Persisted input Provider snapshots are purpose-tagged
`component-input` (or `component-input-legacy` for bootstrap history).

`GET /api/component-build-policy` returns an array of
`{providerId, project, refs, componentIds, platforms, variableKeys}` from controlled
trigger rules. Create a request with:

```http
POST /api/component-build-requests
Idempotency-Key: engine-1.0.0-linux
Content-Type: application/json

{"providerId":"corp","project":"42","ref":"main","expected":[{"componentId":"engine","version":"1.0.0","platform":"linux-amd64"}],"variables":{}}
```

The response is `202` with a persisted `ComponentBuildRequest`. `expected` has
1 to 100 distinct component/version/platform identities with explicit versions
(not `latest`); controlled rules constrain project, ref, components, platforms,
and variable keys. The server resolves the project and full commit, fixes the
input Provider, and sets a 24-hour deadline before submission. Requests expose
`id`, `revision`, optional `idempotencyKey`, `requestHash`, `providerId`,
`projectId`, `projectPath`, `ref`, `commitSha`, `expected`, optional `variables`,
`inputProviderId`, `outputPrefix`, optional `manifestKey`, `pipelineId`, `jobId`,
`status`, optional `errorCode`, `message`, `cancellationError`, `createdBy`,
`createdAt`, `updatedAt`, and `deadline`. List returns an unpaginated array.

`Idempotency-Key` is optional, actor-scoped, at most 200 characters, and cannot
contain NUL/CR/LF. Same key and normalized payload replay the saved request;
different payload returns `COMPONENT_REQUEST_CONFLICT`. Expected outputs are
sorted before hashing. Retry accepts the same header and only failed/canceled
requests; use a fresh key for a new execution. Retry creates a new request,
revalidates policy, and resolves the ref again rather than reusing the old SHA.

States are `queued`, `submitting`, `submission_unknown`, `running`,
`awaiting_outputs`, `verifying`, `succeeded`, `failed`, and `canceled`.
The coordinator persists `submitting` before contacting GitLab. An uncertain
submission or restart during submission becomes `submission_unknown`; it searches
for the exact request marker and never blindly resubmits. A unique matching
Pipeline can be rebound automatically. Admin `bind-pipeline` accepts
`{"pipelineId":456}` only for an unknown submission and only if it is the unique
matching execution. Admin `fail` accepts `{"reason":"investigation result"}`
(2 to 500 characters) only for unknown submissions. These unknown states remain
recoverable instead of expiring under the ordinary deadline.

Cancel rejects terminal requests, persists `canceled` before attempting external
Pipeline cancellation, and returns the request even when that external operation
fails (`cancellationError` explains it). Canceled requests cannot adopt outputs.
The coordinator pulls the exact `outputs.json` after Pipeline success, verifies
request/project/commit/Pipeline/successful Job and the complete expected set, then
checks every object's actual bytes, size, and SHA-256 before atomic adoption.
No CI registration callback is exposed. See [the manifest and upload utility
guide](component-output-manifest.md) for publication order and CLI usage.

`GET /api/component-versions?componentId=engine&platform=linux-amd64&search=1.0&limit=50&offset=0`
returns `{items, total}` (`limit` 1 to 200, default 50; `offset` nonnegative).
Rows retain `output`, `providerId`, `bucket`, `registeredAt`, optional `requestId`
and `gitlab`; new verified rows additionally contain `id`,
`location: {providerId, backend, objectKey, versionId?}`, and
`verification: {status, verifiedAt, manifestKey}`. Historic declarations are not
upgraded and cannot download as verified deliverables (`COMPONENT_VERSION_NOT_VERIFIED`).

Use `{"kind":"component-version","sourceRef":"cv-...","platform":"linux-amd64"}`
as a component source. `sourceRef` is the immutable catalog ID, not a direct URL;
`uri` and `url` are rejected. Resolution checks version/platform and writes
`componentVersionId`, `componentId`, `componentSize`, `storageLocation`,
`providerId`, GitLab project/commit/Pipeline/Job, platform, and verification time
into BuildLock `sourceIdentity`. Runner downloads use the scoped Conductor proxy,
not credential-bearing storage URLs, and recheck the locked identity and bytes.

`GET /api/component-storage/objects?prefix=...` returns an array of
`{key,size,versionId?,verified}` within the current input's allowed prefix;
these browsed objects are not catalog-ready. `GET /api/component-storage/download?key=...`
downloads a raw object, not a verified catalog entry. Both raw and verified
component downloads compute the actual digest before serving and return
`X-Artifact-Sha256`, `Content-Type: application/octet-stream`, and attachment
`Content-Disposition`. Verified downloads also enforce the saved digest and size.

Static, unit and e2e gates passed in the 2026-12-04 implementation run. Isolated Astrum /
RustFS four-way storage combinations and PostgreSQL persistence checks passed.
GitLab execution facts still used an HTTP fixture and Runner ran directly under
Bun, not Nomad. Required live gates remain unexecuted and fail closed; this is
not complete Milestone MVP or production acceptance. See the manifest guide for
the exact boundary, image identities and local report paths.

## GitLab Provider settings

```http
GET  /api/settings/gitlab-provider
POST /api/settings/gitlab-provider/test
PUT  /api/settings/gitlab-provider
```

Human platform roles can read safe Provider metadata; only admin can test or
update it. The managed configuration contains a Secret Backend reference, never
the token value. For cross-project discovery use a service-account Personal
Access Token or a Group Access Token with `read_api`; the project catalog calls
GitLab with `membership=true` and server-side search/pagination. An empty
`allowedProjects` permits every project visible to that GitLab identity, while a
non-empty list further restricts access by numeric ID, exact namespace, or
`group/*`. Updates validate catalog access, persist in `system_settings`, write
an audit event, and hot-switch the Provider without restarting Conductor.
Optional `webhookUrl`, `webhookSecretRef`, and
`webhookManagementSecretRef` fields enable Vela-managed Project Hooks. The
callback secret must be independent from all GitLab API credentials. The
management reference resolves a PAT/Group Access Token with `api` scope and
Maintainer access, and is used only for explicit hook list/ensure/delete calls.

## Source providers

Source-provider catalogs and source resolution require a human platform identity when auth is enabled. Mutations have separate action allowlists. Studio calls Conductor, never receives a GitLab token and never calls GitLab directly.

```http
GET /api/source-providers
GET /api/source-providers/{id}/projects?search=engine&page=1&perPage=20
GET /api/source-providers/{id}/packages?project=42&search=engine&page=1&perPage=20
GET /api/source-providers/{id}/package-files?project=42&packageId=7&page=1&perPage=20
GET /api/source-providers/{id}/pipelines?project=42&ref=main&sha=<commit>&page=1&perPage=20
GET /api/source-providers/{id}/jobs?project=42&pipelineId=1842&page=1&perPage=20
GET /api/source-providers/{id}/job-artifact-files?project=42&jobId=9917&page=1&perPage=20
GET /api/source-providers/{id}/registry-repositories?project=42&page=1&perPage=20
GET /api/source-providers/{id}/registry-tags?project=42&registryRepositoryId=17&page=1&perPage=20
POST /api/component-sources/resolve
```

The provider response contains safe metadata only: provider id, kind, base URL, enabled/auth-configured booleans, and the project allowlist. Catalog responses use `{items, page, perPage, nextPage}`. Project results are filtered against the managed allowlist (or the bootstrap `GITLAB_PACKAGE_ALLOWED_PROJECTS` fallback); Package and file queries first resolve the project through GitLab and enforce the same allowlist against both project ID and full namespace path. BuildLock records both the immutable numeric project ID and the server-resolved namespace path snapshot.

Product Manifests can remain vendor-neutral by using a deployment-managed source reference:

```json
{"kind":"managed","sourceRef":"lsap.location-engine"}
```

`COMPONENT_SOURCE_BINDINGS_FILE` maps that logical name to a concrete `artifact-repository`, `gitlab-package`, `gitlab-job-artifact`, or `gitlab-container-image` source. The mapping contains no credentials. Conductor resolves it before building and writes the concrete source plus immutable identity into BuildLock; an absent, nested, or unsupported binding fails closed. Changing MinIO to GitLab therefore changes deployment configuration, not the Product Manifest.

Resolve preview request:

```json
{
  "source": {
    "kind": "gitlab-package",
    "providerId": "corp-gitlab",
    "project": "42",
    "packageName": "location-guard",
    "packageVersion": "1.8.0",
    "file": "location-guard-linux-amd64.tar.gz"
  }
}
```

The response contains the exact URI, computed SHA-256, and `sourceIdentity`, but does not create a Build. Catalog and successful resolution operations are written to the audit log. GitLab failures use stable Vela errors; the token and raw GitLab response body are never returned.

Job Artifact preview request:

```json
{
  "source": {
    "kind": "gitlab-job-artifact",
    "providerId": "corp-gitlab",
    "project": "42",
    "ref": "main",
    "commitSha": "a31f98c...",
    "pipelineId": 1842,
    "jobId": 9917,
    "artifactPath": "dist/location-guard.tar.gz"
  }
}
```

Pipeline catalog results are restricted to successful pipelines. Job results are restricted to successful jobs with a non-erased, non-expired artifact archive and a commit matching the selected pipeline. File listing downloads a size-limited ZIP archive in Conductor and returns normalized exact paths; wildcard paths are rejected. Resolution revalidates the project allowlist, pipeline status/ref/commit, job status/pipeline/commit, and expiry before hashing the exact raw artifact file. The BuildLock records provider, project, commit, pipeline, job, path, SHA-256, and the expiration time when GitLab supplies one.

`gitlab-job-artifact` is a candidate source. The stable gate `release.gitlab-job-artifact-policy` blocks direct stable qualification even with complete source identity. Promote files to verified long-term component storage before stable. Historical GitLab Packages, Job Artifacts, local and S3 records remain readable through existing endpoints and retain their original permissions; no historical bytes or BuildLocks are migrated or requalified.

Container image preview request:

```json
{
  "source": {
    "kind": "gitlab-container-image",
    "providerId": "corp-gitlab",
    "project": "42",
    "registryRepositoryId": 17,
    "imageRepository": "registry.gitlab.example.com/platform/location-guard/api",
    "tag": "1.8.0",
    "platform": "linux/amd64",
    "deliveryMode": "offline"
  }
}
```

Conductor verifies that the registry repository belongs to the allowlisted project, completes the Registry V2 Bearer challenge with server-side credentials, selects the requested platform from an OCI/Docker manifest list, and records the platform manifest digest rather than trusting the tag. `sourceIdentity` also records media type, image size, delivery mode, and optional SBOM/provenance URIs. Online Docker workloads are rewritten to `repository@sha256:...`. Offline Runner tasks retrieve a generated OCI archive through the build-scoped component proxy and independently verify that `index.json` and the manifest blob contain the locked digest.

Release checks `release.gitlab-image-digest` and `release.gitlab-image-policy` reject mutable/incomplete identities or failed platform, size, signature, and vulnerability policy state. Current built-in policy enforces the provider platform allowlist, maximum image size, exact digests, and fail-closed policy state; signature and vulnerability status are recorded as `not-required` until a deployment enables a trusted verifier/scanner integration.

## GitLab pipeline integration

```http
POST /api/integrations/gitlab/events/{providerId}
GET /api/integrations/gitlab/events?limit=100
POST /api/source-providers/{providerId}/pipeline-triggers
GET /api/source-providers/{providerId}/project-webhooks?project=42
PUT /api/source-providers/{providerId}/project-webhooks
DELETE /api/source-providers/{providerId}/project-webhooks/{hookId}?project=42
```

Project-hook management is admin-only. `PUT` accepts `{"project":"42"}`, first
revalidates the project through the Provider membership/allowlist boundary, and
then creates or reconciles the exact managed callback through GitLab's Project
Hooks API. Vela explicitly enables Pipeline events, disables Push/Tag/Job event
delivery, and enables TLS verification. Repeating `PUT` rotates the callback
secret without creating another matching hook. `DELETE` refuses to touch hooks
whose URL differs from the active Provider callback. Responses and audit events
never contain either token or the callback secret.

The webhook endpoint does not use the platform bearer. It requires `X-Gitlab-Event-UUID` plus either `X-Gitlab-Token: <GITLAB_WEBHOOK_SECRET>` or `X-Vela-Signature: sha256=<HMAC-SHA256(body)>`. The payload is limited to 1 MiB. Missing server secret returns `503`; invalid authentication returns `401`. The delivery UUID is combined with the provider ID to derive stable audit/build IDs, so replayed deliveries do not create another build.

A native successful Pipeline Hook registers a candidate. An optional CI callback can add this top-level object:

```json
{
  "releaseManifest": {
    "compatibilityId": "suite-2026.10",
    "productId": "lsap",
    "target": "linux",
    "profile": "qa",
    "version": "2026.10.20",
    "autoPreview": true,
    "componentVersions": {"engine": "1.8.0"},
    "componentOverrides": {}
  }
}
```

`GITLAB_AUTOMATION_RULES_JSON` is fail-closed. A rule must match provider, the GitLab-resolved project ID/path, and ref glob. Candidate creation additionally requires matching product/target/profile and `autoPreview=true` on both rule and manifest. Only `gitlab-package`, `gitlab-job-artifact`, and `gitlab-container-image` overrides are accepted; Job Artifact commit and pipeline identity must match the callback. The candidate queues by default; only a product with `candidateApprovalRequired=true` keeps it in `pending_approval`. The GitLab provider/project/ref/commit/pipeline/delivery/compatibility identity remains in its BuildLock.

Integration event `state` is `preview_queued` for the default autoqueued candidate or `preview_pending_approval` for explicit manual approval. The historical `preview` field names remain transport identifiers, not the removed Build validation/publish flow.

```json
[
  {
    "providerId": "corp-gitlab",
    "project": "42",
    "refs": ["main", "release/*"],
    "productId": "lsap",
    "target": "linux",
    "profile": "qa",
    "autoPreview": true,
    "allowTrigger": true
  }
]
```

Human roles may list sanitized integration events. QA/operator/admin may trigger an allowed pipeline:

```json
{"project":"42","ref":"main","variables":{"VELA_PRODUCT":"lsap"}}
```

The trigger returns `202` with the GitLab pipeline record and never waits for completion. Audit metadata contains variable keys but never values. With `GITLAB_STATUS_WRITEBACK=true`, Vela writes lifecycle statuses back to GitLab on a best-effort basis. GitLab success is not release approval: QA qualification, confirmed release documents, integrity-checked Repackage and ProductRelease publication remain authoritative.

## Products

```http
GET /api/products
GET /api/products/{id}
GET /api/products/{id}/manifest
PUT /api/products/{id}/manifest
POST /api/products/{id}/manifest/dry-run
GET /api/products/{id}/manifest/revisions
POST /api/products/{id}/manifest/revisions/{revision}/restore
GET /api/products/{id}/versions
GET /api/products/{id}/overlays/profiles
GET /api/products/{id}/overlays/profiles/{name}
PUT /api/products/{id}/overlays/profiles/{name}
GET /api/products/{id}/overlays/customers
GET /api/products/{id}/overlays/customers/{name}
PUT /api/products/{id}/overlays/customers/{name}
```

`PUT /api/products/{id}/manifest` accepts the full product manifest JSON. The API validates the manifest shape before saving and rejects invalid targets, component source kinds, missing target defaults, invalid workload runtime, and workload references to unknown components.

`POST /api/products/{id}/manifest/dry-run` validates a draft manifest and resolves it with build parameters without creating a build:

```json
{
  "manifest": {},
  "target": "linux",
  "profile": "qa",
  "customer": "example-customer",
  "version": "1.0.0",
  "releaseChannel": "preview",
  "configOverrides": {},
  "componentOverrides": {},
  "componentVersions": {
    "location-engine": "2.3.1",
    "ui": "4.2.5"
  },
  "variables": {}
}
```

`componentVersions` allows each component to use a version independent from the product build version. Resolution precedence is explicit `componentOverrides[componentId].packageVersion`, `componentVersions[componentId]`, the component Manifest default, then the top-level build `version`.

First-class GitLab Generic Package source:

```json
{
  "kind": "gitlab-package",
  "providerId": "corp-gitlab",
  "project": "platform/location-guard",
  "packageName": "location-guard",
  "packageVersion": "1.8.0",
  "file": "location-guard-linux-amd64.tar.gz"
}
```

The resolved component and Build Lock include `sourceIdentity` with the provider, project, package version, exact file and resolution time. GitLab credentials are never included in that identity.

Response:

```json
{
  "valid": true,
  "errors": [],
  "buildLock": {},
  "config": {},
  "components": []
}
```

Every manifest save creates a revision. Revision list responses omit the full manifest body; restore promotes a revision back to the current manifest and creates a new save revision.

Overlay endpoints read and write JSON files under:

```text
products/{id}/profiles/{name}.json
products/{id}/customers/{name}.json
```

Overlay names may contain letters, numbers, dot, underscore, and hyphen.

## Builds

```http
GET /api/builds
POST /api/builds
GET /api/builds/{id}
GET /api/builds/{id}/execution-graph
GET /api/builds/{id}/download
GET /api/builds/{id}/logs
GET /api/builds/{id}/logs/stream
GET /api/builds/{id}/release-check
POST /api/builds/{id}/logs
POST /api/builds/{id}/approve
POST /api/builds/{id}/reject
PUT /api/builds/{id}/qa-qualification
POST /api/builds/{id}/cancel
POST /api/builds/{id}/retry
```

`GET /api/builds/{id}/download` returns a redirect when the build has `downloadUrl`, or a JSON `artifactUri` fallback when only `artifactUri` is available. Linked upload downloads retain their original retention and downloadPolicy behavior: restricted requires operator/admin, platform accepts human platform roles, public remains anonymous. The new channel distribution routes apply their own policy without exposing the private storage location. Successful Build and upload downloads record separate audit events when both endpoints are used.

Create build request:

```json
{
  "kind": "candidate",
  "productId": "lsap",
  "target": "linux",
  "profile": "qa",
  "customer": "customer-a",
  "version": "1.0.0",
  "releaseChannel": "preview",
  "configOverrides": {
    "installDir": "/opt/customer-lsap",
    "ports": {
      "web": 49000
    },
    "customer": {
      "name": "Customer A",
      "license": "enterprise"
    },
    "database": {
      "passwordPolicy": "strong"
    },
    "modules": {
      "camera": false,
      "push": true
    }
  },
  "componentOverrides": {
    "ui": {
      "kind": "fixed-url",
      "url": "https://artifacts.example.com/ui/dist.zip"
    }
  },
  "variables": {
    "defaultPort": "48000"
  }
}
```

Candidate lifecycle (`candidateApprovalRequired` is a product Manifest boolean, default `false`):

```text
queued -> running -> succeeded
pending_approval -> queued -> running -> succeeded  # explicit approval policy only
pending_approval -> rejected
running -> failed
pending_approval|queued|running -> canceled
failed|canceled -> queued
```

Users may create only `kind=candidate`; omitted kind uses that default. `release_repackage` Builds are created internally by ProductRelease, never by a user create/retry call. A candidate stays `succeeded` after QA qualification and publication. Historical records may still contain legacy statuses, `validatedAt`, `publishedAt` and `releaseChannel=release`; those fields are read-only history, not available transitions. The old Build validate-preview/publish writes have been removed.

QA/admin qualify a succeeded candidate with `PUT /api/builds/{id}/qa-qualification`:

```json
{"status":"release_eligible","eligibleChannels":["beta","rc","stable"],"summary":"Regression passed","testReportUrl":"https://qa.example.com/reports/1.0.0","knownIssues":""}
```

The response is the updated Build with `qaQualification: {status, eligibleChannels, summary, testReportUrl, knownIssues, verifiedBy, verifiedRole, verifiedAt}`. The server supplies verifier identity/time. Status is `release_eligible` or `rejected` for writes; absent qualification means `unverified`. Rejection requires a nonempty `summary`. Qualification requires live verified output/checksum and applies retention holds. Stable additionally requires a fixed non-`latest` version, exact component identities/URIs, and full GitLab provenance/SHA-256; Job Artifacts cannot qualify directly for stable. Requalifying reruns the selected channel gates. Revoking or removing an eligible channel while referenced by an uncanceled release fails with `BUILD_IN_USE_BY_RELEASE`; published references cannot be unbound to bypass this protection.

`GET /api/builds/{id}/execution-graph` returns the read-only lifecycle graph used by Studio. It is derived from Build execution, QA qualification and release references. It never schedules work or replaces the authoritative `BuildLock`, ProductRelease or `release-check` response.

```json
{
  "schemaVersion": "vela.execution-graph/v1",
  "buildId": "build-id",
  "updatedAt": "2026-10-23T04:00:00Z",
  "nodes": [
    {
      "id": "runner",
      "kind": "runner",
      "title": "Runner 执行",
      "status": "succeeded",
      "summary": "Runner 已报告构建成功。",
      "startedAt": "2026-10-23T03:50:00Z",
      "completedAt": "2026-10-23T03:58:00Z"
    }
  ],
  "edges": [
    {"id": "dispatch-runner", "source": "dispatch", "target": "runner"}
  ]
}
```

Node status is one of `pending`, `running`, `succeeded`, `failed`, `blocked`, `skipped`, or `canceled`. A missing observation must not be rendered as success. The node IDs are stable for the v1 contract: `request`, `approval`, `dispatch`, `runner`, `package`, `artifact`, `checksum`, `verification`, `preview`, `release`, and `publish`.

`GET /api/builds/{id}/release-check?channel=stable` evaluates candidate readiness; `channel` accepts `beta`, `rc`, or `stable`, default `stable`. `previewReady` retains byte/output/BuildLock readiness. `releaseReady` also requires QA `release_eligible` for that channel, plus fixed identities for stable. It does not publish a Build or bypass ProductRelease document/Repackage gates.

`GET /api/builds`, `GET /api/builds/{id}`, and mutation responses include `releaseCheckSummary`. Build responses also expose `kind`, optional `qaQualification`, `parentBuildId`, `productReleaseId`, `releaseDocs`, `releaseDocsSha256`, `buildLockHash`, `smokeVerified`, `smokeVerifiedAt`, and `releaseRefs[]` (`productReleaseId`, `channel`, `releaseStatus`, `role=source_qa|final_repackage`, `isCurrentChannel`, `publishedAt`).

```json
{
  "buildId": "build-id",
  "stage": "preview",
  "previewReady": true,
  "releaseReady": false,
  "blockingCount": 1,
  "checks": [
    {
      "id": "release.fixed-version",
      "stage": "release",
      "title": "构建版本固定",
      "status": "blocked",
      "reason": "release requires a fixed build version"
    }
  ]
}
```

Inspect `checks[].id` and stable error codes rather than matching translated messages. Candidate readiness is not an assertion that a ProductRelease has been published.

`GET /api/builds/{id}/logs/stream` returns `text/event-stream` records:

```text
event: log
data: {"time":"...","source":"runner-1","message":"downloaded components","sequence":5}
```

Without query parameters the endpoint emits the current log snapshot and closes. With `?follow=true`, it keeps the connection open and polls for new log records.

## ProductRelease, channels and role boundaries

| Action | Allowed human roles |
| --- | --- |
| General product/Build/release/channel/audit/Runner/notification reads | admin, operator, qa, product, viewer |
| Manifest/Overlay changes | admin, operator |
| Upload; create/approve/reject/cancel/retry candidate | admin, operator, qa |
| QA qualify/reject; bind/unbind candidate | admin, qa |
| Create/clone/cancel release; Repackage/partial retry; publish beta/rc; repackage published notes | admin, operator, qa |
| Edit/confirm product notes | admin, product |
| Edit/confirm engineering notes; acknowledge drift | admin, operator |
| Stable final approval; channel policies; rollback | admin |
| Published online notes | admin (both blocks), operator (engineering only), product (product only) |

Runner is a system identity, not a human role. Disabling auth uses `system(admin)`; production stable separation of duties requires auth enabled and distinct identities.

```http
GET  /api/product-releases?productId=lsap&channel=stable&releaseStatus=open&docsStatus=approved&buildId=build-id
POST /api/product-releases
GET  /api/product-releases/{id}
PUT  /api/product-releases/{id}/product-notes
PUT  /api/product-releases/{id}/engineering-notes
POST /api/product-releases/{id}/bind-build
DELETE /api/product-releases/{id}/bind-build/{target}
POST /api/product-releases/{id}/acknowledge-drift
POST /api/product-releases/{id}/repackage
POST /api/product-releases/{id}/publish
POST /api/product-releases/{id}/cancel
PATCH /api/product-releases/{id}/notes
POST /api/product-releases/{id}/repackage-notes
```

List returns an array; create returns `201`; Repackage returns `202`; other mutations return the updated ProductRelease (`200`). Use revisions from each response or a fresh GET, never increment a client-side guess. Create:

```json
{"productId":"lsap","version":"1.0.0","targetChannel":"stable","targetPlatforms":["linux","windows"]}
```

Version must match `^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$` and cannot be `latest` (case-insensitive). Targets must be configured on the product. One open/final-approval release per product/version/channel is allowed. Optional `cloneFromReleaseId` copies same-product/same-version notes for channel promotion but resets both confirmations.

Product notes PUT is a flat body, not a `productNotes` wrapper:

```json
{"expectedProductNotesRevision":0,"releaseTitle":"LSAP 1.0.0","releaseNotesMarkdown":"## Changes\nRegression-qualified release.","changeItems":[{"type":"fix","text":"Corrected location refresh."}],"upgradeNotice":"Back up configuration before upgrade.","audience":"Operations","confirmed":true}
```

Engineering notes PUT is also flat:

```json
{"expectedEngineeringNotesRevision":0,"noMigrationRequired":true,"noBreakingChanges":true,"rollbackGuide":"Use channel rollback to the previous verified package.","minDependencies":"Docker Compose v2","baselineComponentCommits":{},"confirmed":true}
```

Instead of `noMigrationRequired=true`, provide `migrationGuide`; instead of `noBreakingChanges=true`, provide nonempty `breakingChanges[]`. The respective flag and content are mutually exclusive when confirmed. Baseline values use `commit:<sha>`, `digest:sha256:<digest>`, `sha256:<sha>` or `version:<version>` fingerprints. `docsStatus` is `drafting` with neither block confirmed, `pending_review` with one, and `approved` with both. Any prepublication notes/binding change invalidates old packages and returns final approval to `open`.

Action bodies (replace revision with the current response's `revision`):

| Method and suffix | Body |
| --- | --- |
| `POST /bind-build` | `{"expectedRevision":3,"buildId":"qa-linux-build-id"}` |
| `DELETE /bind-build/linux` | `{"expectedRevision":4}` |
| `POST /acknowledge-drift` | `{"expectedRevision":5,"target":"linux","comment":"Reviewed compatibility; migration is unchanged."}` |
| `POST /repackage` | `{"expectedRevision":6}` |
| `POST /repackage` (partial retry) | `{"expectedRevision":7,"targets":["windows"]}` |
| `POST /publish` | `{"expectedRevision":8,"comment":"All targets and documents reviewed."}` |
| `POST /cancel` | `{"expectedRevision":8}` |
| `POST /repackage-notes` | `{"expectedRevision":10}` |

Bind requires an `open` release and a succeeded QA-eligible candidate with matching product, version, target and channel. `artifactsStatus` is `unbound`, `partially_bound`, or `ready`. Each `boundBuilds[]` contains `target`, `sourceQaBuildId`, `sourceQaSha256`, `buildLockHash`, binder/time, `driftStatus`, `driftDiffs[]`, optional acknowledgement identity/comment/time, `repackageStatus`, and final output fields (`repackagedBuildId`, `finalUploadId`, `finalChecksumUploadId`, `finalArtifactUri`, `finalSha256`, `finalSize`, `displayFileName`, `smokeVerifiedAt`, `repackageError`). Unacknowledged drift blocks Repackage; target is optional when acknowledging all detected drift.

Repackage requires `docsStatus=approved`, `artifactsStatus=ready`, and no unacknowledged drift. Omitted `targets` selects unfinished targets; explicit targets may select only failed/not-started targets. It creates `kind=release_repackage` Builds with `parentBuildId`/`productReleaseId`, a copied source BuildLock and immutable document snapshot. It never resolves a new component version. Runner and Conductor verify `buildLockHash`, `releaseDocsSha256`, verified final/checksum bytes and `smokeVerified=true`. Repackage states are `not_started|running|succeeded|failed`; failed targets remain retryable without replacing successful outputs.

Once all targets succeed, beta/rc can publish from `open`; stable enters `pending_final_approval`. Stable publication requires admin distinct from the creator and every source QA verifier when auth is enabled (`RELEASE_APPROVAL_SOD_VIOLATION` otherwise). Publication atomically updates all target pointers, history, holds, approval and audit; stable final/checksum uploads become permanent. The source QA Build stays `succeeded`. `releaseStatus` is `open|pending_final_approval|published|canceled`; published releases cannot be canceled.

Published online-only notes patch requires a 2..500-character reason and correct `expectedRevision`:

```json
{"expectedRevision":9,"reason":"Clarify upgrade instructions","productNotes":{"releaseTitle":"LSAP 1.0.0","releaseNotesMarkdown":"## Changes\nRegression-qualified release. Back up configuration first.","confirmed":true}}
```

This appends `notesRevisions[]` without changing packaged bytes or the active pointer's snapshotted docs. To distribute corrected package docs, confirm the latest blocks and call `/repackage-notes`; it retains the original source QA Builds and BuildLock hashes. Beta/rc refresh pointers after successful smoke verification; stable requires final approval again. Old bytes remain in history.

### Channel management and distribution

```http
GET  /api/products/{id}/channels?channel=stable
PUT  /api/products/{id}/channel-policies
POST /api/products/{productId}/channels/{target}/{channel}/rollback
GET  /api/releases/{productId}/{target}/{channel}/latest
GET  /api/releases/{productId}/{target}/{channel}/download
```

Management GET returns `{pointers, policies}` including internal lineage/history; it requires a platform human identity. A policy PUT replaces the product's policy set:

```json
{"policies":[{"channel":"beta","accessMode":"platform"},{"channel":"rc","accessMode":"token","tokenSecretRef":"secret:release/lsap-rc"},{"channel":"stable","accessMode":"public"}]}
```

Policies apply per product/channel with optional `target` override; default is `platform`. Platform requires a human platform identity; token accepts a human platform identity or the matching read-only token in `X-Release-Token` or Bearer. Token values are resolved from SecretRef and compared in constant time, never persisted in plaintext. Such tokens authorize only that channel's latest/download, never management APIs. Public permits anonymous latest/download. The management policy response may contain SecretRef identifiers, never values.

`latest` returns only `productId`, `target`, `channel`, `version`, `fileName`, `sha256`, `size`, `releaseDocsSha256`, `updatedAt` and approved document fields (`releaseTitle`, `releaseNotesMarkdown`, `migrationGuide`, `noMigrationRequired`, `breakingChanges`, `noBreakingChanges`, `rollbackGuide`, `upgradeNotice`). It exposes no BuildLock, source URL, storage locator, internal GitLab URL or SecretRef. Download serves the pinned final package and returns `X-Artifact-Sha256`; clients must hash the downloaded bytes. A missing pointer returns `CHANNEL_POINTER_NOT_FOUND`; expired bytes fail instead of falling back to a default provider.

Rollback is admin-only and accepts `{"targetBuildId":"historical-final-build-id","reason":"Restore previous verified package"}`. The Build must be in that pointer's `history[]` and its uploads must still be available. Rollback changes only the selected pointer and appends audited history; it never overwrites artifacts or rewrites original Builds.

## Multi OCI registry management

```http
GET/POST /api/oci-registries
GET/PUT/DELETE /api/oci-registries/{id}
POST /api/oci-registries/{id}/test
GET /api/oci-registries/{id}/tags?repository=lsap/engine&last=v1.0.0
```

All human roles may read/list tags; admin alone may create/update/delete/test. Create (`201`) and full replacement PUT (`200`) use:

```json
{"id":"harbor-main","name":"Production Harbor","driver":"harbor","endpoint":"https://registry.example.com","insecure":false,"authMode":"basic","username":"robot$vela","secretRef":"secret:oci/harbor","allowedRepositories":["lsap/*"],"allowedTokenRealmOrigins":[],"enabled":true}
```

Drivers: `harbor|zot|registry-v2|nexus|gitlab`; auth modes: `anonymous|basic|bearer-robot`. Authenticated modes require username and governed SecretRef; anonymous rejects credentials. Endpoint must be HTTPS; explicit insecure HTTP is loopback-test-only, not a TLS bypass. Cross-origin bearer realms require an exact administrator-approved HTTPS origin in `allowedTokenRealmOrigins`; challenges do not grant trust. PUT may include the last `updatedAt` for optimistic concurrency. DELETE returns `204`; deleting a provider does not migrate historical locks or give them a replacement source. Test returns `{status:"ready", checkedAt}`; tags returns `{repository, tags, next?}` with `last` as the continuation cursor. No credential values are returned.

Generic component source:

```json
{"kind":"oci-image","providerId":"harbor-main","imageRepository":"lsap/engine","tag":"1.0.0","platform":"linux/amd64","deliveryMode":"reference"}
```

Use `tag` or immutable `digest`, and `deliveryMode=reference|tarball`. Resolution locks digest, media type and manifest size in SourceIdentity; repository must satisfy the provider allowlist. Existing `gitlab-container-image` and its `online|offline` delivery modes remain readable/usable; they are not renamed or migrated.

## Managed GitLab project hub

```http
GET/POST /api/gitlab-projects
GET/PUT/DELETE /api/gitlab-projects/{id}
GET /api/gitlab-projects/{id}/refs
GET/POST /api/gitlab-projects/{id}/pipelines
POST /api/gitlab-projects/{id}/pipelines/{pipelineId}/cancel
POST /api/gitlab-projects/{id}/pipelines/{pipelineId}/retry
GET /api/gitlab-projects/{id}/pipelines/{pipelineId}/jobs
GET /api/gitlab-projects/{id}/jobs/{jobId}/log-tail?lines=200
```

All human roles may observe. Admin alone manages projects; QA/operator/admin may trigger/cancel/retry. Create (`201`) and replacement PUT (`200`) use:

```json
{"providerId":"corp-gitlab","projectId":42,"name":"Location engine","stack":"go","componentId":"engine","allowedTriggerRefs":["main","release/*","v*"],"defaultVariables":{},"notificationRouteIds":[],"notifyOn":["success","failed"],"webhookManaged":false,"enabled":true}
```

The server generates `id`, resolves canonical `projectPath`, and sets `updatedAt`. Provider/project identity cannot change on PUT; stack is `go|node|python|java|mixed`. Notification route IDs must exist. Webhook management uses the governed provider's webhook permissions. Trigger body is `{"ref":"main","variables":{}}` and returns `202` PipelineRun. Ref and all variable keys must match both project allowlists and controlled automation rules; defaults do not bypass policy. Cancel/retry also recheck that pipeline's project and allowed ref.

List pipelines returns persisted PipelineRun records with `managedProjectId`, `providerId`, `projectId`, `pipelineId`, `projectPath`, `ref`, `commitSha`, `status`, `webUrl`, `source`, `triggeredBy`, `jobsSummary`, `failedJobs`, `notifiedTerminalStatus`, `createdAt`, `updatedAt`, `observedAt`. Webhook and durable polling compensate each other; terminal notifications are idempotently claimed. Refs returns `{branches:[{name,commitSha}], tags:[{name,commitSha}]}`; log-tail returns `{jobId,pipelineId,lines,tail,truncated}`. A manually successful pipeline does not confer verified component or release eligibility; use component-build-requests for controlled output recovery.

## Runner E2E Evidence

```http
GET /api/builds/{id}/runner-e2e-evidence
Authorization: Bearer <operator-or-admin-token>
```

This operator/admin-only endpoint is a narrow, non-secret projection for production Runner live gates. It returns the build ID, auth-enabled status, attempt, target, Runner ID, Nomad job ID, dispatch timestamp, verified final/checksum upload relations, final SHA-256, and verification timestamp. It deliberately excludes runner credentials, execution JTI/expiry, logs, scheduler logs, and artifact URLs. The live gate cross-checks these fields against immutable Nomad Job metadata and the real `builder/package` allocation state.

## Error Handling

API errors use the structured contract described in [error-handling.md](error-handling.md). New clients should read `error.code`, `error.message`, `error.severity`, and `error.details`; `errors` remains as a compatibility list for validation details.

## Reproducibility Report

```http
GET /api/builds/{id}/reproducibility-report
```

Returns a release evidence document generated from the build record, Build Lock, release gate checks, component locks, final artifact metadata, runner identity, and lifecycle timestamps. The report is read-only and does not change build state.

Key fields:

- `reproducible`: mirrors the current release gate readiness.
- `releaseCheck`: the same gate result returned by `/api/builds/{id}/release-check`.
- `buildLock`: the immutable build configuration and resolved component set.
- `sourceArtifacts`: component id, type, version, source kind, resolved URI, sha256 when available, and required flag.
- `outputArtifact`: final URI/download URL, upload SHA-256, size, retention/policy, verificationStatus and optional fixed `location: {providerId, backend, objectKey, versionId?}`.
- `runner`: runner id and Nomad job id.
- `lifecycle`: created, approved, updated and any historical validated/published timestamps; new publication belongs to ProductRelease.
- Optional `releaseLineage`: atomically captured `kind`, `parentBuildId`, `productReleaseId`, `buildLockHash`, `releaseDocsSha256`, `smokeVerified`, `qaQualification`, full `releases[]`, full `channelPointers[]` (including history), `builds[]` (Build identity, status, exact BuildLock/hash, docs hash, smoke, QA, final/checksum IDs, SHA-256 and verification time), and full `uploads[]` including fixed locations and retention holds. It is internal evidence, not a new publication authority or the public latest payload.

```http
GET /api/builds/{id}/release-evidence/archive
```

Exports the reproducibility report as a release evidence archive. All human platform roles may export when auth is enabled. The canonical digest and optional configured HMAC signature cover the report, including releaseLineage; historical records remain unchanged. The response includes:

- `schemaVersion`: currently `packaging.release.evidence/v1`.
- `report`: the same reproducibility report returned by `/api/builds/{id}/reproducibility-report`.
- `digestAlgorithm` and `digest`: SHA-256 of the canonical evidence payload.
- `signatureAlgorithm`, `signatureKeyId`, and `signature`: present when `AUDIT_ARCHIVE_HMAC_KEY` is configured; the same key settings are used for audit archives and release evidence archives.
- `archiveUri`, `archiveStoredAt`, `archiveRetentionMode`, `archiveRetainUntil`, and `archiveLegalHold`: storage and object-lock evidence when an artifact store is configured.

The archive is persisted under `release-evidence/sha256/<digest>.json`. Local storage returns `local-release-evidence://sha256/<digest>.json`; S3-compatible storage returns `s3://<bucket>/release-evidence/sha256/<digest>.json`. Historical `minio://` records remain readable. Exporting an archive writes a `release.evidence.archive.export` audit event.

## Audit Events

```http
GET /api/audit-events
GET /api/audit-events/archive
```

Returns independent audit events ordered by newest first. All human platform roles may read when auth is enabled; runner cannot.

Query filters:

- `buildId`
- `productId`
- `uploadId`
- `resourceType`
- `resourceId`
- `action`
- `limit`, default `100`, maximum `200`

Current audited actions:

- `manifest.update`
- `manifest.restore`
- `overlay.update`
- `build.create`
- `build.approve`
- `build.reject`
- `build.validate_preview`
- `build.publish`
- `build.retry`
- `build.cancel`
- `secret.resolve`
- `upload.create`
- `upload.download`
- `audit.archive.export`
- `release.evidence.archive.export`

Each event includes `actorId`, `actorRole`, `resourceType`, `resourceId`, `requestId`, `correlationId`, action-specific ids such as `buildId` or `uploadId`, and optional metadata.

`GET /api/audit-events/archive` accepts the same filters and returns a portable archive:

- `schemaVersion`: currently `packaging.audit.archive/v1`.
- `generatedAt`: archive creation time.
- `archiveUri`: persisted archive location when the API has an artifact store.
- `archiveStoredAt`: time the archive payload was persisted.
- `eventCount`: exported event count.
- `filter`: effective filter.
- `events`: exported audit events.
- `digestAlgorithm`: currently `sha256`.
- `digest`: SHA-256 of the canonical archive payload.
- `signatureAlgorithm` and `signature`: present when `AUDIT_ARCHIVE_HMAC_KEY` is configured; signature is `hmac-sha256` over the same canonical payload.
- `signatureKeyId`: optional non-secret HMAC key identifier from `AUDIT_ARCHIVE_HMAC_KEY_ID`, used to prove which rotated signing key was active.
- `archiveRetentionMode`, `archiveRetainUntil`, and `archiveLegalHold`: present when the RustFS artifact store applies object-lock retention or legal hold to the archived object.

Exporting an archive records a separate `audit.archive.export` event. The export event is not included in the archive being generated because it is written after the archive payload is computed.

When artifact storage is configured, archive payloads are persisted under `audit-archives/sha256/<digest>.json`. Local storage returns `local-audit-archive://sha256/<digest>.json`; S3-compatible storage returns `s3://<bucket>/audit-archives/sha256/<digest>.json`. WORM retention requires a bucket created with Object Lock enabled; otherwise the S3 API rejects object-lock headers.

## Notifications

```http
GET /api/notifications
POST /api/notifications/{id}/read
POST /api/notifications/read-all
```

Returns durable platform notifications ordered by newest first. All human platform roles may read when auth is enabled; runner cannot.

Read notifications are pruned by the lifecycle monitor after `NOTIFICATION_RETENTION_DAYS` days, default `90`. Unread notifications are not pruned automatically.

Query filters:

- `read`: `unread`, `read`, `false`, or `true`
- `type`
- `severity`
- `buildId`
- `productId`
- `uploadId`
- `resourceType`
- `resourceId`
- `runnerId`
- `limit`, default `100`, maximum `200`

Current generated notification types:

- `build.scheduler_failed`
- `build.preview_ready`
- `build.failed`
- `product_release.pending_final_approval`
- `product_release.published`
- `product_release.notification_delivery_failed`
- `runner.offline` with metadata `timeout` and `lastHeartbeatAt`
- `storage.unavailable` with metadata `operation=upload|download|audit_archive`

Notification payload:

```json
{
  "id": "ntf_xxx",
  "createdAt": "2026-06-24T00:00:00Z",
  "readAt": "2026-06-24T00:05:00Z",
  "type": "build.preview_ready",
  "severity": "info",
  "title": "Preview 已生成",
  "message": "lsap / linux / qa / 1.0.0：Runner 已生成 Preview 制品，等待人工验证。",
  "resourceType": "build",
  "resourceId": "build-id",
  "productId": "lsap",
  "buildId": "build-id",
  "actionUrl": "/builds/build-id",
  "metadata": {
    "target": "linux",
    "profile": "qa",
    "version": "1.0.0",
    "status": "succeeded"
  }
}
```


## Automation Workflow and Notification Delivery

```http
GET /api/automation-workflow
PUT /api/automation-workflow
GET /api/builds/{id}/automation-runs
POST /api/builds/{id}/automation-runs/{nodeId}/execute
GET /api/notification-deliveries?buildId={id}
POST /api/notification-deliveries/{id}/retry
GET /api/settings/notification-routing
PUT /api/settings/notification-routing
POST /api/settings/notification-routing/{id}/test
```

Automation workflow definitions use a restricted node allowlist and a directed acyclic graph. Builds snapshot the workflow version and definition at creation time; the snapshot, node runs, and related notification deliveries are included in Release Evidence. Notification route endpoints and signing values must be Secret References.

`POST /api/builds/{id}/automation-runs/{nodeId}/execute` is limited to governed notification nodes and GitLab pipeline trigger nodes whose upstream workflow dependencies have succeeded. Eligible failed non-release notification deliveries can be retried through the delivery retry endpoint; release delivery snapshots are excluded.

Release publication/final-approval notifications and matched route snapshots are persisted with the release transaction. External delivery is at-most-once per claimed attempt, not exactly-once delivery: an abandoned `sending` claim or ambiguous transport result becomes `delivery_unknown`, stays visible through `/api/notification-deliveries`, and is never replayed. Public delivery statuses include `queued`, `sending`, `sent`, `failed`, `delivery_unknown`; the internal outbox has no public management endpoint. Release delivery IDs use `release_ntd_`; the generic retry endpoint rejects them with `NOTIFICATION_DELIVERY_NOT_RETRYABLE`, including failed and delivery_unknown records. Do not treat an unknown result as sent or create an automatic resend.

## Uploads

```http
POST /api/uploads
GET /api/uploads
GET /api/uploads/{id}/download
```

`POST /api/uploads` accepts multipart field `file` and returns an upload record:

Optional multipart fields:

- `downloadPolicy`: `platform`, `restricted`, or `public`. With auth disabled local/dev behavior is unchanged. With auth enabled public remains anonymous, platform accepts human platform roles, restricted retains operator/admin. Channel download uses its separately configured ChannelAccessPolicy.
- `retentionDays`: number of days to keep the artifact downloadable. `0` means permanent retention.
- `metadata.{key}`: arbitrary string metadata, for example `metadata.productId=lsap` or `metadata.purpose=license`.

```json
{
  "id": "upload-id",
  "fileName": "license.lic",
  "uri": "local-upload://upload-id/license.lic",
  "downloadUrl": "http://127.0.0.1:8080/api/uploads/upload-id/download",
  "sha256": "...",
  "size": 2048,
  "contentType": "application/octet-stream",
  "downloadPolicy": "restricted",
  "retentionDays": 7,
  "expiresAt": "2026-06-10T00:00:00Z",
  "retentionStatus": "active",
  "requestId": "req_upload_create",
  "correlationId": "corr_build_flow",
  "metadata": {
    "productId": "lsap",
    "purpose": "license"
  },
  "createdAt": "2026-06-03T00:00:00Z"
}
```

`GET /api/uploads` recalculates `retentionStatus` at read time. Upload records keep the `requestId` and `correlationId` from the upload creation request. `GET /api/uploads/{id}/download` records the download request context in the `upload.download` audit event and returns `410 Gone` with `ARTIFACT_EXPIRED` when the artifact is past `expiresAt`, `401 AUTH_REQUIRED` when a protected download has no valid bearer token, or `403 AUTH_FORBIDDEN` when the token role is insufficient.

## Runner

Runner observability:

```http
GET /api/runners
```

Response is derived from build ownership and job logs:

```json
[
  {
    "runnerId": "linux-builder-01",
    "target": "linux",
    "status": "busy",
    "currentBuildId": "build-id",
    "currentBuildState": "running",
    "lastHeartbeatAt": "2026-06-03T00:00:00Z",
    "lastClaimAt": "2026-06-03T00:00:00Z",
    "lastLogAt": "2026-06-03T00:00:00Z",
    "runningBuilds": 1,
    "completedBuilds": 3,
    "failedBuilds": 1,
    "recentMessages": []
  }
]
```

Runner status values:

```text
busy      running build and heartbeat/log is fresh
online    no running build but heartbeat/log is fresh
idle      no heartbeat/log but no active build
stale     running build without a fresh heartbeat/log
offline   no active build and heartbeat/log is stale
unknown   running build without any runner log
```

Runner claims queued tasks:

```http
POST /api/runner/tasks/claim
```

```json
{
  "runnerId": "linux-builder-01",
  "target": "linux"
}
```

Runner writes logs:

```http
POST /api/builds/{id}/logs
```

```json
{
  "source": "linux-builder-01",
  "message": "downloading artifacts"
}
```

Runner completes task:

```http
POST /api/runner/tasks/{id}/complete
POST /api/runner/heartbeat
```

Runner downloads a GitLab-backed component through the build-scoped Conductor proxy:

```http
GET /api/runner/tasks/{id}/components/{componentId}/download
Authorization: Bearer <runner-token>
X-Runner-Execution: <build capability>
```

Conductor accepts only a component present in that Build Lock with a provider identity and SHA-256, downloads it with the server-side provider credential, rechecks the digest, then returns the file. The GitLab token is not placed in Nomad `Task.Env`, BuildLock, Runner logs, or this response.

```json
{
  "status": "succeeded",
  "artifactUri": "s3://packaging-artifacts/products/lsap/qa/latest/linux/build-id",
  "downloadUrl": "https://artifact.example.com/lsap/latest/linux.tar.gz"
}
```

Failure:

```json
{
  "status": "failed",
  "error": "docker load failed"
}
```
