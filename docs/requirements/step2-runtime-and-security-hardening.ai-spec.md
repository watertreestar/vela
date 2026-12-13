# Step 2 · 安全与双端运行时收口 — 详细技术与验收规范（AI 详细版）

> **对应精简版**：[step2-runtime-and-security-hardening.human.md](./step2-runtime-and-security-hardening.human.md)
> **适用模块**：`conductor/`、`lsapctl/`、`runner/`、`studio/`、`infra/windows/`、`scripts/`
> **基线提交**：`cc4543d`（先文档后代码；严禁无关重构、严禁新增依赖、严禁触碰 `docs/ci-trust-chain-and-super-agent.md`）

---

## 1. S2-1 · Nomad 调度动态化、构建密钥文件承载与 Variable 全终态清理（`conductor/`）

### 1.1 动态 Secret Backend 与 Auth 接线
1. **`conductor/internal/secret/manager.go`**：
   - 新增方法 `ResolveBuild(build domain.Build) (map[string]string, error)`：在 `m.mu.RLock()` 下用当前 `m.settings` 构造 `configForSettings(m.bootstrap, m.settings)`，创建 `Resolver` 并调用 `resolver.ResolveBuild(build)`。
   - 新增方法 `SecretEnvPrefix() string`：返回当前生效 `m.settings.EnvPrefix`（回落 `"PACKAGING_SECRET_"`）。
2. **`conductor/internal/nomad/scheduler.go`**：
   - 新增接口/可选依赖：
     ```go
     type SecretBuildResolver interface {
         ResolveBuild(build domain.Build) (map[string]string, error)
     }
     type AuthStateProvider interface {
         AuthEnabled() bool
         AuthRunnerToken() string
     }
     ```
     （或接受结构体选项 `SchedulerDeps{SecretResolver SecretBuildResolver, AuthProvider AuthStateProvider}`，通过 `NewSchedulerWithDeps(cfg, deps)` 构造，保留 `NewScheduler(cfg)` 兼容调用方。）
   - 新增方法 `NomadScheduler.authEnabled() bool`、`authRunnerToken() string`：优先读 `AuthProvider`，缺省回退 `s.cfg.AuthEnabled` / `s.cfg.AuthRunnerToken`。
   - `Scheduler` 接口新增：
     ```go
     CleanupJobVariable(jobID string) error
     ```
     `DryRunScheduler.CleanupJobVariable` 返回 `nil`；`NomadScheduler.CleanupJobVariable(jobID)` 无条件调用 `deleteJobVariable(jobID)`（即使 `authEnabled()` 当前为 `false` 也执行清理；若 Nomad 返回 404/not-found 则视为已清理返回 `nil`）。
3. **`conductor/cmd/server/main.go`**：
   - 将 `authManager` 初始化与 DB hydration 移至 `nomad.NewSchedulerWithDeps(...)` 之前；
   - 将实时 `secretManager` 与 `authManager`（通过小适配器提供 `AuthEnabled()` 和 `AuthRunnerToken()`）注入 `NomadScheduler`；
   - 启动检查与 `conductor/internal/api/auth_settings.go`（`PUT /api/settings/auth`）：当启用认证（`enabled == true`）且非 dry-run（`!cfg.DryRun`）时，校验 `AuthRunnerToken != ""`（否则返回 `400 AUTH_SETTINGS_INVALID` / 启动失败，防止派发时才报错）。

