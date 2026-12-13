# Step 1 · P0 阻塞项止血与安全加固 — 详细技术与验收规范（AI 详细版）

> **对应精简版**：[step1-p0-blockers-hardening.human.md](./step1-p0-blockers-hardening.human.md)
> **适用模块**：`conductor/`、`lsapctl/`、`studio/`、`docs/`
> **基线提交**：`a0d7251`（先改文档再改代码；严禁触碰无关模块、严禁新增依赖、严禁修改历史已发布字节/BuildLock）

---

## 0. 工作区基线约束（Sub-step 1A 前置）

1. `.env.example`、`docs/api.md`、`docs/openapi.yaml` 仅存在全文件 CRLF 差异，须通过 `git checkout -- .env.example docs/api.md docs/openapi.yaml` 恢复为仓库 LF 干净态。
2. 未跟踪文件 `docs/ci-trust-chain-and-super-agent.md` **严禁删除、修改或加入 Git 暂存区**。

---

## 1. P0-1 · `BuildExecutionGraph.tsx` 消除原生 `<button>`（Sub-step 1A）

### 1.1 位置与根因
- 文件：`studio/src/components/BuildExecutionGraph.tsx:99`
- 根因：使用原生 `<button type="button" className="vela-graph-step" aria-busy={tone === "running"}>` 触发 `Popover`，违反 `scripts/ui_quality_gate.py` 规则 `ui.no-raw-html-controls`。

### 1.2 变更规范
- 替换为 Ant Design `Button`（`type="text"`，保留 `htmlType="button"`、`className="vela-graph-step"`、`aria-busy={tone === "running"}`）。
- 同步核对 `studio/src/components/execution-graph.css`，确保 Ant Design `Button` 的默认 `height`/`padding`/`display`/`background`/`border` 不破坏卡片尺寸、换行对齐、悬浮态与聚焦可见框，且**不引入**硬编码颜色字面量、非语义字体大小或超额边框。
- 禁止修改 `scripts/ui_quality_gate.py` 来放宽校验。

### 1.3 验收项
1. `python scripts/ui_quality_gate.py check` 10/10 `[OK]`。
2. `python scripts/verify_cli.py check --suite static --only-suite --json` 9/9 全绿。
3. Studio `BuildExecutionGraph` 单元测试（含节点点击展开、空态、错误态、运行态）通过。

---

## 2. P0-2 · `PostgresStore.seedProducts` 停止覆盖已修改产品（Sub-step 1B）

### 2.1 位置与根因
- 文件：`conductor/internal/store/postgres_store.go:414-452`
- 根因：启动播种执行 `on conflict (id) do update set manifest = excluded.manifest, updated_at = now()`，覆盖数据库经 `WriteProductManifest` 保存的修改。

### 2.2 变更规范
- 将 `seedProducts` SQL 改为：
  ```sql
  insert into products (id, manifest, updated_at)
  values ($1, $2::jsonb, now())
  on conflict (id) do nothing
  ```
- 若磁盘中存在尚不在数据库中的新种子产品，仍正常插入；若数据库中已存在该 `id`（含被 Studio/API 修改过的 Manifest），保持数据库现状不变。
- `WriteProductManifest` 与 `CreateProduct` 保持现有行为与修订记录不变。

### 2.3 验收项
1. 空库初始化：`seedProducts` 仍正常导入 `products/*/product.json`，且跳过不含 `product.json` 的目录（兼容既有克隆模板目录修复）。
2. 重启保留：修改已播种产品的 Manifest 后重新初始化 `PostgresStore`（调用 `NewPostgresStore` / `seedProducts`），读取结果仍为修改后的 Manifest，不被磁盘旧文件回滚。
3. 在 `ubuntu-a` 隔离 PG18 上实测上述重启用例通过。

---

## 3. P0-3 · Overlay 路径穿越防护（Sub-step 1B）

### 3.1 位置与根因
- 文件：`conductor/internal/api/server.go:752-798`、`conductor/internal/store/overlays.go:34-117`
- 根因：`productID` 未做合法性校验即拼入 `filepath.Join(productsDir, productID, kind, name+".json")`。

