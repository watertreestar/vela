# GitLab + S3 落地进度

方案：[实施计划](gitlab-s3-delivery-implementation-plan.md)。本文件只记录已执行工作，不代替阶段验收。

## 检查点 1：Phase 0 / 组装重试输出隔离

- 新增失败/取消后重试回归，先确认旧输出绑定使测试失败，再修复。
- `prepareDispatch` 同一存储事务内归档前一次 attempt 的身份、终态、输出引用/摘要/验证及取消时间，并清空当前输出和发布验证状态。
- 旧 UploadRecord 与文件不删除；新 `attemptHistory` 为可选 JSON 字段，现有 JSON/PG payload 存储兼容。尚未进行真实 PostgreSQL 迁移/重启验收。
- 首次派发和冲突派发不产生多余历史；新 attempt 可重新 claim 并上传。
- OpenAPI 增加 BuildAttempt/attemptHistory。
- 验证：针对性 API 测试、Conductor `go test ./...`、`go vet ./...` 通过。
- 尚未完成：Phase 0 的权限政策、凭证生命周期及 Phase 1 存储路由；不代表全方案完成。历史自动化执行状态仍按现有策略保留，此检查点不自动重放外部副作用。

## 检查点 2：Phase 1 / S3 通配符确定性

- S3 组件通配符由“选择最后修改对象”改为“只允许唯一匹配”；多个候选显式报 ambiguous，要求精确 key。
- 提取唯一匹配逻辑；保留 listing 错误，提前返回时取消 S3 listing context，避免后台遍历遗留。
- 新增 S3 HTTP 协议 fixture 测试与单一/零/多个匹配、取消测试；更新 RustFS 可选集成测试为先验证歧义拒绝，再用精确 key 解析。
- 兼容影响：此前依赖多个对象自动选最新的 S3 来源会失败，需要清理歧义或改精确路径；本次未改变本地 artifact root 的选择策略。
- 验证：针对性测试、Conductor `go test ./...`、`go vet ./...` 通过。真实 RustFS 集成测试仍需显式环境开关，未在本轮运行。
- 待继续：输入/输出配置隔离、Provider 历史定位、S3 versionId 和流式内容校验；本检查点不代表 Phase 1 完成。

## 检查点 3：Phase 1 / S3 内容摘要锁定

- 组件解析改为读取实际 S3 对象并流式计算 SHA-256，不再仅凭对象 metadata 或 sidecar 声明决定输入摘要；没有声明也可得到真实摘要。
- metadata 声明有效摘要但与内容不符时拒绝解析。原有 Runner 下载前服务端 readback 摘要比对继续保留。
- 新增 S3 HTTP fixture 测试：无声明、正确声明、伪造声明；测试先复现旧行为，再确认修复。
- 成本：解析新增完整对象读取，增加 S3 带宽/耗时；尚未实现后台目录验证缓存、大小/时长上限及 versionId 固定，不应在大规模生产直接承诺性能。
- 验证：相关制品测试、Conductor `go test ./...`、`go vet ./...` 通过；没有运行真实 S3 live。
- 下一工作包：Provider/位置持久化与输入输出配置隔离。权限策略、Manifest 权威和外部环境信息仍按方案列为待确认，不擅自扩大本次改动范围。

## 检查点 4：Phase 1 / 上传位置契约和按记录路由

