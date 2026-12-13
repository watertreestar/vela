# Step 4 · 生产上线收口、`lsapctl upgrade` 与 Studio 拆分 — 需求文档（精简版 · 给人看）

> **文档角色**：需求对齐与验收权威摘要（面向产品、研发、运维与测试）
> **配套详细规范**：[step4-prod-readiness-upgrade-and-studio-split.ai-spec.md](./step4-prod-readiness-upgrade-and-studio-split.ai-spec.md)
> **所属阶段**：Milestone MVP · 生产上线收口与可维护性升级（Step 4）
> **基线提交**：`6b76f70`（Step 1~3 已推送 `origin/main` 并在 `ubuntu-a` `vela-collab` 实机验收通过）
> **创建日期**：2026-12-13

---

## 一、目标与边界

补齐 Vela 正式进入生产上线前的最后一公里工程底座：一键生产部署编排与备份轮转、HTTP 安全基线与通知防 SSRF、目标端 `lsapctl upgrade` 安全原地升级与失败自动回滚闭环，以及 Studio 6,148 行巨石 `App.tsx` 的按域无损拆分与构建包体治理。

**本轮明确不做（边界）**：
- 不做 Conductor 多副本高可用（HA 选主与 Overlay 迁库留待后续专项）；
- 不改变 Studio 视觉风格、不更换 Ant Design 5 组件库、不引入新的第三方运行时依赖；
- 不触碰未跟踪的 `docs/ci-trust-chain-and-super-agent.md`，不改动 `ubuntu-a` 正在运行的 `vela-collab` 服务与数据（除非用户后续明确指示滚动部署）。

---

## 二、已确认的核心决策

| # | 决策主题 | 已确认口径（全按方案 A） |
|---|---|---|
| **1** | `CORS_ALLOWED_ORIGINS` 默认值（S4-2 · 方案 A） | 生产模式（`DRY_RUN=false`）未配置时默认**仅同源**（不输出 `Access-Control-Allow-Origin: *`）；配置白名单后按请求 `Origin` 精确回显并附 `Vary: Origin`；本地 `DRY_RUN=true` 或显式 `CORS_ALLOWED_ORIGINS=*` 保持向后兼容。 |
| **2** | 通知 Webhook SSRF 策略（S4-2 · 方案 A） | 默认阻断回环、RFC1918 私网、链路本地/云元数据（`169.254.169.254`）、ULA/未指定/组播 IP 且禁止自动跟随 3xx 重定向；新增 `NOTIFICATION_ALLOW_PRIVATE_NETWORKS=true` 与 `NOTIFICATION_ALLOWED_HOSTS` 供内网企业网关显式放行。 |
| **3** | `lsapctl upgrade` 同版本/降级策略（S4-3 · 方案 A） | 默认要求目标目录已安装、与新包 `productId` 一致且目标版本高于当前版本；同版本或降级默认拒绝，仅传 `--allow-downgrade`（或 `--force`）时放行。 |
| **4** | 验收与提交策略（方案 4 推荐） | 本地全套门禁 + `ubuntu-a` 隔离 Compose 冒烟与真实 Linux amd64 `lsapctl upgrade` 升级/故障回滚实测后更新 `plans.md` 创建本地 `[WIP]` 提交，不自动改动 `vela-collab`。 |

---

## 三、4 大工作面核心规则

1. **S4-1 · 生产部署编排、定时备份轮转与总览监控大盘**：
   - 新增 `infra/deploy/docker-compose.prod.yml`（编排 PG18 + `001_init.sql`、`conductor`、`studio` 同源反代与健康检查）、`infra/deploy/.env.production.example`、生产部署/回滚 Runbook `docs/production-deployment-runbook.md`；
   - 增强 `scripts/pg_backup_cli.py` 新增 `prune` 子命令（按 `--retain-days` / `--retain-count` 安全轮转旧 `.dump`/`.sha256`/`.meta.json`）并提供 `infra/deploy/vela-pg-backup.service` + `.timer` 模板；
   - 新增平台总览 Grafana 看板 `infra/grafana/vela-overview-dashboard.json` 并纳入 `scripts/observability_rules_cli.py` 校验。
