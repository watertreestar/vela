# Vela 需求、功能与架构审查

## 基线与证据边界

- 审查源码基线：`f05d797`，工作区起始无未提交变更。本任务只修改规则和本报告，不修复业务代码。
- 范围：产品定义与覆盖、BuildLock、构建审批/调度/重试、Runner、制品与发布门禁、认证、PostgreSQL/JSON store、GitLab、自动化/通知、Studio、Linux 安装管理与 Windows 验收记录。
- 方法：架构级横向检查、关键实现抽样与现有测试执行。**不是逐行完整审计，也不是全部需求已验证合理的证明。**
- “已确认”指源码或本轮命令直接支持；“合理推测”指特定条件下推导的运行影响；“待确认”指产品决策或外部环境。本报告缺陷未在真实生产环境复现。
- 没有执行真实部署、安装/卸载、发布、外部通知、安全扫描或外部 IdP/Nomad/对象存储 live 验收。

## 总体判断

**核心交付分层合理，现有功能并非都已形成可靠闭环。应先补权限、配置权威来源、状态机和失败恢复，而不是继续扩大自动化引擎或通用安装器。**

值得保留：

1. 产品 Manifest → BuildLock → Runner 计划/Runtime Manifest 的分层；安装机不应重新决定组件来源。
2. 审批后调度、Preview 验证后 Release Gate、Build/attempt/Runner capability fencing 和服务端制品校验。
3. Conductor 管治理、Runner 管执行、Studio 管交互、lsapctl 管有限运行动作。
4. 服务端 GitLab Provider 凭据与 allowlist、镜像 digest 锁定、Secret Reference 而非在产品定义里直接存秘密。
5. JSON store 定位本地；生产使用 PostgreSQL 的方向。

不能直接成立的前提：有持久化记录不等于可靠队列；有行锁不等于外部动作幂等；单元测试通过不等于恢复/升级安全；镜像 policy=pass 不等于签名或漏洞扫描通过；构建成功不等于安装应用健康。

## 优先问题与建议

### R1 / P1：读取接口权限边界不一致

- **已确认**：`conductor/internal/api/server.go:215–245` 的产品、Manifest/历史、overlay、Build、BuildLock、日志等读取路由未使用 `withAuth`；`getBuild()` 直接返回 Build，`Routes()` 最外层只有 requestContext/cors。`auth.go` 的认证由显式包装触发。
- **合理推测**：API 可被非可信网络访问时，即使启用认证，也可能匿名读取客户配置、构建变量、内部来源和日志。是否含明文秘密取决于实际输入，不能断言一定泄密。
- 注意：下载接口另有 `authorizeUploadDownload()`，不能仅凭路由未包装就认定所有制品公开。
- 建议：明确公开端点 allowlist，业务读取默认 viewer/operator/admin；dry-run 也应纳入权限和资源消耗边界。
- 验收：auth-enabled 下逐路由测试匿名 401、合法角色可读、Runner 不获得运营读取权限；保留明确公共 health。
- **待确认**：是否有意允许匿名只读？若是，必须定义独立脱敏投影，不能默认返回内部 Build。

### R2 / P1：PostgreSQL 启动 seed 与后台编辑形成双权威

- **已确认**：`conductor/internal/store/postgres_store.go:49,367–395` 启动调用 seedProducts，同 ID 使用 `on conflict ... do update set manifest = excluded.manifest`。
- **合理推测**：后台编辑后重启服务，仓库 seed 可覆盖数据库当前 Manifest。这是权威来源冲突，不是简单 UI 保存问题。
- 建议：先决定 GitOps 权威或数据库权威。数据库权威时 seed 仅首次插入，后续导入显式进行并产生 revision/audit；GitOps 权威时后台编辑应走提案/提交而不是独立永久保存。
- 验收：编辑、重启、重新部署后内容与历史一致，显式同步可审计。

### R3 / P1：构建重试未隔离上一次输出绑定

- **已确认**：`server.go:997–1050,1211–1248` 重试增加 attempt/Runner 身份，但未清除 ArtifactUploadID、ChecksumUploadID 等旧输出绑定；`uploadRunnerOutput():1392` 对已有绑定拒绝再次上传。
- **合理推测**：第一次 attempt 已上传 final、随后失败或取消时，重试的新 final 会遇到“artifact already uploaded”。没有输出的早期失败不一定受影响。
- 建议：将 attempt 作为输出和验证证据的一等身份；保留旧 attempt 历史，而非混用单组字段。最小修复也需原子重置当前输出/验证状态并明确旧制品保留策略。
- 验收：final 后失败、checksum 后失败、取消后重试均能绑定新 attempt；旧证据不能用于新 Release Gate。

