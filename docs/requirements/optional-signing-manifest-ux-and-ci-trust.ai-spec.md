# Windows 可选签名、Manifest 编辑体验与 Vela 信任检查链 — 详细规格（AI-Spec）

> 精简版见 [optional-signing-manifest-ux-and-ci-trust.human.md](optional-signing-manifest-ux-and-ci-trust.human.md)。

---

## Track 1：Nomad 与 Dagger 架构文档

- 新增 `docs/nomad-and-dagger-architecture.md`：
  - 说明 Conductor、Nomad、Bun Runner、Dagger 四层边界；
  - 精确引用当前源码：`conductor/internal/nomad/scheduler.go`、`conductor/internal/lifecycle/monitor.go`、`runner/package-runner.ts`、`runner/dagger/linux-package.ts`；
  - 对比 `USE_DAGGER_FOR_LINUX=true` 与 `false` 两条 Linux 路径；
  - 解释 Windows 走 `raw_exec` 而非 Dagger 的原因；
  - 记录 Milestone A 远程 Dagger Engine 演进路线与运维排查表。
- 更新 `docs/architecture.md`：同步前端技术栈（React + Ant Design）、候选免审批 + 双轨发布流描述，并链接至 `docs/nomad-and-dagger-architecture.md`。

---

## Track 2：Windows 代码签名构建/发布时可选

### 2.1 领域模型与 API 契约

1. **构建请求与构建记录（`conductor/internal/domain/types.go`）**：
   - `BuildRequest` 新增字段：`WindowsSigning *bool`（JSON `windowsSigning,omitempty`）。
   - `Build` 新增字段：
     - `WindowsSigningRequested bool`（JSON `windowsSigningRequested,omitempty`）
     - `WindowsSigningApplied bool`（JSON `windowsSigningApplied,omitempty`）
     - `WindowsSigningStatus string`（JSON `windowsSigningStatus,omitempty`，枚举：`""`（非 Windows）、`"signed"`、`"unsigned"`、`"skipped"`）
   - `CompleteRunnerTaskRequest` 新增字段：`WindowsSigned *bool`（JSON `windowsSigned,omitempty`）。
   - 默认值规则（向后兼容既有调用方与测试）：
     - 若目标为 `windows`：
       - 请求显式传 `windowsSigning: true` → `WindowsSigningRequested = true`。若服务端未配置 `WINDOWS_SIGNING_CMD`（trim 后为空），直接返回 `400 WINDOWS_SIGNING_NOT_CONFIGURED`（Fail-Closed，不允许创建或派发）。
       - 请求显式传 `windowsSigning: false` → `WindowsSigningRequested = false`（即便服务端配置了 `WINDOWS_SIGNING_CMD` 也不签名）。
       - 请求未传 `windowsSigning`（`nil`）：默认跟随服务端是否配置了 `WINDOWS_SIGNING_CMD`（已配置则为 `true`，未配置则为 `false`），确保既有自动化测试与旧客户端零破坏。
     - 若目标非 `windows`：忽略该选项，`WindowsSigningRequested = false`、`WindowsSigningApplied = false`、`WindowsSigningStatus = ""`。
2. **发布单模型（`conductor/internal/domain/release.go`）**：
   - `ProductRelease` 与创建/触发重封包请求新增 `WindowsSigning *bool`（JSON `windowsSigning,omitempty`），并在重封包生成的子 `Build` 上继承该决策（同样遵守 Fail-Closed：`windowsSigning: true` 但未配置 `WINDOWS_SIGNING_CMD` 时拒绝创建/重封包并返回 `400 WINDOWS_SIGNING_NOT_CONFIGURED`）。
   - `ProductReleaseTarget` 记录 `WindowsSigningRequested bool`、`WindowsSigningApplied bool`、`WindowsSigningStatus string`，使发布单列表、详情与证据归档清晰展示各目标签名状态。
