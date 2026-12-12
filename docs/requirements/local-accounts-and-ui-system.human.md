# Vela 内置账户、通用 OIDC 与 Studio 统一界面及验收闭环需求文档（精简版 · 给人看）

> **文档角色**：产品、研发与测试的权威需求对齐摘要  
> **配套详细规范**：[local-accounts-and-ui-system.ai-spec.md](file:///C:/Users/Administrator/gearlic/vela/docs/requirements/local-accounts-and-ui-system.ai-spec.md)  
> **创建日期**：2026-12-06

---

## 一、核心目标

1. **内置账户 + 通用标准 OIDC 共存**：
   - **内置本地账户开箱即用**：支持用户名 + 密码登录、安全密码哈希持久化（同时支持 PostgreSQL 与 JSONStore）、初始化管理员引导、Admin 后台用户管理（新建/编辑角色/启用停用/重置密码/删除）与已登录用户自主修改密码；
   - **标准 OIDC 完全可选**：明确支持任意符合 OpenID Connect 标准的 IdP（如 Authentik、Dex、Authelia、Casdoor、Okta、Entra ID、GitLab OIDC、Keycloak 等），Keycloak 仅作为其中一种可选实现，界面和文档去除 Keycloak 绑定感；
   - **兼容既有方式**：保留 `AUTH_ENABLED=false` 免登开发模式及静态角色 Bearer Token（`AUTH_ADMIN_TOKEN` 等）与 `runner` 系统令牌。
2. **Studio 唯一基础组件库与递进式交互重构**：
   - **唯一组件库**：仅保留 **Ant Design 5 + `@ant-design/icons`**，彻底移除 `lucide-react` 与 `framer-motion` 依赖，消除业务代码中的原生 `<button>` / `<textarea>` / `<input>` / `<select>` / `<table>` 混用；
   - **消除同页分栏“列表 + 编辑”**：页面主视图只聚焦单一主任务（列表表格 + 筛选/主操作栏）；轻量新建/编辑/配置统一进入 **Drawer / Modal**，复杂对象（产品配置、产品发布单、GitLab 项目流水线）点击进入 **带面包屑返回的二级详情视图**；
   - **去分割线、去冗余描述文字**：去除装饰性边框/分割线和大段 `<Alert type="info">` / 解释性段落，用留白、轻灰表面对比、紧凑标签与清晰的层级直接表达意图。
3. **前端样式 / 交互 / 布局自动验收闭环与语义化 Token 体系**：
   - **语义化 Token 单一事实源（SSOT）**：建立 `studio/src/theme/tokens.ts`（统一驱动 Ant Design `ConfigProvider` 与语义 Token 契约）及同步的 `studio/src/theme/tokens.css`（`:root` CSS 变量），将表面、文字、边框、品牌交互、语义状态、代码语法、字号、圆角、阴影集中管理，禁止业务 CSS/TSX 写死 `#hex` 或 `rgb()/rgba()` 色值，从根源防止样式不一致与漂移；
   - 搭建并接入 `python scripts/verify_cli.py` 的双层前端自动验收门禁：
     - **静态 UI 门禁（static）**：校验唯一组件库、禁止原生表单/按钮逃逸、禁止列表+编辑分栏网格、约束 `<Divider>` 与方向边框及冗余提示文案，以及 **语义化 Token 独占校验（业务 CSS/TSX 零硬编码色值）与 TS/CSS Token SSOT 一致性校验**；
     - **真实浏览器布局/样式/交互闭环门禁（e2e，Playwright 桌面 1440×960 + 手机 390×844）**：遍历全站页面核对计算样式与 `:root` 语义化 Token 运行时一致性、零溢出/零重叠、零控制台报错、列表页初始态不含同屏编辑器（递进交互验证）、核心业务交互闭环及真实截图留证。

---

## 二、内置账户业务规则与角色权限

| 规则主题 | 已确认口径 |
|---|---|
| 角色集合 | 复用现有 5 用户角色：`admin`、`operator`、`qa`、`product`、`viewer`；`runner` 保持系统专用令牌，不创建本地登录账号。 |
| 登录与会话 | `POST /api/auth/login` 校验用户名密码（bcrypt 哈希），签发现有 `pps_` 平台会话令牌并落盘 `AuthSession`，退出登录（`POST /api/auth/logout`）立即吊销；内置账户用户 ID 使用 `user:<username>`，完整兼容 `stable` 发布 SoD 职责分离校验。 |
| 初始化引导 | 支持环境变量 `AUTH_BOOTSTRAP_ADMIN_USERNAME` + `AUTH_BOOTSTRAP_ADMIN_PASSWORD` 在本地用户为空时幂等创建初始管理员；不硬编码弱口令。 |
| 安全边界 | 停用账号、变更角色或修改/重置密码时立即吊销该用户现有活跃会话；禁止删除或降级最后一个启用的 `admin` 账号；用户列表与详情永不返回密码哈希。 |
| OIDC 兼容 | 未配置 OIDC 时也可仅凭内置账户开启 `AUTH_ENABLED=true`；配置 OIDC 后登录页同时提供「账号密码登录」与「OIDC 单点登录」（按钮按通用 OIDC 文案展示），静态 Token 收纳在次级折叠入口。 |

---

### 三、Studio 精简导航（10 项）与递进式交互映射

将原有 18 个碎片化菜单融合收敛为 **4 组 10 项核心导航**（保留全部历史 URL 深链自动路由兼容），并以轻量低权重 `InlineNotice` 替代全站抢眼的红色 `<Alert type="error">` 横幅：

| 菜单分组 | 一级菜单（10 项） | 融合功能与页内递进 |
|---|---|---|
| 交付中心 | 总览 / 安装包构建 / 产品发布 | 「安装包构建」融合构建记录、新建构建向导（面包屑返回）与日志锁定；「产品发布」含发布单与通道回滚。 |
| 制品与配置 | 制品管理 / 产品配置 / GitLab 联动 | 「制品管理」融合组件库、组件构建记录、手动上传与安装包；「产品配置」融合 Manifest 与覆盖配置。 |
| 平台治理 | 执行与自动化 / 账号与安全 / 审计日志 | 「执行与自动化」融合 Runner、交付工作流与通知路由；「账号与安全」融合用户管理、密钥引用与认证/密钥后端。 |
| 系统设置 | 仓库设置 | 输入存储、输出存储、镜像仓库、原始存储。原有链接和管理权限保留。 |

```mermaid
flowchart LR
  subgraph L1["一级列表视图（纯表格 + 搜索筛选 + 主操作）"]
    P["安装包构建 / 产品发布 / GitLab 项目"]
    S["制品管理 / 产品配置 / 执行与自动化 / 账号与安全"]
  end

  subgraph L2["二级递进层"]
    D["Drawer / Modal 抽屉弹窗\n（新建、编辑、配置、通道策略、工作负载编辑）"]
    V["独立二级详情视图（顶部面包屑返回列表）\n（新建构建向导、发布单工作区、GitLab 项目流水线）"]
  end

  S -->|"点击新建 / 编辑 / 查看"| D
  P -->|"点击进入具体对象"| V
  V -->|"点击子项编辑 / 查看日志"| D
```

---

## 四、验收标准

1. **后端认证与用户管理**：Go 单元测试与 `-race` 覆盖登录、错密码/停用 401、会话吊销、初始化管理员、最后管理员防锁死、密码修改/重置吊销旧会话、与 OIDC/静态 Token 共存及 PostgreSQL/JSONStore 一致性。
2. **静态 UI 门禁通过**：`package.json` 无 `lucide-react` / `framer-motion`；全站业务代码无非 Ant Design 控件逃逸；分割线与描述文案符合基线约束。
3. **真实浏览器验收闭环通过**：Playwright 桌面 + 手机遍历全站主要路由（含登录与用户管理），计算样式、零溢出、递进交互（无同屏列表+编辑分栏）与截图核查全部通过。
4. **累计全量验收**：`python scripts/verify_cli.py check --suite e2e --json` 全绿通过，无回归。
5. **字体、去 AI 味页头、极简去线与产品配置结构化整改**：
   - 采用本地自托管可变字体（`Inter Variable` + `Noto Sans SC Variable` + `JetBrains Mono Variable`，零外网依赖、支持内网离线部署），收口为严格 4 级语义字号（`20px / 15px / 13px / 12px`）与 3 级字重（`400 / 500 / 600`），数字统一启用 `tabular-nums`，`index.html` 声明 `lang="zh-CN"`。
   - 消除壳层分组 kicker、每页重复的「检查本页」按钮（收口至顶栏「助手」）以及 H1 下紧跟同义 H2 的双标题套娃。
   - 侧栏改用浅灰面域对比替代多余十字分割线，拆除页面内框套框、灰砖指标卡和残留装饰性定向边框。
   - 「产品配置」移除外层大边框卡片并将原始 JSON 降级为按需打开的「源码 (JSON)」Drawer；默认首屏改为结构化的「基础与目标平台 / 组件来源 / 工作负载 / 环境与客户覆盖 / 修订历史」工作台。
