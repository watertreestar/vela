# 产品自定义组件、在线配置文件覆盖与升级制品打包锁定 — 详细规格（AI-Spec）

> **精简版**：[product-components-config-files-and-packaging.human.md](product-components-config-files-and-packaging.human.md)  
> **适用基线**：`main`（`8f18395` 及之后）  
> **设计原则**：最小可验证变更、向后兼容存量 Manifest/BuildLock/磁盘模板、双存储（JSONStore / PostgresStore）契约一致、Strict TypeScript + Ant Design 5 + `--vela-*` 语义令牌。

---

## 1. 领域模型契约

### 1.1 组件落盘元数据（`conductor/internal/domain/types.go` & `studio/src/types/vela.ts`）

在 `Component` 与 `ResolvedComponent` 新增向后兼容的可选字段：

```go
type Component struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Version    string          `json:"version,omitempty"`
	Targets    []string        `json:"targets,omitempty"`
	Required   bool            `json:"required"`
	TargetPath string          `json:"targetPath,omitempty"` // 包内相对落盘路径，如 "components/db/" 或 "conf/license.lic"
	Extract    bool            `json:"extract,omitempty"`    // 是否自动解压 (.tar.gz / .tgz / .zip) 到 TargetPath
	Source     ComponentSource `json:"source"`
}

type ResolvedComponent struct {
	// 既有字段保持不变：ID, Version, Source, URI, SHA256, SourceIdentity...
	Type       string `json:"type,omitempty"`
	TargetPath string `json:"targetPath,omitempty"`
	Extract    bool   `json:"extract,omitempty"`
}
```

- **语义规则**：
  - `TargetPath == ""` 且 `Extract == false`：保持既有行为（Runner 下载至 `context/components/<id>-<filename>`，零破坏存量产品）。
  - `TargetPath != ""` 且 `Extract == false`：
    - 若 `TargetPath` 以 `/` 结尾（目录语义，如 `components/db/`），Runner 校验后复制到 `context/<TargetPath><originalFilename>`；
    - 否则（文件语义，如 `conf/license.lic`），Runner 复制到 `context/<TargetPath>`。
  - `Extract == true`：
    - 目标目录为 `TargetPath`（去除尾 `/`）；若 `TargetPath == ""`，默认解压到 `components/<component.ID>`；
    - 仅允许非 OCI 归档制品（`.tar.gz` / `.tgz` / `.zip`）；若制品为 OCI 镜像（`oci-image` / `gitlab-container-image`）且配置 `extract: true`，Manifest 校验与 Resolver 直接报错拒绝（`COMPONENT_EXTRACT_UNSUPPORTED`）。
- **Type 建议枚举**（后端允许非空安全标识符，前端提供推荐下拉）：
  - `docker-image`、`database`、`binary`、`archive`、`config`、`license`、`artifact`。

### 1.2 在线配置文件模型（`conductor/internal/domain/types.go`）

```go
const (
	ConfigFileScopeDefault  = "default"
	ConfigFileScopeProfile  = "profile"
	ConfigFileScopeCustomer = "customer"
	ConfigFileScopeBuild    = "build"
)

type ProductConfigFile struct {
	ProductID      string    `json:"productId"`
	Scope          string    `json:"scope"`                    // "default" | "profile" | "customer"
	ScopeName      string    `json:"scopeName,omitempty"`      // default 为空；profile/customer 为对应名称
	Path           string    `json:"path"`                     // 包内安全相对路径，如 "conf/app.yaml"
	Content        string    `json:"content"`                  // UTF-8 文本，<= 1 MiB
	RenderTemplate bool      `json:"renderTemplate"`           // 默认 true：执行 {{placeholder}} 渲染
	SHA256         string    `json:"sha256"`                   // Content 原文 SHA-256 (hex)
	Origin         string    `json:"origin,omitempty"`         // "managed" | "disk" (磁盘兜底只读)
	UpdatedBy      string    `json:"updatedBy,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt,omitempty"`
}

type ResolvedConfigFile struct {
	Path            string `json:"path"`
	Content         string `json:"content"`                   // 渲染后的最终文本（仍保留 secret:<name> 引用，绝不存明文密钥）
	SHA256          string `json:"sha256"`                    // 渲染后 Content 的 SHA-256 (hex)
	SourceScope     string `json:"sourceScope"`               // "disk" | "default" | "profile" | "customer" | "build"
	SourceScopeName string `json:"sourceScopeName,omitempty"`
	RenderTemplate  bool   `json:"renderTemplate"`
}
```