- 新 UploadRecord 增加可选 `location`（Provider ID、backend、精确 object key、可用时 S3 versionId）；不保存 endpoint 或凭据到上传 API 返回值。Provider ID 为位置坐标摘要，不包含凭据，凭据轮换不改变 ID。
- 新记录在下载、Runner 输入下载、回读校验、拒绝输出清理时按 location 路由；S3 不再为这些新记录枚举前缀选对象，清理只删除精确 key/version；本地清理不删除同目录其它文件。
- Manager 进程内保留旧位置 Store，切换只影响后续默认写入；新增按记录的 I/O 路径在拿到 Store 后释放 Manager 读锁。
- 同配置重启可恢复相同位置 ID；切换位置后重启，未重新配置的历史 Provider 显式失败，不回退当前默认位置。**历史 Provider 配置尚未持久化，因此该子阶段仍未完成。**
- 旧记录继续旧 ID-only 兼容读取，不猜测或自动补写 location；旧记录仍有原默认路由局限，需后续 dry-run 校验迁移。新增 Location 的版本不可任意回退到不理解该字段的旧服务。
- 数据持久化沿用 JSON/PG UploadRecord payload，不新增独立可变对象真相或 SQL 列。测试覆盖 JSON 序列化与本地重启，尚无真实 PG/S3 重启验证。
- 回归发现 checksum 上传在记录入库前就需回读：新增按记录读取入口，避免提前查找未入库 UploadRecord。
- 测试：默认切换（同 ID/key 的诱饵对象）、同位置重启、未知 Provider、路径越界、精确清理保留邻接文件、S3 精确 key/version HTTP fixture；Conductor `go test ./...`、`go vet ./...` 通过。
- 待继续：Provider 配置持久化/恢复与凭据引用生命周期、legacy dry-run 映射、单 attempt 输出目标固定、独立输入配置。新上传的 location 固定不等于 final/checksum 已固定同一输出目标（后续检查点 5 补齐新派发 attempt）。

## 检查点 5：Phase 1 / 单 attempt 输出目标固定

- 派发前获取默认输出 Provider ID，并与 attempt 递增一起保存到 Build；历史 attempt 归档保留该 ID。默认切换不改变已派发 attempt 的输出目标，重试新 attempt 才重新选择默认目标。
- Runner final/checksum 均按固定 Provider 写入；完成回读时额外验证两份记录属于固定 Provider。未知目标明确失败，不能回退默认。
- 对此前已派发且无 outputProviderId 的 legacy attempt 保留兼容；如已有 final 显式 location，checksum 跟随该 location。无固定目标且尚无 final 的旧 attempt 仍会用当前默认，不宣称追溯恢复过去目标。
- Manager 按 Provider 写入时拿到 Store 即释放读锁。Provider 配置持久化和退役/凭据轮换恢复仍未完成，切换后重启可能因旧 Provider 未恢复而明确失败。
- 新增 API 测试：派发后、首个上传前切换默认；final/checksum 仍绑定原目标并成功完成；未知目标拒绝；重试选择新目标同时归档旧目标。采用双本地 Store fixture，不是 S3 live。
- 验证：针对性 API 测试、Conductor `go test ./...` 和 `go vet ./...` 通过；OpenAPI 同步新增可选 outputProviderId。
- 待继续：历史 Provider 配置持久化及恢复、legacy dry-run 映射、输入输出配置隔离；Phase 1 尚未完成。

## 检查点 6：Phase 1 / 历史 Provider 元数据持久化与懒恢复

- 新增 StorageProviderSnapshot：位置 ID、历史本地绝对根目录、原存储设置与 Secret Reference；不持久化解析后密钥。沿用 JSON 原子设置文件与 PostgreSQL system_settings payload，未新增 SQL 表。
- 启动恢复 Provider 清单；历史位置首次读写时按配置懒加载并核对位置摘要 ID，未知或不匹配位置拒绝，不改变默认输出目标。旧 S3 不可用时不会仅因恢复元数据而触发连接；当前默认存储仍沿用既有启动连接检查。
- 历史懒加载禁用 bucket 自动创建和 archive retention 配置，不对历史仓库执行这些管理动作。
- 管理 API 切换前先保存旧清单，应用新配置后先保存完整清单再保存默认设置；写失败尝试回滚默认，已保存的附加 Provider 元数据保留。不是跨 DB/对象存储事务，也未引入多实例 CAS；并发设置更新仍需后续串行/CAS 改造。
- 历史 Provider 的 Secret References 纳入配置引用清单，避免仅因默认已切换而允许直接删除旧引用。没有实现 Provider 删除/退役后台或自动凭据轮换刷新；bootstrap/IAM 仍依赖部署环境提供相应认证，不保存静态密钥快照。
- 测试：JSON 清单跨实例持久化、默认变化后历史本地 Provider 恢复、恢复不改变默认、位置 ID 不匹配/重复/相对历史路径拒绝。Conductor `go test ./...`、`go vet ./...` 通过。
- 未覆盖：真实 PostgreSQL/S3 重启和故障恢复、S3 凭据轮换、并发配置写入。仅测试夹具与本地恢复，不是生产灾备验收。
- 待继续：独立输入配置、Provider 生命周期/配置写入一致性；Phase 1 尚未完成。legacy dry-run 映射按以下用户确认跳过。

