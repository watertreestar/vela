# Step 3 · 生产部署编排、资源清理、CI 门禁与 OpenAPI 对齐 — 需求文档（精简版 · 给人看）

> **文档角色**：需求对齐与验收权威摘要（面向产品、研发、运维与测试）
> **配套详细规范**：[step3-ops-ci-and-openapi-alignment.ai-spec.md](./step3-ops-ci-and-openapi-alignment.ai-spec.md)
> **所属阶段**：Milestone MVP · 生产部署与工程治理（Step 3）
> **基线提交**：`13df707`（Step 1 `740404a` + Step 2 `13df707` 已整理推送 `origin/main`）
> **创建日期**：2026-12-13

---

## 一、目标与边界

补齐 Vela 进入受控生产等价部署前的工程与运维底座：容器镜像构建、PostgreSQL 建表脚本与备份恢复、后端过期资源清理与优雅停机、CI/本地门禁去盲区、告警路由全覆盖，以及 164 条 API 的 OpenAPI 单一真相源与文档纠偏。

**本轮明确不做（边界）**：
- 不改造多副本 HA 分布式选主或将磁盘 Overlay 迁库（留待后续高可用专项）；
- 不新增第三方运行时依赖（Python 脚本仅用标准库，Studio/Conductor/Runner 零新增包）；
- 不触碰 `docs/ci-trust-chain-and-super-agent.md`，不修改 `ubuntu-a` 运行中的 `vela-collab` 服务与数据库。

---

## 二、已确认的核心决策

| # | 决策主题 | 已确认口径 |
|---|---|---|
| **1** | Step 1/2 推送（P1） | 去掉最后 2 个 `[WIP]` 前缀（`740404a`、`13df707`），不重写前序 18 个提交，已推送至 `origin/main`。 |
| **2** | 后台清理器默认开关（S3-2 · 方案 A） | 过期上传物理清理器默认**关闭**（`UPLOAD_PRUNE_ENABLED=false`，部署时显式开启），严格跳过 `RetentionHold`/永久保留；`auth_sessions` 清理器默认**开启**（清理超宽限期的过期/已撤销会话）。 |
| **3** | `docs/openapi.yaml` 范围（S3-4 · 方案 A） | 补齐全部 **26 条**缺失路由（共 164 条全栈单一契约源：控制面 + `/metrics` + Runner 协议），并新增自动化契约测试防再次漂移。 |
| **4** | `ubuntu-a` 隔离验收（方案 4 推荐） | 在 `ubuntu-a` 隔离 PG18 临时库直接跑 `001_init.sql`（核验 17 表 27 索引一致）、实测 `pg_backup_cli.py` 真实 `pg_dump`/校验/恢复，并对 `conductor`/`studio`/`runner` 三个 Dockerfile 执行隔离 `docker build` 验证后全量清理。 |

---

## 三、4 大工作面核心规则

1. **S3-1 · 容器镜像、同源反代、PG Schema 对齐与备份脚本**：
   - 新增 `conductor/Dockerfile`、`studio/Dockerfile` + `studio/nginx.conf`（支持 `VITE_API_URL=same-origin` 同源部署与 SSE 无缓冲反代），加固 `runner/Dockerfile`（合并 `apt`、依赖缓存优先、多阶段内置 `/opt/vela/bin/lsapctl`、剔除 Windows 测试夹具、非 root 运行）；
   - `infra/postgres/001_init.sql` 100% 对齐 `PostgresStore.migrate()` 全部 17 张表、5 个 `uploads` 扩展列与 27 个索引；
   - 新增跨平台 Python 3 `scripts/pg_backup_cli.py`（`backup` / `verify` / `restore`，密码仅经子进程环境传递，绝不进 argv/日志）。
2. **S3-2 · 资源清理器、投递防卡死与优雅停机**：
   - 修复 `notification_dispatch.go` 所有早退错误分支必调 `finishNotificationDelivery(..., "failed", ...)`，彻底消除投递永久卡死在 `queued`；
   - 新增过期/已撤销 `auth_sessions` 清理器与过期上传物理清理器（先删存储字节、缺失幂等，删除成功后再删数据库记录并写 `upload.prune` 审计事件；遇 Object Lock/权限拒绝保留记录不造孤儿）；
   - `conductor/cmd/server/main.go` 改用 `http.Server{ReadHeaderTimeout: 15s, IdleTimeout: 120s}`（不设全局 `WriteTimeout` 保护 SSE 与大文件上传）+ `SIGINT`/`SIGTERM` 优雅停机与后台循环退出。
3. **S3-3 · CI、门禁脚本与告警路由补齐**：
   - 移除 `.gitlab-ci.yml:78` 吞错的 `|| true`，按镜像能力拆分静态检查并补齐 `ts-ratchet` 与 `git diff --check`；
   - GitHub/GitLab 双 CI 补齐 `lifecycle_cli.py check` 与 `runner_e2e_cli.py check --fixture`，统一 Go `-race` 包清单；
   - `scripts/verify_cli.py` 将 `lsapctl go test -race` 纳入 `unit`、补齐 `./internal/lifecycle` `-race`；`scripts/git_hooks_cli.py` 覆盖 `studio/tests/`、`runner/` 并禁止 `.gitlab-ci.yml` 出现 `|| true`；
   - 补齐 `observability_rules_cli.py` 对 5 条 `VelaSecretReference*` 告警/4 指标的校验，以及 `alertmanager-vela.yml` 与 `alertmanager_config_cli.py` 对 `category="secret"` 与 `category="notifications"` 的专属路由。
4. **S3-4 · OpenAPI 全量同步与过时文档清理**：
   - `docs/openapi.yaml` 补齐 26 条路由至 164/164 零漂移，新增 `scripts/openapi_contract_test.py` 纳入 Python 单测门禁自动防守；
   - 修正 `docs/architecture.md`、`docs/implementation-plan.md`、`runner/README.md`、`infra/dagger/README.md` 中的过时表述（退役 Preview 状态机、HeroUI+Tailwind、`.js`/`.mjs` 入口与旧 MinIO 示例）。

---

## 四、验收标准摘要

1. **Conductor**：`go vet` 与 `go test -count=1 -race ./internal/store ./internal/api ./internal/artifact ./internal/config` 全绿；覆盖投递失败落终态、会话/上传清理（含 Hold 保护与存储失败保记录）、优雅停机。
2. **脚本与契约**：`python -X utf8 -m unittest discover -s scripts -p '*_test.py'` 全绿（含新增 `pg_backup_cli_test.py` 与 `openapi_contract_test.py` 164/164 路由零漂移）；`verify_cli.py --suite static` 全绿（含新 `lsapctl` `-race` 在 `unit` 生效）。
3. **Studio**：`npm run typecheck`、`npm test -- --run`（含 `same-origin` 单测）、`ui_quality_gate.py` 10/10 全绿。
4. **`ubuntu-a` 隔离实测**：
   - 在临时 PG18 库直接执行 `infra/postgres/001_init.sql`，校验 17 张表与 27 个索引全部就绪且 `NewPostgresStore` 二次迁移幂等通过；
   - 对临时 PG18 库实测 `scripts/pg_backup_cli.py backup -> verify -> restore`；
   - 隔离 `docker build` 验证 `conductor/Dockerfile`、`studio/Dockerfile`、`runner/Dockerfile` 均可成功构建，测试后清理全部临时镜像与临时库。
