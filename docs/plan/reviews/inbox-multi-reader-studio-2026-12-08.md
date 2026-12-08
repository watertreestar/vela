# 站内信多账号 Studio 检查点交付记录

范围：Milestone MVP / Phase 15。基线为后端提交 `cdec4a9`，分支为 `kettu/multi-reader-inbox-read-state`；本记录与 Studio 代码同属本次 `[WIP]` 检查点。日期为 2026-12-08（Asia/Shanghai）。

状态：Studio 实现、专项回归和 Kettu 桌面/手机检查已完成。最终累计检查为 17/19 通过，Runner 缺少 `tsc`，Python 脚本测试出现一次错误且单独复跑通过；累计门禁未全绿。独立复审、部署及真实环境 live 不在本次执行范围；不能据此声明生产就绪。

需求入口为[精简版](../../requirements/inbox-multi-reader.human.md)、[详细版](../../requirements/inbox-multi-reader.ai-spec.md)，接口基线为[后端交付记录](inbox-multi-reader-backend-2026-12-08.md)，进度入口为[总计划](../../../plans.md)。

## 变更清单与接口核对

- [API 客户端](../../../studio/src/lib/api.ts)：消费原数组响应、`X-Vela-Unread-Count`、`X-Vela-Next-Cursor` 与 `cursor`。每页请求 200 条；后端上限 200，稳定顺序为 `createdAt DESC, id DESC`，满页后允许空页结束。后端 CORS 已暴露这两个头，未修改后端接口。单条已读 ID 进行 URL 编码。
- [轮询状态](../../../studio/src/lib/useInbox.ts)：完成当前游标链后才提交列表、总数和已知 ID。首轮成功只建立静默基线；成功轮次结束后等待 12 秒继续。隐藏页清理定时器并取消请求，恢复立即补拉。轮内请求串行，重复刷新排队合并；中途失败保留上轮 UI 和去重基线，下一成功轮补齐新 ID。登录、退出、切号和同 Token 重新登录使用新的会话代次；取消、旧代次和卸载后的响应均不得更新通知或触发导航。
- [通知中心](../../../studio/src/components/InboxBell.tsx)：右下 Ant Design 提醒，同轮新增和提醒存续期间的短时新增累计到同一个提醒；只计算真实收集到的新 ID。关闭提醒与查看入口不自动标已读。中心保留单条/全部已读，按状态、级别、类型组合筛选，20 条一页；角标取当前身份全局可见未读头，不受本地筛选或展示页截断。旧服务返回完整列表且无总数头时，兼容使用已取得集合的未读数。
- [深链解析](../../../studio/src/lib/inboxTarget.ts)：只由 `buildId`、`resourceType/resourceId`、`metadata.managedProjectId` 和受认可的事件类型映射构建、发布单、纳管 GitLab 项目、存储与通知路由。忽略所有 `actionUrl`。构建/发布单/GitLab 查询资源，通知路由先检查页面读权限；删除、403/404、未知链接及无页面权限回退到列表或总览。不会发送测试通知、重试外部投递或打开外站。
- [App](../../../studio/src/App.tsx)、[发布工作台](../../../studio/src/components/ProductReleasePage.tsx)、[项目中心](../../../studio/src/components/GitLabProjectHubPage.tsx)：接入通知入口及内部 `product/release/managedProject` 参数。发布单和项目自动选中；发布单只首次装入，后续刷新不覆盖编辑草稿。切号关闭构建详情并使旧详情请求失效。
- [HTTP 会话保护](../../../studio/src/lib/api.ts)：公共请求仅在发起时的 Token 与内存会话代次仍有效时处理 401，防止旧账号响应清除新账号凭据；当前会话的 401 仍触发原有退出流程。通知不新增持久缓存，不把身份或凭据放进游标、URL、通知缓存或日志。
- 新增三份 Vitest 测试：[轮询与分页](../../../studio/src/lib/useInbox.test.tsx)、[API 契约](../../../studio/src/lib/inboxApi.test.ts)、[安全深链](../../../studio/src/lib/inboxTarget.test.ts)；新增 [Playwright 桌面/手机用例](../../../studio/tests/e2e/inbox.spec.ts)。只使用既有依赖和 TypeScript。

## 实际验证记录