3. **服务端能力探测（只读非敏感状态）**：
   - 现有 `GET /api/health` 或配置接口（新增 `windowsSigningConfigured: boolean` 到 `GET /api/auth/config` 或独立非敏感字段，绝不暴露 `WINDOWS_SIGNING_CMD` 具体命令内容！）：建议在 `GET /api/health` 保持轻量不变，在 `GET /api/auth/config` 或 `GET /api/builds` 相关元信息不泄露命令文本，新增 `GET /api/capabilities`（需认证 `roleViewer` 以上）返回 `{ "windowsSigningConfigured": bool }`，供 Studio 表单显示「服务端已配置签名 / 未配置签名」提示与默认勾选态。
4. **Nomad 调度隔离（`conductor/internal/nomad/scheduler.go`）**：
   - 仅当 `build.Target == "windows" && build.WindowsSigningRequested` 时，才把 `WINDOWS_SIGNING_CMD` 写入 Nomad Task Env，并写入 `VELA_WINDOWS_SIGNING_ENABLED=true`；
   - 当 `build.Target == "windows" && !build.WindowsSigningRequested` 时，**明确不注入 `WINDOWS_SIGNING_CMD`** 并写入 `VELA_WINDOWS_SIGNING_ENABLED=false`，防止宿主机进程继承环境变量意外执行签名。
5. **Runner 执行与回传（`runner/package-runner.ts`）**：
   - `signWindowsArtifact(build, workspace, output)` 返回 `Promise<boolean>`（是否实际执行并完成签名）：
     - 若 `build.windowsSigningRequested === false || process.env.VELA_WINDOWS_SIGNING_ENABLED === "false"`：记录日志 `"windows signing skipped: disabled for this build"` 并返回 `false`。
     - 若 `build.windowsSigningRequested === true || process.env.VELA_WINDOWS_SIGNING_ENABLED === "true"` 且 `WINDOWS_SIGNING_CMD` 为空：抛出错误 `"windows signing was requested but WINDOWS_SIGNING_CMD is not configured"`（双端 Fail-Closed 防御）。
     - 若执行签名成功：返回 `true`。
   - `runPackaging` 返回体包含 `windowsSigned: boolean`，回传给 `POST /api/runner/tasks/{id}/complete`。
   - Conductor `completeRunnerTask` 根据 `request.WindowsSigned` 更新 `build.WindowsSigningApplied` 与 `build.WindowsSigningStatus`（`signed` / `skipped` / `unsigned`），若 `build.WindowsSigningRequested && !applied`，对 `succeeded` 状态做一致性校验并拒绝把未签名包标记为已签名。
6. **发布证据归档与界面呈现**：
   - 构建详情抽屉、发布单目标表、发布证据归档（`buildReproducibilityReport` / `exportBuildReleaseEvidenceArchive`）均透出 `windowsSigningRequested`、`windowsSigningApplied`、`windowsSigningStatus`，Studio 显示清晰中文状态标签（「已签名」/「未签名（已跳过）」/「未签名」）。
   - Studio 创建构建表单（当目标为 Windows 时）与创建发布单表单（当包含 Windows 目标时）增加「Windows 代码签名」开关，根据 `/api/capabilities` 显示当前服务端签名配置状态。

---

## Track 3：产品定义（Manifest）复杂编辑体验优化

1. **组件拆分（零行为回退）**：
   - 新增 `studio/src/components/ProductManifestWorkspace.tsx`（及配套样式 `studio/src/components/product-manifest-workspace.css`），承接原 `studio/src/App.tsx` 中产品定义编辑、结构化分区、环境覆盖（Overlays）、预检（Dry-Run）、历史修订查看与恢复、以及原始 JSON 编辑区。
   - `App.tsx` 仅传递数据、权限与回调，显著降低 `App.tsx` 体积与维护复杂度。