### 1.3 请求与 `BuildLock` 扩展

- `BuildRequest` 与 `ManifestDryRunRequest` 新增：
  - `ConfigFileOverrides map[string]string` (`json:"configFileOverrides,omitempty"`): 键为包内相对路径 `path`，值为本次构建临时覆盖的 UTF-8 文本正文；默认启用模板渲染（若该路径在上层已声明 `renderTemplate=false` 则继承，否则默认 `true`）。
- `BuildLock` 新增：
  - `ConfigFiles []ResolvedConfigFile` (`json:"configFiles,omitempty"`): 按 `Path` 字典序升序排列，保证确定性与可复现哈希稳定。
- `ManifestDryRunResult` 新增：
  - `ConfigFiles []ResolvedConfigFile` (`json:"configFiles,omitempty"`)。

---

## 2. 路径、内容与安全校验规则（Fail-Closed）

### 2.1 路径校验函数（统一用于 `Component.TargetPath` 与 `ConfigFile.Path`）

合法路径必须同时满足：
1. 去除首尾空白后非空，长度 `<= 240` 字符；
2. 禁止反斜杠 `\`、冒号 `:`、控制字符（`unicode.IsControl`）；
3. 对于非目录语义路径（`ConfigFile.Path` 以及无尾 `/` 的 `TargetPath`）：`fs.ValidPath(p)` 必须为 `true`（自然拦截空段 `//`、`.`、`..`、前导 `/`、尾随 `/`）；
4. 对于目录语义的 `TargetPath`（以 `/` 结尾）：去除尾 `/` 后 `fs.ValidPath(trimmed)` 必须为 `true`；
5. **系统保留路径黑名单（禁止配置文件或组件落盘覆盖控制面元数据）**：
   - `build-lock.json`
   - `final-config.json`
   - `build-info.json`
   - `lsapctl`
   - `lsapctl.exe`
   - `lsapctl-src` 及其子路径 `lsapctl-src/...`
   - `rendered/install-config.json`
   - `rendered/build-lock.json`
   - `rendered/workloads.json`
   - `rendered/components.json`
   - `rendered/config-files.json`
   - `rendered/release.env`
   - `rendered/lsapctl-runtime.json`
   - `rendered/linux_package_packager.py`
   - 任何以 `rendered/runner-cache-` 开头的路径
6. 违反上述任意一条返回 `400`：
   - 配置文件路径非法：`CONFIG_FILE_PATH_INVALID`
   - 组件落盘路径非法：`COMPONENT_TARGET_PATH_INVALID`

### 2.2 内容与范围校验

- `Scope` 仅允许 `"default"`、`"profile"`、`"customer"`；非法返回 `400 CONFIG_FILE_SCOPE_INVALID`。
  - `Scope == "default"` 时 `ScopeName` 必须为空字符串；
  - `Scope == "profile"` / `"customer"` 时 `ScopeName` 必须符合安全标识符 `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`。
- `Content`：
  - 必须是合法 UTF-8（`utf8.ValidString`），否则返回 `400 CONFIG_FILE_NOT_UTF8`；
  - 字节长度 `<= 1 MiB (1048576)`，超限返回 `400 CONFIG_FILE_TOO_LARGE`；
  - **高置信度私钥拦截**：若包含 `-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`（正则匹配），拒绝保存/构建并返回 `400 CONFIG_FILE_PLAINTEXT_SECRET_FORBIDDEN`，提示改用 `secret:<name>` 引用。
- `BuildRequest.ConfigFileOverrides`：
  - 最多允许 64 份单次覆盖文件；每份同样执行 2.1 与 2.2 全部校验。

### 2.3 `secret:<name>` 引用扫描与运行时注入

- Conductor 在提交 Nomad Job 前扫描密钥引用时，除 `BuildLock.Config`、`BuildLock.Workloads` 外，**同步扫描 `BuildLock.ConfigFiles[].Content` 中的 `secret:<name>` / `secret://<name>` 引用**，解析后注入 `PACKAGING_SECRET_*` 环境变量并写入 `secret.resolve` 审计事件（不记录明文值）。
- `BuildLock`、PostgreSQL、JSONStore、API 响应与发布证据归档中**永远只保留 `secret:<name>` 占位引用**，不落盘明文密钥。
- Runner 写配置文件到 `workspace/context/<path>` 前，复用 `resolveSecretRefs` 替换文本中的 `secret:<name>` 引用；若构建引用了未注入的密钥，Runner 明确报错失败（Fail-Closed）。

