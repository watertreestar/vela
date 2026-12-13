# Step 3 · 生产部署编排、资源清理、CI 门禁与 OpenAPI 对齐 — 详细技术与验收规范（AI 详细版）

> **对应精简版**：[step3-ops-ci-and-openapi-alignment.human.md](./step3-ops-ci-and-openapi-alignment.human.md)
> **适用模块**：`conductor/`、`studio/`、`runner/`、`infra/`、`scripts/`、`.github/`、`.gitlab-ci.yml`、`docs/`
> **基线提交**：`13df707`（先文档后代码；零新增第三方依赖；严禁触碰 `docs/ci-trust-chain-and-super-agent.md`）

---

## 1. S3-1 · 容器镜像、Studio 同源配置、PG Schema 对齐与备份恢复

### 1.1 PostgreSQL 初始化脚本对齐（`infra/postgres/001_init.sql`）
- 与 `conductor/internal/store/postgres_store.go:57-264` + `gitlab_hub_postgres.go:14-17` + `oci_registries_postgres.go:15-19` + `local_users.go:18-29` + `product_config_files.go:19-34` 保持 **100% 同构**（17 张表、27 个索引，全部使用 `if not exists` 保证幂等）：
  - 补全 `uploads` 缺失的 5 列（`build_id`, `attempt`, `kind`, `parent_upload_id`, `runner_id`）及唯一部分索引 `uploads_output_kind_per_attempt_idx`；
  - 补全 `product_releases` 唯一部分索引 `product_releases_open_version_channel_idx`；
  - 补全缺失的 10 张表及 19 个索引：`manifest_revisions`、`audit_events`、`auth_sessions`、`notifications`、`notification_reader_states`、`notification_deliveries`、`gitlab_hub_state`、`oci_registry_providers`、`local_users`、`product_config_files`。
- 在 `conductor/internal/store/` 增加单元测试校验 `001_init.sql` 包含全部 17 张表名与关键索引名（并在 `ubuntu-a` 临时 PG18 库上真实执行 `001_init.sql` 验证语法与 `migrate()` 幂等性）。

### 1.2 容器镜像与 Studio 同源反代
1. **`conductor/Dockerfile` + `conductor/.dockerignore`**（构建上下文为仓库根目录：`docker build -f conductor/Dockerfile .`）：
   - Builder：`golang:1.25-bookworm`（或匹配 `conductor/go.mod`），`CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/conductor ./cmd/server`；
   - Runtime：`debian:bookworm-slim`，安装 `ca-certificates`（清理 apt 缓存），创建非 root 用户 `vela`，复制 `/out/conductor` 至 `/usr/local/bin/conductor`，复制 `products/` 至 `/app/products`，创建可写 `/app/data`，设 `ENV PORT=8080 PRODUCTS_DIR=/app/products DATA_DIR=/app/data`，`USER vela`，`EXPOSE 8080`，`HEALTHCHECK` 检查 `http://127.0.0.1:8080/api/health`（或轻量探针）。
   - `.dockerignore` 排除 `conductor/.tmp`、`studio/node_modules`、`.git`、`.tmp`、`dist`、`dogfood-output`。
2. **`studio/Dockerfile` + `studio/nginx.conf` + `studio/.dockerignore`**（构建上下文为 `studio/`：`docker build -f studio/Dockerfile studio`）：
   - Builder：`node:22-alpine`，`npm ci`，`ARG VITE_API_URL=same-origin`，`ENV VITE_API_URL=$VITE_API_URL`，`npm run build`；
   - Runtime：`nginx:1.27-alpine`，复制 `dist/` 到 `/usr/share/nginx/html`，复制 `nginx.conf` 到 `/etc/nginx/templates/default.conf.template`（利用官方 nginx 镜像 `envsubst` 支持 `${VELA_API_UPSTREAM}`，默认 `conductor:8080`）：
     - `client_max_body_size 2g;`
     - `location /api/builds/`（或 `/api/`）配置 `proxy_http_version 1.1; proxy_buffering off; proxy_cache off; proxy_read_timeout 3600s;` 确保 SSE 日志流不断连；
     - `location /` 配置 `try_files $uri $uri/ /index.html;`；
     - `EXPOSE 80`。
