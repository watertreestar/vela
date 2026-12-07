# 站内信多账号后端检查点交付记录

范围：Milestone MVP / Phase 14。规格基线为 `9306532`，工作分支为 `kettu/multi-reader-inbox-read-state`；本文与后端代码同属本次 `[WIP]` 检查点。执行时间跨 2026-12-07 至 2026-12-08，交付记录日期为 2026-12-08（Asia/Shanghai）。

状态：后端实现与下述专项验证已完成。Studio、累计 e2e、独立复审、协作环境部署和真实构建通知 live 尚未执行，不能据此声明整个升级完成或生产就绪。

需求入口为[精简版](../../requirements/inbox-multi-reader.human.md)、[详细版](../../requirements/inbox-multi-reader.ai-spec.md)，进度入口为[总计划](../../../plans.md)。

## 当前实现

- [通知读者与类型矩阵](../../../conductor/internal/domain/notification_reader.go)：按当前角色过滤类型，五个人类角色读取公共构建/流水线/自动化/已发布事件；运行故障限 operator/admin，终审、路由测试及未映射类型限 admin。`resourceType` 不参与权限推断。runner 在 API 鉴权边界被拒绝。
- [身份导出](../../../conductor/internal/api/notification_reader.go)只使用验证后的 principal：本地规范账号派生哈希键，固定 Token 使用 `token:<role>`，禁用认证使用单一 `system`；OIDC 使用 issuer 与标准 `sub` 的无歧义 JSON 元组 SHA-256 键。角色不进入本地/OIDC 身份键，同主体多会话共享状态。自定义 `subjectClaim` 可继续作为原有显示/审计主体，但不能替代标准 `sub` 的通知身份。
- [OIDC 验证](../../../conductor/internal/api/oidc.go)严格比较 issuer，标准 `sub` 保留原始字节。读者键进入签名平台会话；旧 OIDC 会话没有可信 issuer，因此升级后返回 401，用户需要重新登录。不按升级时的配置猜测旧会话归属。本轮保留已有审计与发布 SoD actor ID，未迁移其历史主体，也不声称整个审计域已具备跨发行方隔离。
- [JSONStore](../../../conductor/internal/store/notification_readers_json.go)将个人状态写入独立 `notification_reader_states.json`，锁内读改写，复用临时文件、Sync、原子 rename；通知主体写入也使用原子写。[PostgresStore](../../../conductor/internal/store/notification_readers_postgres.go)使用独立状态表、复合主键、有效状态约束与事务，重复标记保留首次服务端 UTC 时间。单条和批量标记均在存储层应用当前可见集合，不再更新全局 `read_at`。

## 旧数据与保留语义

本次采用增量兼容迁移：旧 JSON `readAt`、PG `notifications.read_at` 原样保留为所有现在和未来读者的已读基线；旧未读不回填。PG 启动幂等创建个人状态表与索引，不批量重写旧通知。通知 ID、时间、事件类型、外部 outbox、投递及审计不因迁移重建。

清理只将 `readAt <= now - retention` 的个人状态改为 tombstone，移除该个人时间；不会根据通知创建时间或“已知用户都已读”删除通知主体。tombstone 在通知存续期间保留，API 以 `1970-01-01T00:00:00Z` 表示已读兼容哨兵；该值不是实际阅读时间，也不再次参与保留计算。旧全局基线继续保留原时间。重复清理不改变状态，失败可重试；`NOTIFICATION_RETENTION_DAYS <= 0` 仍由生命周期监视器禁用清理。

JSONStore 延续单个 Conductor 实例持有存储的使用边界，不支持多个独立 JSONStore 进程并发写同一目录；PG 用于多连接事务与并发场景。

部署前仍须备份并在隔离克隆验证恢复：JSON 应在暂停写入后备份完整数据目录，PG 应保存完整一致性数据库备份及版本信息。回滚时保留新增个人状态文件/表，不执行 drop、清空或将个人状态合并回全局状态。旧程序无法表示个人已读，且旧清理会删除通知主体；回滚到旧程序必须暂停通知写入并关闭旧通知清理，待恢复兼容程序后再开放。本轮没有部署，也没有对既有数据执行生产迁移或恢复演练。

## API 与中文通知

`GET /api/notifications` 仍返回原有数组，先鉴权、按类型过滤角色，再按当前读者 read/unread、其他字段、游标与 limit 查询。默认 limit 100，范围保持 1–200；使用 `createdAt DESC, id DESC` 稳定排序。`POST /api/notifications/{id}/read` 对隐藏与不存在返回同类 404，实际存储错误返回 500；`read-all` 只标当前读者可见未读集合。

新增兼容响应头 `X-Vela-Unread-Count` 为当前身份全部可见未读总数，不受当前分页及其他列表筛选截断。`X-Vela-Next-Cursor` 为最后一条的时间/ID 编码，通过 `cursor` 参数补拉更早记录；满页会提供游标，最后满页之后可能返回空页。游标不含读者键，不能改变权限。计数与列表是独立查询，并发新事件可能使两者在瞬间不一致，不承诺数据库快照一致性。新 API 单测与两种存储契约测试均覆盖 61 条相同时间戳记录，无重复或遗漏。Studio 尚未消费这些头或实现首次基线/补拉逻辑。