### R4 / P1：自动化展示状态与执行依赖状态分裂

- **已确认**：`automation_runs.go:49` 将 approval/preview_validation/release_gate 按 Build 状态投影为 succeeded；手动执行的 `automation_execute.go:90` 却读取原始 AutomationNodeRuns。
- **已确认**：`notification_dispatch.go:115` 将投递 `sent` 直接写成节点状态；自动化依赖判断要求 `succeeded`。
- **合理推测**：页面显示就绪但手动执行被阻塞；通知节点发送成功后，下游仍无法满足依赖。
- 建议：统一节点状态词汇和权威状态计算；投递状态 sent 映射到节点 succeeded，不直接复用不同领域状态。
- 验收：approval → notify、preview_validation → notify、notify → notify 的手动与自动链路状态一致。

### R5 / P1：自动动作缺少有效 claim，完成事件也未闭合

- **已确认**：`queueAutoAutomationNotification()` 仅在 pending 时改 running，但未返回“本次成功认领”标记；即使没改到状态，仍创建新通知并发送。手动执行也未在原子更新内限制当前节点状态。
- **已确认**：`executeAutoAutomationNodes()` 的可见调用只有审批和 Preview 验证；通知完成和 `automation_gitlab_reconcile.go` 更新成功后未触发下游调度。
- **合理推测**：重复触发可能重复通知；串联节点在前驱异步完成后可能停滞。PostgreSQL `UpdateBuild` 确实有事务和 `FOR UPDATE`，但当前业务回调没有把“未认领”当失败，不能将问题归因于数据库没有锁。
- 建议：原子 claim + execution ID/attempt + 唯一约束；完成后由统一 reconcile 推进，保持节点种类有限。
- 验收：重复/并发触发只创建一次执行；异步完成能推进下游；旧执行不能覆盖新执行结果。

### R6 / P1：通知记录持久化不等于可靠 outbox

- **已确认**：`notification_dispatch.go:37–43` 创建 queued 记录后启动 goroutine；重试仅接受 failed，设 retrying 后再启动 goroutine；仓库检索未发现启动接管 queued/retrying 的 worker。
- **合理推测**：进程在写入后或发送中退出，记录可能永久停留 queued/retrying；发送成功但落库失败可能留下不确定结果。
- 建议：若要求可靠投递，采用数据库 worker、租约、退避、最大重试与幂等键，定义至少一次语义；若仅 best-effort，明确 SLA 并提供人工恢复。不要承诺外部通知 exactly-once。
- 验收：写入后崩溃、发送后崩溃、响应超时、数据库更新失败、多 worker 竞争均有可解释状态。

### R7 / P1：安装路径契约与覆盖升级不闭合

- **已确认**：`runner/dagger/linux-package.mjs` 在构建时渲染 Compose/systemd 中的 installDir；`lsapctl/main.go:600` 又允许安装时改目录，未见重新渲染。
- **已确认**：loadManifest 使用两层 dirname 推导包根；同时支持顶层 Manifest 候选，布局不一致。copyFile 对同名文件截断覆盖；备份不是事务切换/回滚。
- **合理推测**：改路径后服务仍引用原路径；再次安装覆盖客户配置；中断后文件集合可能处于混合版本。
- 建议：先确认是否真的要求任意目录。固定目录是较低成本选择；若必须可迁移，需明确安装期渲染、路径校验与配置/数据/程序分区。不直接扩张为通用包管理器。
- 验收：固定/自定义路径一致、顶层/嵌套布局、配置保护、失败中断；在隔离 Linux 上验证。

### R8 / P1（取决于构建时长）：能力凭证生命周期短于允许执行时长

- **已确认**：`config.go` 默认 RunnerCapabilityTTL=900 秒、RunnerMaxRunDuration=3600 秒；`execution.go` 拒绝过期 capability，heartbeat/upload/complete 等调用经 authorizeExecution 校验；未见续期入口。
- **合理推测**：排队与构建累计超过 15 分钟时，仍在允许运行窗口的 Runner 无法继续受保护 API 操作。
- 建议：定义排队、运行、上传最大时长与凭证续期/租约关系；不要简单永久放大 token TTL。
- 验收：模拟时钟跨 expiry、长排队、长构建、取消 fencing 与续期失败。

### R9 / P2：请求选择的 overlay 出错时静默降级