---

## 3. 分层覆盖、磁盘模板兼容与渲染规则

### 3.1 四层合并顺序（低优先级 → 高优先级）

对于一次构建（`productId`, `target`, `profile`, `customer`, `configFileOverrides`），按 `path` 归并：

1. **Layer 0 — 存量磁盘模板兜底（`sourceScope: "disk"`）**：
   - 遍历 `product.TargetConfig[target].Templates`（`outFile -> diskTemplateRelPath`）：
   - 若托管配置文件层中已存在 `path == outFile` 或 `path == diskTemplateRelPath` 的托管记录，则以托管记录为准（标记对应托管层级）；否则读取磁盘模板内容作为 `disk` 层兜底，输出路径为 `outFile`。
2. **Layer 1 — 产品默认托管文件（`sourceScope: "default"`）**：`scope="default", scopeName=""`。
3. **Layer 2 — 环境覆盖文件（`sourceScope: "profile"`）**：`scope="profile", scopeName=request.Profile`（仅当 `request.Profile != ""`）。
4. **Layer 3 — 客户覆盖文件（`sourceScope: "customer"`）**：`scope="customer", scopeName=request.Customer`（仅当 `request.Customer != ""`）。
5. **Layer 4 — 单次构建临时覆盖（`sourceScope: "build"`）**：`request.ConfigFileOverrides[path]`。

- **同路径整文件覆盖**：高优先级层存在同 `path` 时，完整替换低优先级层的 `Content` 与 `SourceScope`；低优先级层的其他路径全部自动继承。
- **删除语义**：删除 `profile` 或 `customer` 层的某份覆盖文件后，自动回落继承下一层（`default` 或 `disk`），不会误删产品默认文件。

### 3.2 占位符渲染规则

- 渲染变量上下文（复用现有 `finalConfig` 合并结果）：
  - `finalConfig` 全部键值（支持点路径如 `{{ports.web}}`、`{{customer.name}}`、`{{database.passwordPolicy}}`、`{{installDir}}`）
  - 顶层构建上下文：`{{version}}`、`{{profile}}`、`{{customer}}`、`{{target}}`、`{{productId}}`
- 当 `RenderTemplate == true` 时执行占位符替换（未命中键保持原样或按既有 `renderTemplate` 行为一致，确保与 `runner/package-runner.ts` 兼容）；当 `RenderTemplate == false` 时原样保留正文不做 `{{...}}` 替换。
- **渲染发生在 Conductor `ResolveBuild` 阶段**，并将渲染后的结果与 SHA-256 固化到 `BuildLock.ConfigFiles`（注意：包含 `secret:<name>` 的文本保留 `secret:<name>` 供 Runner 注入阶段替换）。
- 若 `BuildLock.ConfigFiles` 与历史 `BuildLock.Templates` 中出现相同 `outFile`，Runner 优先以 `BuildLock.ConfigFiles` 为准，避免重复写入触发 `EEXIST`。

---

## 4. 双存储持久化（`JSONStore` & `PostgresStore`）

### 4.1 Store 接口扩展（`conductor/internal/store/`）

新增接口方法（`JSONStore` 与 `PostgresStore` 均实现）：
- `ListProductConfigFiles(productID string) ([]domain.ProductConfigFile, error)`
- `GetProductConfigFile(productID, scope, scopeName, path string) (domain.ProductConfigFile, error)`
- `SaveProductConfigFile(file domain.ProductConfigFile) (domain.ProductConfigFile, error)`
- `DeleteProductConfigFile(productID, scope, scopeName, path string) error`
- `CloneProductConfigFiles(fromProductID, toProductID string) error`

### 4.2 `JSONStore` 实现
- 持久化文件：`<dataDir>/product-config-files.json`（使用原子写临时文件 + rename，受 store 互斥锁保护，不修改只读的 `productsDir`）。
- 加载时若文件不存在视为空集合（零迁移成本）。

