# P0 双端安装包交付闭环规范（AI 详细版）

> 对应精简版：[p0-dual-target-packaging-delivery.human.md](./p0-dual-target-packaging-delivery.human.md)
> 适用模块：`conductor/`、`runner/`、`lsapctl/`、`studio/`、`docs/product-manifest.schema.json`

## 1. 数据模型与 Schema 契约

### 1.1 `TargetConfig` 扩展（`conductor/internal/domain/types.go` & `docs/product-manifest.schema.json`）

```go
type TargetConfig struct {
	InstallDir        string                   `json:"installDir"`
	PackageName       string                   `json:"packageName"`
	Templates         map[string]string        `json:"templates"`
	Config            map[string]any           `json:"config"`
	PreservePaths     []string                 `json:"preservePaths,omitempty"`
	InstallerMetadata *WindowsInstallerMetadata `json:"installerMetadata,omitempty"`
}

type WindowsInstallerMetadata struct {
	AppName      string `json:"appName,omitempty"`
	AppID        string `json:"appId,omitempty"`
	Publisher    string `json:"publisher,omitempty"`
	PublisherURL string `json:"publisherUrl,omitempty"`
	SupportURL   string `json:"supportUrl,omitempty"`
	Description  string `json:"description,omitempty"`
	Copyright    string `json:"copyright,omitempty"`
	IconPath     string `json:"iconPath,omitempty"`
	IconUploadID string `json:"iconUploadId,omitempty"`
	LicenseFile  string `json:"licenseFile,omitempty"`
	Language     string `json:"language,omitempty"`
}
```

### 1.2 `BuildLock` 扩展（不可变锁定）

```go
type LockedLinuxRuntime struct {
	PreservePaths []string `json:"preservePaths,omitempty"`
}

type LockedWindowsInstaller struct {
	Engine     string                    `json:"engine"` // "inno" | "nsis"
	Metadata   *WindowsInstallerMetadata `json:"metadata,omitempty"`
	IconURI    string                    `json:"iconUri,omitempty"`
	IconSHA256 string                    `json:"iconSha256,omitempty"`
}
```

在 `BuildLock` 中新增可选字段（`omitempty`，不影响既有历史 BuildLock 哈希）：
- `LinuxRuntime *LockedLinuxRuntime` (`json:"linuxRuntime,omitempty"`)：仅当 `target == "linux"` 且产品显式配置了 `preservePaths` 时写入；未配置时留空，`lsapctl` 按默认 `["data", "logs"]` 处理，确保历史产品锁哈希零破坏。
- `WindowsInstaller *LockedWindowsInstaller` (`json:"windowsInstaller,omitempty"`)：仅当 `target == "windows"` 时写入（当 `engine == "inno"` 且 `metadata == nil` 时保持向后兼容，仅在非默认引擎或存在元数据时写入，或按需由 Runner 兼容缺省值；若显式配置 `nsis` 或任意 `installerMetadata` 字段则必须写入并参与 `canonicalBuildLockHash`）。

## 2. 字段校验与安全边界（`conductor/internal/manifest/validator.go`）

1. **`targetConfig.linux.preservePaths`**：
   - 若配置于非 `linux` 目标不阻断或仅在 `linux` 生效；每个条目经 `strings.TrimSpace` 后禁止为空、禁止包含 `\`、禁止绝对路径（`/` 开头或盘符）、禁止 `..` 或 `.` 段、禁止重复（大小写不敏感去重校验）、禁止保留系统路径（`rendered`、`build-lock.json`、`lsapctl`）。
2. **`targetConfig.windows.config.installer`**：
   - 允许省略（默认 `"inno"`），若非空则只允许 `"inno"` 或 `"nsis"`（大小写不敏感归一化为小写），其他值返回 `MANIFEST_SCHEMA_INVALID`。
3. **`targetConfig.windows.installerMetadata`**：
   - 仅允许出现在 `windows` 目标配置中（其他目标出现直接拒绝）；
   - `appName` / `appId` / `publisher` / `description` / `copyright` / `language`：禁止包含 CR/LF 控制字符（防止向 `.iss` / `.nsi` 注入新指令行）；长度上限 256 字符；
   - `publisherUrl` / `supportUrl`：若非空，必须为 `http://` 或 `https://` 合法 URL 且不含换行/引号；
   - `iconPath`：若非空，必须通过安全相对路径校验（无 `..`、无绝对路径、无控制字符）且后缀为 `.ico`（大小写不敏感）；
   - `iconUploadId`：若非空，必须匹配 `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`；创建构建/干跑解析时必须核实对应上传记录存在、文件名后缀为 `.ico`（或跳过扩展名检查仅当校验魔数，但服务端要求上传文件名以 `.ico` 结尾且字节 <= 4 MiB），并把 `URI` 与 `SHA256` 锁定写入 `BuildLock.WindowsInstaller`；
   - `licenseFile`：若非空，必须通过安全相对路径校验（无 `..`、无绝对路径、无控制字符）。
