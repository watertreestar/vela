# 包内生命周期工具更名为 `velactl` — 详细规格（AI 详细版）

> **对应精简版**：[velactl-rename.human.md](./velactl-rename.human.md)  
> **策略**：方案 B（彻底硬切，不保留 `lsapctl` 运行时或环境变量回退代码）；历史评审与已完成需求文档保持原貌。

---

## 1. 契约映射表（旧 → 新）

| 契约维度 | 原值（废弃） | 新值（唯一规范） |
|---|---|---|
| 目录与 Go Module | `lsapctl/` (`module vela/lsapctl`) | `velactl/` (`module vela/velactl`) |
| 二进制与 Cobra 根命令 | `lsapctl` | `velactl` |
| 包内运行时清单路径 | `rendered/lsapctl-runtime.json` | `rendered/velactl-runtime.json` |
| 运行时清单 Schema | `lsapctl.runtime/v1` | `velactl.runtime/v1` |
| 状态输出 Schema | `lsapctl.status/v1` | `velactl.status/v1` |
| 恢复输出 Schema | `lsapctl.restore/v1` | `velactl.restore/v1` |
| 升级输出 Schema | `lsapctl.upgrade/v1` | `velactl.upgrade/v1` |
| 默认备份目录名 | `.lsapctl-backups` | `.velactl-backups` |
| 临时目录/原子文件前缀 | `lsapctl-upgrade-*` / `.lsapctl-bin-*` | `velactl-upgrade-*` / `.velactl-bin-*` |
| Runner 容器内置二进制路径 | `/opt/vela/bin/lsapctl` | `/opt/vela/bin/velactl` |
| 预编译二进制环境变量 | `LSAPCTL_BINARY_PATH` | `VELACTL_BINARY_PATH` |
| 源码构建命令环境变量 | `LSAPCTL_BUILD_CMD` | `VELACTL_BUILD_CMD` |
| 源码目录环境变量 | `LSAPCTL_SOURCE_DIR` | `VELACTL_SOURCE_DIR` |
| 上下文源码子目录 | `lsapctl-src` | `velactl-src` |
| Conductor 配置字段 | `Config.LSAPCTLBuildCmd` | `Config.VelactlBuildCmd` |
| 系统保留路径黑名单 | `lsapctl` / `lsapctl.exe` / `lsapctl-src` / `rendered/lsapctl-runtime.json` | `velactl` / `velactl.exe` / `velactl-src` / `rendered/velactl-runtime.json` |
| Verify CLI Gate ID | `static.lsapctl-vet` / `unit.lsapctl-unit` | `static.velactl-vet` / `unit.velactl-unit` |
| 运行时契约文档 | `docs/lsapctl-runtime.md` | `docs/velactl-runtime.md` |

---

## 2. 逐模块改造明细

### 2.1 `velactl/`（原 `lsapctl/`）
- 使用 `git mv lsapctl velactl` 保留 Git 历史。
- 更新 `velactl/go.mod`：`module vela/velactl`。
- 更新 `velactl/main.go`、`velactl/restore.go`、`velactl/upgrade.go`、`velactl/main_test.go`、`velactl/upgrade_test.go`：
  - Cobra `Use: "velactl"`、帮助文案、默认 `--manifest` 路径 `rendered/velactl-runtime.json`；
  - Schema 版本统一为 `velactl.runtime/v1`、`velactl.status/v1`、`velactl.restore/v1`、`velactl.upgrade/v1`；
  - 备份目录 `.velactl-backups`、原子二进制拷贝 `velactl`、临时前缀 `velactl-upgrade-*` / `.velactl-bin-*`；
  - 保持默认示例产品回退安装目录 `/opt/lsap` 或改为 `/opt/vela`（保留既有单测约定不影响产品行为，仅改 CLI 契约相关符号）。