### 4.3 `PostgresStore` 实现
- 启动迁移幂等建表：
```sql
create table if not exists product_config_files (
  product_id text not null,
  scope text not null,
  scope_name text not null default '',
  path text not null,
  content text not null,
  render_template boolean not null default true,
  sha256 text not null,
  updated_by text not null default '',
  updated_at timestamptz not null,
  primary key (product_id, scope, scope_name, path)
);
create index if not exists idx_product_config_files_product on product_config_files (product_id, scope, scope_name);
```
- 克隆产品（`POST /api/products` 携带 `cloneFromProductId`）时调用 `CloneProductConfigFiles`，完整复制源产品的全部托管配置文件（连同 `default`/`profile`/`customer` 层）。

---

## 5. HTTP API 契约与权限矩阵

| 方法与路径 | 最低角色 | 请求/响应要点 | 审计事件 |
|---|---|---|---|
| `GET /api/products/{id}/config-files` | `viewer+` | 支持查询参数 `?scope=&scopeName=`（列表模式）及 `?resolve=true&target=&profile=&customer=`（同时返回按当前层级合并后的生效视图 + 磁盘模板兜底项，标记 `origin: "managed" \| "disk"`）。 | 无 |
| `PUT /api/products/{id}/config-files` | `operator`, `admin` | Body: `{ scope, scopeName?, path, content, renderTemplate? }`。校验产品存在、路径合法、UTF-8、≤ 1 MiB、无明文私钥；返回保存后的 `ProductConfigFile`（含服务端计算的 `sha256`、`updatedAt`、`updatedBy`）。 | `product.config_file.save`（不记录正文，只记录 `productId`/`scope`/`scopeName`/`path`/`sha256`） |
| `DELETE /api/products/{id}/config-files` | `operator`, `admin` | Query: `?scope=&scopeName=&path=`。删除指定层级的托管配置文件；若不存在返回 `404 RESOURCE_NOT_FOUND`。 | `product.config_file.delete` |
| `POST /api/products/{id}/manifest/dry-run` | `viewer+` | 扩展请求接受 `configFileOverrides?: Record<string, string>`；响应新增 `configFiles: ResolvedConfigFile[]`。 | 无 |
| `PUT /api/products/{id}/manifest` | `operator`, `admin` | 扩展 Manifest 校验：校验每个组件的 `id` 唯一且合法、`targetPath` 合法、若 `extract=true` 则禁止 `oci-image`/`gitlab-container-image`、且不同组件之间 `targetPath`（文件模式）或与配置文件路径不发生冲突（冲突返回 `400 COMPONENT_TARGET_PATH_CONFLICT`）。 | 既有 `manifest.update` |
| `POST /api/builds` | `operator`, `admin`, `qa` | 扩展请求接受 `configFileOverrides?: Record<string, string>`；解析并锁定 `BuildLock.ConfigFiles` 与组件 `targetPath`/`extract`。 | 既有 `build.create` |

---

## 6. Runner 落盘、安全解压与打包契约

### 6.1 配置文件写入（`runner/package-runner.ts`）
- 在 `renderConfigs(build, workspace)` 中：
  1. 若 `build.buildLock?.configFiles?.length` 存在，逐项校验 `safeTemplatePath(item.path)` 且非保留系统路径，先执行 `resolveSecretRefs` 替换 `secret:<name>` 引用，再写入 `path.join(workspace, "context", item.path)`（自动创建父目录）；
  2. 记录每个写入文件的真实最终路径与 SHA-256 到 `context/rendered/config-files.json`；
  3. 跳过 `build.buildLock?.templates` 中已被 `configFiles` 同路径覆盖的条目，避免旧逻辑重复写报错。