### 3.2 字段校验与文件系统边界
1. 新增 `validateOverlayProductID(productID string) error`（与 `product.ID` 规则及 `validTemplatePath` 对齐）：
   - 去空白后禁止为空；
   - 必须匹配 `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` 且禁止包含 `..`、`/`、`\`、`:` 或控制字符（单段目录名，禁止 `.` 和 `..`）。
   - 违例返回 `apperr.Validation("VALIDATION_INVALID_REQUEST", ...)`（HTTP 400），带 `field: "id"`。
2. `listOverlayFiles`、`readOverlayFile`、`writeOverlayFile` 均在入口先校验 `validateOverlayProductID(productID)`、`validateOverlayKind(kind)`、`validateOverlayName(name)`。
3. 文件系统访问改用 `os.OpenRoot(productsDir)`（Go 1.24+ 标准库，仓内 `product_templates.go:66` 已使用）：
   - `listOverlayFiles` 通过 `productsRoot.Open(filepath.Join(productID, kind))` 或 `productsRoot.OpenRoot(productID)` 读取目录；目录不存在返回空切片 `[]OverlayRecord{}`。
   - `readOverlayFile` 先在 `productsRoot` 下打开 `<productID>/<kind>/<name>.json`；兼容共享目录回退 `<parent>/<kind>/<name>.json` 时，仅使用校验后的 `kind` 与 `name`（不拼接 `productID`）并通过 `os.OpenRoot(filepath.Dir(productsDir))` 读取。
   - `writeOverlayFile` 校验 `productID`/`kind`/`name` 后，通过 `productsRoot.MkdirAll`（或 `Mkdir` 逐级创建 `productID` 与 `kind`）并在受限 root 内写入 `<name>.json`（保持 JSON 缩进格式与 `0644` 权限）。
4. API 层 `listProductOverlays`、`getProductOverlay`、`updateProductOverlay` 对返回错误统一经 `writeError` 映射为 400（不泄露宿主机路径）。

### 3.3 验收项
1. 正常流程：合法 `productID`（如 `lsap`、`my-prod_1.0`）列表、读取、写入 `profiles`/`customers` 正常，共享目录回退正常。
2. 异常边界：`productID` 为 `..`、`../etc`、`a/b`、`%2e%2e`（URL 编码穿越）、`a\b`、空值均返回 400 `VALIDATION_INVALID_REQUEST`，且在目标外部目录不发生读写或目录创建。
3. 既有 Overlay 与 Manifest resolver 单元测试全部通过。

---

## 4. P0-4 · `lsapctl restore` 保护运行期数据目录（Sub-step 1B）

### 4.1 位置与根因
- 文件：`lsapctl/restore.go:443-458`、`lsapctl/main.go:801-819`
- 根因：`backupInstall` 默认跳过 `preservePaths`（默认 `["data", "logs"]`），而 `executeRestore` 无条件清空 `installAbs` 全部条目，导致回滚误删运行期数据。

### 4.2 状态流转与精确规则
1. 计算生效受保护路径集合 `preserved`：
   - 合并 `currentManifest`（若目标目录存在有效 `rendered/lsapctl-runtime.json`）与 `restoredManifest` 的 `effectivePreservePaths(...)`（并去重规范化，避免新旧版本配置差异漏保）；若两者均未显式声明，按 `effectivePreservePaths` 默认 `["data", "logs"]`。
2. 判定某个受保护路径 `p` 是否需要保留目标目录现存内容：
   - 检查待恢复备份目录 `sourceAbs` 中是否存在 `filepath.Join(sourceAbs, filepath.FromSlash(p))`：
     - **备份中不存在 `p`**（例如未加 `--backup-data` 生成的默认备份）：目标目录中的 `p` 必须**保留不被删除**，也不被跳过之外的拷贝覆盖。
     - **备份中存在 `p`**（例如显式加 `--backup-data` 或 `pre-restore` 安全备份）：允许清理目标目录中的 `p` 并由备份内容覆盖恢复。
3. 目标目录清理（支持多级受保护路径，如 `var/data`）：
   - 不得简单按顶层 `os.ReadDir(installAbs)` 直接 `os.RemoveAll` 整个父目录（若 `preservePaths` 包含 `var/data`，直接删 `var` 会误删 `var/data`！）。
   - 须递归遍历 `installAbs`：
     - 若某相对路径命中「待保留路径」集合或其子路径：跳过不删；
     - 若某目录是任一「待保留路径」的祖先目录（如 `var` 是 `var/data` 的祖先）：仅深入清理其非保护子项，不删除该祖先目录自身；
     - 其他普通文件与非保护目录正常删除。
4. 拷贝备份到目标目录：
   - 使用 `copyDirFiltered(sourceAbs, installAbs, skipFn)`，对已判定保留的 `preservePaths`（备份中本就不存在）跳过写入；对其余条目正常拷贝覆盖。
5. `pre-restore` 安全备份：
   - 保持在清理目标目录前执行；为避免大 `data/` 打满磁盘还是全量保留？**保持现有行为**：`restore` 的 `pre-restore` 备份仍执行既有 `copyDir(installAbs, safetyPath)`（若用户后续需要，再单独立项加参数，避免改变现有测试契约）。
6. `RestoreResult`（`lsapctl.restore/v1`）：
   - 保持现有 JSON 字段完全兼容；可追加可选 `preservedPaths?: []string`（`omitempty`）记录本次跳过清理、原样保留的运行期路径，便于运维审计。

### 4.3 验收项
1. 默认备份回滚：先用默认 `install` 备份（跳过 `data/`、`logs/`），写入新数据到 `installDir/data/db.sqlite` 与 `installDir/logs/app.log`，执行 `lsapctl restore --yes --json` 后：旧版应用文件与配置恢复，且 `data/db.sqlite` 与 `logs/app.log` 字节原样保留。
2. 嵌套受保护路径：`preservePaths: ["var/data"]` 时，`var/data/keep.txt` 保留，同级 `var/cache/old.txt` 被正常清理恢复。
3. 含数据备份回滚：当备份目录中包含 `data/`（模拟 `--backup-data` 或 `pre-restore` 备份）时，执行 `restore` 会按备份内的 `data/` 内容覆盖恢复。
4. `cd lsapctl && go vet ./... && go test -race ./...` 全绿。

---

## 5. P0-5 · Secret Backend 动态配置受信边界（Sub-step 1C）

### 5.1 位置与根因
- 后端：`conductor/internal/secret/manager.go`、`conductor/internal/secret/resolver.go`、`conductor/internal/api/secret_backend_settings.go`
- 前端：`studio/src/components/SecuritySettingsPage.tsx`

### 5.2 严格受信边界校验规则（方案 A）
校验集中在 `secret.Manager` 的 `validateManagedSettings(settings domain.SecretBackendSettings) error`（`TestSettings` 与 `ApplySettings` 均强制执行，保证测试与保存口径完全一致，且无法绕过）：

1. **后端类型白名单**：保持既有 `env`, `file`, `sops`, `vault`, `vault-kv2`, `nomad`, `nomad-var`, `nomad-variables`, `disabled`, `none`。
2. **`sops` 后端命令锁定（防 RCE）**：
   - 允许的 `sopsCommand` 集合仅为：`""`（归一化为启动配置 `bootstrap.SOPSCommand`，若启动为空则为 `"sops"`）、字面量 `"sops"`、或与 `strings.TrimSpace(m.bootstrap.SOPSCommand)` 完全一致的值。
   - 任何其他命令名、带路径分隔符/参数/空格的自定义二进制一律拒绝，返回 `apperr.Validation("SECRET_BACKEND_POLICY_VIOLATION", ...)`（HTTP 400）。
3. **`vault` / `nomad` 端点同源锁定（防 SSRF + 启动令牌外泄）**：
   - `vault` 后端：
     - 服务端启动配置必须已配置 `bootstrap.VaultAddr`（若未配置，拒绝通过 API 启用/指向任意 Vault 地址，提示须在启动环境变量配置 `VAULT_ADDR`）。
     - 若请求传入 `vaultAddr` 为空，自动回填为 `bootstrap.VaultAddr`；若非空，须解析为合法 `http`/`https` URL（禁止含 userinfo、禁止空白/控制字符），且其规范化 origin（`scheme + host + effectivePort`）**必须与 `bootstrap.VaultAddr` 完全一致**，否则拒绝（HTTP 400 `SECRET_BACKEND_POLICY_VIOLATION`）。
     - 允许动态修改的元数据：`vaultNamespace`、`vaultKVMount`、`vaultSecretField`（禁止 `..` 与控制字符）。
   - `nomad` 后端：
     - 同理锁定 `nomadAddr` 必须与 `bootstrap.NomadAddr` 同源（`scheme + host + effectivePort` 一致；为空时回填 `bootstrap.NomadAddr`；若 `bootstrap.NomadAddr` 为空则拒绝）。
     - 允许动态修改的元数据：`nomadNamespace`、`nomadRegion`、`nomadVariablePathPrefix`、`nomadVariableItemKey`。
4. **`file` / `sops` 文件路径锁定（防任意文件读取）**：
   - `secretFile`（`file` 后端）与 `sopsFile`（`sops` 后端）：
     - 规范化 `filepath.Clean` 后，禁止包含空字节或控制字符；
     - 允许范围：
       1. 若启动配置设置了对应的 `bootstrap.SecretFile` / `bootstrap.SOPSFile`，允许精确等于该路径，或位于该启动文件所在父目录（`filepath.Dir(bootstrapFile)`）下的普通文件（经 `filepath.Rel` 校验不逃逸 `..`，且解析符号链接 `filepath.EvalSymlinks` 后仍在该目录内）；
       2. 若环境变量设置了显式允许根目录 `SECRET_ALLOWED_FILE_DIR`（新增可选只读 bootstrap 配置，多目录可用路径列表分隔或单目录），允许位于该允许目录内的文件；
       3. 若启动既未配置对应文件路径也未配置 `SECRET_ALLOWED_FILE_DIR`，拒绝通过 API 指定任意宿主机路径（HTTP 400 `SECRET_BACKEND_POLICY_VIOLATION`）。
5. **外部探测与读取 HTTP 超时 + 响应体限制**：
   - `secret.Resolver` 默认 `httpClient` 改为 `&http.Client{Timeout: 10 * time.Second}`（不再使用无超时的 `http.DefaultClient`），禁用自动跟随跨源重定向（`CheckRedirect` 拒绝重定向或只允许同源，防止通过 302 转发 `X-Vault-Token`/`X-Nomad-Token`！）。
   - `lookupVault` 与 `lookupNomadVariable` 使用 `io.LimitReader(response.Body, 2<<20)` 防止恶意大响应体 OOM。
6. **API 层错误码映射与 Body 限流**：
   - `decodeSecretBackendSettings` 增加 `http.MaxBytesReader(w, r.Body, 1<<16)`（64 KiB）；
   - `TestSettings` / `ApplySettings` 返回 `apperr.Validation`（如 `SECRET_BACKEND_POLICY_VIOLATION`）时，API 层映射为 **HTTP 400**（而非笼统的 502），让调用方清晰区分“策略拒绝”与“连通失败”。
7. **Studio UI 对齐（`SecuritySettingsPage.tsx`）**：
   - 对受启动信任根锁定的 `sopsCommand`、`vaultAddr`、`nomadAddr` 改为只读展示（`readOnly` / 锁定说明文案），明确告知管理员「命令与服务端点由 Conductor 启动环境变量托管，仅允许调整命名空间/路径/字段等安全元数据」；
   - `secretFile` / `sopsFile` 保留编辑框但附简短辅助提示（须位于启动配置允许路径内）；
   - 保持现有「测试连接」「保存并应用」按钮权限与交互不变。

### 5.3 验收项
1. 正常流程：`env` 后端切换前缀、`file` 后端在启动文件同目录切换文件、`sops` 后端使用默认 `sops` 命令测试/保存、`vault`/`nomad` 在同源地址下调整 namespace/mount/prefix/field 全部成功。
2. 异常边界（全部返回 HTTP 400 `SECRET_BACKEND_POLICY_VIOLATION`）：
   - `sopsCommand` 传入 `/bin/sh`、`cmd.exe`、`python`、`sops --foo` 被拒绝且不触发 `runSOPSDecrypt`；
   - `vaultAddr` / `nomadAddr` 改为不同 host 或不同端口（如 `http://127.0.0.1:9999`）被拒绝，测试 mock server 收不到任何请求（验证 `X-Vault-Token` / `X-Nomad-Token` 零外泄）；
   - Vault/Nomad 返回 302 重定向到外部主机时，`httpClient` 拒绝跟随重定向，令牌零外泄；
   - `secretFile` / `sopsFile` 传入 `/etc/passwd` 或 `../outside.json` 被拒绝。
