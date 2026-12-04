# Vela 统一架构与改造任务清单：ProductRelease 双轨发布 + BuildLock Repackage + GitLab 项目中心

> **状态（2026-12-04）**：已实现独立 Astrum / S3 组件输入、清单拉取与核验目录、最终包输出及控制台接入；L0、L1、L2 已执行通过，真实 Astrum / RustFS 四组合与 PostgreSQL 持久化验证通过。GitLab 来源事实仍为 HTTP fixture，完整 L3 未通过；本轮不包含新发布流程、项目中心或通用 OCI Provider。工程前置基线为 `ac3993b`。
> **需求双文档（权威口径）**：
> - 精简版（给人看）：[release-and-gitlab-hub.human.md](../requirements/release-and-gitlab-hub.human.md)
> - 详细版（给 AI 与研发执行）：[release-and-gitlab-hub.ai-spec.md](../requirements/release-and-gitlab-hub.ai-spec.md)
> **适用范围**：Vela 控制面（`conductor/`）、Web 控制台（`studio/`，严格 TypeScript）、执行器（`runner/`，严格 TypeScript）与多 Level 自动验收体系（`scripts/`）

---

## 一、已锁定产品与架构决策

以下决策均已确认，作为后续各 Slice 实现的唯一权威基线：

1. **研发内环 vs 交付外环职责分离与多 Registry 架构**：
   - **GitLab 仅专注代码与 CI 执行**：摆脱单一 GitLab Registry 权限束缚；**内环 Super-Agent 延后至后续独立阶段**，当前聚焦 Vela 交付外环主线。
   - **文件制品双后端与 OCI 分离**：
     - 通用二进制/压缩包组件采用 **Astrum hosted raw / S3 raw file + Vela `ComponentVersion` 目录**。CI 先上传文件、最后上传 `vela.component-outputs/v1` 清单，Vela 按持久化请求的精确位置主动拉取，核对 GitLab 运行事实、真实大小和 SHA-256 后收录；不建设 CI `register` 回调或登记令牌；
     - Vela 最终安装包与 checksum 同样支持 **Astrum / S3**，复用 `UploadRecord`、派发时固定输出 Provider 和既有上传/校验/授权下载链路。输入、输出仓库及凭据独立，允许混合后端，现有本地输出保留；
     - 历史 GitLab Packages / Job Artifacts、本地/S3 字节、记录及 BuildLock 保持不动，不回填位置、不自动迁移或删除；历史读取权限与保留策略不因新增后端而改变。新文件制品不再上传 GitLab；
     - 容器镜像抽象为标准 **OCI Distribution v2 Provider（`OCIRegistryProvider`）**，支持同时纳管 **Harbor / Zot / Docker Registry v2 / Nexus / GitLab** 等多种镜像仓库，按 `providerId` + `secretRef` 独立隔离权限并锁定 `@sha256` digest。
   - **Vela** 负责托管全内网 GitLab 项目构建观测与触发（`ManagedGitLabProject` + `PipelineRun`）、多 Registry 制品目录与自助下载、多组件整包组装、QA 回归验收、双轨版本治理、受控 `BuildLock Repackage` 与 `ChannelPointer` 分发。