### 6.2 组件制品原样放置与安全解压（`runner/package-runner.ts`）
- 在 `downloadComponents(build, workspace)` 完成原始下载与 `sha256` / `verifyOCIArchive` 校验后：
  - 若 `!imageSource && (locked?.targetPath || locked?.extract)`：
    - **原样放置（`!locked.extract`）**：
      - 校验 `targetPath` 为安全相对路径且不在保留路径黑名单内；
      - `targetPath.endsWith("/")` → 目标文件为 `context/<targetPath><sanitizedBaseName>`；
      - 否则 → 目标文件为 `context/<targetPath>`；
      - 复制（保留原始校验后的 `components/<id>-...` 或仅放置到目标路径？**明确决策**：为避免大文件如数据库二进制包双倍占用安装包体积，当声明了 `targetPath` 或 `extract` 时，**移动到目标位置 / 解压后移除临时下载压缩包**，并在 `rendered/components.json` 中记录 `file` / `targetPath` / `extracted: boolean` / `extractedDir` 与原始归档 `sha256`！）。
    - **安全解压（`locked.extract === true`）**：
      - 目标目录为 `context/<trimmedTargetPath || "components/" + component.id>`；
      - 仅支持 `.tar.gz` / `.tgz` 与 `.zip`（根据文件名或魔数识别；非受支持格式直接抛出明确错误 `unsupported archive format for extract`）；
      - **安全防线（必须有单测覆盖）**：
        - 逐条检查归档内 entry 路径：拒绝绝对路径、拒绝 `..` 段、拒绝包含 `\0` 或 Windows 盘符；
        - 拒绝符号链接/硬链接（`symlink` / `link`）指向目标目录之外（最安全策略：直接拒绝归档内任何 symlink/hardlink 或仅允许目标目录内相对软链——**本规范采用最稳妥策略：拒绝指向解压根目录外的软链与任意硬链接**）；
        - 防 Zip/Tar 炸弹：限制单组件解压总文件数 `<= 20,000`，解压总字节数 `<= 2 GiB`（可通过环境变量 `VELA_MAX_EXTRACT_BYTES` 在测试中覆盖验证）；
        - 解压后删除原临时归档文件避免双份体积，在 `rendered/components.json` 记录 `extracted: true`、`extractedDir`、`entryCount`、`sha256`（归档原摘要）。

### 6.3 打包脚本与运行时清单兼容（`runner/dagger/linux-package.ts`）
- `linux-package.ts` 打包阶段默认归档整个 `/workspace/context`（或打包清单目录），因此写入 `context/<targetPath>` 的组件与配置文件会自然进入最终 `.tar.gz`（并在 Windows 打包目录 `context/` 下可见）。
- 在 `rendered/lsapctl-runtime.json` 中增加可选只读字段 `configFiles`（路径与 SHA-256 摘要列表）和 `components`（`id`/`type`/`version`/`targetPath`/`extract`/`sha256`），保持 `schemaVersion: "lsapctl.runtime/v1"` 向后兼容，供未来 `lsapctl upgrade` 直接读取。

---

## 7. Studio UI 规格（Ant Design 5 + `--vela-*` 令牌 + B+A 表格风格）

### 7.1 产品配置 → 组件管理（升级 [ManifestComponentSources.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/components/ManifestComponentSources.tsx)）
- 卡片顶部工具栏新增「新增组件」主按钮（仅 `canWrite` 可用）。
- 组件表采用统一 B+A `TableCard` + `PrimaryCell`（组件 ID + 类型/版本副行）+ `SubtleChip`（来源类型、落盘路径/自动解压标记）+ 轻量行操作「配置 / 删除」。
- 编辑/新增 Drawer 支持全部结构化字段：
  - `组件 ID`（新增可填，编辑只读防误改；合法格式校验 + 防重名）
  - `组件类型`（下拉可选 `docker-image` / `database` / `binary` / `archive` / `config` / `license` / `artifact`，支持自定义）
  - `必需组件`（Switch）、`默认版本`（可选 Input）、`适用平台`（多选）
  - `来源类型` 与对应来源编辑器（保留全部既有 10 种来源能力）
  - `包内落盘路径（可选）`（Input，如 `components/db/` 或 `conf/license.lic`）与 `自动解压归档`（Switch，OCI 镜像来源自动禁用并提示原因）
- 删除组件前弹出 `Popconfirm`，若该组件被当前 Manifest 中某个工作负载引用，确认文案明确提示受影响的工作负载 ID。

### 7.2 产品配置 → 配置文件（新增 `studio/src/components/ProductConfigFilesPanel.tsx`）
- 在 `ProductsWorkbench` 的 Tabs 中新增「配置文件」页签（紧邻「覆盖配置」）。
- 顶部 `TableCard` 工具栏提供：
  - 层级切换：`产品默认` / `环境覆盖`（附 QA/Prod 下拉）/ `客户覆盖`（附客户名选择或输入）；
  - 动作按钮：「刷新」、「预览生效结果（Dry-Run）」、「新增配置文件」（仅 `canWrite`）。
