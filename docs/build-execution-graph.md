# 构建运行图与通知编排路线图

## 目标

Vela 的核心链路是受治理的安装包交付，而不是允许任意脚本执行的通用自动化平台。本设计将每次 Build 的真实状态、日志、制品校验和 Release Gate 以可读的节点图呈现，并在后续阶段加入可审计的通知通道与规则。

```text
创建构建 → 审批 → 调度 Runner → Runner 执行 → 生成安装包
  → 上传最终制品 → 上传 checksum → 服务端读回校验
  → Preview 验证 → Release Gate → 发布 Release
```

运行图必须是 **服务端派生、只读、可追溯** 的视图：它不能替代 `BuildLock`、状态机、Release Gate 或审计记录，也不能直接调度 Runner。

## 设计原则

1. **BuildLock 与 Release Gate 是权威来源。** 图中的节点状态仅解释服务端已记录的数据，不允许前端自行放行发布。
2. **稳定节点 ID。** API 节点 ID 固定为 `request`、`approval`、`dispatch`、`runner`、`package`、`artifact`、`checksum`、`verification`、`preview`、`release`、`publish`，前端和自动化工具可安全引用。
3. **状态必须表达不确定性。** 节点可为 `pending`、`running`、`succeeded`、`failed`、`blocked`、`skipped` 或 `canceled`。缺乏证据时不能显示为成功。
4. **敏感信息不进入图。** 图中不能出现 bearer token、execution capability、对象存储凭据、签名私钥、邮件密码或机器人 secret。
5. **连接器只引用 Secret Reference。** 未来钉钉、邮件和 Webhook 节点的 URL、签名 secret、SMTP 密码都必须引用受治理 secret，而不是写入 Manifest、BuildLock、普通日志或 Studio 浏览器状态。

## Phase A：Build Run Graph（已开始）

目标：为现有 Build 提供只读可视化，不改变调度与发布语义。

- 后端提供 `GET /api/builds/{id}/execution-graph`。
- 服务端基于 Build 状态、关键时间戳、已绑定制品、服务端读回校验、Release Gate 和 Runner 日志推导节点状态。
- Studio 的 Build Drawer 新增“运行图”Tab；节点展示状态、摘要、开始/结束时间及截断错误。
- 节点图与现有日志、BuildLock、组件锁定、证据和 Release Gate 并列；日志仍是细节排障的权威记录。
- 初版不支持拖拽、手工改边、任意脚本节点或通过图执行动作。

验收标准：同一 Build 的 API、日志、Release Gate 和运行图不相互矛盾；失败的 Runner、未校验制品、未验证 Preview 与被阻塞的 Gate 都必须以非成功状态展示。

## Phase B：通知通道与规则（进行中）

目标：把已存在的站内通知扩展为可配置、可投递、可审计的外部通知能力。

第一步已开始：Conductor 现在持久化 `NotificationRoutingSettings`，并提供管理员受保护的 `GET/PUT /api/settings/notification-routing` 控制面接口。初始路由模型支持 `webhook` 与 `dingtalk` 类型、事件/严重级别过滤及 Endpoint/签名 Secret Reference。构建通知写入站内 inbox 后会异步匹配启用路由，投递通用 Webhook 或钉钉 Markdown；钉钉签名使用 `timestamp + HMAC-SHA256`，endpoint 与签名 key 都仅从 Secret Reference 解析。每次投递结果写入 `notification.dispatch` 审计事件。Delivery outbox 已将每次路由投递以 `queued`、`sent` 或 `failed` 状态持久化；Delivery 列表 API、自动重试与邮件连接器在后续 Phase B 小节接入。

领域对象：

```text
NotificationChannel  通道：钉钉、邮件、Slack、Teams、Alertmanager、通用 Webhook
NotificationRule     规则：事件 + 过滤条件 + 通道 + 模板
NotificationDelivery 投递：queued / sent / retrying / failed，以及投递证据
```

首期事件包括：构建失败、Runner 调度失败、Preview 已生成、Preview 已验证、Release Gate 阻塞、Release 发布、制品/存储异常。

- **钉钉**：支持机器人 Webhook、可选签名 secret、Markdown/卡片消息及 Build Studio 链接。
- **邮件**：支持 SMTP 或受控邮件 API；收件人可由产品 owner、值班组、触发人或固定组决定。
- **通用 Webhook**：可用于 Alertmanager、Pipewright、Slack/Teams 兼容入口和自建系统。
- 规则可按产品、目标平台、环境、发布通道、事件类型和严重级别过滤。
- 投递应具备幂等键、有限重试、退避、速率限制和审计；失败投递本身会进入站内通知。

验收标准：不能泄漏 secret；规则变更受 RBAC 保护；每次外部投递都可从 Build 或通知记录回溯。

## Phase C：受限的流程节点编排（已开始）

目标：在 Phase A/B 稳定后，允许管理者组合受限、可审计的自动化步骤。

第一步已开始：Conductor 提供版本化的 `AutomationWorkflow` 控制面，支持受限节点、显式边、唯一 `build_trigger` 根节点和 DAG 环检测。该定义当前只保存并审计，尚未替代现有 Build 状态机或自动执行路径。

首期可编排节点：

```text
Build Trigger
Approval Gate
Preview Validation
Release Gate
Notify
Webhook
GitLab Pipeline Trigger
```

不在首期开放的能力：任意 shell、任意 JavaScript、浏览器内保存 token、绕过 Release Gate 的发布路径、未受 Secret Reference 管理的外部请求。

所有可编辑图必须编译为版本化、可审计的声明式规则；一次实际运行必须固定节点定义版本、输入、输出摘要和投递证据。

## API 契约

Phase A 返回 `vela.execution-graph/v1`。节点状态来自服务端已观测事实；`summary` 可以解释推导原因，但不应被客户端视为授权依据。

详见 [API 文档](api.md) 和 [OpenAPI 契约](openapi.yaml)。
