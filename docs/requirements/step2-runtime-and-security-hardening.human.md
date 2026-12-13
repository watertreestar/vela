# Step 2 · 安全与双端运行时收口 — 需求文档（精简版 · 给人看）

> **文档角色**：需求对齐与验收权威摘要（面向产品、研发、运维与测试）
> **配套详细规范**：[step2-runtime-and-security-hardening.ai-spec.md](./step2-runtime-and-security-hardening.ai-spec.md)
> **所属阶段**：Milestone MVP · 安全与双端运行时加固（Step 2）
> **基线提交**：`cc4543d`（Step 1 完成基线）
> **创建日期**：2026-12-13

---

## 一、目标与边界

在 Step 1（P0 止血）基础上，收口 Nomad 调度密钥与凭据生命周期、Runner 临时敏感目录清理、Linux `lsapctl` 权限与退出码契约、Windows 双引擎（Inno/NSIS）安全卸载与部署脚本，以及 Studio 全局容错与鉴权一致性。

**本轮明确不做（边界）**：
- 不移除或隐藏 Studio 顶栏「打开构建助手」（`AgentCopilotPanel`），保持现状留待 Milestone B；
- 不新增第三方依赖，不重构 `App.tsx` 架构，不改动历史已发布制品字节或 `BuildLock`；
- 不实现 `lsapctl upgrade`、Milestone A（远程 Dagger Engine）或 Milestone B（Super-Agent）；
- 不修改或提交本地未跟踪的 `docs/ci-trust-chain-and-super-agent.md`，不触碰 `ubuntu-a` 运行中的 `vela-collab` 业务数据库与服务。

---

## 二、已确认的 4 项核心决策

| # | 决策主题 | 已确认口径 |
|---|---|---|
| **1** | Nomad 构建密钥（`PACKAGING_SECRET_*`）传递方式（S2-1 + S2-2） | **方案 A（`$NOMAD_SECRETS_DIR` 文件承载）**：Conductor 将解析出的构建密钥 JSON 写入任务专属 Nomad Variable `nomad/jobs/<jobID>/builder/package`，通过 `Template{Envvars: false, Destination: "secrets/vela-build-secrets.json"}`（Linux `0400`，Windows 走 Allocation ACL）渲染；Runner 优先读取该文件，本地/单测/非 Nomad 兼容回退 `process.env`。密钥零明文进 Job Spec 与进程 `env`。 |
| **2** | Windows 检查 CLI 对 `nsis` 与 `wix` 的策略（S2-4） | **方案 B（彻底移除 `wix`，正式支持 `nsis`）**：`windows_runner_check_cli.py` 与 `production_readiness_cli.py` 仅保留 `auto/inno/nsis/custom`，自动识别 `iscc`/`makensis` 及其默认安装路径，同步更新单测用 `nsis` 替换旧 `wix` 用例。 |
| **3** | Studio 顶栏 `AgentCopilotPanel` 去留（S2-5） | **方案 B（保持现有入口不动）**：维持现状留待 Milestone B；本轮 Studio 仅落地全局 `ErrorBoundary`、SSE 日志 401 自动登出清理，以及 `GuardedButton` 动态角色提示。 |
| **4** | 本机与 `ubuntu-a` 验收范围 | **推荐口径**：本机跑全量单测、静态/E2E 门禁、本机真实 `Inno Setup 7 (ISCC.exe)` GUID `AppId` + 中文语言包真编译验证及 NSIS 安全卸载/模拟编译器单测；`ubuntu-a` 隔离验证 Linux `lsapctl` 非 root Docker 与 `status` 退出码，以及受控 Nomad 临时任务 Variable 创建/渲染/终态自动清理。 |

---

## 三、5 大工作面核心规则

1. **S2-1 · Nomad 调度动态化与 Variable 全终态回收**：
   - `NomadScheduler` 实时读取热更新后的 `secretManager` 与 `authManager`（不再依赖启动静态快照），消除 Studio 热切换安全/认证设置后的脑裂；
   - 解析出的构建密钥经 Nomad Variable + `$NOMAD_SECRETS_DIR/vela-build-secrets.json` 注入，绝不写入 `Task.Env`；
   - 新增 `CleanupJobVariable(jobID)`，在构建正常完成、失败、取消、重试写入失败回滚、心跳超时（先 `Stop` 卡死任务再清理）及 Allocation 终态全部路径清理 Nomad Variable，不再泄漏凭据。
2. **S2-2 · Runner 临时目录清理、重定向与 YAML 安全**：
   - `runPackaging` 在 `finally` 中安全恢复只读权限（如 `release-docs` 的 `0o555`/`0o444`）并彻底删除 `os.tmpdir()/packaging-<id>`；提供可选排障开关 `RUNNER_KEEP_WORKSPACE=true`（默认清理）；
   - `upload()` 补齐 `redirect: "error"` 防鉴权头跨源重定向；`renderCompose` 对 YAML 键值安全转义并过滤 `undefined`；
   - Runner 优先从 `$NOMAD_SECRETS_DIR/vela-build-secrets.json` 加载构建密钥，兼容回退 `process.env`。
