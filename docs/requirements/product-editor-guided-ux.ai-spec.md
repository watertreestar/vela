# 产品编辑引导式重构 — 详细规格（AI 详细版）

> **对应精简版**：[product-editor-guided-ux.human.md](./product-editor-guided-ux.human.md)  
> **影响范围**：仅 `studio/` 前端与测试，不修改 `conductor/`、`runner/`、`lsapctl/` 或后端 API 契约。

---

## 1. 权限矩阵与交互状态机

### 1.1 权限矩阵
| 角色 | 查看产品只读 6 页签 | 查看完整 JSON | 点击「编辑产品」进入 4 步向导 | 预检 / 保存产品配置 |
|---|---|---|---|---|
| `admin` / `operator`（`manifest.write`） | ✓ | ✓ | ✓ | ✓ |
| `qa` / `product` / `viewer` | ✓ | ✓ | ✗ | ✗ |

### 1.2 编辑态状态流转
1. **进入编辑态**：
   - 从只读态点击「编辑产品」：
     - 若当前只读页签为 `components`，初始步骤定位至 Step 2（`组件来源`）；
     - 若当前只读页签为 `workloads`，初始步骤定位至 Step 3（`工作负载与默认配置`）；
     - 其他页签（`basics` / `overlays` / `configFiles` / `revisions`）统一先将视图切回产品配置编辑区并定位至 Step 0（`基础信息`）。
   - 初始化本地草稿暂存表 `stashedTargets: Record<string, TargetConfig>` 为空；重置 `activeTarget` 为当前 `targets[0] || "linux"`。
2. **草稿编辑与步骤切换**：
   - 顶部展示 `Steps`（4 步，允许点击任意步骤自由切换），底部提供 `上一步` / `下一步`（第 4 步右侧为 `保存产品配置`）。
   - 顶栏常驻操作：`取消编辑`、`查看 JSON 源码`、`配置预检`、`保存产品配置`，脏数据状态显示 `未保存` 标签。
   - 若用户通过「查看 JSON 源码」修改了 JSON，步骤表单实时同步解析结果；若 JSON 语法无效，向导内容区显示 JSON 语法错误引导并禁用 `配置预检` 与 `保存产品配置`。
3. **退出编辑态**：
   - **取消编辑**：若 `manifest !== savedManifest`，弹出 `confirmDiscard("产品配置")` 二次确认；确认后恢复 `savedManifest`，清空 `stashedTargets`，退出编辑态回到只读 6 页签。
   - **保存成功**：调用 `saveManifest()` 成功返回后清空 `stashedTargets`，退出编辑态回到只读 6 页签。
   - **切换产品**：`product?.id` 变更时自动退出编辑态、关闭 JSON 源码抽屉并清空 `stashedTargets`。

---

## 2. 四步向导内容与字段规范

### Step 0：`基础信息`
- **步骤引导语**：填写产品展示信息、允许交付的环境与预设版本；带 `*` 为必填项。
- **字段明细**（`.vela-form-grid` 紧凑两列）：
  1. `产品名称`（`name`，**必填**）：Input，`aria-label="产品名称"`，placeholder `例如 智能定位平台`，说明：用于展示在构建队列、发布单及默认安装信息中。
  2. `可用环境`（`profiles`，**必填，至少 1 项**）：Select `mode="tags"`，`aria-label="可用环境"`，预设选项 `qa`、`prod`、`staging`（使用 `formatProfileLabel(v, true)`），placeholder `选择或输入环境标识后回车`，说明：发起构建与配置环境覆盖时可选择的环境列表。
  3. `预设版本`（`versions`，**必填，至少 1 项**）：Select `mode="tags"`，`aria-label="预设版本"`，`tokenSeparators={[","]}`，placeholder `输入版本号后回车，例如 1.0.0`，说明：发起构建时默认提供的版本选项。
  4. `产品描述`（`description`，选填，跨两列 `is-wide`）：Input，`aria-label="产品描述"`，placeholder `简要说明产品用途与交付内容`。
  5. `候选构建需要审批`（`candidateApprovalRequired`，Switch）：保留现有说明「关闭时，候选构建创建并锁定输入后直接排队，仅影响新构建」。