3. 老功能回归：`conductor/internal/secret`、`conductor/internal/api` 既有安全设置与密钥引用单测及 Studio `SecuritySettingsPage` 单测全部通过。

---

## 6. P0-6 · 改密 401 误踢出修复 + `mustChangePassword` 硬强制闭环（Sub-step 1C）

### 6.1 位置与根因
- 前端：`studio/src/lib/api.ts:558`、`studio/src/App.tsx:1896-1960`
- 后端：`conductor/internal/api/auth.go:65-117, 328-339`、`conductor/internal/api/local_users.go:290-375`

### 6.2 后端规范（方案 A · 硬强制）
1. `authPrincipal` 结构体增加 `MustChangePassword bool`。
2. `authenticateSessionToken`（`auth.go:328-337`）：校验本地用户存在、启用、角色匹配后，将 `user.MustChangePassword` 写入返回的 `authPrincipal.MustChangePassword`。
3. `requireAuth`（`auth.go:106-117`）：
   - 当 `principal.MustChangePassword == true` 且请求路径不在豁免清单时，立即返回：
     - HTTP 状态码：`403 Forbidden`
     - 错误码：`AUTH_PASSWORD_CHANGE_REQUIRED`
     - 错误消息：`"password change is required before accessing this resource"`
   - **允许放行的豁免路径**（精确匹配）：
     - `GET /api/auth/me`
     - `POST /api/auth/change-password`
     - `POST /api/auth/logout`
     - 原本无需 `requireAuth` 的公开接口 `GET /api/health`、`GET /api/auth/config`、`POST /api/auth/login` 保持公开不受影响。
   - **非本地账号**（静态 Token、OIDC、`runner`）：`MustChangePassword` 恒为 `false`，不受影响。