3. **S2-3 · Linux `lsapctl` 运行时契约修复**：
   - 仅在 `install`/`uninstall` 或本次选定工作负载（`--workload`）包含 `systemd` 时要求 root 与 `sudo` 提权；纯 Docker 工作负载支持非 root 执行 `start`/`stop`/`restart`；
   - `/etc/os-release` 严格逐行解析 `ID=` 并去除首尾引号，正确识别 `rhel`/`rocky`/`almalinux`/`centos`/`ubuntu`/`debian`；
   - `loadManifest` 仅当清单位于 `rendered/` 子目录时上溯一层，命中 `./lsapctl-runtime.json` 时 `baseDir` 为清单所在目录；
   - `lsapctl status` 在 `!result.OK` 时完整输出单一 JSON 后返回退出码 `2`（与 `doctor` 一致）。
4. **S2-4 · Windows 安装器与准备脚本修复**：
   - 修复 `infra/windows/prepare-runner.ps1` 补齐所有缺失模块拷贝，并新增跨平台 Python 3 入口 `scripts/prepare_windows_runner_cli.py`；
   - `runner/windows-installer.ts`：Inno `AppId` 自动将 `{` 转义为 `{{`；默认 NSIS 卸载改为逐项删除已安装文件与空子目录（禁止 `RMDir /r "$INSTDIR"`）；补齐 Inno/NSIS `meta.language` 与 NSIS `RELEASE_NOTES.txt`；候选构建显式启用真实代码签名时同样执行 `signtool verify /pa`；
   - `windows_runner_check_cli.py` 与 `production_readiness_cli.py` 移除 `wix`，补齐 `nsis` 与默认安装路径探测。
5. **S2-5 · Studio 全局容错与鉴权一致性**：
   - `studio/src/main.tsx` 挂载全局 Ant Design `AppErrorBoundary`，捕获渲染异常并提供安全重置/返回总览；
   - `followBuildLogs` 遇 401 同步触发 `notifyAuthRequiredIfNeeded` 清除失效会话；
   - `GuardedButton` 根据 `permissions` 实际允许角色动态渲染禁用提示（如包含 `qa`）。

---

## 四、角色权限矩阵（受影响面）

| 能力 / 场景 | 匿名 | Viewer | Product | QA | Operator | Admin | Runner |
|---|---|---|---|---|---|---|---|
| 热更新 Secret Backend / Auth 设置后派发构建（S2-1） | ✗ | ✗ | ✗ | 创建候选 | 创建/重试 | 全权 | 读取 `$NOMAD_SECRETS_DIR` 文件 |
| 发起构建按钮禁用提示（S2-5） | ✗ | 提示需测试/操作员/管理员 | 同左 | 可用 | 可用 | 可用 | — |
| 构建日志 SSE 401 过期处理（S2-5） | 401 | 自动清会话跳转登录 | 同左 | 同左 | 同左 | 同左 | — |
| 目标机 `lsapctl start/stop/restart` 纯 Docker（S2-3） | — | — | — | — | 非 root 可执行 | root 可执行 | — |

---

## 五、验收标准摘要

1. **Conductor**：`go vet ./...` 与 `go test -count=1 -race ./internal/secret ./internal/nomad ./internal/lifecycle ./internal/api` 全绿；验证动态 Secret/Auth 生效、`Task.Env` 零构建密文、全终态触发 `CleanupJobVariable` 与心跳超时触发 `Stop`。
2. **`lsapctl`**：本机 `go vet && go test -race ./...` 全绿 + `ubuntu-a` 隔离 Linux 实测非 root Docker 放行、`status` 异常退出码 `2`、引号 `os-release` 与 `./lsapctl-runtime.json` 路径正确。
3. **Runner & Windows**：`bun run check && bun test` 全绿；本机真实 `Inno Setup 7 (ISCC.exe)` 编译 GUID `AppId` + 中文语言安装包通过；NSIS 卸载脚本零 `RMDir /r "$INSTDIR"`；Python `scripts/*_test.py` 全绿（含移除 `wix`、新增 `nsis` 与 `prepare_windows_runner_cli_test.py`）。
4. **Studio**：`npm run typecheck`、`npm test -- --run`、`python scripts/ui_quality_gate.py check` 10/10 全绿；`AgentCopilotPanel` 原有入口与测试零回归。
5. **全仓与 `ubuntu-a` 隔离实测**：执行累计 `python scripts/verify_cli.py check --suite e2e --json` 并如实记录结果；在 `ubuntu-a` 隔离复核 Linux `lsapctl` 与受控 Nomad 临时任务 Variable 渲染及终态自动回收，零残留清理。
