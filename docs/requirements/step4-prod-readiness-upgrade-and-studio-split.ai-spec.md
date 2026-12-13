# Step 4 · 生产上线收口、`lsapctl upgrade` 与 Studio 拆分 — 详细技术与验收规范（AI 详细版）

> **对应精简版**：[step4-prod-readiness-upgrade-and-studio-split.human.md](./step4-prod-readiness-upgrade-and-studio-split.human.md)
> **适用模块**：`infra/deploy/`、`infra/grafana/`、`docs/`、`scripts/`、`conductor/`、`studio/`、`lsapctl/`
> **基线提交**：`6b76f70`（先文档后代码；零新增第三方依赖；严禁触碰 `docs/ci-trust-chain-and-super-agent.md`）

---

## 1. S4-1 · 生产部署编排、定时备份轮转与总览监控大盘

### 1.1 生产 Docker Compose 编排与环境模板
1. **`infra/deploy/docker-compose.prod.yml`**：
   - 服务：`postgres`（`postgres:18-alpine`，挂载 `../postgres/001_init.sql:/docker-entrypoint-initdb.d/001_init.sql:ro`，`pg_isready` healthcheck，仅内网不默认暴露公网端口）、`conductor`（构建 `../../conductor/Dockerfile`，上下文 `../..`，`depends_on: postgres: condition: service_healthy`，加载环境变量，`/api/health` healthcheck，重启策略 `unless-stopped`）、`studio`（构建 `../../studio/Dockerfile`，上下文 `../../studio`，`VELA_API_UPSTREAM=conductor:8080`，`depends_on: conductor: condition: service_healthy`，映射 `${VELA_STUDIO_BIND:-127.0.0.1}:${VELA_STUDIO_PORT:-8080}:80`）。
   - 不包含硬编码弱口令（必须通过 `${POSTGRES_PASSWORD:?...}` 等必填变量传入）。
2. **`infra/deploy/.env.production.example`**：
   - 清晰分组列出全部生产关键环境变量与注释：`POSTGRES_*`、`DATABASE_URL`、`DRY_RUN=false`、`AUTH_ENABLED=true`、`AUTH_SESSION_STORE_ENABLED=true`、`AUTH_SESSION_HMAC_KEY`、`AUTH_RUNNER_TOKEN`、`RUNNER_EXECUTION_HMAC_KEY`、`AUDIT_ARCHIVE_HMAC_KEY`、`AUTH_BOOTSTRAP_ADMIN_*`、`CORS_ALLOWED_ORIGINS`、`NOTIFICATION_ALLOW_PRIVATE_NETWORKS`、`NOTIFICATION_ALLOWED_HOSTS`、`UPLOAD_PRUNE_ENABLED`、`AUTH_SESSION_PRUNE_ENABLED`、`NOMAD_ADDR`、`NOMAD_TOKEN`、`PACKAGING_RUNNER_IMAGE`、`ARTIFACT_STORE`、`S3_*`、`SECRET_BACKEND`、`VELA_STUDIO_BIND`/`VELA_STUDIO_PORT`。
3. **PG 备份保留轮转与定时任务**：
   - 在 `scripts/pg_backup_cli.py` 新增子命令 `prune --backup-dir <dir> [--retain-days N] [--retain-count N] [--dry-run] [--json]`：
     - 仅匹配 `vela-pg-*.dump` 文件（及其配套 `.dump.sha256`、`.meta.json`），按文件名时间戳/mtime 倒序排序；
     - 至少保留最新 `--retain-count`（默认 `7`，最小 `1`）份，且仅删除超过 `--retain-days`（默认 `30`）或超出保留份数的更旧备份组；
     - `--dry-run` 只报告将删除列表不执行删除；同步在 `scripts/pg_backup_cli_test.py` 补齐单测。
   - 新增 `infra/deploy/vela-pg-backup.service` 与 `infra/deploy/vela-pg-backup.timer`（每日执行 `pg_backup_cli.py backup` + `verify` + `prune` 模板）。
