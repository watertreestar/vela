# Vela Plans

## 当前 Milestone / Phase

当前为 **Milestone MVP：交付外环**；Milestone A（远程 Dagger Engine 实验）、Milestone B（受控研发内环）未开始。规划仅保留 Milestone / Phase 两层；验收使用 static、unit、e2e、live 检查集合，不再另立开发阶段编号。

站内信多账号升级的已确认增量需求以 [精简版](docs/requirements/inbox-multi-reader.human.md) 与 [详细版](docs/requirements/inbox-multi-reader.ai-spec.md) 为准（Phase 14 后端及 Phase 15 Studio 已实现并通过专项验证；累计门禁 19/19 通过，ubuntu-a 已部署，真实构建中文通知 live 已通过）；需求以 [精简版](docs/requirements/release-and-gitlab-hub.human.md) 与 [详细版](docs/requirements/release-and-gitlab-hub.ai-spec.md) 为准；增量需求（内置本地账户、通用标准 OIDC、Studio 单一组件库递进交互与前端验收闭环）以 [增量精简版](docs/requirements/local-accounts-and-ui-system.human.md) 与 [增量详细版](docs/requirements/local-accounts-and-ui-system.ai-spec.md) 为准；阶段一与阶段二（平台自助化闭环、`lsapctl` 加固与受控 Linux 真实打包）以 [自助化与运行时加固精简版](docs/requirements/self-service-and-runtime-hardening.human.md) 与 [自助化与运行时加固详细版](docs/requirements/self-service-and-runtime-hardening.ai-spec.md) 为准。旧字节、目录记录、BuildLock 与原始验收报告保持原样；以下旧记录不代表本次修改已通过验收。

| Phase | 范围 | 当前证据状态 |
|---|---|---|
| 1 | 严格 TypeScript、工程规范、统一验收入口 | 已实现；当前入口迁移 `scripts/verify_cli.py` 三项契约测试通过 |
| 2 | 发布域模型、双存储、RetentionHold 与事务 | 已实现；本地契约及 PostgreSQL 18 回滚/CAS/outbox 专项通过 |
| 3 | qa/product、OIDC、候选免审批 | 已实现；真实 Keycloak HTTPS Code/PKCE 三角色及会话撤销的 27 项断言通过；Studio 实际回调、qa 角色、受保护 API 与退出撤销通过，浏览器专项限 loopback HTTP/SSH |
| 4 | QA 资格、发布单与文档双签 | 已实现，独立 revision/冲突/双签契约及 API 专项通过 |
| 5 | 绑定、漂移、重封包调度、SoD、通道/回滚、旧流程收口 | 已实现；真实本地 API/Runner 专项与单部署端到端集成 live（真实 Nomad 1.9.6 + PG18 + RustFS + 双通知路由 + 回滚 + 重启，87 项断言）均通过 |
| 6 | Runner 锁定重封包、模板、文档、签名和冒烟 | 已实现；本地协议契约、单部署端到端真实 Nomad + Bun Runner + Inno Setup 7 候选与三次重封包通过；Windows 生产可信签名经用户确认暂缓（当前无签名证书） |
| 7 | GitLab 项目中心、Pipeline/Job、Webhook/轮询与通知 | 已实现；真实 GitLab CE/Runner/PG18 项目中心与双通知路由专项 50 项断言通过（含 CRUD 权限、白名单拒绝、触发/取消/重试、Jobs/日志尾部、3 并发 Webhook+轮询去重、纯轮询失败补偿、HMAC 钉钉验签与重启零重复）；同步修复 `*artifact.Manager` 遗漏委托的真实缺陷 |
| 8 | Astrum/S3 组件请求、清单回收及不可变核验目录 | 真实 GitLab CE/RustFS/Conductor 主路径及负面场景、三类 S3 IAM 隔离（83 项断言）通过；真实 Astrum ACL 三类角色隔离（`ci-writer`/`input-reader`/`output-writer` 及 `ALLOW_ONCE`）与原始存储浏览/鉴权通过；同步修复 Astrum `/service/rest/v1/assets` 前导 `/` 导致列表 502 及删除未命中的真实缺陷 |
| 9 | 多 OCI Registry、digest 锁定与授权代理 | 已实现；双 HTTPS/Basic Registry 的 52 项及真实 Keycloak/Distribution Bearer 跨源认证的 39 项断言通过，含凭据隔离与 tag 漂移后锁定交付；不代表仓库角色最小权限或 Nomad/Runner 打包 |
| 10 | Astrum/S3 最终输出、固定 Provider 和历史恢复 | 已实现；真实 Astrum/RustFS 输入输出全部四组合（Astrum→Astrum、Astrum→S3、S3→Astrum、S3→S3）+ PG18 重启后历史 Provider 懒恢复（81 项断言）通过 |
| 11 | Studio 双轨发布、QA 与通道工作台 | 已实现并完成收口：补齐通道分发下载/端点复制、旧 Preview 文案收口及全站 UI 一致性修正；单测/Playwright/桌面及 390px 浏览器核查通过 |
| 12 | Studio 项目/组件/存储/OCI 工作台 | 已实现并完成收口：补齐「原始存储」只读未核验浏览页签及全站 UI 一致性修正；单测/Playwright/桌面及 390px 浏览器核查通过；真实上游接入不由空目录证明 |
| 13 | CI 模板、发布证据、隔离环境验收 | 已达成 MVP 范围闭环（Windows 生产可信签名经用户确认暂缓）：Phase 13 历史检查点累计 `e2e`（18/18）通过；单部署端到端隔离集成 live（真实 GitLab CE/Runner + RustFS 输入与 Object Lock 输出 + PG18 + Nomad 1.9.6 Windows `raw_exec`/ACL + Bun Runner + Inno Setup 7 + Webhook/签名钉钉双路由 + 通道策略/回滚 + 证据归档 + 重启持久化，87/87 断言）全部通过 |

统一命令：`python scripts/verify_cli.py check --suite <static|unit|e2e|live> --json`。默认累计；`--only-suite` 不代表其它集合通过。每个 Phase 保留对应证据与检查点，全部达到契约后才完成 Milestone MVP。

## Step 4 · 生产上线收口、`lsapctl upgrade` 与 Studio 拆分（2026-12-13）

需求与验收规范以 [精简版](docs/requirements/step4-prod-readiness-upgrade-and-studio-split.human.md) 与 [详细版](docs/requirements/step4-prod-readiness-upgrade-and-studio-split.ai-spec.md) 为准（基线 `6b76f70`，全按方案 A，零新增第三方依赖，不触碰 `docs/ci-trust-chain-and-super-agent.md` 与运行中 `vela-collab`）：

- **S4-1（生产部署编排、定时备份轮转与总览监控大盘）**：新增 [infra/deploy/docker-compose.prod.yml](infra/deploy/docker-compose.prod.yml)（编排 PG18 挂载 `001_init.sql`、`conductor`、`studio` 同源反代与健康依赖）、[infra/deploy/.env.production.example](infra/deploy/.env.production.example)（同步更新 `.gitignore` 与 `scripts/git_hooks_cli.py` 放行 `.env.*.example` 模板并仍拦截真实 `.env*`）、[infra/deploy/vela-pg-backup.service](infra/deploy/vela-pg-backup.service) / [vela-pg-backup.timer](infra/deploy/vela-pg-backup.timer) 与 [docs/production-deployment-runbook.md](docs/production-deployment-runbook.md)；增强 `scripts/pg_backup_cli.py` 新增 `prune` 子命令（按 `--retain-count`/`--retain-days`/`--dry-run` 安全轮转旧备份组）及单测；新增平台总览大盘 [infra/grafana/vela-overview-dashboard.json](infra/grafana/vela-overview-dashboard.json)（13 面板 / 18 条 PromQL 全部锚定实测暴露指标）并将 `infra/grafana/*.json` 纳入 `scripts/observability_rules_cli.py` 自动校验。
- **S4-2（HTTP 安全基线与通知 SSRF/重定向防护 · 方案 A）**：`conductor/internal/config`、`cmd/server/main.go` 与 `internal/api/server.go` 实现可配置 `CORS_ALLOWED_ORIGINS`（`DRY_RUN=false` 默认仅同源不输出 `*`，白名单精确回显并附 `Vary: Origin`，`DRY_RUN=true` 默认 `*`）、统一安全响应头（`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: strict-origin-when-cross-origin`，同步补齐 `studio/nginx.conf`）、统一非上传 JSON Body 上限（`MAX_JSON_BODY_BYTES`，默认 4 MiB，超限返回 `413 REQUEST_BODY_TOO_LARGE`，大制品上传路径豁免）；`notification_dispatch.go` 与 `product_release_notifications.go` 落地拨号期 DNS 解析 + 全 IP 校验防重绑定（默认阻断回环/私网/云元数据/ULA/CGNAT/组播，支持 `NOTIFICATION_ALLOW_PRIVATE_NETWORKS` 与 `NOTIFICATION_ALLOWED_HOSTS`）与禁止 3xx 重定向，新增 `p4_security_hardening_test.go` 与更新 `cors_test.go`。
- **S4-3（`lsapctl upgrade` 目标端原地升级与自动回滚闭环 · 方案 A）**：新增 [lsapctl/upgrade.go](lsapctl/upgrade.go) 与 [lsapctl/upgrade_test.go](lsapctl/upgrade_test.go)，支持 `.tar.gz`/`.tgz`（防 TarSlip/符号链接穿越/大小与条目上限 + `--sha256` 校验）与已解压目录升级源；执行 `installDir` 与 `productId` 核验、SemVer 比较默认拒绝同版本/降级（`--allow-downgrade`/`--force` 显式放行）、`doctor` 预检、合并新旧 `preservePaths`、自动升级前备份、停旧切换加载离线镜像、启动新服务与 `status` 健康校验，以及任一步骤失败自动调用 `executeRestore` 回滚（`--no-rollback` 可关闭，输出 `lsapctl.upgrade/v1` JSON）。
- **S4-4（Studio `App.tsx` 按域拆分与包体治理）**：将 `studio/src/App.tsx` 由 **6,148 行收敛至 1,547 行**，无损拆分为 14 个严格 TypeScript 模块（`appTypes.ts`、`appPermissions.ts`、`appRoutes.tsx`、`JsonEditor.tsx`、`BuildCommon.tsx`、`OverviewPage.tsx`、`CreateBuildPage.tsx`、`BuildsPage.tsx`、`BuildDrawer.tsx`、`ProductsWorkbenchPage.tsx`、`OverlaysPanel.tsx`、`OperationsViews.tsx`、`AuthModal.tsx`、`AppPageRouter.tsx`），保持 `GuardedButton`/`apiEnvironmentLabel`/`permissionDeniedTip` 既有导出与视觉样式零变化；调优 `studio/vite.config.ts` 分组，主应用 chunk 降至 `143.61 kB`、`antd-components` 降至 `294.98 kB`（彻底消除 Vite >500 KB 告警）。
- **验证证据与边界（如实记录）**：
  - **本机累计门禁 `python scripts/verify_cli.py check --suite e2e --json`**：**20/20 全绿（0 警告、0 失败）**——`static` 9/9（含 `ui_quality_gate.py check` 10/10 与双 Grafana Dashboard 校验）、`unit` 7/7（Conductor、Conductor `-race`、`lsapctl -race` 24/24、Studio Vitest 全量 34 文件含 `App.test.tsx` 44/44、Runner Bun 42/42、Python `unittest` 190/190、Fixture Golden）、`e2e` 4/4（Studio 生产构建 419ms 零 chunk 告警、Playwright 桌面+手机全量 E2E、Nomad lifecycle、Runner E2E fixture）。
  - **Conductor 安全专项**：`go test -count=1 -race ./internal/config ./internal/api` 全绿。
  - **`ubuntu-a` 隔离实测（零影响 `vela-collab`）**：
    - 实机 Linux amd64 `lsapctl upgrade` 于 `/tmp/vela-step4-upgrade` 实测：错 `--sha256` 拒止、`--dry-run` 零落盘、`.tar.gz` 升级 v1.0.0→v1.1.0 完整保留 `data/state.db` 与 `var/data/nested.dat`、默认拒绝降级 v1.1.0→v1.0.0、拦截 TarSlip `../pwned.txt` 与跨产品升级、注入损坏 v1.2.0 Compose 触发自动回滚至 v1.1.0（`rolledBack=true` 且运行期数据完好）。
    - 隔离 `infra/deploy/docker-compose.prod.yml`（独立项目 `vela-step4-prod-test`，端口 `127.0.0.1:18995`）全栈启动通过：`postgres:18-alpine` 通过 `001_init.sql` 建全 17 表 → `conductor` 健康 → `studio` 同源反代就绪；实测 `/` 与 `/api/health` 输出 `nosniff`/`DENY`/`Referrer-Policy`、方案 A 同源 CORS 对非白名单 `Origin` 不回显 `Access-Control-Allow-Origin`、超限 JSON 触发 `413 REQUEST_BODY_TOO_LARGE`、本地管理员登录 200；测毕彻底清理全部临时容器、卷、镜像与 `/tmp` 目录，`vela-collab` 保持 200 健康未受影响。

## Step 3 · 生产部署编排、资源清理、CI 门禁与 OpenAPI 对齐（2026-12-13）

需求与验收规范以 [精简版](docs/requirements/step3-ops-ci-and-openapi-alignment.human.md) 与 [详细版](docs/requirements/step3-ops-ci-and-openapi-alignment.ai-spec.md) 为准（基线 `13df707`，零新增第三方依赖，不触碰 `docs/ci-trust-chain-and-super-agent.md` 与 `ubuntu-a` 既有服务）：