- **已确认**：`resolver/resolver.go:38–47` 对显式 profile/customer 的 ReadOverlay 错误不返回；文件缺失、解析失败或权限错误均可能被忽略。
- **合理推测**：请求客户专属配置却成功得到默认包；BuildLock 记录结果不能弥补意图丢失。
- 建议：明确“无 overlay 为合法默认”与“用户显式指定必须存在”；后者 fail closed，区分 not-found/invalid/unavailable。
- 验收：缺失、非法 JSON、读取失败均得到预期错误；明确支持的无 overlay 默认仍可构建。

### R10 / P2：配置版本与历史写入缺少原子性/并发约束

- **已确认**：`postgres_store.go:470–480` 先写产品，再单独保存 revision，无共同事务。`automation_workflow.go:29–47` 对客户端 version 直接 ++，未比较服务端当前版本。
- **合理推测**：产品已保存但 API 因 revision 失败返回错误；并发编辑丢失更新或版本重复/倒退，弱化固定快照的可解释性。
- 建议：产品+revision 同事务；workflow 服务端分配版本并要求 expectedVersion/CAS 冲突返回 409。
- 验收：revision 故障注入、并发编辑、旧版本提交、版本单调性。

### R11 / P2：Linux-only 安装器的运行环境边界未细分

- **已确认**：`lsapctl/main.go:211` 明确只支持 Linux；strict doctor 一律要求 root；install/uninstall 无条件 systemctl daemon-reload，即使只有 Docker workload。
- **已确认**：Manifest 主要检查 schema，resolvePath 接受绝对路径，未见集中包根边界与 unit/runtime 语义校验。
- 建议：决定只支持 systemd/root 服务器还是支持 Docker-only/rootless；前者写入契约并一致校验，后者拆分依赖。增加路径边界、symlink 和 unit 名校验。
- 这是静态安全边界风险，**不是已证明远程可利用漏洞**。rootless Docker 与 docker 组权限也不能简单等同低权限安全。
- 验收：Docker-only、非法路径/重复 workload、包目录外引用、链接、未知 workload 选择。

### R12 / P2：跨域认证请求契约不完整

- **已确认**：`server.go:3360` CORS headers 未允许 Authorization，methods 未允许 DELETE；Studio 与 API 是否同源取决于部署。
- **合理推测**：真正跨域部署时带 Bearer 的请求或删除操作预检可能失败；同源反向代理不受该预检问题影响。
- 建议：先确认部署拓扑，再配置受控 origin、必要 headers/methods；不以无条件放宽全部来源作为默认修复。
- 验收：真实跨域 OPTIONS 和浏览器带 token 请求，不只用后端 HTTP 客户端。

## 其他边界与长期成本

- **镜像安全不是已完成扫描**：`artifact/gitlab_registry.go:220` 当前签名/漏洞状态为 not-required，PolicyStatus=pass；`docs/gitlab-component-integration.md:474` 已明确可信 verifier/scanner 待接入。digest 锁定解决身份一致性，不解决软件安全。需确认上线是否强制扫描/签名，不能把当前门禁描述成已验证供应链安全。
- **Secret 落点需要威胁模型**：`nomad/scheduler.go:198–207` 将 ResolveBuild 得到的秘密值写入任务 env；Runner 将解析后的 finalConfig/workloads 写入渲染上下文。应用秘密与 Runner token 文件隔离是不同问题。哪些秘密允许进入安装包、Nomad Job 可读者与 Runner cache 清理，均待确认；不能把所有秘密写入目标配置一概判为 bug。
- **HTTP/大文件资源边界**：ParseMultipartForm 的 512 MiB 是内存阈值，不是总请求体上限。需专项审查网关/body 限制、临时磁盘、超时和对象存储 readback 的内存占用；本轮不声称已完成 DoS 审计。
- **扩展性**：生命周期与 GitLab reconcile 使用 ListBuilds，全表/完整 payload 扫描随历史增长；Artifact Manager 在底层读写期间持有 RLock，慢操作会推迟热切换。属容量风险，需规模与基准，不建议无指标就引入消息总线或微服务。
- **通知业务成功判定**：postNotificationJSON 当前只判断 HTTP 2xx，不解析渠道业务响应；需根据渠道契约增加适配器测试，不能直接假设所有 200 都代表消息送达。
- **维护复杂度**：JSON/PG 双存储、Linux/Windows 双执行链、在线/离线镜像、热切换与多类节点已产生多维组合。优先固定边界和契约测试，不再增加第三套权威来源或通用脚本执行 DSL。
- **可维护性**：server.go 约 3700 行，安装器约 800 行。适合按稳定领域边界渐进拆分；不要一次性重构来掩盖当前缺陷。

## 功能覆盖与未覆盖

