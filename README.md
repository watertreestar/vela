<div align="center">

<img src="docs/assets/vela-hero-zh.png" alt="Vela — 企业级 Linux 与 Windows 离线安装包构建与发布控制面" width="100%" />

<br />

# Vela

**面向 Linux 与 Windows 交付场景的企业级离线安装包构建与发布控制面**

**简体中文** · [English](./README.en.md)

<p>
  <a href="https://github.com/watertreestar/vela/actions/workflows/vela-ci.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/watertreestar/vela/vela-ci.yml?branch=main&style=flat-square&logo=githubactions&logoColor=white&label=CI" alt="CI Status" />
  </a>
  <img src="https://img.shields.io/badge/Targets-Linux%20.tar.gz%20%7C%20Windows%20.exe-2458d5?style=flat-square" alt="Targets" />
  <img src="https://img.shields.io/badge/Installers-velactl%20%7C%20Inno%20Setup%20%7C%20NSIS-0e7490?style=flat-square" alt="Installers" />
  <img src="https://img.shields.io/badge/Control%20Plane-Go%201.25+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Studio-React%2018%20%2B%20Ant%20Design%205-3178C6?style=flat-square&logo=typescript&logoColor=white" alt="Studio" />
  <img src="https://img.shields.io/badge/Database-PostgreSQL%2018-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL" />
  <img src="https://img.shields.io/badge/Deploy-Docker%20Compose-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker Compose" />
</p>

<p>
  <a href="#为什么选择-vela">为什么选择 Vela</a> ·
  <a href="#功能特性矩阵">功能特性矩阵</a> ·
  <a href="#端到端交付流程">交付流程</a> ·
  <a href="#快速部署体验">快速体验</a> ·
  <a href="#技术文档与参考">技术文档</a>
</p>

</div>

---

## 为什么选择 Vela

私有化与离线交付团队通常面临同样的困境：每个产品维护一套脆弱的打包脚本，改一个客户端口或配置文件就要改仓库重打，测试包和正式包边界模糊，Linux 现场升级怕误删数据、失败难回滚。

**Vela 将“打包”和“发布”产品化为一个统一控制面**：

| 传统脚本打包痛点 | Vela 产品化解决方案 |
|---|---|
| 每个产品维护独立 Shell / Inno 脚本，换配置就要改代码 | **声明式产品建模 + 四层在线配置覆盖**，控制台自助调整组件与配置文件，零手写脚本出包 |
| 构建物与来源版本脱节，现场出问题无法复现包内组成 | **不可变构建锁（`BuildLock`）**，固化每个组件 SHA-256 / OCI Digest、落盘路径与渲染配置 |
| Linux 客户现场靠手写 `install.sh` / `upgrade.sh`，升级风险高 | **统一包内 CLI `velactl`**，自动离线 `docker load`、保留 `data`/`logs`，原地升级失败自动回滚 |
| Windows 打包与代码签名强耦合，缺证书无法出内部测试包 | **Inno Setup / NSIS 双引擎 + 可选代码签名**，支持自定义图标与元数据，Fail-Closed 安全审计 |
| 测试候选与正式发版混用，缺少跨角色门禁与证据留痕 | **QA 多通道门禁 + 正式发布单 + 原子通道切换**，全流程审计事件与可验证发布证据归档 |

---

## 功能特性矩阵

### 1. 产品建模与在线配置

| 能力 | 状态 | 产品价值说明 |
|---|:---:|---|
| **引导式 4 步产品编辑** | ✅ | 基础信息 → 单平台全宽打包 → 组件来源 → 工作负载与默认配置，内置必填校验、缺项一键定位与平台停用草稿暂存 |
| **多源组件自助管理** | ✅ | 支持 OCI 镜像、组件目录版本、GitLab Package / Job Artifact / Registry、S3 / Astrum、固定链接与手动上传 |
| **自定义包内落盘与安全解压** | ✅ | 声明任意组件包内目标路径（`targetPath`）与可选自动解压（`.tar.gz`/`.tgz`/`.zip`），内置防目录穿越与软链逃逸校验 |
| **四层在线配置文件覆盖** | ✅ | `产品默认 → 环境覆盖（QA/Prod）→ 客户覆盖 → 单次构建临时覆盖`，支持 `{{变量}}` 渲染、生效预览与存量磁盘模板兜底 |

### 2. 双端离线安装包交付

| 能力 | 状态 | 产品价值说明 |
|---|:---:|---|
| **Linux 离线安装包（`.tar.gz`）** | ✅ | 产物自带唯一生命周期工具 **`velactl`**（`doctor`/`install`/`start`/`stop`/`restart`/`status`/`restore`/`upgrade`/`uninstall`） |
| **离线 Docker 镜像自动导入** | ✅ | `velactl install` / `upgrade` 自动识别并执行 `docker load -i`，无需客户机联网拉取镜像 |
| **运行数据目录保护** | ✅ | 重装与升级默认保护 `data`、`logs`（支持自定义 `preservePaths`）不被覆盖，默认备份自动跳过数据目录防打满磁盘 |
| **声明式原地升级与自动回滚** | ✅ | `velactl upgrade` 内置 SHA-256 校验、防误降级与跨产品拦截，任一步骤或健康检查失败自动回滚至升级前快照 |
| **Windows 双引擎安装向导（`.exe`）** | ✅ | 支持 **Inno Setup** 与 **NSIS** 双引擎，零手写脚本自动生成安装程序，全量锁定组件与配置自动打包 |
| **Windows 品牌定制与可选签名** | ✅ | 可视化配置应用名称、App ID、发布者、版权、许可协议与 `.ico` 图标上传；构建与发布支持按需开启/跳过代码签名 |