本机环境为 Windows；使用锁文件执行 `cd studio` 后 `npm ci`，成功安装 268 个包，未改 `package.json` 或 `package-lock.json`。安装器报告 1 项 high 漏洞，本次未运行自动修复或改依赖。普通执行器连接超时后，通过获准的本机提升权限执行器和 Kettu 可见终端完成操作。

| 检查 | 实际结果 | 证据边界 |
|---|---|---|
| `npm run typecheck` | exit 0 | Studio 严格类型检查 |
| `npm test` | 最终累计中的全量 Vitest 通过；专项 23/23 通过 | 首轮为 26 文件 / 217 项，最终累计回执只保留输出摘要，不据此推算最终项数 |
| `npm run test:e2e -- tests/e2e/inbox.spec.ts --workers=2` | 最终 10/10 通过 | 5 个场景各跑桌面 Chromium / mobile-chrome |
| `python scripts/verify_cli.py check --suite e2e --json` | 首轮 18/19；最终 17 项 ok、2 项 fail，exit 1 | Runner 缺少 `tsc`；Python 145 项测试出现 1 个 error，详见下表；不覆盖原始失败回执 |
| `python -m unittest discover -s scripts -p '*_test.py'` | 单独复跑 145/145 通过，21.928s | 仍有既有 HTTPError ResourceWarning；不能替换累计失败 |
| `npm run build` | 最终累计中的生产构建通过 | 本地生产包，不等于部署 |
| 本任务路径 `git diff --check` | exit 0 | 保留并排除三个预存无关文件 |
| Kettu `browser_navigate` | HTTP 200 | 自有 Vite 4190 + 合成 API 4191，不连接现有服务 |
| Kettu 桌面/手机截图与交互 | 已检查 1280×900、390×844 | 通知中心、单条已读角标更新、存储跳转；手机实测无横向溢出，通知卡片 x=12、right≈378.4 |


### 最终累计逐项回执

下列为 `.tmp/inbox-studio-verify-final.json` 的实际结果，不用单项复跑覆盖累计状态。

| 门禁 | 结果 | 范围或阻塞 |
|---|---|---|
| `static.ts-ratchet` | ok | 无新增 JS 业务文件 |
| `static.git-diff-check` | ok | 差异空白检查通过，含既有文件换行提示 |
| `static.conductor-vet` | ok | Go 静态检查 |
| `static.lsapctl-vet` | ok | Go 静态检查 |
| `static.studio-typecheck` | ok | Studio tsc --noEmit |
| `static.studio-ui-gate` | ok | 既有 UI 一致性门禁 |
| `static.runner-bundle-check` | fail | bun: command not found: tsc；未私装 Runner 依赖 |
| `static.observability-rules` | ok | 20 条告警表达式 |
| `static.alertmanager-config` | ok | 7 个 receiver URL 配置检查 |
| `unit.conductor-unit` | ok | Conductor 全量 Go 单测 |
| `unit.conductor-race` | ok | 核心包竞态检查 |
| `unit.studio-unit` | ok | Studio 全量 Vitest |
| `unit.runner-unit` | ok | 23 项 Bun 测试 |
| `unit.scripts-unit` | fail | 累计 145 项中 1 个 error；单独复跑 145/145 通过，原失败原因未确定 |
| `unit.fixture-golden` | ok | 确定性夹具摘要 |
| `e2e.studio-build` | ok | Studio 生产构建 |
| `e2e.studio-e2e` | ok | 全量 Playwright，含桌面/手机 |
| `e2e.lifecycle` | ok | 生命周期协调测试 |
| `e2e.runner-e2e-fixture` | ok | Runner Auth 协议夹具，不证明真实派发 |

Runner 失败由回执中的 `bun: command not found: tsc` 明确定位到本地依赖执行器缺失；未修改 Runner 或安装其依赖。Python 原累计只保留 `FAILED (errors=1)` 摘要，未留完整堆栈；单独复跑已通过，无法根据现有证据认定是环境或产品缺陷，原因仍未确定。原失败与复跑日志均保留；后续应在能保存完整子进程输出的受控环境核查。

Vitest 覆盖静默基线、重复/已读变化不弹、可见性暂停/恢复、失败重试、非重叠请求、延迟切号、晚到已读回执、StrictMode、取消、重复游标、261 条同时间记录补拉和后页失败不消费 ID；API 用真实 `Response` 验证总数/游标头、ID 编码、当前 401 和旧 Token/同 Token 新代次的晚到 401。