### Step 1：`平台与打包`
- **区域 A · 启用目标平台**：
  - 展示可选平台复选组（`Linux` / `Windows`），明确说明「至少保留 1 个目标平台」。
  - **取消勾选规则**：
    - 仅剩 1 个启用平台时，该平台复选框禁用并提示「产品至少需保留一个目标平台」。
    - 取消勾选某平台 `t` 时：
      - 将当前 `parsedManifest.targetConfig?.[t]` 备份至 `stashedTargets[t]`；
      - 从 `parsedManifest.targets` 中移除 `t`，并从 `parsedManifest.targetConfig` 中删除键 `t`；
      - 若当前 `activeTarget === t`，自动切换至剩余第一个已启用平台。
  - **重新勾选 / 新增平台规则**：
    - 勾选平台 `t` 时：
      - 将 `t` 按固定顺序（`["linux", "windows"]` 顺序优先，保留未知自定义目标）加入 `targets`；
      - 优先从 `stashedTargets[t]` 恢复原 `TargetConfig`；若无暂存记录，按后端 `createProduct` 一致默认值初始化：
        - `linux`: `{ installDir: "/opt/<id>", packageName: "<id>-linux-x86_64", templates: {}, config: { runtime: "docker" } }`
        - `windows`: `{ installDir: "C:\\Program Files\\<id>", packageName: "<id>-windows-x64-setup", templates: {}, config: { installer: "inno" } }`
      - 自动将 `activeTarget` 切换至新勾选的平台 `t`，引导用户立即核对参数。
- **区域 B · 单平台全宽配置（彻底取消左右并排）**：
  - 当 `targets.length > 1` 时，展示 Ant Design `Segmented` 平台切换器（`aria-label="切换编辑目标平台"`），选项显示平台名称与状态提示（例如 `Linux 安装包` / `Windows 安装包`，若该平台缺必填项展示小型警告提示）。
  - 同一时刻只渲染当前 `activeTarget` 的 `<section aria-label="目标平台 <target>">` 全宽面板（不再使用 `.vela-target-grid` 两列网格）。
  - **Linux 面板字段分层**：
    - **核心必填**（`.vela-form-grid` 两列）：
      - `默认安装目录`（**必填**，`aria-label="linux 默认安装目录"`）：placeholder `例如 /opt/lsap`，提示：目标主机部署及解压根目录。
      - `安装包前缀`（**必填**，`aria-label="linux 安装包前缀"`）：placeholder `例如 lsap-linux-x86_64`，提示：最终产物命名为 `<前缀>-<版本>.tar.gz`。
    - **常用选项**：
      - `受保护目录（安装不覆盖、默认跳过备份）`（`preservePaths`，`aria-label="linux 受保护目录"`）：`Select mode="tags"`，placeholder `默认：data, logs`，提示：留空默认保护 `data` 与 `logs`；重装时保留已有目录内容。
    - **折叠面板 · `高级与兼容设置`**（默认收起）：
      - 简明提示：常规配置文件请在保存后前往「配置文件」页签在线维护；以下仅用于兼容历史磁盘模板或补充元信息。
      - `运行方式（可选）`（`config.runtime`，`aria-label="linux 运行方式"`）：`Select`（`allowClear`，支持预设 `docker-compose` / `docker` / `systemd`，兼容已有任意自定义值），提示：产品级运行方式说明；实际服务编排以步骤 4「工作负载」为准。
      - `磁盘打包模板映射（历史兼容）`：保留现有列表查看、编辑、删除与新增行交互（`aria-label` 与既有行为保持兼容）。
  - **Windows 面板字段分层**：
    - **核心必填**（`.vela-form-grid` 两列）：
      - `默认安装目录`（**必填**，`aria-label="windows 默认安装目录"`）：placeholder `例如 C:\Program Files\LSAP`，提示：Windows 安装向导默认安装路径。
      - `安装包前缀`（**必填**，`aria-label="windows 安装包前缀"`）：placeholder `例如 lsap-windows-x64-setup`，提示：最终产物命名为 `<前缀>-<版本>.exe`。
      - `安装器类型`（**必填**，`aria-label="windows 安装器类型"`）：`Select`（`Inno Setup（默认）` / `NSIS（makensis）`），提示：未在「配置文件」中自定义 `setup.iss`/`setup.nsi` 时，构建将按此引擎自动生成标准安装脚本。
    - **折叠面板 1 · `安装包元数据与图标（选填）`**（默认收起，全宽 `.vela-form-grid` 两列排版）：
      - 完整保留 `appName`、`appId`、`publisher`、`publisherUrl`、`copyright`、`description`、`licenseFile`、`iconUploadId`（`.ico` 上传与非 `.ico` 拦截）、`iconPath`，保留既有 `aria-label` 契约。
    - **折叠面板 2 · `高级与兼容设置（磁盘模板映射）`**（默认收起）：
      - 简明提示：未配置 `setup.iss` / `setup.nsi` 时将自动生成标准脚本；如需自定义，建议保存后在「配置文件」页签在线维护。以下仅保留历史磁盘模板兜底映射。