4. **生产部署与回滚 Runbook**：
   - 新增 `docs/production-deployment-runbook.md`：涵盖上线前检查清单、Compose 部署步骤、TLS 反向代理配置示例、PG 备份/恢复演练、升级与回滚步骤、以及 `UPLOAD_PRUNE_ENABLED`/`CORS_ALLOWED_ORIGINS`/`NOTIFICATION_*` 安全配置说明。
5. **总览 Grafana Dashboard**：
   - 新增 `infra/grafana/vela-overview-dashboard.json`：使用 Prometheus 实际暴露指标（`vela_builds_total` / `vela_build_queue_depth` / `vela_runners_active` / `vela_secret_reference_store_up` / `vela_secret_references` / `vela_notification_deliveries_total` / `up` 等，**必须与 `scripts/observability_rules_cli.py` `KNOWN_METRICS` 对齐**），并在 `scripts/observability_rules_cli.py` 与 `observability_rules_cli_test.py` 增加对 `infra/grafana/*.json` 的合法 JSON、标题、面板与指标存在性校验。

---

## 2. S4-2 · HTTP 安全基线与通知出口防护（`conductor/` & `studio/nginx.conf`）

### 2.1 可配置 `CORS_ALLOWED_ORIGINS`（方案 A）
- `conductor/internal/config/config.go`：
  - 新增 `CORSAllowedOrigins []string`（读取 `CORS_ALLOWED_ORIGINS`，逗号分隔去空白）：
    - 未设置时：若 `DryRun == true`（默认本地开发）则默认 `[]string{"*"}`；若 `DryRun == false`（生产模式）则默认 `nil`（仅同源，不返回 `Access-Control-Allow-Origin`）。
    - 显式设置时按配置解析（支持 `*` 或具体 `scheme://host[:port]` 白名单）。
- `conductor/internal/api/server.go`：
  - `ServerOptions` 新增 `CORSAllowedOrigins []string`（由 `cmd/server/main.go` 传入 `cfg.CORSAllowedOrigins`）；
  - `corsMiddleware(allowedOrigins []string, next http.Handler)`:
    - 若白名单含 `*`：设置 `Access-Control-Allow-Origin: *`；
    - 否则读取 `r.Header.Get("Origin")`：若精确匹配白名单项，则设置 `Access-Control-Allow-Origin: <origin>` 并附加 `Vary: Origin`；
    - 若不匹配或白名单为空：**不设置** `Access-Control-Allow-Origin`，对 `OPTIONS` 预检仍返回 `204 No Content`（浏览器侧自动拦截跨源调用）；
  - 同步更新 `conductor/internal/api/cors_test.go` 全面覆盖：空表（同源收口）、精确白名单匹配+`Vary: Origin`、非白名单拒绝回显、显式 `*` 通配模式。

### 2.2 统一安全响应头与 JSON 请求体上限
- **Conductor**（`conductor/internal/api/server.go`）：
  - 新增 `securityHeaders(next http.Handler)` 中间件，为所有响应统一添加：
    - `X-Content-Type-Options: nosniff`
    - `X-Frame-Options: DENY`
    - `Referrer-Policy: strict-origin-when-cross-origin`
  - 新增 `defaultBodyLimit(maxBytes int64, next http.Handler)` 中间件（默认 `4 << 20` = 4 MiB）：
    - 对 `POST`/`PUT`/`PATCH` 且非大文件上传路径（豁免 `/api/uploads`、`/api/runner/tasks/{id}/artifacts/final`、`/api/runner/tasks/{id}/artifacts/checksum` 与 `multipart/form-data`，后者继续由各自 `UploadMaxBytes` 限制）自动套用 `http.MaxBytesReader(w, r.Body, maxBytes)`；
    - 已有更严格上限的接口（如 64 KiB、256 KiB、1 MiB、2 MiB）保持原更小上限不受削弱；
    - `config.go` 新增 `MaxJSONBodyBytes int64`（`MAX_JSON_BODY_BYTES`，默认 `4194304`），超限时统一返回 HTTP `413 Payload Too Large`（结构化 JSON 错误码 `REQUEST_BODY_TOO_LARGE`）。
