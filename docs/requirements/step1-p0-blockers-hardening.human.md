# Step 1 · P0 阻塞项止血与安全加固 — 需求文档（精简版 · 给人看）

> **文档角色**：需求对齐与验收权威摘要（面向产品、研发、运维与测试）
> **配套详细规范**：[step1-p0-blockers-hardening.ai-spec.md](./step1-p0-blockers-hardening.ai-spec.md)
> **所属阶段**：Milestone MVP · 质量与安全止血（Step 1）
> **创建日期**：2026-12-12

---

## 一、目标与边界

集中修复当前主干已核实的 **7 项 P0 阻塞缺陷** 并恢复工作区基线整洁，确保：
- 静态质量门禁重新全绿；
- 数据库与目标机运行期数据在重启或回滚时零丢失；
- 消除配置层命令执行、SSRF 令牌外泄、目录穿越与公开接口锁表风险；
- 补齐本地账号修改密码与首次/重置后强制改密的安全闭环。

**本轮明确不做（边界）**：
- 不重写发布单/回滚/Hold 的 PostgreSQL 写路径事务（留待后续独立 Phase 做细粒度行锁重构）；
- 不顺手重构无关页面（如拆分 `App.tsx`）、不新增第三方依赖、不修改历史已发布构建字节或 `BuildLock`；
- 不删除或提交本地未跟踪的 `docs/ci-trust-chain-and-super-agent.md`；
- 不触发真实对外发布或外部通知。

---

## 二、已确认的 5 项核心决策

| # | 决策主题 | 已确认口径 |
|---|---|---|
| **1** | Secret Backend 动态配置边界（P0-5） | **方案 A（严格受信边界）**：`sopsCommand` 仅允许服务端启动配置值或字面量 `"sops"`；`vaultAddr`/`nomadAddr` 仅允许与启动配置同源（`scheme + host + port` 一致），API 只调命名空间/挂载/字段等非地址元数据；`secretFile`/`sopsFile` 仅允许位于启动配置路径或显式白名单目录内；所有外部探测增加强制超时。 |
| **2** | `mustChangePassword` 执行强度（P0-6） | **方案 A（前后端硬强制）**：后端除登录态查询、改密、登出、公开认证配置与健康检查外，对 `mustChangePassword=true` 的本地会话一律返回 `403 AUTH_PASSWORD_CHANGE_REQUIRED`；前端登录后弹出不可关闭的改密弹窗（仅允许改密或退出登录），改密成功后换发新会话放行。 |
| **3** | `ReleaseTransaction` 改造深度（P0-7） | **方案 A（最小切开只读路径）**：本轮将发布单读接口、通道指针读接口、通道策略读接口、公开/受控通道分发端点及密钥治理策略扫描全部迁出 `ReleaseTransaction`，改为无表锁精准查询；写事务保持现状。 |
| **4** | 工作区基线整理 | 将 `.env.example`、`docs/api.md`、`docs/openapi.yaml` 恢复为仓库 LF 干净状态；保留本地未跟踪的 `docs/ci-trust-chain-and-super-agent.md` 不动。 |
| **5** | 验收节奏与环境 | 本机先跑单元测试与累计自动化门禁（`static` / `unit` / `e2e`）；涉及 PostgreSQL 与真实部署路径的 live 验收统一在 `ubuntu-a` 受控隔离环境复核。 |

---

## 三、7 项 P0 修复摘要与业务规则

