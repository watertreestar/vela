# Vela 后续开发需求文档（精简版 · 给人看）

> **文档角色**：需求对齐与验收权威摘要（面向产品、测试、研发与发布负责人）  
> **配套详细规范**：[release-and-gitlab-hub.ai-spec.md](file:///C:/Users/Administrator/gearlic/vela/docs/requirements/release-and-gitlab-hub.ai-spec.md)（面向 AI 与研发执行的字段、权限、状态机与异常边界全量规范）  
> **架构总览**：[product-release-and-gitlab-hub-architecture.md](file:///C:/Users/Administrator/gearlic/vela/docs/plan/product-release-and-gitlab-hub-architecture.md)  
> **当前里程碑：Milestone MVP（MVP 交付外环已闭环 · 2026-12-06，Windows 生产可信签名经用户确认暂缓）**。Phase 1 至 13 的代码、本地契约、Studio 收口与 UI 一致性、隔离专项及单部署端到端集成闭环 live 已全部完成。**Windows 生产可信代码签名暂缓**（当前无正式签名证书/签名代码，架构与 Runner 接口已就绪，具备证书后可直接启用）。后续里程碑为 Milestone A（远程 Dagger Engine 实验）与 Milestone B（受控研发内环），均未开始。
> **验收证据边界（2026-12-06）**：最新 HEAD 累计 `verify_cli.py check --suite e2e`（static + unit + e2e）**18/18 全部通过**（`.tmp/mvp-final-e2e-report.json`）；**单部署端到端 MVP 隔离集成 live 87/87 断言全部通过**（`.tmp/mvp-integrated-live-20261206/receipt.json`），在单一 Conductor + 单一 PG18 中完整串通真实 GitLab CE/Runner、RustFS 输入与 Object Lock (`GOVERNANCE`+`LegalHold=ON`) 输出、Nomad 1.9.6 Windows (`raw_exec`+ACL)、Bun Runner + Inno Setup 7、双角色文档 + 409 冲突、三次重封包、Webhook/签名钉钉双路由通知、独立 Admin 终审、公有/令牌通道下载、通道回滚、签名证据归档与重启持久化，并独立核验远端/本机零残留。其余独立隔离 live 专项（Keycloak HTTPS Code/PKCE + Studio 浏览器回调、Nomad Linux ACL/mTLS、双 OCI Basic/Bearer 跨源、GitLab 项目中心与并发去重 50 项、GitLab CE/RustFS 三类 IAM 隔离 83 项、Astrum ACL 与四组合矩阵 81 项、多目标局部重试 35 项）均保留各自原始回执与边界。Windows 生产可信签名经确认暂缓；初始历史报告原样保留。完整明细见 [总进度](../../plans.md#补充-live-专项证据2026-12-05)。

---

## 一、核心目标与边界

Vela 负责打通**“构建观测 → 单组件自助获取 → 整包组装 → QA 回归验收 → 双轨发布治理 → 通道分发回滚”**的交付外环，具体包含两大主线：

1. **主线 A：产品双轨发布与受控重封包（ProductRelease + BuildLock Repackage + ChannelPointer）**
   - QA 回归测试与产品/研发撰写发布文档**双轨并行**，互不阻塞；
   - 文档定稿且 QA 候选包验收绑定后，通过**受控 `BuildLock Repackage`** 把只读发布说明打进安装包（Windows `.exe` 安装向导 + 安装目录、Linux `.tar.gz` 根目录），**严格复用源 QA Build 的 `BuildLock`**，不重新拉取或解析上游组件，确保业务二进制 100% 不可变；
   - 封包冒烟通过后，按通道策略原子切换 `ChannelPointer(productId, target, channel)`，支持秒级回滚；
   - **彻底取代旧的 `validate-preview` / `publish` 流程**，不再维护两套并行的发布模型。
2. **主线 B：Vela GitLab 项目中心与多后端单组件制品中心**
   - 统一纳管内网 GitLab 项目，在 Vela 内直接查看 Pipeline/Job 状态、日志尾部、按规则发起/取消/重试构建，并实现终态钉钉/站内通知；
   - **文件制品与容器镜像分开管理**：
     - **通用二进制/压缩包组件**支持 **Astrum hosted raw 仓库 / S3 兼容存储 + Vela `ComponentVersion` 目录**。GitLab 只负责源码和 CI，CI 将组件文件和产出清单上传至约定位置，Vela 按请求绑定的精确位置拉取清单，核对 GitLab 运行事实及真实文件大小、SHA-256 后收录。CI 不持有 Vela 登记令牌，不能直接把组件标为可交付；
     - **Vela 最终安装包与校验和**同样支持 Astrum / S3，由 Conductor 接收 Runner 上传并写入派发时固定的输出仓库，沿用 Vela 下载鉴权、QA、发布与回滚规则。输入只读身份与输出写入身份分离，不因使用相同后端而共用权限；
     - **Docker / OCI 容器镜像**采用可插拔 **多 OCI Registry Provider**（基于标准 OCI Distribution v2，支持纳管 **Harbor、Zot、Docker Registry v2、Nexus Docker** 及兼容的 GitLab Registry），按 `providerId` 选择与独立凭据隔离；
   - Registry 与认证站点分离时，管理员须显式配置可信 HTTPS 认证 origin；默认不向跨源地址发送仓库凭据。产品模板在创建候选包时随 BuildLock 固定内容，发布重封包不读取后续修改的模板文件。
   - 测试人员可在 Vela 一站式检索并下载单组件产物（附带 SHA-256 校验）；
   - **历史保持原样**：既有 GitLab Packages / Job Artifacts、本地/S3 文件及其记录、BuildLock、下载权限和保留策略不因本次切换而改变，不自动搬迁、补写位置或删除。新文件制品不再以 GitLab Packages / Job Artifacts 为上传目标，历史仍按原记录和既有能力读取；
   - **明确不做**：
     - Vela 不直接 SSH 登录或推送到测试服务器，只提供受控产物下载与校验；
     - **研发内环 Super-Agent 属于 Milestone B**，不进入 Milestone MVP 的 Vela 控制面。

---

## 二、已锁定的 10 项关键业务决策

| # | 决策主题 | 已确认口径 |
|---|---|---|
| **1** | 角色体系 | **5 个用户角色 + 1 个系统角色**：`admin`、`operator`（兼研发）、`qa`、`product`、`viewer` + `runner`；OIDC 同步扩展 `qaRole`、`productRole` 映射。 |
| **2** | 文档定稿规则 | **产品 + 研发双签自动定稿**：产品勾选 `productNotes.confirmed` 且研发勾选 `engineeringNotes.confirmed` → 自动进入 `docsStatus = approved`（仅一方确认时为 `pending_review`）。发布前任何一方修改内容会重置确认态。 |
| **3** | Repackage 触发与重试 | 全轨就绪后**一键手动触发**（MVP 不实现 `autoRepackage` 自动触发开关，确保封包动作显式受控）；多平台发布若单平台失败，支持**仅重试失败的 target**，不重跑已成功平台。 |
| **4** | 通道放行与职责分离 | `beta` / `rc`：Repackage 冒烟通过后，由 `qa` / `operator` / `admin` 一键原子切指针。<br>`stable`：进入终审，开启认证时强制 `admin` 签发且满足 **职责分离（`终审人 != 创建人` 且 `终审人 != QA 验收人`）**。 |
| **5** | 跨通道晋升与发布后修订 | 同一版本跨通道（`beta` → `rc` → `stable`）独立建单，支持**从已有发布单克隆文案与已绑定 QA Build**；同 `(productId, version, channel)` 存在未终结单据时禁止重复建单。已发布后支持：**① 仅修订在线展示文案**（留痕，不动包）；**② 显式触发文档修订重封包**（生成新不可变 Build + 原子刷新指针，不覆写旧字节）。 |
| **6** | 组件漂移基线 | 研发填写 `engineeringNotes` 时**不强制关联**参考 Build；未关联则 `driftStatus = none`。若主动关联了基线且绑定 Build 组件指纹不一致，则标为 `drift_detected`，由 `operator` / `admin` 复核确认后方可封包。 |
| **7** | 候选包审批与旧流程收口 | 产品 Manifest 支持 `candidateApprovalRequired`（**默认 `false`**，候选包生成 BuildLock 后直进 `queued`）；开启时保留人工审批。Milestone MVP Phase 5 完成新发布链路后统一移除旧 `validate-preview` / `publish` 入口及调用方，不提前破坏可用流程。 |
| **8** | 产物下载与通道分发鉴权 | 新单组件从 Astrum / S3 的已核验目录代理下载并提供 SHA-256，历史 GitLab / 本地 / S3 读取保持不变；不做 SSH 部署。最终安装包同样经 Vela 授权下载，通道策略仍为 **`platform`（登录 `viewer+`）/ `token`（只读分发令牌）/ `public`（公开只读）**，仓库凭据不下发给用户或 Runner。 |
| **9** | 文件制品双后端与清单回收 | **组件输入、最终安装包均支持 Astrum raw / S3 raw file**，输入、输出仓库及凭据独立。CI 先上传组件，最后上传清单；Vela 按持久化请求拉取清单、核对 GitLab 来源和真实字节，不开放 CI `register` 回调。存储位置随记录固定，默认仓库切换不改历史；OCI 镜像仍使用标准 Registry v2 Provider，不混用 raw 文件协议。 |
| **10** | 内环 Super-Agent 排期 | **Milestone B** 独立建设，不能把 LLM 推理决策耦合进 Milestone MVP 的发布放行链路。 |

发布和进入终审的站内通知及唯一“通知 × 路由”投递意图与状态同事务保存，重启/轮询恢复未发送项。外部通知只做持久化 at-most-once 发送尝试；发送中崩溃或结果不明显示 `delivery_unknown`，不自动重发、不承诺 exactly-once，发布本身及站内提醒不受外部通知失败影响。

---

## 三、核心业务流程图

```mermaid
flowchart LR
  subgraph Hub["主线 B：GitLab 项目中心与多 Registry 制品目录"]
    P1["纳管 GitLab 项目\n配置独立 Astrum / S3 输入、输出仓库"] --> P2["发起/观测 Pipeline + 终态通知"]
    P2 --> P3["CI 上传组件后上传清单至 Astrum / S3\nVela 精确拉取 + GitLab 来源及字节核验"]
    P2 --> P4["CI 推镜像至 Harbor / Zot / Nexus 等 OCI Registry\n(Vela 锁定 @sha256 digest)"]
    P3 --> P5["单组件产物自助检索/下载\nComponentVersion；历史来源按原记录读取"]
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
    J --> F["最终包 + checksum\n写入固定的 Astrum / S3 输出位置"] --> S --> C
  end

  P5 -.->|"通用组件输入"| B1
  P4 -.->|"容器镜像输入"| B1
```

---

## 四、角色职责一览

| 角色 | 典型人员 | 允许执行的核心操作 | 明确禁止 |
|---|---|---|---|
| **qa** | 测试工程师 | 创建/重试/取消候选构建、标记 QA 验收资格、创建 `ProductRelease`、绑定/解绑 QA Build、触发/重试 Repackage、发布 `beta/rc`、在项目中心触发受控组件构建、查看清单核验结果并下载 Astrum / S3 及允许的历史产物 | 修改 `productNotes`/`engineeringNotes`、发布 `stable`、回滚 `stable`、修改全局系统设置 |
| **product** | 产品经理 | 编辑并确认 `ProductRelease.productNotes`、发布后在线修订 `productNotes`、查看构建/发布单/通道 | 创建/修改构建、绑定产物、触发 Repackage、切通道指针 |
| **operator** | 研发/运维工程师 | 编辑并确认 `ProductRelease.engineeringNotes`、确认组件漂移、管理产品 Manifest/Overlay、触发/管理候选构建与 Repackage、发布 `beta/rc`、项目中心触发与下载 | 修改 `productNotes`、发布 `stable`、修改安全/存储/OIDC 全局设置 |
| **admin** | 平台管理员 | 全部操作 + `stable` 终审签发（受 SoD 约束）+ 任意通道回滚 + 通道访问策略配置 + 纳管项目与全局配置 | 在开启认证时对自己创建或自己验收的 `stable` 单据自批自发 |
| **viewer** | 只读成员 | 查看产品、构建、发布单、通道、审计、Pipeline 与单组件目录，下载允许的制品 | 任何写操作 |
| **runner** | 构建执行器 | 领取任务、回传心跳/日志、上传成品与校验和 | 任何控制面管理、审批或发布操作 |

---

## 五、Milestone MVP：进行中的交付外环

规划只使用 **Milestone / Phase** 两层。Milestone 表示独立业务成果，Phase 表示该里程碑内可独立提交、验证与回滚的交付范围。Phase 使用连续整数，不再并行维护其它阶段编号。历史提交和原始报告保留原文，其结果按检查名称引用。

| Phase | 交付范围 | 当前状态 | 验收要求 |
|---|---|---|---|
| **Phase 1** | 严格 TypeScript、自动验收入口及工程规范 | 已实现 | static + unit |
| **Phase 2** | 发布域模型、PostgreSQL / JSONStore、RetentionHold 与原子发布存储底座 | 已实现 | static + unit，含并发契约 |
| **Phase 3** | `qa` / `product` 角色、静态令牌、OIDC 映射、Studio 权限及 `candidateApprovalRequired` | 已实现；真实 HTTPS Code/PKCE 三角色及会话撤销的 27 项断言通过；Studio 实际回调、qa 角色、受保护 API 与退出撤销通过，浏览器专项限 loopback HTTP/SSH | static + unit + e2e；真实浏览器核查 |
| **Phase 4** | QA 资格标记、发布单建单/克隆/查询、产品与研发文档独立修订及双签 | 已实现，本地契约及 PostgreSQL 事务专项通过 | static + unit；权限、Hold、乐观锁及并发负面场景 |
| **Phase 5** | 绑定/漂移确认、重封包调度与局部重试、SoD 发布、文案修订、通道策略/分发/回滚及旧发布入口收口 | 已实现；真实 API/Runner 发布、两条 stable SoD 拒绝、历史包回滚及 Linux/Windows 失败目标局部重试专项通过；完整调度/外部存储部署仍待验收 | static + unit；原子性、权限及恢复契约 |
| **Phase 6** | Runner 锁定重封包、五文件发布文档、跨平台组件过滤、模板渲染、签名与冒烟回传 | 已实现，本地协议/包内容契约及真实 Windows 安装链路通过；Windows 生产可信签名暂缓（当前无签名证书） | static + unit + e2e；正式签名暂缓 |
| **Phase 7** | 纳管 GitLab 项目、Pipeline/Job 观测与受控触发、Webhook/轮询补偿、终态通知 | 已实现；真实 GitLab CE/Runner/PG18 项目中心、并发 Webhook+轮询去重、纯轮询补偿及 Webhook/签名钉钉双路由专项（50 项断言）通过 | static + unit；真实 GitLab/PG18/通知去重专项通过 |
| **Phase 8** | Astrum / S3 持久化组件请求、清单回收、来源/字节核验及不可变目录 | 已实现；真实 GitLab CE/RustFS 组件交付（83 项断言）及真实 Astrum ACL 三角色隔离/原始浏览通过 | static + unit；真实 S3 IAM 与 Astrum ACL 均已实测 |
| **Phase 9** | 多 OCI Registry Provider 与标准 `oci-image` digest 锁定，保留旧 GitLab 来源读取 | 已实现；双 HTTPS/Basic Registry 的 52 项及真实 Bearer/跨源认证的 39 项断言通过，含凭据隔离与 tag 漂移后锁定交付；不代表仓库角色最小权限或 Nomad/Runner 打包 | static + unit；Bearer 挑战、白名单及凭据隔离 |
| **Phase 10** | Astrum / S3 最终包输出、固定 Provider、切换/重启恢复与历史读取 | 已实现；真实 Astrum/RustFS 四组合及 PG18 重启历史 Provider 懒恢复（81 项断言）通过 | static + unit + e2e；真实四组合与懒恢复专项通过 |
| **Phase 11** | Studio 双轨发布工作台、QA 验收、通道看板与回滚 | 已实现并收口：补齐通道分发下载/端点入口、旧 Preview 文案收口及全站 UI 一致性修正；单测/Playwright/桌面及 390px 浏览器通过 | static + unit + e2e；桌面/手机与真实浏览器核查 |
| **Phase 12** | Studio GitLab 项目中心、组件目录/原始浏览、独立输入输出配置与 OCI 管理/选型 | 已实现并收口：补齐「原始存储」只读未核验浏览页签与全站 UI 一致性修正；单测/Playwright/桌面及 390px 浏览器通过 | static + unit + e2e；核验目录与原始浏览严格分离 |
| **Phase 13** | CI 模板、发布证据归档整合及隔离环境验收 | 已达成 MVP 范围闭环（Windows 生产可信签名经用户确认暂缓）：最新 HEAD 累计 `e2e`（18/18）通过，单部署端到端集成 live（87/87 断言，含真实 GitLab CI → RustFS → Nomad 1.9.6 + Inno Setup 7 → 双轨发布/重封包 → 双路由通知 → 回滚 → Object Lock 证据归档 → PG18 重启持久化）及各项子系统 live 专项均通过 | static + unit + e2e + live；正式签名暂缓，具备证书后补齐 |

先改需求双文档，再实现各 Phase；每个 Phase 完成后创建检查点并交付变更、纪律自查、回归影响和验收清单。用户已授权继续实施；不因命名调整改变业务范围、权限、保留与恢复要求。Milestone MVP 只有全部 Phase 达到各自验收要求后才完成。

---

## 六、统一验收口径

验收是每个 Phase 的属性，不另立开发阶段编号。统一入口为 `python scripts/verify_cli.py check --suite <static|unit|e2e|live>`。默认累计执行到指定检查集合，`--only-suite` 仅运行指定集合，不代表其它集合通过。

| 检查集合 | 保留的验收内容 |
|---|---|
| `static` | 差异空白检查、Go vet、Studio 严格类型检查、Runner 类型与打包检查、TS 棘轮、观测及告警规则 |
| `unit` | 累计 static；Go 全量与核心 race、Studio Vitest、Runner Bun、Python unittest、Fixture Golden |
| `e2e` | 累计 unit；Studio 生产构建、桌面/手机 Playwright、Nomad 生命周期与 Runner Auth 协议夹具 |
| `live` | 累计 e2e；受控隔离环境 PostgreSQL、Astrum/S3、GitLab、Nomad、OIDC、Object Lock、Windows 正式签名、保留及通知路由；未具备环境时报告阻塞，不能宣称验收完成 |

- 代码交付至少运行 unit；涉及 Runner 协议、打包产物或 Studio 页面时运行 e2e，并核查实际页面。
- 每次交付附 4 项清单：变更清单、纪律自查、回归影响、3 至 5 条覆盖正常/异常/历史回归的可复现验收项。
- 同一 Bug 连续尝试 2 次未解决即止损，汇报证据、根因和回滚方案；不顺手重构、不私自引入依赖。
- Astrum/S3 输入输出四组合须覆盖核验、上传、下载、默认切换、重启、缺清单及重复/迟到产出。历史记录和字节保持不变。
- Astrum 禁止覆盖不等于禁止删除；RetentionHold 不是仓库侧 WORM。发布及回滚引用须受外部保留策略保护，证据归档不能降级。
- live 验收的聚合器不得把 OIDC token、一次性 code/PKCE verifier、S3 密钥或 API bearer 展开到子进程命令行；仅通过对应子进程环境变量传递。日志脱敏不能代替进程参数隔离。
- Runner bearer 与执行 capability 只写 Nomad 任务身份默认可读的精确变量路径 `nomad/jobs/{jobId}/builder/package`，不使用额外 `/runner` 子路径，也不靠扩大 ACL 掩盖模板无法取密的问题。

---

## 七、后续 Milestone

| Milestone | Phase | 范围与进入条件 |
|---|---|---|
| **Milestone A：远程 Dagger Engine 实验（未开始）** | **Phase 1** | Dagger 1.0 正式 GA 且确有多 Agent 高频 CI 需求后，固定代表性 Go 仓库、隔离权限和本地对照基线。 |
| Milestone A | **Phase 2** | 部署内网自托管远程 Engine，不绑定 Dagger Cloud；测量首次、缓存命中、精准复跑、失败调试和资源占用。 |
| Milestone A | **Phase 3** | 用可复现结果决定采用或撤回；不替代 Vela 发布治理、Windows 签名和通道回滚。 |
| **Milestone B：受控研发内环（未开始）** | **Phase 1** | 明确信任根及审批边界，建立 `devops/ci-library` 受控模板与独立 Developer Bot 权限。 |
| Milestone B | **Phase 2** | 独立极薄 Router 接 GitLab Webhook 与钉钉 Stream，处理 MR 事件、去重及人工审批。 |
| Milestone B | **Phase 3** | 隔离 Worker 修复、验证并回传 MR 证据；每 MR 最多 2 次修复，超限交人，信任根变更必须审批。 |
| Milestone B | **Phase 4** | 验收权限隔离、事件重放、熔断、人工接管和信任根审批；不允许 Agent 决定 Vela 发布放行。 |

Milestone B 可复用 Linux Docker Runner，不以 Milestone A 或 Dagger 1.0 为技术前提。两个后续 Milestone 均须先完成各自需求双文档，不计入 Milestone MVP 完成度。MVP 保持 `@dagger.io/dagger@0.21.3`，不升级 Beta；精准复跑提示、命名缓存和基础镜像固定只在对应 MVP Phase 内按需实现。

## ubuntu-a 隔离项目组件验收

在 ubuntu-a 隔离项目的验收分支，操作者从制品管理创建组件构建请求，选择 api 或 web 和 Linux amd64 版本。流水线按请求上传样本与清单，Vela 核对 GitLab 来源及文件大小、摘要后收录。验收应可重复，无正式发布或对外通知。

组件构建记录或组件库可见时，存在排队、提交、构建、等待产出或核验中的请求则自动更新；不自动重新提交。成功后可按请求 ID 查看该次入库组件并清除筛选。
