# 站内信体验与多账号已读升级（详细版）

> 需求契约，非实现/测试通过证明。对应[精简版](inbox-multi-reader.human.md)。基线 HEAD `7d94cc3`；部署环境和实际回执均需后续步骤验证。

## 1. 已确认输入与身份

用户确认：按类型的五角色矩阵；本地账号/OIDC/固定角色 Token/`system` 独立身份，其中同角色固定 Token 的使用者共享一个身份；旧全局已读继承为已读；按每位读者 `readAt` 计算保留期，其他人未读不得删除通知。Runner 非人类角色不可访问通知 API。

后端从已验证 principal 导出 reader key，不接收客户端自报 readerId。建议稳定键 `local:<规范化账号或不可变 ID>`、`oidc:<issuer>:<sub>`、`token:<角色>`、`system`，需核查既有身份函数避免角色变更导致迁移；不同 OIDC issuer 相同 sub 不得碰撞，同身份不同 session 应共享已读。不得把 Bearer 原文、用户名明文或密钥写到 URL/日志/前端缓存。当前 `oidc.go` 使用 `oidc:` + sub，后续须补发行方隔离并评估旧会话兼容/迁移；这是设计风险，不得宣称现状已隔离。禁用认证只作为 `system(admin)` 的单一身份，不提供个人独立性。

## 2. 可见性矩阵及接口

| 通知类型/前缀 | viewer | product | qa | operator | admin |
|---|---:|---:|---:|---:|---:|
| `build.*`、`gitlab.pipeline.*`、`automation.node.*` | ✓ | ✓ | ✓ | ✓ | ✓ |
| `product_release.published` | ✓ | ✓ | ✓ | ✓ | ✓ |
| `product_release.pending_final_approval`、`product_release.notification_delivery_failed` | — | — | — | — | ✓ |
| `runner.offline`、`storage.unavailable` | — | — | — | ✓ | ✓ |
| `notification.test`、其他未知/新增类型 | — | — | — | — | ✓ |

精确类型优先于前缀；未映射类型 fail-closed 至 admin，绝不因为 `resourceType` 猜测可见性。既有构建事件包含 `build.scheduler_failed`、`build.preview_ready`、`build.failed`；若新增含敏感数据的构建类型必须在引入时审查矩阵，不自动借宽前缀放行。`GET /api/notifications` 先鉴权、后过滤角色再应用 read/其他筛选与 limit（不可先 limit 再过滤造成漏项）；所有可见的五角色可查询，未认证 401、runner 403。`POST /api/notifications/{id}/read` 对不可见/不存在统一 404 防枚举；`POST /api/notifications/read-all` 只标当前身份可见集合，重复调用幂等，不得影响别人。过滤 `read=read|unread`、type、severity、资源 ID、limit 时保持现有 API 契约和稳定排序；响应的 `readAt` 仅是当前读者的状态，不暴露他人读者键/时间。权限变化即时按当前角色重新计算；读状态仍以身份而非角色持久化。用户不能通过修改查询参数越权。外部 delivery API 权限保持原样，本次不重写其发送语义。

## 3. 双存储、迁移和回收

持久化通知主体与每读者状态分开；同一 `(notificationId, readerKey)` 只能有一条状态。标记已读以服务端 UTC 记时间，重复标记不改变首次 `readAt`，并发事务或原子写保证不丢失；`read-all` 范围由服务端可见集决定。JSONStore 原子写和 PostgresStore 唯一约束/事务都需覆盖重启、并发以及错误回滚。现有 `notifications.read_at`/旧 JSON `readAt` 迁移按规则：旧已读对**所有现在与未来主体**均为已读，旧未读默认未读；既有通知的 ID、创建时间、type、外部 Outbox/投递及审计不可因迁移改写。迁移幂等，先备份可回滚，部署前在受控 PG18 克隆/隔离环境验证旧记录。