## 范围确认：跳过 legacy 制品迁移

- 用户确认没有需要保留的旧制品，因此不实施旧 UploadRecord 的位置 dry-run 映射、回填或迁移工具；原方案中对应迁移验收项不再作为本环境的实施前置条件。
- 此决定不授权删除已有数据或对象，不自动清库、清 bucket，也不在此步骤移除已有兼容读取代码。
- 新制品仍必须保存明确位置；未来默认存储切换仍需保留新制品的历史 Provider 配置，不能因此移除已实现的历史路由和恢复能力。
- 下一工作包：组件输入 S3 配置与最终输出存储配置隔离。

## 检查点 7：Phase 1 / 独立组件输入 S3

- 新增 COMPONENT_INPUT_S3_* 部署配置，endpoint/bucket/region/TLS/path-style 与认证独立于输出；静态凭据仅通过 Secret References，或显式 IAM，拒绝认证混用与缺失时回退输出密钥。
- 组件解析和 Runner 代理读取通过独立输入客户端；只允许配置的 bucket，只执行 HEAD/GET/LIST，不创建 bucket。最终本地/S3 输出和后台输出设置继续使用原有路径。
- 输入 Secret References 纳入启动配置引用保护；历史输出 Provider 懒恢复清空输入配置，避免输出历史读取依赖输入认证。
- 未配置独立输入时保持旧行为。当前仅一个输入 bucket，无 prefix allowlist；输入配置切换的历史锁路由、versionId 固定、大小/时长限制待实现，不能称为 Phase 1 全部完成。
- 新增文档：[独立组件输入配置](../component-input-s3.md)。测试覆盖输入 S3 + 本地输出、独立签名、只读方法、真实内容摘要、下载、跨 bucket 拒绝及无凭据回退；配置加载测试覆盖独立 endpoint/TLS/ref。
- 验证：Conductor `go test ./...`、`go vet ./...` 通过；无真实 S3/IAM live 验收。

## 检查点 8：Phase 1 / S3 输入版本锁定与读取限额

- 解析 StatObject 的 versionId 写入 ComponentSourceIdentity（随 BuildLock 持久化），计算摘要和后续代理下载显式使用该版本；未启用版本控制时仍以 SHA-256 检测内容覆盖，不保证旧字节可取回。
- 新增 COMPONENT_INPUT_S3_MAX_BYTES（默认 8 GiB）和 COMPONENT_INPUT_S3_TIMEOUT_SECONDS（默认 300 秒）；解析含 LIST/HEAD/GET 共用期限，下载从请求 context 派生期限；限制也用于兼容 S3 组件来源。
- 摘要流与下载临时文件均通过限长读取检测超限；元数据已声明超大时解析提前拒绝。下载内容校验完成前不向 Runner 发送包体；跨请求并发/临时磁盘总配额仍未实现。
- 新增 HTTP fixture 测试验证版本进入解析结果、摘要/下载请求带 versionId、超大/慢响应在摘要与下载路径拒绝且未发出未验证包体。Conductor `go test ./...`、`go vet ./...` 通过；OpenAPI 与配置文档同步。
- 未执行真实 S3 versioning/大包 live；历史输入 Provider 路由、配置更新一致性与生产容量验收仍待完成。

## 检查点 9：Phase 1 / 历史输入 Provider 路由