| 领域 | 本轮判断 | 未解决部分 |
| --- | --- | --- |
| 产品/覆盖/组件来源 | 分层合理；存在 seed、overlay、revision 问题 | 产品权限、并发与版本迁移实测 |
| BuildLock/审批/发布 | 身份锁定和门禁方向合理 | 双人审批/职责分离是否硬需求、回滚策略 |
| Runner/Nomad | attempt fencing 有价值；重试输出和 TTL 有缺口 | ACL/mTLS、长构建、崩溃恢复实测 |
| 制品/对象存储 | 校验/只读证据方向合理 | 生产保留、备份恢复、容量压测 |
| 认证/Secret | 角色与引用机制合理；读接口边界不一致 | 多租户、脱敏、目标机秘密生命周期 |
| GitLab | 服务端来源治理与 digest 锁定合理 | 当前环境私有 Registry、scanner/verifier live |
| 自动化/通知 | 需求有价值，状态机和可靠执行尚未闭环 | 重启、并发、重复事件与复杂 DAG |
| Studio | 当前 Ant Design 栈与紧凑后台定位一致；现有回归通过 | 真实后端联调、权限 UX、长列表性能和完整无障碍 |
| lsapctl/Linux | 有限动作合理；安装/升级契约不足 | 隔离 Linux 安装、健康检查、数据保护/回滚 |
| Windows | 已有历史真实工具链与 Nomad live 记录 | 生产证书/时间戳、专用身份、PG/生产制品后端 |

## 本轮实际验证

工具版本：Python 3.14.6、Go 1.26.5 windows/amd64、Bun 1.3.14、Node v26.8.1。

| 命令（各子目录内） | 结果 | 证据限制 |
| --- | --- | --- |
| conductor: `go test ./...` | 通过 | 不证明连接了真实生产 PG/Nomad/IdP |
| conductor: `go vet ./...` | 通过 | 静态检查 |
| studio: `npm test -- --run` | 12 文件、92 测试通过 | 单元/组件测试 |
| studio: `npm run build` | 通过 | 不等于运行部署验收 |
| studio: `npm run test:e2e` | 37 通过、13 按项目条件跳过 | API route mock；不是全栈 live，出现 Node DEP0205 警告 |
| runner: `bun test` | 13 通过，37 assertions | 非真实构建执行 |
| lsapctl: `go test ./...` | 命令成功，`[no test files]` | 不代表安装器已有测试覆盖 |
| 根目录: `python -m unittest discover -s scripts -p '*_test.py'` | 122 通过 | 含 fixture 输出；HTTPError 401/502 相关 ResourceWarning 需后续清理 |
| `git diff --check` | 通过 | 文本格式检查 |

历史证据另行看待：`docs/plan/reviews/phase7-live-acceptance-2026-09-29.md`、OIDC 与 Windows 2026-10-10/11 记录确实描述过真实集成验收，不能声称项目从未做 live。Windows Nomad 记录明确保留 ACL/mTLS、生产证书、专用服务身份、PG/生产后端等要求；这些记录不等于本轮版本在生产拓扑重新验收。

## 实施前需要用户回答

1. 目标是单组织内部交付平台还是客户/租户隔离平台？API 是否允许匿名只读，Studio/API 是否同源？
2. Manifest 的最终权威是 Git 还是数据库？多位编辑者是否需要并发冲突保护与审批？
3. 自动化是否必须重启可恢复、至少一次投递？允许哪些外部副作用重放？
4. 构建预计最长运行/排队多久、日构建量和历史保留多久？是否计划多 Conductor 实例？
5. 一个包是否必须任意安装目录、多实例、完全离线？是否要求升级/降级/回滚，哪些客户配置和数据必须保留？
6. lsapctl 是否只支持 Linux systemd/root，Windows 是否明确只走原生安装器？
7. 哪些秘密允许进入成品包？上线是否强制镜像签名/扫描、双人审批、生产签名和时间戳？

## 建议顺序

1. 先确认上述边界；在确认前继续可独立完成的回归测试和风险复现，不擅自做产品决策。
2. 第一批：R1/R2/R3/R8——权限、配置权威、attempt 输出与凭证生命周期。
3. 第二批：R4–R6/R10——统一状态机、原子 claim、持久化恢复和版本冲突；若自动化不是近期硬需求，可先禁用不可靠自动执行而非急建通用引擎。
4. 第三批：R7/R11——明确安装范围后补测试，再实现路径与配置保护；升级/回滚单独立项。
5. 最后在实际部署拓扑验收 CORS、外部渠道、Nomad ACL/mTLS、生产签名、对象存储恢复与容量。

每批先增加可失败的针对性测试，再最小修复与检查点提交；本任务不直接改动业务行为。
