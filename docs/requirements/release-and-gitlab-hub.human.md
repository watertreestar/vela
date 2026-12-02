# Vela 后续开发需求文档（精简版 · 给人看）

> **文档角色**：需求对齐与验收权威摘要（面向产品、测试、研发与发布负责人）  
> **配套详细规范**：[release-and-gitlab-hub.ai-spec.md](file:///C:/Users/Administrator/gearlic/vela/docs/requirements/release-and-gitlab-hub.ai-spec.md)（面向 AI 与研发执行的字段、权限、状态机与异常边界全量规范）  
> **架构总览**：[product-release-and-gitlab-hub-architecture.md](file:///C:/Users/Administrator/gearlic/vela/docs/plan/product-release-and-gitlab-hub-architecture.md)  
> **基线状态**：已完成 `studio/` 与 `runner/` 全量严格 TypeScript 迁移（提交 `ac3993b`）、L0–L2 自动验收基线及 Slice 1 数据模型与双存储底座（提交 `0f56c2d`）。

---

## 一、核心目标与边界

Vela 负责打通**“构建观测 → 单组件自助获取 → 整包组装 → QA 回归验收 → 双轨发布治理 → 通道分发回滚”**的交付外环，具体包含两大主线：

1. **主线 A — 产品双轨发布与受控重封包（ProductRelease + BuildLock Repackage + ChannelPointer）**
   - QA 回归测试与产品/研发撰写发布文档**双轨并行**，互不阻塞；
   - 文档定稿且 QA 候选包验收绑定后，通过**受控 `BuildLock Repackage`** 把只读发布说明打进安装包（Windows `.exe` 安装向导 + 安装目录、Linux `.tar.gz` 根目录），**严格复用源 QA Build 的 `BuildLock`**，不重新拉取或解析上游组件，确保业务二进制 100% 不可变；
   - 封包冒烟通过后，按通道策略原子切换 `ChannelPointer(productId, target, channel)`，支持秒级回滚；
   - **彻底取代旧的 `validate-preview` / `publish` 流程**，不再维护两套并行的发布模型。
2. **主线 B — Vela GitLab 项目中心与多 Registry 单组件制品中心**
   - 统一纳管内网 GitLab 项目，在 Vela 内直接查看 Pipeline/Job 状态、日志尾部、按规则发起/取消/重试构建，并实现终态钉钉/站内通知；
   - **摆脱单一 GitLab Registry 权限束缚，支持多 Registry 架构**：
     - **通用二进制/压缩包制品**主推 **MinIO/RustFS（开版本控制）+ Vela `ComponentVersion` 目录**——GitLab CI 上传 MinIO 后调用 Vela 登记 API，Vela 二次核验对象真实大小与 SHA-256 后入库索引，权限统一收口在 Vela RBAC；同时支持 MinIO Bucket 只读浏览与兼容既有 GitLab Packages/Job Artifacts；
     - **Docker / OCI 容器镜像**采用可插拔 **多 OCI Registry Provider**（基于标准 OCI Distribution v2，支持纳管 **Harbor、Zot、Docker Registry v2、Nexus Docker** 及兼容的 GitLab Registry），按 `providerId` 选择与独立凭据隔离；
   - 测试人员可在 Vela 一站式检索并下载单组件产物（附带 SHA-256 校验）；
   - **明确不做**：
     - Vela 不直接 SSH 登录或推送到测试服务器，只提供受控产物下载与校验；
     - **研发内环 Super-Agent 延后至后续独立阶段**，当前迭代聚焦 Vela 交付外环主线。

---

## 二、已锁定的 10 项关键业务决策

| # | 决策主题 | 已确认口径 |
|---|---|---|
| **1** | 角色体系 | **5 个用户角色 + 1 个系统角色**：`admin`、`operator`（兼研发）、`qa`、`product`、`viewer` + `runner`；OIDC 同步扩展 `qaRole`、`productRole` 映射。 |
| **2** | 文档定稿规则 | **产品 + 研发双签自动定稿**：产品勾选 `productNotes.confirmed` 且研发勾选 `engineeringNotes.confirmed` → 自动进入 `docsStatus = approved`（仅一方确认时为 `pending_review`）。发布前任何一方修改内容会重置确认态。 |
| **3** | Repackage 触发与重试 | 全轨就绪后**默认一键手动触发**（支持可选开关 `autoRepackage`，默认关闭）；多平台发布若单平台失败，支持**仅重试失败的 target**，不重跑已成功平台。 |
| **4** | 通道放行与职责分离 | `beta` / `rc`：Repackage 冒烟通过后，由 `qa` / `operator` / `admin` 一键原子切指针。<br>`stable`：进入终审，开启认证时强制 `admin` 签发且满足 **职责分离（`终审人 != 创建人` 且 `终审人 != QA 验收人`）**。 |
| **5** | 跨通道晋升与发布后修订 | 同一版本跨通道（`beta` → `rc` → `stable`）独立建单，支持**从已有发布单克隆文案与已绑定 QA Build**；同 `(productId, version, channel)` 存在未终结单据时禁止重复建单。已发布后支持：**① 仅修订在线展示文案**（留痕，不动包）；**② 显式触发文档修订重封包**（生成新不可变 Build + 原子刷新指针，不覆写旧字节）。 |
| **6** | 组件漂移基线 | 研发填写 `engineeringNotes` 时**不强制关联**参考 Build；未关联则 `driftStatus = none`。若主动关联了基线且绑定 Build 组件指纹不一致，则标为 `drift_detected`，由 `operator` / `admin` 复核确认后方可封包。 |
| **7** | 候选包审批与旧流程收口 | 产品 Manifest 支持 `candidateApprovalRequired`（**默认 `false`**，测试候选包直进 `queued` 免前置审批）；**不兼容旧 `validate-preview` / `publish` 流程**，在专门步骤清理旧入口与旧测试。 |
| **8** | 产物下载与通道分发鉴权 | 单组件下载同时支持 **Vela `ComponentVersion`（MinIO）/ MinIO Bucket 浏览 + GitLab Packages / Job Artifacts**（代理下载 + SHA-256）；不做 SSH 部署。通道分发端点支持按通道配置 **`platform`（登录 `viewer+`）/ `token`（只读分发令牌）/ `public`（公开只读）**。 |
| **9** | 自建多 Registry 架构与组件登记 | 支持**多种 Registry 可插拔接入**：通用制品以 **MinIO + Vela `ComponentVersion`** 为主目录（CI 上传 MinIO 后调 Vela `register` API，Vela 二次向 MinIO 核验对象存在、大小与真实 SHA-256 后入库）；容器镜像抽象为标准 **OCI Registry v2 Provider**（支持 Harbor / Zot / Registry v2 / Nexus / GitLab），不再死绑 GitLab Registry。 |
| **10** | 内环 Super-Agent 排期 | **后续独立阶段再做**，当前不进入本批实现范围，避免范围膨胀。 |

---

## 三、核心业务流程图

```mermaid
flowchart LR
  subgraph Hub["主线 B：GitLab 项目中心与多 Registry 制品目录"]
    P1["纳管 GitLab 项目\n+ 配置多 OCI Registry Provider"] --> P2["发起/观测 Pipeline + 终态通知"]
    P2 --> P3["CI 上传 MinIO -> 调 Vela register\n(Vela 二次核验大小与 SHA-256)"]
    P2 --> P4["CI 推镜像至 Harbor / Zot / Nexus 等 OCI Registry\n(Vela 锁定 @sha256 digest)"]
    P3 --> P5["单组件产物自助检索/下载\n(ComponentVersion / MinIO 浏览 / GitLab 兼容)"]
  end

  subgraph Dual["主线 A：ProductRelease 双轨发布"]
    direction TB
    A1["轨道 A：QA/Admin 建单 ProductRelease\n(固定版本 + 通道 + 目标平台)"]
    A2["产品填 productNotes 并确认\n研发填 engineeringNotes 并确认"]
    A3["双签自动 docsStatus = approved"]

    B1["轨道 B：QA 打候选包\n(默认免前置审批直进 queued)"]
    B2["QA 回归验收 -> 标记 release_eligible\n(自动挂 RetentionHold)"]
    B3["绑定各目标平台 QA Build\n(可选基线漂移检查)"]

    J["双轨汇合 -> 一键触发 BuildLock Repackage\n(严格复用源 BuildLock + 仅注入 release-docs + 签名冒烟)"]
    S["beta/rc: 一键发布\nstable: 独立 Admin 终审 (SoD)"]
    C["单事务原子切换 ChannelPointer\n+ 历史版本秒级回滚"]

    A1 --> A2 --> A3 --> J
    B1 --> B2 --> B3 --> J
    J --> S --> C
  end

  P5 -.->|"通用组件输入"| B1
  P4 -.->|"容器镜像输入"| B1
```

---

## 四、角色职责一览

| 角色 | 典型人员 | 允许执行的核心操作 | 明确禁止 |
|---|---|---|---|
| **qa** | 测试工程师 | 创建/重试/取消候选构建、标记 QA 验收资格、创建 `ProductRelease`、绑定/解绑 QA Build、触发/重试 Repackage、发布 `beta/rc`、在项目中心触发 Pipeline 与下载 GitLab/MinIO 单组件产物 | 修改 `productNotes`/`engineeringNotes`、发布 `stable`、回滚 `stable`、修改全局系统设置 |
| **product** | 产品经理 | 编辑并确认 `ProductRelease.productNotes`、发布后在线修订 `productNotes`、查看构建/发布单/通道 | 创建/修改构建、绑定产物、触发 Repackage、切通道指针 |
| **operator** | 研发/运维工程师 | 编辑并确认 `ProductRelease.engineeringNotes`、确认组件漂移、管理产品 Manifest/Overlay、触发/管理候选构建与 Repackage、发布 `beta/rc`、项目中心触发与下载 | 修改 `productNotes`、发布 `stable`、修改安全/存储/OIDC 全局设置 |
| **admin** | 平台管理员 | 全部操作 + `stable` 终审签发（受 SoD 约束）+ 任意通道回滚 + 通道访问策略配置 + 纳管项目与全局配置 | 在开启认证时对自己创建或自己验收的 `stable` 单据自批自发 |
| **viewer** | 只读成员 | 查看产品、构建、发布单、通道、审计、Pipeline 与单组件目录，下载允许的制品 | 任何写操作 |
| **runner** | 构建执行器 | 领取任务、回传心跳/日志、上传成品与校验和 | 任何控制面管理、审批或发布操作 |

---

## 五、小步拆分与验收节奏

所有实现严格按小步推进，每步独立提交并跑完对应门禁（**先改文档，再改代码，步步强验收**）：

1. **Step 2.1 — RBAC 扩展与候选免审批策略**：扩展 `qa`/`product` 角色（含 OIDC 配置与前端角色支持）；Manifest 增加 `candidateApprovalRequired`（默认 `false`）。
2. **Step 2.2 — QA 资格标记与 `ProductRelease` 双轨 CRUD/文档双签 API**：实现 Build `qa-qualification` 标记（自动联动 `RetentionHold`）、`ProductRelease` 建单/克隆/列表/详情、`productNotes` & `engineeringNotes` 独立乐观锁保存与双签定稿。
3. **Step 2.3 — 产物绑定、漂移检查、Repackage 调度与通道分发/回滚 API**：实现目标平台绑定与可选基线漂移确认、触发/局部重试 `release_repackage` Build、通道访问策略（`platform`/`token`/`public`）、`beta/rc` 一键发布、`stable` SoD 终审原子切指针、通道回滚与 `/api/releases/.../{latest,download}`；移除旧 `validate-preview` / `publish` 流程并同步更新测试。
4. **Step 3.1 — Runner `BuildLock Repackage` 与跨平台配置模板**：`Product.Components` 支持 `targets` 过滤；激活 `TargetConfig.Templates`；Runner 实现 `kind=release_repackage`（校验 `CanonicalBuildLockHash` 零篡改、注入 `context/release-docs/`、Windows Inno Setup `InfoBeforeFile` + 正式签名校验、Linux 目录校验与自动冒烟）。
5. **Step 4.1 — GitLab 项目中心（纳管 + Pipeline 观测/触发/通知）**：实现 `ManagedGitLabProject` + `PipelineRun` 双存储与 CRUD、`branches/tags` 下拉、全状态流水线与 Job 日志尾部、取消/重试、后台单实例轮询补偿与终态幂等钉钉/站内通知。
6. **Step 4.2a — 通用制品目录（`ComponentVersion` CI 登记核验 + MinIO 浏览下载）**：实现 `POST /api/component-versions/register`（Vela 向 MinIO 二次核验真实对象大小与 SHA-256 后入库不可变目录）、目录检索与代理下载，以及 MinIO 组件 Bucket 只读前缀浏览与 GitLab 产物兼容代理下载。
7. **Step 4.2b — 多 OCI Registry Provider 抽象（Harbor / Zot / Registry v2 / Nexus / GitLab）**：实现 `OCIRegistryProvider` 配置管理与标准 OCI v2 解析器，支持新增通用组件来源 `oci-image`（按 `providerId` 锁定镜像 `@sha256` digest），彻底解耦 GitLab Container Registry。
8. **Step 5.1 — Studio 全新 TS 工作台：ProductRelease 双轨协作台 + 通道看板**：严格 `.ts/.tsx`，补齐 Vitest + Playwright E2E + 浏览器实测。
9. **Step 5.2 — Studio 全新 TS 工作台：GitLab 项目中心 + 多 Registry 制品下载台**：严格 `.ts/.tsx`，补齐 Vitest + Playwright E2E + 浏览器实测。
10. **Step 6 — 证据归档整合、CI 接入模板与隔离环境 L3 验收**：将 `ProductRelease` + Repackage 血缘纳入 `ReleaseEvidenceArchive`，输出通用 CI 模板接入文档，执行隔离环境 L3 验收。

---

## 六、总体验收口径

- **每次交付必须过门禁**：
  - 代码变更至少通过 `python scripts/verify_levels_cli.py check --level l1`；涉及 Runner 协议、打包产物或 Studio 页面时必须通过 `--level l2`（含桌面 + 移动视口 Playwright E2E 与真实浏览器核查）。
- **每次交付必须附 4 项清单**：变更清单、纪律自查确认、回归影响提示、3~5 条可复现建议验收项（覆盖正常流程、异常边界、老功能回归）。
- **回滚与止损红线**：同一 Bug 连续尝试 2 次未解决立刻停手汇报根因与回滚方案；禁止未经许可顺手重构无关文件或私自引入依赖。

---

## 七、后续技术演进 Roadmap（Dagger 1.0 与研发内环）

> 明确区分**当前迭代即可低成本吸收的工程实践**与**留待后续阶段的演进项**，防止 Beta 工具链不稳定或范围膨胀干扰主线交付。

| 阶段 | 演进主题 | 核心内容 | 明确边界 / 前置条件 |
|---|---|---|---|
| **当前主线（Step 2.1 ~ Step 6）可吸收** | **测试级反馈与精准复现命令** | 增强 `scripts/verify_levels_cli.py`，门禁失败时除摘要外直接输出失败测试项与一条本地精准重跑命令（`RUN LOCALLY`），缩短人与 AI 修 Bug 反馈环。 | 零新增外部依赖，保持纯 Python 3。 |
| **当前主线（Step 3.1）可吸收** | **Linux Runner 缓存卷与镜像锁定** | 在现有稳定版 `@dagger.io/dagger@0.21.3` 上，为 `runner/dagger/linux-package.ts` 补齐基础镜像 `@sha256` 固定与命名 `CacheVolume`（加速重复封包与 `lsapctl` 构建）。 | **不升级 Dagger 1.0 Beta**，不引入 Beta 通道兼容风险。 |
| **后续阶段 A（待 Dagger 1.0 GA 正式发布后）** | **内网自建远程 Dagger Engine 对照实验** | 在内网 Linux 机部署自托管远程 Dagger Engine（不绑定 Dagger Cloud），选取最慢、AI 高频提交的 Go 仓库（如 `lsap-server` / `vela/conductor`）做首次/缓存命中/单测复跑对照实测，达标后再评估推广。 | 必须以实测耗时和缓存命中率为准；不替代 Vela 控制面与 Windows Inno Setup 打包。 |
| **后续阶段 B（研发内环独立立项）** | **轻量团队 Super-Agent（去 n8n）** | 落地中心化 `devops/ci-library` 模板 + 极薄独立 Router（GitLab Webhook + 钉钉 Stream 长连接）+ 复用 Linux Docker Runner / 自建 Dagger Engine 作为隔离修复 Worker（独立 Developer Bot、单 MR 2 次熔断、信任根审批）。 | 与 Vela 交付外环严格解耦；不在 Vela 发布链路中引入非确定性 LLM 决策。 |
