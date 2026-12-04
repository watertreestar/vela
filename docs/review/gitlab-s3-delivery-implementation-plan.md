# GitLab + S3 产品交付落地方案

> **历史实施清单**：本文保留原 Phase 工作记录，不是连续开发授权。2026-12-04 已确认组件输入和最终包均支持 Astrum / S3、历史不动、Vela 拉取清单回收；下文单 S3 范围、登记回调与迁移设想不再作为实现依据。当前行为契约见[详细需求 5.2 节](../requirements/release-and-gitlab-hub.ai-spec.md#52-文件制品双后端astrum-raw--s3-raw-file)，切片与验收以该文第 6 节和[架构总览](../plan/product-release-and-gitlab-hub-architecture.md)为准。

## 1. 状态、决策与范围

- 状态：**方向已确认、分阶段待实施**。本文不是能力已交付或生产验收通过的声明。
- 源码检查基线：`7bafa06`。本轮仅编写方案，未修改业务代码、未连接外部服务。
- 用户已确认：Vela 不负责组件源码编译，但允许产品组装；同时支持消费已有组件和触发 GitLab 构建；外部组件来源首期优先 S3，后续支持 GitLab Registry 等；最终制品由 Vela 管理，物理存储支持本地或外部 S3。
- 推荐执行顺序：已有 S3 组件组装闭环 → 组件目录与来源追溯 → GitLab 按需构建 → 保留/迁移/恢复 → 其它制品 Provider。
- 实施规则见 [AGENTS.md](../../AGENTS.md)。已识别风险见 [架构审查](../plan/reviews/architecture-requirements-review-2026-10-11.md)。

### 核心定位

**GitLab 是组件源码构建执行入口；外部仓库保存组件；Vela 是产品交付控制面并执行有限组装。**“Vela 管理制品”与“制品放外部 S3”不冲突，管理权不等于物理存储位置。

本期不建设通用 CI、任意代码执行平台、通用 DAG 引擎或完整制品仓库产品；不替代 GitLab Runner，不隐式克隆组件源码编译。保留现有 Nomad/Dagger/Windows 组装基础，不因本方案立即更换执行引擎。签名可作为受控组装步骤，其生产密钥与信任链需独立验收。

## 2. 当前事实与缺口

| 经源码确认的基础 | 位置 | 落地缺口 |
| --- | --- | --- |
| `managed/sourceRef` 解析为具体组件来源 | `conductor/internal/artifact/store.go:ResolveArtifactSource`、`products/source-bindings.json` | 产品逻辑来源应继续与部署 Provider 解耦 |
| 现有 S3 绑定含版本路径和通配符 | `products/source-bindings.json` | 通配符只能用于发现；最终必须锁定唯一精确对象和摘要，歧义失败 |
| 本地/S3 上传、读取、下载、删除 | `conductor/internal/artifact/store.go` | 当前操作按 Store 当前 backend 和 ID 定位，不足以表达跨配置历史存储位置 |
| Artifact Manager 有当前存储配置与热切换 | `conductor/internal/artifact/manager.go` | 需要按制品固定 Provider/位置路由，而非永远使用当前默认存储 |
| UploadRecord 已有 Build/attempt/Runner、摘要、大小、URI | `conductor/internal/domain/types.go:UploadRecord` | 缺显式 Provider/位置绑定，应优先演进现有记录，避免建立第二套重复制品真相 |
| 已有 GitLab 来源、Pipeline 触发/webhook、BuildLock 和发布门禁 | [GitLab 设计](../gitlab-component-integration.md) | 专用组件准备请求、S3 产出协议和可靠恢复仍需设计/测试 |

合理推测：直接切换当前存储设置可能让历史制品操作落到错误位置；应以切换前后集成测试确认，不宣称本轮已复现。对象 versioning、Object Lock、GitLab 权限与生产拓扑尚未验证。

## 3. 职责与端到端流程

```text
模式 A：已有 S3 组件 ─────────────────────┐
                                       │
模式 B：Vela 创建组件构建请求             │
       → GitLab CI 编译/测试             │
       → 上传 S3 + 登记产出 ─────────────┤
                                       ▼
                         解析、校验、准备精确组件
                                       │
                          固定 BuildLock → 审批
                                       │
                          Vela 组装、上传、验证
                                       │
                          Preview → Release Gate
                                       │
                        Vela 制品目录和发布管理
                          本地或外部 S3 保存字节
```

- GitLab：源代码、commit、Pipeline/Job 执行事实。
- 组件仓库：组件字节及仓库生命周期；GitLab CI 写入，Vela 默认只读。
- Vela：组件目录、构建请求、版本组合、BuildLock、交付审批、组装、输出验证与发布记录。
- 最终制品存储：Vela 受控读写；与组件来源独立配置。可以共用 S3 服务，但需隔离 bucket/prefix 和权限。
- 数据库：存元数据、状态和证据关联，不保存大型安装包字节。

**BuildLock 固定前可准备组件，固定后禁止替换输入。**用户改变组件选择时创建新计划/锁。触发源码构建的授权与交付审批是不同语义；若需先审批 CI 成本，单独设置构建授权，不能用未准备齐全的锁冒充最终交付审批。

## 4. 目标模型与约束（拟新增/演进，非当前 API 承诺）

### 4.1 Provider 与位置

- `StorageProvider`：稳定 ID、类型、配置修订、能力、Secret Reference、启用/只读/退役状态；凭据不进入 Manifest、BuildLock 或前端。
- 组件来源绑定与最终输出默认 Provider 分开。首期可继续文件绑定输入配置，不必同时开发完整 Provider 管理后台。
- 基础能力为解析/流式读取/校验；上传、浏览、复制、保留、原生晋升均按能力声明，不强求所有仓库实现。
- 修改 endpoint、bucket、根目录等位置语义时创建新 Provider/位置修订；凭据轮换不得改变历史物理定位。
- 退役 Provider 有引用时禁止直接删除，默认输出切换只影响新任务。

### 4.2 组件身份与目录

- `ComponentVersion`：组件 ID、版本、平台、Provider/稳定坐标、SHA-256、大小、可选 GitLab project/commit/pipeline/job 和证据引用。
- 同组件版本/平台出现不同摘要时返回冲突，不静默覆盖；替代版本必须有显式新身份。
- S3 位置记录 bucket/key、可用时的 versionId 和 SHA-256。ETag 不普遍等于 SHA-256；预签名 URL 不是长期身份。
- 有 versionId 时必须按该版本读取；无 versioning 时按精确 key 读取并验证摘要，发现覆盖即失败。缺少源端不可变保证时，不能承诺未来一定可重组装。
- S3 列目录只用于发现，不以“最新对象”决定交付输入。源文件夹通配符解析到多个候选时失败，不静默任选。

### 4.3 准备与执行

- `DeliveryPlan`：可变的产品组件选择及准备进度；独立于不可变 BuildLock。已有制品路径可即时准备完成，不强制用户多一步操作。
- `ComponentBuildRequest`：独立于组装 Build，绑定组件、GitLab 项目、精确 commit、受控构建参数、请求幂等键、Pipeline 和产出。
- 复用现有 Build/attempt 表示产品组装。组件构建重试、组装重试分开；修改输入生成新锁，不在 retry 时解析 latest。
- BuildLock 保存精确组件与来源身份；草稿解析结果与最终快照必须区分。审批绑定已固定快照。

### 4.4 最终制品

优先演进 `UploadRecord`：增加明确的 Provider/位置关联，保留 Build/attempt、SHA-256、大小、下载策略等现有字段；是否拆分数据库表在 Phase 1 设计检查点决定，不建立两份独立可修改的输出身份。

- 单次 attempt 固定输出目标及其位置修订，配置切换不得使 final/checksum 分流。
- 输出状态：待上传/已存储/已验证/可发布；存储成功不等于发布成功。
- 读取、验证、删除、下载均按记录中的位置路由。校验和、最终包及发布证据保留各自关联。
- 下载先经 Vela 鉴权，再代理或签发短时 URL；可撤销性与 URL 有效期需明确，生产默认不公开 bucket。
- 首期经 Conductor 代理上传/下载，限制请求体、临时磁盘、并发与超时并采用流式哈希；若需要直传 S3，后续单独实现受限授权、完成确认和服务端验证，不直接发通用凭据给 Runner。

## 5. 分阶段工作包与验收门槛

### Phase 0：基础风险门槛

**目标**：不把已有缺陷带进新交付闭环。

- 明确公开 API allowlist，业务读取和构建/登记/存储修改有角色权限；认证关闭模式仅用于明确的本地环境。
- 修复组装 retry 的旧输出/验证状态混用，保留历史 attempt 证据。
- 协调 capability TTL 与排队/组装/上传窗口，验证取消 fencing；不以永久 token 规避生命周期设计。
- 确认 Manifest 权威来源，避免 PostgreSQL 启动 seed 覆盖后台编辑；有歧义前不改默认产品治理行为。
- 新 Provider/位置/登记接口必须先做鉴权与负面测试。

**验收**：匿名读取、并发输出绑定、上传后失败重试、过期凭证、取消后上传均有回归测试。未确认的 seed 策略单独阻塞治理变更，不阻塞独立的只读检查。

### Phase 1：已有 S3 组件 → Vela 组装 → 本地/S3 输出

1. 分离组件输入配置与最终输出配置；保留 `managed/sourceRef` 和现有构建入口。
2. 解析精确 S3 对象、摘要、大小及可用 versionId；下载再次校验，不允许锁定后重新解析通配符。
3. 引入 Provider/历史位置定位，演进 UploadRecord 和输出存储路由；任务创建/派发时固定输出目标。
4. 本地与 S3 均实现上传、验证、授权下载，按记录精确操作，不扫描 prefix 后任选对象。
5. Studio 在现有紧凑 Ant Design 工作区展示来源、精确输入、输出位置与验证状态；不更换 UI 库。
6. 同步领域模型、存储、OpenAPI/Schema、Runner 契约和操作文档。

**验收场景**：
- 相同产品分别从 S3 读取组件并输出到本地、另一 S3 bucket/endpoint。
- 输入与输出使用不同凭据；输入只读，组装 Runner 不持有通用 S3/GitLab 管理凭据。
- 切换默认输出后旧制品仍可读取、验证、授权下载；执行中的 final/checksum 仍落原目标。
- 源对象覆盖/删除、多个候选、错误摘要、上传中断、数据库登记失败、对象存储不可用均可解释并可清理。
- 大文件流式处理、请求上限与临时文件回收有测试；至少一次真实 S3-compatible 隔离环境验收，fixture 不替代 live。

**完成门槛**：此阶段可独立交付，不依赖组件目录、GitLab 按需构建或通用工作流。

### Phase 2：组件版本目录与来源追溯

1. 定义版本化组件产出清单 JSON Schema，包含组件版本/平台、S3 坐标、SHA-256/size、可选 GitLab 来源与证据。
2. 建立登记、查询与验证流程；支持已有组件人工登记和批量导入，Python 3 工具输出 dry-run/冲突报告。
3. 区分声明值、已校验值与可信来源等级；不因上传者填了 pipelineId 就标记“GitLab 已验证”。
4. 同版本不同内容冲突，重放同一登记幂等；组件记录固定后不允许改坐标。
5. Studio 支持按组件/版本/平台选择，生成与 Phase 1 相同的精确锁；保留旧 sourceRef 兼容入口。

**验收**：重复登记不产生重复版本；冲突、缺失对象、摘要不符被拒绝；人工来源与 GitLab 来源可区分；清单导入与已有直接来源得到等价锁定身份。

### Phase 3：Vela 触发 GitLab 构建并回收 S3 产出

1. 引入专用 ComponentBuildRequest；允许受控项目、ref/commit 和构建参数，不提供任意脚本入口。
2. 验证所提交 ref 与实际 Pipeline commit 一致；移动 branch/tag 不得悄悄改变准备目标。
3. 触发后记录精确 Pipeline；传递请求关联标识。网络超时进入 `submission_unknown` 等待协调，不立即盲重试。
4. GitLab CI 上传 S3，再提交 Phase 2 清单；登记凭证短期、范围绑定请求/项目/允许对象前缀，拒绝自报身份冒用。
5. webhook 加速、定时轮询补偿、数据库持久化接管；记录待确认、运行、等待产出、验证、成功/失败/取消等有限状态。
6. Pipeline success 与产出验证均满足后，计划才准备完成；Pipeline failure 不因存在对象被视为成功。
7. 组件准备完成再固定 BuildLock，进入现有审批/组装链路。仅重试失败组件，不重建全部组件。

**验收**：触发超时、重复提交/回调、服务重启、乱序 webhook、Pipeline 成功但无产出、错误 commit、CI 自报摘要错误、取消后迟到产出均有测试。真实 GitLab + S3 跑通“按需构建 → 审批 → Vela 组装 → 最终包下载”。

**限制**：若所用 GitLab 接口无法提供服务端幂等触发，必须保留不确定状态与人工/查询协调，不能宣称 exactly-once。

### Phase 4：正式发布保留、迁移与失败恢复

- 发布前评估源组件与最终包的保留保证。不满足长期交付要求时，按策略复制到指定交付仓库，重新验证后记录新位置与来源关系。
- 明确策略是仅保留最终包，还是同时保留可重组装的组件；不默认永久复制全部 CI 产物。
- 引入显式迁移任务：复制 → 校验 → 切换位置 → 留存原位置 → 经授权清理，失败不破坏原读取。
- 上传对象与数据库无跨系统事务：使用暂存/待确认记录、幂等完成及孤儿协调；清理按精确对象/版本进行，不按宽前缀误删。
- Object Lock/版本保留与业务删除冲突时展示真实状态，不伪报已删除；制品保留与审计归档策略分开。
- 数据库备份和对象备份成套演练；无共享存储的本地模式不承诺多实例可用性。

**验收**：复制/登记任一步骤失败均可恢复；原仓库不可用、源被清理、保留期阻止删除、恢复到新实例、默认 Provider 切换均可验证。迁移完成前不得清理唯一有效副本。

### Phase 5：扩展其它制品 Provider

- 分别接入 GitLab Generic Package 和 Container Registry，不能把二者当一种存储协议。
- 复用组件目录、BuildLock、构建请求和发布模型；镜像使用 repository/digest/platform，文件使用精确坐标/SHA-256。
- Job Artifact 继续作为临时候选，正式发布遵守现有门禁和长期保留策略。
- 以统一契约测试验收 Provider 能力；不支持的功能显式报错，不伪装支持原生晋升/保留。

**验收**：同一产品逻辑来源切换 Provider 不修改产品业务定义；锁定身份仍可追溯；缺失能力在执行前被识别。可信签名/漏洞扫描单独接可信 verifier/scanner，不把 policy=pass 字段当扫描证据。

## 6. API、存储与代码落点

以下是实现边界，不预先承诺具体 URL 或类型命名：

| 领域 | 落点 | 工作 |
| --- | --- | --- |
| 数据模型 | `conductor/internal/domain/types.go` | Provider/位置、组件登记、准备请求、UploadRecord 演进 |
| 持久化 | `conductor/internal/store/` | JSON/PG 双实现、迁移、原子 claim、唯一约束、状态条件更新 |
| 制品适配 | `conductor/internal/artifact/` | 拆输入/输出路由、精确 S3 定位、流式校验与能力声明 |
| API | `conductor/internal/api/` | 权限、登记/查询、准备与外部执行请求；按领域新增文件而非继续堆入 server.go |
| GitLab | 现有 GitLab Provider/API 集成 | 请求关联、Pipeline 核验、webhook/轮询协调 |
| 组装 | `runner/`、现有调度代码 | 消费固定锁、attempt 输出固定、超时/恢复，不增加源码 CI |
| Studio | `studio/` | 已有组件/按需构建选择、准备状态、来源与输出位置、失败恢复入口 |
| 契约 | `docs/openapi.yaml`、相关 Schema/说明 | 与每批实现同步，区分已交付与计划 |

工作包顺序：数据契约和迁移测试 → 核心逻辑/负面测试 → API 与权限 → Runner → Studio → 集成验收 → 文档及检查点。生产默认变更必须有显式发布说明。

## 7. 兼容、迁移与回滚

1. 现有 `managed/sourceRef`、Upload ID、BuildLock 和下载入口保持兼容；新记录写完整 Provider/位置，旧记录走受限兼容解析。
2. 为现有环境生成明确的 legacy Provider。旧 URI 不含 endpoint 时不可仅凭 URI 推断历史位置；结合实际配置、对象存在性和摘要生成 dry-run 映射，未知项报告并阻止静默迁移。
3. 数据结构先做可选字段的增量迁移，再回填并切换读取。采用版本化迁移记录，不仅依赖 `CREATE TABLE IF NOT EXISTS`。
4. 回滚前检查旧版本是否能理解新 Provider 记录；不能理解时冻结相关写入并保留兼容读取版本，不承诺任意降级。
5. Provider 切换不隐式迁移历史，删除 Provider 不删除对象，迁移任务完成也不自动删除旧副本。
6. 新流程用开关分阶段开放；关闭新触发应停止创建新请求，已有任务仍能完成或被显式取消。

## 8. 安全、可靠性与维护成本

- 组件读取、CI 上传、最终包写入、生命周期清理使用不同最小权限；生产 bucket 不默认自动创建或公开。
- 首期凭据经现有 Secret Backend 服务端解析；构建清单、变量、日志不得携带凭据或长期签名 URL。
- Provider 地址由管理员配置，防止任意地址下载、路径越界和请求身份冒用；部署网段访问规则按实际环境确认。
- 所有外部动作按至少一次/不确定结果建模；原子 claim、租约、执行 ID、幂等键和补偿轮询优先于新增消息总线。
- 输出、通知投递、Pipeline 执行使用各自状态词汇，通过明确映射衔接，不共用含糊的 sent/succeeded。
- 监控至少覆盖准备耗时、未确认触发、轮询滞后、验证失败、孤儿对象、Provider 不可用和制品过期。
- 保持双存储实现需付出测试成本；JSON 仅本地用途，生产 PostgreSQL 不据此自动获得 HA。先有规模指标再优化队列/扫描和直传。
- Phase 1–3 是核心交付闭环；Phase 4 的生产最低保留/恢复能力不能因编号靠后而省略，但完整迁移后台可后置。不得在前期承诺尚未实现的灾备 SLA。

## 9. 验证与发布要求

每阶段重跑相关 Go test/vet、Runner Bun 测试、Studio 单元/构建与必要浏览器回归、Python 工具测试；新增针对性失败测试，不以已有全绿替代新契约覆盖。

集成测试矩阵至少覆盖：本地输出/S3 输出、不同输入输出 Provider、对象 versioning 开/关、配置切换、重复/并发请求、中断恢复、错误权限、大文件与存储故障。MinIO/RustFS/AWS S3 的支持以各自实际验收为准，不以“S3-compatible”宣称全部行为一致。

真实外部测试仅在授权隔离环境进行，临时对象可识别并按明确范围清理；保存脱敏命令、版本、运行标识与结果。fixture、历史 live 与当前 live 分别记录。

每个数据模型/核心逻辑/测试验收检查点提交 `[WIP]`，只提交本任务文件；不未经授权重写他人历史。

## 10. 开工前需补齐的环境与产品决定

不再重复已确认的产品方向，以下信息仅在相应工作包前确认，不擅自采用生产默认值：

- Phase 0：匿名只读政策、Manifest 最终权威、部署同源/跨域边界。
- Phase 1：测试 S3 类型/endpoint、bucket/prefix、TLS/region/path-style、Secret Reference、versioning；本地输出根目录与持久卷；最大包体、并发与排队/执行窗口。
- Phase 2：组件命名/版本/平台规范、允许的登记主体、历史数据导入范围。
- Phase 3：GitLab 版本/项目 allowlist、CI 模板、认证方式、网络可达性、构建授权策略、请求结果回收方式。
- Phase 4：最终包及组件保留期、是否保证重组装、RPO/RTO、备份与清理责任；是否强制 Object Lock/签名/扫描。

**当前暂停新增业务实现，先评审架构设计与协议；原工作包顺序不再作为自动连续开发授权。**