4. `changeOwnPassword`（`local_users.go:316-375`）：
   - 保持现有规则：验证当前密码（错则返回 `401 AUTH_INVALID_CREDENTIALS`）、校验新密码强度、禁止与旧密码相同？*（注：保留现有 `hashLocalPassword` 校验，不擅自加未约定规则；若需要可记录）*、将 `user.MustChangePassword = false` 持久化、撤销旧会话、签发新会话令牌并返回 `{ token, expiresAt, user: { ..., mustChangePassword: false } }`（确认返回体包含 `mustChangePassword: false` 与完整 user 信息或保持向后兼容）。
5. 额外检查 `downloadBuild` / `downloadUpload` / `streamBuildLogs` / `authorizedChannelPointer`：
   - 凡经由 `withAuth`、`withAuthExact`、`requireAuth` 的路由自动获得强制改密保护；
   - 直接调用 `s.authenticate(r)` 的受保护下载端点（如 `authorizeUploadDownload`、`authorizedChannelPointer` 中 `platform`/`token` 的平台会话分支）同样检查 `principal.MustChangePassword`，为 `true` 时拒绝（`403 AUTH_PASSWORD_CHANGE_REQUIRED`）。

### 6.3 前端规范（`studio/`）
1. **修复 401 误踢出（`studio/src/lib/api.ts:558`）**：
   - `notifyAuthRequiredIfNeeded` 豁免条件修正为：
     `path.startsWith("/api/auth/login") || path.startsWith("/api/auth/oidc") || path.startsWith("/api/auth/change-password")`
   - 当用户修改密码输错当前密码收到 `401 AUTH_INVALID_CREDENTIALS` 时，不清除 `localStorage` 会话，不派发 `AUTH_REQUIRED_EVENT`，错误直接显示在改密弹窗内。