4. **Runner 图标下载授权（`conductor/internal/api/server.go` `downloadRunnerInput`）**：
   - `GET /api/runner/tasks/{id}/inputs/{uploadId}/download` 除检查 `build.BuildLock.Components` 外，若 `build.BuildLock.WindowsInstaller != nil && build.BuildLock.WindowsInstaller.Metadata != nil && build.BuildLock.WindowsInstaller.Metadata.IconUploadID == uploadID && build.BuildLock.WindowsInstaller.IconSHA256 != ""`，允许下载并严格校验 `upload.URI == IconURI && strings.EqualFold(upload.SHA256, IconSHA256)`。

## 3. Linux 离线安装与目录保护规范

### 3.1 `rendered/lsapctl-runtime.json` 扩展（`runner/dagger/linux-package.ts` & `runner/package-runner.ts`）

- 保持 `schemaVersion: "lsapctl.runtime/v1"` 向后兼容。
- `components` 数组补充每个组件的实际包内相对路径 `file`（未解压的单文件组件为相对路径如 `components/app-img.tar`，已解压组件为 `""` 且携带 `extracted: true`、`extractedDir`），以及 `type`、`extract`、`sha256`。
- 新增可选顶层字段 `preservePaths: string[]`（来自 `buildLock.linuxRuntime.preservePaths`，未配置时省略，由 `lsapctl` 回退默认 `["data", "logs"]`）。

### 3.2 `lsapctl` 行为契约（`lsapctl/main.go`）

1. **新增 CLI 参数**：
   - `--skip-docker-load`（`bool`，默认 `false`）：跳过 `install` 阶段的离线 Docker 镜像导入；
   - `--backup-data`（`bool`，默认 `false`）：在 `install` 前的自动备份中包含 `preservePaths` 目录（默认跳过，避免大数据库/日志打爆磁盘）。
2. **`preservePaths` 解析与安全过滤**：
   - 若 `manifest.PreservePaths` 非空则使用之，否则默认 `["data", "logs"]`；
   - 归一化为干净的相对路径并拒绝绝对路径或 `..` 逃逸。
3. **`backupInstall` 备份行为**：
   - 默认（`!opts.BackupData`）跳过匹配 `preservePaths` 前缀的目录与文件；
   - 传入 `--backup-data` 时执行全量备份；
   - `--no-backup` 仍保持完全跳过备份。
4. **`syncInstallDir` 保护覆盖行为**：
   - 当 `target`（`manifest.InstallDir`）中已存在某个受保护路径（文件或目录，且非空或已存在路径节点）时，遍历 `source` 复制时跳过该受保护路径（及其子项），保留目标机现有运行数据，并输出清晰提示日志；
   - 若目标机首次安装（受保护路径尚不存在），允许从安装包初始化创建对应目录/初始文件。
5. **离线镜像导入（`loadOfflineDockerImages`）**：
   - 在 `syncInstallDir` 之后、systemd 安装前/后（需在 `install` 内完成），若 `!opts.SkipDockerLoad`：
     - 筛选 `manifest.Components` 中 `Type == "docker-image"` 且 `!Extract` 且 `File != ""` 的条目（按声明顺序）；
     - 将 `File` 解析为 `baseDir`（同步后的 `installDir`）下的安全相对路径（禁止 `..` 逃逸），校验文件存在；
     - 调用 `docker load -i <absPath>`（在 `--dry-run` 下仅打印 `+ docker load -i <absPath>` 不执行；在真实模式下依赖 `docker` 可执行文件，导入失败立即报错退出，避免静默跳过导致后续 `start` 失败）；
     - 在 `runDoctor` 中若存在待导入的离线 Docker 镜像且 `!opts.SkipDockerLoad`，检查 `docker` 命令可用性。

## 4. Windows 双引擎（Inno Setup / NSIS）与元数据规范

### 4.1 引擎选择与图标解析（`runner/windows-installer.ts`）

