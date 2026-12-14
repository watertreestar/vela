# Vela

**简体中文** | [English](./README.en.md)

面向 Linux 与 Windows 交付场景的企业级安装包构建与发布控制面。

通过声明式产品定义、分层在线配置、不可变构建锁（`BuildLock`）与受控执行器，让团队无需维护分散的打包脚本即可稳定产出可审计、可回滚的离线安装包。

---

## 核心能力

- **双端离线安装包交付**：
  - **Linux（`.tar.gz`）**：内置统一生命周期 CLI `velactl`，支持离线 Docker 镜像自动导入（`docker load`）、受保护目录保留（`preservePaths`，默认 `data` / `logs`）、备份恢复（`restore`）与声明式原地升级及故障自动回滚（`upgrade`）。
  - **Windows（`.exe`）**：内置 **Inno Setup / NSIS** 双安装器引擎，支持应用元数据与 `.ico` 图标自定义、零手写脚本自动生成安装脚本，以及构建/发布时**可选代码签名**（Fail-Closed，明确审计「已签名 / 未签名」）。
- **自助式产品建模与在线分层配置**：
  - **4 步引导式产品编辑**（基础信息 → 单平台全宽打包配置 → 组件来源 → 工作负载与默认运行时），支持平台启用/暂存恢复、实时必填校验与一键定位。
  - **组件自助管理**：支持 OCI 镜像、组件目录版本、GitLab Package / Job Artifact / Registry、S3 / Astrum、固定链接与手动上传，支持自定义包内落盘路径（`targetPath`）与安全自动解压（`extract`）。
  - **四层在线配置文件覆盖**：`产品默认 → 环境覆盖（QA/Prod）→ 客户覆盖 → 单次构建临时覆盖`，支持 `{{变量}}` 模板渲染与 `secret:<name>` 引用扫描，并兼容存量磁盘模板兜底。
- **不可变构建锁与发布治理**：
  - 每次构建固化组件摘要（SHA-256 / OCI Digest）、落盘路径、配置文件与运行时参数为不可变 `BuildLock`。
  - 完整发布治理闭环：候选构建 → QA 验收（`beta` / `rc` / `stable` 门禁）→ 正式发布单（`ProductRelease`，产品/研发双轨说明 + 受控 `release_repackage`）→ 原子切换发布通道指针（`ChannelPointer`）与发布证据归档。
- **企业级安全、身份与可观测性**：
  - 内置本地账号体系 + 标准 OIDC / PKCE Token Broker + 细粒度 RBAC（`admin` / `operator` / `qa` / `product` / `viewer`）+ 多账号独立已读站内信。
  - 密钥引用治理（支持 `env` / `file` / `sops` / `vault` / `nomad` 后端，密钥值绝不落库、不进浏览器、不入日志）。
  - 安全基线（同源 CORS 收口、安全响应头、Webhook SSRF 防护、可签名审计归档与 S3 Object Lock WORM 保留）+ Prometheus / Grafana / Alertmanager 观测规则。

---

## 架构总览

```mermaid
flowchart LR
  User[产品 / 研发 / QA / 运维] --> Studio[Vela Studio<br/>React 18 + Ant Design 5 + Strict TS]
  Studio --> Conductor[Conductor API<br/>Go 控制面]

  Conductor --> PG[(PostgreSQL 18<br/>默认存储 / JSON 兜底)]
  Conductor --> Nomad[Nomad 调度层<br/>ACL + Task Variables]
  Conductor --> Store[(S3 / RustFS / Astrum<br/>制品 / 安装包 / 审计归档)]

  Nomad --> LinuxRunner[Linux Runner<br/>Docker + Bun + 可选 Dagger]
  Nomad --> WinRunner[Windows Runner<br/>raw_exec + Bun + Inno / NSIS + 可选 SignTool]

  LinuxRunner --> Conductor
  WinRunner --> Conductor
```