2. **新增 `PASSWORD_CHANGE_REQUIRED_EVENT` 与 `AuthState.mustChangePassword`**：
   - `AuthState`（`studio/src/lib/api.ts`）新增可选字段 `mustChangePassword?: boolean`；
   - `request()` 收到 `403` 且 `error.code === "AUTH_PASSWORD_CHANGE_REQUIRED"` 时，派发 `vela:password-change-required` 事件，触发前端弹出强制改密弹窗；
   - `studio/src/lib/i18n.ts` 新增 `AUTH_PASSWORD_CHANGE_REQUIRED` 中文提示：`"请先修改初始或重置密码后再继续操作"`。
3. **登录与启动刷新闭环（`studio/src/App.tsx`）**：
   - `submitLocalLogin`：写入 `mustChangePassword: Boolean(result.user.mustChangePassword)`；若为 `true`，**不触发普通业务 `refresh()` 报错刷屏**，而是直接打开改密弹窗（强制模式）；
   - 应用启动或恢复本地会话（`auth.authType === "local"`）时调用已有 `getCurrentAuthMe()` 校验 `mustChangePassword`（同时顺带纠正页面刷新绕过前端弹窗的情况）；若返回 `mustChangePassword === true`，同步状态并打开强制改密弹窗；
   - 强制改密弹窗模式（`forcePasswordChange === true`）：
     - `closable={false}`、`maskClosable={false}`、`keyboard={false}`；
     - 隐藏「取消」按钮，仅保留「确认修改密码」与「退出登录」两个操作；
     - 修改成功后更新 `AuthState`（新 `token` + `mustChangePassword: false`），关闭弹窗，提示成功并执行 `refresh()` 加载业务数据。
   - 用户管理页 [`UserManagementPage.tsx`](../../studio/src/components/UserManagementPage.tsx#L421) 对应复选框文案与行为同步明确为「下次登录强制修改密码」。

### 6.4 验收项
1. 正常改密：已登录本地账号在改密弹窗输入正确旧密码与新密码 → 200 返回新 token，会话保持有效，旧 token 在启用 session store 时失效。
2. 输错旧密码不踢出：在未保存草稿状态下打开改密弹窗、故意输错当前密码 → 收到 401，仅在改密弹窗内显示中文错误，**不跳转 `/login`、不清空会话、不丢失草稿**。
3. 强制改密全链路：管理员创建或重置本地账号并勾选 `mustChangePassword=true` → 该账号登录：
   - 后端直接调用 `GET /api/products` / `GET /api/builds` / `POST /api/builds` 返回 `403 AUTH_PASSWORD_CHANGE_REQUIRED`；
   - 调用 `GET /api/auth/me` 返回 `200`（`mustChangePassword: true`）；
   - 调用 `POST /api/auth/logout` 返回 `200`；
   - 前端打开不可关闭的改密弹窗，刷新浏览器仍停留在强制改密状态；
   - 完成改密后，`GET /api/products` 恢复 `200`，前端关闭弹窗并正常进入工作台。
4. 老功能回归：静态 Token（`AUTH_ADMIN_TOKEN` 等）、OIDC 会话、未勾选 `mustChangePassword` 的本地账号登录与使用完全不受影响。

---

## 7. P0-7 · 消除只读与公开通道端点的全表锁（Sub-step 1D）

### 7.1 位置与根因
- 存储：`conductor/internal/store/store.go`、`conductor/internal/store/product_releases.go`、`conductor/internal/store/release_transaction_postgres.go`、`conductor/internal/store/postgres_store.go`、`conductor/internal/store/json_store.go`
- 接口：`conductor/internal/api/channel_pointers.go`、`conductor/internal/api/secret_reference_governance.go`

### 7.2 接口与双存储实现规范（方案 A · 切开只读路径）
1. **`store.Store` 接口新增 1 个只读方法**：
   ```go
   ListChannelAccessPolicies() ([]domain.ChannelAccessPolicy, error)
   ```
   （原有 `ReadProductRelease`、`ListProductReleases`、`ReadChannelPointer`、`ListChannelPointers` 签名保持不变。）
2. **`PostgresStore` 无表锁实现**（均不使用 `LOCK TABLE`，仅单条精准 `SELECT`）：
   - `ReadProductRelease(id string)`：`SELECT payload FROM product_releases WHERE id = $1`；`sql.ErrNoRows` 映射为 `apperr.NotFound("product_release", id)`。
   - `ListProductReleases(filter domain.ProductReleaseFilter)`：按 `product_id`/`target_channel`/`release_status`/`docs_status` 构造参数化 `WHERE` 条件查询 `product_releases`（`buildId` 过滤复用 `productReleaseMatchesFilter`），结果用 `sortProductReleases` 保持完全一致排序。
   - `ReadChannelPointer(productID, target, channel string)`：`SELECT payload FROM channel_pointers WHERE product_id = $1 AND target = $2 AND channel = $3`；`sql.ErrNoRows` 映射为 `apperr.NotFound("channel_pointer", productID+"/"+target+"/"+channel)`。
   - `ListChannelPointers(productID, channel string)`：按 `product_id`/`channel` 参数化 `WHERE` 查询 `channel_pointers`，结果用 `sortChannelPointers` 保持一致排序。
   - `ListChannelAccessPolicies()`：`SELECT payload FROM system_settings WHERE key = 'release_channel_policies'`；无记录返回空切片 `[]domain.ChannelAccessPolicy{}`。
3. **`JSONStore` 无全量事务克隆实现**：
   - 在 `s.mu.Lock()` 下直接读取对应单个 JSON 文件（`productReleasesPath()`、`channelPointersPath()`、`channelPoliciesPath()`），不触发全量 8 文件快照与 JSON 深拷贝写回。
4. **API 层移除只读 `ReleaseTransaction` 调用**：
   - `api/channel_pointers.go`：
     - `listProductChannels`（`L41`）：改调用 `s.store.ListChannelAccessPolicies()` 过滤当前 `product`/`channel`。
     - `authorizedChannelPointer`（`L191`）：
       1. 校验 `channel` 枚举合法性；
       2. 若携带了 `runner` 角色身份直接拒绝 `403 AUTH_FORBIDDEN`；
       3. 调用 `s.store.ListChannelAccessPolicies()` 计算生效 `policy`（默认 `accessMode: "platform"`，先匹配 `target == ""` 再被精确 `target` 覆盖，保持原优先级不变）；
       4. **先执行访问控制**（`public` 放行；`token` 校验平台非 runner 会话或 `X-Release-Token`/Bearer + SecretRef 治理与常量时间比对；其他/`platform` 执行 `requireAuth`）；
       5. 鉴权通过后再调用 `s.store.ReadChannelPointer(product, target, channel)` 返回指针。
     - `getPublicChannelLatest`（`L268`）：改调用 `s.store.ReadProductRelease(pointer.CurrentProductReleaseID)`；若记录不存在则视为 `online == nil`（与原循环未命中语义一致），其他错误走 `releaseFailure`。
   - `api/secret_reference_governance.go`（`L182`）：改调用 `s.store.ListChannelAccessPolicies()` 收集 `AccessMode == "token"` 的 `TokenSecretRef`。
5. **保持不变的边界**：
   - 所有写路径（创建/更新/发布发布单、回滚通道指针、修改通道策略、RetentionHold、发布通知 Outbox）继续走现有 `ReleaseTransaction`，确保事务原子性、乐观锁 CAS 与既有测试零回退。

### 7.3 验收项
1. 契约一致：`JSONStore` 与 `PostgresStore` 对 `ReadProductRelease`、`ListProductReleases`（含全部 filter 组合）、`ReadChannelPointer`、`ListChannelPointers`、`ListChannelAccessPolicies` 的返回数据、排序与 404 错误码完全一致。
2. 零锁表验证：静态检查确认 `channel_pointers.go` 读端点、`secret_reference_governance.go` 及上述 5 个 Store 读方法均不调用 `ReleaseTransaction` / `LOCK TABLE`；新增单元测试使用包装/计数 store 断言调用公开 `latest`/`download` 与列表接口时 `ReleaseTransaction` 调用次数为 **0**。
3. 鉴权前置验证：`platform` / `token` 策略下，未授权请求访问不存在的通道时直接返回 `401`（不探测指针、不加锁）；`public` 策略下不存在的通道仍返回 `404`。
4. 并发与 PG 实测：本机跑 `go test -race ./...` 及全仓 `python scripts/verify_cli.py check --suite e2e --json` 全绿；在 `ubuntu-a` 隔离 PG18 库上验证并发读取公开接口与并发写构建无锁冲突。

---

## 8. 交付与门禁总清单

每个 Sub-step 交付均须附带：
1. 变更文件清单；
2. 纪律自查确认（文档先行、无无关重构、无新增依赖、未放宽校验、未动 `ci-trust-chain` 文档）；
3. 回归影响提示；
4. 实际执行命令与结果；
5. 建议验收项（3–5 条）。

Step 1 全部完成后的本机最终门禁：
- `python scripts/verify_cli.py check --suite e2e --json`（累计 `static` + `unit` + `e2e` 全绿）；
- `cd lsapctl && go vet ./... && go test -race ./...` 全绿；
- 随后按需推进 `ubuntu-a` 隔离 PG18 与部署环境 live 验收。