### 3. 发布治理与团队协作

| 能力 | 状态 | 产品价值说明 |
|---|:---:|---|
| **不可变构建锁（`BuildLock`）** | ✅ | 每次构建锁定完整组件摘要、配置文件快照与运行时变量，支持实时 SSE 构建日志与构建运行图追踪 |
| **QA 多通道门禁验收** | ✅ | 引导式核对阻塞项、按通道（`beta` / `rc` / `stable`）签发验收结论，`stable` 强制固定版本与职责分离 |
| **正式发布单（`ProductRelease`）** | ✅ | 支持产品说明 / 研发说明双轨协作编辑、受控 `release_repackage` 正式封包与原子切换发布通道指针 |
| **多账号站内信通知** | ✅ | 支持构建就绪、审批与发布事件推送，多账号独立已读状态、深链直达对应资源与定时清理策略 |

### 4. 安全、身份与企业运维

| 能力 | 状态 | 产品价值说明 |
|---|:---:|---|
| **内置本地账号 + OIDC / PKCE** | ✅ | 支持本地账号管理、首次登录强制改密、企业 IdP OIDC 接入与服务端会话持久化吊销 |
| **细粒度角色权限（RBAC）** | ✅ | 区分 `admin` / `operator` / `qa` / `product` / `viewer` 与隔离的 `runner` 任务能力令牌 |
| **零落库密钥引用治理** | ✅ | 统一管理 `secret:<name>` 元数据与轮换状态，支持 `env` / `file` / `sops` / `vault` / `nomad` 后端，明文不落库、不进浏览器 |
| **安全基线与可观测性** | ✅ | 同源 CORS 收口、安全响应头、Webhook SSRF 防护、可签名 WORM 审计归档、Prometheus / Grafana / Alertmanager 全套规则 |

---

## 端到端交付流程

```mermaid
flowchart LR
  A["1. 产品建模<br/>4 步引导配置平台、组件<br/>与四层在线配置文件"] --> B["2. 构建与锁包<br/>生成不可变 BuildLock<br/>产出 Linux .tar.gz / Win .exe"]
  B --> C["3. QA 门禁与发布<br/>多通道验收、双轨发布说明<br/>原子切换 beta / rc / stable"]
  C --> D["4. 客户现场交付<br/>Linux velactl 安装/自动回滚升级<br/>Windows 向导安装与签名校验"]
```

---

## 快速部署体验

通过官方生产编排（PostgreSQL 18 + Conductor + 同源 Studio Nginx）即可快速拉起完整控制台：

```bash
# 1. 准备私有环境变量（替换模板中的 CHANGE_ME 密钥）
cp infra/deploy/.env.production.example /etc/vela/prod.env
chmod 600 /etc/vela/prod.env

# 2. 启动 Vela 完整服务
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env up -d --build

# 3. 检查服务健康状态
curl -fsS http://127.0.0.1:8080/api/health
```

> 完整的 TLS 反向代理配置、PostgreSQL 定时备份与恢复演练、本地开发环境搭建，请参阅下方技术文档。

---

## 技术文档与参考

所有架构设计、环境参数、CLI 规范与运维细则均维护在 `docs/` 中，按需查阅：

| 文档分类 | 推荐入口 |
|---|---|
| **架构与执行引擎** | [系统架构、数据流与状态机](docs/architecture.md) · [Nomad 与 Dagger 架构专题](docs/nomad-and-dagger-architecture.md) · [Nomad Runner 生命周期](docs/nomad-runner-lifecycle.md) · [Runner 说明](runner/README.md) |
| **包内运维 CLI** | [`velactl` 运行时、离线镜像加载与原地升级契约](docs/velactl-runtime.md) |
| **部署、运维与验收** | [生产部署、备份与回滚运维手册](docs/production-deployment-runbook.md) · [生产就绪与 Live 验收指南](docs/production-readiness.md) · [日常运维与本地开发指南](docs/operation-guide.md) · [本地一键验收](docs/local-acceptance.md) · [生产环境变量模板](infra/deploy/.env.production.example) |
| **安全与治理** | [密钥引用治理规范](docs/secret-reference-management.md) · [认证模式 Runner E2E 契约](docs/runner-auth-e2e.md) |
| **API 与契约规范** | [API 概览与认证](docs/api.md) · [OpenAPI 3.1 规范](docs/openapi.yaml) · [产品定义 Schema](docs/product-manifest.schema.json) · [GitLab 组件集成](docs/gitlab-component-integration.md) · [错误码规范](docs/error-handling.md) |
| **规划与协作规范** | [当前 Milestone / Phase 进度看板](plans.md) · [需求双文档目录](docs/requirements/) · [仓库开发与门禁规范](AGENTS.md) |