- 表格展示（B+A 风格）：
  - 主列 `PrimaryCell`：文件路径 + 来源说明（等宽）
  - 状态列 `StatusDot`：`当前层已覆盖`（info/success）、`继承自默认/环境`（default）、`磁盘模板兜底`（warning）
  - `SHA-256`（等宽截断 + Tooltip）、`模板渲染`（`SubtleChip`：开启/原文）、`更新时间`（右对齐等宽）
  - 行操作：「在线编辑 / 覆盖」、「预览渲染」、「恢复继承（删除当前层覆盖，带 `Popconfirm`）」。
- 在线编辑 Drawer：
  - 路径输入（新增可编辑、覆盖既有文件只读）、`启用 {{变量}} 模板渲染` 开关、等宽代码文本编辑区（显示当前字节数 / `1 MiB` 上限）、可折叠「可用变量速查与安全提示（禁止明文密码，使用 `secret:<name>`）」。
  - 权限门禁：`viewer`/`qa`/`product` 只读查看正文与预览，无保存/删除按钮。

### 7.3 创建构建向导 → 单次构建临时覆盖配置文件（[App.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/App.tsx)）
- 在「运行与安装参数」步骤底部新增紧凑的「配置文件（支持本次临时覆盖）」区域（B+A `TableCard`）：
  - 根据当前选中的 `productId` / `target` / `profile` / `customer` 自动拉取生效配置文件清单；
  - 默认展示继承层级状态圆点；点击某行「临时覆盖」或点「新增临时文件」弹出在线编辑 Drawer，修改后仅保存在本次构建表单 `configFileOverrides` 中，状态变为 `本次构建覆盖` 并支持一键「撤销覆盖」；
  - 提交 `POST /api/builds` 时随请求携带 `configFileOverrides`。

### 7.4 构建详情抽屉（[App.tsx](file:///C:/Users/Administrator/gearlic/vela/studio/src/App.tsx)）
- 「组件锁定」表补充展示 `落盘路径`（`targetPath`）与 `自动解压`（`extract`）信息；
- 若 `data.lock?.configFiles?.length > 0`，新增「配置文件」只读页签（或并入锁定视图）：展示全部已锁定配置文件的 `路径`、`生效来源层级`、`SHA-256`，支持点击展开/查看渲染后的只读正文。

---

## 8. 异常边界与回归保护

1. **老产品零破坏**：没有任何托管配置文件且组件未填 `targetPath`/`extract` 的产品（含 `lsap` 及所有既有测试 fixture），构建流程、`BuildLock` 行为与所有现有测试 100% 兼容。
2. **重封包与发布不可变**：重封包（`release_repackage`）只读取源构建的 `BuildLock.Components` 与 `BuildLock.ConfigFiles`，不重新读取当前最新产品配置或在线配置文件。
3. **UI 门禁红线**：不引入任何第三方编辑器/UI 依赖（继续使用 Ant Design 5 + `--vela-*` 语义令牌 + 零裸 HTML 控件 + `directionalBorders <= 22`），新增文件全部为 `.ts`/`.tsx`/`.css`。

---

## 9. 分步交付与验收清单

| 步骤 | 范围 | 必须通过的专项验证 |
|---|---|---|
| **Step 1** | Conductor 领域模型、双存储（JSON + PG）、四层解析与渲染、密钥扫描、API 与审计 | `cd conductor && go vet ./... && go test -race ./...` + 覆盖四层优先级、磁盘兜底、单次构建覆盖、路径穿越/超限/明文私钥拦截、克隆复制、PG/JSON 一致性、角色 403 边界的单元测试 |
| **Step 2** | Runner 配置文件写入、组件 `targetPath` 原样放置、安全解压（`.tar.gz`/`.zip`）、元数据输出 | `cd runner && bun test` + 覆盖正常落盘、目录/文件两种 `targetPath`、`.tar.gz`/`.zip` 解压、TarSlip/ZipSlip/symlink 逃逸拒绝、解压体积上限拒绝、OCI `extract` 拒绝、secret 注入与缺失报错 |
| **Step 3** | Studio 组件 CRUD、在线配置文件工作台、创建构建单次覆盖、构建详情展示 | `python scripts/ui_quality_gate.py`（10/10）、`cd studio && npm run typecheck && npm test`、Playwright E2E 覆盖全链路与桌面/移动端布局无溢出 |
| **Step 4** | 累计全量门禁 + `ubuntu-a` 受控真构建验收 | `python scripts/verify_cli.py check --suite e2e --json` 全绿 + `ubuntu-a` 实测新增数据库组件、在线配置文件覆盖与真实 Linux `.tar.gz` 拆包核对落盘文件与配置正文 |
