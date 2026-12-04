# Vela 后续开发需求规格书（详细版 · 给 AI 与研发执行）

> **文档角色**：AI 与研发实现的唯一详细行为契约（SSOT）  
> **配套精简版**：[release-and-gitlab-hub.human.md](file:///C:/Users/Administrator/gearlic/vela/docs/requirements/release-and-gitlab-hub.human.md)  
> **已落地前置基线**：
> - `99bc0fb`：TS 规范、`verify_levels_cli.py`（L0–L3）
> - `0f56c2d`：Slice 1 [release.go](file:///C:/Users/Administrator/gearlic/vela/conductor/internal/domain/release.go)、[product_releases.go](file:///C:/Users/Administrator/gearlic/vela/conductor/internal/store/product_releases.go)、[001_init.sql](file:///C:/Users/Administrator/gearlic/vela/infra/postgres/001_init.sql)
> - `ccdd3b9` & `ac3993b`：`runner/` 与 `studio/` 100% 严格 TypeScript（`allowJs: false`、`allowedLegacyFiles: []`）
> **制品存储进度（2026-12-04）**：独立 Astrum / S3 输入、清单回收与核验目录、最终包输出及组件控制台已实现；历史文件和记录不迁移、不改写、不删除。L0、L1、L2 已执行通过，真实存储四组合及 PostgreSQL 验证通过；GitLab 执行事实仍为 HTTP fixture，完整 L3 未通过。具体范围与命令见第 6 节。

---

## 0. 执行红线与工程纪律（硬约束）

1. **先改文档再改代码**：任何契约、状态、字段或权限调整，必须先更新本文件与精简版，再改动源码，否则严禁提交。
2. **禁止范围外改动**：严禁顺手格式化、重命名、重构无关模块；严禁私自新增第三方依赖；严禁删除或弱化既有安全/校验逻辑。
3. **语言与类型约束**：
   - `conductor/`：Go 1.27+，`go vet ./...` + `go test ./...` + 核心包 `-race`。
   - `studio/` & `runner/`：严格 TypeScript（`.ts/.tsx`），禁止新增 `.js/.jsx/.mjs`，禁止无正当理由的 `any` / `@ts-ignore`。
   - `scripts/`：自动化脚本一律 Python 3，不新增通用 PowerShell 脚本。
4. **错误契约约束**（遵循 [error-handling.md](file:///C:/Users/Administrator/gearlic/vela/docs/error-handling.md)）：
   - 所有业务错误由 `domain/store/service` 构造 `apperr.AppError`，API 层统一映射 HTTP status 与稳定 `error.code` / `messageKey` / `userActionKey`；前端只能依赖 `error.code` 与 `details[].code`，禁止匹配自然语言。
5. **2 次止损红线**：修 Bug 必须先定位根因；同一问题连续尝试 2 次仍未解决立即停手，输出排查证据、根因判断与回滚建议。
6. **范围边界（Out of Scope）**：
   - **研发内环 Super-Agent**（MR 级薄 Router、钉钉 Stream 群聊交互、隔离修复 Worker）已明确延后至后续独立阶段，本规格书及当前迭代严禁将其逻辑塞入 Vela 控制面；
   - **测试机 SSH 推送/部署**明确不做，Vela 只提供受控产物下载与 SHA-256 校验。

---

## 1. 完整 RBAC 权限矩阵与认证配置

### 1.1 角色集合（5 用户角色 + 1 系统角色）

| 角色常量 | 角色值 | 说明 | 静态令牌配置（AuthConfig） | OIDC 角色映射字段 |
|---|---|---|---|---|
| `roleAdmin` | `admin` | 平台管理员、终审与回滚 | `AdminToken` | `OIDCAdminRole`（默认 `admin`） |
| `roleOperator` | `operator` | 研发/运维（写 `engineeringNotes`、确认漂移、改配置、触发构建） | `OperatorToken` | `OIDCOperatorRole`（默认 `operator`） |
| `roleQA` | `qa` | 测试工程师（候选构建、QA 验收、建发布单、绑包、发 `beta/rc`、单组件下载） | `QAToken`（新增） | `OIDCQARole`（默认 `qa`，新增） |
| `roleProduct` | `product` | 产品经理（仅写/确认 `productNotes`） | `ProductToken`（新增） | `OIDCProductRole`（默认 `product`，新增） |
| `roleViewer` | `viewer` | 只读观测与平台内下载 | `ViewerToken` | `OIDCViewerRole`（默认 `viewer`） |
| `roleRunner` | `runner` | Runner 专用系统身份 | `RunnerToken` | 不参与 OIDC |

**OIDC 角色映射优先级**（多角色命中时取最高权限，向下兼容）：`admin > operator > qa > product > viewer`。

### 1.2 动作级权限矩阵

| 功能域 | API / 动作 | `admin` | `operator` | `qa` | `product` | `viewer` | `runner` | 额外约束 |
|---|---|---|---|---|---|---|---|---|
| **通用只读** | 查看产品/构建/发布单/通道/审计/Runner/通知 | ✅ | ✅ | ✅ | ✅ | ✅ | ❌ | 未开启认证时默认 `system(admin)` |
| **产品配置** | 编辑/恢复 Manifest、编辑 Overlay | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ | — |
| **制品上传** | `POST /api/uploads` | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | QA 需支持手工上传组件覆盖 |
| **候选构建** | 创建/重试/取消候选 Build | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | `kind` 仅允许 `candidate`；`release_repackage` 仅由发布单内部创建 |
| **候选审批** | `POST /api/builds/{id}/approve\|reject` | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | 仅当产品 `candidateApprovalRequired=true` 时才停在 `pending_approval` |
| **QA 验收** | `PUT /api/builds/{id}/qa-qualification` | ✅ | ❌ | ✅ | ❌ | ❌ | ❌ | 仅允许对 `kind=candidate` 且 `status=succeeded` 的 Build 执行 |
| **发布单创建/克隆** | `POST /api/product-releases` | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | 支持 `cloneFromReleaseId` |
| **产品说明编辑** | `PUT /api/product-releases/{id}/product-notes` | ✅ | ❌ | ❌ | ✅ | ❌ | ❌ | 校验 `expectedProductNotesRevision` |
| **研发说明编辑** | `PUT /api/product-releases/{id}/engineering-notes` | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ | 校验 `expectedEngineeringNotesRevision` |
| **绑定/解绑 QA Build** | `POST /api/product-releases/{id}/bind-build`<br>`DELETE /api/product-releases/{id}/bind-build/{target}` | ✅ | ❌ | ✅ | ❌ | ❌ | ❌ | 仅允许在 `releaseStatus=open` 执行 |
| **确认组件漂移** | `POST /api/product-releases/{id}/acknowledge-drift` | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ | 仅当存在 `drift_detected` 时可用 |
| **触发/局部重试 Repackage** | `POST /api/product-releases/{id}/repackage` | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | 支持可选 `targets[]` 局部重试失败 target |
| **发布 `beta` / `rc`** | `POST /api/product-releases/{id}/publish` | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | 需全轨就绪 + 冒烟通过 |
| **发布 `stable`（终审）** | `POST /api/product-releases/{id}/publish` | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | **SoD（authEnabled=true）**：`actorId != createdBy` 且 `actorId != 任一绑定源 QA Build 的 verifiedBy` |
| **取消发布单** | `POST /api/product-releases/{id}/cancel` | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | 仅 `open` / `pending_final_approval` 可取消；`published` 禁止取消 |
| **发布后仅修在线文案** | `PATCH /api/product-releases/{id}/notes` | ✅ | ✅(仅研发块) | ❌ | ✅(仅产品块) | ❌ | ❌ | 仅 `published` 可调用；强制必填 `reason`；追加 `notesRevisions[]` |
| **发布后文档修订重封包** | `POST /api/product-releases/{id}/repackage-notes` | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | 仅 `published` 可调用；复用原 `sourceQaBuildId` 的 `BuildLock`；`stable` 需再过终审切指针 |
| **通道回滚** | `POST /api/products/{productId}/channels/{target}/{channel}/rollback` | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | 强制必填 `reason` 与 `targetBuildId`（必须在 `history[]` 中） |
| **通道访问策略配置** | `PUT /api/products/{productId}/channel-policies` | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | 控制 `platform / token / public` |
| **对外通道查询/下载** | `GET /api/releases/{productId}/{target}/{channel}/latest`<br>`GET /api/releases/{productId}/{target}/{channel}/download` | 按通道策略 | 按通道策略 | 按通道策略 | 按通道策略 | 按通道策略 | ❌ | 详见 1.3 节 |
| **GitLab 项目纳管** | `POST/PUT/DELETE /api/gitlab-projects` | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | 含 Webhook 托管与通知路由绑定 |
| **GitLab 流水线观测/日志** | `GET /api/gitlab-projects/{id}/pipelines\|jobs\|log-tail` | ✅ | ✅ | ✅ | ✅ | ✅ | ❌ | — |
| **GitLab 流水线触发/取消/重试** | `POST /api/gitlab-projects/{id}/pipelines\|cancel\|retry` | ✅ | ✅ | ✅ | ❌ | ❌ | ❌ | 必须命中项目 `allowedTriggerRefs[]` 白名单 |
| **组件构建与产出回收** | `POST /api/component-build-requests`<br>`GET /api/component-build-requests`<br>`GET /api/component-build-requests/{id}`<br>`POST /api/component-build-requests/{id}/cancel` | ✅ | ✅ | ✅ | ❌ | ✅（仅查询） | ❌ | 创建请求先持久化，项目/ref/变量必须命中受控规则；只有后台协调器可以核验并收录产出，不开放 CI 登记令牌或登记回调 |
| **提交不明协调** | `POST /api/component-build-requests/{id}/bind-pipeline`<br>`POST /api/component-build-requests/{id}/fail` | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | 仅允许协调 `submission_unknown`，绑定须核对请求关联、项目和精确 commit，失败结案必填原因，均记录审计 |
| **单组件产物浏览/下载** | `GET /api/component-versions`<br>`GET /api/component-versions/{id}/download`<br>`GET /api/component-storage/objects`<br>`GET /api/component-storage/download` | ✅ | ✅ | ✅ | ❌ | ✅（仅浏览） | ❌ | 新产物从 Astrum / S3 已核验目录读取；下载返回 `X-Artifact-Sha256`；原始浏览结果不赋予可交付资格；历史接口权限不变 |
| **文件制品存储配置** | `GET/PUT /api/settings/component-storage`<br>`POST /api/settings/component-storage/test`<br>`GET/PUT /api/settings/artifact-storage`<br>`POST /api/settings/artifact-storage/test` | ✅（全部） | ✅（只读） | ✅（只读） | ❌ | ✅（只读） | ❌ | 输入与输出独立配置，管理员修改；设置只保存 SecretRef，不回显凭据；测试输入时禁止写对象，测试输出也不得创建/修改生产仓库策略 |
| **多 OCI Registry 管理** | `GET /api/oci-registries`<br>`POST/PUT/DELETE /api/oci-registries`<br>`POST /api/oci-registries/{id}/test` | ✅(全部) | ✅(只读) | ✅(只读) | ✅(只读) | ✅(只读) | ❌ | 支持 `harbor / zot / registry-v2 / nexus / gitlab` 多实例；凭据仅存 `secretRef` |

### 1.3 通道分发访问策略（`ChannelAccessPolicy`）

在产品配置或独立通道策略表中，按 `(productId, channel)`（可选覆盖到 `target`）配置访问模式，**默认为 `platform`**：

| `accessMode` | 鉴权规则 | 适用场景 | 安全约束 |
|---|---|---|---|
| `platform`（默认） | 需有效用户认证（`viewer` 及以上角色） | 内网人员下载 `beta` / `rc` / `stable` | 与现有 `downloadPolicy=platform` 对齐 |
| `token` | 允许携带只读分发令牌（Header `X-Release-Token: <token>` 或 `Authorization: Bearer <token>`），后端通过 `SecretBackend` 解析配置的 `tokenSecretRef` 并用 `subtle.ConstantTimeCompare` 比对 | 客户现场自动更新脚本、测试服务器 `curl` 拉取 | 禁止明文存库，必须引用 `secretRef`；该令牌仅限访问对应 `(productId, channel)` 的 `latest` 与 `download`，绝不能访问任何管理端点 |
| `public` | 允许匿名 `GET` 访问 `latest` 与 `download` | 内网全员免登下载站 | 仅返回最新生效指针的公开元数据（版本号、文件名、SHA-256、发布说明），绝不暴露内部 `BuildLock`、内网 GitLab 地址或 SecretRef |

---

## 2. 完整状态机与合法/非法转移表

### 2.1 候选 Build 创建与审批（废弃旧 `validate-preview` / `publish`）

- `Product` Manifest 新增字段：`candidateApprovalRequired?: boolean`（Go `CandidateApprovalRequired bool`，默认 `false`）。
- 创建 `kind=candidate` Build 时：
  - 若 `product.CandidateApprovalRequired == false`（默认）：Build 创建并生成 `BuildLock` 后，**直接进入 `queued` 并立即提交调度器**（记录审计 `build.create` + `build.auto_queued`）。
  - 若 `product.CandidateApprovalRequired == true`：沿用原状态 `pending_approval`，经 `approve` 后入队。
- **旧接口清理范围（Step 2.3 执行）**：
  - 移除路由 `POST /api/builds/{id}/validate-preview`、`POST /api/builds/{id}/publish` 及其关联的 `preview_validated` / `published` 旧状态流转逻辑；
  - `Build.Status` 收敛为：`pending_approval` | `queued` | `running` | `succeeded` | `failed` | `rejected` | `canceled`；
  - 保留 `GET /api/builds/{id}/release-check`，但其语义升级为评估该候选 Build 是否满足 **QA 资格与通道发布门禁**（支持 `?channel=beta|rc|stable` 参数）。

### 2.2 候选 Build QA 资格状态机（`Build.QAQualification.Status`）

| 当前状态 | 目标状态 | 前置条件 | 副作用 | 冲突错误码 |
|---|---|---|---|---|
| `unverified` | `release_eligible` | `build.Kind == "candidate"`；`build.Status == "succeeded"`；制品存在且未过期；至少 1 个合法 `eligibleChannels[]`（`beta`/`rc`/`stable`）；对 `stable` 通道校验 Build 版本非 `latest`、组件 URI 无通配符、GitLab 组件具备完整 `SourceIdentity` + `SHA256`（Job Artifact 不可直发 `stable`） | 原子对 `artifactUploadId` & `checksumUploadId` 施加 `RetentionHold`（`HeldByBuildIDs`），记录审计 `build.qa_qualify` | `BUILD_STATE_CONFLICT` (409) / `BUILD_RELEASE_GATE_BLOCKED` (422) |
| `unverified` | `rejected` | `build.Kind == "candidate"`；`build.Status == "succeeded"`；`summary` 非空 | 记录审计 `build.qa_reject` | `BUILD_STATE_CONFLICT` (409) / `VALIDATION_REQUIRED_FIELD` (400) |
| `release_eligible` | `rejected` | **未被任何未终结或已发布 `ProductRelease` 的 `boundBuilds[]` 引用**（若已引用须先解绑或取消未终结单据；已发布单据引用则禁止撤销）；`summary` 非空 | 释放该 Build 自身 `HeldByBuildIDs` Hold（若无其他 Release 引用则恢复正常过期计算）；记录审计 `build.qa_revoke` | `BUILD_IN_USE_BY_RELEASE` (409) |
| `release_eligible` | `release_eligible` | 允许更新 `eligibleChannels[]` / `summary` / `testReportUrl` / `knownIssues`（如从 `["beta"]` 扩充到 `["beta","rc","stable"]` 时重新执行 `stable` 门禁校验） | 保留 Hold | `BUILD_RELEASE_GATE_BLOCKED` (422) |
| 任意 | 任意（当 `build.Kind == "release_repackage"`） | **禁止** | — | `BUILD_KIND_NOT_ELIGIBLE` (409) |

### 2.3 `ProductRelease` 四段正交状态机

#### (a) `docsStatus`（文档轨）

| 触发动作 | 变更前 | 变更后 | 规则 |
|---|---|---|---|
| 创建主单 | — | `drafting` | 初始 `productNotes=nil`, `engineeringNotes=nil`, `productNotesRevision=0`, `engineeringNotesRevision=0` |
| 保存 `productNotes`（`confirmed=false`） | 任意未发布态 | `drafting`（若研发已确认且产品改回未确认则退回 `pending_review`？见下条精确规则） | **精确派生公式**：<br>• 若 `productNotes.Confirmed && engineeringNotes.Confirmed` → `approved`<br>• 否则若 `productNotes.Confirmed \|\| engineeringNotes.Confirmed` → `pending_review`<br>• 否则 → `drafting` |
| 发布前修改已确认区块的内容 | `approved` / `pending_review` | 若请求中未显式传 `confirmed: true`，则重置为 `false` 并按上述公式重算；若此前已跑过 Repackage，**必须将所有 `boundBuilds[].repackageStatus` 重置为 `not_started`**（因包内文档已变化，旧封包失效，且同步将 `releaseStatus` 从 `pending_final_approval` 退回 `open`） | 防止“文档改了但还发旧封包”的致命一致性漏洞 |
| 克隆自已有发布单 | — | 复制源单 `productNotes` & `engineeringNotes`，**保留文本但默认将 `confirmed` 保留或重置？** → 规则：同产品同版本跨通道晋升时保留文本，并将双方 `confirmed` 设为 `false`（强制产品与研发在新通道下点一次确认，避免 beta 粗糙文案直接流入 stable），`docsStatus = drafting` | 防误放行 |

#### (b) `artifactsStatus` 与 `boundBuilds[].driftStatus`（产物轨）

- `artifactsStatus` 由 `RecomputeDerivedStates()` 严格派生：
  - `0` 个目标绑定 → `unbound`
  - `1..N-1` 个目标绑定 → `partially_bound`
  - `N == len(targetPlatforms)` → `ready`
- **绑定 Build 校验（`POST /bind-build`）**：
  1. `release.ReleaseStatus == "open"`（`pending_final_approval` / `published` / `canceled` 均返回 `409 RELEASE_STATE_CONFLICT`）；
  2. `build.Kind == "candidate"` 且 `build.Status == "succeeded"`；
  3. `build.ProductID == release.ProductID`；
  4. `build.Target` 属于 `release.TargetPlatforms`；
  5. `build.Version == release.Version`（强一致，避免把 2.2.0 的包误绑到 2.3.0 发布单）；
  6. `build.QAQualification.Status == "release_eligible"` 且 `release.TargetChannel` 在 `build.QAQualification.EligibleChannels` 中；
  7. 计算 `buildLockHash = CanonicalBuildLockHash(build.BuildLock)` 与 `driftStatus, driftDiffs = ComputeComponentDrift(engineeringNotes.BaselineComponentCommits, build.BuildLock.Components)`；
  8. 替换该 `target` 的绑定记录（若此前有旧绑定，释放旧 Upload 对本 `releaseID` 的 `HeldByReleaseIDs`），对新源 Build 的 `artifactUploadId` 施加 `HeldByReleaseIDs`，并重置该 target 的 `repackageStatus = not_started`（清空旧 `repackagedBuildId` / `finalUploadId` / `finalSha256`）。
- **漂移确认（`POST /acknowledge-drift`）**：
  - 当 `engineeringNotes.BaselineComponentCommits` 非空且绑定 Build 与基线不一致时，`driftStatus = drift_detected`；
  - 仅 `operator` / `admin` 可调用 `acknowledge-drift`（可选按 `target` 或全部确认，必填 `comment` 说明为什么不影响迁移/兼容性），置为 `drift_acknowledged` 并记录 `driftAcknowledgedBy` / `driftAcknowledgedAt`。

#### (c) `repackageStatus`（受控重封包轨）

- **触发前置条件（`POST /api/product-releases/{id}/repackage`）**：
  1. `releaseStatus == "open"`；
  2. `docsStatus == "approved"`；
  3. `artifactsStatus == "ready"`；
  4. `!release.HasUnacknowledgedDrift()`；
  5. 目标范围：
     - 未传 `targets[]`：对所有 `repackageStatus != "succeeded"`（或首次全部）的目标平台创建 Repackage Build；若某 target 已 `running` 返回 `409 REPACKAGE_ALREADY_RUNNING`；
     - 传入 `targets[]`：仅允许针对 `repackageStatus == "failed"` 或 `"not_started"` 的指定 target 触发（**局部重试**，保留已成功平台的 `repackagedBuildId` 与成品）。
- **调度与回调**：
  - Conductor 为每个待封包 target 构造只读 `ReleaseDocsSnapshot` 并计算 `ReleaseDocsSHA256`；
  - 创建新 Build：`Kind = "release_repackage"`、`ParentBuildID = bound.SourceQABuildID`、`ProductReleaseID = release.ID`、**深拷贝源 Build 的 `BuildLock`（除 `BuildID` 外一字不改）**、`Status = "queued"`（免人工审批直进队列）；
  - 将 `bound.RepackageStatus = "running"`、`bound.RepackagedBuildID = newBuild.ID`；
  - 当 Runner 调用 `POST /api/runner/tasks/{id}/complete` 上报该 Repackage Build 终态时：
    - 校验 Runner 回传的 `buildLockHash == bound.BuildLockHash` 且 `releaseDocsSha256 == newBuild.ReleaseDocsSHA256` 且 `smokeVerified == true`；
    - 校验通过 → 更新 `bound.RepackageStatus = "succeeded"`、写入 `finalUploadId / finalChecksumUploadId / finalArtifactUri / finalSha256 / finalSize / displayFileName / smokeVerifiedAt`，并对 `finalUploadId` 施加 `HeldByReleaseIDs`；重算主单 `repackageStatus`：若所有平台均 `succeeded` 且 `targetChannel == "stable"`，自动将 `releaseStatus` 推进至 `pending_final_approval`（发站内/路由通知提醒管理员终审）；
    - 失败或校验不通过 → 置 `bound.RepackageStatus = "failed"`、`repackageError = ...`，主单 `repackageStatus = "failed"`，保持 `releaseStatus = "open"` 允许局部重试。

#### (d) `releaseStatus`（终审与原子切指针）

| 通道 | 触发 `POST /api/product-releases/{id}/publish` 前置状态 | 权限与 SoD | 事务性副作用（`PublishProductReleaseAtomic`） |
|---|---|---|---|
| `beta` / `rc` | `releaseStatus == "open"` + `CanEnterFinalSignoff() == true` | `qa` / `operator` / `admin`（不强制 SoD） | 单事务：① 更新 `ProductRelease`（`releaseStatus=published`、`publishedAt`、`finalApproval`）；② 对每个 `boundBuild` 原子写入/更新 `ChannelPointer(productId, target, channel)` 并前插 `history[]`；③ 对成品 Upload 维持 `RetentionHold`；④ 写审计 `product_release.publish` + 发通知 |
| `stable` | `releaseStatus == "pending_final_approval"` + `CanEnterFinalSignoff() == true` | 仅 `admin`；开启认证时强制 `actorId != release.CreatedBy` 且 `actorId != bound.SourceQABuild.QAQualification.VerifiedBy`（违反返回 `403 RELEASE_APPROVAL_SOD_VIOLATION`） | 同上，**额外**：将所有 `finalUploadId` & `finalChecksumUploadId` 置为永久保留（`RetentionDays = 0, ExpiresAt = nil, RetentionStatus = "permanent"`） |

- **发布后文档修订重封包（`POST /api/product-releases/{id}/repackage-notes`）**：
  - 仅在 `releaseStatus == "published"` 时允许；
  - 要求本次先通过 `PATCH /notes` 修改并确认了最新文案（新 `ReleaseDocsSHA256 != 上次封包快照`）；
  - 严格复用各 target 原本的 `sourceQaBuildId` 与 `buildLockHash`（**绝不更换 QA Build**），创建新一轮 `release_repackage` Build；
  - 新封包全部冒烟成功后：`beta`/`rc` 一键刷新 `ChannelPointer`；`stable` 再次进入终审批准后原子刷新 `ChannelPointer`（原成品保留在 `ChannelPointer.History[]` 中，可一键回滚，绝不覆写旧文件字节）。

---

## 3. 字段校验规则与稳定错误码清单

### 3.1 关键字段校验规则

| 对象 / 字段 | 校验规则 | 失败错误码 | HTTP |
|---|---|---|---|
| `ProductRelease.version` | 非空、Trim 后 `!= "latest"`（忽略大小写）、正则 `^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$` | `VALIDATION_INVALID_REQUEST` | 400 |
| `ProductRelease.targetChannel` | 仅限 `beta` \| `rc` \| `stable` | `VALIDATION_INVALID_REQUEST` | 400 |
| `ProductRelease.targetPlatforms` | 非空、去重、每项必须在产品 `Manifest.Targets` 中且为 `linux` \| `windows` | `VALIDATION_INVALID_REQUEST` | 400 |
| 同 `(productId, version, targetChannel)` 未终结单据 | 若已存在 `releaseStatus in (open, pending_final_approval)` 的单据，禁止新建 | `RELEASE_ALREADY_OPEN` | 409 |
| `productNotes.releaseTitle` | `confirmed=true` 时必填，长度 1..120 | `VALIDATION_REQUIRED_FIELD` | 400 |
| `productNotes.releaseNotesMarkdown` | `confirmed=true` 时必填，长度 1..65536 | `VALIDATION_REQUIRED_FIELD` | 400 |
| `engineeringNotes`（`confirmed=true`） | 必须满足：`(len(migrationGuide)>0 \|\| noMigrationRequired)` **且** `(len(breakingChanges)>0 \|\| noBreakingChanges)`；二者互斥校验（如勾选 `noBreakingChanges=true` 时 `breakingChanges` 须为空） | `RELEASE_ENGINEERING_NOTES_INCOMPLETE` | 422 |
| `expectedProductNotesRevision` / `expectedEngineeringNotesRevision` / `expectedRevision` | 与当前库中值严格相等，否则拒绝覆盖 | `RELEASE_REVISION_CONFLICT` | 409 |
| `PATCH /notes` 与 `rollback` 的 `reason` | 必填，Trim 后长度 2..500 | `VALIDATION_REQUIRED_FIELD` | 400 |
| `ChannelPointer` 回滚 `targetBuildId` | 必须命中当前 `ChannelPointer.History[]` 中的历史记录且对应 Upload 未过期/可下载 | `CHANNEL_ROLLBACK_TARGET_INVALID` | 422 |
| Astrum / S3 组件浏览 `prefix` & `key` | 必须是规范相对路径，拒绝 `..` 路径段、反斜杠、绝对路径、控制字符、通配符和编码后可导致路径逃逸的值；限定在管理员配置的仓库及允许前缀内 | `COMPONENT_STORAGE_PATH_INVALID` | 400 |

### 3.2 新增稳定错误码（同步写入后端 `errorRegistry` 与前端 `studio/src/lib/i18n.ts`）

- `RELEASE_NOT_FOUND` (404)
- `RELEASE_ALREADY_OPEN` (409)
- `RELEASE_STATE_CONFLICT` (409)
- `RELEASE_REVISION_CONFLICT` (409)
- `RELEASE_ENGINEERING_NOTES_INCOMPLETE` (422)
- `RELEASE_DRIFT_UNACKNOWLEDGED` (422)
- `RELEASE_APPROVAL_SOD_VIOLATION` (403)
- `REPACKAGE_ALREADY_RUNNING` (409)
- `REPACKAGE_INTEGRITY_MISMATCH` (422)
- `BUILD_IN_USE_BY_RELEASE` (409)
- `BUILD_KIND_NOT_ELIGIBLE` (409)
- `CHANNEL_POINTER_NOT_FOUND` (404)
- `CHANNEL_ROLLBACK_TARGET_INVALID` (422)
- `CHANNEL_TOKEN_INVALID` (401)
- `GITLAB_PROJECT_NOT_FOUND` (404)
- `GITLAB_REF_NOT_ALLOWED` (403)
- `COMPONENT_STORAGE_PATH_INVALID` (400)
- `COMPONENT_STORAGE_UNAVAILABLE` (503)
- `COMPONENT_VERSION_CONFLICT` (409)
- `COMPONENT_ARTIFACT_VERIFY_FAILED` (422)
- `COMPONENT_BUILD_REQUEST_NOT_FOUND` (404)
- `COMPONENT_BUILD_REQUEST_CONFLICT` (409)
- `COMPONENT_OUTPUT_MANIFEST_INVALID` (422)
- `COMPONENT_OUTPUT_PROVENANCE_MISMATCH` (422)
- `COMPONENT_OUTPUTS_TIMEOUT` (422)
- `OCI_REGISTRY_NOT_FOUND` (404)
- `OCI_REGISTRY_AUTH_FAILED` (502)
- `OCI_REPOSITORY_NOT_ALLOWED` (403)

---

## 4. Runner `BuildLock Repackage` 执行与配置模板契约

1. **组件按目标平台过滤**：`domain.Component` 新增 `Targets []string`（可选，为空表示全平台生效；非空时 `resolver` 仅解析包含当前 `request.Target` 的组件，解决 Windows `.exe` 与 Linux Docker 镜像混在同一产品 Manifest 的问题）。
2. **激活 `TargetConfig.Templates`**：`resolver` 将 `targetConfig[target].templates` 写入 `BuildLock`，Runner 在构建工作目录将模板变量（`{{version}}`、`{{installDir}}`、`{{ports.web}}`、`{{customer.name}}` 等）渲染为具体配置文件。
3. **`kind=release_repackage` 硬不变量**：
   - Runner 收到 `build.Kind == "release_repackage"` 时：
     - **严禁重新拉取未锁定来源**，只允许下载 `BuildLock.Components[]` 中已锁定精确 URI 并验证每个组件 `SHA256` 100% 匹配；
     - 写入只读目录 `context/release-docs/`，固定包含 4 个 UTF-8 文件：
       1. `RELEASE_NOTES.md`（Markdown 格式完整说明）
       2. `RELEASE_NOTES.txt`（纯文本，Windows 安装向导 `InfoBeforeFile` 用，UTF-8 with BOM 或 GBK/UTF-8 兼容 Inno Setup 6 Unicode）
       3. `MIGRATION_GUIDE.md`（迁移步骤 + 回滚指引）
       4. `BREAKING_CHANGES.md`（不兼容清单或“无不兼容变更”声明）
       5. `release-info.json`（含 `productReleaseId`、`version`、`targetChannel`、`sourceQaBuildId`、`buildLockHash`、`releaseDocsSha256`、`generatedAt`）
     - **Windows Inno Setup**：渲染 `.iss` 时自动挂载 `InfoBeforeFile=...context\release-docs\RELEASE_NOTES.txt` 并将 `context\release-docs\*` 打入 `{app}\docs\`；若启用签名配置，执行正式 `signtool sign` + `signtool verify /pa`。
     - **Linux Docker Compose**：将 `release-docs/` 打入 `.tar.gz` 根目录（与 `docker-compose.yml` 同级）。
     - **自动冒烟验证（Smoke Verification）**：
       - Linux：重新列出 `.tar.gz` 归档清单，断言 `release-docs/RELEASE_NOTES.md`、`release-docs/release-info.json`、`docker-compose.yml` 存在且 `release-info.json` 内 `releaseDocsSha256` 一致；
       - Windows：验证输出 `.exe` 非空、SHA-256 计算成功、若开启签名则 `signtool verify` 通过，且在构建清单回传 `smokeVerified: true` 与 `buildLockHash`。
     - **Control-Plane 二次校验**：Conductor 在 `completeRunnerTask` 收到完成报告时，再次核对 `buildLockHash`、`releaseDocsSha256` 与 `smokeVerified == true`，任何一项不符拒绝标记成功并返回 `REPACKAGE_INTEGRITY_MISMATCH`。

---

## 5. GitLab 项目中心与 Astrum / S3 文件制品规格

### 5.1 `ManagedGitLabProject` 与 `PipelineRun`

- **`ManagedGitLabProject`**：
  - 字段：`id`、`providerId`、`projectId`、`projectPath`、`name`、`stack`（`go` | `node` | `python` | `java` | `mixed`）、`componentId`（可选关联组件）、`allowedTriggerRefs[]`（glob 白名单，如 `main`、`develop`、`release/*`、`v*`）、`defaultVariables`、`notificationRouteIds[]`、`notifyOn[]`（默认 `["success","failed"]`）、`webhookManaged`、`enabled`、`updatedAt`。
  - API：`GET/POST /api/gitlab-projects`、`GET/PUT/DELETE /api/gitlab-projects/{id}`、`GET /api/gitlab-projects/{id}/refs`（拉取 GitLab branches + tags 供下拉）。
- **`PipelineRun`**：
  - 唯一键：`(providerId, projectId, pipelineId)`（幂等 Upsert）。
  - 触发入口：`POST /api/gitlab-projects/{id}/pipelines`（校验 `ref` 命中 `allowedTriggerRefs[]`，调用 GitLab Pipeline API 创建并立即落库 `source=vela_manual`、`triggeredBy=actorId`）；支持 `POST .../pipelines/{pipelineId}/cancel`、`.../retry`、`GET .../jobs/{jobId}/log-tail?lines=200`。
  - **Webhook + 轮询补偿 + 幂等通知**：
    - Webhook 收到事件立即 Upsert `PipelineRun`；
    - 后台单协程 Poller（可配置间隔默认 15s）扫描处于非终态（`created`/`pending`/`running`）的 `PipelineRun`，调用 GitLab API 刷新状态与 `jobsSummary` / `failedJobs[]`；
    - 仅当进入终态（`success`/`failed`/`canceled`）且 `notifiedTerminalStatus != status` 时发送钉钉/站内通知，发送前原子更新 `notifiedTerminalStatus`（保证 Webhook 与轮询并发时最多通知一次）。

### 5.2 文件制品双后端：Astrum raw / S3 raw file

此节取代旧的 MinIO 单后端与 CI `register` 方案。GitLab 是源码与 Pipeline/Job 状态的权威，Astrum / S3 保存字节，Vela 负责版本选择、核验、下载授权与发布治理。容器镜像继续按 5.3 节走 OCI，不经 raw 文件协议。

#### (a) 配置、位置与权限

- **输入与输出独立**：组件输入配置选 `backend=astrum|s3`，最终安装包输出同样选 `astrum|s3`，保留既有 `local` 输出供现有部署使用。四种 Astrum/S3 输入、输出组合均须可用，不以“全站默认后端”代替两个配置。输入读取身份、CI 上传身份和 Conductor 输出写入身份独立，由仓库 ACL / S3 IAM 实际限制权限。
- **沿用现有设置结构**：输出扩展 `ArtifactStorageSettings` 与 `StorageProviderSnapshot`，不另建安装包目录。Astrum 分支使用 `endpoint`、`repository`、`authMode=basic|bearer`、Basic 模式的 `username` 与 `secretRef`；`repository` 必须是管理员配置的 hosted raw 仓库。S3 保留现有 `bucket`、region、IAM/SecretRef 语义。输入使用独立设置及 SecretRef，现有 `COMPONENT_INPUT_S3_*` 和输出 `S3_*` 引导配置不改名、不混用。
- **固定物理位置**：复用现有 `UploadLocation` 的 `providerId / backend / objectKey / versionId` 结构记录位置；Provider 快照保存规范化 endpoint、Astrum repository 或 S3 bucket 及允许前缀。位置变化生成新 Provider 身份，同位置的凭据值轮换不改变身份。新 `ComponentVersion.location` 使用同一结构，记录真实大小、SHA-256 和核验后的 GitLab 来源；不能用含凭据 URL 或临时签名 URL 充当永久身份。
- **Astrum 协议**：仅经 `/repository/{repository}/{objectKey}` 进行 HTTP PUT / GET，通过规范化相对 key 逐段编码构造 URL。不得直读 Astrum 内部 S3 blob 布局，不接受清单自带 endpoint、仓库、凭据或下载 URL。发布仓库采用 `ALLOW_ONCE` 禁止覆盖；同 key 冲突不得覆盖重传。凭据每次请求通过 Secret Backend 解析，解析失败拒绝请求，禁止带凭据跨源重定向，禁止跳过 TLS 校验。
- **S3 协议**：固定 bucket/key 与可用 `versionId`，对读取的实际字节计算 SHA-256，不把 ETag 当内容摘要。无版本控制时仍要检测覆盖，但不承诺能恢复被覆盖或删除的历史字节。
- **有界读取**：组件核验与代理下载复用现有包体、超时、并发和临时空间约束，Astrum 不另走无限内存回读。清单按 1 MiB 上限读取，严格拒绝未知字段及超量产出。向客户端发送组件前完成字节核验；断流、摘要或大小不符均不得作为成功下载或可交付产出。

#### (b) 持久化组件构建请求与清单拉取

1. **创建意图**：`POST /api/component-build-requests` 接收受控组件/版本/平台、纳管 GitLab 项目、ref 与允许的构建变量，沿用幂等请求键。服务端先解析并持久化精确 commit、预期产出集合、输入 Provider 快照、请求标识和期限，再交给单实例后台协调器；普通用户不能指定任意 endpoint、脚本或对象 URL。
2. **固定位置**：每次执行使用唯一 `requestId`。CI 产出根目录固定为 `requests/{requestId}/{pipelineId}/`，清单固定为该目录下的 `outputs.json`。触发前持久化请求根目录，绑定精确 Pipeline 后持久化完整清单 key；受控 CI 模板使用同一约定。请求标识由服务端生成，只含 ASCII 字母、数字和连字符，不接受用户传入的路径。显式重试创建新执行与新 `requestId`，不复用已完成清单或覆盖旧 key，不扫描目录选择“最新”产出。
3. **上传顺序**：CI 使用 GitLab 中配置的独立上传身份，先上传所有组件文件，最后上传版本化 JSON 清单。清单沿用 `vela.component-outputs/v1`，必填 `requestId`、`gitlab: {projectId, commit, pipelineId, jobId}` 和 `outputs[]`；每项仍为 `componentId / version / platform / objectKey / sha256 / size` 与可选 S3 `versionId`。`objectKey` 对 Astrum 表示仓库内相对文件路径，对 S3 表示 bucket 内 key，均限制在当前请求根目录内；Astrum 不接受 `versionId`。现有 Schema 本轮不改写。
4. **双重核验**：Vela 按固定位置 GET 清单，校验请求、预期产出集合及位置，再通过配置的 GitLab API 确认 project、精确 commit、Pipeline、Job 的所属关系与成功终态。随后读取指定对象版本/文件，流式核对真实大小和 SHA-256。单凭 CI 声明、上传成功、Pipeline success 或摘要匹配中的任一项，都不能证明产出可交付。GitLab API 只证明关联执行事实，文件属于该执行还依赖受控 CI 模板和项目/请求前缀的上传权限隔离；这些部署信任前提须单独验收，不把可被其它上传身份伪造的清单描述为已证明的构建来源。
5. **收录规则**：同一请求的全部预期产出均通过来源及字节核验后，才收录已核验 `ComponentVersion` 并将请求置为成功。沿用内部 `RegisterComponentVersion` 的不可变规则：完全相同重放幂等；同 `(componentId, version, platform)` 的内容、位置或来源不同返回 `409 COMPONENT_VERSION_CONFLICT`，冲突检查须覆盖历史集合，不得以新旧表分离绕过。同请求收录应保证消费者不会看到部分 ready 集合；请求取消与核验完成并发时以持久化条件更新决定采纳，迟到核验不得重开终态。不开放 `POST /api/component-versions/register`、`X-CI-Register-Token` 或任何 CI 直接置 ready 的接口。
6. **现有声明不升级信任**：当前 `ComponentVersion` 只有不可变声明，没有 verified/ready 状态。新条目须保存 `location` 及来源/字节核验证据；已有条目不补写新字段、不自动标为已核验，也不重解释现有 `providerId / bucket`。新消费者只能采纳核验完成的产出。若增加 PostgreSQL 独立索引，仅用于新条目；旧集合继续只读，不通过本次改造回填、搬迁或重写历史目录。

组件请求状态与恢复：

| 当前状态 / 事件 | 行为与后续状态 |
|---|---|
| `queued` | 请求已持久化；后台先记录提交意图，再进入 `submitting` |
| `submitting` 得到唯一 Pipeline | 验证项目及精确 commit 后绑定，进入 `running` |
| 触发超时、断连或重启时仍为 `submitting` | 进入 `submission_unknown`；按请求标识查询协调，不盲目再触发、不猜最近 Pipeline。只有确认唯一且来源匹配的运行才能绑定；无法唯一确认时保留不确定状态并允许管理员明确绑定或失败结案 |
| `running` 且 Pipeline/Job 成功 | 进入 `awaiting_outputs`，按精确 key 拉清单；Webhook 仅加速，持久化轮询负责补偿 |
| 清单到达且运行事实匹配 | 进入 `verifying`，核对全部文件。全部通过并完成幂等收录后为 `succeeded`；部分收录或存储失败不得提前成功，重启后按相同身份继续协调 |
| 缺清单 / 文件暂不可读 | 保持等待且不进入可交付目录；超出请求期限为 `failed` 并给出 `COMPONENT_OUTPUTS_TIMEOUT`，认证、路径、来源或摘要错误须明确区分，不能伪装成等待成功 |
| Pipeline/Job 失败、来源不符、清单非法、摘要或大小不符 | `failed`，记录固定位置与稳定错误码，不自动换来源或覆盖旧版本 |
| 取消请求 | 先持久化 `canceled`，阻止后续采纳，再尝试取消 GitLab；外部取消失败可见，迟到清单不得复活请求 |
| 重复/乱序事件、服务重启 | 以持久化请求及已绑定 Pipeline 为准，不倒退终态、不重绑其它运行；组件 CI 重试与组装 attempt 重试分开 |

管理员协调入口为 `POST /api/component-build-requests/{id}/bind-pipeline` 和 `POST /api/component-build-requests/{id}/fail`，仅作用于 `submission_unknown`；绑定必须重新核对唯一关联、项目、commit 和请求标识，失败结案须说明原因，均记录审计。通用 GitLab 项目中心的 Pipeline 触发不自动取得“已核验组件”资格。

#### (c) 目录、浏览与下载

- `GET /api/component-versions?componentId=...&platform=...&search=...&limit=50&offset=0` 检索已核验目录，返回后端、固定位置、大小、SHA-256、来源证据和核验状态，不含凭据；历史声明须明确标注为未核验，不能与新条目混为可交付结果。
- `GET /api/component-versions/{id}/download` 通过记录固定的 Provider/位置读取并核对内容，返回 `X-Artifact-Sha256`，记录 `component_version.download` 审计。凭据不可用、位置未知或文件不符时失败，不回退当前默认仓库。
- `GET /api/component-storage/objects?prefix=...` 与 `GET /api/component-storage/download?key=...` 仅作配置仓库内的受限只读浏览/下载，不能绕过路径与字节核验；浏览结果必须标明未核验，不因对象存在而登记目录。Astrum 浏览使用其公开目录/资产接口，不读取内部 blob 存储。
- 历史 GitLab Packages / Job Artifacts、本地和 S3 文件及其读取权限、过期/保留策略保持原样；本次不新建 GitLab 兼容下载 API、不补写历史位置、不迁移或删除字节。已有记录按既有接口读取，新文件制品不再把 GitLab 选为上传目标。历史读取不等于绕过新发布的信任门禁。

#### (d) 最终安装包、保留与失败恢复

- Runner 继续通过现有 attempt 范围 API 上传 final/checksum，Conductor 写入派发时固定的 Astrum / S3 输出 Provider。两文件成功写入、位置及摘要/大小登记并完成现有输出核验后，Build 才能成功。上传成功但登记失败不得返回成功，保留精确位置供协调，不做跨仓库静默补写或盲目重传。
- `UploadRecord.location`、Build 输出 Provider 和 Provider 快照固定后，校验、下载、保留判断及重启恢复均使用原位置。切换默认输出仅影响新派发的执行，不重写历史记录或 BuildLock；不带显式位置的旧记录保留既有行为，不根据新默认配置猜测补全。
- 最终包与 checksum 经 Vela 原有鉴权或通道策略下载，不直接暴露仓库密码、Token 或内部管理 URL。改变存储后端不改变 QA、双签、stable 职责分离或通道回滚规则。
- `RetentionHold` 是 Vela 删除保护，不是仓库侧不可删除保证。Astrum `ALLOW_ONCE` 只阻止覆盖，清理任务或管理员仍可能删除；部署必须将受发布/回滚引用的产物排除出外部清理，并验证保留策略。要求 Object Lock / WORM 的审计或发布证据归档仍走具备该能力的存储；不支持时明确拒绝该配置，不以 Astrum raw 的禁止覆盖替代。
- 历史 Provider 配置及 SecretRef 随元数据保留，位置不可用时报告具体失败，不回退新默认。此改造不自动删除 Provider、迁移文件或清理孤儿对象；版本回退不通过改写数据实现。

#### (e) 协议依据与当前实现边界

- Astrum 文档核对基线 `0181e48297b35cac9397fba223cbc99b7031595e`：[raw 上传下载](https://github.com/GlobalArtInc/astrum-repository/blob/0181e48297b35cac9397fba223cbc99b7031595e/docs/formats/raw.md)、[hosted 覆盖策略](https://github.com/GlobalArtInc/astrum-repository/blob/0181e48297b35cac9397fba223cbc99b7031595e/docs/repositories/overview.md)、[清理与删除边界](https://github.com/GlobalArtInc/astrum-repository/blob/0181e48297b35cac9397fba223cbc99b7031595e/docs/repositories/cleanup-policies.md)。这是协议文档证据，不是已部署版本或 Live 验收证据。
- 当前源码已有独立 S3 输入、local/S3 输出位置、Provider 快照恢复和内部组件声明目录；Astrum、持久化组件构建请求、清单拉取协调器及来源/字节核验目录仍属待实现范围。现有 v1 清单与旧数据保持不变，后续结构扩展必须同步 Schema、Go、TS、存储与接口契约，不能只改文档后宣称支持。

### 5.3 多 OCI Registry Provider（支持 Harbor / Zot / Docker Registry v2 / Nexus / GitLab）

1. **`OCIRegistryProvider` 数据模型**（PostgreSQL `oci_registry_providers` + `JSONStore`）：
   - 字段：`id`、`name`、`driver`（`harbor` | `zot` | `registry-v2` | `nexus` | `gitlab`）、`endpoint`（`https://...`）、`insecure`（仅测试环境显式开启）、`authMode`（`anonymous` | `basic` | `bearer-robot`）、`username`、`secretRef`（引用 Secret Backend 中的密码/Robot Token，严禁明文入库）、`allowedRepositories[]`（可选白名单前缀，如 `lsap/*`）、`enabled`、`updatedAt`。
   - API：`GET/POST /api/oci-registries`、`GET/PUT/DELETE /api/oci-registries/{id}`、`POST /api/oci-registries/{id}/test`（探测 `/v2/` 与鉴权连通性）、`GET /api/oci-registries/{id}/tags?repository=...`（列出仓库标签供选型）。
2. **新增通用组件来源类型 `oci-image`**（`ComponentSource.Kind = "oci-image"`）：
   - 必填字段：`providerId`（指向已启用的 `OCIRegistryProvider`）、`imageRepository`（须命中 `allowedRepositories[]`）、`tag` 或 `digest`、`platform`（如 `linux/amd64`）、`deliveryMode`（`reference` | `tarball`）；
   - 解析器通过标准 **OCI Distribution Specification v2**（`GET /v2/` → 若 401 按 `WWW-Authenticate: Bearer realm=...,service=...,scope=...` 换取短时只读 Token → `HEAD/GET /v2/{repo}/manifests/{ref}`）锁定精确不可变 `@sha256:...` digest、mediaType 与 manifest size，写入 `BuildLock.Components[].SourceIdentity`；
   - 兼容约束：原有 `gitlab-container-image` 来源保持兼容不删改，新产品与 Studio 主推通用的 `oci-image` 多 Registry 接入。

---

## 6. 小步实现拆分与每步强验收清单

> 每次只做 **1 个小步**，完成后必须通过对应自动门禁并输出 4 项交付清单，经用户确认后再进下一步。

### 本轮交付状态（2026-12-04）

- **已交付本轮范围**：Step 4.2a 的请求持久化、清单协调、GitLab 事实及字节核验、不可变目录和代理下载；Step 4.2c 的 Astrum 输出、固定 Provider 及历史读取恢复；Step 5.2 中的组件请求、目录、输入输出配置；Step 6 中的 `scripts/component_output_cli.py`。权限仍使用现有 viewer/operator/admin，QA 角色扩展属于未交付的 Step 2.1，不声明完整权限矩阵已落地。
- **本次门禁**：L0 8 项、L1 6 项、L2 4 项通过；Studio 97 个、Runner 13 个、Python 139 个单测通过，Go 全量与核心并发门禁通过。额外组件交付 Playwright 用例覆盖桌面及手机标签切换，Kettu 浏览器检查配置与安全空态。OpenAPI 86 个路径、106 个 schema，内部引用全部解析。
- **真实隔离证据**：Astrum 与 RustFS 四种输入输出组合通过 Python CI 上传、清单回收、真实 Bun Runner 组装、final/checksum 授权下载和摘要核对；默认切换与 Provider 恢复后位置不变，输入身份不可写、CI 不可访问输出。PostgreSQL 18 的 `TestPostgresComponentDeliveryLedger` 9 个子场景通过，包括重启、并发取消、整集合采纳、冲突与历史不改写。
- **可复现检查**：`python scripts/verify_levels_cli.py check --level l0`；`python scripts/verify_levels_cli.py check --level l1 --only-level`；`python scripts/verify_levels_cli.py check --level l2 --only-level`；在 `conductor/` 配置隔离 `VELA_TEST_POSTGRES_URL` 后执行 `go test ./internal/store -run '^TestPostgresComponentDeliveryLedger$' -count=1 -v`。本次各层分开运行，不能把 `--only-level` 理解为同时执行低层。
- **完整 L3 未完成**：强制检查返回失败，8 项 Live 门禁未执行：GitLab、OIDC、Object Lock、Nomad、认证 Runner 派发、Windows 正式签名、保留策略、通知路由。四组合使用 GitLab HTTP fixture 和直接 Bun Runner，不证明真实 GitLab CI、Nomad、Dagger、Windows 签名或部署验收。详细镜像标识及本地报告位置见 [component-output-manifest.md](../component-output-manifest.md)。
- **主路线仍未交付**：Step 2.1 至 3.1 的新双轨发布流程与 Runner 重封包、Step 4.1 的项目中心、Step 4.2b 的通用 OCI Provider、Step 5.1 的发布工作台，以及 Step 5.2 / Step 6 的剩余部分。现有发布入口保留，不能提前删除后等待新流程补齐。

### 原定分步验收契约

| Step | 变更范围（仅允许触碰） | 明确不碰 | 必跑自动验收 | 核心验收项（含异常/回归） |
|---|---|---|---|---|
| **Step 2.1** | `conductor/internal/api/auth*.go`、`domain/types.go`、`api/server.go`（仅候选免审批分支）、`studio/src/types/vela.ts`、`studio/src/lib/api.ts`、`studio/src/App.tsx`（角色下拉与权限表）+ 对应单测 | 发布单路由、Runner、GitLab 中心 | `verify_levels_cli.py check --level l1` | 1) `qa`/`product` 静态令牌与 OIDC 映射生效；2) `product` 调 `POST /api/builds` 返回 403；3) `candidateApprovalRequired=false` 时候选 Build 直进 `queued`，`=true` 时仍停 `pending_approval`；4) 既有 92 个 Studio 单测全绿。 |
| **Step 2.2** | `conductor/internal/api/product_releases.go`（建单、克隆、列表、详情、`qa-qualification`、文档双区块编辑）、`errorRegistry` + 对应 Go 单测与 `-race` | Repackage 调度、旧接口删除、Studio 新页 | `verify_levels_cli.py check --level l1` | 1) QA 标记 `release_eligible` 自动挂 `RetentionHold`；2) 产品与研发并行编辑各自区块不冲突，同区块旧 revision 返回 409；3) 双签自动 `approved`，发布前改文案重置确认态；4) `engineeringNotes` 未填迁移/不兼容且未勾选“无”返回 422。 |
| **Step 2.3** | `conductor/internal/api/product_releases.go`（绑定、漂移确认、触发/局部重试 Repackage、发布/SoD、取消、发布后修文案与重封包）、`channel_pointers.go`（策略、回滚、`/api/releases/.../{latest,download}`）、清理旧 `validate-preview`/`publish` 路由与测试 | Runner 打包脚本、GitLab 中心、Studio UI | `verify_levels_cli.py check --level l1` + API 并发/权限/负面测试 | 1) `stable` 自批自发返回 403 SoD；2) 独立 admin 批准瞬间原子切换 `ChannelPointer` 且成品永久保留；3) 多平台单目标失败仅局部重试失败目标；4) `token` / `public` / `platform` 通道下载鉴权严格生效；5) 回滚瞬间切回历史指针并记录审计。 |
| **Step 3.1** | `conductor/internal/domain/types.go`（`Component.Targets`）、`resolver/`、`runner/package-runner.ts`、`runner/dagger/linux-package.ts`、`runner/package-runner.test.ts`、`conductor/internal/api/runner_output_test.go` | Studio UI、GitLab 中心 | `verify_levels_cli.py check --level l2` | 1) Windows/Linux 组件按 `targets` 自动隔离；2) `release_repackage` 注入 5 个只读文档文件且 `BuildLock` 哈希零漂移；3) 伪造 `buildLockHash` 或缺少冒烟标记被后端 `REPACKAGE_INTEGRITY_MISMATCH` 拦截；4) Golden fixture 确定性全绿。 |
| **Step 4.1** | `conductor/internal/domain/gitlab_hub.go`、`store/gitlab_hub.go`、`infra/postgres/001_init.sql`、`api/gitlab_hub.go` + HTTP Fixture 测试 | Studio UI、Release 域 | `verify_levels_cli.py check --level l1` | 1) 纳管项目 CRUD 与分支白名单拦非法 ref（403）；2) 触发/取消/重试/Job 日志尾部可用；3) Webhook + 轮询并发时终态通知严格只发 1 次；4) PostgreSQL + JSONStore 双存储单测与 `-race` 全绿。 |
| **Step 4.2a** | `domain/component_catalog.go`、组件构建请求与双存储、`artifact/` Astrum / S3 只读适配、清单协调器、`api/component_versions.go` / `api/component_storage.go` / 组件请求与输入设置 API、服务启动接线及契约测试 | Release 状态机、最终包输出、OCI Registry、历史数据迁移 | `verify_levels_cli.py check --level l1` + HTTP Fixture / `-race` | 1) 两种输入均能从精确清单回收并校验 GitLab 来源、大小与 SHA-256；2) 来源/摘要不符和同版本冲突被拒；3) 重启、缺清单、触发结果不明、取消后迟到产出不误判成功；4) 代理下载、路径边界、独立凭据及历史只读回归通过；无 CI `register` API。 |
| **Step 4.2b** | `conductor/internal/domain/oci_registry.go`、`store/oci_registries.go`、`infra/postgres/001_init.sql`、`resolver/`（标准 OCI v2 解析）、`api/oci_registries.go` + OCI HTTP Fixture 测试 | Studio UI、Release 域、旧 `gitlab-container-image` 兼容性 | `verify_levels_cli.py check --level l1` | 1) 可同时配置多个 OCI Registry Provider（如 Harbor + Zot + Nexus）并测试连通；2) `oci-image` 来源按标准 Bearer 挑战解析并锁定 `@sha256` digest；3) 越出 `allowedRepositories[]` 返回 403；4) 凭据仅走 `secretRef`，API 响应绝不回显明文密码。 |
| **Step 4.2c** | `domain/types.go`（输出设置与位置）、`config/`、`artifact/` Astrum 输出与 Provider 恢复、现有上传/校验/下载/保留 API、对应 Go/TS 契约与 OpenAPI | 新发布流程、OCI Registry、旧文件/记录迁移或删除 | `verify_levels_cli.py check --level l2` + 输出失败/切换/重启契约测试 | 1) Astrum/S3 输入、输出四种组合均可核验下载；2) Runner 无通用仓库凭据；3) 默认切换不改变既有 attempt 和下载位置；4) final/checksum 写入或登记失败不报成功；5) 本地/S3/GitLab 历史读取及安全归档要求不降级。 |
| **Step 5.1** | `studio/src/` 新增 `ProductRelease` 双轨协作台、Build QA 验收入口、通道看板与回滚 UI（严格 `.ts/.tsx`）+ Vitest + Playwright E2E | 后端 Go 代码 | `verify_levels_cli.py check --level l2` + Kettu 浏览器实测 | 1) 桌面 + 移动视口无横向溢出；2) 产品/研发/QA/Admin 按角色显隐/禁用操作；3) 完整双轨协作、局部重试、发布与回滚 E2E 通过。 |
| **Step 5.2** | `studio/src/` 新增 GitLab 项目中心、Astrum / S3 输入与输出配置、组件请求与核验状态、通用制品目录及多 OCI Registry 配置/选型 UI（严格 `.ts/.tsx`）+ Vitest + Playwright E2E | 后端 Go 代码、历史数据迁移 | `verify_levels_cli.py check --level l2` + Kettu 浏览器实测 | 1) 项目/Pipeline 与组件请求失败原因可见；2) 已核验目录与原始浏览明确区分，Astrum/S3 及允许的历史产物可授权下载；3) 输入输出独立配置，凭据不回显；4) 多 OCI Registry 镜像来源可选。 |
| **Step 6** | 证据归档整合、Astrum / S3 清单上传 CI 模板、隔离环境 L3 Live 验收报告 | 无关历史模块、真实生产发布或清理 | `verify_levels_cli.py check --level l2` + 隔离环境 `l3` | 1) `ReleaseEvidenceArchive` 包含 `ProductRelease`、QA/Repackage 血缘及固定存储位置；2) 两后端四种组合、分权、来源/字节核验、重启和历史不变具备真实环境证据；3) 无隔离环境则记录阻塞，不把 Fixture 当 Live。 |

---

## 7. 后续技术演进 Roadmap 约束（Dagger 1.0 与研发内环）

为避免执行阶段误升依赖或混淆控制面边界，以下 Roadmap 规则对 AI 与研发同样具有约束力：

1. **Dagger 版本红线（当前迭代）**：
   - `runner/package.json` 保持稳定版 `@dagger.io/dagger@0.21.3`，**禁止在 Step 2.1 ~ Step 6 期间升级到 Dagger 1.0 Beta**（避免 Beta 通道与 `dagger.toml` 生态未对齐引发静默空跑或构建回退）。
   - **Step 3.1 允许吸收的确定性优化**：在 `0.21.3` 上为 `runner/dagger/linux-package.ts` 支持基础镜像固定 `@sha256` 与命名 `CacheVolume`（加速 Linux 重复封包）。
   - **L0–L2 验收器可选增强**：允许在 `scripts/verify_levels_cli.py` 失败输出中增加结构化单测精准重跑提示（`RUN LOCALLY`），降低 AI 修复上下文消耗；不得弱化任何既有门禁。
2. **Post-MVP 阶段 A（Dagger 1.0 GA 之后）**：
   - 仅当 Dagger 1.0 正式 GA 且需要承载多 Agent 高频 CI 时，才启动内网自托管远程 Dagger Engine 对照实验（对照维度：首次全量耗时、缓存命中耗时、单测过滤复跑耗时、失败现场调试体验、资源占用）；
   - 明确职责边界：Dagger 仅负责研发内环 CI 检查与 Linux 容器化构建加速，不替代 Vela 的 `ProductRelease` 双轨治理、Windows Inno Setup 签名、多 Registry 权限目录与 `ChannelPointer` 原子回滚。
3. **Post-MVP 阶段 B（研发内环 Super-Agent）**：
   - 单独按「需求先行 → 双文档 → 小步拆分 → 强验收」立项；严格保持为独立极薄 Router 服务 + 隔离容器 Worker（可复用 Linux Docker Runner 或内网 Dagger Engine），严禁把 LLM 推理决策耦合进 Vela 发布控制面。