- **S3-1（容器镜像、Studio 同源反代、PG Schema 对齐与备份恢复）**：新增 `conductor/Dockerfile`、`studio/Dockerfile` + `studio/nginx.conf`（`VITE_API_URL=same-origin` 同源部署、`${VELA_API_UPSTREAM}` 模板替换、2 GiB 上传与 `/api/` 无缓冲 SSE 反代）及 `.dockerignore`，加固 `runner/Dockerfile`（多阶段编入 `/opt/vela/bin/lsapctl`、合并 `apt`、剔除 Windows 夹具、非 root `vela`）；`studio/src/lib/api.ts` 新增 `resolveApiUrl` 支持 `same-origin` 模式及 `api.test.ts` 单测；`infra/postgres/001_init.sql` 100% 对齐 `PostgresStore.migrate()` 全部 17 张表、5 个 `uploads` 扩展列与 27 个自定义索引并新增 `conductor/internal/store/schema_parity_test.go`；新增纯标准库 Python 3 `scripts/pg_backup_cli.py`（`backup`/`verify`/`restore`，凭据仅经 `PGPASSWORD` 传递）与 `pg_backup_cli_test.py`。
- **S3-2（投递防卡死、后台清理器与优雅停机）**：`conductor/internal/api/notification_dispatch.go` 修复所有早退错误分支均调用 `finishNotificationDelivery(..., "failed", ...)` 消除永久 `queued`；`conductor/internal/store` 与 `api/p3_pruner.go` 新增过期/已撤销 `auth_sessions` 清理器（默认开启，24h 宽限）与过期上传物理清理器（方案 2A 默认关闭 `UPLOAD_PRUNE_ENABLED=false`，严格跳过 `RetentionHold`/永久保留，先删存储字节且缺文件幂等、失败保记录防孤儿、成功后写 `upload.prune` 审计事件）；`conductor/cmd/server/main.go` 改用 `http.Server{ReadHeaderTimeout: 15s, IdleTimeout: 120s}`（不设全局 `WriteTimeout` 保护 SSE 与大文件上传）并经 `signal.NotifyContext` 优雅停机与退出全部后台循环。
- **S3-3（CI 去盲区、`verify_cli.py`、Git Hook 与告警路由补齐）**：移除 `.gitlab-ci.yml` 吞错的 `|| true`，补齐 `git diff --check` 与 `verify_cli.py ts-ratchet`；GitLab/GitHub 双 CI 补齐 `lifecycle_cli.py check` 与 `runner_e2e_cli.py check --fixture` 并统一 `-race` 包清单（含 `./internal/lifecycle`）；`scripts/verify_cli.py` 将 `unit.lsapctl-unit`（`go test -race ./...`）纳入 `unit` 集合；`scripts/git_hooks_cli.py` 扩展棘轮至 `studio/tests/`、预提交覆盖 `runner/` 并校验 `.gitlab-ci.yml` 禁用 `|| true`；`scripts/observability_rules_cli.py` 补齐 5 条 `VelaSecretReference*` 告警与 4 项指标校验，`infra/prometheus/alertmanager-vela.yml` 与 `alertmanager_config_cli.py` 补齐 `category="secret"` 与 `category="notifications"` 专属路由及接收端。
- **S3-4（OpenAPI 164 路由全量对齐与文档纠偏 · 方案 3A）**：`docs/openapi.yaml` 补齐全部 26 条缺失路由（本地认证/用户 8 + 产品/在线配置 4 + 能力/指标/构建策略/E2E 证据 4 + Runner 协议 10）达成 164/164 全量覆盖，新增纯标准库 `scripts/openapi_contract_test.py` 自动断言 Go 路由与 OpenAPI 零漂移、零断链 `$ref`；清理 `docs/architecture.md`、`docs/implementation-plan.md`、`runner/README.md` 与 `infra/dagger/README.md` 的过时描述。
- **验证证据与边界（如实记录）**：
  - **本机静态与专项**：`python scripts/verify_cli.py check --suite static --only-suite --json` **9/9 全绿**（含 `ui_quality_gate.py check` 10/10、`observability_rules_cli.py` 20 条表达式、`alertmanager_config_cli.py` 9 个 webhook）；`conductor` `go vet ./...` + `go test -count=1 -race ./internal/store ./internal/api ./internal/artifact ./internal/config` **全绿**；`lsapctl` `go vet ./...` + `go test -count=1 -race ./...` **PASS**；`runner` `bun run check && bun test` **42/42 PASS**；`python -X utf8 -m unittest discover -s scripts -p '*_test.py'` **182/182 PASS**（含 `pg_backup_cli_test.py` 与 `openapi_contract_test.py` 164/164 零漂移）；`lifecycle_cli.py check`、`runner_e2e_cli.py check --fixture` 与 `git_hooks_cli.py check` 均 PASS。
  - **本机累计 `verify_cli.py check --suite e2e --json`**：**18/20 PASS**（新增 `unit.lsapctl-unit` 后总门禁 20 项；`static` 9/9、`unit` 6/7、`e2e` 3/4 通过）：`unit.studio-unit` 与 `e2e.studio-e2e`（`119945ms` 触及 120s 子进程上限）命中与 Step 1/2 相同的本机 Windows jsdom/Playwright 既有超时抖动；单独复跑 `studio/src/lib/api.test.ts` **38/38 PASS**（30ms）、`src/App.test.tsx` 43/44 通过（`App.test.tsx:462` 耗时 5057ms 紧贴 Vitest 默认 5s 阈值，未放宽超时配置）。
  - **`ubuntu-a` 隔离实测（零影响运行中 `vela-collab` 与 `vela-artifact-pg`）**：
    - 隔离 `postgres:18-alpine`（PG 18.7，临时端口 `127.0.0.1:15439`）重复执行两次 `infra/postgres/001_init.sql`（`ON_ERROR_STOP=1`）幂等通过，核验 **17 张表、27 个自定义索引与 `uploads` 5 个扩展列**齐全；实测 `scripts/pg_backup_cli.py` `backup`（31,731 字节，零密码泄露）→ `verify`（81 条 TOC）→ 拒绝无 `--yes` 恢复 → 拒绝篡改归档 → `restore --clean --yes` 至空库完整还原全部 17 表、27 索引及 6 张种子表行数据（`1|1|1|1|1|1`）。
    - 隔离 `docker build` 构建全部 3 个镜像成功：`conductor`（156MB，非 root `vela`，实连 `001_init.sql` PG18 库验证 `NewPostgresStore.migrate()` 幂等启动、`/api/health` 200、保留 `prod-step3` 数据及 `SIGTERM` 优雅退出 `exit=0`）、`studio`（88.9MB，验证 `envsubst` 上游替换、`proxy_buffering off`、`client_max_body_size 2g` 及 SPA `/builds` 200）、`runner`（868MB，非 root `vela`、内置可执行 `/opt/vela/bin/lsapctl`、`bun 1.4.5`、`dagger v0.21.3`、仅含 `linux_package_packager.py` 无 Windows 夹具）。
    - 清理核验：远端临时容器、临时镜像及 `/tmp/vela-step3-verify` 已全部删除且校验零残留，既有 `vela-artifact-pg`（`Up 8 days`）与协作环境未受影响。
  - **`ubuntu-a` `vela-collab` 实机升级部署与全链路活体验收（2026-12-13）**：
    - 升级前完成完整回滚备份（原 `conductor`/`lsapctl`/`studio-dist`、`vela-linux-runner:pre-5da5a63`，以及用 `scripts/pg_backup_cli.py` 实测生成并验证通过的活体 PG18 快照 `134,813` 字节 / 81 TOC）。
    - 首次在真实 ACL Nomad 1.9.6 上触发 Linux 构建 `91ca0b210aa9` 时，**现场捕获真实跨组件权限缺陷**：Step 3 `runner/Dockerfile` 切为非 root `vela`（动态 `uid=999`）后无法读取 root Nomad 渲染的 `0400` 凭据文件（`EACCES: open '/secrets/vela-runner-auth'`），同时已验证失败终态下 Nomad Variable 自动清理返回 `404`；随即固定 `runner/Dockerfile` `vela` 用户为 `uid/gid 10001` 并在 `conductor/internal/nomad/scheduler.go` 为 Linux 密钥模板设置 `Uid/Gid=10001`（保持 `0400` 权限，root 镜像仍兼容）。
    - 修复并滚动重启后全链路验收通过：Studio 同源模式（`VITE_API_URL=same-origin`）与 `/api/health` 200、`/metrics`（匿名 401 / 鉴权 200 暴露 `vela_secret_reference_store_up`）、Step 1 P0-3（`%2e%2e` 400）、P0-5（`sopsCommand` 400）、P0-6（临时账号 `mustChangePassword` 403→错密 401→改密 200→删除清理）、P0-7（通道读取 200）、Step 3 `SIGTERM` 优雅停机（`shutdown signal received; draining HTTP server` → `packaging api stopped cleanly`）、真实非 root `uid=10001(vela)` Nomad Linux 构建 `28949c5f6401`（`3.0.3-step3.20261213075018`，模板 `0400/10001:10001`，SSE 日志流 8 行零错，终态 Nomad Variable 清理 `404`，`runner-e2e-evidence` 200，`2,350,949` 字节 `verified` 制品下载解包后实跑 `./lsapctl doctor --json` 与 `./lsapctl status --json` 均 `exit=0`）。

## Step 2 · 安全与双端运行时收口（2026-12-13）

需求与验收规范以 [精简版](docs/requirements/step2-runtime-and-security-hardening.human.md) 与 [详细版](docs/requirements/step2-runtime-and-security-hardening.ai-spec.md) 为准。本轮聚焦 5 项安全与双端运行时收口（无新增外部依赖、不触碰既有已发布字节与 `docs/ci-trust-chain-and-super-agent.md`）：

- **S2-1（Nomad 动态 Secret/Auth 接线、构建密钥文件承载与 Variable 全终态清理）**：`conductor/internal/secret/manager.go` 新增 `ResolveBuild` / `SecretEnvPrefix` 读取实时配置；`conductor/internal/nomad/scheduler.go` 新增 `SchedulerDeps` / `NewSchedulerWithDeps` / `CleanupJobVariable`，移除 `Task.Env` 构建密钥明文改为写入任务专属 Nomad Variable `nomad/jobs/<jobID>/builder/package` 的 `build_secrets_json`（无论 `authEnabled` 真假均挂载 Workload Identity 并经模板渲染至 `secrets/vela-build-secrets.json`，Linux `0400` / Windows 沿用 Allocation ACL，`Task.Env` 仅传 `PACKAGING_BUILD_SECRETS_FILE=vela-build-secrets.json`）；`cmd/server/main.go` 将 `authManager` 初始化与 DB hydration 移至调度器前并强制非 dry-run 启用认证校验 `AUTH_RUNNER_TOKEN`（同步收紧 `PUT /api/settings/auth` 返回 `400 AUTH_SETTINGS_INVALID`）；`NomadScheduler.Stop`、`api/server.go`（`completeRunnerTask` 全终态与 `retryBuild` 失败回滚）及 `lifecycle/monitor.go`（心跳超时 `Stop` + `JobStateFailed`/`JobStateComplete` `CleanupJobVariable`）实现全路径 Variable 自动清理与幂等 404 容忍。
- **S2-2（Runner 密钥文件读取、工作区清理、防重定向与安全 YAML）**：`runner/package-runner.ts` 新增 `loadBuildSecretsFromFile` 从 `$NOMAD_SECRETS_DIR/<PACKAGING_BUILD_SECRETS_FILE>` 优先读取构建密钥并兼容回退 `process.env`（格式非法 fail-closed，拒绝路径穿越）；新增 `removeWorkspaceSafely` 在 `runPackaging` 的 `try/finally` 中递归恢复只读权限（不跟随符号链接）并清理临时工作目录（`RUNNER_KEEP_WORKSPACE=true` 保留）；`upload()` 显式加 `redirect: "error"`；`runner/dagger/linux-package.ts` `renderCompose` 增加 `yamlQuote`/`yamlKey` 安全转义并过滤 `undefined`。
- **S2-3（Linux `lsapctl` 运行时契约修复）**：`lsapctl/main.go` 与 `restore.go` 新增无退出副作用的 `selectWorkloads`，按选定工作负载判断提权与 `permission.root`（纯 Docker 或混合清单 `--workload <docker>` 的 `start`/`stop`/`restart` 无需 root/sudo，`/etc/systemd/system` 可写检查仅限 `install`/`uninstall`/`restore`/`doctor`）；`/etc/os-release` 改为逐行精确匹配 `ID=`（支持带引号 `rhel`/`rocky`/`almalinux`，排除 `BUILD_ID=` 与 `ubuntu-core` 误匹配）；`loadManifest` 仅在父目录名为 `rendered` 时向上一级计算 `baseDir`；`status` 在 `!result.OK` 时完整输出后返回退出码 `2`（`--json` 保持单一合法 JSON）。
- **S2-4（Windows 安装器、准备脚本与校验 CLI 收口）**：`runner/windows-installer.ts` 修复 Inno GUID `AppId` `{`→`{{` 转义、移除默认 NSIS 卸载段 `RMDir /r "$INSTDIR"` 改为逐文件 `Delete` + 仅限受控解压子目录清理 + 自底向上非递归 `RMDir`、补齐 Inno `[Languages]` 与 NSIS `MUI2` 语言（支持 `zh-CN`）及 NSIS `RELEASE_NOTES.txt`（`infoBeforeFile`）页面/落盘；`runner/package-runner.ts` 对开启真实 `signtool sign` 的候选构建同样执行 `signtool.exe verify /pa`；更新 `infra/windows/prepare-runner.ps1` 补齐全部 9 个运行时文件并新增跨平台 Python 3 入口 `scripts/prepare_windows_runner_cli.py`；`scripts/windows_runner_check_cli.py` 与 `production_readiness_cli.py` 按方案 B 移除 `wix`、支持 `nsis`（`makensis`）及 Windows 默认安装路径探测。
- **S2-5（Studio 全局容错、SSE 401/403 传播与动态权限提示 · 方案 B 保留助手）**：新增严格 TS 类组件 `studio/src/components/AppErrorBoundary.tsx`（纯 Ant Design `Result`/`Button`/`Space`/`Typography`，通过 `ui_quality_gate.py` 10/10）并在 `main.tsx` 包裹 `<App />`；`studio/src/lib/api.ts` `followBuildLogs` 在 SSE 401 时调用 `notifyAuthRequiredIfNeeded` 清理失效凭据并跳转登录工作台、在 403 `AUTH_PASSWORD_CHANGE_REQUIRED` 时派发强制改密事件；`studio/src/App.tsx` `GuardedButton` 按 `permissions` 动态生成中文角色提示；保持 `AgentCopilotPanel` 原样并同步更新 `studio/tests/e2e/dashboard.spec.ts` 覆盖 403 留页重连去重与 401 清凭据跳登录工作台。
- **验证证据与边界（如实记录）**：
  - **本地静态与专项**：`python scripts/verify_cli.py check --suite static --only-suite --json` **9/9 全绿**（含 `ui_quality_gate.py` 10/10）；`lsapctl` `go vet ./...` + `go test -count=1 -race ./...` **15/15 PASS**（2.497s）；`conductor` `go vet ./...` + `go test -count=1 -race ./internal/secret ./internal/nomad ./internal/lifecycle ./internal/api` **全绿**（`secret` 1.899s、`nomad` 1.841s、`lifecycle` 1.546s、`api` 24.492s）；`runner` `bun run check && bun test` **42/42 PASS**（240 expect() calls）；本机真实 `C:\Program Files\Inno Setup 7\ISCC.exe` 零手写脚本编译 GUID `AppId` `{12345678-1234-1234-1234-1234567890ab}` + `language: "zh-CN"` **PASS**（产出 `2,096,999` 字节 PE `.exe` 并清理临时目录）；`studio` 单独运行 `npm run typecheck && npm test -- --run` **34/34 文件、255/255 用例 PASS**；`python -X utf8 -m unittest discover -s scripts -p '*_test.py'` **161/161 PASS**（22.004s）。
  - **本地累计 `verify_cli.py check --suite e2e --json`**：复跑最终结果 **17/19 PASS**（`static` 9/9、除 `unit.studio-unit` 外 `unit` 5/6、除 `e2e.studio-e2e` 外 `e2e` 3/4 通过）：`unit.studio-unit` 命中本机既有 `App.test.tsx:463` 5s 默认超时（同 Step 1 记录，单独运行 255/255 通过）；`e2e.studio-e2e` 因新增 2 条 SSE 401 用例后总数 116 条在 Windows 下触发 `verify_cli.py` 120s 子进程上限（`120004ms`）。未放宽任何超时，单独运行全量 `npx playwright test` 通过 102/103 活动用例（含全部 4 条 `实时日志` 403 重连去重与 401 跳转登录用例），其中并行负载下超时的 `ui-acceptance.spec.ts` 单独复跑 **9/9 PASS**（1 skipped，29.0s）。
  - **`ubuntu-a` 隔离 live 验收（零影响运行中 `vela-collab` 服务与数据库）**：
    - 交叉编译 Linux amd64 `lsapctl` 于 `/tmp/vela-step2-lsapctl-*` 以非 root（`airocov`, uid=1000）实测：纯 Docker `doctor --json`（exit 0, `ok: true`, 无 `permission.root`）、纯 Docker `start --dry-run`（未传 `--no-elevate`, exit 0 无 sudo 提权）、混合清单 `start --workload web --dry-run`（exit 0）、异常 `status --json`（**exit 2** + 单一合法 JSON `ok: false`）、平铺 `./lsapctl-runtime.json` 正确将 `baseDir` 解析为当前目录（exit 0）。
    - 在隔离临时端口（`127.0.0.1:14646/14647/14648`，独立 `data_dir=/tmp/vela-step2-nomad-*`）启动临时 `nomad agent -dev`，使用编译后的真实 `NomadScheduler` + `secret.Manager` 针对 `authEnabled=false` 与 `authEnabled=true` 两种模式提交 Docker 任务（`redis:7.4-alpine`）：实测 Nomad Job spec 零密钥明文、`Task.Env["PACKAGING_BUILD_SECRETS_FILE"] == "vela-build-secrets.json"`、容器内 `$NOMAD_SECRETS_DIR/vela-build-secrets.json` 以 `0400` 权限渲染出精确 JSON 密文且容器环境变量 `ENV_LEAK=NO`、`CleanupJobVariable` 删除 Variable 后 Nomad API 返回 `404` 且二次调用幂等返回 `nil`。
    - 清理核验：远端 `/tmp/vela-step2-*` 已彻底清除（`TMP_CLEAN`）、临时 Nomad 进程与 `14646-14648` 端口已关闭（`EPHEMERAL_PORTS_CLEAN`）、既有 `vela-collab` Nomad（`127.0.0.1:4646` PID 2879945）保持 HTTP 200 未受影响、本机临时交叉编译产物已全部清理。