3. **`studio/src/lib/api.ts` 同源模式支持**：
   - 当 `import.meta.env.VITE_API_URL` 等于 `"same-origin"`（忽略首尾空白与大小写）时，在浏览器环境动态解析为 `window.location.origin`（无 `window` 时回落 `"http://localhost:8080"`）；
   - 未设置 `VITE_API_URL` 时保持原有 `"http://localhost:8080"`，确保所有既有单测与本地开发零变化；
   - 在 `studio/src/lib/api.test.ts` 新增同源 URL 解析与 `shouldAttachAuth` 单测。
4. **`runner/Dockerfile` + `runner/.dockerignore`**（构建上下文支持仓库根目录 `docker build -f runner/Dockerfile .`）：
   - 多阶段 Stage 1 (`golang:1.25-bookworm` AS `lsapctl-builder`) 编译 Linux 静态 `lsapctl` 到 `/out/lsapctl`；
   - Stage 2 (`oven/bun:1-debian` 或 `oven/bun:1`)：合并所有 `apt-get`（`ca-certificates curl tar gzip bash docker-cli python3`）为单层并清理缓存；先拷贝 `runner/package.json` 执行 `bun install --production` 保证依赖缓存命中；再拷贝 `runner/*.ts`、`runner/tsconfig.json`、`runner/dagger/` 以及仅非 Windows 测试必需的 `runner/fixtures/linux_package_packager.py`（不打包 `windows_setup_packager.py` / `windows_signing_fixture.py`）；拷贝 `/out/lsapctl` 到 `/opt/vela/bin/lsapctl`（`0755`）；创建非 root 用户 `vela`（注释说明如挂载宿主机 Docker socket 运行 Dagger 模式可通过 Nomad `user` 覆写），设置 `ENV LSAPCTL_BINARY_PATH=/opt/vela/bin/lsapctl`。

### 1.3 PostgreSQL 备份与恢复 CLI（`scripts/pg_backup_cli.py` + `scripts/pg_backup_cli_test.py`）
- 纯 Python 3 标准库实现，支持 3 个子命令：
  - `backup --database-url <url|env:DATABASE_URL> --output-dir <dir> [--label <name>] [--json]`：调用 `pg_dump --format=custom --no-owner --no-privileges --file <dump>`，输出 `.dump`、`.dump.sha256` 与 `.meta.json`（含 `schemaVersion: "vela.pg_backup/v1"`、`createdAt`、`sha256`、`sizeBytes`、脱敏库名/主机，**严禁记录密码**）；
  - `verify --backup-file <file> [--json]`：校验 `.sha256` 一致性并执行 `pg_restore --list <file>` 验证归档可读；
  - `restore --backup-file <file> --database-url <url|env:DATABASE_URL> --yes [--clean] [--json]`：强制 `--yes` 防止误恢复；先执行 `verify` 校验完整性，再执行 `pg_restore --no-owner --no-privileges`（可选 `--clean --if-exists`）。
- 安全边界：从 URL 剥离密码通过 `PGPASSWORD` 传入子进程环境，命令行 argv、stdout、stderr 与 `.meta.json` 严禁输出凭据。

---

## 2. S3-2 · 后端清理器、投递防卡死与优雅停机（`conductor/`）

### 2.1 修复 `notification_deliveries` 永久卡死在 `queued`
- 文件：`conductor/internal/api/notification_dispatch.go:50-115`
- 规则：在 `CreateNotificationDelivery` 成功后，**所有**后续失败分支（`SigningSecretRef` 治理校验失败、`json.Marshal` 失败、签名密钥解析失败、`signedDingTalkEndpoint` 失败、HTTP 投递失败）都必须调用 `s.finishNotificationDelivery(delivery, "failed", 0, err.Error())` 落入终态并更新 `updatedAt`，绝不允许提前 `return` 留死 `"queued"` 记录。
- 新增单测验证上述每个失败分支均将投递记录转为 `"failed"` 且附带非空错误摘要。