- **引擎判定**：优先 `buildLock.windowsInstaller.engine` → 其次 `finalConfig.installer` → 默认 `"inno"`；仅接受 `"inno"` / `"nsis"`。
- **元数据合并默认值**：
  - `appName`: `metadata.appName || productName || productId`
  - `appId`: `metadata.appId || productId`
  - `version`: `build.version`（同时派生四段数字版本 `viVersion` 如 `1.2.3.0` 供 `VersionInfoVersion` / `VIProductVersion` 使用）
  - `installDir`: `finalConfig.installDir || "C:\\Program Files\\<appName>"`
  - `publisher`: `metadata.publisher || ""`
  - `description` / `copyright` / `publisherUrl` / `supportUrl` / `licenseFile` / `language`
- **图标准备**：
  - 优先 `iconUploadId`：Runner 从 `/api/runner/tasks/{build.id}/inputs/{iconUploadId}/download` 下载至 `context/rendered/installer-icon.ico`，强制校验 SHA-256 与锁定值一致，并校验 `.ico` 文件头魔数（`00 00 01 00`）与大小上限（4 MiB）；
  - 其次 `iconPath`：校验为安全相对路径、位于 `context/` 内且存在、校验 `.ico` 文件头魔数；
  - 均未配置则不使用自定义图标。
- **转义与注入防护**：所有元数据值写入 `.iss` / `.nsi` 前强制剔除/拒绝 CR/LF 并按目标脚本语法转义双引号（Inno `""`，NSIS `$\"`）与特殊符号（NSIS `$` → `$$`）。

### 4.2 需自动打包的文件集合（`collectWindowsInstallEntries`）

基于 `workspace/context` 实际落盘内容 + `buildLock.components` + `buildLock.configFiles`：
1. `components/` 下全部落盘文件（默认组件）；
2. `rendered/` 下全部元数据与渲染清单；
3. 每个位于 `components/` 之外的组件落盘路径（自定义 `targetPath` 单文件或 `extractedDir` 整个目录递归）；
4. 全部 `buildLock.configFiles`（跳过纯构建脚本 `setup.iss`、`setup.nsi` 本身，避免把构建源码脚本冗余装到客户机根目录）；
5. `build-lock.json`、`build-info.json`、`final-config.json`（若存在）；
6. 当 `build.kind === "release_repackage"` 时，`release-docs/*` 安装至 `{app}\docs`（Inno）或 `$INSTDIR\docs`（NSIS），并将 `RELEASE_NOTES.txt` 关联为安装前说明（Inno `InfoBeforeFile`）。

### 4.3 Inno Setup 引擎（`engine === "inno"`）

- **脚本来源优先级**：`context/setup.iss`（可来自在线配置文件四层覆盖或磁盘 `templates["setup.iss"]`） > 自动生成默认脚本。
- **自动生成默认脚本**：包含 `[Setup]`（`AppId`、`AppName`、`AppVersion`、`DefaultDirName`、`AppPublisher`、`AppPublisherURL`、`AppSupportURL`、`VersionInfoVersion`、`VersionInfoDescription`、`VersionInfoCopyright`、`VersionInfoCompany`、`SetupIconFile`、`LicenseFile`、`PrivilegesRequired=admin`、`ArchitecturesAllowed=x64compatible`、`ArchitecturesInstallIn64BitMode=x64compatible`、`Compression=lzma2`、`SolidCompression=yes`、`DisableProgramGroupPage=yes`）与完整 `[Files]`。
- **自定义脚本增强**：
  - 覆盖受控 `OutputDir`、`OutputBaseFilename`（及重封包 `InfoBeforeFile`）；
  - 若自定义脚本未显式声明 `SetupIconFile` 且产品配置了图标，自动补入 `[Setup]`；
  - 自动把自定义脚本 `[Files]` 中尚未覆盖的 `configFiles` 与自定义 `targetPath`/解压目录追加到 `[Files]` 段，确保不漏装且不重复报错。
- **编译命令**：`process.env.INNO_SETUP_COMPILER || "ISCC.exe"`（Windows 下若 PATH 未含 `ISCC.exe`，自动探测 `C:\Program Files (x86)\Inno Setup 6\ISCC.exe` 与 `C:\Program Files\Inno Setup 7\ISCC.exe` 等标准路径），编译后执行 `verifyWindowsExecutable(output)` 验证 PE `MZ` 魔数。

### 4.4 NSIS 引擎（`engine === "nsis"`）