### 1.2 构建密钥经 Nomad Variable + `$NOMAD_SECRETS_DIR` 渲染（方案 A）
1. 在 `NomadScheduler.Submit` / `buildJobWithSecrets`：
   - 使用实时 `secretResolver.ResolveBuild(build)` 解析所有 `secret:` 引用（若未注入则回退 `secret.NewResolver(s.cfg)`）。
   - **严禁**再将解析出的 `PACKAGING_SECRET_*` 明文写入 `Task.Env`！
   - 将 `resolvedSecrets` 序列化为 JSON 字符串（`map[string]string`），放入任务专属 Nomad Variable `nomad/jobs/<jobID>/builder/package` 的 `Items["build_secrets_json"]`：
     - 当 `authEnabled == true`：Variable 包含 `runner_bearer`、`execution_capability`，且当 `len(resolvedSecrets) > 0` 时包含 `build_secrets_json`。
     - 当 `authEnabled == false && len(resolvedSecrets) > 0`：同样创建 Variable（仅含 `build_secrets_json`），同样挂载 `runnerWorkloadIdentities()` 与 `buildSecretsTemplate(target)`！
     - 当 `authEnabled == false && len(resolvedSecrets) == 0`：不创建 Variable。
   - 新增模板渲染 `secrets/vela-build-secrets.json`（常量 `defaultBuildSecretsFile = "vela-build-secrets.json"`）：
     - `EmbeddedTmpl`: `{{ with nomadVar "<varPath>" }}{{ .build_secrets_json }}{{ end }}`
     - `DestPath`: `secrets/vela-build-secrets.json`
     - `Envvars`: `false`、`ChangeMode`: `"noop"`、`ErrMissingKey`: `true`
     - `Perms`: Linux 设 `"0400"`，Windows 省略（沿用 Allocation ACL，与 `runnerAuthTemplates` 一致）。
   - 当 `len(resolvedSecrets) > 0` 时，在 `Task.Env` 仅写入非敏感文件名指针 `PACKAGING_BUILD_SECRETS_FILE=vela-build-secrets.json`（不写入任何密文）。

### 1.3 全终态 Variable 清理与心跳超时 Stop
1. **`NomadScheduler.Stop(jobID)`**：停止 Job 后**无条件**调用 `deleteJobVariable(jobID)`（不再判断 `if s.cfg.AuthEnabled`）。
2. **`conductor/internal/api/server.go`**：
   - `completeRunnerTask`（`L1769-1911`）：在构建落入终态（`BuildSucceeded` 或 `BuildFailed`，含 repackage/signing 完整性校验失败分支）且 `build.NomadJobID != ""` 时，best-effort 调用 `s.scheduler.CleanupJobVariable(build.NomadJobID)`。
   - `retryBuild`（`L1253-1268`）：若 `s.scheduler.Submit(...)` 成功后 `s.store.UpdateBuild(...)` 失败，立即 best-effort 调用 `s.scheduler.Stop(jobID)`（同步回收 Job 与 Variable），与 `candidate_dispatch.go:75` 对齐。
3. **`conductor/internal/lifecycle/monitor.go`**：
   - 心跳超时分支（`L92-99`）：当 `build.NomadJobID != ""` 时，先 best-effort 调用 `m.scheduler.Stop(build.NomadJobID)` 终止可能卡死的 Allocation 并回收 Variable，再标记 `BuildFailed`。
   - `JobStateFailed` / 过早 `JobStateComplete` 分支（`L108-115`）：当 `build.NomadJobID != ""` 时，best-effort 调用 `m.scheduler.CleanupJobVariable(build.NomadJobID)`。

### 1.4 验收项
1. `scheduler_test.go` 验证：`Task.Env` 绝不含构建密钥值；含 `secret:` 时 `Template` 包含 `secrets/vela-build-secrets.json`（`Envvars: false`，Linux `0400` / Windows 无 `Perms`）且 `Task.Env["PACKAGING_BUILD_SECRETS_FILE"] == "vela-build-secrets.json"`；Variable 写入 `build_secrets_json`（覆盖 `AuthEnabled=true` 和 `false` 两种情况）。
2. 动态热更新测试：启动后修改 `secretManager` 与 `authManager`，验证 `NomadScheduler.Submit` 立即使用最新配置。
3. 终态清理测试：`completeRunnerTask`（成功/失败）、`retryBuild` 更新失败、`lifecycle.Monitor` 心跳超时（验证调用 `Stop`）与 `JobStateFailed`/`JobStateComplete`（验证调用 `CleanupJobVariable`）均正确回收。

---

## 2. S2-2 · Runner 密钥文件读取、工作区清理、重定向与 YAML 转义（`runner/`）

