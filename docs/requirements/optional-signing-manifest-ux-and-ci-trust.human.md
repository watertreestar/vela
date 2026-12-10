# Windows 可选签名、Manifest 编辑体验与 Vela 信任检查链 — 需求说明（精简版）

> 对应详细规格见 [optional-signing-manifest-ux-and-ci-trust.ai-spec.md](optional-signing-manifest-ux-and-ci-trust.ai-spec.md)。

## 1. 背景与目标

基于当前 `main` / 协作分支已完成的多账号站内信、自助策略/产品新建与受控 Linux 真实打包，本轮并行解决四个工程与体验短板：

1. **Nomad 与 Dagger 架构文档化**：沉淀独立的中文架构文档 [docs/nomad-and-dagger-architecture.md](../nomad-and-dagger-architecture.md) 并同步 [docs/architecture.md](../architecture.md)，明确控制面、Nomad 调度层、Bun Runner 与可选 Dagger 内核的职责边界及演进路径。
2. **Windows 代码签名改为构建/发布时可选**：不再由服务端全局环境变量硬性一刀切，允许用户在发起 Windows 候选构建及创建/重封包正式发布单（含 `beta` / `rc` / `stable` 全部通道）时自由选择是否执行代码签名；但若显式要求签名而环境未配置签名命令，必须直接报错拦截，并在界面和证据归档中清晰标注「已签名 / 未签名」。
3. **产品定义（Manifest）复杂编辑体验优化**：把耦合在 `App.tsx` 中庞大的产品定义编辑区拆分为独立工作区组件，按「基础与目标 / 组件来源 / 工作负载 / 模板与环境覆盖 / 原始 JSON 与修订」清晰分区，并补齐工作负载与目标配置的常用结构化编辑入口，减少手写 JSON。
4. **Vela 仓库自身提交与 CI 信任检查链加固**：基于现有 `scripts/verify_cli.py`，提供跨平台 Python 3 本地 Git Hook（`.githooks/` + 一键启用脚本）以及 GitHub Actions、GitLab CI 两套分层流水线配置，实现本地快检止损与远端不可绕过的并行门禁。

## 2. 已确认的关键产品决策

- **Windows 签名门禁策略**：所有 Windows 构建（候选构建）与全部发布通道（`beta` / `rc` / `stable`）均允许自由勾选「启用签名」或「跳过签名」；不做通道强制阻断，但必须做到：
  - **Fail-Closed**：勾选启用签名但服务端未配置 `WINDOWS_SIGNING_CMD` 时，直接拒绝创建/派发，绝不静默产出未签名包。
  - **状态透明可审计**：构建记录、BuildLock/发布单、界面徽标与发布证据归档明确记录「是否请求签名」及「是否实际完成签名」。
- **Vela 信任检查链目标**：同时交付本地跨平台 `.githooks/`（Python 3）以及 **GitHub Actions** 与 **GitLab CI** 两套分层配置。

## 3. 核心验收标准

1. **架构文档**：`docs/nomad-and-dagger-architecture.md` 准确反映当前源码实现，`docs/architecture.md` 去除过时 Radix/Preview 措辞并建立互链。
2. **Windows 可选签名**：
   - 未勾选签名时，即便服务端配置了 `WINDOWS_SIGNING_CMD`，Nomad 也不向该次任务下发签名命令，Runner 跳过签名，构建/发布结果明确标注 `windowsSigningStatus = "skipped"`。
   - 勾选签名且服务端未配置 `WINDOWS_SIGNING_CMD` 时，后端返回明确结构化错误 `WINDOWS_SIGNING_NOT_CONFIGURED`（中文提示），前端在表单处展示可读错误且支持感知当前服务端是否具备签名能力。
   - 勾选签名且服务端已配置 `WINDOWS_SIGNING_CMD` 时，Runner 执行签名并回传 `windowsSigned = true`，构建详情与发布证据归档准确展示「已签名」。
3. **Manifest 工作区重构**：
   - 产品定义页从 `App.tsx` 拆出独立组件，保持既有权限门禁、离开前未保存提醒、预检（Dry-Run）、保存、历史修订恢复与对比能力 100% 兼容。
   - 新增结构化字段编辑（如目标包名/模板映射、工作负载端口/环境变量/卷/重启策略/systemd 常用字段）与快速定位导航，零新增非 TS 业务文件，通过全部 UI 一致性门禁。
4. **提交与 CI 信任链**：
   - 提供 `scripts/git_hooks_cli.py`（支持 `install` / `pre-commit` / `pre-push` / `check`）与 `.githooks/pre-commit`、`.githooks/pre-push`，拦截敏感文件、非 TS 新增文件、空白错误与基础静态检查。
   - 提供 `.github/workflows/vela-ci.yml` 与 `.gitlab-ci.yml`，均以 `scripts/verify_cli.py` 为唯一门禁权威来源，且有 Python 单元测试校验两份 CI 配置语法与关键阶段完整性。