## Step 1 · P0 阻塞项止血与安全加固（2026-12-12）

需求与验收规范以 [精简版](docs/requirements/step1-p0-blockers-hardening.human.md) 与 [详细版](docs/requirements/step1-p0-blockers-hardening.ai-spec.md) 为准。本轮聚焦 7 项 P0 止血与安全边界加固，不新增外部依赖、不触碰既有已发布字节与 `BuildLock`：

- **P0-1（Studio UI 门禁修复）**：`studio/src/components/BuildExecutionGraph.tsx` 与 `execution-graph.css` 将原生 `<button>` 替换为 Ant Design `Button`（`type="text"`，保留无障碍与语义令牌样式），`ui_quality_gate.py check` 恢复 10/10 `[OK]`。
- **P0-2（PG 启动播种防覆盖）**：`conductor/internal/store/postgres_store.go` 将 `seedProducts` 冲突子句改为 `on conflict (id) do nothing`，重启保留数据库已修改 Manifest，同时仍正常导入磁盘新增种子产品。
- **P0-3（Overlay 路径穿越防护）**：`conductor/internal/store/overlays.go` 增加 `validateOverlayProductID` 严格校验并收紧 `validateOverlayName`，全部 Overlay 读写切换至 `os.OpenRoot(productsDir)`（共享回退仅使用受验 `kind`/`name` 经 `os.OpenRoot` 读取），违例统一映射 `400 VALIDATION_INVALID_REQUEST`。
- **P0-4（`lsapctl restore` 保护运行期数据）**：`lsapctl/restore.go` 合并当前与待恢复 Manifest 的 `effectivePreservePaths`，备份不含受保护路径时通过递归 `cleanDirExcept` 与 `copyDirFiltered` 原样保留运行期目录及其祖先目录结构（含嵌套如 `var/data`）；备份包含数据时仍按备份覆盖恢复；`RestoreResult` 追加可选 `preservedPaths`（`omitempty`）。
- **P0-5（Secret Backend 动态配置受信边界 · 方案 A）**：`conductor/internal/config/config.go` 新增可选 `SECRET_ALLOWED_FILE_DIR`；`conductor/internal/secret/manager.go` 在 `TestSettings` 与 `ApplySettings` 强制校验 `sopsCommand` 锁定、`vaultAddr`/`nomadAddr` 与启动配置同源锁定、以及 `secretFile`/`sopsFile` 符号链接解析后的目录边界，违例返回 `400 SECRET_BACKEND_POLICY_VIOLATION`；`resolver.go` 使用 10s 超时且阻断跨源重定向的 HTTP 客户端与 2 MiB 响应体上限；`api/secret_backend_settings.go` 增加 64 KiB Body 限流；`studio/src/components/SecuritySettingsPage.tsx` 将 `sopsCommand`/`vaultAddr`/`nomadAddr` 设为只读展示并附目录边界说明。
- **P0-6（改密 401 误踢出修复 + `mustChangePassword` 硬强制 · 方案 A）**：`studio/src/lib/api.ts` 修正 `/api/auth/change-password` 401 豁免避免输错旧密码误清空会话与草稿，并监听 `403 AUTH_PASSWORD_CHANGE_REQUIRED`；`studio/src/App.tsx` 与 `UserManagementPage.tsx` 完成登录/启动 `/api/auth/me` 同步与不可关闭强制改密弹窗闭环；后端 `api/auth.go`、`local_users.go`、`server.go`、`channel_pointers.go` 在 `requireAuth` 及直接鉴权下载/Token 模式通道端点强制拦截 `MustChangePassword=true`（仅豁免 `GET /api/auth/me`、`POST /api/auth/change-password`、`POST /api/auth/logout`），改密后显式返回 `user.mustChangePassword: false` 与新会话令牌。
- **P0-7（消除只读与公开通道全表锁 · 方案 A）**：`store.Store` 新增 `ListChannelAccessPolicies()`，`PostgresStore` 改为精准无锁 `SELECT`、`JSONStore` 改为单文件读取，`api/channel_pointers.go` 与 `secret_reference_governance.go` 只读与公开通道路径移除 `ReleaseTransaction`，并保持「先鉴权、后查指针」语义。
- **验证证据与边界（如实记录）**：
  - **本地静态与专项**：`python scripts/verify_cli.py check --suite static --only-suite --json` **9/9 全绿**（含 `ui_quality_gate.py` 10/10）；`lsapctl` `go vet ./...` + `go test -count=1 -race ./...` **9/9 PASS**；`conductor` `go vet ./...` + `go test -count=1 -race ./internal/config ./internal/secret ./internal/store ./internal/api` **全绿**；单独运行 `studio` `npm run typecheck` + `npm test -- --run` **33/33 文件、248/248 用例 PASS**。
  - **本地累计 `verify_cli.py check --suite e2e --json`**：首次运行 **18/19 PASS**（`static` 9/9、`e2e` 4/4 含 Playwright E2E 全绿；仅 `unit.studio-unit` 在未改动的旧用例 `studio/src/App.test.tsx:462` 命中 Vitest 默认 5000ms 超时）；无并行任务复跑 **17/19 PASS**（`unit.studio-unit` 3 个旧重型 AntD 用例命中 5s 默认超时、`e2e.studio-e2e` 于 128.1s 超时失败）。经源码核验，`studio/src/App.tsx` 新增 `getCurrentAuthMe()` 仅在 `authType/source === "local"` 时触发，不影响 `App.test.tsx:462`（静态角色 Token），属本机 Windows jsdom/负载下既有 5s 默认超时抖动（未放宽测试超时配置）。
  - **`ubuntu-a` 隔离 live 验收（PG 18.7 + Linux amd64 二进制，零影响既有服务）**：
    - 临时库 `vela_step1_p0_accept_*` 经 SSH 隧道运行 `go test -count=1 -v ./internal/store -run '^TestPostgres'`：**8/8 活动用例 PASS**（含 P0-2 `TestPostgresSeedProductsPreservesModifiedManifest`、P0-7 `TestPostgresLockFreeReleaseChannelAndPolicyReads`、`TestPostgresReleaseTransactionRollbackCASAndOutbox`、`TestPostgresGitLabHubLedger` 等；`TestPostgresInboxProcessRestart` 按设计因需双阶段容器重启而 SKIP）。
    - Linux amd64 `lsapctl restore --no-elevate --yes --json` 在 `/tmp/vela-step1-*` 实测默认备份保留 `data/` 与 `logs/`、嵌套 `var/data` 保留且清理兄弟目录、`--backup-data` 备份按快照覆盖恢复，全部通过。
    - 临时 Linux amd64 `conductor`（独立回环端口 + 临时 PG 18.7 库 `vela_step1_p0_live_*`）实测 P0-2 改 Manifest 重启持久化、P0-3 `%2e%2e` 返回 400、P0-5 `sopsCommand="/bin/sh"` / 跨源 `vaultAddr` / `/etc/passwd` 全部返回 `400 SECRET_BACKEND_POLICY_VIOLATION`、P0-6 强制改密全链路及 P0-7 + P0-6 跨切面通道鉴权全部通过。
    - 清理核验：SSH 隧道与临时进程已停、`/tmp/vela-step1-*` 已删（`CLEAN_TMP`）、两个临时 PG 库已 `DROP DATABASE`（`remaining_step1_dbs=''`）、既有 `vela-artifact-pg` 容器及协作环境未受影响。

## P0 双端安装包交付闭环：Linux 离线交付加固 + Windows Inno/NSIS 双引擎与元数据（2026-12-10）

需求以 [精简版](docs/requirements/p0-dual-target-packaging-delivery.human.md) 与 [详细版](docs/requirements/p0-dual-target-packaging-delivery.ai-spec.md) 为准。已完成双端实现、全仓门禁、本机真实 Inno Setup 7 编译/静默安装实测及 `ubuntu-a` 真实 Linux Nomad 打包与容器内 `lsapctl` 离线安装实测：

- **Conductor 模型、校验与锁扩展**：`TargetConfig` 新增 `preservePaths`（Linux 受保护路径）与 `installerMetadata`（Windows 品牌/版本元数据及 `.ico` 图标），校验 `windows.config.installer` 枚举（`inno` / `nsis`）；`BuildLock` 新增可选 `linuxRuntime` 与 `windowsInstaller`（锁定引擎、元数据及 `iconUploadId` 的 `URI`/`SHA-256`），`downloadRunnerInput` 授权 Runner 按锁定校验下载图标。
- **Linux 离线交付（`lsapctl` + Runner）**：`rendered/lsapctl-runtime.json` 同步输出组件实际落盘 `file` 与 `preservePaths`；`lsapctl install` 支持对 `type = "docker-image"` 单文件组件自动执行 `docker load -i`（新增 `--skip-docker-load`），重装时保留目标目录已有受保护路径（默认 `data`/`logs`）不被覆盖，安装前备份默认跳过受保护目录（新增 `--backup-data` 显式包含）。
- **Windows 双引擎（Inno Setup / NSIS）与元数据**：新增 `runner/windows-installer.ts`，支持 `inno` 与 `nsis` 双引擎零手写脚本自动生成、自定义 `setup.iss`/`setup.nsi` 增强（含在线配置文件覆盖）、`.ico` 魔数与 SHA-256 校验，以及全量锁定 `configFiles` 与自定义 `targetPath`/解压目录自动写入安装清单；同步更新 `runner/Dockerfile`。
- **Studio 界面闭环**：`ManifestTargetAndDefaultsEditor.tsx` 支持 Linux `preservePaths` 标签配置、Windows `inno`/`nsis` 下拉切换及元数据与 `.ico` 上传表单。
- **验证证据与边界**：
  - 全仓自动化门禁：`lsapctl` `go vet && go test -race ./...` 全绿；Conductor `go vet && go test -race ./internal/manifest ./internal/resolver ./internal/api` 全绿；Runner `bun run check && bun test` 35/35 全绿；累计 `verify_cli.py check --suite e2e` 清理临时产物后 `static` 9/9 + `unit` 6/6 + `e2e` 4/4（19/19）全绿。
  - **Windows 真编译实测**：本机真实 Inno Setup 7（`ISCC.exe`）零手写 `setup.iss` 编译出 `2,034,598` 字节 PE `.exe`，PowerShell `VersionInfo` 核验公司/版权/描述/版本号一致，`/VERYSILENT /CURRENTUSER` 静默安装核验 `conf/app.yaml`、`plugins/db/pg_ctl.exe`、`components/app-core.bin` 落盘后静默卸载清理完毕。NSIS 引擎通过脚本生成、元数据/图标/受控清单注入与模拟 `makensis` 单测验证（本机未安装 `makensis.exe`，待装有 NSIS 的 Windows 节点再做真编译实测）。
  - **`ubuntu-a` 真机部署与 Linux 离线实测**：部署新版 Conductor、`lsapctl`、Studio（`index-CRZMWTcO.js`）及 `vela-linux-runner:collab`（`sha256:d3f809295cb0...`）；真实 Nomad 构建 `c1560a776d22`（`5,250,123` 字节）拆包后在隔离 root 容器内实测 `./lsapctl install` 自动 `docker load` 导入 `vela-p0-offline-probe:2.2.0`（`sha256:58b5d112...`），二次覆盖安装验证 `data/` 未被覆盖且默认备份跳过 `data/`，临时测试镜像、配置与目录已全部清理。

## 产品自定义组件、在线配置文件覆盖与升级制品打包锁定（2026-12-10）

需求以 [精简版](docs/requirements/product-components-config-files-and-packaging.human.md) 与 [详细版](docs/requirements/product-components-config-files-and-packaging.ai-spec.md) 为准。按 4 步完成交付（升级执行动作 `lsapctl upgrade` 明确留待后续 Phase）：

1. **Step 1（Conductor 模型、双存储与 API）**：扩展 `Component` / `ResolvedComponent` 支持 `targetPath`、`extract`；新增 `ProductConfigFile` / `ResolvedConfigFile` 与 `BuildRequest.configFileOverrides`、`BuildLock.configFiles`；实现 `JSONStore`（`product_config_files.json`）与 `PostgresStore`（`product_config_files` 表）双存储及产品克隆复制；实现四层配置文件覆盖（`disk < default < profile < customer < build`）+ 占位符渲染 + 路径黑名单/UTF-8/1 MiB/明文私钥拦截 + `secret:<name>` 扫描治理 + `GET/PUT/DELETE /api/products/{id}/config-files` 与审计事件。
2. **Step 2（Runner 配置落盘与组件安全解压）**：新增纯 TS 安全归档解压模块 `runner/archive-extract.ts`（支持 `.tar.gz`/`.tgz`/`.zip`，拦截 TarSlip/ZipSlip/外链/超限炸弹）；升级 `runner/package-runner.ts` 与 `runner/dagger/linux-package.ts` 支持配置文件落盘 + 行内 `secret:` 注入、组件 `targetPath` 原样放置或安全解压（移除冗余临时归档）、输出 `rendered/config-files.json` 与 `lsapctl-runtime.json` 扩展元数据；同步更新 `runner/Dockerfile`。
3. **Step 3（Studio 界面闭环）**：升级 `ManifestComponentSources.tsx` 支持自助新增/编辑/删除产品组件与落盘/解压配置；新增 `ProductConfigFilesPanel.tsx` 在线配置文件工作台（默认/环境/客户三层切换、在线编辑、生效渲染预览、恢复继承）；在创建构建向导接入单次构建临时配置覆盖，在构建详情抽屉展示组件落盘路径与锁定配置文件内容。
4. **Step 4（全仓门禁与 `ubuntu-a` 实测）**：执行累计 `python scripts/verify_cli.py check --suite e2e --json` 并在 `ubuntu-a` 部署验证。

## Studio 全站表格视觉统一（方案 B 卡片容器 + 方案 A 状态圆点与双行主列，2026-12-10）

基于用户选定的「方案 B（Shadcn 卡片容器）+ 方案 A（Linear 状态圆点与双行主列）」融合方案，在严格保持 Ant Design 5 单组件库与 `--vela-*` 语义令牌体系下完成全站 11 个页面/编辑组件共 24 张表格视觉统一：

- 新增通用表格原语 `studio/src/components/TablePrimitives.tsx` 与 `studio/src/components/table-primitives.css`（`TableCard`、`StatusDot`、`PrimaryCell`、`MonoText`、`SubtleChip`），并在 `studio/src/theme/tokens.{ts,css}` 同步新增 `--vela-shadow-card`（75 个令牌 1:1 对齐）。
- 统一 `studio/src/styles.css` 中 `.vela-table-surface` 卡片边框、表头去竖线分隔、细发丝横线、悬浮反馈与内嵌分页栏样式；消除 `1280px` 展开侧栏下 `Runner` 表头截断与中文字段生硬折行。
- 覆盖范围：`App.tsx`（总览最近构建、构建队列、Runner、手动上传、产品配置修订、覆盖配置、审计日志、构建详情流程运行/锁定组件）、`ProductReleasePage`（发布单、通道指针、平台绑定封包）、`ComponentDeliveryPage`（组件目录、原始存储、构建请求）、`GitLabProjectHubPage`（纳管项目、流水线、任务日志）、`GitLabIntegrationPage`、`OCIRegistryPage`、`SecretReferencePage`、`UserManagementPage`、`NotificationRoutingPage`、`AdvancedWorkloadEditor`、`ManifestComponentSources`。
- 验证基线：`python scripts/verify_cli.py check --suite e2e --json` 累计 19/19 通过（含 `ui_quality_gate.py` 10/10、`directionalBorders=16/22`、Studio Vitest 29 文件 229/229、Playwright Chromium + Mobile Chrome 全量通过与截图复核），并构建部署至 `ubuntu-a`（`http://192.168.1.1:18080`）。

