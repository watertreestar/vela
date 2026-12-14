# 包内生命周期工具更名为 `velactl` — 需求说明（精简版 · 给人看）

> **文档角色**：需求对齐与验收权威摘要（面向产品、研发、运维与测试）  
> **配套详细规范**：[velactl-rename.ai-spec.md](./velactl-rename.ai-spec.md)  
> **创建日期**：2026-12-14

---

## 一、背景与目标

此前 Linux 安装包内统一的生命周期管理工具沿用了早期单个示例产品的代号 `lsapctl`。随着 Vela 演进为多产品通用打包控制面，将包内 CLI 统一更名为产品中立、与平台品牌一致的 **`velactl`**，可避免向其他产品交付安装包时出现命名割裂。

---

## 二、已确认的核心决策

| # | 决策主题 | 已确认口径 |
|---|---|---|
| **1** | 迁移策略 | **方案 B · 彻底硬切（零历史兼容代码）**：目录、二进制名、运行时清单路径、JSON Schema 版本、默认备份目录、Runner/Conductor 环境变量与 CI 门禁全部统一切换为 `velactl`，不保留 `lsapctl` 回退分支。 |
| **2** | 历史文档边界 | **历史归档保持原貌**：`docs/plan/reviews/*`（历史验收报告）、已完成的历史 `docs/requirements/*` 及 `plans.md` 既往里程碑记录保持原貌作为审计证据；本次新建双需求文档，并将全部现行活文档统一更新为 `velactl`。 |

---

## 三、变更范围概览

1. **CLI 模块**：`lsapctl/` → `velactl/`（Go module、命令入口、运行时清单、状态/恢复/升级 JSON Schema、备份目录与全量单元测试）。
2. **Runner 与 Conductor**：镜像预编译路径 `/opt/vela/bin/velactl`、环境变量 `VELACTL_BINARY_PATH` / `VELACTL_BUILD_CMD` / `VELACTL_SOURCE_DIR`、构建产物校验与系统保留路径保护。
3. **脚本与双 CI**：`scripts/verify_cli.py`、`scripts/git_hooks_cli.py`、`scripts/verify_cli_test.py`、`.github/workflows/vela-ci.yml`、`.gitlab-ci.yml`。
4. **现行活文档**：`README.md`、`README.en.md`、`docs/lsapctl-runtime.md` → `docs/velactl-runtime.md`、`docs/architecture.md`、`docs/nomad-and-dagger-architecture.md`、`docs/nomad-runner-lifecycle.md`、`docs/operation-guide.md`、`docs/development-summary.md`、`docs/core-feature-plan.md`、`docs/implementation-plan.md`、`docs/product-manifest.schema.json`、`runner/README.md`、`infra/dagger/README.md`。

---

## 四、小步拆分与验收口径

1. **Step 1（`velactl/` 模块重命名与自检）**：迁移目录与 Go 代码/测试，执行 `cd velactl && go vet ./... && go test -race ./... -count=1` 全绿。
2. **Step 2（Conductor 与 Runner 契约切换）**：更新保留路径、环境变量、Runner Dockerfile、打包/重封包与解压防护逻辑，执行 Conductor `go vet` / `go test -race` 与 Runner `bun run check && bun test` 全绿。
3. **Step 3（脚本、Hooks 与双 CI 对齐）**：更新 `verify_cli.py`、`git_hooks_cli.py` 与 GitHub/GitLab CI，执行 `git_hooks_cli.py check` 与 `python -m unittest discover -s scripts -p '*_test.py'` 全绿。
4. **Step 4（现行文档全量同步与累计门禁）**：迁移 `docs/velactl-runtime.md` 并更新全部活文档与中英双文 README，全仓扫描确认现行代码/CI/活文档零残留 `lsapctl`，跑通全仓静态/单元门禁与链接检查。