### 2.1 从 `$NOMAD_SECRETS_DIR` 读取构建密钥（对接 S2-1 方案 A）
- 文件：`runner/package-runner.ts`
- 新增 `loadBuildSecretsFromFile(): Promise<Record<string, string>>`：
  - 文件名读取 `process.env.PACKAGING_BUILD_SECRETS_FILE || "vela-build-secrets.json"`（拒绝路径穿越 `..`/`/`/`\`，复用 `resolveRunnerTokenPath` 安全规则）；
  - 当 `$NOMAD_SECRETS_DIR` 存在且该文件存在时，读取并解析为 `Record<string, string>`（格式非法时抛明确错误，不静默忽略；文件不存在时返回 `{}`）；
- `resolveSecretRefs` / `resolveInlineSecretRefs` / `resolveBuildSecrets`：
  - 优先从已加载的 `fileSecrets[envName]` 查找，其次回退 `process.env[envName]`（保证本地直跑、单测与旧调用方 100% 兼容）；缺失时保持原错误文案 `missing secret environment <envName>` 兼容既有测试。

### 2.2 临时工作目录安全清理
- 文件：`runner/package-runner.ts`
- 新增 `removeWorkspaceSafely(dir: string): Promise<void>`：
  - 若目录不存在直接返回；
  - 递归遍历 `dir`，在非 Windows 平台对只读目录（如 `context/release-docs` `0o555`）先 `chmod(0o700)`、只读文件（`0o444`）先 `chmod(0o600)`（对符号链接用 `lstat` 不跟随 `chmod`），再 `rm(dir, { recursive: true, force: true })`。
- `runPackaging`（`L1084-1155`）：在 `prepareWorkspace` 之后用 `try { ... } finally { if (process.env.RUNNER_KEEP_WORKSPACE !== "true") { await removeWorkspaceSafely(workspace.dir); } }` 保证成功与异常分支均清理敏感明文工作区。
- 更新 `runner/package-runner.test.ts:497-505`（容忍已清理目录不抛 `ENOENT`），并新增测试验证：
  - 默认执行后 `os.tmpdir()/packaging-<id>` 不再存在（含带只读 `release-docs` 的 `release_repackage`）；
  - 设置 `RUNNER_KEEP_WORKSPACE=true` 时保留工作区。

### 2.3 `upload()` 防重定向与 `renderCompose` 安全 YAML
1. `runner/package-runner.ts` `upload()`（`L285-289`）：在 `fetch` 选项中显式增加 `redirect: "error"`，并补单测验证 `fetch` 收到 `redirect: "error"`。
2. `runner/dagger/linux-package.ts` `renderCompose`（`L201-222`）：
   - 新增安全 YAML 标量/键格式化辅助函数 `yamlQuote(value: string): string`（用 `JSON.stringify` 对含特殊字符、冒号、空格、引号、`#`、换行或空串的值安全转义；对 `workload.id` / 环境变量键统一校验或安全引用）；
   - `templateValue` 返回 `undefined` 或 `null` 时不再向 YAML 写入字面量 `undefined`（环境变量值按空字符串 `""` 或跳过未定义项，数组项过滤 `undefined`）。
   - 补单测验证含 `:`、`#`、引号、换行的配置不会破坏 `docker-compose.yml` 结构或注入新键。

---

## 3. S2-3 · Linux `lsapctl` 运行时契约修复（`lsapctl/`）

### 3.1 按选定工作负载判断权限与提权
- 文件：`lsapctl/main.go`
- 新增 `selectWorkloads(manifest RuntimeManifest, workloadID string) ([]WorkloadSpec, error)`（不直接 `os.Exit`），`filterWorkloads` 包装调用之；
- `shouldElevate(manifest RuntimeManifest, command string, opts Options) bool`：
  - 保持非 Linux 返回 `false`、`isRoot()` 返回 `false`、`opts.NoElevate` 返回 `false`；
  - `install`、`uninstall`、`restore` 需要 root（操作安装目录与 systemd 注册）；
  - `start`、`stop`、`restart`：仅当 `selectWorkloads(manifest, opts.Workload)` 成功且结果包含 `systemd` 运行时才返回 `true`（纯 Docker 工作负载或混合清单中用 `--workload <docker-id>` 选中 Docker 服务时返回 `false`）。
