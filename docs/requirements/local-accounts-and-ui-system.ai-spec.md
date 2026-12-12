# Vela 内置账户、通用 OIDC 与 Studio 统一界面及验收闭环详细规格书（AI/研发执行 SSOT）

> **文档角色**：后端认证扩展、Studio 唯一组件库与递进式交互改造、前端自动验收闭环的唯一详细契约（SSOT）  
> **配套精简版**：[local-accounts-and-ui-system.human.md](file:///C:/Users/Administrator/gearlic/vela/docs/requirements/local-accounts-and-ui-system.human.md)

---

## 1. 内置本地账户与通用 OIDC 详细规格

### 1.1 数据模型（`conductor/internal/domain/users.go`）

```go
type LocalUser struct {
    ID                  string     `json:"id"`                  // "usr_" + randomID
    Username            string     `json:"username"`            // 3..64 chars, ^[a-zA-Z0-9][a-zA-Z0-9._-]{2,63}$, stored lowercase
    DisplayName         string     `json:"displayName"`         // 1..80 chars
    Role                string     `json:"role"`                // admin | operator | qa | product | viewer
    Enabled             bool       `json:"enabled"`
    PasswordHash        string     `json:"passwordHash,omitempty"` // NEVER serialized to API responses (stripped via LocalUserView)
    MustChangePassword  bool       `json:"mustChangePassword,omitempty"`
    CreatedBy           string     `json:"createdBy,omitempty"`
    CreatedAt           time.Time  `json:"createdAt"`
    UpdatedAt           time.Time  `json:"updatedAt"`
    LastLoginAt         *time.Time `json:"lastLoginAt,omitempty"`
    PasswordUpdatedAt   *time.Time `json:"passwordUpdatedAt,omitempty"`
}

type LocalUserView struct {
    ID                 string     `json:"id"`
    Username           string     `json:"username"`
    DisplayName        string     `json:"displayName"`
    Role               string     `json:"role"`
    Enabled            bool       `json:"enabled"`
    MustChangePassword bool       `json:"mustChangePassword,omitempty"`
    CreatedBy          string     `json:"createdBy,omitempty"`
    CreatedAt          time.Time  `json:"createdAt"`
    UpdatedAt          time.Time  `json:"updatedAt"`
    LastLoginAt        *time.Time `json:"lastLoginAt,omitempty"`
    PasswordUpdatedAt  *time.Time `json:"passwordUpdatedAt,omitempty"`
}
```

### 1.2 密码、会话与安全约束

1. **哈希算法**：使用 `golang.org/x/crypto/bcrypt`（`bcrypt.DefaultCost` = 10）；密码长度 `8..128` 字节（满足 bcrypt 72 字节上限校验：若 >72 字节返回 `400 VALIDATION_INVALID_REQUEST` 或统一约束 `8..72` 字节，明确校验 `8..72` 字节）。
2. **防用户枚举**：登录失败（用户不存在、密码错误、账号已停用）统一返回 `401 AUTH_INVALID_CREDENTIALS`；不存在用户时执行一次 dummy bcrypt 比较以减少时序差异。
3. **会话签发与吊销**：
   - 登录成功签发标准 `pps_` 平台会话令牌（沿用 `issueSessionToken` + `SaveAuthSession`），`Subject = "local:" + user.Username`，`Role = user.Role`，`SessionID = "sess_" + randomID()`。
   - **会话校验增强**：`authenticateSessionToken` 除验证签名、过期与 `AuthSession.RevokedAt` 外，若 `Subject` 为 `local:<username>`，同步检查本地用户仍存在且 `Enabled == true` 且当前 `Role` 与令牌一致；若被停用/删号/改角色，立即拒绝 `401`。
   - **批量吊销**：`Store` 新增 `RevokeAuthSessionsBySubject(subject string, revokedAt time.Time) (int, error)`；在停用用户、变更角色、修改密码、管理员重置密码、删除用户时立即吊销该用户所有活跃会话。
4. **登录暴力破解保护**：内置进程内按 `username` 滑动窗口限流（10 分钟内连续失败 ≥ 10 次返回 `429 AUTH_RATE_LIMITED`，成功登录清零）。
5. **最后管理员保护**：
   - 禁止删除、停用或降级最后一个 `Enabled == true && Role == "admin"` 的本地账户（除非同时配置了静态 `AUTH_ADMIN_TOKEN`？为安全起见，只要操作目标是本地账户，始终禁止导致零启用本地管理员的删除/停用/降级，返回 `409 USER_LAST_ADMIN_PROTECTED`）。
6. **认证开启门禁更新（`auth_manager.go`）**：
   - 允许在 `AUTH_ENABLED=true` 且具备任一管理员入口时生效：**静态 `AdminToken` OR 完整 OIDC 登录 OR 至少 1 个已启用的本地 `admin` 账户**（当启用本地登录且 `SessionHMACKey` 有效时；若未显式设置 `AUTH_SESSION_HMAC_KEY` 且存在本地账户，Conductor 自动生成或持久化稳定会话密钥？注意：若配置了 `AUTH_SESSION_HMAC_KEY` 则使用之；未配置时若本地用户登录触发且未配 `AUTH_SESSION_HMAC_KEY`，服务端在启动/JSONStore/PGStore 无密钥时使用进程内随机 32 字节 fallback 并记录告警，重启后会话重新登录即可，不阻断开箱即用）。
7. **初始化引导（Bootstrap）**：
   - 新增环境变量 `AUTH_BOOTSTRAP_ADMIN_USERNAME`（默认仅当同时提供 `AUTH_BOOTSTRAP_ADMIN_PASSWORD` 时启用）与 `AUTH_BOOTSTRAP_ADMIN_PASSWORD`。
   - Conductor 启动时若两者非空且该用户名不存在（或本地用户数为 0），幂等创建 `role=admin, enabled=true` 账号并记审计 `user.bootstrap`。绝不写入任何硬编码默认密码。
8. **双存储支持（`Store` 接口）**：
   - `ListLocalUsers() ([]domain.LocalUser, error)`
   - `ReadLocalUser(id string) (domain.LocalUser, error)`
   - `ReadLocalUserByUsername(username string) (domain.LocalUser, error)`
   - `CreateLocalUser(user domain.LocalUser) error`
   - `UpdateLocalUser(user domain.LocalUser) error`
   - `DeleteLocalUser(id string) error`
   - `RevokeAuthSessionsBySubject(subject string, revokedAt time.Time) (int, error)`
   - PostgreSQL 建表 `local_users (id TEXT PRIMARY KEY, username TEXT UNIQUE NOT NULL, payload JSONB NOT NULL, updated_at TIMESTAMPTZ NOT NULL)`；JSONStore 持久化至 `dataDir/local_users.json`。

### 1.3 API 契约

| 路由 | 权限 | 行为与返回 |
|---|---|---|
| `GET /api/auth/config` | 公开 | 扩展字段：`localLoginEnabled`（bool，存在启用本地用户或支持本地登录时为 `true`）、`oidcEnabled`（bool）、`staticTokenLoginEnabled`（bool）；保留全部既有 OIDC 字段。 |
| `POST /api/auth/login` | 公开 | 入参 `{username, password}`（`DisallowUnknownFields`）；成功返回 `200 {token, expiresAt, user: LocalUserView}`；失败返回 `401 AUTH_INVALID_CREDENTIALS` 或 `429 AUTH_RATE_LIMITED`；记录审计 `auth.login`。 |
| `GET /api/auth/me` | 已认证任意角色（不含 runner） | 返回当前登录主体 `{id, username?, displayName?, role, authType: "local"\|"oidc"\|"token"\|"open"}`。 |
| `POST /api/auth/change-password` | 已认证本地用户 | 入参 `{currentPassword, newPassword}`；校验当前密码与新密码长度 `8..72`；更新哈希并吊销除当前外（或全部，返回新 token）会话；记录审计 `auth.password.change`。 |
| `GET /api/users` | `admin` | 返回 `{items: LocalUserView[]}`（严禁含 `passwordHash`）。 |
| `POST /api/users` | `admin` | 入参 `{username, displayName, role, password, enabled}`；用户名唯一（重复 `409 USER_ALREADY_EXISTS`）；返回 `201 LocalUserView`。 |
| `PUT /api/users/{id}` | `admin` | 更新 `{displayName, role, enabled}`；触发最后管理员保护与旧会话吊销；返回 `200 LocalUserView`。 |
| `POST /api/users/{id}/reset-password` | `admin` | 入参 `{newPassword, mustChangePassword?}`；更新哈希并立即吊销该用户所有会话；返回 `200 LocalUserView`。 |
| `DELETE /api/users/{id}` | `admin` | 删除本地用户并吊销全部会话；触发最后管理员保护与禁止删除当前登录自身（`409 USER_SELF_DELETE_FORBIDDEN`）；返回 `200 {deleted: true, id}`。 |

### 1.4 通用 OIDC 文案要求
- 后端错误消息与前端 [SecuritySettingsPage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/SecuritySettingsPage.tsx) / [App.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/App.tsx) 不得暗示仅支持 Keycloak；统一使用「标准 OIDC（兼容 Keycloak / Authentik / Dex / Okta / Entra ID / GitLab OIDC 等）」。

---

## 2. Studio 唯一基础组件库与递进式交互规格

### 2.1 唯一组件库约束
- `studio/package.json` **仅允许 `antd` + `@ant-design/icons`** 作为 UI/图标依赖；移除 `lucide-react` 与 `framer-motion`。
- [AgentCopilot.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/features/agent/AgentCopilot.tsx) 的图标迁移至 `@ant-design/icons`；[FadeUp.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/amicro/FadeUp.tsx) 改为纯 CSS / 无动效直出（遵循 `ConfigProvider` `motion: false`）。
- 业务 `.tsx` 中禁止新增或残留原生 `<button>`、`<textarea>`、`<input>`（仅隐藏 `<input type="file" hidden />` 或 Ant Design `Upload` 除外）、`<select>`、`<table>`；统一使用 Ant Design `Button`, `Input`, `Select`, `Table`, `Drawer`, `Modal`, `Breadcrumb`, `Tag`, `Form`, `Descriptions`, `Space`, `Card`。

### 2.2 递进式交互改造清单（消除同页分栏“列表 + 编辑”）

| 页面 / 模块 | 改造前问题 | 改造后递进结构 |
|---|---|---|
| [SecretReferencePage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/SecretReferencePage.tsx) | `270px` 左列表 + 右详情分栏 + 过多描述文案 | 纯表格主视图（搜索/状态筛选/新建按钮）→ 点击行开右侧 `Drawer` 详情，新建/编辑用 `Modal`/`Drawer`。 |
| [OCIRegistryPage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/OCIRegistryPage.tsx) | 表格下方直接平铺大编辑表单 + 只读 Alert | 纯表格主视图 → 点击「新增仓库 / 编辑」弹出右侧 `Drawer` 表单。 |
| [ArtifactStoragePage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/ArtifactStoragePage.tsx) | 左栏导航 + 右侧大表单 + 14 条方向边框 + 冗长说明 | 顶部 `Tabs`（最终成品存储 / 组件输入存储）单列紧凑表单卡片，去多余分割线与说明墙。 |
| [GitLabProjectHubPage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/GitLabProjectHubPage.tsx) | 单页垂直堆叠 5 层（项目表 + 编辑表 + 流水线表 + Jobs 表 + 日志） | **一级**：纳管项目纯列表（新增/编辑走 `Drawer`）；**二级**（点击项目进入，顶部 `Breadcrumb` 返回）：流水线列表 + 触发按钮（触发参数走 `Modal`）；**三级**：点击 Pipeline/Job 在右侧 `Drawer` 查看 Jobs 与日志尾部。 |
| [ProductReleasePage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/ProductReleasePage.tsx) | 同页铺开创建表单 + 发布单表 + 详情 + 双栏大表单 + 绑定表 + 通道策略 | **一级**（Tabs：发布单列表 / 通道分发）：纯发布单列表 + 「新建发布单」按钮（走 `Modal`）；通道页签纯表格 + 「配置访问策略」走 `Drawer` + 回滚走 `Modal`/`Drawer`；**二级**（点击发布单进入，顶部 `Breadcrumb` 返回）：清晰分段工作区（概览与状态 / 发布说明 / 平台绑定与封包），去除冗长说明墙。 |
| [GitLabIntegrationPage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/GitLabIntegrationPage.tsx) | `0.7fr 1.3fr` 左右分栏 + 多处描述文字 | 顶部 `Tabs`（Provider 连接 / 触发与 Webhook / 事件记录）单列清晰展示；Webhook 托管操作走 `Modal`/`Drawer`。 |
| [AdvancedWorkloadEditor.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/AdvancedWorkloadEditor.tsx) | `210px 1fr` 左列表 + 右编辑分栏 + 原生 `<button>` | 工作负载纯表格列表 → 点击行或「新增工作负载」打开右侧 `Drawer` 编辑器。 |
| [NotificationRoutingPage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/NotificationRoutingPage.tsx) | 同页列表 + 内联表单 + 冗长说明 | 纯路由表格列表 → 新增/编辑路由走 `Drawer`。 |
| [SecuritySettingsPage.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/SecuritySettingsPage.tsx) | 过多说明段落与框线 + OIDC 文案偏窄 | 紧凑分组卡片（登录方式与认证开关 / 标准 OIDC 配置 / 角色映射），新增「用户管理」独立菜单或清晰页签（纯表格 + 新增/编辑/重置密码 `Drawer`/`Modal`）。 |
| [App.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/App.tsx) | 原生 `<button>`/`<textarea>`、产品总览/配置与构建详情混排、登录门户仅 Token+OIDC | 清除全部原生按钮/文本框；登录页主推「内置账号密码登录」+ 可选「标准 OIDC 登录」+ 折叠「静态令牌」；顶栏支持个人改密 `Modal` 与退出；主视图聚焦单任务，创建构建/详情抽屉递进清晰。 |

### 2.3 视觉与文案克制准则
- 保持 `AGENTS.md` 既定浅色紧凑后台基线：白底 `#ffffff`、轻灰表头/次级面 `#f6f7f8`、细边框 `#e1e3e6`、统一圆角 `5px`、页标题 `22px`、面板标题 `15px`、正文与表格 `12–13px`。
- 禁止用 `<Divider />` 切割常规表单分组；优先使用 `gap` / `margin` 间距与表面背景区分层级。
- 删除页面顶部或表单内非必要的说明性 `<Alert type="info">` 与超过 1 行的常规教学文案（仅保留错误提示、关键风险确认与权限受限的极简标签）。

### 2.4 语义化 Design Token 体系与防漂移契约
- **单一事实源（SSOT）**：
  - [tokens.ts](file:///C:/Users/Administrator/gearlic/vela/studio/src/theme/tokens.ts)：定义按语义分层的 `semanticTokens`（Surface / Text / Border / Brand / Status / Syntax / Typography / Radius / Shadow）并直接生成 Ant Design 5 `ThemeConfig`（`velaAntdTheme`）；[main.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/main.tsx) 仅引用 `velaAntdTheme` 与 `tokens.css`，不得手写任何硬编码色值。
  - [tokens.css](file:///C:/Users/Administrator/gearlic/vela/studio/src/theme/tokens.css)：在 `:root` 暴露一一对应的语义化 CSS 变量（`--vela-bg-*`、`--vela-text-*`、`--vela-border-*`、`--vela-brand-*`、`--vela-status-*`、`--vela-syntax-*`、`--vela-font-*`、`--vela-radius-*`、`--vela-shadow-*`），保留既有 `--vela-*` 别名为 `var(--vela-*)` 映射避免破坏兼容。
- **防漂移规则**：
  - 静态门禁 `ui.semantic-tokens-only`：禁止在 `studio/src/theme/` 之外的任意非测试 `.css`/`.ts`/`.tsx` 文件中使用硬编码 `#hex` 或 `rgb()/rgba()` 色值。
  - 静态门禁 `ui.token-ssot-sync`：逐项比对 `tokens.ts` 中的 `semanticCssVars` 与 `tokens.css` 的 `:root` 声明，要求键值完全一致（防止 AntD 主题与自定义 CSS 各自演化漂移）。
  - Playwright 浏览器门禁（`studio/tests/e2e/ui-acceptance.spec.ts`）：运行时读取 `:root` 语义 Token 并与实际渲染的 Ant Design 元素计算样式（`body`、`.ant-btn-primary`、`.ant-table-thead th`、`.vela-sider`、`.vela-header`）逐项比对。

### 2.5 精简导航融合与低权重错误反馈契约
- **10 项融合菜单**：侧栏固定收敛为 4 组 10 项（交付中心：`overview`, `builds`, `releases`；制品与配置：`storage`, `products`, `integrations`；平台治理：`runners`, `security`, `audit`，系统设置下为 `repositories`）。仓库设置默认展示输入存储，沿用原有权限。旧链接 `/storage?asset=input|output|raw|registries` 和 `/registries` 归属仓库设置，保留页签。所有历史子路由（`/create`, `/logs`, `/uploads`, `/registries`, `/overlays`, `/automation`, `/notifications`, `/users`, `/secrets`）继续完全可用，自动激活所属父菜单及对应页签/子视图。
- **零抢眼红色错误 Alert**：非测试 `.tsx` 禁止使用 `<Alert type="error">`（由 `ui.no-loud-error-alerts` 静态门禁约束）；统一使用轻量单行组件 [InlineNotice.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/InlineNotice.tsx)（仅消耗 `studio/src/theme/tokens.css` 语义 Token，32px 紧凑行高、中性浅底 + 2px 左侧状态线、可折叠详情），并在 Playwright 实时验收中断言全站核心页面零 `.ant-alert-error` 与零非预期接口错误提示。

### 2.6 统一字体体系、极简去线与产品配置结构化契约
- **离线自托管 2 字族**：`studio/package.json` 引入 `@fontsource-variable/inter`、`@fontsource-variable/noto-sans-sc` 与 `@fontsource-variable/jetbrains-mono`；[index.html](file:///C:/Users/Administrator/gearlic/vela/studio/index.html) 使用 `lang="zh-CN"`；`tokens.ts` 同时配置 `fontFamily` 与 `fontFamilyCode`。静态门禁 `ui.font-family-tokens-only` 禁止 `studio/src/theme/` 之外硬编码 `font-family`。
- **严格 4 级语义字号 & 3 级字重**：`tokens.ts` / `tokens.css` 暴露 `--vela-text-page (20px)`、`--vela-text-section (15px)`、`--vela-text-body (13px)`、`--vela-text-meta (12px)`；静态门禁 `ui.typography-scale-discipline` 禁止非白名单散落字号（如 `10px/11px/17px/19px/21px`）及 `font-weight: 650`。数字统计与表格统一使用 `font-variant-numeric: tabular-nums`。
- **顶栏承载页面定位、主内容区零冗余 Heading**：当前页面 `<h1>`（`15px / weight 600`）直接融入 48px 顶部 Header 栏左侧（紧邻侧栏切换按钮），彻底移除 `<Content>` 顶部的 `.vela-page-heading` 独立标题区块以及各 Tab 内部与 Tab 同名的冗余 `<h2>`（`OCI 镜像仓库`、`制品输出/输入存储`、`交付工作流`、`通知路由`、`用户管理`、`密钥引用`）；「产品配置」工具栏直接融合至 Tabs 右侧 `tabBarExtraContent`。Playwright 门禁断言 `<main>` 内 `.vela-page-heading` 数量为 `0` 且 `h1` 位于顶栏内（`14px–16px`）。
- **产品配置 UI-first 结构化工作台**：移除 `.vela-editor-layout` 外层大框卡片；「产品配置」提供「基础与目标平台 / 组件来源 / 工作负载 / 环境与客户覆盖 / 修订历史」结构化工作台，为 `managed` / `fixed-url` / `manual-upload` / `artifact-repository` 补全表单字段；原始 Manifest JSON 降级为页头「源码 (JSON)」按需打开的右侧 Drawer，首屏默认不暴露裸 JSON 编辑器。

---

## 3. 前端样式 / 交互 / 布局自动验收闭环规格

### 3.1 静态 UI 质量门禁（`scripts/ui_quality_gate.py`，接入 `verify_cli.py --suite static`）
1. **单组件库检查**：检查 `studio/package.json` 依赖禁止出现 `lucide-react`、`framer-motion`、`@radix-ui/`、`@mui/`、`@chakra-ui/`、`bootstrap`、`tailwindcss`（未经授权不得混用第二套组件库）；检查 `studio/src/` 无非 Ant Design 组件库 import。
2. **语义化 Token 独占检查（`ui.semantic-tokens-only`）**：禁止在 `studio/src/theme/` 之外的非测试 `.css`/`.ts`/`.tsx` 中出现硬编码 `#hex` 或 `rgb()/rgba()` 色值。
3. **Token SSOT 同步检查（`ui.token-ssot-sync`）**：校验 `studio/src/theme/tokens.ts` 与 `studio/src/theme/tokens.css` 的语义变量集合与字面值 100% 一致。
2. **原生控件逃逸检查**：扫描 `studio/src/**/*.tsx`（排除 `*.test.tsx`），禁止原生 `<button`、`<textarea`、`<select`、`<table`、以及非 `type="file"` 的 `<input`。
3. **分割线与边框棘轮检查**：禁止业务组件使用 `<Divider`（数量 = 0）；统计 `studio/src/**/*.css` 中 `border-(top|bottom|left|right)` 数量并设严格上限棘轮（较重构前 107 处显著下降）。
4. **反同页分栏编辑器检查**：禁止在 CSS 中定义 `210px/220px/270px + 1fr` 或 `0.7fr 1.3fr` 这类列表+编辑左右分栏布局。

### 3.2 真实浏览器布局/样式/交互闭环门禁（`studio/e2e/ui-acceptance.spec.ts`，接入 `verify_cli.py --suite e2e`）
在 Playwright 桌面（`1440×900`）与手机（`390×844`）双视口下，使用真实页面 + 完备路由覆盖：
1. **零错误与零溢出**：所有页面无 `console.error` / `pageerror`，`document.documentElement.scrollWidth <= window.innerWidth + 1`。
2. **计算样式 Token 校验**：校验页标题 `fontSize` 为 `20px–24px`（目标 `22px`）、正文字号 `12px–14px`、主按钮背景色与圆角 `5px`、白底浅色表面一致。
3. **递进交互不变量校验**：
   - 列表页初始态（`OCI 仓库`、`密钥引用`、`通知路由`、`GitLab 项目中心`、`产品发布单`、`用户管理`）**不同时渲染打开的编辑表单/Drawer**；
   - 点击「新增 / 编辑 / 查看」后确实打开 `Drawer` / `Modal` 或进入带 `Breadcrumb` 的二级详情视图，且关闭/返回后干净回到列表态；
   - **完整交互流**：内置账户登录 → 访问受保护列表 → 新建/编辑对象（Drawer）→ 进入发布单二级详情并返回 → 个人改密弹窗打开校验。
4. **视觉截图留证**：输出全站桌面/手机截图到 `studio/.tmp/ui-audit/`，供人工与 Agent 在真实浏览器中复核。
