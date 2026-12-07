# Vela 控制面自助化、lsapctl 生产补强与实机真构建需求规范（详细版 · AI/研发执行契约）

> **配套精简版**：[self-service-and-runtime-hardening.human.md](file:///C:/Users/Administrator/gearlic/vela/docs/requirements/self-service-and-runtime-hardening.human.md)  
> **生效日期**：2026-12-07

---

## 模块 1：独立托管组件构建策略（ComponentBuildPolicy）

### 1.1 域模型（`conductor/internal/domain/types.go`）

```go
type ComponentBuildPolicy struct {
	ProviderID   string   `json:"providerId"`
	Project      string   `json:"project"`
	Refs         []string `json:"refs"`
	ComponentIDs []string `json:"componentIds"`
	Platforms    []string `json:"platforms"`
	VariableKeys []string `json:"variableKeys,omitempty"`
}

type ComponentBuildPolicySettings struct {
	Origin    string                 `json:"origin,omitempty"` // "managed" | "bootstrap"
	Policies  []ComponentBuildPolicy `json:"policies"`
	UpdatedAt time.Time              `json:"updatedAt,omitempty"`
}
```

### 1.2 存储契约（`conductor/internal/store`）

- `Store` 接口新增：
  - `ReadComponentBuildPolicySettings() (domain.ComponentBuildPolicySettings, bool, error)`
  - `WriteComponentBuildPolicySettings(settings domain.ComponentBuildPolicySettings) error`
- **JSONStore**：沿用原子设置文件 `component-build-policy.json`（与 `gitlab-provider-settings.json` 同目录、同写临时文件后原子 rename 模式）。
- **PostgresStore**：沿用 `system_settings` 表，固定 key `component_build_policy`（`insert ... on conflict (key) do update`），不新增 SQL 表。

### 1.3 读取优先级与兜底逻辑（向后兼容）

- `effectiveComponentBuildPolicies() ([]domain.ComponentBuildPolicy, string, error)`：
  1. 从 `s.store.ReadComponentBuildPolicySettings()` 读取；若 `found == true`（存在已托管记录，包括管理员显式保存空数组 `[]` 禁用全部策略），直接使用 `settings.Policies`，`origin = "managed"`。
  2. 若 `found == false`（从未托管保存），回退读取启动配置 `s.gitLabAutomationRules` 中满足 `rule.AllowTrigger && len(rule.ComponentIDs) > 0 && len(rule.Platforms) > 0` 的条目，`origin = "bootstrap"`。
- **隔离边界**：`s.gitLabAutomationRules` 仍继续服务于 `gitlab_integration.go` 的 Webhook 回调与旧事件规则，`PUT /api/component-build-policy` **不修改**静态 Webhook 规则。
- `componentRequestAllowed(input, project)` 改为读取 `effectiveComponentBuildPolicies()` 进行准入校验。

### 1.4 HTTP API 契约

1. **`GET /api/component-build-policy`**（保留现有响应形态，零破坏兼容）
   - 权限：保持既有 `withAuthExact(..., roleViewer, roleQA, roleOperator, roleAdmin)`。
   - 响应：`200 OK`，JSON 数组 `[]ComponentBuildPolicy`（与既有前端/测试契约 100% 兼容）。
   - 同时响应头附带 `X-Vela-Policy-Origin: managed|bootstrap`（可选提示，不破坏既有 JSON 数组消费方）。
2. **`PUT /api/component-build-policy`**
   - 权限：`withAuthExact(..., roleAdmin)`（仅 `admin` 可写；`operator`/`qa`/`product`/`viewer` 返回 `403`）。
   - 请求体：允许 JSON 数组 `[]ComponentBuildPolicy` 或对象 `{"policies": [...]}`（严格校验未知字段，拒绝多值/超 1 MiB）。
   - 校验规则（任一项失败返回 `400 VALIDATION_INVALID_REQUEST`）：
     - 策略总数上限 `<= 200`；
     - 每条策略必填 `providerId`、`project`、`refs`（1..50）、`componentIds`（1..100）、`platforms`（1..20）；
     - 全部字段去首尾空白，拒绝空串、超 200 字符、含 `\x00`/`\r`/`\n`；
     - 每个 `ref` 必须通过 `path.Match(pattern, "")` 语法校验（拒绝非法 glob 如 `[`）；
     - 每个 `variableKey` 拒绝空串、拒绝以 `VELA_` 或 `CI_` 开头（与 `componentRequestAllowed` 安全边界一致），数量 `<= 50`；
     - 同一 `(providerId, project)` 允许存在多条策略或自动去重字段，但不允许完全重复的策略条目。
   - 持久化与审计：写入 `origin="managed"`, `updatedAt=now`；记录审计事件 `action="settings.component_build_policy.update"`, `resourceType="system_setting"`, `resourceId="component-build-policy"`, `status="success"`。
   - 响应：`200 OK`，返回保存后的 `[]ComponentBuildPolicy` 数组。

### 1.5 Studio UI 契约（`studio/src/components/ComponentDeliveryPage.tsx`）

- 在 `/storage` → 「构建请求」页签工具栏中，当 `canManage === true`（`admin`）时展示次按钮「管理构建策略」（非 `admin` 不显示写入口，遵循最小权限原则）。
- 点击「管理构建策略」打开右侧 `Drawer`（宽度 `680px`，`destroyOnHidden`）：
  - 展示当前全部策略卡片列表，支持「添加策略」与「移除」；
  - 每条策略字段：
    - 「GitLab 代码源」`Select`（加载已启用的 GitLab 代码源列表，也兼容保留手工值）；
    - 「项目」`Select`（支持从当前代码源项目目录搜索选择，也可手动输入路径或数字 ID）；
    - 「允许触发的分支 / 标签（支持通配符）」`Select mode="tags"`（如 `main`, `release/*`）；
    - 「允许产出的组件 ID」`Select mode="tags"`；
    - 「允许的目标平台」`Select mode="tags"`（预设建议 `linux`, `windows`, `linux/amd64`, `linux/arm64`）；
    - 「允许传递的变量键（可选）」`Select mode="tags"`（前端提示禁止 `VELA_` / `CI_` 前缀）；
  - 底部「保存策略」提交 `PUT /api/component-build-policy`，成功后关闭 Drawer、立即刷新策略列表与「创建构建请求」按钮状态（无需刷新页面）。
- 全部控件使用 Ant Design 5 + 语义 Token，遵循 `ui_quality_gate.py`。

---

## 模块 2：新建产品定义（Create Product）

### 2.1 HTTP API 契约

- **`POST /api/products`**
  - 权限：`withAuth(..., roleOperator, roleAdmin)`（与 `PUT /api/products/{id}/manifest` 保持完全一致；`qa`/`product`/`viewer` 返回 `403`）。
  - 请求体（`createProductRequest`，严格 `DisallowUnknownFields`）：
    ```json
    {
      "id": "demo-app",
      "name": "示例应用",
      "description": "可选说明",
      "targets": ["linux"],
      "profiles": ["qa", "prod"],
      "versions": ["1.0.0"],
      "candidateApprovalRequired": false,
      "installDirs": {
        "linux": "/opt/demo-app",
        "windows": "C:\\Program Files\\DemoApp"
      },
      "cloneFromProductId": ""
    }
    ```
    （也支持直接传完整 `manifest` 字段用于高级创建，或通过结构化字段生成最小合法 Manifest。）
  - 校验规则：
    - `id` 必填，匹配正则 `^[a-z0-9][a-z0-9._-]{1,63}$`（禁止大写、空格、`/`、`\`、`..`，彻底杜绝路径穿越）；
    - 查重：若 `s.store.ReadProduct(id)` 已存在，返回 `409 PRODUCT_ALREADY_EXISTS`；
    - `name` 必填（1..120 字符）；
    - 若指定 `cloneFromProductId`：必须存在，否则返回 `404`；读取源产品 Manifest，替换 `id`、`name`、`description`（若提供），保留源产品的 `targets`/`targetConfig`/`profiles`/`components`/`workloads`/`config`，同时复制源产品磁盘模板目录（若源产品在 JSONStore/磁盘下存在 `templates/` 则安全复制到目标目录，或保持逻辑引用）；
    - 若未指定 `cloneFromProductId`：要求 `targets` 非空（仅允许 `linux`/`windows`），`profiles` 默认 `["qa", "prod"]`，`versions` 默认 `["1.0.0"]`，生成包含合法 `targetConfig`、`components: []`、`workloads: []`、`config` 默认值的最小 Manifest；
    - 写入前必须通过 `manifestvalidator.ValidateProduct(raw)` 校验，失败返回 `400 MANIFEST_SCHEMA_INVALID`。
  - 持久化与审计：
    - 通过 `Store.CreateProduct(id, raw)` 原子创建（JSONStore 在互斥锁下先检查 `product.json` 不存在再写入；PostgresStore 使用 `insert into products ... on conflict (id) do nothing` 判断 `RowsAffected()==0` 返回 `409 PRODUCT_ALREADY_EXISTS`，避免并发竞态覆盖已有产品），并自动写入首条 `manifest_revisions`（summary `"product created"`）。
    - 记录审计事件：`action="product.create"`, `resourceType="product"`, `resourceId=product.ID`, `productId=product.ID`, `status="success"`。
  - 响应：`201 Created`，返回创建后的 `domain.Product`。
  - **不做物理删除**：本期不暴露 `DELETE /api/products/{id}`。

### 2.2 Studio UI 契约（`studio/src/App.tsx`）

- 在 `/products`（「产品配置」工作台）顶部工具栏右侧增加「新建产品」按钮（使用 `GuardedButton` 受 `manifest.write` 权限控制，即 `admin` / `operator` 可用，`qa`/`product`/`viewer` 禁用）。
- 点击打开「新建产品」`Drawer`（宽度 `560px`，`destroyOnHidden`）：
  - 「创建方式」`Radio.Group`：`空白配置` / `克隆已有产品`；
  - 选「克隆已有产品」时显示「源产品」`Select`；
  - 「产品标识（ID）」`Input`（提示仅小写字母、数字、点、下划线与短横线，如 `edge-gateway`）；
  - 「产品名称」`Input`；
  - 「产品描述（可选）」`Input`；
  - 「空白配置」模式下显示：
    - 「目标平台」`Select mode="multiple"`（`Linux` / `Windows`）；
    - 「目标环境」`Select mode="tags"`（默认 `qa`、`prod`，展示为 `测试环境（QA）` / `生产环境（Prod）`）；
    - 「默认版本」`Input`（默认 `1.0.0`）；
    - 按已选平台显示「Linux 默认安装目录」/「Windows 默认安装目录」；
    - 「候选构建需要审批」`Switch`（默认关闭）。
  - 提交成功后：刷新产品列表，自动 `selectProduct(created)` 切换至新建产品，弹出成功提示并关闭 Drawer。

---

## 模块 3：`lsapctl` 生产补强（`lsapctl/`）

### 3.1 `status --json` 单一合法 JSON 契约

- 输出结构（`schemaVersion: "lsapctl.status/v1"`）：
  ```json
  {
    "schemaVersion": "lsapctl.status/v1",
    "ok": true,
    "productId": "lsap",
    "version": "1.0.0",
    "buildId": "build-xxx",
    "installDir": "/opt/lsap",
    "doctor": {
      "ok": true,
      "checks": []
    },
    "workloads": [
      {
        "id": "location-guard",
        "runtime": "docker",
        "target": "location-guard",
        "state": "running",
        "detail": "..."
      }
    ]
  }
  ```
- 关键约束：
  - 传入 `--json` 时，stdout **只能输出上述单一 JSON 对象**，严禁混杂任何表格、标题、spinner 或 `systemctl`/`docker` 原始输出。
  - 采集状态规则：
    - `systemd` 工作负载：通过 `systemctl is-active <unit>`（及 `systemctl show --property=ActiveState,SubState`）获取状态（`active`→`running`、`inactive`→`stopped`、`failed`→`failed`，其它原样或 `unknown`）；`--dry-run` 时返回 `state: "dry-run"` 不调用外部命令。
    - `docker` 工作负载：通过 `docker compose -f <file> ps --format json <service>`（兼容 JSON 行或 JSON 数组，解析 `State`/`Status`；若无容器则返回 `stopped`）；`--dry-run` 时返回 `state: "dry-run"`。
  - `ok` 为 `doctor.ok` 且所有选定工作负载状态不是 `failed`/`error`（或无采集报错）。

### 3.2 `restore` 子命令契约

- 命令形式：
  - `lsapctl restore --list [--backup-dir <dir>] [--json]`：按时间倒序列出可用备份快照（仅限 `<backupDir>/<installDirName>-*` 且包含有效 `rendered/lsapctl-runtime.json` 的目录）。
  - `lsapctl restore [--backup <path>] [--install-dir <dir>] [--backup-dir <dir>] [--yes] [--dry-run] [--json]`：
    - 未传 `--backup` 时自动选择最新一条有效备份；若无可用备份返回明确错误（退出码非 0）。
    - **安全校验**：
      - 校验目标备份目录存在、是目录且包含合法 `rendered/lsapctl-runtime.json`（校验 `schemaVersion == "lsapctl.runtime/v1"`）；
      - 校验备份路径与 `installDir` 不互相包含、且不等于 `/` 等危险根目录。
    - **权限边界**：与 `install` 一致，需要 root 权限（Linux 非 root 且未设 `--no-elevate` 时提示/自动 `sudo` 提权；`--list` 无需 root）。
    - **执行步骤（严格顺序）**：
      1. 二次确认（未设 `--yes` 且非 `--dry-run` 时交互确认）；
      2. 自动停止当前工作负载（若当前 `installDir` 存在且含有效 manifest 且有工作负载，停止 systemd / docker 工作负载；若某服务本就未运行则容错继续，不中断恢复）；
      3. **二次安全备份**：若当前 `installDir` 存在且非空，将其备份至 `<backupRoot>/<installDirName>-pre-restore-YYYYMMDD-HHMMSS`（防止恢复失败丢失现场）；
      4. 原子/安全替换目录内容（清空目标 `installDir` 并从选定备份完整复制回 `installDir`）；
      5. 若恢复后的 manifest 含 `systemd` 工作负载，重新复制 `systemd/*.service` 至 `/etc/systemd/system` 并执行 `systemctl daemon-reload` + `enable`；
      6. `--json` 模式下输出单一合法 `RestoreResult` JSON（包含 `ok`、`restoredFrom`、`installDir`、`preRestoreBackup`、`dryRun`）。

### 3.3 `lsapctl` 单元测试契约（`lsapctl/main_test.go`）

- 提取外部命令执行与系统探测依赖为可注入函数变量（保持最小改动，不破坏既有 CLI 行为），编写覆盖以下场景的 Go 单元测试：
  1. `status --json` 在 `docker` + `systemd` 混合工作负载下输出严格单一合法 JSON（验证 `json.Unmarshal` 成功、无冗余文本、正确映射 running/stopped/failed）；
  2. `restore --list --json` 正确过滤有效备份并按时间倒序排列；
  3. `restore` 正常恢复流程：验证先停服、生成 `pre-restore-*` 二次安全备份、完整恢复旧版本文件并保留预恢复快照；
  4. `restore` 异常边界：缺失备份、非法/无 runtime manifest 的备份目录、目标为根目录 `/` 或与备份路径重叠时必须拒绝且不修改原目录；
  5. `restore --dry-run` 不修改文件系统且不执行停服命令。

---

## 模块 4：`ubuntu-a` 实机真构建切换与验证契约

- 在 `ubuntu-a` 上：
  - 部署受控单节点 Nomad（开启 Docker driver，独立端口/数据目录，**严禁触碰 `*:8081` 及 `vela-gitlab-acceptance`/`vela-artifact-*` 容器**）；
  - 预构建包含 Bun + Docker CLI + Dagger + `lsapctl` 源码的 Vela Linux Runner 镜像（或配置好 Nomad job 所需模板参数与凭据）；
  - 升级 `/home/airocov/vela-collab/bin/conductor` 与 `/home/airocov/vela-collab/studio-dist` 至本轮最新版本；
  - 将 `vela.env` 切换为 `DRY_RUN=false` 并配置 `NOMAD_ADDR` / ACL 最小权限 Token / Linux Runner 镜像，重启服务并验证健康；
  - 在 `http://192.168.1.1:18080` 实测：
    1. 管理员配置组件构建策略 + 新建测试产品或使用受控测试产品；
    2. 发起一次真实 Linux 候选构建，Nomad 调度 Linux Runner 产出真实 `.tar.gz` 与 `.sha256` 并上传至 RustFS 输出桶；
    3. 下载 `.tar.gz` 到 `ubuntu-a` 临时隔离目录 `/tmp/vela-lsapctl-live-*`，解压并执行 `lsapctl doctor`、`install --install-dir /tmp/vela-lsapctl-live-install --yes`、`status --json`（校验合法 JSON）、二次安装产生备份、`restore --yes`（校验恢复旧内容且产生 `pre-restore-*` 备份）、`uninstall --yes`，最后彻底清理临时测试目录。