### 2.2 过期/已撤销 `auth_sessions` 清理器（默认开启）
- `conductor/internal/config/config.go`：
  - `AuthSessionPruneEnabled bool`（`AUTH_SESSION_PRUNE_ENABLED`，默认 `true`）
  - `AuthSessionPruneInterval time.Duration`（`AUTH_SESSION_PRUNE_INTERVAL_SECONDS`，默认 `3600` 秒）
  - `AuthSessionPruneGrace time.Duration`（`AUTH_SESSION_PRUNE_GRACE_HOURS`，默认 `24` 小时）
- `conductor/internal/store/store.go` 新增 `PruneAuthSessionsBefore(before time.Time, limit int) (int, error)`：
  - `PostgresStore`：删除 `expires_at < $1 OR (revoked_at IS NOT NULL AND revoked_at < $1)`（按 `ctid IN (SELECT ctid ... LIMIT $2)` 分批删除，防止长锁）；
  - `JSONStore`：在 `s.mu.Lock()` 下过滤删除匹配记录并写回。
- 后台定时循环接受 `ctx context.Context`，周期调用 `PruneAuthSessionsBefore(now.Add(-grace), 500)`。

### 2.3 过期上传物理清理器（方案 A · 默认关闭 `UPLOAD_PRUNE_ENABLED=false`）
- `conductor/internal/config/config.go`：
  - `UploadPruneEnabled bool`（`UPLOAD_PRUNE_ENABLED`，默认 `false`）
  - `UploadPruneInterval time.Duration`（`UPLOAD_PRUNE_INTERVAL_SECONDS`，默认 `3600` 秒）
  - `UploadPruneBatchLimit int`（`UPLOAD_PRUNE_BATCH_LIMIT`，默认 `100`）
- `conductor/internal/artifact/upload_location.go`：
  - `local` 删除：若 `os.Remove` 返回 `os.ErrNotExist` 视作幂等成功（`return nil`），并尝试移除空的 `uploads/<id>` 目录；
  - `s3` 删除：使用 `context.WithTimeout(context.Background(), 30*time.Second)` 替代无超时 `context.Background()`。
- 清理算法（方法 `Server.PruneExpiredUploads(now time.Time, limit int) (int, error)`）：
  1. 读取上传列表，筛选满足全部条件的候选：
     - `record.RetentionDays > 0`（绝不删 `permanent`）；
     - `!record.RetentionHold && len(record.HeldByReleaseIDs) == 0 && len(record.HeldByBuildIDs) == 0`（绝不删受保护记录）；
     - `record.ExpiresAt != nil && !record.ExpiresAt.After(now)`（已到期）。
  2. 每轮最多处理 `limit` 条：
     - **先删存储字节**（调用 `s.deleteArtifactUpload(record)`）；若存储删除失败（例如 S3 Object Lock 拒绝或 Astrum 不可达），**立即跳过该条、保留数据库记录**并记录错误日志，绝不制造孤儿对象；
     - 存储删除成功后，调用 `s.store.DeleteUploadRecord(record.ID)`（存储层再次加行锁检查 Hold，防止并发刚加上 Hold 的记录被误删）；
     - 删除成功后写入审计事件 `Action: "upload.prune"`, `ResourceType: "upload"`, `ResourceID: record.ID`, `ActorID: "system"`, `ActorRole: "system"`。

### 2.4 `http.Server` 超时与优雅停机（`conductor/cmd/server/main.go`）
- 用 `ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM); defer stop()` 替代 `context.Background()`，传入所有后台循环（`lifecycle.Monitor`、`RunComponentBuildRequests`、`RunGitLabHub`、release reconcile、notification pruner、session pruner、upload pruner）使其响应停机信号退出。
- 用 `&http.Server{Addr: addr, Handler: server.Routes(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 120 * time.Second}` 替代 `http.ListenAndServe`（**明确不设 `WriteTimeout` 与全局 `ReadTimeout`**，保证 SSE 日志长连接与大制品上传不被误掐断）。
- 收到停机信号后调用 `srv.Shutdown(shutdownCtx)`（15 秒宽限超时）并等待服务干净退出。

---

