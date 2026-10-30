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