2. **双轨并行 + 汇合自动 `BuildLock Repackage` + 终审原子切指针**：
   - **轨道 A（版本治理与文档）**：创建产品版本主单 `ProductRelease`（锁定 `productId + version + targetChannel + targets`），产品与研发并行分别填写 `productNotes`（功能/修复/对外说明）与 `engineeringNotes`（迁移方式、不兼容清单、回滚指引，支持显式勾选“无不兼容/无需迁移”；不强制关联参考 Build），各自乐观锁防覆盖；双方均勾选 `confirmed` 后自动进入 `docsStatus = approved`。
   - **轨道 B（候选构建与回归验收）**：QA 并行针对该版本多次构建候选包（产品支持 `candidateApprovalRequired` 默认 `false` 免前置审批直进 `queued`；Windows Inno Setup `setup.exe` / Linux Docker Compose `.tar.gz`），回归测试通过后将指定 Build 标记为 `qaQualification.status = release_eligible`（自动挂 Upload `RetentionHold` 防过期）。不再兼容旧的 `validate-preview` / `publish` 流程。
   - **汇合绑定与防漂移检查**：QA 将各目标平台（1..N 个不同 `target`）的 `release_eligible` Build 绑定到 `ProductRelease`；若研发主动记录了撰稿基线 Commit，系统自动对比并提示漂移，由研发/管理员复核确认。
   - **受控 `BuildLock Repackage`（默认一键触发 + 局部单目标重试，先封包冒烟，再终审放行）**：
     - 严格深拷贝复用源 QA Build 的 `BuildLock`（禁止重新解析组件来源、Manifest 或 Overlay，确保业务二进制 100% 不可变），仅注入只读文档目录 `context/release-docs/`（`RELEASE_NOTES.md/.txt`、`MIGRATION_GUIDE.md`、`BREAKING_CHANGES.md`、`release-info.json`）；多平台单目标失败支持局部重试；
     - Windows 通过 Inno Setup `InfoBeforeFile` 与 `{app}\docs\` 打包并执行正式代码签名与 `signtool verify`；Linux 放入包根目录并校验结构；
     - 封包完成并过自动冒烟校验后：
       - `beta` / `rc`：由 `qa` / `operator` / `admin` 一键原子切换 `ChannelPointer`；
       - `stable`：进入 `pending_final_approval`，由独立 `admin` 对**最终成品 SHA-256 + 源 QA 血缘证据 + 完整文档**签发（开启认证时强制 `终审人 != 创建人` 且 `!= QA 验收人` 职责分离），批准瞬间原子切换 `ChannelPointer` 并永久保留制品；
     - 对外通道查询/下载支持按通道配置 `platform`（默认 `viewer+`）/ `token`（只读分发令牌）/ `public`（公开只读）。
   - **发布后文档修订**：支持两种显式模式——（1）仅修订在线展示文案（`PATCH /notes`，留痕 `notesRevisions[]`，不动安装包）；（2）显式触发新的文档修订重封包（生成新不可变 Repackage Build，绝不原地覆写旧字节）。
   - **单组件自助下载**：Vela 展示 Astrum / S3 已核验组件目录及来源证据，受限原始浏览结果单独标注，不因文件存在而允许组装。历史产物通过既有接口按原记录读取；Vela 不做直连测试机 SSH 部署。
3. **跨平台单单多目标**：一张 `ProductRelease` 支持挂接同产品、同主版本的 1..N 个不同 target（如同时发 `windows` + `linux`，或单平台发版），每个 target 至多 1 个 Build。
4. **代码与验收工程规范**：
   - `studio/` 与 `runner/` 所有新增代码与测试统一使用 **TypeScript**（`strict`），旧 `.js/.jsx/.mjs` 渐进迁移；
   - 建立 **L0 / L1 / L2 / L3 多 Level 自动验收体系**（`scripts/verify_levels_cli.py`）。

---

## 二、总体架构图

```mermaid
flowchart TB
  subgraph GL["内网所有 GitLab 项目 (devops/ci-library 统一模板)"]
    MR["MR 提交: L1 静态 + L2 单测/E2E/变异/安全 -> 合并队列"]
    CompCI["受控分支 / Vela 触发构建 -> Astrum / S3 文件及清单；OCI 镜像独立推送"]
    MR -->|"MR 事件"| Router["极薄 Super-Agent Router (钉钉 Stream / 研发内环)"]
  end

  subgraph Hub["Vela GitLab 项目中心"]
    MProj["ManagedGitLabProject (托管项目/分支规则/通知路由/Webhook)"]
    PRun["PipelineRun (实时状态 + 轮询补偿 + 终态钉钉通知)"]
    Cat["组件目录与测试自助下载 (ComponentVersion)"]
    CompCI -->|"Webhook + 轮询"| PRun
    In["独立输入仓库 Astrum raw / S3\nCI 上传身份；Vela 只读身份"]
    Pull["持久化组件请求协调器\n精确清单拉取 + GitLab 来源及字节核验"]
    CompCI -->|"先组件后清单"| In
    In --> Pull
    PRun -->|"精确 Pipeline / commit / Job"| Pull
    Pull -->|"全部预期产出核验通过"| Cat
    MProj --> PRun
  end

  subgraph Rel["Vela 产品组装与双轨发布控制面"]
    Bld["Build (candidate): 候选打包 -> QA 回归 -> 标记 release_eligible"]
    PRel["ProductRelease: 产品 productNotes + 研发 engineeringNotes -> docsStatus=approved"]
    Join["汇合绑定 (1..N targets) + 自动代码漂移检测"]
    Repack["Build (release_repackage): 复用源 BuildLock + 仅注入 release-docs + 正式签名 + 自动冒烟"]
    Sign["终审签发 (beta/rc 直发, stable 强制独立审批 SoD)"]
    Ptr["ChannelPointer (productId, target, channel) 原子切换 & 秒级回滚"]

    Cat --> Bld
    Bld --> Join
    PRel --> Join
    Out["独立 Astrum / S3 输出仓库\n固定 Provider；final + checksum"]
    Join --> Repack
    Repack -->|"Conductor 接收上传并核验"| Out
    Out --> Sign --> Ptr
  end