## Nomad/Dagger 架构文档、Windows 可选签名、Manifest 编辑优化与 Vela 信任检查链（2026-12-10）

需求以 [精简版](docs/requirements/optional-signing-manifest-ux-and-ci-trust.human.md) 与 [详细版](docs/requirements/optional-signing-manifest-ux-and-ci-trust.ai-spec.md) 为准。本轮在 `feature/inbox-integration-test` 上交付四项能力：

1. **Nomad 与 Dagger 架构文档**：新增 [docs/nomad-and-dagger-architecture.md](docs/nomad-and-dagger-architecture.md) 并同步 [docs/architecture.md](docs/architecture.md)，明确 Conductor、Nomad、Bun Runner、可选 Dagger 内核与 Windows `raw_exec` 四层边界、`USE_DAGGER_FOR_LINUX=true/false` 取舍及 Milestone A 远程 Dagger Engine 演进路线。
2. **Windows 代码签名构建/发布时可选**：`GET /api/capabilities` 暴露非敏感 `windowsSigningConfigured` 状态；`BuildRequest`、`ProductRelease` 与重封包动作支持 `windowsSigning` 可选开关（覆盖候选构建及 `beta`/`rc`/`stable` 全部通道）；显式开启但服务端未配置 `WINDOWS_SIGNING_CMD` 时返回 `400 WINDOWS_SIGNING_NOT_CONFIGURED`（Fail-Closed）；Nomad 调度在跳过签名时显式不注入 `WINDOWS_SIGNING_CMD` 并写入 `VELA_WINDOWS_SIGNING_ENABLED=false`；Runner 回传 `windowsSigned` 并在构建详情、发布目标表及可复现性报告中明确标注「已签名 / 未签名（已跳过）/ 未签名」。
3. **产品清单（Manifest）编辑体验优化**：抽离 `studio/src/components/ManifestTargetAndDefaultsEditor.tsx` 支持目标打包模板映射与默认运行时配置（端口/客户/密码策略/模块）结构化增删改；增强 `studio/src/components/AdvancedWorkloadEditor.tsx` 支持结构化环境变量键值编辑（保留 JSON 源码切换）、组件 ID 自动联想及一键复制/删除工作负载。
4. **Vela 自身提交与 CI 信任检查链**：新增跨平台 Python 3 本地钩子入口 `scripts/git_hooks_cli.py`（`install`/`pre-commit`/`pre-push`/`check`）与 `.githooks/pre-commit`、`.githooks/pre-push`，并新增 `.github/workflows/vela-ci.yml` 与 `.gitlab-ci.yml` 两套分层并行流水线配置（统一锚定 `scripts/verify_cli.py`）。

## 站内信多账号升级（累计门禁通过，ubuntu-a 现场验收部分通过）

用户确认：按通知类型映射五角色；固定角色 Token 按共享身份；旧全局已读所有账号继承、旧未读维持未读；按每读者 `readAt` 计算保留期，只清理过期个人已读详情，仍有未读用户时不得删除通知。通知类型矩阵、首次提醒基线、可见态轮询、合并/筛选/深链、清理不复活已读的契约见上述双文档。Phase 14 已实现五角色类型权限、服务端读者身份、双存储个人已读、旧全局基线继承、超期个人时间压缩与中文通知；Conductor vet/test/全包 race 及真实隔离 PG18 迁移、回滚、双账号进程重启通过。最后收紧标准 OIDC `sub` 后，受影响 API/store race 再次通过。实现与证据边界见 [后端交付记录](docs/plan/reviews/inbox-multi-reader-backend-2026-12-08.md)。Phase 15 已实现 12 秒可见态轮询、首次静默基线、切号隔离、合并提醒、筛选和五类安全深链；Studio 类型检查、全量 Vitest/Playwright、生产构建及 Kettu 桌面/手机检查通过。最终累计 19 项中 17 项通过，Runner 缺少 `tsc`；Python 145 项测试出现 1 个 error，单独复跑 145/145 通过，原错误原因未确定。详见 [Studio 交付记录](docs/plan/reviews/inbox-multi-reader-studio-2026-12-08.md)。Phase 16 的独立复审、部署及 live 未执行，未推送。

| 增量 Phase（Milestone MVP 内） | 可独立验收交付 | 验收集合与边界 |
|---|---|---|
| 14 | Conductor 身份作用域、类型角色矩阵、JSONStore/PG per-reader 已读、旧数据迁移/清理、中文通知 | 已实现并验证：Conductor `go vet ./...`、`go test ./...`、`go test -race ./...`，PG18.7 迁移/并发/事务回滚/双账号实际进程重启均通过；未运行全仓累计验收，不覆盖无关本地改动 |
| 15 | Studio 可见态轮询/首次基线、Ant Design 合并提醒、筛选及五类跳转 | 已实现；Studio typecheck、全量 Vitest/Playwright 与生产构建通过，站内信专项 Vitest 23/23、Playwright 10/10；Kettu 1280×900 / 390×844 合成数据交互检查完成 |
| 16 | 累计 `python scripts/verify_cli.py check --suite e2e --json`、独立复审、受控 ubuntu-a 协作部署 | 2026-12-08 通知缺口修复后累计 static/unit/e2e 19/19 通过（包括 Runner Windows `tar` 路径修正）；Playwright 通知专项 Chromium 9/9。已将 HEAD `34b68c0` 的 Conductor 与 Studio 静态资源部署至 `/home/airocov/vela-collab`（`18080/18088`），构建时显式设置 `VITE_API_URL=http://192.168.1.1:18080`，浏览器登录、通知列表 200、单条「查看」跳构建并已读（8→7）通过。真实 PG18 上创建 viewer/qa 两个临时账户，同一构建通知隔离已读及 Conductor 进程重启后持久化通过，账户已删除。真实构建 `72f56cab7448` 首次因 Nomad 缺少 `vela-linux-runner:collab` 镜像失败；补齐协作专用镜像（使用现有 golang:1.26.5-bookworm 基础层、Bun 1.4.5 和现有 lsapctl，`USE_DAGGER_FOR_LINUX=false`）后，同一构建 attempt 3 成功，5,236,579 字节制品及 SHA-256 核验为 verified。新 `build.preview_ready` 中文通知包含「构建器已产出候选安装包」，浏览器点击「查看」跳转 `/builds?build=72f56cab7448` 并标已读，通知未读数 9→8；运行镜像摘要 `sha256:83577fb3c5a20ca9de092e339eecc940f6beb027438ed82d4ccfafb442f63552`。临时镜像构建上下文和浏览器凭据已清理。用户明确选择不备份数据库；独立复审未有可记录的结论，不宣称通过。`*:8081` 和既有 GitLab、RustFS、Astrum、PG 容器未触碰。 |

## Studio 提示层级收敛（代码待推送）

按常驻风险／可恢复错误／短时反馈／辅助说明四层处理设置和集成提示：安全配置测试成功改为行内说明，S3 连接成功改为辅助文字（失败和 Bucket 缺失仍常显），GitLab 代码源探测改为状态标签＋说明，Webhook 未配置与重复项改为紧凑状态，事件处理原因改为明细文本；保留 Object Lock 风险和连接错误。与原始存储、OCI、通道门禁、助手改动一同交付；InlineNotice、Agent 上下文及集成状态提示去掉装饰性边框，保留输入框与表格等功能性边界。本轮已逐处处理当前 Studio 源码中的 `<Alert>`（静态搜索为 0），不等于所有提示状态均经真实环境验收。本次本地累计 `python scripts/verify_cli.py check --suite e2e --json` static/unit/e2e 19/19 通过（Studio Vitest 27 文件 221/221）；本地 Vite 浏览器检查产品配置空态、原始存储/输出存储及助手上下文无框样式，但无后端，真实连接成功/失败、Bucket 缺失、GitLab 降级及重复 Webhook 等流程仍未验收；本轮 UI 未部署。本轮按原有四层契约审查余下提示：来源未配置为空态辅助说明；来源已失效或 JSON 解析失败须常显并可恢复；Job Artifact 发布限制、Astrum Object Lock 与高级输入凭据警告须常显；构建预检失败保留错误列表，成功收敛为紧凑状态；离线/在线镜像交付方式为辅助说明。保留失败路径及原有权限/保存门禁，不引入新的请求或依赖。

## 阶段一与阶段二交付与 live 证据（2026-12-07）

本轮完成第一阶段（自助化策略与产品定义闭环）与第二阶段（`lsapctl` 运行时加固与 `ubuntu-a` 受控真实 Linux 打包切换），并在 live 实测中捕获并修复 4 个真实生产边界缺陷（`runner/Dockerfile` 遗漏 `repackage.ts`、`runner/dagger/linux-package.ts` 非 Dagger 模式顶层加载 `@dagger.io/dagger`、S3 产物存储下 `manual-upload` Runner 下载误走组件输入 S3 桶检查、`PostgresStore.seedProducts` 遇到仅含克隆模板目录时阻断重启，以及 `lsapctl` 无 systemd 工作负载时强制调用 `systemctl daemon-reload`）。

| 检查 | 观察结果 | 证据边界 |
|---|---|---|
| 累计 `e2e`（含 static + unit） | `python scripts/verify_cli.py check --suite e2e --json` 全绿通过 | 本地源码与自动化门禁，含 Go vet/test/-race、Studio typecheck/Vitest/build/Playwright、Runner check/test、Python unittest、Fixture Golden |
| `lsapctl` 专项与竞态 | `cd lsapctl && go vet ./... && go test -race ./...` 通过 | 覆盖 `status --json` 单一 JSON 契约、`restore` 列表/预演/停服/回滚前安全备份/恢复与非法路径拒绝 |
| `ubuntu-a` 阶段一 live API | 管理员登录、托管策略 `PUT /api/component-build-policy`（`X-Vela-Policy-Origin: managed`）、空白产品 `POST /api/products`、重名 `409 PRODUCT_ALREADY_EXISTS`、克隆 `lsap -> live-clone-lsap`（含模板文件）与 Conductor 重启全部通过 | 针对 `http://192.168.1.1:18080` + PG18 真实协作实例 |
| `ubuntu-a` 阶段二真实 Linux 构建 | `DRY_RUN=false` + 受控单节点 Nomad 1.10.5（`127.0.0.1:4646`，开启 ACL 与 Docker 驱动，`meta.node_class=linux-packager`）+ `vela-linux-runner:collab` 完成构建 `e44814907d9a`（`queued -> succeeded`），产出真实 5.2MB `.tar.gz` 并上传至 RustFS `vela-collab-artifacts`，下载 SHA256 一致 | 本轮走 `USE_DAGGER_FOR_LINUX=false` + 预编译 `lsapctl` 路径；未启用 Windows 真机签名与公网生产 IdP |
| `ubuntu-a` `lsapctl` 真实包实测 | 从构建产物解包执行 `doctor`（宿主机 exit=0），在隔离容器内完成 `install -> status --json -> 二次 install -> restore --list --json -> restore --yes --json -> uninstall`，验证单一 JSON（`lsapctl.status/v1`、`lsapctl.restore/v1`）、状态文件恢复与 `inst-pre-restore-*` 安全备份生成，临时目录已清理 | 未改动宿主机系统目录、宿主机 systemd 或既有无关容器/端口（`*:8081` 未受影响） |

## 本轮交付与验证证据（2026-12-05）

交付基线为 `2f1198509511214c17d7626b1f541c64dbeade59`，本轮隔离候选补丁覆盖 Phase 3 至 7、9、11 及 Phase 12、13 剩余代码。Phase 1 至 12 的实现及本地契约已交付，不等于 Milestone MVP 或生产就绪。未推送、未部署、未修改生产配置或触发真实通知。

### 验证结果与限制

| 检查 | 观察结果 | 证据边界 |
|---|---|---|
| 累计 `e2e`，包含 static/unit | 15 项通过，3 项失败 | 初始报告 `mvp-e2e-report.json` 原样保留，不冒充整套全绿 |
| 三处失败的修正专项 | 差异空白、Studio 类型及发布单 15 项测试、Conductor API 包全部通过 | QA 测试 fixture 补齐令牌；开关使用精确名称正则；`.env.example` / YAML 明确 LF；未重跑不受影响集合 |
| 本轮其它通过记录 | Studio 183、Runner 23、Python 139 项测试；Go 非 API 包、核心 race、Fixture Golden | 来自同一隔离候选补丁累计运行；不是生产路径证明 |
| 本轮 e2e 记录 | Studio 生产构建、Playwright、生命周期及 Runner Auth fixture 通过 | Playwright 含桌面/手机；协议 fixture 不等于真实 Nomad 派发 |
| PostgreSQL 18 专项 | `TestPostgresReleaseTransactionRollbackCASAndOutbox`、`TestPostgresGitLabHubLedger` 的 4 个子场景通过 | 真实隔离数据库，事务回滚、文档 CAS、outbox、持久化/重启/并发终态领取 |
| 实际浏览器 | 发布工作区、项目中心及 OCI 配置已打开；发布工作区桌面/390px 检查 | 手机文档宽 390px、表单宽 358px，仅表格内部滚动；发布页无 console error；不声称空目录已接真实上游 |
| 强制 live | `status=fail ok=0 warn=0 fail=8` | GitLab、OIDC、Object Lock、Nomad、认证 Runner、Windows、保留和通知路由缺少受控环境配置；未把跳过记为通过 |
| Astrum/RustFS 四组合 | 前一检查点已有真实存储专项 | GitLab 运行事实仍为 HTTP fixture；本轮未重跑四组合，不外推完整部署 |

原始累计报告和 live 报告位于隔离 worktree 的 `.tmp/mvp-e2e-report.json`、`.tmp/mvp-live-report.json`，属于本地证据，不进入源码提交。前一检查点存储专项仍保留于 `conductor/.tmp/artifact-preview/`。代码、HTTP fixture、真实服务专项和完整部署验收分别陈述。

### 补充 live 专项证据（2026-12-05）

基线检查点为 `adb1d1695517825f361a5214611c18383477035c`。以下为后续隔离专项，不改写上表初始失败报告，也不将不同环境的专项拼成一次完整部署成功。源文件、镜像/工具版本、实际结果与清理记录保存在 `conductor/.tmp/mvp-live-20261205/`，该本地目录不进入提交。

