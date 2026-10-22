# 密钥引用管理

Vela 的密钥管理面管理引用，不托管密钥值。Vault KV v2、Nomad Variables、SOPS、文件或环境变量仍是数据面；Vela 保存负责人、用途、外部版本、轮换与到期时间，以及最近一次在线验证的安全状态。

## 能力与边界

- Studio 的“密钥引用”页面支持登记、编辑、启停、删除和在线验证。
- JSON Store 使用权限为 `0600` 的 `secret_references.json`；PostgreSQL 使用 `secret_references` 表。
- viewer/operator/admin 可读；operator/admin 可验证；只有 admin 可修改或删除。
- 在线验证实时调用当前 `SECRET_BACKEND`，只判断结果是否非空。解析值和上游原始错误均不进入响应、数据库、普通日志或审计。
- 创建、更新、验证和删除生成 `secret.reference.*` 审计事件。审计只含引用名、负责人、版本和结果。
- `/metrics` 暴露 `vela_secret_references{state=...}` 聚合 gauge；不使用引用名作为 label，避免泄露并控制基数。密钥治理存储故障不会中断已有构建、Runner 和上传指标，而由 `vela_secret_reference_store_up` 单独表达。
- 管理面会盘点当前 Product Manifest、所有 `profiles`/`customers` 持久化 overlay、仍可执行或重试的 Build，以及 GitLab Provider、Webhook 回调校验和 Webhook 管理凭据引用。任一 overlay 无法读取时 `inventoryComplete=false`；未登记或已停用但仍被使用的引用会令 readiness 为 `not_ready`。
- Build 审批和重试会在改变状态、解析密钥或提交调度器之前执行生产门禁。必需引用未登记、已停用或按治理元数据过期时返回 `409`，Build 保持原状态并写入 `secret.governance.check` 审计。
- 配置为引用的 GitLab Provider 和 webhook 凭据在每次运行时解析、Provider API 调用、流水线触发、状态回写和 Runner 组件代理前执行同一门禁；门禁失败时不会访问 Secret Backend 或 GitLab。

管理面不会创建、更新或删除外部后端中的密钥，也不替代 Vault 的 policy、lease、dynamic secret 或自动轮换能力。删除 Vela 记录不会删除外部密钥；仍被配置、Product、overlay 或可执行 Build 使用的记录不能删除。

## API

| 方法 | 路径 | 最低角色 | 说明 |
|---|---|---|---|
| `GET` | `/api/secret-references` | viewer | 安全元数据列表 |
| `POST` | `/api/secret-references` | admin | 创建治理记录 |
| `GET` | `/api/secret-references/{id}` | viewer | 单条记录 |
| `PUT` | `/api/secret-references/{id}` | admin | 更新、启停和轮换元数据 |
| `DELETE` | `/api/secret-references/{id}` | admin | 仅删除治理记录 |
| `POST` | `/api/secret-references/{id}/verify` | operator | 在线解析验证 |
| `GET` | `/api/secret-references/readiness` | viewer | 聚合就绪状态 |

`secretRef` 必须使用 `secret:<name>` 或 `secret://<name>`。API 会统一保存为 `secret:<name>`；不得把 token、密码或私钥填入该字段。

## 轮换流程

1. 在外部 Secret Backend 写入新版本；不要改 Product Manifest。
2. 在 Vela 更新 `version`、`rotatedAt` 和可选 `expiresAt`。
3. 执行“在线验证”。成功后 `lastSuccessAt` 更新；失败只记录分类状态。
4. 对 GitLab Provider、Webhook 回调和 Project Hooks 管理凭据等每请求重新解析的消费者，新版本无需重启即生效。回调 secret 轮换后在 Studio 对纳管项目执行“校准并轮换密钥”，GitLab Hook 才会写入新值；对构建任务，下一次提交时解析。
5. 通过 `secret.reference.update`、`secret.reference.verify` 和业务访问审计核对轮换结果。

## 告警建议

- `state="failing" > 0`：告警，检查后端权限、网络或引用路径。
- `state="expired" > 0`：告警并阻止依赖该凭据的生产操作。
- `state="expiring" > 0`：30 天内到期预警。
- `state="unchecked" > 0`：新建或修改引用后尚未完成在线验证。
- `state="stale" > 0`：最近一次成功验证已超过 7 天，需要重新验证。
- `state="unmanaged" > 0` 或 `state="disabled_in_use" > 0`：实际使用与治理清单不一致，需登记或修正启停状态。
- `vela_secret_reference_store_up == 0`、`vela_secret_reference_inventory_up == 0` 或 `vela_secret_reference_backend_enabled == 0`：治理存储、使用清单或解析后端不可用。

仓库中的 `infra/prometheus/vela-rules.yml` 已提供 failure、expired、验证陈旧、清单漂移与治理子系统不可用告警规则。

聚合 readiness 在存在失败、过期、未登记、已停用仍在使用、清单不完整或 Resolver 未接入时为 `not_ready`；存在未验证、验证超过 7 天或即将到期记录时为 `degraded`。`expiresAt` 是人工维护的治理元数据，不是从厂商 Secret Backend 读取的租约。该信号不替代具体业务调用的实时失败处理。