更多架构与执行细节：
- [系统架构与状态机](docs/architecture.md)
- [Nomad 与 Dagger 架构专题](docs/nomad-and-dagger-architecture.md)
- [velactl 运行时与升级契约](docs/velactl-runtime.md)

---

## 仓库结构

| 目录 | 说明 |
|---|---|
| `conductor/` | Go 控制面 API 服务（产品定义、构建锁解析、发布治理、RBAC/OIDC、Nomad 调度、S3/Astrum/GitLab 集成） |
| `studio/` | 严格 TypeScript 的 React 18 + Ant Design 5 Web 控制台 |
| `runner/` | TypeScript / Bun 轻量执行器（任务认领、组件校验下载、配置渲染、Linux `.tar.gz` 与 Windows `.exe` 打包） |
| `velactl/` | Go 编写的 Linux 安装包内唯一生命周期管理工具（`doctor`/`install`/`start`/`stop`/`restart`/`status`/`restore`/`upgrade`/`uninstall`） |
| `products/` | 示例产品定义与默认模板（如 `products/lsap/product.json`） |
| `infra/` | 基础设施编排与运维资产：`deploy/`（生产 Compose 与定时备份单元）、`postgres/`（初始化 DDL）、`nomad/`、`dagger/`、`prometheus/`、`grafana/` |
| `scripts/` | Python 3 统一验证门禁（`verify_cli.py`）、UI 质量门禁（`ui_quality_gate.py`）、Git Hooks（`git_hooks_cli.py`）、PG 备份（`pg_backup_cli.py`）与专项验收工具 |
| `docs/` | 架构设计、API / OpenAPI 3.1 规范、生产部署运维手册与需求双文档（`docs/requirements/`） |

---

## 快速开始

### 1. 生产 / 预发环境一键部署（Docker Compose）

官方生产编排位于 `infra/deploy/docker-compose.prod.yml`（内含 PostgreSQL 18、Conductor 与同源 Nginx 托管的 Studio）：

```bash
# 1. 复制并填写私有环境变量文件（替换全部 CHANGE_ME，切勿提交到 Git）
cp infra/deploy/.env.production.example /etc/vela/prod.env
chmod 600 /etc/vela/prod.env

# 2. 校验编排并启动服务
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env config --quiet
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env up -d --build

# 3. 健康检查
curl -fsS http://127.0.0.1:8080/api/health
```

完整上线检查清单、TLS 反向代理（Nginx / Caddy）、PostgreSQL 定时备份/恢复演练与版本回滚步骤见 [生产部署、备份与回滚运维手册](docs/production-deployment-runbook.md)。

### 2. 本地开发环境

#### 依赖服务（PostgreSQL / RustFS / 可选 Nomad）

```bash
# 启动本地 PostgreSQL（或使用现有 PG 16+/18 实例）
docker compose up -d postgres

# 本地 S3 兼容制品存储测试默认使用 RustFS
docker compose up -d rustfs

# 可选：启动本地 Linux Nomad 节点（挂载 Docker socket，标签 meta.node_class=linux-packager）
docker compose --profile nomad-container up -d nomad
```

#### 启动 Conductor API（Go）

```bash
cd conductor
go run ./cmd/server
```

默认监听 `:8080`，默认使用 PostgreSQL 存储与 `DRY_RUN=true`（干跑调度）。设置 `DRY_RUN=false`、`NOMAD_ADDR` 与 `PACKAGING_RUNNER_IMAGE` 后可向真实 Nomad 提交打包任务。

#### 启动 Studio 控制台（Node.js 22+）

```bash
cd studio
npm ci
npm run dev
```

#### 运行或构建 Runner（Bun）与 `velactl`

```bash
# 本地单次执行 Runner（调试排队中的构建任务）
cd runner
bun install --frozen-lockfile
bun package-runner.ts

# 构建 Linux Runner 容器镜像（从仓库根目录执行）
docker build -f runner/Dockerfile -t packaging-runner:local .

# 构建 velactl
cd velactl
go build -o ../dist/velactl .
./../dist/velactl --help
```

