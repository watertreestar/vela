# Vela 后续开发需求规格书（详细版 · 给 AI 与研发执行）

> **文档角色**：AI 与研发实现的唯一详细行为契约（SSOT）  
> **配套精简版**：[release-and-gitlab-hub.human.md](file:///C:/Users/Administrator/gearlic/vela/docs/requirements/release-and-gitlab-hub.human.md)  
> **已落地前置基线**：
> - `99bc0fb`：严格 TypeScript 与自动验收基线，当前入口统一为 `scripts/verify_cli.py`。
> - `0f56c2d`：Milestone MVP Phase 2 发布域模型、双存储与 RetentionHold 底座。
> - `ccdd3b9` & `ac3993b`：`runner/` 与 `studio/` 100% 严格 TypeScript（`allowJs: false`、`allowedLegacyFiles: []`）
> **当前里程碑：Milestone MVP（MVP 交付外环已闭环 · 2026-12-06，Windows 生产可信签名经用户确认暂缓）**。Phase 1 至 13 全部交付项与验证已完成：最新 HEAD 累计 `verify_cli.py check --suite e2e`（static + unit + e2e）**18/18 通过**（`.tmp/mvp-final-e2e-report.json`）；**单部署端到端 MVP 隔离集成 live 87/87 断言通过**（`.tmp/mvp-integrated-live-20261206/receipt.json`），同时保留各子系统独立 live 专项回执（GitLab CE/RustFS 组件交付 83 项、GitLab 项目中心与双路由去重 50 项、Astrum ACL 与四组合矩阵 81 项、Keycloak HTTPS Code/PKCE + Studio 回调、Nomad Linux ACL/mTLS、双 OCI Basic/Bearer 跨源、多目标局部重试）。MVP 保持一键手动触发 Repackage（不实现 `autoRepackage`）；**Windows 生产可信签名经用户确认暂缓**（当前无正式签名证书/签名代码）。后续 Milestone A、B 均未开始。历史字节、记录与原始报告不改写。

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
   - **研发内环 Super-Agent 属于 Milestone B**，不进入 Milestone MVP 的控制面；独立 Router、钉钉 Stream 与隔离 Worker 不得参与 Vela 发布放行决策；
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
- **旧接口清理范围（Milestone MVP Phase 5 执行）**：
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

发布与进入终审的站内通知、匹配的路由快照及唯一 `(notificationId, routeId)` Outbox 意图与发布状态同事务持久化。启动及生命周期轮询补偿尚未发送的 Outbox，不重复创建投递记录。外部发送采用持久化 **at-most-once** 尝试：发送前原子认领，认领后崩溃或响应不明记为 `delivery_unknown`，可见且不自动重发；不把钉钉等无幂等接收协议的 HTTP 投递宣称为 exactly-once。失败、未发送与结果不明必须保留审计和站内通知。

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
2. **激活 `TargetConfig.Templates`**：Manifest 中 `targetConfig[target].templates` 为“安全输出相对路径 → 产品目录内模板源文件相对路径”。`resolver` 在创建候选 Build 时受限读取 UTF-8 源文件，将“输出相对路径 → 模板内容”快照写入 `BuildLock.Templates` 并纳入规范哈希；Runner 仅渲染该快照中的变量（`{{version}}`、`{{installDir}}`、`{{ports.web}}`、`{{customer.name}}` 等），Repackage 不回读产品目录。源文件与输出路径均拒绝越界、绝对路径、控制字符及符号链接逃逸，单模板最多 1 MiB；缺失或非法模板明确失败，不把路径字符串当作模板内容。输出键 `docker-compose.yml` / `setup.iss` 分别覆盖对应目标的打包模板。
3. **`kind=release_repackage` 硬不变量**：
   - Runner 收到 `build.Kind == "release_repackage"` 时：
     - **严禁重新拉取未锁定来源**，只允许下载 `BuildLock.Components[]` 中已锁定精确 URI 并验证每个组件 `SHA256` 100% 匹配；
     - 写入只读目录 `context/release-docs/`，固定包含 5 个 UTF-8 文件：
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
- 当前已实现独立 Astrum / S3 输入、local / Astrum / S3 输出、持久化组件请求、清单协调、来源及字节核验与 Provider 恢复。真实 GitLab CI 的权限隔离、正式签名、Nomad 及完整 live 验收仍未完成，不能以协议 fixture 或存储专项替代。

### 5.3 多 OCI Registry Provider（支持 Harbor / Zot / Docker Registry v2 / Nexus / GitLab）

1. **`OCIRegistryProvider` 数据模型**（PostgreSQL `oci_registry_providers` + `JSONStore`）：
   - 字段：`id`、`name`、`driver`（`harbor` | `zot` | `registry-v2` | `nexus` | `gitlab`）、`endpoint`（`https://...`）、`insecure`（仅测试环境显式开启）、`authMode`（`anonymous` | `basic` | `bearer-robot`）、`username`、`secretRef`（引用 Secret Backend 中的密码/Robot Token，严禁明文入库）、`allowedRepositories[]`（可选白名单前缀，如 `lsap/*`）、`allowedTokenRealmOrigins[]`（可选，管理员明确授权的跨源 HTTPS 认证 origin，精确匹配 scheme/host/port；默认仅同源，禁止依据挑战地址自动信任）、`enabled`、`updatedAt`。认证白名单用于 GitLab 等 Registry 与认证站点分离的部署；不得将仓库凭据转发到未授权 origin。
   - API：`GET/POST /api/oci-registries`、`GET/PUT/DELETE /api/oci-registries/{id}`、`POST /api/oci-registries/{id}/test`（探测 `/v2/` 与鉴权连通性）、`GET /api/oci-registries/{id}/tags?repository=...`（列出仓库标签供选型）。
2. **新增通用组件来源类型 `oci-image`**（`ComponentSource.Kind = "oci-image"`）：
   - 必填字段：`providerId`（指向已启用的 `OCIRegistryProvider`）、`imageRepository`（须命中 `allowedRepositories[]`）、`tag` 或 `digest`、`platform`（如 `linux/amd64`）、`deliveryMode`（`reference` | `tarball`）；
   - 解析器通过标准 **OCI Distribution Specification v2**（`GET /v2/` → 若 401 按 `WWW-Authenticate: Bearer realm=...,service=...,scope=...` 换取短时只读 Token → `HEAD/GET /v2/{repo}/manifests/{ref}`）锁定精确不可变 `@sha256:...` digest、mediaType 与 manifest size，写入 `BuildLock.Components[].SourceIdentity`；
   - 兼容约束：原有 `gitlab-container-image` 来源保持兼容不删改，新产品与 Studio 主推通用的 `oci-image` 多 Registry 接入。

---

## 6. Milestone MVP 的 Phase 与验收契约

规划只使用 Milestone / Phase 两层，Phase 使用里程碑内连续整数。验收集合是 Phase 的属性，不作为另一套开发阶段。每个 Phase 独立提交、验证、可回滚；先同步需求双文档，再实现。用户已授权继续实施，逐 Phase 留证，不把部分实现标成整体完成。

### 6.1 当前交付边界

- Phase 1 至 12 的代码与本地契约已交付，包含 qa/product、候选策略、双轨发布与通道治理、Runner 锁定重封包、GitLab 项目中心及多 OCI Provider。旧 Build 发布写入口及调用方已迁移，历史状态只读保留。
- Phase 13 已接入 CI 上传模板、ProductRelease/QA/Repackage/固定位置证据归档；完整受控隔离环境验收未完成，不能将代码完成等同于 Phase 完成。
- 本轮隔离候选补丁累计检查为 15 项通过、3 项失败；修正 QA 测试身份、Testing Library 查询类型和文件换行属性后，Conductor API 包、Studio typecheck/发布单 15 项测试、差异空白专项均通过。原始报告保留失败状态，没有再次运行整套累计检查。Studio 183、Runner 23、Python 139 项单测、核心 race、生产构建、Playwright 和协议 fixture 为本轮通过记录。PostgreSQL 18 发布事务/CAS/outbox 与项目中心持久化专项通过。
- 真实 Astrum/RustFS 输入输出四组合与 Astrum ACL 已于 2026-12-06 在真实 Astrum (`ALLOW_ONCE`) + RustFS + PostgreSQL 18 + Conductor 上完成 81 项断言（含三类最小权限角色隔离、全部四组合原始浏览/下载/上传、PG18 重启后历史 Astrum/S3 Provider 懒恢复），并同步修复了真实 Astrum `/service/rest/v1/assets` 返回前导 `/` 导致列表 502 及删除未命中的缺陷。同日完成真实 GitLab CE/Runner + PG18 + 受控双通知接收端的项目中心专项 50 项断言（含并发 Webhook+轮询去重、纯轮询失败补偿、HMAC-SHA256 钉钉验签、取消/重试及重启零重复），并同步修复 `*artifact.Manager` 遗漏 `gitLabHubProvider` 5 项委托的缺陷。连同此前 RustFS GOVERNANCE Object Lock、Nomad Linux/Windows、Keycloak Code/PKCE + Studio 浏览器回调、OCI Basic/Bearer、发布/回滚/局部重试及 GitLab CE/RustFS 组件交付（83 项），各核心子系统 live 专项已逐项留证；同一隔离部署串联全部组件的单一集成 live 仍未执行。
- Windows Nomad 1.9.6 真实 raw_exec allocation 已完成认证 Runner、Inno Setup 7 编译、临时自签、服务端 final/checksum 绑定与静默安装摘要核对，allocation 内 Windows gate 和 Runner E2E 10 项通过。**Windows 生产可信签名经用户确认暂缓**（当前无正式签名证书/签名代码），未添加 Root/TrustedPublisher 或访问时间戳服务。自有资源已清理；该专项不是统一 live 全绿。
- 本轮（2026-12-06）MVP 代码与 UI 收口契约：
  1. **组件存储原始浏览（Phase 12）**：在 `ComponentDeliveryPage` 接入 `GET /api/component-storage/objects?prefix=...`（`viewer+` 可读）与 `GET /api/component-storage/download?key=...`（`qa/operator/admin` 可下载），作为独立「原始存储（未核验）」页签与「组件目录（已核验）」明确分离；每条对象必须显式标注“未核验 / 不可用于组装”，严禁触发目录登记。
  2. **通道分发下载入口（Phase 11）**：在 `ProductReleasePage` 的「通道与回滚」表格提供对外通道下载与地址复制（`GET /api/releases/{productId}/{target}/{channel}/latest` 及 `.../download`），并按通道访问模式（`platform` / `token` / `public`）明确提示鉴权方式，绝不回显或泄露 `tokenSecretRef` 对应密钥。
  3. **候选文案收口与手动 Repackage 边界**：收敛构建状态与筛选文案中的旧 `Preview` 残留为候选构建/QA 验收语义；MVP 保持显式一键手动触发 Repackage，不新增 `autoRepackage` 自动触发开关。
  4. **Studio 全站 UI 一致性基线（保持 React + Ant Design，不增依赖）**：统一 CSS 语义变量（修复未定义的 `--vela-border` / `--color-bg-layout`）；收敛页面标题层级为“壳层 22px `<h1>` + 内部 ~15px 面板标题”并消除双层 padding；统一表格外框（`.vela-table-surface`）、圆角（`var(--vela-radius)`）、日志视图（`.vela-code`）、中文状态标签、统一 `translateError` 错误映射与主按钮 `type="primary"` 语义。
- Studio 真实浏览器回调与退出专项已通过。初次人工登录实际换码 200 后再次换码 502，定位为 StrictMode 重放挂载 effect 与一次性 code 的并发兑换；已合并在途回调，并将数据加载移到认证完成后。两项新增回归在旧实现均失败，修复后受影响两文件共 62 项测试、类型检查和生产构建通过。真实界面再次发起 code/S256，现有 Keycloak SSO 返回后只换码一次，显示 qa 角色，五个业务 API 均为 200；点击清除认证返回 logout 200/revoked=true，旧会话访问 401，浏览器本地凭据及 state/verifier 清空。仅 loopback HTTP/SSH，不替代生产 TLS 或所有角色浏览器验收；未代填密码/code、伪造 token 或注入认证状态。原始工具超时、就绪探针 Accept 差异及修复前失败回执保留，清理见本地 `oidc-browser2/receipt.json`。
- 发布与回滚新增真实本地运行证据：API 从空 JSONStore 创建候选，实际 Runner 完成 2 次候选、7 次 Linux tar 重封包；77 项断言通过，包含独立文档 revision/409、双签、文案变更失效、五文件与源锁/组件摘要、stable 创建人及 QA 验收人两条 SoD 拒绝、独立管理员发布、历史包回滚与应用 Hold。另有 35 项双目标断言通过：Linux 成功后 Windows compiler 不可用导致实际 Runner 失败，仅重试 Windows 后真实编译成功，Linux Build/attempt/上传 ID 与字节不变，成功目标重试 409。调度为 DRY_RUN，Runner 手动启动并用隔离 HMAC capability；不证明 Nomad 派发/身份签发、PostgreSQL 完整部署、仓库 WORM 或正式签名。Windows 局部重试为未签名真实编译，本专项未运行安装器。自有运行资源已清理。
- 多 OCI Provider 新增官方 Distribution 3.1.3 双 HTTPS/Basic Registry 部署证据，52 项断言通过：凭据隔离、SecretRef-only Provider、readiness/tags、真实 Build/claim/组件下载、跨 Build 及未锁组件拒绝、tag 漂移后仍交付原 digest。官方 archive 与 checksum 摘要核对一致；未验证 attestation 签名。隔离 helper capability 不代表 Nomad 派发，Basic 成功不代表 Bearer/跨源认证已通过。原 Docker Hub 超时及首次配置失败回执保留；自有资源已清理。
- Bearer/跨源认证另有 39 项真实断言通过：官方 Keycloak 26.4.7 Docker endpoint 签发 RS256 scoped token，Distribution 3.1.3 验签；跨源 realm 未显式授权先拒绝，放行后 readiness/tags/resolve、Build 锁定及下载成功，tag 漂移不改变原字节。错误密码、禁用用户、pull token 推送及错仓库访问拒绝。Registry 3 需将实际 HTTPS JWKS 公钥按 Keycloak Docker `kid` 映射，未改 token/签名；原始两次失败保留。内置 mapper 允许请求的 scope，不证明仓库角色最小权限；DRY_RUN/helper capability 不证明 Nomad/Runner 打包，未验证 attestation/扫描/签名。自有三容器、私密材料与端口已清理，既有镜像保留。
- 当前范围、复现命令、回归影响及建议验收见 [总进度](../../plans.md#本轮交付与验证证据2026-12-05)。剩余阻塞仅记录所缺环境与信任前提，不开启 Milestone A/B，不修改生产配置或发送真实通知。

### 6.2 Phase 交付表

| Phase | 实现范围与边界 | 最低检查集合 | 必须证明的行为 |
|---|---|---|---|
| **Phase 1** | 严格 TS、工程规范与统一 `scripts/verify_cli.py` 入口 | unit | 无新增 JS 业务文件；类型/构建及现有检查不减项；命名只保留 Milestone / Phase |
| **Phase 2** | `domain/release.go`、Build QA/Repackage 字段、Upload Hold、PostgreSQL/JSONStore 发布与指针存储 | unit | 双存储、revision、Hold、原子发布/回滚及并发契约 |
| **Phase 3** | AuthConfig、AuthSettings、静态配置、OIDC、角色权限、候选免审批、Studio 角色/设置与 Manifest 开关 | e2e | qa/product 令牌与 OIDC 映射；product 写构建 403；qa 不能改 Manifest/全局配置或旧发布；开关 false 直排队且 true 保留审批；无越权读取或管理 |
| **Phase 4** | QA 标记、发布单建单/克隆/列表/详情、分块文档修订与双签，稳定错误码 | unit | QA Hold 与撤销引用保护；不同区块并发互不冲突；同区块旧 revision 409；双签与文案变更失效；工程说明缺失 422 |
| **Phase 5** | 绑定/解绑、漂移确认、Repackage 调度/局部重试、发布/SoD/取消、在线文案/修订封包、通道策略与回滚 | unit | stable SoD 403；发布和指针/保留原子更新；失败目标局部重试；platform/token/public 严格授权且不泄漏内部数据；回滚可下载历史并审计；同步迁移旧入口调用方 |
| **Phase 6** | Component targets、resolver 模板、Runner 锁定重封包与五文件文档、Inno Setup/签名、Linux archive 冒烟、complete 二次核验 | e2e | 不重新解析源 QA 锁；组件字节摘要逐项验证；BuildLock 哈希不变；五文件及 release-info 完整；伪造 hash/docs/smoke 被拒；跨平台隔离；真实签名单列 live |
| **Phase 7** | ManagedGitLabProject、PipelineRun 双存储、CRUD/refs/trigger/cancel/retry/jobs/log-tail、Webhook 与单实例轮询、终态通知 | unit | ref 白名单；精确运行归属；Webhook/轮询并发终态通知不重复；重启恢复；fixture 及双存储/race |
| **Phase 8** | 持久化组件请求、Astrum/S3 只读输入、精确清单协调、不可变核验目录/代理下载 | unit | 来源和实际字节双核验；整集合原子采纳；重启/unknown/取消迟到输出不误成功；无 CI register；历史不改写 |
| **Phase 9** | 多 OCI Provider 双存储/CRUD/test/tags、标准 OCI Distribution 解析与 `oci-image`、Conductor 代理读取 | unit | 多仓库独立 SecretRef；Bearer 挑战；白名单 403；tag 锁 digest；reference/tarball 行为完整；旧 GitLab 镜像兼容 |
| **Phase 10** | 输出设置、Provider 快照、Astrum/S3 final/checksum、校验/下载/保留/重启恢复 | e2e | 四种组合；Runner 无仓库凭据；默认切换不改历史；写入/登记失败不报成功；WORM 不降级 |
| **Phase 11** | Studio 发布单双轨工作台、QA、通道策略/分发与回滚 | e2e | 各角色实际行为及后端拒绝；多目标局部重试；发布修订与回滚；桌面/手机布局和真实浏览器 |
| **Phase 12** | Studio GitLab 项目中心、组件/存储控制台及 OCI Provider 配置/来源选型 | e2e | 状态/失败可见；核验目录与原始浏览分离；输入输出独立；密码不回显；多 Registry 可选；历史读取 |
| **Phase 13** | 证据归档、CI 模板、完整受控隔离环境验收 | live | ProductRelease/QA/Repackage 血缘和固定位置入证据；两后端四组合及权限/保留/重启/历史不变；缺环境明确阻塞 |

### 6.3 自动验收入口

`python scripts/verify_cli.py check --suite <static|unit|e2e|live> [--only-suite] [--json] [--report-file PATH]`。

默认累计 static → unit → e2e → live。`--only-suite` 只执行指定集合，报告分别记录 `targetSuite`、`onlySuite`、`suitesExecuted` 与每项 `suite`，Schema 为 `vela.verify.report/v1`。旧命令、参数和 report schema 不保留别名；已留存的原始报告不转换，消费者须使用新契约。`--live-arg` 原样传给生产就绪检查，不能将警告解释为真实部署已验收。

| suite | 检查内容 |
|---|---|
| `static` | Git diff 空白、Go vet（Conductor/lsapctl）、Studio typecheck、Runner typecheck/Bun bundle、TS 棘轮、Prometheus 与 Alertmanager |
| `unit` | Go 全量及核心 race、Studio Vitest、Runner Bun、Python unittest、Fixture Golden；默认包含 static |
| `e2e` | Studio 生产构建与桌面/手机 Playwright、Nomad lifecycle 与 Runner Auth fixture；默认包含 unit/static |
| `live` | 现有 production-readiness 受控环境检查；默认包含 e2e/unit/static；具体服务和信任前提均须真实验收，缺环境不能宣称通过 |

每次交付列出变更、纪律自查、回归影响和 3 至 5 条建议验收。证据须区分代码检查、fixture、真实服务专项和完整部署。

生产就绪聚合器仅通过子进程环境变量传递凭据：`OIDC_CHECK_TOKEN`、`OIDC_BROKER_CODE`、`OIDC_BROKER_CODE_VERIFIER`、`RUSTFS_ACCESS_KEY`、`RUSTFS_SECRET_KEY`、`PACKAGING_API_TOKEN`、`GITLAB_PROVIDER_TOKEN`、`PACKAGING_OPERATOR_TOKEN` 和 `NOMAD_TOKEN`。不得将这些值展开到子进程 argv；非敏感配置参数保持原契约。报告脱敏不构成进程参数隔离证据。

RustFS 远端测试通过 SSH 标准输入传递 POSIX 引用的环境导出脚本，SSH argv 不得携带密钥；远端测试仍从环境读取凭据，不放宽存储权限或 TLS。

认证 Runner 的 Nomad Variable 使用任务身份隐式授权的精确路径 `nomad/jobs/{jobId}/builder/package`，其 `runner_bearer` 与 `execution_capability` 由模板读取，提交失败/停止按同一路径清理。不得追加 `/runner` 或为补偿错误路径开放通配符 ACL。任务名与 group 仍为 `package`、`builder`；新 attempt 使用新 jobId，不迁移历史记录或运行中的旧 allocation。

---

## 7. 后续 Milestone 的边界

### Milestone A：远程 Dagger Engine 实验（未开始）

- **Phase 1**：Dagger 1.0 正式 GA 且确有高频多 Agent CI 需求后，确定仓库、隔离权限、对照场景与基线。
- **Phase 2**：内网自托管 Engine，对比首次/缓存命中耗时、精准复跑、失败调试与资源占用，不绑定 Dagger Cloud。
- **Phase 3**：以可复现证据决定采用或撤回，不替代 Vela 发布治理、Windows 签名、Registry 权限与通道回滚。

### Milestone B：受控研发内环（未开始）

- **Phase 1**：需求双文档、信任根与审批契约、中心化 `devops/ci-library` 模板和独立 Developer Bot。
- **Phase 2**：独立极薄 Router，接 GitLab Webhook 与钉钉 Stream，MR 事件去重及人工审批。
- **Phase 3**：隔离 Worker 修复/验证/回传证据；每 MR 最多 2 次尝试，超限熔断交人，信任根变更必须审批。
- **Phase 4**：验证最小权限、事件重放、隔离、熔断、人工接管及信任根审批，不把 LLM 决策耦合到 Vela 发布控制面。

Milestone B 可使用现有 Linux Docker Runner，不依赖 Milestone A。MVP 保持 `@dagger.io/dagger@0.21.3`，不升级 Dagger 1.0 Beta。Phase 6 可按需吸收基础镜像 digest 固定与命名 CacheVolume；验收器可增加精准复跑提示，但不得减少检查。

## ubuntu-a 隔离项目组件验收

限定项目 1、受保护分支 vela-mvp-acceptance 和验收作业。仅用受保护、掩码变量提供独立上传身份，RustFS 只授权 vela-collab-inputs/requests/ 下的 PutObject。内部服务不映射主机端口，仅将签名且带禁止覆盖条件的 PUT 转发到固定 RustFS 目标。保留已有普通验收流水线。实际验收核对两次不同版本、请求标记、项目、提交、流水线、任务、清单、版本下载摘要与自动入库。区分验收样本与业务构建。

组件构建记录或组件库可见时，存在排队、提交、构建、等待产出或核验中的请求则自动更新；不自动重新提交。成功后可按请求 ID 查看该次入库组件并清除筛选。
