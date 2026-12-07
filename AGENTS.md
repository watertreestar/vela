# 项目 Agent 规则

本文件适用于整个仓库。执行任务时必须同时遵守项目现有约定和以下审查规则。

## 需求、方案与证据规则

1. 检查用户需求是否存在错误前提、逻辑漏洞、信息缺失或潜在风险。
2. 不要默认接受用户方案；发现更好的方案或潜在问题时，应直接指出，并说明依据、替代方案及取舍。
3. 明确区分：
   - **已确认事实**：经当前源码、配置、数据或实际执行结果验证，附路径或证据。
   - **合理推测**：由事实推导，但尚未通过实际场景验证；说明推导和适用条件。
   - **未验证假设**：证据不足、依赖外部环境或尚待用户确认，不得作为事实描述。
4. 涉及代码、数据、版本和技术结论时，先验证，不得编造。历史测试记录不等于当前版本已通过；静态审查不等于运行验证；fixture 不等于生产验收。
5. 信息不足时，先提出需要确认的问题，不得自行补全需求。可以继续不依赖这些答案的只读检查；影响方案选择的实现须等待确认。
6. 执行前评估长期维护成本、兼容性、安全边界、数据影响、失败恢复及可能影响；优先最小、可验证、可回滚的方案。

## 审查与执行边界

- 审查应说明基线、覆盖范围、未覆盖部分、验证命令及结果；不得将抽样审查宣称为全部功能已被证明正确。
- 区分设计缺陷、实现缺陷、需求未决和文档漂移；问题应给出位置、触发条件、影响、优先级与建议验收方式。
- 未经授权不运行破坏性操作、不修改生产配置、不触发真实发布或外部通知。需要外部凭据的检查不得输出秘密。

## 脚本语言

- 项目自动化脚本使用 Python 3，不新增通用自动化 PowerShell 脚本。
- 修改现有 Windows 专用脚本时，优先迁移或增加 Python 3 入口。
- 尽可能保持跨平台，在 Python 内部处理系统差异。

## TypeScript 规范（Studio 与 Runner）

- `studio/` 与 `runner/` 中所有新增源码、新增测试和重构模块必须使用 TypeScript（`.ts` / `.tsx`），禁止新增 `.js` / `.jsx` / `.mjs` 业务文件。
- 既有 `.js` / `.jsx` / `.mjs` 文件采取渐进迁移策略（在业务触碰或重构时转为 `.ts` / `.tsx`），不为迁移而做无关大重写；由自动验收门禁执行“不新增 JS 业务文件”棘轮检查。
- 启用 `strict` 类型检查；禁止无正当理由使用 `any` 或类型断言掩盖潜在运行时错误。
- `studio/` 变更必须通过 `npm run typecheck`（`tsc --noEmit`）；`runner/` 变更必须通过 `bun` 类型/打包检查与 `bun test`。

## Milestone / Phase 与自动验收

项目规划只使用 Milestone / Phase：当前为 Milestone MVP，后续为 Milestone A、Milestone B；Phase 在各里程碑内用连续整数。验收集合是 Phase 的属性，不另设开发阶段编号，**不得以本地或夹具检查代替真实环境验收**：

- **static（静态与契约）**：`git diff --check`、Go `go vet ./...`、Studio `npm run typecheck`、Runner 类型/构建、无新增非 TS 业务文件棘轮、告警/观测规则。
- **unit（单元与并发）**：Conductor `go test ./...` 及核心包 `-race`、Studio Vitest、Runner `bun test`、Python unittest、Fixture Golden。
- **e2e（本地端到端）**：Studio 生产构建、Playwright 桌面/手机、Nomad 生命周期与 Runner Auth 协议夹具。
- **live（受控隔离环境）**：真实 PostgreSQL、Astrum/S3 与 Object Lock、GitLab、Nomad Linux/Windows Runner、Inno Setup + SignTool、OIDC、保留与通知路由；缺环境记录阻塞，不宣称通过。
- 统一入口：`python scripts/verify_cli.py check --suite <static|unit|e2e|live>`。默认累计；`--only-suite` 只运行指定集合，不表示其它检查通过。

## Studio UI

- 以紧凑、浅色、中性管理后台为视觉基线，可参考 https://ui.shadcn.com/examples/dashboard 。
- 优先白色背景、轻灰表面、细边框、低阴影和克制配色；避免重渐变、装饰网格、深色工业侧栏及营销式大标题。
- 正文和表格约 12–13px，面板标题与顶栏融合页标题约 15px（主内容区不设独立大 Heading，参考 shadcn dashboard 顶栏承载当前页定位）；导航紧凑，图标作为辅助。
- 数据密集页面优先可扫描表格、紧凑指标、行内筛选和小型状态标记。
- 当前 UI 栈以 `studio/package.json` 和实际源码为准；已核实当前使用 React / Ant Design。不得根据旧文档误认 Radix/Tailwind 已安装，未经明确要求不得更换 UI 库。

## 提交原则

- 在数据模型/API、核心逻辑、测试通过和文档完成等重要检查点创建提交。
- 检查点提交消息以 `[WIP]` 开头。
- 功能完成后整理本任务检查点历史；不得未经授权重写既有或他人提交。
- 只提交本任务变更，不提交无关本地改动，保持 `.idea` 等 IDE 元数据不被跟踪。

## 规则入口

`AGENTS.md` 是规范入口；历史 `agent.md` 仅保留兼容指引，避免维护两份冲突规则。
