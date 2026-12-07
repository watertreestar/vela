# Vela 控制面自助化、lsapctl 生产补强与实机真构建需求文档（精简版 · 给人看）

> **文档角色**：需求对齐与验收权威摘要（面向产品、研发、运维与测试）  
> **配套详细规范**：[self-service-and-runtime-hardening.ai-spec.md](file:///C:/Users/Administrator/gearlic/vela/docs/requirements/self-service-and-runtime-hardening.ai-spec.md)  
> **创建日期**：2026-12-07

---

## 一、核心目标

在 Milestone MVP（交付外环）与 Studio 统一界面基础上，补齐最后两段高频可用性闭环，使团队可以在 Web 控制台全程自助完成产品配置、组件构建策略管理与真实打包安装，不再依赖手工修改服务器配置文件或 `DRY_RUN` 演示模式：

1. **阶段 1：控制面自助化补齐**
   - **独立托管组件构建策略（ComponentBuildPolicy）**：管理员可在 Web 控制台直接配置允许发起组件构建的 GitLab 代码源、项目、分支/标签规则（glob）、组件 ID、目标平台与变量键白名单，持久化至 PostgreSQL / JSONStore 并热生效；未保存托管策略时自动兼容兜底启动变量 `GITLAB_AUTOMATION_RULES_JSON`，**不改动既有 Webhook 静态联动规则**。
   - **新建产品定义（Create Product）**：`admin` 与 `operator` 可在「产品配置」页通过结构化 Drawer 新建产品定义，支持「空白结构化配置」或「克隆已有产品」两种方式；严格防重名、防路径穿越，暂不提供物理删除（保护历史构建与发布单关联）。
2. **阶段 2：`lsapctl` 生产补强与 `ubuntu-a` 实机真构建落地**
   - **`lsapctl status --json` 单一合法 JSON 输出**：修复当前 `--json` 混杂纯文本的问题，统一输出单一结构化 JSON 对象，覆盖 `doctor` 结论及全部所选工作负载状态。
   - **`lsapctl restore` 安全恢复命令**：支持列出历史备份或按 `--backup <path>` 恢复安装目录与 systemd unit；恢复前自动停止对应工作负载并对当前目录执行二次安全备份（防止恢复中途失败丢失现场），支持 `--dry-run` 与 `--yes`。
   - **`ubuntu-a` 实机真构建切换**：在 `ubuntu-a` 隔离部署受控单节点 Nomad（Docker driver）与预构建 Vela Linux Runner 镜像，将 `vela-collab` 切为 `DRY_RUN=false`（不干扰 `*:8081` 及既有容器），实测完整 Linux 候选包 `.tar.gz` 构建与 `lsapctl doctor / install / status --json / restore / uninstall` 全链路。

---

## 二、已确认的 4 项核心业务决策

| # | 决策主题 | 已确认口径 |
|---|---|---|
| **1** | 组件构建策略托管边界 | 独立托管组件构建策略（`PUT /api/component-build-policy`），持久化至存储层；未托管时兼容兜底 `GITLAB_AUTOMATION_RULES_JSON`，不改动既有 Webhook 静态联动规则。 |
| **2** | 新建产品权限与删除边界 | `admin` 与 `operator` 均可新建产品（与修改产品配置权限一致），支持空白配置或克隆已有产品，暂不做物理删除以保护历史构建与发布单关联。 |
| **3** | `lsapctl` 恢复与状态契约 | `status --json` 输出单一合法 JSON；`restore` 恢复前自动停止工作负载并对当前目录做二次安全备份。 |
| **4** | `ubuntu-a` 真构建切换 | 在 `ubuntu-a` 部署受控单节点 Nomad + 预构建 Linux Runner 镜像，将 `vela-collab` 切换为 `DRY_RUN=false` 并执行一次真实 Linux 打包与 `lsapctl` 实装验证。 |

---

## 三、核心业务流程图

```mermaid
flowchart LR
  subgraph S1["阶段 1：控制面自助化"]
    P1["Admin 打开「管理构建策略」Drawer\n选择 GitLab 代码源 / 项目 / 分支规则 / 组件 / 平台"] --> P2["PUT /api/component-build-policy\n持久化(PG/JSON) + 审计留痕"]
    P2 --> P3["/storage「构建请求」立即解锁\nQA/Operator 可自助创建组件构建请求"]
    C1["Admin / Operator 打开「新建产品」Drawer\n空白配置或克隆已有产品"] --> C2["POST /api/products\n校验 ID / Schema + 初始修订 + 审计"]
    C2 --> C3["工作台自动切换至新产品继续配置"]
  end

  subgraph S2["阶段 2：lsapctl 补强与 ubuntu-a 真构建"]
    B1["Studio 发起 Linux 候选构建"] --> B2["Conductor (DRY_RUN=false) 提交 Nomad Job"]
    B2 --> B3["Nomad Linux Runner 编译新版 lsapctl\n并产出真实 .tar.gz + sha256"]
    B3 --> B4["隔离目录实测 lsapctl:\ndoctor -> install -> status --json -> restore -> uninstall"]
  end

  S1 --> S2
```

---

## 四、角色权限一览

| 能力 | `admin` | `operator` | `qa` | `product` | `viewer` |
|---|---|---|---|---|---|
| 查看组件构建策略（`GET /api/component-build-policy`） | 允许 | 允许 | 允许 | 拒绝（保持原精确鉴权） | 允许 |
| 修改组件构建策略（`PUT /api/component-build-policy`） | 允许 | 拒绝 | 拒绝 | 拒绝 | 拒绝 |
| 新建产品定义（`POST /api/products`） | 允许 | 允许 | 拒绝 | 拒绝 | 拒绝 |
| 物理删除产品 | 暂不开放 | 暂不开放 | 暂不开放 | 暂不开放 | 暂不开放 |

---

## 五、验收标准

1. **阶段 1 后端**：Go 单元与 `-race` 覆盖 `PUT/GET /api/component-build-policy`（持久化、兜底切换、角色权限、非法 glob/保留变量前缀拒绝、PG/JSONStore 一致）与 `POST /api/products`（空白新建、克隆新建、重名 409、非法 ID/路径穿越 400、非 admin/operator 403、初始修订与审计记录）。
2. **阶段 1 前端**：Vitest + Playwright 验证 `/storage`「管理构建策略」Drawer 与 `/products`「新建产品」Drawer 正常与异常流程，文案全中文、统一 `QA`/`Prod`、通过静态 UI 门禁与无新增 JS 棘轮。
3. **阶段 2 `lsapctl`**：新增 `lsapctl/main_test.go` 覆盖 `status --json` 单一合法 JSON 解析、`restore` 列表/预演/停服/二次安全备份/完整恢复/异常备份拒绝等场景，`go test ./...` 与 `go vet ./...` 全绿。
4. **累计全量门禁**：`python scripts/verify_cli.py check --suite e2e --json` **全部通过（0 warn / 0 fail）**。
5. **`ubuntu-a` 实机验收**：真实产出 Linux `.tar.gz` 并在隔离目录实测 `lsapctl doctor`、`install --yes`、`status --json`（可被 `jq`/`python -m json.tool` 严格解析）、二次安装产生备份、`restore --yes` 恢复并产生预恢复备份、`uninstall --yes` 清理零残留；不干扰 `*:8081` 及既有容器。