构建候选完成/失败、GitLab 终态、自动化通知节点及发布投递失败的标题/正文补齐中文；发布、Runner、存储、测试通知保留已有中文。错误文本与错误 metadata 遮蔽 Bearer、口令和 URL 凭据，保留机器错误代码、版本及可检索技术上下文；非错误链接字段、事件类型与外部投递状态保持兼容。原始上游日志不翻译。本轮通过函数与 HTTP 夹具核验中文及脱敏，没有触发真实 Runner、企业 webhook 或外部通知。

## 存储增长与后续归档

[通知指标](../../../conductor/internal/api/notification_metrics.go)提供通知主体数量、个人详细状态数量、tombstone 数量、存储字节数以及读取可用性，均不带个人标签。JSON 字节为主体和状态文件的实际长度之和，PG 为两张表含索引的关系空间；不包含外部 outbox 或审计存储。

空间随通知数及实际阅读的身份对数增长，约为通知主体总字节加个人状态与索引总字节。压缩消除个人时间，不消除身份对本身；在未定义归档终点前，不声称空间有固定上限。JSON 查询/计数及每次状态原子写随文件增大而增加开销，需要结合实测增长量评估切换 PG。

[告警规则](../../../infra/prometheus/vela-rules.yml)新增库存不可读持续 5 分钟告警、存储超过 1 GiB 持续 30 分钟告警；这是仓库规则，未加载到运行环境。阈值是初始容量提醒，不是压测结论。后续归档需求须明确通知主体可见终点、未来账号继承规则、审计/投递关系和备份恢复策略；本轮不做整条自动删除。

## 已运行的验证

环境：Windows/amd64，Go 1.27.4，CGO/GCC 可用；隔离服务实际报告 PostgreSQL 18.7 / Alpine / x86_64。PG 测试在本轮新建的无网络、无端口映射容器内运行静态 Linux Go 测试二进制，未带 race 仪器；Windows 的全包 race 与 PG 的真实数据库并发验证分别陈述。

| 检查 | 真实结果 | 证据边界 |
|---|---|---|
| `cd conductor` 后 `go vet ./...` | exit 0 | Conductor 静态检查 |
| `cd conductor` 后 `go test ./...` | exit 0 | Conductor 全包；未配置本机 PG URL 时条件 PG 测试跳过，另行实际运行如下 |
| `cd conductor` 后 `go test -race ./...` | exit 0 | 全包竞态检查，覆盖 JSON 与 API；最终标准 OIDC sub 收紧后再运行受影响 API/store race，exit 0 |
| `TestPostgresNotificationReaders` | 6 个子场景全部通过 | 旧结构迁移幂等、双账号、未知未来主体、并发首次时间、重启、到期边界、tombstone、角色筛选、分页、批量与清理异常回滚/重试 |
| 既有 PG 专项 | 全部通过 | `TestPostgresComponentDeliveryLedger`、`TestPostgresGitLabHubLedger`、`TestPostgresReleaseTransactionRollbackCASAndOutbox`，覆盖外部账本回归 |
| `TestPostgresInboxProcessRestart` | seed / 实际重启 PG / verify 全部 exit 0 | 同库两个合成读者键、旧全局基线和个人 tombstone 在真实服务重启后保持 |
| `python scripts/observability_rules_cli.py` | exit 0 | 新增与既有告警静态契约 |
| `python -m unittest scripts.observability_rules_cli_test` | 2 项通过 | 规则检查器回归 |
| 本任务路径 `git diff --check` | exit 0 | 不将三个既有无关文件纳入结论 |
| inkstone `validate_document.py` | 2 份文档通过 | 本记录及 `plans.md`，不声明浏览器视觉预览 |

原始本地回执位于 `.tmp/inbox-backend/`：`checks.json`、`go-vet.log`、`go-test.log`、`go-race.log`、`final-affected-race.log`、`pg-checks.json`、`pg-tests.log`、`pg-version.log`、`pg-restart-seed.log`、`pg-restart-verify.log`；不进入源码提交。测试源文件包含可复用的 PostgreSQL URL 条件入口及显式 seed/verify 两阶段入口。

临时容器 `vela-inbox-pg18-20261207` 及自有卷清理命令 exit 0，随后按名称查询无容器；没有修改既有 GitLab/RustFS/Astrum/PostgreSQL 容器，也没有占用 `*:8081`。没有向本任务注入外部业务凭据。

## 边界与后续验收建议

本阶段没有环境阻塞。普通沙箱执行器连接失败后，使用已获自动审查通过的提升权限命令完成本机操作。初轮旧断言按新契约更新后重新验证，未把失败回执改写为通过记录。

未运行 Studio/UI、累计 `python scripts/verify_cli.py check --suite e2e --json`、真实 IdP 登录升级兼容、真实构建中文通知及协作环境 live；独立复审属于后续关口。未切 main，未推送、部署或修改生产配置。`.env.example`、`docs/api.md`、`docs/openapi.yaml` 的预存修改保留并排除提交。

建议后续依次验收：

1. 由独立代理复核本检查点的 OIDC 标准 sub、旧全局基线、个人 tombstone 与 PG 事务失败边界。
2. 在受控 IdP 验证旧 OIDC 会话 401 后重新登录，同发行方多会话共享、不同发行方相同 sub 隔离；检查自定义显示主体不影响通知身份。
3. Phase 15 使用分页和未读总数头，实现可见态轮询、首次基线、切号清空、合并提醒和安全跳转，并覆盖超过 50 条积压。
4. Phase 16 在另行授权范围内执行累计验收、备份恢复演练和部署 live，检查实际中文通知与容量趋势。