- 新 S3 组件 SourceIdentity 记录 s3ProviderId；独立输入 endpoint/bucket/认证引用加入既有 Provider 清单，沿用启动持久化和历史懒恢复。
- Manager 代理下载依据锁定 Provider 选择 Store，不跟随当前默认输入；显式未知 Provider 和直接 Store 的身份不匹配均拒绝。
- 历史源读取采用当前部署的大小/耗时限制，认证与 endpoint 来自恢复配置；输入 Secret References 沿用历史配置引用保护，不持久化解析密钥。
- 测试：双 S3 HTTP endpoint 夹具，在配置切换/新 Manager 实例恢复清单后读取原 endpoint，诱饵 endpoint 零请求；验证缺少路由时拒绝和未知 Provider 拒绝。测试包含历史 bucket 存在性只读检查，不创建对象。
- 验证：针对性路由测试、Conductor `go test ./...`、`go vet ./...` 通过，OpenAPI 与输入文档同步。没有执行真实外部 S3 live。
- 待继续：配置更新并发/失败一致性、Provider 凭据轮换/退役生命周期、容量及授权隔离环境的 Phase 1 live 验收；不将当前夹具视为生产验收。

## 检查点 10：Phase 1 / 单进程存储设置持久化后发布

- 新增 Manager.CommitStorageSettings：在 reconfigureMu 内准备 Store，先持久化含候选 Provider 的完整清单、再保存默认设置，最后发布运行态；与其它 Manager 重配置串行。持久化失败保留原 Store，不再依赖重新连接旧仓库来回滚。
- 管理 API 对真实 Manager 使用此路径；兼容不支持该接口的旧适配器仍沿用原逻辑。候选本地路径持久化前转为绝对路径，避免重启恢复拒绝相对路径。
- 清单保存成功但默认保存失败时，可保留未启用的 Provider 元数据，不改变默认。两个持久化写入不是跨键事务；若落盘后返回错误存在结果不明的存储故障，仍需重启/人工核对。运行态发布前已创建的外部 bucket/配置不自动撤销。
- 未实现跨进程 CAS、跨实例缓存刷新、凭据退役或数据库故障协调，不可据此宣称多实例配置一致性完成。
- 测试：持久化 callback 失败不发布、并发提交的持久化顺序与运行态顺序一致、API 的清单/默认写失败注入。Conductor `go test ./...`、`go vet ./...` 通过；针对提交串行化的 `go test -race ./internal/artifact -run 'TestStorageCommit|TestConcurrentStorage' -count=1` 通过。
- 待继续：Provider 凭据轮换生命周期（同位置 Store 缓存更新及历史恢复）、容量和授权 live 验收。

## 检查点 11：Phase 1 / S3 Secret Reference 值轮换

- 新增 SDK credentials Provider，每次签名重新解析 access/key/token 引用，用于独立输入、托管输出及历史懒恢复；不将解析值存入中间配置或 Provider 快照，位置 ID 保持不变。
- 引用解析失败或空值拒绝签名，不回退上次凭据，屏蔽底层错误文本以免泄露 Secret Backend 细节。IAM 继续使用 SDK 原实现；bootstrap 静态配置不自动刷新。
- 修复从 IAM 配置切换到 Secret References 时残留 S3UseIAM 标记；引用名称变化通过既有输出设置发布或输入部署重启生效，不新增历史 Provider 编辑/退役接口。
- 实际更新速度受 Secret Backend 自身缓存约束；三个引用独立读取非原子快照，需新旧凭据重叠窗口。每次签名增加 resolver 开销/可用性依赖，本批未引入隐式缓存或承诺无中断轮换。
- HTTP fixture 分别验证输入、输出、历史缓存客户端的 access/token 更新、解析失败不发请求/不泄露底层错误、恢复解析后可继续读取。Conductor `go test ./...`、`go vet ./...` 与针对性 `go test -race ./internal/artifact -run TestS3ReferenceRotation -count=1` 通过。
- 未验收真实 S3 凭据失效/权限切换、吞吐和跨实例刷新。Provider 退役/删除政策、容量限制和隔离环境 live 仍待后续处理。

## 检查点 12：Phase 1 / S3 读取并发与临时文件预算