| 专项 | 已观察到的结果 | 证据边界 |
|---|---|---|
| RustFS 1.0.7 Object Lock | 真实写入、读回 GOVERNANCE/1 天与 Legal Hold；自有对象版本及临时 bucket 已删除 | 单项 Go 集成及 S3 读回；不是生产 COMPLIANCE 保留审批；既有测试使用合成 digest，不能据此宣称归档摘要与内容已一致 |
| Nomad Linux 1.10.5 | ready `linux-packager`、最小权限 ACL、匿名读取拒绝、ACL 管理拒绝、不带客户端证书拒绝均通过 | 首次在启动时联网安装 `iproute2` 导致就绪失败；改为先准备一次性镜像后专项通过。原失败及空资源清理证据保留；不代表 Windows/Runner 派发 |
| 真实 Conductor 保留与下载 | 匿名 401、restricted viewer 403、授权字节摘要一致；非空 expired 样本返回 410 `ARTIFACT_EXPIRED`，保留 CLI 成功 | 独立 JSONStore 与真实本地字节；只回拨自有测试记录时间，不等于仓库 WORM 或发布 Hold 全量验收 |
| 真实 Conductor 通知 | 两条 managed route 实际 POST 到受控本地接收端，Outbox `sent`/204；真实缺失字节触发 critical 通知，CLI 实际发送 | 非企业/公网通知；初次 API 报告保留连接重置失败，后续专项成功不改原报告；未修改产品代码来压制重置 |
| Keycloak 26.4.7 与真实 Conductor | HTTPS discovery/JWKS、真实 RS256 service-account token、外部 operator 角色映射和受保护 API 200；无 token/伪造/篡改签名 401、admin-only 403；生产模式 OIDC 检查 28 项全通过 | 临时 CA 仅注入子进程，未修改系统信任；不含浏览器 Authorization Code/PKCE 或 broker 换码与撤销。容器/网络/凭据/证书/二进制/隧道已清理，端口关闭 |
| GitLab 真实主路径 | 阻塞；四台可达主机未发现已配置授权的 GitLab 实例或凭据，现有资源不满足安全安装条件 | 未拉取镜像、创建项目或触发 Pipeline；Generic Package 检查不能证明新清单来源核验路径。下一步与负面场景见本地 `gitlab/acceptance-contract.json`，尚未执行 |
| 凭据传递回归 | 就绪聚合器凭据不进子进程 argv；OIDC code/verifier 环境读取；RustFS SSH 使用 UTF-8 字节标准输入及 POSIX 引用 | 隔离 Python 34 项通过；最终 SSH 字节调整后 RustFS 9 项再次通过。真实 SSH 哨兵值按摘要核对一致；不是八项 live 全绿 |
| Nomad 任务变量路径修正 | Windows 真实派发暴露 `/runner` 子路径无隐式授权；变量创建、模板、清理统一为精确 task 路径 | 新回归已观测旧实现失败；修正后 Nomad 包通过，隔离 HEAD 加同一补丁再通过。真实 Windows 新派发另行记录，不用扩大 ACL 换取通过 |
| Windows Nomad 1.9.6 真实派发 | Build `b732155ca4ad`、Job `pkg-lsap-b732155ca4ad-a1` 的真实 raw_exec allocation 完成认证 Runner、Inno Setup 7 编译、SignTool 签名、final/checksum 绑定及静默安装；安装 payload 摘要一致；Runner E2E 10 项 OK | allocation 内 Windows gate 通过，配置的 Linux-style Bun cache 路径不存在产生 1 项非失败 warning；仅临时自签身份，未加 Root/TrustedPublisher、未联系时间戳服务，生产可信签名仍阻塞。自有 Job/Variable/node/process/workspace/证书已清理 |
| Nomad HTTPS 客户端回归 | Runner/Windows 两个验收器按 Nomad CA 和 client identity 连接，不把该身份发送给 Conductor | 真实 TLS 握手正反例及隔离基线红例留存；最终补丁在隔离 HEAD 的 27 项专项测试通过，出现 1 条既有 HTTPError ResourceWarning。该专项不替代生产签名或统一 live 全绿 |
| OCI Registry 部署预检 | 最初 Docker Hub manifest/TCP 连接超时，无镜像或新资源；原回执保持失败 | 此后通过可达的 GitHub 官方 Distribution 发布源完成下项部署，不把初始超时外推为所有源不可用 |
| 发布与回滚真实运行 | 空 JSONStore 上通过 API 建候选，实际 Runner 完成 2 次候选与 7 次 Linux tar 重封包；77 项断言通过，含双文档独立 revision/409、双签、文案失效、五文件与锁/组件摘要、stable 创建人/QA 验收人 SoD 拒绝、独立 admin 发布及回滚历史字节 | 启动器仅改为 loopback 监听；DRY_RUN 仅用于调度，Runner 手动启动并使用隔离 HMAC capability，不证明 Nomad 派发或身份签发。JSON/本地输出，不替代 PostgreSQL、仓库 WORM、Windows 正式签名或多目标失败重试；自有进程、launcher、9 个 workspace 与凭据已清理 |
| 双 OCI Registry 真实运行 | 官方 Distribution 3.1.3 二进制按发布 SHA-256 与 checksum 核对；两个 HTTPS/Basic 实例、SecretRef-only Provider、readiness/tags、真实 Build dry-run/claim/组件下载、tag 漂移后 digest 锁定交付均通过，共 52 项断言 | 使用真实 Registry/Conductor，非 HTTP fixture；capability 由隔离 HMAC helper 签发，不证明 Nomad 派发或 Runner 打包。未覆盖 Bearer/跨源认证、上游 attestation 签名或镜像扫描；显式子进程 CA，无系统信任变更，自有容器/端口/密钥已清理 |
| Keycloak HTTPS Code/PKCE 与 broker | 官方 26.4.7 IdP 通过真实登录表单签发一次性 code；operator/qa/product 三角色经 S256 换码、平台会话、受保护 API、设置写权限拒绝、code 复用拒绝、logout/revoked 401 全部通过；错误 verifier/redirect 拒绝，共 27 项断言 | 程序驱动真实 IdP 表单，非假 token/fixture；尚不代表 Studio 浏览器回调已通过。CA 只注入显式 TLS context/子进程，未改 OS 信任。初次 remote env-file 和错误只读权限断言的失败回执保留；自有容器、凭据、CA、隧道及端口已清理 |
| 多目标部分失败与局部重试 | 实际 Runner 完成 Linux/Windows 候选；Linux 重封包成功，Windows 因子进程 compiler 路径不可用真实失败且无成品上传；成功目标重试返回 409，仅重试 Windows 后真实 Inno 编译通过，Linux Build/attempt/上传 ID 与字节完全不变；35 项断言通过，双目标 beta 下载摘要一致 | JSON/本地输出、手动 Runner 与隔离 capability，不代表 Nomad；Windows 未配置签名，未使用假 signer，正式签名仍阻塞。Windows 文档由真实编译输入/成功编译留证，本专项未运行安装器；自有 5 个 workspace、launcher、凭据与进程已清理 |
| Studio 实际 OIDC 回调与退出 | 人工登录后首次实际换码 200、重复换码 502，暴露 StrictMode effect 重放；已合并并发换码并改为认证完成后加载数据。修复后点击真实 OIDC 登录，通过现有 IdP SSO 完成一次换码，显示 qa 角色，五个业务 API 均为 200；清除认证后 logout 200/revoked=true，旧会话访问 401，本地凭据及 state/verifier 已清除；类型检查、受影响 62 项测试和生产构建通过 | 官方 Keycloak 与实际 Studio/Conductor，未代填密码/code、伪造 token 或注入认证状态。仅 loopback HTTP/SSH，不替代生产 HTTPS 或所有角色浏览器验收。原始工具超时、HTML/JSON Accept 就绪探针差异及修复前失败回执保留；`oidc-browser2/verified-proof.json` 留存修复后源码摘要，自有容器、网络、私密材料、进程及四个端口已清理 |
| OCI Bearer 与跨源 token realm | 官方 Keycloak 26.4.7 Docker endpoint 与 Distribution 3.1.3 验签实际互通；未授权跨源先拒绝，显式放行后 readiness/tags/resolve、Build 锁定和下载成功；错误密码、禁用用户、pull token 推送及错仓库访问拒绝，tag 漂移不改变已锁字节；39 项断言通过 | Registry 3 需将真实 HTTPS JWKS 公钥按 Keycloak Docker `kid` 映射，未改 token 或签名；前两次失败回执保留。内置 mapper 允许请求的 scope，不证明仓库角色最小权限。DRY_RUN/helper capability 不代表 Nomad 派发或 Runner 打包；未验证 attestation/扫描/签名。自有三容器、私密材料及端口已清理，既有镜像保留 |
| GitLab CE/RustFS 组件交付（2026-12-06） | 隔离基线 `a3fa00ef46345b1c9d1a09170c015c4b4a0c5f2c` 构建真实 Conductor，项目 `1` 的 commit `243802dcb500fb594552eb1d4b61a1e8a9196c21` 使用原样 uploader 与仓库 CI 模板。Pipeline `2` 上传 ZIP/清单，核验后登记并授权下载；Pipeline `3/4/5` 上游均成功，但错误大小/摘要及跨 Pipeline Job 分别被拒绝且零登记。错 ref 返回 403，移动 ref 在提交前失败，幂等重放无第二条 Pipeline，重启保留核验目录。独立 CI 写入、输入读取、最终输出写入 IAM 身份实测正反例；含清理的 83 项断言通过 | 仅 S3/RustFS、JSONStore、loopback HTTP/SSH 与固定内网存储转发，不代表 Astrum ACL、真实 Nomad 打包或完整发布部署。两条验收脚本断言错误及启动缺绑定文件、错误健康路径的记录原样保留，产品源码未修改。临时 bucket/对象、三用户/策略、项目变量、管理员/项目 token、转发容器与 Conductor 已清理；安装的 GitLab/Runner、私有项目和真实 Pipeline 历史保留。证据 `.tmp/gitlab-live-20261206/receipt.json`、`job-*.log` 与 `*-outputs.json` |
| GitLab 项目中心与双通知路由去重（2026-12-06） | 基于真实 GitLab CE 19.5.9 / Runner 19.5.5、PostgreSQL 18、真实 Conductor 与受控本地双通知接收端完成 50 项断言：修复 `*artifact.Manager` 遗漏 `gitLabHubProvider` 5 项委托的真实部署缺陷（原报 `502 GITLAB_AUTOMATION_UNAVAILABLE`，补编译期接口断言）；验证非管理员 403、未白名单变量/Ref 403、真实 Pipeline `13` 成功与 `VELA_HUB_MARKER=pass` 日志尾部、错 Webhook token 401、3 并发不同 UUID Webhook + 轮询去重后严格 1 次站内通知及 1 次 Webhook + 1 次 HMAC-SHA256 验签通过的钉钉投递；验证真实 Pipeline `14` 无 Webhook 纯轮询补偿检出失败与 `failedJobs`；验证 Pipeline `15` 异步取消与 QA 重试；PG18 重启保留并重放 Webhook 零重复通知 | 仅 loopback HTTP/SSH 与受控本地通知接收端，不替代公网/企业钉钉网关或同环境全量部署。修复前失败回执与日志（`receipt-attempt3-manager-bug.json` 等）原样保留。临时隔离 GitLab 项目与 Maintainer token、隔离 PG18 库、临时密钥文件与隧道已全部清理，Runner #1 恢复 `locked=true`，Project 1 原样保留。证据 `.tmp/gitlab-hub-live-20261206/receipt.json` |
| Astrum ACL 与 Astrum/S3 四组合矩阵（2026-12-06） | 基于真实 Astrum (`ALLOW_ONCE` raw hosted)、RustFS、PostgreSQL 18 与真实 Conductor 完成 81 项断言：实测三类最小权限 Astrum 角色（`ci-writer` 仅写入且 `ALLOW_ONCE` 禁覆盖禁读、`input-reader` 只读禁写、`output-writer` 仅输出仓读写）跨仓 403 隔离；修复真实 Astrum `/service/rest/v1/assets` 返回前导 `/` 导致 `ListComponentStorageObjects` 502 及 `deleteAstrumUpload` 漏删的真实缺陷（仍严格拒绝 `//` 与 `..`）；实测全部四组合（Astrum→Astrum、Astrum→S3、S3→Astrum、S3→S3）测试/保存、原始浏览（`viewer` 见未核验且下载 403、`qa` 下载摘要一致、越界路径拒绝）、固定位置上传与授权下载，以及 PG18 重启后默认输出为 S3 时全部 4 条历史制品（含 Astrum）懒恢复摘要一致 | 仅 loopback HTTP/SSH 与隔离仓库/桶/库，不替代生产 WORM 合规审批或 Nomad 打包派发。修复前失败回执（`receipt-attempt1-astrum-slash-bug.json`）原样保留。临时 Astrum 仓库/角色/用户、RustFS 桶/对象、隔离 PG18 库、密钥与隧道已全部清理并核验远端零残留。证据 `.tmp/astrum-s3-matrix-live-20261206/receipt.json` |
| 单部署端到端 MVP 集成闭环（2026-12-06） | 基于 HEAD `89f787e` 新编译的单一真实 `conductor.exe`、单一隔离 PostgreSQL 18 库、真实 GitLab CE 19.5.9 / Runner 19.5.5（原样 `scripts/component_output_cli.py`）、真实 RustFS（独立输入桶 + Object Lock `GOVERNANCE`/1d/`LegalHold=ON` 输出桶，零明文凭据全 `SecretRef` 托管配置）、真实本机 Nomad 1.9.6 Windows (`raw_exec` + ACL 最小权限派发令牌)、真实 Bun Runner + Inno Setup 7 (`ISCC.exe`) 与受控本地 Webhook/HMAC-SHA256 钉钉接收端，在同一次部署中连续通过全部 87/87 断言：GitLab CI 构建 `core-agent` `1.0.0`/`1.1.0` 入核验目录 + 原始存储浏览 + `viewer` 403/`qa` 200 下载 → 两次免审批 Windows 候选构建（真 PE `MZ` 约 2.1MB `.exe`） → QA `release_eligible` 资格与 Hold → `beta 1.0.0`/`1.1.0` 双角色并行文档（含 409 乐观锁冲突）+ 真实 Nomad `BuildLock Repackage` + 原子发布 → 克隆至 `stable 1.1.0` 重签与重封包 → `pending_final_approval` 触发双路由通知 → `qa` 403 拒绝与独立 `admin` 终审签发并触发发布双路由通知 → `beta=public`/`stable=token` 通道策略（匿名 `stable` 401、带令牌真 `.exe` 摘要一致）→ `beta` 秒级回滚 `1.1.0→1.0.0` → 导出带 HMAC 签名发布证据归档并经 RustFS SigV4 独立核验 `GOVERNANCE` + `LegalHold=ON` → 同一 PG18 库重启 `conductor.exe` 后目录、通道、回滚态与在线下载字节完全一致。同期 HEAD 累计 `verify_cli.py check --suite e2e` 18/18 全部通过（`.tmp/mvp-final-e2e-report.json`） | 仅隔离回环 HTTP/SSH、受控本地通知接收端；**Windows 生产可信代码签名（`WINDOWS_SIGNING_CMD` / 正式证书与时间戳服务）经用户确认暂缓**（当前未配置证书，Runner 干净跳过签名步骤）；OIDC 浏览器登录、Astrum ACL/四组合、OCI Basic/Bearer 跨源及 Nomad Linux mTLS 由各自独立 live 专项留证，不在本次单进程内重复部署。前序排查回执（`receipt-attempt-1..12.json`）原样保留。所有临时 PG18 库、RustFS 输入/Object Lock 输出桶、单目标中继容器、隔离 GitLab 项目与令牌、Nomad/Conductor 进程及临时目录已全部清理，并经远端独立校验零残留（Runner #1 恢复 `locked=true`，Project 1 完整保留）。证据 `.tmp/mvp-integrated-live-20261206/receipt.json` |

Nomad Linux 复现命令为 `python scripts/nomad_acl_mtls_acceptance.py --docker-context dev-ubuntu`。Windows 的脱敏结果、源码摘要、原始失败与清理记录保留于 `windows/`；自有 `accept.py`、`probe.py` 等临时探针在留证后删除，不作为持久验收入口。凭据回归可运行 `python -X utf8 -m unittest scripts.production_readiness_cli_test scripts.oidc_check_cli_test scripts.rustfs_check_test`；Nomad 客户端回归为 `python -m unittest discover -s scripts -p '*runner*cli_test.py' -v`。

本轮 live 修正检查点为 `e7ed6251ca`（验收凭据不进 argv）、`707cb48e4c`（Nomad 精确 task 变量路径）、`8a2272bf44`（mTLS 验收器、工具发现及 Linux 准备阶段）。均为本地 `[WIP]` 提交，未推送或触发发布。Windows 使用隔离验收副本，源码摘要差异已核对为 LF/CRLF 形式差异；原记录不改写。