### 2.2 `conductor/`
- `conductor/internal/config/config.go`：`LSAPCTLBuildCmd` → `VelactlBuildCmd`，读取 `VELACTL_BUILD_CMD`。
- `conductor/internal/nomad/scheduler.go`：下发 `VELACTL_BUILD_CMD`。
- `conductor/internal/manifest/validator.go`：`isReservedSystemPath` 与注释更新为 `velactl`、`velactl.exe`、`velactl-src`、`velactl-src/`、`rendered/velactl-runtime.json`。
- `conductor/.dockerignore` 与 `conductor/Dockerfile.dockerignore`：`lsapctl` → `velactl`。

### 2.3 `runner/`
- `runner/Dockerfile`：多阶段构建 `velactl-builder`，构建 `/out/velactl`，安装至 `/opt/vela/bin/velactl`，设置 `ENV VELACTL_BINARY_PATH=/opt/vela/bin/velactl`。
- `runner/archive-extract.ts`：保留条目与前缀更新为 `velactl`、`velactl.exe`、`velactl-src`、`velactl-src/`。
- `runner/dagger/linux-package.ts`：`velactlBuildCommand`、`velactlSourceDir`、`rendered/velactl-runtime.json`、`renderVelactlRuntime`、`schemaVersion: "velactl.runtime/v1"`、`lifecycle` 命令改为 `velactl ...`。
- `runner/package-runner.ts`：`VELACTL_SOURCE_DIR`、`VELACTL_BUILD_CMD`、`VELACTL_BINARY_PATH`（默认 `/opt/vela/bin/velactl`）、`velactl-src`、`compileVelactl`、`context/velactl`。
- `runner/repackage.ts`：校验归档内唯一可执行 `velactl` 及其摘要一致。
- `runner/package-runner.test.ts`、`runner/windows-installer.test.ts`、`runner/README.md`：同步更新。

### 2.4 `scripts/` 与双 CI
- `scripts/verify_cli.py`：`static.velactl-vet`、`unit.velactl-unit`，`rel_cwd="velactl"`。
- `scripts/verify_cli_test.py`：同步更新断言。
- `scripts/git_hooks_cli.py`：检测 `velactl/` 变更并在 `velactl` 目录执行 `go vet ./...`。
- `.github/workflows/vela-ci.yml`：`velactl/go.sum`、`conductor-and-velactl-unit`、`working-directory: velactl`。
- `.gitlab-ci.yml`：`cd velactl && go vet ./...`、`verify:velactl-race`、`cd velactl && go test -race ./... -count=1`。

### 2.5 现行活文档
- `git mv docs/lsapctl-runtime.md docs/velactl-runtime.md` 并全量更新其正文。
- 同步更新：`README.md`、`README.en.md`、`docs/architecture.md`、`docs/nomad-and-dagger-architecture.md`、`docs/nomad-runner-lifecycle.md`、`docs/operation-guide.md`、`docs/development-summary.md`、`docs/core-feature-plan.md`、`docs/implementation-plan.md`、`docs/product-manifest.schema.json`、`infra/dagger/README.md`。
- 不修改：`docs/plan/reviews/*`、既有历史 `docs/requirements/*`、`plans.md` 既往历史记录。

---

## 3. 验证命令清单

- `cd velactl && go vet ./... && go test -race ./... -count=1`
- `cd conductor && go vet ./... && go test -race ./internal/domain ./internal/store ./internal/resolver ./internal/manifest ./internal/lifecycle ./internal/config ./internal/nomad -count=1`
- `cd runner && bun run check && bun test`
- `python -m unittest discover -s scripts -p '*_test.py'`
- `python scripts/git_hooks_cli.py check`
- `python scripts/verify_cli.py check --suite static --only-suite --json`
- 全仓活动目录扫描确认 `lsapctl` 命中数为 `0`（排除 `docs/plan/`、`docs/requirements/`、`plans.md`、`.tmp/`、`.idea/`、`conductor/.tmp/`）。