## 3. S3-3 · CI 漏洞修复、`verify_cli.py`、Git Hook 与告警路由补齐

1. **`.gitlab-ci.yml`**：
   - 删除第 78 行 `python3 scripts/verify_cli.py check --only-suite static --json || true` 中的 `|| true` 与错配调用；
   - `fast-gate:static`（Node 镜像）：补齐 `git diff --check` 与 `python3 -c` / `scripts/verify_cli.py` TS 棘轮检查（或增加 `--check` / 独立调用 `git_hooks_cli.py check` + `ts-ratchet` + `ui_quality_gate.py` + `npm run typecheck` + `observability_rules_cli.py` + `alertmanager_config_cli.py`）；
   - `verify:conductor-race`：统一 `-race` 包为 `./internal/domain ./internal/store ./internal/resolver ./internal/manifest ./internal/lifecycle`，并执行 `go vet ./...`（Conductor + `lsapctl`）；
   - `verify:scripts-and-golden`：移除 `|| true`，新增 `python3 scripts/lifecycle_cli.py check` 与 `python3 scripts/runner_e2e_cli.py check --fixture`。
2. **`.github/workflows/vela-ci.yml`**：
   - `conductor-and-lsapctl-unit`：统一 `-race` 包为 `./internal/domain ./internal/store ./internal/resolver ./internal/manifest ./internal/lifecycle`；
   - 新增执行 `python3 scripts/lifecycle_cli.py check` 与 `python3 scripts/runner_e2e_cli.py check --fixture`。
3. **`scripts/verify_cli.py` + `scripts/verify_cli_test.py`**：
   - `unit` 集合新增 `unit.lsapctl-unit`（在 `lsapctl/` 执行 `go test -race ./... -count=1`）；
   - `unit.conductor-race` 补齐 `./internal/lifecycle`（共 `./internal/domain ./internal/store ./internal/resolver ./internal/manifest ./internal/lifecycle`）。
4. **`scripts/git_hooks_cli.py` + `scripts/git_hooks_cli_test.py`**：
   - `NON_TS_RATCHET_PATTERN` 修正为 `re.compile(r"^(studio/(src|tests)|runner)/.+\.(js|jsx|mjs)$")`；
   - `cmd_pre_commit` 增加暂存 `runner/` 改动时运行 `bun run check`（或 `bun run typecheck`）；
   - `check_trust_chain_files` 校验 `.gitlab-ci.yml` 严禁包含 `verify_cli.py.*\|\|\s*true`，且包含 `lifecycle_cli.py` 与 `runner_e2e_cli.py`。
5. **告警规则与 Alertmanager 路由**：
   - `scripts/observability_rules_cli.py` + `scripts/observability_rules_cli_test.py`：在 `REQUIRED_ALERTS` 补齐 5 条 `VelaSecretReference*` 告警（`VelaSecretReferenceGovernanceUnavailable`、`VelaSecretReferenceResolutionFailing`、`VelaSecretReferenceExpired`、`VelaSecretReferenceNeedsValidation`、`VelaSecretReferenceInventoryDrift`），在 `KNOWN_METRICS` 补齐 4 个指标（`vela_secret_reference_store_up`、`vela_secret_reference_inventory_up`、`vela_secret_reference_backend_enabled`、`vela_secret_references`）；
   - `infra/prometheus/alertmanager-vela.yml` + `scripts/alertmanager_config_cli.py` + `scripts/alertmanager_config_cli_test.py`：新增 `category="secret"` → `packaging-secret` 与 `category="notifications"` → `packaging-notifications` 路由和 receiver（含 `send_resolved: true`），并同步加入 `REQUIRED_RECEIVERS` / `REQUIRED_MATCHERS`。

---

## 4. S3-4 · `docs/openapi.yaml` 164 路由全量对齐与过时文档清理（方案 A）