### 复现命令

统一入口 `python scripts/verify_cli.py check --suite e2e --json`，默认累计 static、unit、e2e。三处修正使用以下专项，不为汇总好看而重复整套运行：

```text
# 仓库根目录
git diff --check
# conductor/
go test ./internal/api -count=1
# studio/
npm run typecheck
npm test -- --run src/components/ProductReleasePage.test.tsx
# conductor/，先由环境配置隔离数据库 VELA_TEST_POSTGRES_URL，严禁指向生产
go test ./internal/store -run '^TestPostgres(ReleaseTransactionRollbackCASAndOutbox|GitLabHubLedger)$' -count=1 -v
```

Studio 回调修复另执行 `npm run typecheck`、`npm test -- --run src/lib/api.test.ts src/App.test.tsx` 和 `npm run build`。新增两项回归在修复前均失败，修复后所在两文件共 62 项通过；实际浏览器另验证一次换码、qa 角色、业务 API 200 与退出撤销后的 401。不将这组专项外推为重新运行完整 e2e 或 live 集合。

live 的已执行严格检查为：

```text
python scripts/verify_cli.py check --suite live --only-suite --live-arg=--skip-local-governance --live-arg=--require-idp-live --live-arg=--require-object-lock-live --live-arg=--require-gitlab-live --live-arg=--require-runner-e2e-live --live-arg=--require-windows-live --live-arg=--require-nomad-live --live-arg=--require-artifact-retention-live --live-arg=--require-notification-routing-live --json
```

### 变更与回归影响

- 候选默认直接排队，产品显式 `candidateApprovalRequired=true` 才保留审批；QA 与产品角色按动作授权。组件下载现在要求 admin/operator/qa，viewer 禁止单组件下载，既有最终安装包及通道策略另行授权。
- Build 的主动流程止于 `succeeded`，QA 资格、ProductRelease、Repackage 与通道指针分别治理；旧 `validate-preview` / Build `publish` 写入口和自动化/脚本/Studio 调用方统一切换。历史 `preview_validated` / `published` 只读保留，不回填、不改字节或 BuildLock。
- 文档双块独立 revision，源 QA 锁及模板快照重用，final/checksum 固定 Provider，发布/回滚和 Hold 原子提交；发布通知采用持久化 at-most-once 派发，不盲目重发不确定结果。
- GitLab 项目中心、多 OCI Provider、CI 上传模板及发布血缘证据已接入。Registry 凭据只存 SecretRef；跨源 Token Realm 必须显式授权，不信任挑战自动给出的 origin。
- 未更换 React/Ant Design、未新增依赖或 JS 业务文件，保持 Dagger 0.21.3；未开启 Milestone A/B。历史规划与原始报告保留，不作为当前完成证明。

### 建议隔离环境验收

1. qa 创建候选并验收，product 写产品说明、operator 写研发说明；同块旧 revision 返回 409，另一块草稿不被覆盖，文案变化使原封包失效。
2. 绑定两个目标，模拟一个 Repackage 失败，重试只处理失败目标；核对源 BuildLock hash、五文件文档、组件字节与 final/checksum，伪造 docs/hash/smoke 必须失败。
3. stable 使用创建人、QA 验收人和独立管理员分别终审；前两者应被 SoD 拒绝，独立管理员原子切换全部通道，再回滚历史版本并验证授权下载和审计。
4. 在真实受控 GitLab/Registry 验证 ref 白名单、Pipeline/Job 归属、Webhook 与轮询去重、tag 锁 digest、跨源挑战与凭据隔离；清单最后上传，不借 Pipeline success 绕过组件来源及字节核验。
5. 跑完 8 项强制 live，附 Nomad Linux/Windows、Inno Setup/SignTool、OIDC、Object Lock、保留和通知路由证据；缺少任一项继续标为未完成，不用 fixture 替代。

## 历史进度记录（非当前规划）

以下保留既有记录原文，不作为当前代码已验证或里程碑完成的证据。当前范围、命名、状态与下一步只以上表和需求双文档为准。

Last updated: 2026-10-28

This file is the current execution plan and status board. It reflects the repository state after the latest frontend, Manifest management, release gate, API automation, runner, AuthN/AuthZ, storage, and secret-management work.

## Phase 7 PR-4 evidence

Implemented automatic auth-enabled runner protocol fixture (`packaging.runner_e2e.report/v1`), aggregate readiness skipped/require live gate, and Windows raw_exec secret-directory/readiness diagnostics. Fixture evidence is deliberately a warning rather than deployed Nomad success; real Linux/Windows Nomad allocation validation remains an external live gate and must use the documented human operator/admin-token command. Reports redact bearer/capability/header/query-secret material.

## Current Focus

## Phase C workflow and notification evidence

Implemented an internal governed workflow control plane with Build snapshots, node runs, manual/auto notification execution, Delivery Outbox, retry, GitLab pipeline trigger status reconciliation, Studio editors, and Release Evidence inclusion. DingTalk IdP, recipient directory selection, interactive cards, and external live acceptance remain explicitly external work.

Make the admin console usable for configuring product manifests, creating preview builds, validating preview installers, and promoting validated builds to release without changing build scripts. P1 governance explicitly includes AuthN/AuthZ, access control, auditability, notifications, metrics, and secret handling. The current UX extension is a server-derived read-only Build Run Graph; external notification channels and editable rule nodes follow after the graph contract is stable.

## Status Summary

| Area | Status | Notes |
|---|---|---|
| Repository initialization | Done | Repository has been initialized and committed. `.idea` should stay untracked. |
| Frontend UI baseline | Done | Admin console uses Ant Design with compact desktop-first dashboard styling and production chunk splitting. |
| Manifest JSON editing | Done | Full JSON editor, validation, save, revision list, restore, diff, dirty-state guard. |
| Manifest structured editing | Done | Product fields, targets, package names, templates, config defaults, modules, components, source kinds, and workloads are editable. |
| Component source configuration | Done | Supports `artifact-repository`, `manual-upload`, `fixed-url`, and `previous-build` in UI/API. |
| Manifest validation alignment | Done | Frontend now blocks missing target `packageName`, matching backend validation. |
| Manifest dry run | Done | Draft Manifest can be resolved before saving/building, with gate messaging. |
| Overlay management | Done | Profile/customer overlay list, edit, save, create, dirty-state guards. |
| Build creation UI | Done | Step-based form with target/profile/customer/version/config/component overrides. |
| Preview/release gate | Done | Release promotion requires Preview validation and backend release gate checks. |
| Artifact metadata | Done | Upload metadata, checksum, download policy, retention status, and download URL are shown. |
| Upload storage | Done | Local and provider-neutral S3-compatible storage are supported; Studio manages connection, governed credentials, IAM, bucket lifecycle, and Object Lock/WORM archive policy, while MinIO names remain migration aliases only. |
| Secret Backend and authentication settings | Done (control plane) | Studio manages safe backend metadata, verifies Vault/Nomad bootstrap identities, validates all enabled references, discovers OIDC endpoints, tests JWKS, prevents lockout, persists and hot-applies with rollback. Production IdP acceptance remains an external gate. |
| Runner logs and observability | Done | Build logs, runner heartbeat/status, current build state, and recent messages are visible. |
| AuthN/AuthZ | Partial | Local/dev remains unauthenticated by default; production token mode, OIDC/JWKS bearer JWT verification MVP, optional server-side OIDC token broker, persisted platform session store/logout, role checks, runner token checks, frontend token state, OIDC Authorization Code + PKCE UX, structured 401/403, download policy enforcement, and strict live-check tooling are implemented as a P1 foundation. |
| API error contract | Done | Structured API errors, frontend translation, toast/alert/panel surface rules documented and implemented for main flows. |
| API automation | Done | Backend API tests cover core workflows, release gates, uploads, retention, logs, and errors. |
| Frontend automation | Done | Unit tests and Playwright E2E tests cover dashboard, release gates, upload history, build creation, token storage/header injection, and viewer permission gating. |
| Local acceptance flow | Done | Python acceptance CLI documents and runs local API -> runner -> Dagger -> artifact -> Preview gate flow. |
| Runner deployment docs | Done | Linux/Windows runner and Nomad lifecycle documentation exists. |
| Observability rules | Done MVP | Prometheus alert rules, Alertmanager routing examples, and Python validators cover API, build queue, release gate, runner heartbeat, runner availability, runner cache scan truncation, and artifact retention. |
| Operation documentation | Done | Detailed operation guide and `.http` request examples exist under `docs/`. |

## Feature Milestones

| Milestone | Status | Completion | Acceptance criteria | Current evidence | Remaining work |
|---|---|---:|---|---|---|
| Admin dashboard baseline | Done | 100% | PC admin console uses compact dashboard UI, Chinese labels, working navigation, no fake toolbar actions, and no Radix Themes remnants. | Frontend unit tests, Playwright E2E, and desktop visual regression screenshots pass; UI migrated to local shadcn/Radix-style primitives. | Keep screenshot baselines updated when intentional UI changes land. |
| Manifest self-configuration | Done | 90% | User can configure product id/name, targets, package names, templates, profiles, versions, modules, components, source kinds, workloads, and defaults without changing build scripts. | JSON editor, structured editor, validation, dry-run, revision restore, diff, dirty guards, and studio/backend packageName validation alignment exist. | Add structured controls for uncommon advanced Docker/systemd nested fields if they become frequent. |
| Component source resolution | In progress | 90% | `artifact-repository`, `manual-upload`, `fixed-url`, and `previous-build` resolve into Build Lock entries; repository sources become exact URI + sha256 before release. | Manual upload returns URI/SHA; `ARTIFACT_ROOT` exact/wildcard resolver done; RustFS/MinIO exact/wildcard resolver done; `.sha256` sidecar supported; GitLab Generic Package Registry exact-file resolver and runner token download support exist; RustFS live check passed; `scripts/gitlab_package_check_cli.py` provides exact-file GitLab live acceptance and is wired into `production_readiness_cli.py`. | Run live GitLab package registry acceptance against production source packages and decide whether GitLab wildcard/listing support is required. |
| Build creation and approval flow | Done | 95% | User can create Preview builds, approve/reject/cancel/retry, inspect build details, and runner can claim/complete tasks. | Build API, admin UI, runner claim/complete APIs, cancel/retry, logs, acceptance CLI, and Nomad production job policy defaults exist. | Harden lifecycle reconciliation with a dedicated Nomad acceptance scenario. |
| Preview validation and Release gate | Done | 97% | Release cannot be published until Preview is validated; release gate blocks latest version, wildcard component URI, missing artifact, build error, and inconsistent Build Lock. | Shared backend release-check powers UI, `validate-preview`, and `publish`; API tests cover blocked release cases; reproducibility report endpoint/UI/export and signed release evidence archive exist. | Run production release evidence export against the final object-lock bucket and signing key policy. |
| Artifact metadata and retention | Done | 92% | Uploads persist URI, download URL, sha256, size, content type, download policy, retention days/status, and expired artifacts cannot be downloaded. | Upload API, retention handling, UI metadata display, monitor checks, `artifact_retention_cli.py` live API behavior check, role-aware upload download policy enforcement, build download linked-upload policy enforcement, and build/upload download audit tests exist. | Run artifact retention live acceptance against staging/prod API and tune expired-artifact thresholds. |
| AuthN/AuthZ and access control | Partial | 95% | Local/dev can run without auth; production mode requires authenticated identity; roles cover admin/operator/viewer/runner; build approve/publish/cancel/retry, Manifest writes, uploads, downloads, and runner APIs enforce permissions; frontend can store a bearer token and disables actions by role; API returns structured 401/403 errors; audit events include actor identity; production IdP/broker checks must be live, not config-only. | `AUTH_ENABLED` token mode, OIDC/JWKS RS256 JWT verification, configurable issuer/audience/JWKS/role claim mapping, optional `/api/auth/oidc/token` server-side code+PKCE broker with signed platform session tokens, optional `AUTH_SESSION_STORE_ENABLED` persisted session store, `POST /api/auth/logout` session revocation, route-level role checks, runner token checks, structured `AUTH_REQUIRED`/`AUTH_FORBIDDEN`, frontend i18n, frontend token storage/request header injection/logout call, configurable frontend OIDC login redirect/callback UX, Authorization Code + PKCE token exchange, broker exchange support, permission-aware action buttons, authenticated download fetch, restricted/platform/public download enforcement for upload and linked build downloads, actor-aware audit events, conductor/frontend unit tests, Playwright auth token/header, OIDC callback, and viewer gating scenarios, and `scripts/oidc_check_cli.py` production OIDC discovery/configuration/live-token checks plus strict endpoint/expected-role/JWT-time-window checks and optional broker live exchange/logout/revocation checks exist. | Run live production identity provider acceptance and decide whether refresh-token rotation is required beyond short-lived persisted platform sessions. |
| S3-compatible storage | Done (control plane) | 99% | Any configured S3-compatible object store can be used for source resolution, final artifact upload, private component proxying, and optional audit/release-evidence Object Lock verification. | Backend supports `ARTIFACT_STORE=s3`, static/session/IAM credentials, region/TLS/path-style options and canonical `s3://` URIs; Studio manages WORM retention mode/days and Legal Hold, verifies Object Lock on existing buckets, and enables it on newly created buckets. RustFS is the local test implementation; MinIO names are migration aliases only. | Run live Object Lock acceptance against the selected production Provider and record the compliance-approved retention values. |
| Linux runner packaging | Done MVP | 90% | Linux runner downloads locked components, renders config, runs Dagger, packages tar.gz, uploads artifact and checksum, and reports logs/cache snapshots. | Docker runner, Dagger pipeline, local acceptance CLI, runner docs, cache snapshot logs, heartbeat cache summaries, Python cache report/cleanup CLI, `/metrics` runner cache metrics, and fixture golden CLI exist. | Add real product archive matrix after production sample packages are standardized. |
| Windows runner packaging | Partial | 76% | Windows target can produce a non-placeholder setup artifact for Preview/control-plane acceptance, and the runner exposes a signing hook before checksum/upload, while production release still requires a real Windows packager host and certificate chain. | Windows raw_exec path, `WINDOWS_PACKAGER_CMD` hook, `WINDOWS_SIGNING_CMD` hook, deterministic Docker runner setup/signing fixtures, marker/build-id artifact verification, `scripts/windows_runner_check_cli.py` production host readiness checks, and script tests exist; fallback placeholder remains clearly marked for control-plane testing. | Run Windows live acceptance on a production-like host with Inno Setup or WiX and real signing certificate. |
| Error handling and user feedback | Done | 96% | Backend returns structured errors; frontend maps codes to Chinese messages and chooses toast/alert/panel surfaces consistently. | Error-handling docs, `apperr`, API error responses, frontend i18n, tests for key errors, request/correlation IDs persisted in audit events/build logs/upload metadata, and `scripts/correlation_trace_cli.py` can query cross-resource traces. | Keep adding code-specific i18n messages as new API error codes are introduced. |
| API automation | Done | 85% | Core API workflows, release gates, uploads, retention, logs, and errors are covered by automated tests. | `go test ./...` passes from `conductor/`. | Add live RustFS acceptance to regular optional CI job. |
| Frontend automation | Done | 95% | Admin console key flows are covered by unit and E2E tests, including auth token storage/header injection, OIDC callback handling, OIDC Code + PKCE helper coverage, logout call coverage, viewer permission gating, audit center archive evidence, and desktop screenshot regression. | 90 frontend unit tests pass; production browser smoke covers managed storage/security settings and the split production bundle without runtime errors. | Add more page-specific screenshots when complex Manifest drawers/panels are expanded. |
| Operations documentation | Done | 85% | User can follow docs for local flow, API examples, runner deployment, storage, and troubleshooting. | README, operation guide, local acceptance doc, platform `.http`, runner lifecycle docs. | Keep docs synced after RustFS full acceptance and reproducibility report. |
| Production governance | Partial | 98% | AuthN/AuthZ, enforced download permissions, independent audit events, audit archive digest/signing/storage/object-lock metadata, signed release evidence archives, correlation IDs, notifications, secret management, Prometheus alert rules, Alertmanager routing examples, and an aggregate production readiness gate are implemented. | Token-based auth mode, OIDC/JWKS JWT auth MVP, strict production OIDC discovery/readiness checker, optional server-side OIDC token broker with platform session tokens, persisted platform session store/logout/revocation live check, role checks, frontend OIDC bearer callback plus Authorization Code + PKCE UX, auth-gated upload/build download policy, artifact retention live API check, notification severity routing dry-run/send check, independent audit event store/API, frontend audit center with filter/export/evidence UI, HMAC-signed audit archive export with key id, signed `release-evidence/sha256/<digest>.json` archive export with UI button and audit event, digest-addressed archive persistence to local/MinIO-compatible artifact store, optional MinIO/RustFS object-lock retention/legal-hold evidence and production-mode live check with explicit retention policy, GitLab package exact-file live check, Nomad leader/node-class live check, notification store/API/UI MVP, runner offline notifications, storage unavailable notifications, read notification retention, env/file/SOPS/Vault/Nomad Variables secret resolver, secret resolution audit events, request/correlation IDs, build logs, metrics endpoint, Prometheus alert rules, Alertmanager routing examples, `scripts/production_readiness_cli.py` aggregate gate runner, and `docs/production-readiness.md` exist. | Execute live production IdP acceptance, execute live object-lock bucket acceptance, execute live GitLab package acceptance if GitLab is a production source, execute live Nomad cluster, artifact retention, and notification routing acceptance against the final environment, set final production retention policy values, and add native cloud KMS backend only if the production key-management standard requires it. |