- `runDoctor(manifest RuntimeManifest, baseDir string, opts Options, strict bool, command string)`（或通过选项传递 `requireRoot`/`command`）：
  - `permission.root`：仅在 `strict && needsRootForCommand(manifest, command, opts)` 且 `!isRoot()` 时产生 `error`；纯 Docker 的 `start`/`stop`/`restart` 在非 root 下不报 `permission.root` 错误！
  - 运行时检查（Docker / Systemd）按 `selectedWorkloads`（而非整份清单）执行；`/etc/systemd/system` 可写检查仅在 `install`/`uninstall`/`restore` 或显式 `doctor` 时执行，`start`/`stop`/`restart` 仅检查 `systemctl`。

### 3.2 `/etc/os-release`、`loadManifest` 与 `status` 退出码
1. **`parseOSReleaseID(content string) string`**：
   - 逐行扫描，忽略空行与 `#` 注释，匹配精确前缀 `ID=`，去除值首尾成对单引号或双引号，转小写；
   - 支持集合精确匹配：`centos`、`rhel`、`rocky`、`almalinux`、`ubuntu`、`debian`（不再误匹配 `BUILD_ID=` 或 `ubuntu-core`，且正确识别带引号的 `ID="rhel"` / `ID="rocky"` / `ID="almalinux"`）。
2. **`loadManifest`（`main.go:196-225`）**：
   - 命中候选路径 `abs` 后：仅当 `filepath.Base(filepath.Dir(abs)) == "rendered"` 时返回 `baseDir = filepath.Dir(filepath.Dir(abs))`；否则返回 `baseDir = filepath.Dir(abs)`。
3. **`status` 退出码（`main.go:162-165`）**：
   - 完整调用 `printStatus(result, opts.JSON)` 后，若 `!result.OK`，退出码为 `2`（与 `doctor` 一致），且 stdout 在 `--json` 模式下仍只输出单一合法 JSON 文档。

### 3.3 验收项
- 单测覆盖：纯 Docker 非 root `runDoctor(..., strict=true, "start")` 返回 `OK=true`；混合清单 `--workload docker-svc` 不提权；`ID="rocky"` / `ID="rhel"` / `ID=ubuntu-core` 解析；`./lsapctl-runtime.json` vs `./rendered/lsapctl-runtime.json` 的 `baseDir` 计算；`status` 在 `!result.OK` 时返回退出码 `2` 且 `--json` 为单一合法 JSON。
- `ubuntu-a` 隔离 Linux 实测：`lsapctl` 非 root 运行纯 Docker 校验与 `status` 异常返回 exit 2。

---

## 4. S2-4 · Windows 安装器与准备脚本修复（`runner/`、`infra/windows/`、`scripts/`）

### 4.1 `runner/windows-installer.ts` 修复
1. **Inno `AppId` `{` 转义**：
   - 针对 `[Setup] AppId=`，若值包含 `{`（典型为 GUID `{12345678-...}`），在写入 `AppId=` 时将单个 `{` 替换为 `{{`（避免重复转义已是 `{{` 的前缀），确保 Inno Setup 7 `ISCC.exe` 正确编译 GUID `AppId`。
2. **NSIS 安全卸载（移除 `RMDir /r "$INSTDIR"`）**：
   - 默认生成的 NSIS `Section "Uninstall"` 不再输出 `RMDir /r "$INSTDIR"`！
   - 改为基于本次安装条目列表（含 `Uninstall.exe`、`docs\...` 与受控 payload 文件/目录）：
     - 对精确文件生成 `Delete "$INSTDIR\<relPath>"`；
     - 对解压目录（由 `extract: true` 创建的受控组件子目录，如 `plugins\db`）只对明确受控的子目录生成安全删除（绝不递归删除 `$INSTDIR` 根）；
     - 收集所有涉及的相对子目录按深度从深到浅生成非递归 `RMDir "$INSTDIR\<dir>"`，最后执行非递归 `RMDir "$INSTDIR"`（NSIS 非递归 `RMDir` 仅在目录为空时删除，完好保护同目录用户数据或共享父目录）。