2. **S4-2 · HTTP 安全基线与通知出口防护**：
   - Conductor 实现可配置 `CORS_ALLOWED_ORIGINS`、统一安全响应头（`X-Content-Type-Options`、`X-Frame-Options`、`Referrer-Policy`）、统一非上传 JSON Body 上限（默认 4 MiB，`413` 拦截）；[studio/nginx.conf](file:///C:/Users/Administrator/gearlic/vela/studio/nginx.conf) 同步补齐安全响应头；
   - `notification_dispatch.go` 落地拨号期 IP 校验（防 DNS 重绑定 + 阻断回环/私网/元数据 IP）与禁 3xx 重定向，支持 `NOTIFICATION_ALLOW_PRIVATE_NETWORKS` 与 `NOTIFICATION_ALLOWED_HOSTS`。
3. **S4-3 · `lsapctl upgrade` 目标端原地升级与自动回滚闭环**：
   - 新增 `lsapctl/upgrade.go` 支持 `.tar.gz` 压缩包（防 TarSlip/外链安全解压 + 可选 `--sha256`）与已解压目录两种升级源；
   - 执行「预检（`productId`/版本/doctor）→ 自动备份当前版本（保留 `preservePaths`）→ 停旧服务 → 保留运行期数据替换文件 → 加载离线 Docker 镜像 → 更新 systemd 单元 → 启动新版本 → 健康检查」；
   - 切换或启动/健康检查失败时，默认自动调用 `executeRestore` 回滚到刚生成的备份并恢复旧服务（`--no-rollback` 可关闭），支持 `--dry-run` 与 `--json` 结构化报告。
4. **S4-4 · Studio `App.tsx` 按域拆分与包体治理**：
   - 将 6,148 行 `studio/src/App.tsx` 按业务域无损拆分为独立 TypeScript 模块（`appRoutes`、`appPermissions`、`JsonEditor`、`BuildCommon`、`OverviewPage`、`CreateBuildPage`、`BuildsPage`、`BuildDrawer`、`ProductsWorkbenchPage`、`OverlaysPanel`、`OperationsViews`），`App.tsx` 收敛为纯壳层与状态编排；
   - 保持既有导出（`GuardedButton`、`apiEnvironmentLabel`、`permissionDeniedTip`）、视觉样式、交互与权限完全一致，通过 `vite.config.ts` 分组/按需加载治理主包体告警。

---

## 四、验收标准摘要

1. **Conductor**：`go vet ./...` 与 `go test -count=1 -race ./internal/config ./internal/api` 全绿（覆盖 CORS 同源/白名单/通配、安全响应头、413 Body 限流、通知 SSRF/重定向阻断与私网放行）。
2. **`lsapctl`**：`go vet ./...` 与 `go test -count=1 -race ./...` 全绿（覆盖目录与 `.tar.gz` 升级、TarSlip 拦截、SHA-256 校验、跨产品/降级拒绝、`--allow-downgrade`、保留 `preservePaths`、失败自动回滚）。
3. **Studio**：`npm run typecheck`、`ui_quality_gate.py check` 10/10、`npm test -- --run`、`npm run build`（主业务 chunk <500 KB）全绿。
4. **脚本与静态**：`verify_cli.py --suite static --only-suite` 9/9 全绿，`python -X utf8 -m unittest discover -s scripts -p '*_test.py'` 全绿（含 `pg_backup_cli.py prune` 与 Grafana 看板校验）。
5. **`ubuntu-a` 隔离实测**：`docker compose -f infra/deploy/docker-compose.prod.yml config` 校验 + 隔离 Compose 启动同源联调校验安全头与 `/api/health`；Linux amd64 `lsapctl upgrade` 实测 `.tar.gz` 升级、保留 `data/` 与故意注入失败触发自动回滚后全量清理。