Playwright 用 50 条夹具页模拟 61 条新通知积压，验证补页后一次显示 61 条、关闭不已读、组合筛选与全局角标、单条/全部已读；另覆盖短时两轮新增累计到同一提醒、隐藏/失败恢复、真实退出和新 Token 登录、五类深链及删除资源/恶意外链回退。手机提醒在视口内并留出至少 48px 底部操作空间。

首轮 Playwright 有失败：合成跨源响应缺少 `Access-Control-Expose-Headers` 导致无法消费游标；另有登录、抽屉关闭与 Select 选择器不符合现有页面。按失败证据修正夹具和选择器后重跑通过；没有把首轮失败记作成功。

原始本机回执在忽略目录 `.tmp/`：`inbox-studio-vitest.log`、`inbox-studio-playwright*.log`、`inbox-studio-verify.json`、`inbox-studio-verify-final.json`、`inbox-studio-python-recheck.log`。Playwright 失败截图/trace 位于 `studio/test-results/`，重跑会更新；不提交这些临时产物。Kettu 截图与交互记录在本会话工具回执中。夹具不能证明真实后端、OIDC、PostgreSQL 重启或构建通知 live。

文档校验：使用 inkstone `validate_document.py` 校验本交付记录与 `plans.md`，2 份文件均通过（0 个问题）；本任务差异空白检查通过，依赖清单及锁文件无差异。提交前按 SHA-256 比对三份受保护文件，均与预存摘要一致。

## 纪律自查

- 保持原分支；只创建本任务 `[WIP]`，不推送、不部署、不重写后端提交。
- `.env.example`、`docs/api.md`、`docs/openapi.yaml` 保持原本地内容并排除暂存；锁文件、依赖清单、后端 API 与 Runner 源码不改。
- 不占用或访问 `*:8081`；本次浏览器专用端口为 4190/4191，Playwright 使用既有配置的本地 Vite 4174 并拦截 API。
- 没有执行容器管理、真实构建、真实发布或外部通知动作，也未注入或输出外部凭据。
- 加载 `kettu-browser` 并启动可见 dev server，通过 `browser_navigate` 打开后检查；初始宿主视口为零导致首张截图超时，显式设置 1280×900 后恢复，再完成手机检查。
- 独立复审尚未执行，后续应经单独会话完成再进入部署关口。

## 回归影响与限制

通知拉取从全局刷新中独立出来；失败不再阻断产品/构建列表初始化。每轮全量补拉可见通知，避免仅拉最近 50 条漏报，也能在中心完整筛选；代价是请求数、传输量与内存随通知库存增加，每轮约 `ceil(N/200)` 页（满页可能再有空页），已知 ID 在会话内保留。大量历史数据需要后续服务端增量游标/查询分页或归档契约及容量实测；本轮不声称性能有固定上限。

列表和总数按后端契约是独立查询，可能有短暂并发差异。若网络响应本身超过节拍，为保证非重叠请求会延后下一轮。身份角色矩阵与个人已读持久化仍由后端强制执行；前端守卫只决定可达页面。

公共 HTTP 401 行为有会话代次保护，需关注既有登录、OIDC 和 Token 更新路径；当前会话失效行为已专项覆盖。发布/项目工作台新增初始选择参数；构建详情增加切号关闭与旧响应隔离。前端没有改外部通知路由发送语义或存储生命周期。

## 建议验收

1. 由独立会话复审本检查点及后端 `cdec4a9`，重点检查会话代次、晚到 401、分页失败原子提交和权限回退。
2. 在具备既定 Runner 依赖的环境重跑累计 `e2e`，核查 Runner 依赖执行器与 Python 间歇错误，保存完整子进程输出及累计回执。
3. 在受控真实后端用两个本地/OIDC 账号验证已读互不影响、同角色固定 Token 共享状态、首次静默及切号时无历史弹窗。
4. 生成超过 200 条同时间或短时通知，验证隐藏恢复补齐、数量与可达详情、桌面/手机操作，以及库存增长的请求耗时与内存。
5. 另行授权后进入 Phase 16 的真实构建通知和受控部署验收；核验中文内容、删除资源与 403 回退、真实 PG18 重启持久化，继续保护既有端口与容器。
