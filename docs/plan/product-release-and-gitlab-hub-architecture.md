# Vela 统一架构与改造任务清单：ProductRelease 双轨发布 + BuildLock Repackage + GitLab 项目中心

> **当前里程碑：Milestone MVP（MVP 交付外环已闭环 · 2026-12-06，Windows 生产可信签名经用户确认暂缓）**。Phase 1 至 13 的代码、Studio 收口与 UI 一致性修正、最新 HEAD 累计 `e2e`（18/18）及**单部署端到端 MVP 隔离集成 live（87/87 断言，`.tmp/mvp-integrated-live-20261206/receipt.json`）**已全部通过，连同各子系统独立 live 专项（GitLab 组件交付 83 项、GitLab 项目中心与双通知去重 50 项、Astrum ACL 与四组合矩阵 81 项、Keycloak OIDC + Studio 回调、Nomad Linux ACL/mTLS、双 OCI Basic/Bearer 跨源等）完成 MVP 闭环。**Windows 生产可信签名经用户确认暂缓**（当前无正式签名证书/签名代码）。总进度、验证命令与证据边界见 [plans.md](../../plans.md#补充-live-专项证据2026-12-05)。
> **需求双文档（权威口径）**：
> - 精简版（给人看）：[release-and-gitlab-hub.human.md](../requirements/release-and-gitlab-hub.human.md)
> - 详细版（给 AI 与研发执行）：[release-and-gitlab-hub.ai-spec.md](../requirements/release-and-gitlab-hub.ai-spec.md)
> **适用范围**：Conductor、严格 TypeScript 的 Studio / Runner 与统一自动验收入口。规划只保留 Milestone / Phase；后续里程碑为 Milestone A、Milestone B。

---

## 一、已锁定产品与架构决策

以下决策作为 Milestone MVP 各 Phase 的实现基线：

1. **研发内环 vs 交付外环职责分离与多 Registry 架构**：
   - **GitLab 仅专注代码与 CI 执行**；独立受控研发内环属于 Milestone B，Milestone MVP 只建设 Vela 交付外环。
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
   - **发布后文档修订**：支持仅修在线文案（留痕，不动包）与显式文档修订重封包（新不可变 Build，绝不覆写旧字节）。
   - **单组件自助下载**：Vela 展示 Astrum / S3 已核验组件目录及来源证据，受限原始浏览结果单独标注，不因文件存在而允许组装。历史产物通过既有接口按原记录读取；Vela 不做直连测试机 SSH 部署。
3. **跨平台单单多目标**：一张 `ProductRelease` 支持挂接同产品、同主版本的 1..N 个不同 target（如同时发 `windows` + `linux`，或单平台发版），每个 target 至多 1 个 Build。
4. **代码与验收工程规范**：
   - `studio/` 与 `runner/` 所有新增代码与测试统一使用 **TypeScript**（`strict`），旧 `.js/.jsx/.mjs` 渐进迁移；
   - 自动验收使用 `scripts/verify_cli.py` 的 static、unit、e2e、live 检查集合；不再用验收编号表示开发阶段。

---

## 二、总体架构图

```mermaid
flowchart TB
  subgraph GL["内网所有 GitLab 项目 (devops/ci-library 统一模板)"]
    MR["MR 提交：静态、单测、端到端与安全检查 -> 合并队列"]
    CompCI["受控分支 / Vela 触发构建 -> Astrum / S3 文件及清单；OCI 镜像独立推送"]
    MR -->|"Milestone B，未开始"| Router["独立 Super-Agent Router / 钉钉 Stream"]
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

## 四、Phase 的验收属性

统一入口：`python scripts/verify_cli.py check --suite <static|unit|e2e|live> [--only-suite] [--json]`。默认按顺序累计；单独运行不能代替其余检查。Schema 为 `vela.verify.report/v1`，报告包含 `targetSuite`、`onlySuite`、`suitesExecuted` 与每项 `suite`。

| suite | 保留的检查内容 | 使用时机 |
|---|---|---|
| `static` | Git diff 空白、Conductor/lsapctl vet、Studio typecheck、Runner 类型/Bun bundle、TS 棘轮、Prometheus/Alertmanager | 所有变更 |
| `unit` | Go 全量与核心 race、Studio Vitest、Runner Bun、Python unittest、Fixture Golden；默认累计 static | 每个 Phase 检查点 |
| `e2e` | Studio 生产构建、桌面/手机 Playwright、Nomad lifecycle 和 Runner Auth fixture；默认累计 unit/static | UI、Runner 协议或打包变更 |
| `live` | 受控隔离环境真实服务验收；默认累计 e2e/unit/static，额外参数通过 `--live-arg` 传递 | Milestone MVP 完成前；缺环境须记录阻塞 |

检查内容与安全门禁不因改名减少。历史原始报告不转换，引用时按检查名称说明，不把 fixture 当真实部署。

---

## 五、Milestone MVP 的 Phase

详细范围、排除项及异常验收以[详细规范第 6 节](../requirements/release-and-gitlab-hub.ai-spec.md#6-milestone-mvp-的-phase-与验收契约)为准。此处不再维护另一套拆分编号。

| Phase | 交付范围 | 当前状态 |
|---|---|---|
| Phase 1 | 严格 TypeScript、工程规范、统一验收 | 已实现 |
| Phase 2 | 发布域模型、双存储与 RetentionHold | 已实现 |
| Phase 3 | qa/product、OIDC 与候选审批开关 | 已实现；真实 HTTPS Code/PKCE 三角色及会话撤销的 27 项断言通过；Studio 实际回调、qa 角色、受保护 API 与退出撤销通过，浏览器专项限 loopback HTTP/SSH |
| Phase 4 | QA 资格、发布单与文档双签 | 已实现，本地及 PostgreSQL 事务/CAS 专项通过 |
| Phase 5 | 绑定、漂移、重封包调度、SoD、通道分发/回滚与旧流程收口 | 已实现；真实 API/Runner 发布、两条 stable SoD 拒绝、历史包回滚及双目标失败局部重试专项通过；完整调度/外部存储部署仍待验收 |
| Phase 6 | Runner 锁定重封包、跨平台模板、签名与冒烟 | 已实现，本地包内容与协议契约及真实 Windows 安装链路通过；Windows 生产可信签名暂缓 |
| Phase 7 | GitLab 项目/Pipeline 管理与通知 | 已实现；真实 GitLab CE/Runner/PG18 项目中心与双通知路由去重专项（50 项断言）通过 |
| Phase 8 | Astrum/S3 清单回收与不可变核验目录 | 已实现；真实 GitLab CE/RustFS 组件交付（83 项）与真实 Astrum ACL 三角色隔离通过 |
| Phase 9 | 通用多 OCI Registry Provider | 已实现；双 HTTPS/Basic Registry 的 52 项及真实 Keycloak/Distribution Bearer 跨源认证的 39 项断言通过；不代表仓库角色最小权限或 Nomad/Runner 打包 |
| Phase 10 | Astrum/S3 最终包输出及历史恢复 | 已实现；真实 Astrum/RustFS 四组合与 PG18 重启历史 Provider 懒恢复（81 项断言）通过 |
| Phase 11 | Studio 双轨发布与通道工作台 | 已实现并收口：通道分发下载入口、旧 Preview 文案收口及全站 UI 一致性通过 |
| Phase 12 | Studio 项目/组件/存储/OCI 工作台 | 已实现并收口：「原始存储」未核验浏览页签及全站 UI 一致性通过 |
| Phase 13 | CI 模板、证据归档与真实隔离验收 | 代码已接入，累计 `e2e`（18/18）及各子系统真实 live 专项均已通过；单一集成部署 live 待联调，Windows 正式签名暂缓 |

各 Phase 独立提交与验收。先完成替代链路再统一迁移旧调用方，不通过删掉旧入口等待后续补齐来制造不可用窗口。仅当全部 Phase 满足各自契约时，Milestone MVP 才完成。

---

## 六、后续 Milestone

- **Milestone A：远程 Dagger Engine 实验，未开始**。Phase 1 确定代表性仓库、权限和对照基线；Phase 2 在 Dagger 1.0 GA 与实际高频 CI 需求成立后部署内网 Engine 并测量；Phase 3 按缓存、复跑、调试和资源实测决定采用或撤回。
- **Milestone B：受控研发内环，未开始**。Phase 1 定义信任根/审批和 CI 模板/Bot 权限；Phase 2 独立 Router 接 GitLab 与钉钉 Stream；Phase 3 隔离 Worker 修复并按每 MR 2 次熔断；Phase 4 验收权限、重放、人工接管和信任根审批。

Milestone B 可以复用现有 Linux Docker Runner，不依赖 Milestone A。两者均须各自需求双文档，不进入 MVP 控制面的发布决策。MVP 保持 `@dagger.io/dagger@0.21.3`，不追 Beta。