1. **`docs/openapi.yaml`**：
   - 更新顶部描述（L5-10）明确覆盖全部控制面 API、Prometheus `/metrics` 与 Runner 执行协议（共 164 条路由）；
   - 补齐全部 **26 条**缺失路由与对应 Request/Response Schema、鉴权方案及错误码：
     - 本地认证与用户管理（8 条）：`POST /api/auth/login`、`GET /api/auth/me`、`POST /api/auth/change-password`、`GET /api/users`、`POST /api/users`、`PUT /api/users/{id}`、`POST /api/users/{id}/reset-password`、`DELETE /api/users/{id}`；
     - 产品创建与在线配置文件（4 条）：`POST /api/products`、`GET/PUT/DELETE /api/products/{id}/config-files`；
     - 平台能力/指标/构建策略/E2E 证据（4 条）：`GET /api/capabilities`、`GET /metrics`、`PUT /api/component-build-policy`、`GET /api/builds/{id}/runner-e2e-evidence`；
     - Runner 执行协议（10 条）：`POST /api/builds/{id}/logs`、`POST /api/runner/tasks/claim`、`POST /api/runner/tasks/{id}/claim`、`POST /api/runner/tasks/{id}/complete`、`POST /api/runner/tasks/{id}/artifacts/final`、`POST /api/runner/tasks/{id}/artifacts/checksum`、`POST /api/runner/tasks/{id}/heartbeat`、`GET /api/runner/tasks/{id}/inputs/{uploadId}/download`、`GET /api/runner/tasks/{id}/components/{componentId}/download`、`POST /api/runner/heartbeat`。
2. **自动化契约防守测试（`scripts/openapi_contract_test.py`）**：
   - 纯 Python 标准库 unittest，扫描 `conductor/internal/api/*.go` 中所有 `mux.HandleFunc("<METHOD> <PATH>", ...)` 路由，对比 `docs/openapi.yaml` 中的所有 `paths` 与 HTTP 方法；
   - 断言缺失路由集合为空、多余幽灵路由集合为空、无重复路径/缩进错误；自动随 `python -m unittest discover -s scripts -p '*_test.py'` 及 `verify_cli.py` 执行。
3. **文档漂移清理**：
   - `docs/architecture.md`：更新 Build 状态机图与正文（移除已退役的 `preview_validated`/`published`/`validate-preview`/`publish`，补齐 `dispatching`、QA 资格、`ProductRelease` 与 `ChannelPointer`）；
   - `docs/implementation-plan.md`：将 `HeroUI, and Tailwind CSS` 修正为 `React + Ant Design 5`，修正 MinIO-only 与 Windows Dagger 误述；
   - `runner/README.md` & `infra/dagger/README.md`：`package-runner.js` → `package-runner.ts`、`linux-package.mjs` → `linux-package.ts`，清理过时 MinIO/WiX/Preview/placeholder 描述。

---

## 5. 验收与交付清单

1. **本机全套门禁**：
   - `python scripts/verify_cli.py check --suite static --only-suite --json`（9/9 全绿）
   - `cd conductor && go vet ./... && go test -count=1 -race ./internal/store ./internal/api ./internal/artifact ./internal/config`
   - `cd lsapctl && go vet ./... && go test -count=1 -race ./...`
   - `cd studio && npm run typecheck && npm test -- --run`
   - `python -X utf8 -m unittest discover -s scripts -p '*_test.py'`（含 `pg_backup_cli_test.py`、`openapi_contract_test.py`、全部更新后的 CLI 单测）
   - `python scripts/verify_cli.py check --suite e2e --json`（如实记录完整结果）
2. **`ubuntu-a` 隔离实测（零影响 `vela-collab`）**：
   - 临时 PG18 数据库直接执行 `infra/postgres/001_init.sql`，验证 17 张表 + 27 个索引全部创建成功，再运行 `NewPostgresStore` 幂等迁移通过；
   - 对临时 PG18 库运行 `scripts/pg_backup_cli.py backup -> verify -> restore --clean --yes` 实测数据还原一致；
   - 隔离 `docker build` 验证 `conductor/Dockerfile`、`studio/Dockerfile`、`runner/Dockerfile` 全部成功构建（并清理临时镜像与临时库）。
3. **提交**：更新 `plans.md` 并在本地创建 `[WIP]` 检查点提交（不推送远端，不动 `docs/ci-trust-chain-and-super-agent.md`）。