```
组件和清单只经 Astrum 的公开 raw 协议或 S3 API 访问，不直读 Astrum 内部 blob 存储。默认后端变更只影响新请求与新派发执行，已固定位置随历史 Provider 快照恢复。位置或凭据不可用时明确失败，不回退到新默认仓库。

Astrum 的 `ALLOW_ONCE` 只防止覆盖，不提供不可删除保证。受发布/回滚引用的产物须排除出外部清理；要求 Object Lock / WORM 的证据归档继续使用支持该能力的存储，不随最终包选择 Astrum 而降级。具体安全和恢复规则以详细规范 5.2 节为准。


---

## 三、核心数据模型与契约摘要

### 1. 发布域（Pillar 1）
- **`Build` 增量字段**（`conductor/internal/domain/types.go`）：
  - `Kind`: `candidate`（默认）| `release_repackage`
  - `ParentBuildID`: 源 QA 验收 Build ID（仅 `release_repackage` 必填）
  - `ProductReleaseID`: 关联的 `ProductRelease` ID
  - `ReleaseDocs` / `ReleaseDocsSHA256`: 受控重封包注入的只读文档快照与规范摘要
  - `QAQualification`: `{ status (unverified|release_eligible|rejected), eligibleChannels[], verifiedBy, verifiedAt, summary, testReportUrl, knownIssues }`
- **`UploadRecord` 增量字段**（`conductor/internal/domain/types.go`）：
  - `RetentionHold bool`、`HeldByReleaseIDs []string`、`HeldByBuildIDs []string`
  - `uploadRetentionStatus` 处于 Hold 状态时恒返回 `"held"`，防止候选/待发制品被清理；`stable` 发布时置 `RetentionDays = 0`、`ExpiresAt = nil`（永久保留）。
- **`ProductRelease`**（`conductor/internal/domain/release.go`）：
  - 唯一标识：`id`、`productId`、`version`（非 `latest`）、`targetChannel`（`beta` | `rc` | `stable`）、`targetPlatforms`（如 `["windows","linux"]`）
  - 三段正交状态：`docsStatus`（`drafting` → `pending_review` → `approved`）、`artifactsStatus`（`unbound` → `partially_bound` → `ready`）、`repackageStatus`（`not_started` → `running` → `succeeded` | `failed`）、`releaseStatus`（`open` → `pending_final_approval` → `published` | `canceled`）
  - 独立文档块与乐观锁：`productNotes`（`productNotesRevision`）与 `engineeringNotes`（`engineeringNotesRevision`，含 `migrationGuide`、`breakingChanges[]`、`noBreakingChangesConfirmed`、`rollbackGuide`、`baselineComponentCommits`）
  - 绑定产物：`boundBuilds[]`（每 target 绑定源 QA Build + 锁定 `buildLockHash` + 漂移检查状态 `driftStatus` + 对应的 `repackagedBuildId` / `finalUploadId` / `finalSha256`）
  - 终审与历史：`finalApproval`、`notesRevisions[]`、`revision`（主单乐观锁）
- **`ChannelPointer`**（`conductor/internal/domain/release.go`）：
  - 主键 `(productId, target, channel)`
  - 指向当前生效的 `currentReleaseId`、`currentBuildId`（终版 Repackage Build）、`sourceQaBuildId`、`currentVersion`、`uploadId`、`sha256`、`displayFileName`，并维护完整 `history[]` 支持原子回滚。

### 2. GitLab 项目中心域（Pillar 2）
- **`ManagedGitLabProject`**（`conductor/internal/domain/gitlab_hub.go`）：
  - `id`、`providerId`、`projectId`、`projectPath`、`name`、`stack`、`componentId`、`allowedTriggerRefs[]`、`defaultVariables`、`notificationRouteIds[]`、`notifyOn[]`、`webhookManaged`、`enabled`、`updatedAt`
- **`PipelineRun`**（`conductor/internal/domain/gitlab_hub.go`）：
  - `id`、`managedProjectId`、`providerId`、`projectId`、`projectPath`、`pipelineId`、`iid`、`ref`、`commitSha`、`source`（`vela_manual` | `gitlab_push` | `gitlab_tag`）、`status`、`triggeredBy`、`webUrl`、`jobsSummary`、`failedJobs[]`、`componentVersionIds[]`、`notifiedTerminalStatus`、`startedAt`、`finishedAt`、`updatedAt`
- **组件构建请求**（`domain/component_requests.go`、`api/component_build_requests.go` 已接入）：持久化精确 commit、受控项目/变量、预期组件/版本/平台集合、输入 Provider 快照、唯一 `requestId`、Pipeline/Job 关联、精确清单 key、期限和错误证据；状态为 `queued → submitting → running → awaiting_outputs → verifying → succeeded`，提交不明为 `submission_unknown`，允许失败/取消终结。超时不盲目重发，重启接管，取消后迟到产出不采纳。
- **清单与目录**：沿用现有 `vela.component-outputs/v1` 字段，`objectKey` 为 Astrum 仓库内或 S3 bucket 内精确相对路径，存储配置和凭据不得来自清单。产出位于 `requests/{requestId}/{pipelineId}/`，文件上传完后发布 `outputs.json`；目录只收录已完成 GitLab 来源及字节核验的产出。同版本不同位置/内容/来源冲突，重复回收幂等。
- **位置与信任证据**：复用现有 `UploadLocation` 与 Provider 快照表达 `backend / providerId / objectKey / versionId`；新组件条目增加固定位置及核验证据，不改写旧声明，也不把旧条目自动标成已核验。输出仍由 `UploadRecord` 唯一记录，输入、输出 SecretRef 独立。


---

## 四、多 Level 自动验收体系设计

统一由 `python scripts/verify_levels_cli.py check --level <l0|l1|l2|l3> [--json]` 调度，分级职责清晰、禁止跨级冒充：

| Level | 名称 | 检查项 | 适用时机 |
|---|---|---|---|
| **L0** | 静态与契约快检 | `git diff --check`；`conductor`: `go vet ./...`；`studio`: `npm run typecheck`（`tsc --noEmit`）；`runner`: `bun build` 校验；**TypeScript 棘轮门禁**（拦截 `studio/src/` 与 `runner/` 新增 `.js/.jsx/.mjs` 文件）；Prometheus/Alertmanager 规则校验 | 每次提交前 / PR 必跑（秒级） |
| **L1** | 单元与并发契约 | 包含 L0 + `conductor`: `go test ./...` 与核心包 `-race` 并发测试；`studio`: `npm test -- --run`；`runner`: `bun test`；`scripts`: Python `unittest`；`fixture_golden_cli.py check` | 每个 Slice 完成与检查点提交必跑 |
| **L2** | 本地端到端与浏览器沙箱 | 包含 L1 + `studio`: `npm run build` + `npm run test:e2e`（Playwright 桌面 + 窄屏）；`lifecycle_cli.py check`；`runner_e2e_cli.py` 协议夹具验收 | UI / API 关键切片完成前必跑 |
| **L3** | 受控外部隔离环境 Live 验收 | 调用 `scripts/production_readiness_cli.py`（支持 `--require-gitlab-live`、`--require-windows-live`、`--require-nomad-live`、`--require-object-lock-live`、`--require-idp-live`） | 发布前在授权隔离环境执行；无外部环境时显式输出阻塞/警告 |

---

## 五、分切片改造路线（最小、可验证、可回滚）

每个 Slice 结束均运行对应 Level 验收并创建 `[WIP]` 检查点提交：

| Slice | 目标与范围 | 核心交付物 | 最低验收门禁 |
|---|---|---|---|
| **Slice 0（本次先行落地）** | 工程规范、TypeScript 基础设施与多 Level 自动验收基线 | 更新 `AGENTS.md`；新增 `studio/tsconfig.json` 与 `typecheck` 脚本；实现 `scripts/verify_levels_cli.py`（含 JS 棘轮检查与单测）；落地本架构文档 | L0 + L1 通过 |
| **Slice 1（紧接开工）** | 发布域模型、Store 双存储（PG + JSON）与 Retention Hold | `domain/release.go`、`Build` QA 验收与 Repackage 字段、`UploadRecord` Hold；`store` 接口 + `PostgresStore`（DDL & 单事务原子发布/回滚）+ `JSONStore`；高覆盖单元与 `-race` 并发测试 | L0 + L1（含 `-race`）通过 |
| **Slice 2** | RBAC（`qa`/`product`）、`ProductRelease` 双轨 API、漂移检测与 `ChannelPointer` 分发 | 扩展 `auth.go`；实现 Build QA 验收标记 API、`ProductRelease` 创建/分块填写（产品/研发独立乐观锁）/文档审批/绑定 Build + 漂移检测/触发 Repackage/终审原子发布/仅修文案/通道查询与回滚/对外 `/api/releases/.../{latest,download}`；同步 OpenAPI | L0 + L1 + API 负面/权限/并发测试 |
| **Slice 3** | Runner `BuildLock Repackage` 执行与跨平台配置模板渲染 | `Product.Components` 支持 `targets` 过滤；激活 `TargetConfig.Templates`；Runner 支持 `kind=release_repackage`（严格禁重解析、注入只读 `context/release-docs/`、Inno Setup `InfoBeforeFile` + 正式签名 + 封包冒烟验证）；补齐 Runner TS 契约测试 | L0 + L1 + L2（含 Fixture/Golden） |
| **Slice 4** | Vela GitLab 项目中心与 Astrum / S3 文件制品交付 | 按详细规范 **Step 4.1** 交付项目/Pipeline 管理；**Step 4.2a** 交付持久化组件请求、清单拉取协调器、来源/字节核验和组件目录/下载；**Step 4.2b** 独立交付 OCI Provider；**Step 4.2c** 交付最终包双后端输出、固定位置与历史读取回归。每步单独验收，不先移除原链路再等待后续补齐 | 4.1/4.2a/4.2b 为 L0 + L1 + HTTP Fixture；4.2c 为 L0 + L1 + L2；Live 另行记录 |
| **Slice 5** | Studio 全新 TypeScript 工作台（严格 `.ts/.tsx`） | GitLab 项目中心、组件请求与失败原因、Astrum / S3 输入输出独立配置、已核验组件目录与原始浏览区分、历史只读入口、`ProductRelease` 协作台及通道回滚；补齐 Vitest、Playwright E2E 和真实浏览器核查，不更换 React/Ant Design | L0 + L1 + L2 + 真实浏览器检查 |
| **Slice 6** | CI 清单上传模板、证据整合与隔离环境 Live 验收 | 提供 Astrum / S3 先文件后清单模板，将发布血缘和固定存储位置纳入证据；验证两种输入、两种输出四种组合、真实权限分离、保留及重启恢复，历史字节/记录不变；无授权环境时记录阻塞，不代填 Live 结果 | L0 + L1 + L2 + L3 报告 |

---

## 六、后续演进 Roadmap（Post-MVP）

详见需求双文档第 7 节（[human.md](../requirements/release-and-gitlab-hub.human.md) / [ai-spec.md](../requirements/release-and-gitlab-hub.ai-spec.md)）：

1. **当前主线（Step 2.1 ~ Step 6）**：保持 `runner` 在稳定版 `@dagger.io/dagger@0.21.3`（不追 Dagger 1.0 Beta），仅低成本吸收「测试级失败精准复现命令（`verify_levels_cli.py`）」与「Linux 打包 `CacheVolume` / 基础镜像 `@sha256` 固定」。
2. **Post-MVP 阶段 A（Dagger 1.0 GA 后）**：针对最慢的高频 Go 仓库开展内网自建远程 Dagger Engine 对照实验，验证缓存与测试级反馈收益。
3. **Post-MVP 阶段 B（研发内环独立立项）**：落地轻量团队 Super-Agent（去 n8n：极薄 Router + 钉钉 Stream + 复用 Linux Docker Runner / 自建 Dagger Engine 的 2 次熔断隔离修补 Worker），与 Vela 交付外环保持严格解耦。