---

## 质量门禁与 CI 信任链

项目通过 `scripts/verify_cli.py` 提供分层累计验收门禁（不以本地或夹具检查替代真实 `live` 环境验收）：

```bash
# 安装本地跨平台 Git Hooks（pre-commit / pre-push）
python scripts/git_hooks_cli.py install

# 分层门禁：static -> unit -> e2e -> live（默认累计执行）
python scripts/verify_cli.py check --suite static --json
python scripts/verify_cli.py check --suite unit --json
python scripts/verify_cli.py check --suite e2e --json

# 单独运行某一集合（不代表其他集合已通过）
python scripts/verify_cli.py check --suite static --only-suite --json

# Studio 专项验证
cd studio
npm run typecheck
npm test -- --run
npm run build
npm run test:e2e
```

CI 流水线（`.github/workflows/vela-ci.yml` 与 `.gitlab-ci.yml`）均以 `scripts/verify_cli.py` 与 `scripts/git_hooks_cli.py check` 作为唯一权威门禁来源：
- **static**：`git diff --check`、TypeScript 棘轮（零新增非 TS 业务文件）、Go `go vet`、Studio `tsc --noEmit`、`ui_quality_gate.py`、Runner 类型/打包检查、Prometheus & Alertmanager 规则校验。
- **unit**：Conductor 全量与核心包 `-race`、`velactl -race`、Studio Vitest、Runner `bun test`、Python `unittest`、Fixture Golden。
- **e2e**：Studio 生产构建、Playwright 桌面 + 移动端 E2E、Nomad 生命周期与 Runner Auth 协议夹具。
- **live**：受控隔离环境中的真实 PostgreSQL、S3/RustFS Object Lock、GitLab、Nomad Linux/Windows Runner、Inno Setup + SignTool、OIDC 与通知路由验收（详见 [生产就绪验收指南](docs/production-readiness.md)）。

---

## 文档导航

### 架构与运行时
- [系统架构、数据流与状态机](docs/architecture.md)
- [Nomad 与 Dagger 架构专题](docs/nomad-and-dagger-architecture.md)
- [velactl 运行时、离线镜像加载与原地升级契约](docs/velactl-runtime.md)
- [Nomad Runner 生命周期](docs/nomad-runner-lifecycle.md)
- [构建运行图说明](docs/build-execution-graph.md)
- [开发总览](docs/development-summary.md)

### 部署、安全与运维
- [生产部署、备份与回滚运维手册](docs/production-deployment-runbook.md)
- [生产级身份、对象锁与运行环境验收](docs/production-readiness.md)
- [日常运维操作指南](docs/operation-guide.md)
- [本地一键验收说明](docs/local-acceptance.md)
- [密钥引用治理规范](docs/secret-reference-management.md)
- [认证模式 Runner E2E 契约](docs/runner-auth-e2e.md)

### API 与 Schema 契约
- [API 概览与认证说明](docs/api.md)
- [OpenAPI 3.1 完整规范](docs/openapi.yaml)
- [产品定义 Schema](docs/product-manifest.schema.json)
- [组件输出清单契约](docs/component-output-manifest.md)
- [GitLab 组件集成设计](docs/gitlab-component-integration.md)
- [错误码与结构化错误处理](docs/error-handling.md)

### 规划与核心需求文档
- [当前 Milestone / Phase 进度看板](plans.md)
- [产品编辑引导式重构](docs/requirements/product-editor-guided-ux.human.md)（[详细规格](docs/requirements/product-editor-guided-ux.ai-spec.md)）
- [P0 双端安装包交付闭环](docs/requirements/p0-dual-target-packaging-delivery.human.md)（[详细规格](docs/requirements/p0-dual-target-packaging-delivery.ai-spec.md)）
- [自定义组件、在线配置文件与升级制品锁定](docs/requirements/product-components-config-files-and-packaging.human.md)（[详细规格](docs/requirements/product-components-config-files-and-packaging.ai-spec.md)）
- [Windows 可选签名、Manifest 体验与 CI 信任链](docs/requirements/optional-signing-manifest-ux-and-ci-trust.human.md)（[详细规格](docs/requirements/optional-signing-manifest-ux-and-ci-trust.ai-spec.md)）
- [产品发布与 GitLab Hub](docs/requirements/release-and-gitlab-hub.human.md)（[详细规格](docs/requirements/release-and-gitlab-hub.ai-spec.md)）