## Recently Completed

- Completed structured Manifest component source editing:
  - `artifact-repository.repository`
  - `artifact-repository.path`
  - `manual-upload.uploadId`
  - `manual-upload.uri`
  - `manual-upload.accept`
- Aligned frontend Manifest validation with backend validation for target `packageName`.
- Started real artifact repository resolution:
  - resolver now supports an optional artifact source resolver.
  - local `ARTIFACT_ROOT` can resolve exact files and wildcard artifact paths.
  - resolved artifact URI and sha256 are captured into the Build Lock.
  - RustFS/MinIO-compatible resolver path resolves exact objects and wildcard objects.
  - RustFS live integration check verifies wildcard resolution and `.sha256` sidecar locking.
  - `scripts/rustfs_check.py` provides a Python check CLI for local RustFS verification.
- Completed Secret management MVP:
  - Manifest and Build Lock keep `secret:<name>` / `secret://<name>` references instead of plaintext.
  - API resolves env/file/SOPS/Vault KV v2/Nomad Variables secret backends at Nomad submit time and injects `PACKAGING_SECRET_*` environment variables.
  - Runner replaces secret references inside final config, variables, and workloads before rendering packaging workspace.
  - Missing secret references fail before packaging starts in real runner execution.
  - Approve/retry records `secret.resolve` audit events with secret refs/count/stage/target but never secret values.
- Added Prometheus alert rules and validation:
  - `infra/prometheus/vela-rules.yml` covers API availability, runner availability, runner heartbeat, build queue backlog, failed build volume, release gate blockage, and expired artifacts.
  - `scripts/observability_rules_cli.py check` validates required alerts and metric references.
- Added Alertmanager routing examples:
  - `infra/prometheus/alertmanager-vela.yml` routes critical, runner, release-gate, artifact, and build alerts to separate receivers.
  - `scripts/alertmanager_config_cli.py check` validates required receivers, matchers, webhook URLs, and receiver references.
- Added Audit archive/signing MVP:
  - `GET /api/audit-events/archive` exports filtered audit events with a canonical SHA-256 digest.
  - `AUDIT_ARCHIVE_HMAC_KEY` enables `hmac-sha256` signatures on archive responses.
  - Archive payloads are persisted under `audit-archives/sha256/<digest>.json` in local or MinIO-compatible artifact storage.
  - Archive exports write an `audit.archive.export` audit event after the archive payload is generated.
- Hardened Nomad production job policy:
  - API-created Nomad jobs now include task resources, ephemeral disk, allocation log rotation, kill timeout, max run duration, restart policy, and reschedule policy.
  - Defaults favor explicit platform retry: `RUNNER_RESTART_ATTEMPTS=0` and `RUNNER_RESCHEDULE_ATTEMPTS=0`.
  - `infra/nomad/packaging-runner.nomad.hcl`, README, and runner lifecycle docs describe the same policy knobs.
- Added lifecycle reconciliation coverage:
  - Backend lifecycle tests cover Nomad failed allocation, premature Nomad complete, runner heartbeat timeout, terminal-build safety, and scheduler inspect errors.
  - Runner heartbeat timeout reconciliation records durable `runner.offline` notifications with runner/build/timeout metadata.
  - `scripts/lifecycle_cli.py check` provides a Python confirmation-light entry point for local/CI lifecycle reconciliation validation.
- Added Linux Dagger fixture/golden path:
  - `runner/fixtures/linux_package_packager.py` creates a deterministic `.tar.gz` with marker, build metadata, component/workload counts, and context checksums.
  - `acceptance_cli.py run --linux-packager-fixture` injects the fixture command into Dagger and verifies downloaded marker/build id.
  - Runner copies the Linux fixture into the Dagger context so it executes inside the Dagger container.
  - `scripts/fixture_golden_cli.py check` verifies Linux/Windows fixture artifact determinism, metadata, checksums, and signing evidence without starting the API or Docker runner.
- Added Windows signing hook contract:
  - Runner executes `WINDOWS_SIGNING_CMD` after Windows setup creation and before checksum/upload.
  - API/Nomad scheduling reads and forwards `WINDOWS_SIGNING_CMD` to Windows runner jobs.
  - `runner/fixtures/windows_signing_fixture.py` appends deterministic signing evidence for local/CI acceptance.
  - `acceptance_cli.py run --target windows` injects and verifies both setup and signing fixture markers by default.
- Added Windows production host readiness checks:
  - `scripts/windows_runner_check_cli.py check` validates Windows host readiness, Packaging API and node class config, runner command, production `WINDOWS_PACKAGER_CMD`, fixture rejection, signing requirements, and Inno/WiX/SignTool availability.
  - README, local acceptance docs, runner docs, and operation guide describe running the check before treating a Windows Preview as a production Release candidate.
- Added storage unavailable notifications:
  - Upload, download, and audit archive storage failures create durable `storage.unavailable` notifications.
  - Notification metadata records the failed operation and error summary for operations triage.
- Added notification retention:
  - Lifecycle reconciliation prunes read notifications older than `NOTIFICATION_RETENTION_DAYS`, default 90.
  - Unread notifications are retained until an operator marks them read.
- Verified:
  - backend Go tests: `go test ./...` passed from `conductor/` on 2026-06-25
  - Python script tests: `python -m unittest discover scripts "*_test.py"` passed, 41 tests on 2026-06-25
  - frontend unit tests: `npm run test -- --run` passed, 64 tests on 2026-06-25
  - Playwright E2E: `npm run test:e2e` passed, 17 tests plus 1 skipped mobile-only visual case on 2026-06-25
  - frontend production build: `npm run build` passed on 2026-06-25
  - runner entry build check: `bun build package-runner.js --target=bun` passed on 2026-06-25
  - `git diff --check`: passed on 2026-06-25 with only existing LF/CRLF warnings in `docs/platform-api.http`, `scripts/acceptance_cli.py`, and `scripts/acceptance_cli_test.py`
  - RustFS live check passed with `python scripts/rustfs_check.py`
  - Windows fixture acceptance passed with `python scripts/acceptance_cli.py run --target windows --store-driver json --postgres-container "" --no-pull-missing-images --runner-timeout 600 --namespace acceptance-windows-fixture-20260624`

## Open Work

### P0 - Core Flow Hardening

| Task | Status | Why it matters | Next action |
|---|---|---|---|
| Real artifact repository resolution | In progress | `artifact-repository` must resolve into exact immutable Build Lock entries before preview/release. | Run `scripts/gitlab_package_check_cli.py check --production ...` against production GitLab package sources if GitLab will be a production source, and keep UI source-path conventions current. |
| Windows real setup build | Partial | Windows runner supports `WINDOWS_PACKAGER_CMD` and `WINDOWS_SIGNING_CMD`; local/CI acceptance now defaults to deterministic setup/signing fixtures instead of the placeholder; production host readiness can be checked with `windows_runner_check_cli.py`, while live production acceptance still needs a real Windows host, installer tooling, and certificate chain. | Run a real Inno Setup or WiX pipeline on a Windows host and perform live signing acceptance. |
| Release reproducibility report | Done | Build Lock, release gate, source artifacts, final artifact metadata, runner identity, lifecycle timestamps, signed digest, optional HMAC signature/key id, archive URI, and object-lock metadata are exposed as release evidence. | Run production export with final retention/signing policy. |
| End-to-end RustFS/MinIO acceptance | Done MVP | The automated local acceptance path can start the API with MinIO-compatible storage, run the Docker runner, upload final artifacts through the API, and assert a `minio://` final artifact URI. Live run passed against local `packaging-rustfs`. | Add scheduled/live CI run against a managed RustFS/MinIO-compatible service. |

### Core Task Breakdown

#### 1. Real artifact repository resolution

| Subtask | Status | Notes |
|---|---|---|
| Define resolver boundary | Done | `resolver.ArtifactSourceResolver` keeps build resolution independent from storage implementation. |
| Preserve legacy URI fallback | Done | When no artifact resolver backend is configured, `artifact-repository` still builds the old `repo://path` URI. |
| Resolve local `ARTIFACT_ROOT` exact files | Done | Backend can stat local mirrored artifacts and compute sha256. |
| Resolve local `ARTIFACT_ROOT` wildcard files | Done | Backend selects newest matching file and stores exact URI + sha256. |
| Capture resolved URI/SHA in Build Lock | Done | `ResolvedComponent.URI` and `ResolvedComponent.SHA256` are populated by resolver output. |
| MinIO/RustFS stat exact object | Done | Uses configured MinIO client and returns `minio://bucket/object`. |
| MinIO/RustFS wildcard list object | Done | Lists by prefix and chooses newest matching object. |
| MinIO/RustFS checksum source | Done | Reads `sha256` metadata first, then falls back to `.sha256` sidecar. |
| GitLab package registry resolver | Done MVP | Supports exact GitLab Generic Package Registry file resolution through `GITLAB_PACKAGE_BASE_URL` and optional `GITLAB_PACKAGE_TOKEN`; API computes sha256 and runner sends `PRIVATE-TOKEN` only to matching GitLab package URLs. `scripts/gitlab_package_check_cli.py` can live-check exact package availability and expected sha256. |
| UI convention help for repository/path | Done MVP | Manifest component source fields now show concise MinIO/RustFS and GitLab path hints; operation docs describe repository/path conventions and wildcard limits. |

#### 2. Windows real setup build

| Subtask | Status | Notes |
|---|---|---|
| Windows runner raw_exec lifecycle | Partial | Nomad raw_exec path and docs exist. |
| `WINDOWS_PACKAGER_CMD` hook | Done | Runner delegates real setup creation when configured. |
| Placeholder fallback clearly marked | Done | Useful for control-plane tests only. |
| Deterministic Docker runner fixture | Done MVP | `runner/fixtures/windows_setup_packager.py` writes a reproducible `setup.exe` fixture with marker, build id, metadata, and context checksums. |
| Fixture-backed Windows acceptance path | Done MVP | `acceptance_cli.py run --target windows` injects setup and signing fixture commands and verifies downloaded artifact markers/build id. |
| Production Inno Setup or WiX pipeline | Not done | Needs a Windows runner host with real installer tooling. |
| Windows runner host readiness check | Done MVP | `scripts/windows_runner_check_cli.py` checks Windows host, API/node-class/runner env, production packager command, fixture rejection, signing requirement, and Inno/WiX/SignTool availability. |
| Windows live acceptance test | Partial | Script/unit coverage and host readiness checks exist; a scheduled Windows-host acceptance job is still needed. |
| Signing hook contract | Done MVP | Runner supports `WINDOWS_SIGNING_CMD`, API/Nomad forwards it, local fixture verifies hook order before checksum/upload; real certificate storage/rotation remains production hardening. |

#### 3. Release reproducibility report

| Subtask | Status | Notes |
|---|---|---|
| Build Lock generation | Done | Captures config, components, workloads, target/profile/version. |
| Release gate uses Build Lock | Done | Release blocks latest, wildcard URI, missing artifact, and failed build. |
| Report API endpoint | Done | `GET /api/builds/{id}/reproducibility-report` returns Build Lock, release check, source artifacts, final artifact metadata, runner, and lifecycle timestamps. |
| Report UI panel/export | Done | Build detail includes a 可复现报告 tab with gate summary, output artifact evidence, source component locks, lifecycle, runner info, JSON download, and signed evidence export. |
| Report `.json` download | Done | UI downloads the generated report JSON as release evidence. |
| Signed release evidence archive | Done | `GET /api/builds/{id}/release-evidence/archive` returns `packaging.release.evidence/v1`, digest, optional HMAC signature/key id, archive URI, object-lock metadata, and writes `release.evidence.archive.export`. |

#### 4. S3-compatible local acceptance

| Subtask | Status | Notes |
|---|---|---|
| S3-compatible artifact store | Done | Backend supports canonical `ARTIFACT_STORE=s3`; MinIO is one compatible implementation. |
| Local RustFS container recipe | Done | `scripts/rustfs_check.py` validates the default local `packaging-rustfs` container. |
| Seed source artifacts into bucket | Done MVP | RustFS integration test uploads deterministic component fixtures; acceptance CLI S3 mode verifies final artifact upload through the protocol-neutral backend. |
| Acceptance mode flag | Done | `python scripts/acceptance_cli.py run --artifact-store s3` configures `S3_*` and validates the final `s3://` artifact URI. |
| Validate resolved component SHA | Done for resolver integration | RustFS integration test asserts exact URI and sha256; full runner acceptance validates final artifact storage URI. |

### P1 - Production Governance

| Task | Status | Why it matters | Next action |
|---|---|---|---|
| Authentication and authorization | Partial | Current local/dev flow can still skip auth, while production token mode, OIDC/JWKS bearer JWT mode, optional server-side OIDC code+PKCE broker, persisted platform session store, and logout/revoke protect high-risk APIs; the frontend can launch OIDC login, process bearer-token callbacks, exchange Authorization Code + PKCE callbacks through browser token endpoint or backend broker, attach bearer tokens, call logout, and disable actions by role; Playwright covers token/header, OIDC callback, and viewer-gating flows; `oidc_check_cli.py` can check discovery, JWKS, token claims, JWT time window, HTTPS readiness, expected role, backend token acceptance, and optional broker live exchange/logout/revocation. | Run live production IdP acceptance and decide whether refresh-token rotation is required beyond short-lived persisted platform sessions. |
| Download permissions | Done MVP | `downloadPolicy` is persisted, displayed, and enforced for upload downloads when auth is enabled; build download reuses linked upload policy and records `build.download` audit events before redirecting. | Extend policy checks if future non-upload build download proxy endpoints are added. |
| Independent audit events | Done MVP | Separate audit event store/API records actor, role, request/correlation IDs, resources, and action metadata for critical operations; frontend audit center can filter events and export archives with digest/signature/object-lock evidence; archive export returns digest, optional HMAC signature/key id, persisted archive URI, and optional MinIO/RustFS object-lock evidence. | Run live object-lock bucket acceptance in production-like storage, set production retention policy, and add broader runner/system events. |
| Correlation ID persistence | Done MVP | API middleware normalizes request/correlation IDs; audit events, build/runner request logs, and upload artifact metadata persist both fields for create/approve/reject/validate/publish/retry/cancel/claim/log/heartbeat/complete/upload/download flows; `correlation_trace_cli.py` queries audit/build/upload/notification records by requestId/correlationId. | Add frontend visual trace explorer only if operators need UI-based incident triage. |
| Notification center | Done MVP | Durable notifications now cover scheduler submit failure, build failure, Preview ready, Preview validated, Release published, Runner offline heartbeat timeout, storage unavailable events, read/unread state, configurable read-notification retention, and Python-based severity routing to external webhook receivers. | Run notification routing live acceptance with final webhook receivers and decide whether backend-native async dispatch is required. |
| Secret management | Done MVP | Manifest and Build Lock keep `secret:<name>` references; API resolves env/file/SOPS/Vault KV v2/Nomad Variables secrets at Nomad submit time; runner replaces references inside the packaging workspace; approve/retry writes secret access audit events without values. | Add native cloud KMS backend only if production standard requires it; document final rotation runbook. |