- **Studio Nginx**（`studio/nginx.conf`）：
  - 在 `server` 块补充：
    - `add_header X-Content-Type-Options "nosniff" always;`
    - `add_header X-Frame-Options "DENY" always;`
    - `add_header Referrer-Policy "strict-origin-when-cross-origin" always;`

### 2.3 通知 Webhook SSRF 与重定向防护（方案 A）
- `conductor/internal/config/config.go`：
  - `NotificationAllowPrivateNetworks bool`（`NOTIFICATION_ALLOW_PRIVATE_NETWORKS`，默认 `false`）；
  - `NotificationAllowedHosts []string`（`NOTIFICATION_ALLOWED_HOSTS`，逗号分隔，支持 `host` 或 `host:port`，忽略大小写）。
- `conductor/internal/api/server.go` & `cmd/server/main.go`：
  - `ServerOptions` 新增 `NotificationAllowPrivateNetworks bool` 与 `NotificationAllowedHosts []string`，由 `main.go` 透传。
- `conductor/internal/api/notification_dispatch.go`：
  - 实现 `validateNotificationTargetIP(ip net.IP) error`：当 `!allowPrivate` 且目标主机未命中 `allowedHosts` 时，阻断：
    - Loopback (`127.0.0.0/8`, `::1`)
    - Private / RFC1918 & ULA (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`)
    - Link-local / Cloud Metadata (`169.254.0.0/16`, `fe80::/10`)
    - Unspecified (`0.0.0.0/8`, `::`), Multicast, Carrier-Grade NAT (`100.64.0.0/10`)
  - 在 `http.Transport.DialContext` 中先解析并校验全部目标 IP，再直接向校验通过的 IP 建连（彻底防护 DNS 重绑定）；
  - `http.Client.CheckRedirect` 强制返回错误禁止自动跟随 3xx 重定向；
  - 既有本地 `httptest.NewServer` 通知单测在 `ServerOptions` 显式开启 `NotificationAllowPrivateNetworks: true`；同时新增专项测试验证默认策略下回环、私网、云元数据 IP 与 302 重定向均被拦截并使 `notification_deliveries` 落入 `failed`，且 `NotificationAllowedHosts` 可精准放行指定内网主机。

---

## 3. S4-3 · `lsapctl upgrade` 目标端安全原地升级闭环（`lsapctl/`）

### 3.1 CLI 契约（`lsapctl/upgrade.go`）
- 子命令：`lsapctl upgrade [flags]`
- 关键参数：
  - `--package <path>`（必填，支持 `.tar.gz` / `.tgz` 升级包或已解压的新版本目录）；
  - `--sha256 <hex>`（可选，仅当 `--package` 为文件时校验 SHA-256，不匹配直接 fail-closed）；
  - `--install-dir <dir>`（可选，默认取新包 manifest `installDir`，经过 `validateSafeInstallDir` 安全校验）；
  - `--backup-dir <dir>`（可选，备份根目录）；
  - `--backup-data`（默认 `false`，备份是否包含 `preservePaths`）；
  - `--allow-downgrade` / `--force`（默认 `false`，方案 A：同版本或降级默认拒绝）；
  - `--skip-docker-load`（默认 `false`，跳过离线 Docker 镜像加载）；
  - `--no-rollback`（默认 `false`，失败时禁用自动回滚）；
  - `--dry-run`、`--yes`、`--json`、`--no-elevate`。

### 3.2 安全解压与版本比较规则
- **安全解压（`extractUpgradeArchive`）**：
  - 仅接受 `.tar.gz` / `.tgz`，解压到 `os.MkdirTemp` 临时目录并在 `defer os.RemoveAll` 清理；
  - 严格拦截绝对路径、`..` 路径穿越、符号链接/硬链接指向目标目录外、设备节点，以及单文件/总解压大小上限（防 zip/tar bomb）；
  - 自动定位解压根目录（直接含 `rendered/lsapctl-runtime.json` 或 `lsapctl-runtime.json`，或单一顶层子目录含该文件）。
- **版本比较（`compareVersions(from, to string)`）**：
  - 支持标准 SemVer（`major.minor.patch` + prerelease，忽略前导 `v`）数字段比较；非 SemVer 时：相等判为 `same`，否则按确定性字典序对比并标记；
  - 当 `to == from`（同版本）或 `to < from`（降级）且未传 `--allow-downgrade`/`--force` 时，直接报错退出（未改动任何磁盘文件）。

### 3.3 升级执行与失败自动回滚流水线（`executeUpgrade`）
1. **现状校验**：确认 `installDir` 已存在且能读取现有 `RuntimeManifest`（否则提示使用 `lsapctl install`）；核验 `current.ProductID == target.ProductID`（跨产品直接拒绝）。
2. **版本与 Doctor 预检**：校验版本策略 + 对新包运行 `runDoctor`（不通过即中止）。
3. **干跑（`--dry-run`）**：不改磁盘、不停服务，返回完整计划（`fromVersion`、`toVersion`、`installDir`、`preservedPaths`、`offlineImages`）。
4. **自动备份**：复用备份目录规则创建升级前快照（`<backupRoot>/<timestamp>-upgrade-from-<version>`，默认跳过合并后的 `preservePaths`，传 `--backup-data` 时包含），记录 `backupPath`。
5. **停旧、切换与加载**：
   - `stopWorkloadsBestEffort(current, installDir, opts)`；
   - 合并新旧 `preservePaths := mergePreservePaths(current, target)`；
   - `cleanDirExcept(installDir, "", preservePaths)` + `copyDirFiltered(stagingDir, installDir, skipPreserved)`（同步保留运行期目录与文件）；
   - 加载新包离线 Docker 镜像（`loadOfflineDockerImages`，除非 `--skip-docker-load`）；
   - 更新 systemd 单元（若有 systemd 工作负载）；
   - 启动新版本工作负载（支持可注入 hook 便于单测模拟启动/健康检查失败）。
6. **健康检查与自动回滚**：
   - 启动后调用 `buildStatusResult` 验证 `status.OK`；
   - 若步骤 5 或 6 任一环节失败且 `!noRollback`：自动调用 `executeRestore(installDir, backupPath, ...)` 回滚到步骤 4 的备份并恢复旧服务，在 `UpgradeResult` 中记录 `ok: false`、`rolledBack: true`、`rollbackError` 并返回非零退出码。
7. **结构化输出（`UpgradeResult`）**：`schemaVersion: "lsapctl.upgrade/v1"`、`ok`、`dryRun`、`productId`、`installDir`、`fromVersion`、`toVersion`、`backupPath`、`preservedPaths`、`rolledBack`、`rollbackError`、`error`。

---

## 4. S4-4 · Studio `App.tsx` 按域拆分与包体治理（`studio/`）

### 4.1 拆分目录规划（严格 TS，Ant Design 5，零新增依赖）
- **`studio/src/lib/appRoutes.ts`**：`PageKey`、`BuildFilterKey`、`DetailTabKey`、`BrowserRouteState`、`pages`、`pageGroups`、`navMenuKey`、`readBrowserRoute`、`routePath`、`agentPrompts`。
- **`studio/src/lib/appPermissions.ts`**：`statusMeta`、`statusDescriptions`、`permissions`、`PERMISSION_ROLE_ORDER`、`PERMISSION_ROLE_LABELS`、`apiEnvironmentLabel`、`permissionDeniedTip`、`can`、`toErrorValue`、`errorText`、`when`、`formatBytes`、`stripAnsi`、`downloadJson`。
- **`studio/src/components/JsonEditor.tsx`**：`asJson`、`inspectJson`、`highlightJson`、`JsonEditor`、`JsonCodeBlock`、`parseObject`。
- **`studio/src/components/BuildCommon.tsx`**：`Hint`、`FieldLabel`、`ContextNote`、`ErrorBanner`、`GuardedButton`、`buildStatus`、`BuildLifecycle`、`summaryReason`、`releaseGateStatus`、`buildActionItems`、`buildActionContext`、`emptyBuildDetail`。
- **`studio/src/components/OverviewPage.tsx`**：`StartBuild`、`Overview`。
- **`studio/src/components/CreateBuildPage.tsx`**：`CreateForm` 及构建创建辅助函数。
- **`studio/src/components/BuildsPage.tsx`**：`BuildTable`。
- **`studio/src/components/BuildDrawer.tsx`**：`BuildDrawer`。
- **`studio/src/components/ProductsWorkbenchPage.tsx`**：`validateManifest`、`ProductsWorkbench`。
- **`studio/src/components/OverlaysPanel.tsx`**：`Overlays`。
- **`studio/src/components/OperationsViews.tsx`**：`RunnerTable`、`Uploads`、`Audit`、`isStreamingBuild`、`LogsWorkspace`、`LogPanel`。
- **`studio/src/App.tsx`**：保留顶层 `<App />` 壳层与核心状态编排（目标 ≤ 1,600 行），并显式 `export { GuardedButton } from "./components/BuildCommon"`、`export { apiEnvironmentLabel, permissionDeniedTip } from "./lib/appPermissions"`，保证 [App.test.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/App.test.tsx) 与全部调用方零破坏。

### 4.2 构建包体治理（`studio/vite.config.ts`）
- 保持 `strictExecutionOrder: true` 与现有 vendor chunk 规则，对拆分后的业务页面模块使用 `React.lazy` + `<Suspense>` 或合理的 `codeSplitting.groups` 拆分业务域（如产品/发布/集成/设置工作台），确保 `npm run build` 产出的主应用 chunk 明显低于 500 KB（避免 chunk size warning），且不破坏 Vitest / Playwright 既有行为。
- 严格遵守 `scripts/ui_quality_gate.py check` 10/10 全部约束（零原生 HTML 表单控件、零硬编码颜色/字体、低分隔线与低 `<Alert>` 预算）。

---

## 5. 验收与交付清单

1. **本机全套门禁**：
   - `python scripts/verify_cli.py check --suite static --only-suite --json`（9/9 全绿，含 `ui_quality_gate.py check` 10/10 与新 Grafana Dashboard 校验）
   - `cd conductor && go vet ./... && go test -count=1 -race ./internal/config ./internal/api`
   - `cd lsapctl && go vet ./... && go test -count=1 -race ./...`
   - `cd studio && npm run typecheck && npm run build && npm test -- --run`
   - `python -X utf8 -m unittest discover -s scripts -p '*_test.py'`（含 `pg_backup_cli.py prune` 与 `observability_rules_cli` 新单测）
   - `python scripts/verify_cli.py check --suite e2e --json`（如实记录完整结果）
2. **`ubuntu-a` 隔离实测（零影响 `vela-collab`）**：
   - 校验 `infra/deploy/docker-compose.prod.yml` 配置并在独立项目名/端口启动隔离 Compose 栈，验证同源访问 `/`、`/api/health`、安全响应头（`X-Content-Type-Options`/`X-Frame-Options`/`Referrer-Policy`）与跨源 `Origin` 在无白名单时不回显 `Access-Control-Allow-Origin`；
   - 交叉编译 Linux amd64 `lsapctl`，在 `/tmp/vela-step4-upgrade-*` 实测：① 安装 v1.0.0 并写入 `data/state.db` → 用 `.tar.gz` 升级到 v1.1.0（验证 `data/state.db` 保留、版本切换、`--sha256` 校验）；② 尝试降级回 v1.0.0 被默认拒绝；③ 注入损坏启动状态触发失败自动回滚回 v1.1.0 并核验 `rolledBack: true` 与数据完整；
   - 全部临时容器、镜像、卷与 `/tmp/vela-step4-*` 彻底清理。
3. **提交**：更新 `plans.md` 并在本地创建 `[WIP]` 检查点提交（不推送远端，不动 `docs/ci-trust-chain-and-super-agent.md`）。