个人已读超期的“清理”不能直接删除唯一状态行，否则已读会重新变未读。推荐将超期详细状态压缩为持久、可判定的最小 tombstone（不保留过期时间或其他个人详情），或采取等价的逻辑标记；旧全局已读也需可判定的基线标记。通知仍存在时 tombstone 保持已读，API 对该读者返回非空 `readAt` 或等效兼容表示，筛选语义不变。通知本体若仍有可能由未来账号读取，不得仅根据“所有已知账号已读”清除；本次不引入无法证明安全的整条自动删除策略。管理员显式清理/归档与通知本体最终删除规则不在本次范围，需另立需求；避免无限增长须给出存储量、指标/告警及后续归档决策。`NOTIFICATION_RETENTION_DAYS` 当前默认 90 天；<=0 维持当前禁用清理语义。应测试到期前/刚到期/旧全局已读/未知读者/长期未读及重复清理；清理失败可重试，不影响通知读取。

## 4. 中文内容与 Studio 行为

仅改用户可读标题/正文；保留机器事件类型、ID、错误代码、链接字段和可检索技术上下文。中文通知覆盖真实构建成功/失败、GitLab 终态、自动化节点、发布/终审/路由失败、Runner 离线、存储不可用及测试通知；禁止翻译上游不可控原始日志或改写外部 webhook 协议。对敏感错误信息做与当前 API 一致的脱敏。

Studio 登录成功/切换账号时清空通知列表、已读缓存、已知 ID 与请求计时器；初次成功拉取最近通知作为基线，仅更新角标，不弹历史 toast。页面 `visibilityState === 'visible'` 时以 10–15 秒节拍拉取当前身份通知；隐藏暂停，恢复立即补拉。请求不重叠、响应必须匹配发起时身份和会话代次；失败保留当前 UI 并在后续成功后以原基线去重，不向旧账号弹窗。新通知 ID 才触发右下 Ant Design `notification`，同一轮/短时多条聚合为一条含数量和可达入口的提醒；重复轮询/已读状态更新不再次弹，关闭提示不等于已读，通知仍在中心可见。服务端排序/limit 截断时不得声称未展示的事件已提醒；需明确分页/游标或补拉机制以防超过 50 条丢失（实施方案需在代码和测试中证实）。

通知中心筛选 read/unread、severity、type，计数以当前身份可见的未读为准，不以截断的当前列表误报总数。深链由可信字段映射到 Studio 内路由：buildId → 构建详情、`product_release` → 发布单、`gitlab_pipeline` → 纳管 GitLab 项目、`storage.unavailable` → 存储页、`notification_route`/投递失败 → 通知路由页；被删除资源或没有页面权限时安全回退到可访问页面，不自动打开不可信 `actionUrl`、不跨站。UI 使用当前 React/Ant Design，不增加未获许可依赖；移动端右下提醒不遮挡主要操作。

## 5. 分步验收与安全边界

1. 文档批准后先完成身份/权限与存储契约；Go 单测及 `go test -race ./...` 覆盖五角色、固定 Token 共享、跨账号、OIDC issuer、未认证、旧迁移、状态/清理重启与并发；受控真实 PG18 迁移/重启留证。
2. Studio 类型检查、Vitest 与 Playwright（桌面/手机）覆盖首次基线、可见态轮询、并发/失败/切号、合并与五种深链/安全回退；真实浏览器核查。
3. 执行 `python scripts/verify_cli.py check --suite e2e --json`，逐项写明 static/unit/e2e 结果；独立复审后才受控部署到 `ubuntu-a:/home/airocov/vela-collab`，核验 health、`DRY_RUN=false`、PG18 双账号重启、真实构建中文通知与浏览器行为。不可触碰 `*:8081`、现有 GitLab/RustFS/Astrum/PostgreSQL 容器；敏感值不得出现在回执/日志。
4. 只提交/推送本任务修改；保留工作区原有 `.env.example`、`docs/api.md`、`docs/openapi.yaml`，以及主工作树可能存在的未跟踪文件。旧测试记录非当前版本已通过；fixture 非 live。每步交付变更清单、纪律自查、回归风险、3–5 项验收建议。

## 6. 尚需实施阶段验证而非需求补全

本文件已确定业务口径，但**实现方案**中 tombstone 表示、分页/游标机制、旧 OIDC 身份迁移及通知主体最终生命周期需在动手前审查与测试；不可无声改变其他 API 或把仅阅读者的状态泄露给其他人。基线无新测试运行结果，未声明生产就绪。