3. **补齐 `meta.language` 输出**：
   - Inno `[Languages]`：支持 `zh-CN` / `zh_CN` / `zh` / `chinese` / `chinesesimplified` 映射到 `Name: "chinesesimplified"; MessagesFile: "compiler:Languages\ChineseSimplified.isl"`（若目标机缺该 `.isl`？本机已实测 `Inno Setup 7` 自带 `Languages\ChineseSimplified.isl`；未配置或 `en`/`en-US`/`english` 映射到 `Name: "english"; MessagesFile: "compiler:Default.isl"`）。
   - NSIS 语言：默认生成脚本在引入 `MUI2.nsh` 后按 `meta.language` 插入 `!insertmacro MUI_LANGUAGE "SimpChinese"` 或 `"English"`（自定义脚本通过 `!define VELA_LANGUAGE "..."` 暴露）。
4. **补齐 NSIS `RELEASE_NOTES.txt`（`infoBeforeFile`）**：
   - 当 `infoBeforeFile` 存在时：在默认 NSIS 脚本中将其打入安装包（或配置 `!insertmacro MUI_PAGE_LICENSE` / 自定义 README 页并在自定义脚本中注入 `!define VELA_RELEASE_NOTES_FILE "..."`），确保 `RELEASE_NOTES.txt` 在 NSIS 路径不再被丢弃。
5. **候选构建签名校验（`runner/package-runner.ts:1042-1082`）**：
   - 当 `windowsSigningRequested === true` 且实际运行了真实 `signtool sign` 命令（非 fixture 模拟脚本）时，无论是 `release_repackage` 还是 `candidate` 构建，都在签名后执行 `signtool.exe verify /pa <artifact>` 验证签名有效；保留现有 fixture golden 测试路径（仅 `release_repackage` 禁止 fixture）。

### 4.2 Windows Runner 准备脚本与 Python 3 入口
1. 修复 `infra/windows/prepare-runner.ps1`：
   - 补齐拷贝列表：`package-runner.ts`、`repackage.ts`、`archive-extract.ts`、`windows-installer.ts`、`package.json`、`bun-env.d.ts`、`tsconfig.json`、`dagger/linux-package.ts`、`fixtures/linux_package_packager.py`；
   - 更新提示文案移除过时的 `WiX` 字样（改为 `Inno Setup/NSIS`）。
2. 按 `AGENTS.md` 新增跨平台 Python 3 入口 `scripts/prepare_windows_runner_cli.py` 与单元测试 `scripts/prepare_windows_runner_cli_test.py`，实现同等文件准备与目录完整性校验（校验全部必需模块已复制到位），`prepare-runner.ps1` 保持与之一致。

### 4.3 `windows_runner_check_cli.py` & `production_readiness_cli.py`（方案 B · 移除 `wix`，支持 `nsis`）
1. `scripts/windows_runner_check_cli.py`：
   - `--packager-kind` 选项改为 `choices=["auto", "inno", "nsis", "custom"]`（彻底移除 `wix`）；
   - `detect_packager_kind` 自动识别 `iscc`/`inno` 与 `makensis`/`nsis`；
   - `resolve_executable` 除 `shutil.which` 外支持探测 Windows 常见默认安装路径（`C:\Program Files\Inno Setup 7\ISCC.exe`、`C:\Program Files (x86)\Inno Setup 6\ISCC.exe`、`C:\Program Files (x86)\NSIS\makensis.exe`、`C:\Program Files\NSIS\makensis.exe`）；
   - `toolchain_checks` 为 `nsis` 检查 `makensis` 可执行文件。