---

## 核心环境变量速查

完整生产环境变量模板请直接参考 [`infra/deploy/.env.production.example`](infra/deploy/.env.production.example)。常用启动参数如下：

| 变量 | 默认值 | 说明 |
|---|---|---|
| `PORT` | `8080` | Conductor API 监听端口 |
| `STORE_DRIVER` | `postgres` | 存储驱动（默认 `postgres`，仅本地兜底可用 `json`） |
| `DATABASE_URL` | `postgres://packaging:packaging@127.0.0.1:5432/packaging?sslmode=disable` | PostgreSQL 连接串 |
| `DRY_RUN` | `true` | 为 `false` 时向 Nomad 提交真实打包作业 |
| `AUTH_ENABLED` | `false` | 生产环境必须设为 `true`，开启登录会话/OIDC/RBAC 鉴权 |
| `AUTH_SESSION_STORE_ENABLED` | `false` | 设为 `true` 时持久化平台会话并支持服务端注销吊销 |
| `AUTH_SESSION_HMAC_KEY` | — | 平台会话签名密钥（生产环境必填，>= 32 字节随机值） |
| `AUTH_RUNNER_TOKEN` | — | Runner 认证令牌（仅注入 Nomad Task Variables，不进环境变量/日志） |
| `RUNNER_EXECUTION_HMAC_KEY` | — | 单次构建执行能力签名密钥（仅 Conductor 持有） |
| `CORS_ALLOWED_ORIGINS` | 空 | `DRY_RUN=false` 时留空即默认同源收口，不放行任意跨域 |
| `NOTIFICATION_ALLOW_PRIVATE_NETWORKS` | `false` | 默认拦截指向内网/回环/元数据 IP 的 Webhook（防 SSRF） |
| `ARTIFACT_STORE` | `local` / `s3` | 启动期兜底存储；运行时可在 Studio「系统设置 → 制品存储」热切换 |
| `SECRET_BACKEND` | `env` | 密钥后端：`env` / `file` / `sops` / `vault` / `nomad`，可在 Studio 热验证与切换 |
| `PACKAGING_RUNNER_COMMAND` | `bun /app/package-runner.ts` | Linux Nomad Runner 启动命令 |
| `WINDOWS_RUNNER_COMMAND` | `bun C:\packaging-runner\package-runner.ts` | Windows Nomad Runner 启动命令 |
| `WINDOWS_SIGNING_CMD` | — | 可选 Windows 签名命令；请求签名但未配置时直接 Fail-Closed 拦截 |

---

## 开发规范

- **脚本语言**：自动化脚本统一使用 Python 3，不新增通用 PowerShell 自动化脚本。
- **TypeScript 严格模式**：`studio/` 与 `runner/` 新增或重构模块必须使用 `.ts` / `.tsx`，开启 `strict`，通过棘轮检查禁止新增 JS 业务文件。
- **命名约定**：
  - Go 标识符使用 `MixedCaps`（如 `RequestID`、`BuildLock`）；
  - API JSON 字段使用 `camelCase`（如 `productId`、`correlationId`）；
  - 结构化日志与 Prometheus 指标字段使用 `snake_case`（如 `request_id`、`duration_ms`）；
  - 错误码使用 `SCREAMING_SNAKE_CASE`（如 `BUILD_STATE_CONFLICT`）；
  - 门禁与校验 ID 使用点分 `kebab-case`（如 `release.fixed-version`）。
- 仓库完整协作与门禁规则见 [`AGENTS.md`](AGENTS.md)。