### Step 2：`组件来源`
- 顶部一行紧凑提示：产品至少需要定义 1 个组件（如容器镜像、数据库包、二进制或授权文件）；如某组件仅限单平台生效，可在组件「配置」抽屉中指定适用平台。
- 若存在「组件声明了已停用平台」的冲突项，在顶部给出具体组件 ID 列表提示，方便直接点击对应组件「配置」修正。
- 复用 `ManifestComponentSources` 表格与新增/配置抽屉。

### Step 3：`工作负载与默认配置`
- 顶部一行紧凑提示：可选步骤；如产品无需自动生成 Docker Compose 或 systemd 服务单元，可直接点击「保存产品配置」。
- 上半区：复用 `AdvancedWorkloadEditor`。
- 下半区：复用低频折叠面板「默认运行时配置（端口 / 客户 / 密码策略 / 功能模块）」（默认收起）。

---

## 3. 前端实时校验规则（`studio/src/lib/productDraftValidation.ts`）

对照 `conductor/internal/manifest/validator.go` 核心必填约束，提供纯函数 `validateProductDraft(manifest: Product | null)`，返回结构化问题数组 `ProductDraftIssue[]`：

```ts
export interface ProductDraftIssue {
  id: string;
  step: 0 | 1 | 2 | 3;
  target?: string;
  message: string;
}
```

校验条目：
1. `!manifest.name?.trim()` → `step: 0`，提示「请填写产品名称」。
2. `!manifest.profiles?.filter((v) => v.trim()).length` → `step: 0`，提示「请至少保留一个可用环境（profiles）」。
3. `!manifest.versions?.filter((v) => v.trim()).length` → `step: 0`，提示「请至少保留一个预设版本（versions）」。
4. `targets.length === 0` → `step: 1`，提示「请至少启用一个目标平台（Linux 或 Windows）」。
5. 对每个已启用 `target`：
   - `!manifest.targetConfig?.[target]?.installDir?.trim()` → `step: 1, target`，提示「`<平台>` 缺少默认安装目录」。
   - `!manifest.targetConfig?.[target]?.packageName?.trim()` → `step: 1, target`，提示「`<平台>` 缺少安装包前缀」。
6. `components.length === 0 && artifacts.length === 0` → `step: 2`，提示「请至少定义一个组件来源」。
7. 对每个 `component`：若 `component.targets` 包含不在 `targets` 中的平台 → `step: 2`，提示「组件 `<id>` 绑定了未启用的平台（`<invalid>`），请更新其适用平台」。

**交互行为**：
- 存在 `issues` 时，在向导顶部以 `InlineNotice`（`inline`, `tone="warning"`）展示缺失/冲突项数量与列表，每项提供轻量定位按钮（Ant Design `Button type="link" size="small"`）一键跳转至对应 `step`（以及对应的 `activeTarget`）。
- 表单未保存直接点击「保存产品配置」时：若存在 `issues`，不触发无效 PUT 请求，直接跳转到首个未完成项对应步骤/平台并展开提示；「配置预检（Dry-Run）」只要 JSON 语法合法始终允许执行，以便核对服务端完整规则。

---

## 4. UI 质量门禁与兼容要求

1. **严格遵守 `scripts/ui_quality_gate.py`**：
   - 仅使用 Ant Design 5 组件与 `@ant-design/icons`；禁止新增原生 `<button>` / `<select>` / `<textarea>` / 非 file `<input>`；
   - 禁止 `<Divider>` / `<hr>`、`<Alert type="error">`、超预算 `<Alert type="info">`；
   - 禁止在 `studio/src/theme/` 之外硬编码 hex/rgb 颜色或裸 `px` 字号；
   - 禁止新增方向性 CSS 边框（`border-top/bottom/left/right`）以避免触及 22 条预算上限。
2. **向后兼容**：
   - 保持既有 `aria-label` 与测试语义稳定；因编辑态变为 4 步向导且单平台切换，需同步更新受影响的既有单元/E2E 测试用例（如 `ManifestTargetAndDefaultsEditor.test.tsx`、`ManifestWorkspaceEditors.test.tsx`、`p0-dual-target.spec.ts`、`dashboard.spec.ts`、`ui-acceptance.spec.ts`），并补充覆盖新交互（平台切换、平台增删暂存恢复、缺项定位跳转、高级折叠区）的测试。

---

## 5. 验证命令清单

- `python scripts/ui_quality_gate.py --json`
- `npm --prefix studio run typecheck`
- `npm --prefix studio test`
- `npm --prefix studio run build`
- Playwright E2E（桌面 + 手机）：`npx --prefix studio playwright test tests/e2e/p0-dual-target.spec.ts tests/e2e/ui-acceptance.spec.ts tests/e2e/dashboard.spec.ts`