2. `scripts/production_readiness_cli.py`：
   - `--windows-packager-kind` 同步改为 `choices=["auto", "inno", "nsis", "custom"]`。
3. 同步更新 `scripts/windows_runner_check_cli_test.py` 与 `scripts/production_readiness_cli_test.py`（移除旧 `wix` 用例，新增 `nsis` 识别、默认路径探测与非法 `wix` 拒绝用例）。

---

## 5. S2-5 · Studio 全局容错、SSE 401 与动态权限提示（`studio/`，方案 B 保留助手入口）

1. **全局 `AppErrorBoundary`（`studio/src/components/AppErrorBoundary.tsx` + `studio/src/main.tsx`）**：
   - 类组件实现 `getDerivedStateFromError` / `componentDidCatch`；
   - 降级视图严格使用 Ant Design `Result` + `Button`（零原生 HTML 控件、零硬编码颜色，通过 `ui_quality_gate.py` 10/10）；提供「重试当前视图」「返回总览」「刷新页面」按钮，并折叠展示简短错误消息。
   - 在 `studio/src/main.tsx` 包裹 `<App />`。
2. **SSE 401 自动触发登出态清理（`studio/src/lib/api.ts:1291`）**：
   - `followBuildLogs` 收到 `response.status === 401` 时，调用 `notifyAuthRequiredIfNeeded(new ApiError(401, "AUTH_REQUIRED", "登录已过期，请重新登录"), path)`，再抛出 `LogAccessError`；
   - 收到 403 且响应体 `error.code === "AUTH_PASSWORD_CHANGE_REQUIRED"` 时，同样派发 `PASSWORD_CHANGE_REQUIRED_EVENT`。
3. **`GuardedButton` 动态角色提示（`studio/src/App.tsx:2612-2625`）**：
   - 根据 `permissions[permission]` 列表动态映射中文角色名（`admin`→管理员、`operator`→操作员、`qa`→测试、`product`→产品、`viewer`→只读），按清晰顺序拼接为 `"需要<角色列表>才能执行此操作"`（例如 `build.create` 显示 `"需要测试、操作员或管理员才能执行此操作"`，仅管理员显示 `"需要管理员才能执行此操作"`）。
4. **`AgentCopilotPanel` 保持原样**（不删除、不隐藏顶栏按钮，保持既有测试全绿）。

---

## 6. 验收与交付总清单

1. **本机自动化**：
   - `cd conductor && go vet ./... && go test -count=1 -race ./internal/secret ./internal/nomad ./internal/lifecycle ./internal/api`
   - `cd lsapctl && go vet ./... && go test -count=1 -race ./...`
   - `cd runner && bun run check && bun test`
   - 本机真实 `C:\Program Files\Inno Setup 7\ISCC.exe` 零手写脚本编译验证：含 GUID `AppId`（`{...}`）与 `language: "zh-CN"` 成功产出 `.exe`（并清理临时文件）。
   - `cd studio && npm run typecheck && npm test -- --run`
   - `python -X utf8 -m unittest discover -s scripts -p '*_test.py'`
   - `python scripts/verify_cli.py check --suite static --only-suite --json`（9/9 全绿）及 `python scripts/verify_cli.py check --suite e2e --json`（如实记录结果）。
2. **`ubuntu-a` 隔离实测（零影响 `vela-collab`）**：
   - 交叉编译 Linux `lsapctl` 在 `ubuntu-a` 隔离目录验证非 root Docker `doctor/start` 与 `status --json` 异常返回退出码 `2`；
   - 使用隔离临时 Nomad 作业/变量路径（或受控 Nomad API 检查）验证新版本 `NomadScheduler` 写入 `vela-build-secrets.json` Variable、模板渲染到 `$NOMAD_SECRETS_DIR` 且 `Task.Env` 零明文、以及 `CleanupJobVariable` 终态自动回收，测试结束彻底清理。
3. **提交与文档**：更新 `plans.md`，仅提交 Step 2 变更（本地 `[WIP]` 提交，不推送，不动 `docs/ci-trust-chain-and-super-agent.md`）。
