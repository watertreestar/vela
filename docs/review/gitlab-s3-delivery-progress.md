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