2. **结构化编辑体验升级**：
   - 顶部紧凑摘要栏（产品标识、目标平台数、组件数、工作负载数、未保存状态标记 + 预检/保存/新建产品动作）。
   - 清晰分标签页（Ant Design `Tabs`，保持紧凑浅色视觉风格）：
     1. **基础与目标**：产品名称/描述、目标平台、环境列表、版本列表、各目标安装目录、安装包命名模板（`packageName`）与目标模板路径映射（`targetConfig.<target>.templates` 结构化增删改，不用手写 JSON）。
     2. **组件来源**：复用 `ManifestComponentSources`，保持现有全部来源编辑能力。
     3. **工作负载**：复用并增强 `AdvancedWorkloadEditor`，支持快速添加/切换工作负载并编辑高频 Docker（`image` / `ports` / `volumes` / `environment` / `restart`）与 systemd（`unitName` / `execStart` / `workingDirectory` / `user` / `restart`）字段，保留高级 JSON 兜底。
     4. **环境与客户覆盖**：保持现有 `profiles` / `customers` Overlay 编辑与保存能力。
     5. **原始 JSON 与修订**：全量 JSON 编辑器 + 修订历史列表 + 差异对比与一键恢复。
   - 全部样式严格遵守 `var(--vela-*)` 语义令牌，通过 `scripts/ui_quality_gate.py`。

---

## Track 4：Vela 仓库自身提交 / CI 信任检查链加固

1. **跨平台本地 Git Hook（Python 3）**：
   - 新增 `scripts/git_hooks_cli.py`，支持子命令：
     - `install`：配置 `git config core.hooksPath .githooks`（并打印生效路径）；
     - `pre-commit`：仅扫描暂存区（`git diff --cached`）：
       1. 拦截高风险敏感文件与凭据模式（`.env`、`.env.*` 非 `.example`、`credentials.txt`、私钥 `.pem`/`.key`、明显明文令牌模式）；
       2. 拦截 `studio/` 与 `runner/` 新增 `.js`/`.jsx`/`.mjs` 业务文件（复用 TS 棘轮语义）；
       3. 执行 `git diff --cached --check` 拦截冲突标记与尾随空白；
       4. 按暂存文件目录运行秒级静态检查（改了 `conductor/` 跑 `go vet`，改了 `lsapctl/` 跑 `go vet`，改了 `studio/` 跑 `ui_quality_gate.py`）。
     - `pre-push`：运行 `python scripts/verify_cli.py check --suite static --json` 并按改动目录执行关联 `unit` 检查。
     - `check`：验证 `.githooks/pre-commit`、`.githooks/pre-push`、`.github/workflows/vela-ci.yml`、`.gitlab-ci.yml` 结构与关键门禁配置完整。
   - 新增 `.githooks/pre-commit` 与 `.githooks/pre-push`（轻量 POSIX sh 转发到 `python3` / `python scripts/git_hooks_cli.py`）。
2. **双远端 CI 分层流水线配置**：
   - `.github/workflows/vela-ci.yml`（GitHub Actions）：
     - `concurrency` 同分支自动取消旧流水线；
     - Job 1 `fast-gate`：`python scripts/verify_cli.py check --suite static --json` + `scripts/git_hooks_cli.py check`；
     - Job 2 并行扇出（`needs: fast-gate`）：`conductor-unit-race`、`lsapctl-unit-race`、`studio-unit-e2e`（Vitest + build + Playwright）、`runner-unit`、`scripts-and-golden`、`security-scan`（`npm audit` / 密钥防泄露检查）。
   - `.gitlab-ci.yml`（GitLab CI）：
     - `workflow:rules` MR 优先去重 + `default.interruptible: true`；
     - `stages: [fast-gate, verify, package-smoke]`，结构与 GitHub Actions 对齐并统一调用 `scripts/verify_cli.py`。
3. **自动化测试**：
   - 新增 `scripts/git_hooks_cli_test.py`，验证敏感文件拦截、TS 棘轮拦截、空暂存放行及 `.github/workflows/vela-ci.yml` / `.gitlab-ci.yml` 门禁契约校验。