1. **P0-1 · Studio 构建运行图合规**：将 [`BuildExecutionGraph.tsx`](../../studio/src/components/BuildExecutionGraph.tsx) 中的原生 `<button>` 替换为 Ant Design 控件，保持折返布局、详情弹窗、无障碍语义与运行中动效不变，恢复 `ui_quality_gate.py` 10/10 全绿。
2. **P0-2 · PG 启动保护已编辑的产品定义**：`PostgresStore.seedProducts` 改为 `ON CONFLICT (id) DO NOTHING`，首次空库仍从磁盘播种初始产品，后续重启绝不覆盖数据库中已保存的 Manifest 修改。
3. **P0-3 · Overlay 路径穿越防护**：Overlay 列表/读取/写入接口与存储层双重校验 `productID` 合法性，并使用 `os.OpenRoot` 将文件访问严格限制在 `productsDir` 根内，拒绝 `..`、斜杠与非法字符。
4. **P0-4 · `lsapctl restore` 保护运行期数据目录**：回滚清理与拷贝目标目录时，若待恢复备份中**不包含**受保护路径（如默认未带 `--backup-data` 生成的备份不含 `data`/`logs`），则跳过清理并保留目标目录现存的运行期数据；仅当备份内实际包含该路径时才覆盖恢复。回滚前 `pre-restore` 安全备份保持生成。
5. **P0-5 · Secret Backend 安全边界**：在服务端 `secret.Manager` 与 API 层强制拦截非法 `sopsCommand`、跨源 `vaultAddr`/`nomadAddr` 及越界 `secretFile`/`sopsFile`；HTTP 客户端强制设置 10 秒超时；Studio「安全设置」同步展示锁定字段只读态与说明，不再误导管理员去修改受启动信任根约束的命令与端点源。
6. **P0-6 · 改密 401 修复与强制改密闭环**：
   - 修复前端 401 自动登出豁免路径（`/api/auth/change-password`），输错旧密码仅弹窗报错，不清除登录态、不丢弃未保存草稿；
   - 本地账号被标记 `mustChangePassword=true` 后，后端对非豁免 API 返回 `403 AUTH_PASSWORD_CHANGE_REQUIRED`；前端登录、刷新（通过 `/api/auth/me`）或遇该错误码时弹出强制改密弹窗，仅允许完成改密或退出登录。
7. **P0-7 · 只读与公开通道去全表锁**：`PostgresStore` 与 `JSONStore` 为发布单、通道指针及通道访问策略提供无 `LOCK TABLE` 的只读查询方法；公开/受控通道端点 `GET /api/releases/{productId}/{target}/{channel}/latest` 与 `/download` 先按无锁策略完成鉴权，再读取单条指针与对应发布单，消除未鉴权锁表 DoS 风险。

---

## 四、角色权限矩阵（本轮受影响面）

| 能力 / 场景 | 匿名 | Viewer | Product | QA | Operator | Admin | Runner |
|---|---|---|---|---|---|---|---|
| 查看构建运行图（P0-1） | ✗ | ✓ | ✓ | ✓ | ✓ | ✓ | ✗ |
| 读取 / 修改产品 Overlay（P0-3） | ✗ | 只读 | 只读 | 只读 | 读写 | 读写 | ✗ |
| 读取 / 测试 / 保存 Secret Backend（P0-5） | ✗ | 只读 | 只读 | 只读 | 只读 | 读写（受信边界内） | ✗ |
| 修改本人密码（P0-6，仅本地账号） | ✗ | ✓ | ✓ | ✓ | ✓ | ✓ | ✗ |
| `mustChangePassword=true` 访问普通业务 API（P0-6） | — | 403 | 403 | 403 | 403 | 403 | — |
| 公开/Token/平台读取通道最新与下载（P0-7） | 按通道策略 | 按通道策略 | 按通道策略 | 按通道策略 | 按通道策略 | 按通道策略 | 403 |

---

## 五、小步拆分与验收清单

```mermaid
flowchart LR
  A["Sub-step 1A<br/>工作区 CRLF 恢复<br/>+ P0-1 运行图合规"] --> B["Sub-step 1B<br/>P0-2 PG 种子保护<br/>+ P0-3 Overlay 防穿越<br/>+ P0-4 lsapctl 数据保护"]
  B --> C["Sub-step 1C<br/>P0-5 Secret 受信边界<br/>+ P0-6 改密与强改密闭环"]
  C --> D["Sub-step 1D<br/>P0-7 只读与公开通道去锁<br/>+ 全仓 e2e 门禁<br/>+ ubuntu-a 隔离验收"]
```

- **Sub-step 1A**：恢复 3 个文件 LF 换行（不动 `ci-trust-chain` 文档）+ 修复 `BuildExecutionGraph.tsx` → `verify_cli.py --suite static` 9/9 全绿，运行图 Vitest/Playwright 通过。
- **Sub-step 1B**：实现 P0-2 / P0-3 / P0-4 → `conductor` 与 `lsapctl` `go vet` / `go test -race` 全绿，覆盖「重启不覆盖」「`..` 拦截」「默认回滚保 `data/`」「`--backup-data` 覆盖恢复」。
- **Sub-step 1C**：实现 P0-5 / P0-6（后端 + Studio）→ 非法命令/跨源地址/越界文件拒绝、改密错密码不踢出、强制改密前后端拦截与放行单测全绿。
- **Sub-step 1D**：实现 P0-7 + 全仓累计 `python scripts/verify_cli.py check --suite e2e --json` 全绿；随后在 `ubuntu-a` 隔离 PG18 与部署环境复核 PG 种子保护、无表锁并发读取、强制改密与运行图页面。