- **脚本来源优先级**：`context/setup.nsi`（可来自在线配置文件四层覆盖或磁盘 `templates["setup.nsi"]`） > 自动生成默认脚本。
- **自动生成默认脚本**：
  - `Unicode True`、`Name`、`OutFile`、`InstallDir`、`RequestExecutionLevel admin`、`SetCompressor /SOLID lzma`；
  - 元数据：`VIProductVersion`、`VIAddVersionKey "ProductName" / "CompanyName" / "FileDescription" / "LegalCopyright" / "FileVersion" / "ProductVersion"`；
  - 图标：`Icon "<absIcon>"`、`UninstallIcon "<absIcon>"`（若有）；
  - 页面：`Page license`（若有 `licenseFile`）、`Page directory`、`Page instfiles`、`UninstPage uninstConfirm`、`UninstPage instfiles`（纯原生指令，零第三方 NSIS 插件依赖，兼容静默安装 `/S /D=...`）；
  - `Section "Install"`：按目录分组 `SetOutPath "$INSTDIR\..."` + `File /r ...` 写入全部受控文件清单，并写出 `uninstall.exe` 与 Add/Remove Programs 注册表项（`DisplayName`、`DisplayVersion`、`Publisher`、`URLInfoAbout`、`UninstallString`）；
  - `Section "Uninstall"`：清理安装文件与注册表项。
- **自定义脚本增强**：覆盖受控 `OutFile`（通过 `-XOutFile ...` 或脚本预处理注入确保产物精确输出到 `workspace/output/<name>`），并把受控文件片段写入 `context/rendered/vela-files.nsh` 供自定义脚本 `!include` 或在无显式 `!include` 且脚本缺少额外文件时自动补齐独立 `Section "-VelaManagedFiles"`。
- **编译命令**：`process.env.NSIS_COMPILER || "makensis.exe"`（Windows 下自动探测 `C:\Program Files (x86)\NSIS\makensis.exe` 与 `C:\Program Files\NSIS\makensis.exe`），编译后执行 `verifyWindowsExecutable(output)`。

## 5. Studio 交互契约（`studio/src/components/ManifestTargetAndDefaultsEditor.tsx`）

1. **Linux 卡片**：新增「受保护目录（安装不覆盖、默认跳过备份）」配置区（可增删路径标签，留空时展示默认提示 `data`、`logs`）。
2. **Windows 卡片**：
   - 「安装器类型」改为 `<Select>`：`Inno Setup（inno）` / `NSIS（nsis）`；
   - 新增「安装包元数据与图标」折叠面板：应用名称、App ID、发布者、官网地址、版权声明、描述、图标上传按钮（复用 `POST /api/uploads` 限制 `.ico` 写入 `iconUploadId` 并展示已绑定 ID/清空按钮）及可选 `iconPath` 输入框；
   - 提示用户如需深度定制安装脚本，可直接在「配置文件」页签新增 `setup.iss` 或 `setup.nsi`。
3. 保持 Ant Design 5 单组件库与 `--vela-*` 令牌风格，不新增依赖。

## 6. 拆分步骤与强验收矩阵

| 步骤 | 范围 | 验证命令 / 验收项 |
|---|---|---|
| Step 1 | 需求双文档 + JSON Schema | 文档审阅 + Schema 字段一致性 |
| Step 2 | Conductor 域模型、校验、BuildLock、图标授权下载 | `go vet ./...`、`go test -race ./internal/manifest ./internal/api ./internal/store` |
| Step 3 | `lsapctl` 离线导入与目录保护 + Runner `linux-package.ts` + `windows-installer.ts` | `cd lsapctl && go vet ./... && go test -race ./...`；`cd runner && bun run check && bun test` |
| Step 4 | Studio 目标平台与元数据编辑 UI | `cd studio && npm run typecheck && npm test -- --run` |
| Step 5 | 全仓累计门禁 + 本机真实 Inno Setup 7 真编译与静默安装 | `python scripts/verify_cli.py check --suite e2e --json` + 真实 `ISCC.exe` 编出 `.exe` 并 `/VERYSILENT` 安装核对 |
| Step 6 | `ubuntu-a` 部署 + 重建 `vela-linux-runner:collab` + Linux 真构建与容器内 `lsapctl` 实测 | 真实 Nomad 构建 + `lsapctl install` 实测 `docker load` 与 `data/` 保护及跳过备份 |

## 隔离验收修正

Linux 正式封包使用 Runner 预置的 lsapctl（默认 /opt/vela/bin/lsapctl，可通过 Runner 环境 LSAPCTL_BINARY_PATH 指定），不得重新编译或丢失。封包后检查根目录安装程序为唯一可执行普通文件、内容与封包前预置文件摘要一致。缺失或篡改时禁止回报验证成功。
