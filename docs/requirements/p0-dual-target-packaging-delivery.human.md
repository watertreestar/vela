# P0 双端安装包交付闭环需求说明（精简版）

> 适用范围：Milestone MVP 增量交付（Linux 离线安装加固 + Windows Inno Setup / NSIS 双引擎与元数据自定义）
> 对应详细规范：[p0-dual-target-packaging-delivery.ai-spec.md](./p0-dual-target-packaging-delivery.ai-spec.md)

## 1. 背景与目标

Vela 已具备产品组件自助定义、手动上传制品、安全解压及四层在线配置文件覆盖能力。为实现「运营/研发通过上传组件 + 在线配置覆盖，同时产出可直接在客户机落地的 Linux 离线包（`.tar.gz`）和 Windows 安装包（`.exe`）」，本轮补齐双端交付的最后闭环：

1. **Linux 离线安装加固（`lsapctl` + Runtime 清单）**
   - 客户机执行 `lsapctl install` 时，自动识别包内离线 Docker 镜像文件（`type = "docker-image"` 的单文件组件，涵盖手动上传的 `docker save` `.tar`/`.tar.gz` 及 `oci-image` 离线 `.oci.tar`）并执行 `docker load -i`，无需客户机联网拉取镜像；提供 `--skip-docker-load` 按需跳过。
   - 支持产品在 `targetConfig.linux.preservePaths` 配置运行期受保护目录（默认 `["data", "logs"]`）：重装或覆盖安装时，若目标安装目录中这些路径已存在则保留不被覆盖；安装前备份（`.lsapctl-backups/`）默认跳过这些运行数据目录，防止大数据库或日志打满磁盘，如需一并备份可显式传入 `--backup-data`。
2. **Windows 双引擎（Inno Setup / NSIS）与安装包元数据自定义**
   - 支持在产品清单的 `targetConfig.windows.config.installer` 中选择 `inno`（默认，向后兼容）或 `nsis`。
   - 支持自定义 Windows 安装包元数据（`targetConfig.windows.installerMetadata`）：应用名称、App ID、发布者、发布者网址、支持网址、产品描述、版权声明、许可协议文件路径、语言，以及自定义图标（支持在 Studio 直接上传 `.ico` 或填写包内相对路径 `iconPath`）。
   - **零手写脚本开箱出包**：产品未提供 `setup.iss` / `setup.nsi` 时，Runner 按所选引擎与元数据自动生成标准安装脚本；若需高级定制，可直接在 Studio「配置文件」页签维护 `setup.iss` 或 `setup.nsi`（享受默认/环境/客户四层覆盖与模板渲染）。
   - **全量组件与配置自动进 `.exe`**：无论使用自动生成还是自定义脚本，Runner 均基于 `BuildLock` 自动把本次锁定的全部在线配置文件与组件（含自定义 `targetPath` 与解压目录）补齐写入安装文件清单，避免漏装。

## 2. 权限与角色

- **管理员（`admin`）/ 运维（`operator`）**：配置产品清单中的 `preservePaths`、Windows 安装器引擎与元数据、上传 `.ico` 图标、编辑在线 `setup.iss` / `setup.nsi`。
- **测试（`qa`）/ 运维 / 管理员**：发起双端构建、上传手动制品、提交单次构建配置覆盖。
- **构建器（`runner`）**：按构建锁定上下文下载已锁定的组件与 `.ico` 图标（经 SHA-256 完整性校验），执行打包并回传产物。

## 3. 本轮明确不做（边界）

- 不实现 `lsapctl upgrade` 声明式版本迁移脚本与数据库自动升级钩子（留待 P1）。
- 不接入外部 GitLab/Harbor 自动组件流（本轮聚焦「手动上传 + 配置文件覆盖」快速出包）。
- 不在本轮强制注册远端 Nomad Windows 节点；Windows 出包在本地/隔离环境使用真实 Inno Setup 7（`ISCC.exe`）实测，NSIS 由脚本生成与模拟编译器单元测试覆盖（本机未安装 `makensis.exe` 时如实标注边界）。

## 4. 验收口径

1. **Linux 离线交付**：`lsapctl` 单元测试与 `-race` 全绿；`ubuntu-a` 真实 Nomad 构建产出 `.tar.gz`，在隔离环境中实测 `install` 自动触发 `docker load`、保留已有 `data/` 不被覆盖、且默认备份跳过 `data/`（`--backup-data` 时包含）。
2. **Windows 双引擎与元数据**：
   - 本机真实 Inno Setup 7（`ISCC.exe`）零手写 `.iss` 编译出包含自定义元数据、真实 `.ico` 图标、解压组件与在线覆盖配置的 `.exe`，静默安装 `/VERYSILENT` 后校验目标目录文件完整落盘；
   - NSIS 引擎通过脚本生成、元数据/图标/文件清单/发布文档注入及模拟 `makensis` 编译器测试验证；
   - 自定义在线 `setup.iss` / `setup.nsi` 覆盖与 `release_repackage` 锁定复现行为测试通过。
3. **Studio 与全仓门禁**：Studio 可配置 Linux 受保护路径、切换 Inno/NSIS、编辑元数据与上传 `.ico`；累计 `python scripts/verify_cli.py check --suite e2e --json` 全部通过。

## 隔离验收修正

Linux 正式封包使用 Runner 预置的 lsapctl（默认 /opt/vela/bin/lsapctl，可通过 Runner 环境 LSAPCTL_BINARY_PATH 指定），不得重新编译或丢失。封包后检查根目录安装程序为唯一可执行普通文件、内容与封包前预置文件摘要一致。缺失或篡改时禁止回报验证成功。