#### 5. AuthN/AuthZ and access control

| Subtask | Status | Notes |
|---|---|---|
| Define auth mode configuration | Done | `AUTH_ENABLED=false` keeps local/dev open; `AUTH_ENABLED=true` enables token checks. |
| Define principals and roles | Done MVP | Token roles cover `admin`, `operator`, `viewer`, and `runner`; runner identity is separate from human roles. |
| API identity extraction | Done MVP | Bearer token extraction exists for static tokens, OIDC/JWKS RS256 JWTs, and signed platform session tokens from the optional OIDC broker; `oidc_check_cli.py` validates discovery, JWKS shape, token claims, JWT expiry/nbf, HTTPS production readiness, expected role, backend acceptance, broker live exchange, persisted session id, logout, and revoked-token rejection. |
| Structured auth errors | Done | `AUTH_REQUIRED` maps to 401 and `AUTH_FORBIDDEN` maps to 403 with frontend Chinese messages. |
| Protect Manifest and overlay writes | Done MVP | Manifest save/restore and overlay writes require operator/admin in auth mode. |
| Protect build actions | Done MVP | Create, approve, reject, validate-preview, retry, and cancel require operator/admin; publish requires admin. |
| Protect artifact uploads and downloads | Done MVP | Upload requires operator/admin; `public/platform/restricted` download policies are enforced for upload downloads and linked build downloads when auth is enabled. |
| Protect runner APIs | Done MVP | Claim, complete, heartbeat, and log append require runner/admin in auth mode. |
| Attach actor to audit trail | Done MVP | Manifest/Overlay writes, build actions, uploads, upload downloads, and build download requests persist actor id/role plus request/correlation IDs. |
| Frontend auth state and permission UI | Done MVP | Admin console stores bearer token locally, can launch configured OIDC login, processes OIDC bearer token callbacks, browser Authorization Code + PKCE callbacks, and backend broker callbacks, injects Authorization headers, shows current frontend role, disables protected actions by role, and downloads artifacts through authenticated fetch when needed. |
| Automated tests | Partial | Backend tests cover missing token 401, wrong role 403, OIDC JWT verification, invalid OIDC signatures, runner token boundary, server-side OIDC broker session token issuance, restricted upload download policy, and linked build download policy/audit; Python tests cover OIDC check CLI discovery/production/broker checks; frontend unit tests cover auth i18n, auth header injection, OIDC URL/callback helpers, browser PKCE token exchange, broker exchange, token UI, viewer permission gating, and upload auth headers; Playwright covers token save/header injection, OIDC callback storage, and viewer protected-action gating. |

#### 6. Audit archive and signing

| Subtask | Status | Notes |
|---|---|---|
| Filtered archive export API | Done MVP | `GET /api/audit-events/archive` accepts the same filters as `/api/audit-events`. |
| Canonical digest | Done | Archive response includes `digestAlgorithm=sha256` and `digest` over the canonical payload. |
| Optional signature | Done MVP | `AUDIT_ARCHIVE_HMAC_KEY` enables `signatureAlgorithm=hmac-sha256` and `signature`; `AUDIT_ARCHIVE_HMAC_KEY_ID` records a non-secret key id for rotation evidence. |
| Export audit event | Done | Exporting an archive records `audit.archive.export` after payload generation. |
| Automated tests | Done MVP | Backend test verifies auth requirement, event filtering, digest recomputation, HMAC signature, and export audit event. |
| Digest-addressed archive storage | Done MVP | Exported archive payloads are persisted to local or MinIO-compatible artifact storage as `audit-archives/sha256/<digest>.json`; response and export audit event include `archiveUri`. |
| Immutable external archive storage | Partial | Digest-addressed MinIO/RustFS object persistence exists; optional object-lock retention mode/days and legal hold are applied and returned as archive evidence when configured; `scripts/rustfs_check.py --object-lock` can live-verify retention/legal hold, and `--production --skip-container-check` validates an explicitly named production-like bucket plus explicit retention mode/days policy. |
| Key management and rotation | Partial | Archive responses can include `signatureKeyId` so rotated HMAC keys are identifiable; HMAC key material should still move to Vault/SOPS/Nomad Variables/cloud KMS with a documented rotation policy. |

#### 7. Secret management

| Subtask | Status | Notes |
|---|---|---|
| Secret reference format | Done | Supports `secret:<name>` and `secret://<name>` in Manifest-derived config, variables, workloads, and Build Lock fields. |
| Preserve references in persisted artifacts | Done MVP | Manifest, Build Lock, audit, and reproducibility evidence should retain references instead of plaintext secret values. |
| Env secret backend | Done | `SECRET_BACKEND=env` maps refs to `PACKAGING_SECRET_*` variables, for example `secret:db/root-password` -> `PACKAGING_SECRET_DB_ROOT_PASSWORD`. |
| File secret backend | Done | `SECRET_BACKEND=file` reads a JSON object from `SECRET_FILE`. |
| SOPS secret backend | Done MVP | `SECRET_BACKEND=sops` decrypts `SOPS_FILE` through `SOPS_COMMAND --decrypt --output-type json`, supports exact keys and nested JSON fields, and keeps plaintext only in process memory before runner env injection. |
| Vault KV v2 backend | Done MVP | `SECRET_BACKEND=vault` reads `GET /v1/<VAULT_KV_MOUNT>/data/<secret-ref>` with `VAULT_TOKEN` and optional `VAULT_NAMESPACE`, using `VAULT_SECRET_FIELD` default `value`. |
| Nomad submit integration | Done | Real Nomad job creation resolves refs and injects secret values into runner task environment. |
| Runner workspace replacement | Done | Runner resolves refs from environment before rendering final config, variables, and workloads into the packaging workspace. |
| Missing secret failure | Done | Missing secret config fails job creation or runner startup before packaging. |
| Production backend | Done MVP | Vault KV v2, Nomad Variables, and SOPS encrypted file backends exist; native cloud KMS backend remains optional production hardening if required by the target environment. |
| Secret access audit | Done MVP | Approve/retry records `secret.resolve` events with actor, build/product, stage, target, secret count, and referenced secret names; values and runner env values are not recorded. |
| Secret reference control plane | Done | JSON/PostgreSQL persistence, CRUD, enable/disable, RBAC, online resolution checks, last-success/failure, version/rotation/expiry metadata, safe audit events, aggregate readiness and low-cardinality Prometheus metrics are implemented. Vela never stores or returns resolved values. |
| Secret reference Studio | Done | The admin console provides a responsive reference directory and detail/editor workflow; admins manage metadata, operators verify, and viewers inspect safe health state. |

### P2 - Runner and Operations

| Task | Status | Why it matters | Next action |
|---|---|---|---|
| Nomad production job policy | Done MVP | Scheduler submits jobs with kernel/node-class constraints, cache mounts, resource limits, ephemeral disk, log rotation, kill timeout, max run duration, and explicit restart/reschedule policy. | Run `nomad_check_cli.py` and one real preview job against the final production node pools. |
| Dagger fixture-based testing | Done MVP | Local acceptance can run Dagger with a deterministic Linux fixture package and validate marker/build id; Windows has deterministic setup/signing fixture coverage; `fixture_golden_cli.py` validates deterministic artifacts, metadata, checksums, and signing evidence as a local governance gate. | Add broader matrix for multiple base images and real product golden archives after production samples are standardized. |
| Runner cache observability | Done MVP | Runner writes cache snapshots to build logs, heartbeat summaries, workspace JSON, host-side Python CLI reports, and Prometheus cache metrics for entries, bytes, files, and scan truncation. | Tune cache thresholds once production runner cache paths and expected sizes are known. |
| Metrics endpoint and alert rules | Done MVP | Prometheus-style `/metrics` endpoint exposes build states, release gate blockers, upload retention/policy, runner availability, running builds, heartbeat age, and runner cache metrics; alert rules and Alertmanager routing examples cover API, runner, runner cache truncation, build, release gate, and artifact retention risks. | Add production-specific threshold tuning and real receiver integration after topology is fixed. |
| Lifecycle reconciliation coverage | Done MVP | Nomad lifecycle monitor is covered by deterministic fake-scheduler tests and a Python confirmation-light check script for local/CI validation; `nomad_check_cli.py` validates live leader/ready nodes/node classes; `production_readiness_cli.py` can run lifecycle, observability, IdP, object-lock, GitLab, Windows, and Nomad readiness gates as one release-readiness command. | Execute live Nomad cluster acceptance after production topology is fixed. |

### P3 - Frontend Polish

| Task | Status | Why it matters | Next action |
|---|---|---|---|
| Manifest editor coverage for every advanced schema field | Partial | Common fields are covered; raw JSON remains the full-fidelity path for uncommon nested fields. | Add structured editors for advanced Docker/systemd fields if users need them often. |
| Large-form ergonomics | Partial | Build creation is step-based; Manifest/product forms could use more drawer/dialog split flows. | Split complex Manifest editing into focused panels or drawers. |
| Mobile polish | Deferred | User explicitly prioritized PC desktop. | Revisit after desktop flow stabilizes. |
| Visual regression testing | Done MVP | Playwright captures desktop screenshots for overview, build list, create-build component step, and audit center. | Extend screenshot coverage when new critical desktop pages or drawers are added. |

## Current Task Check

The current task is to harden the core release/build flow and track milestone completion. Result:

- Done: documented feature milestones with status, completion estimate, acceptance criteria, current evidence, and remaining work.
- Done: confirmed the admin console can self-configure core Manifest fields without raw JSON for common workflows.
- Done: confirmed studio/backend Manifest validation now agree on target package names.
- Done: implemented and live-verified RustFS/MinIO-compatible artifact source resolution for exact/wildcard object paths and `.sha256` sidecar checksums.
- Done: implemented S3-compatible acceptance through `acceptance_cli.py run --artifact-store s3`; RustFS remains the local test Provider and final artifact URIs are `s3://...`.
- Done: implemented and live-verified Windows fixture acceptance; final artifact was a `*-setup.exe` fixture, marker/build-id download verification passed, Preview validation passed, and Release gate blocking count was `0`.
- Done: implemented Windows signing hook contract and deterministic signing fixture; local/CI Windows acceptance can now verify setup marker, signing marker, build id, Preview validation, and Release gate.
- Done: implemented AuthN/AuthZ foundation, OIDC/JWKS verification, optional server-side OIDC code+PKCE broker, persisted platform session store/logout, route-level role checks, download policy enforcement, and auth-aware frontend state.
- Done: implemented independent audit events, audit archive digest/HMAC signing, digest-addressed archive storage, optional RustFS/MinIO object-lock evidence, correlation ID persistence, notification center, metrics endpoint, Prometheus rules, Alertmanager examples, and Secret management MVP with env/file/SOPS/Vault KV v2/Nomad Variables backends.
- Done: added `scripts/production_readiness_cli.py` as an aggregate production readiness gate runner for local governance checks plus explicit IdP, object-lock, GitLab package, and Windows runner live gates.
- Done: added machine-readable `packaging.production_readiness.report/v1` output to `production_readiness_cli.py` with `--json`, `--report-file`, summary counts, per-gate details, exit code, and secret-like detail redaction for release evidence archival.
- Done: added `scripts/nomad_check_cli.py` for live Nomad leader, ready-node, and Linux/Windows node-class readiness, and wired it into `production_readiness_cli.py` through `--nomad-live` / `--require-nomad-live`.
- Done: added `scripts/artifact_retention_cli.py` to validate upload metadata contracts and expired artifact download rejection, and wired it into `production_readiness_cli.py` through `--artifact-retention-live` / `--require-artifact-retention-live`.
- Done: added `scripts/notification_routing_cli.py` to validate notification severity routing and optionally dispatch matching notifications to webhook receivers, and wired it into `production_readiness_cli.py` through `--notification-routing-live` / `--require-notification-routing-live`.
- Done: added `scripts/correlation_trace_cli.py` to trace requestId/correlationId across audit events, builds, build logs, uploads, and notifications, with confirmation lights and `packaging.correlation_trace.report/v1` JSON output.
- Done: added `scripts/fixture_golden_cli.py` and wired it into production readiness local governance to verify deterministic Linux package, Windows setup, and Windows signing fixture artifacts.
- Done: hardened `--require-broker` so the aggregate gate fails unless broker live acceptance is actually run with `--idp-live --broker-live`.
- Done: added signed Release evidence archive export, persisted under `release-evidence/sha256/<digest>.json`, with frontend export button and audit event.
- Done: fixed the Playwright visual regression gate and added desktop screenshot baselines for overview, builds, create-build component step, and audit center.
- Done: added runner cache Prometheus metrics from cache heartbeat/log summaries and a `VelaRunnerCacheScanTruncated` alert.
- Done: refreshed automated verification on 2026-10-22: backend Go tests/vet/race, 122 Python tests, 90 frontend unit tests, dependency audit, production build, OpenAPI parsing, and diff check all passed.
- Done: managed integration governance, Secret Backend/Auth/S3 administration, GitLab readiness/observability, and Studio bundle splitting were committed as `35f0138`.
- Done: GitLab Provider resilience now applies shared concurrency/rate limits, idempotent retry, circuit breaking, short catalog caching, metrics, alerts, Dashboard panels, and Studio status visibility.
- Done: GitLab Provider configuration is now managed in Studio, persisted and hot-applied through governed Secret References. A service-account PAT or Group Access Token can discover all membership projects through searchable dropdowns; an optional allowlist narrows that identity boundary, and BuildLock records both project ID and namespace snapshot. Vela can also create, reconcile/rotate, inspect, and safely delete per-project Pipeline Webhooks through a separate `api`/Maintainer management credential; inbound callback secrets remain independent, and only exact Vela callback URLs are mutable.
- Done: completed the S3/Secret Backend/Auth control-plane pass. Studio now manages archive Object Lock retention and Legal Hold, the backend verifies bucket Object Lock capability, Secret Backend tests validate Vault/Nomad bootstrap identities, and OIDC settings can be discovered safely from an Issuer before JWKS testing and hot application.
- Remaining: production Windows Inno/WiX packaging on a Windows host with real certificate signing, live production IdP acceptance, optional refresh-token rotation beyond short-lived persisted platform sessions, native cloud KMS secret backend if required by production standards, production object-lock/WORM retention policy and key rotation, and live external acceptance for GitLab/object-lock/Nomad/notification receivers where production infrastructure is required.

## Suggested Next Step

Next best local step: add a trusted supply-chain verifier/scanner contract and connect server-owned signature, SBOM/provenance, and vulnerability results to the GitLab image Release Gate. After that, run the documented GitLab canary and full live acceptance without removing the S3 fallback. Production Windows Inno/WiX signing, production IdP acceptance, live object-lock bucket acceptance, and live Nomad/GitLab acceptance still require external systems.