- 新增 COMPONENT_INPUT_S3_MAX_CONCURRENT（默认 4）、COMPONENT_INPUT_S3_TEMP_MAX_BYTES（默认 16 GiB）。解析/下载共用 fail-fast 并发额度；下载在创建临时文件前预留 MAX_BYTES+1 字节，响应结束并清理文件后释放。
- Manager 的当前/历史 Store 与独立输入客户端共用预算，配置热切换不重置；预算不足直接拒绝，不建立无界等待队列。下载预留为最坏上限而非真实大小，保守但会降低小文件并发；默认参数同时只容纳一个最坏下载。
- 测试：磁盘/并发准入、幂等并发释放、热切换共用额度、超大/超时下载释放预算且不输出未验证包体。Conductor `go test ./...`、`go vet ./...` 和针对性 `go test -race ./internal/artifact -run 'TestS3Budget|TestS3InputLimits' -count=1` 通过。
- 不覆盖其它协议、输出路径、跨进程用量、崩溃遗留临时文件和文件系统额外开销，不宣称为硬磁盘配额；需部署层独立卷/容量监控。真实大包吞吐及隔离环境 live 未执行。
- 后续优先复核 Phase 1 剩余验收和失败恢复边界，再推进组件版本目录；Provider 退役政策仍待确认。

## 范围收敛：先评审设计，暂停新增实现

- 用户确认首期为单实例 Conductor，且必须包含由 Vela 触发 GitLab 构建；原 Phase 1–3 为内部切片，不可仅完成已有组件路径就宣称首期交付。
- 新增[架构评审稿](gitlab-s3-delivery-architecture.md)，明确职责、核心对象、状态/恢复、产出协议建议、非目标和端到端验收。S3 清单拉取回收等新方案尚未批准。
- 现有代码保留为内部基础，不继续扩展存储平台；下一动作是评审设计和未决协议，不自动继续业务实现。

## 检查点 14：组件清单与目录数据契约

- 用户授权恢复实现并确认 S3 清单拉取回收，先实现共同数据基础，不扩展存储平台。
- 新增版本化 CI 产出声明、JSON Schema 和语义校验；目录登记独立于验证，不能将 CI 自报来源或成功登记当作可信/ready。
- 新增 JSON 原子文件及 PostgreSQL system_settings 事务目录，支持稳定列表、完全重放幂等、同组件/版本/平台的内容/位置/来源冲突拒绝。单文档存储为小型单实例首切片取舍，尚无分页和独立索引。
- 测试：精确 key/commit/重复产出拒绝、目录幂等/冲突、JSON 重启与并发重放。测试发现并修复 `.` key 未被拒绝的问题。Conductor `go test ./...`、`go vet ./...` 与目录针对性 race 通过。
- 本批无新外部 API/权限面，不触发 GitLab、不读取 S3；PG 未 live。后续实现受控拉取验证与计划/构建请求切片，不能据此宣称用户闭环已交付。

## 检查点 13：Phase 1 / 上传请求总量与 multipart 清理

- 复核方案发现原 ParseMultipartForm 的 512 MiB 只是内存阈值而非请求上限。两处上传入口（通用、Runner final/checksum）接入 MaxBytesReader，UPLOAD_MAX_BYTES 默认 8 GiB，包含 multipart 开销，超限 413；未知 Content-Length 仍有限额。
- multipart 内存阈值降至 8 MiB，成功解析后 handler defer RemoveAll，解析失败清理可取得的 multipart 资源；checksum 原 4 KiB 文件限制保留。
- 新增测试覆盖声明/未知长度超限、磁盘 spill 清理、handler 后续失败清理、非法 multipart 拒绝。Conductor `go test ./...`、`go vet ./...` 通过。
- 未实现上传并发总预算、总时长、崩溃遗留清理及存储/数据库孤儿协调；最终输出验证仍有全量内存回读，不能声称端到端大包流式闭环完成。
- Phase 1 仍未完成：Studio 精确位置/状态展示、失败协调和真实隔离 S3 验收等需继续；本批仅为上传入口资源边界修复，不进入 Phase 2。
