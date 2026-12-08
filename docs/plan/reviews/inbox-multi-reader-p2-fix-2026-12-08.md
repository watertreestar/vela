# 站内信独立复审 P2 修复与验证记录

日期：2026-12-08（Asia/Shanghai）。工作树分支：`kettu/multi-reader-inbox-read-state`。修复基线：`5bcd302`；复审会话：`5725f9fe-3984-4f0c-9ca2-6202517621a4`。

本轮两项 P2 已修复并通过针对性回归；最终累计 static/unit/e2e 为 **17/19，通过门禁尚不完整**。失败项为基线 Runner 工具链缺少 `tsc`，以及本轮再现的 Windows readiness Python 单测 HTTP 超时。本记录不代表独立复审通过或 live 验收通过。

## 根因与变更

1. `App.tsx` 原来只保存页面状态；同页导航设置相同 page 不保证重渲染，`pushState` 又不发出 `popstate`，子页面从全局 URL 临时读取的资源 ID 因而停留在旧资源。现在页面导航与后退都会更新 React 中的资源查询快照，发布单与项目从快照接收 ID；发布单 key 包含产品和发布单 ID。项目 Tabs 受控，项目通知会激活“项目中心”，同 URL 的当前项目通知也生效。搜索等普通查询编辑不会重置用户选择的历史页签。
2. 原脱敏正则要求键直接接冒号/等号，遗漏 JSON 键后的引号；值匹配在空格处结束，且 Bearer/URL 匹配可吞掉 JSON 的结束引号。现在匹配完整单/双引号值及转义引号，限制 Bearer/URL 的边界，补 URL authorization 查询项，保留非敏感错误代码、版本和 trace。构建和存储通知标题、正文均调用脱敏，构建调用方附加的 metadata 值统一调用脱敏。
3. JSON 原子写新增实例级文件操作注入接口，正常路径仍使用 `os.CreateTemp`、文件 Write/Sync/Close、`os.Rename` 及临时文件删除。没有全局可变替换或新增依赖。三个个人读状态写入入口使用实例注入接口。

同类路径检查：发布单和项目两个直接读取 URL 的通知入口均已修复；构建通知与存储通知共用脱敏，发布投递失败正文已经调用同一 helper。GitLab/自动化通知构造器没有本次错误字符串透传路径，本轮未扩展其协议或角色边界。

## 先失败、后通过

| 检查 | 未修复基线 | 修复后 |
|---|---|---|
| Go 实际通知写入调用链 | 新增测试失败，JSON/空格引号密码、标题或 metadata 可残留凭据 | 8 个构建/存储子场景通过；读取持久通知的标题、正文、error/context metadata，正向断言错误码、版本和安全查询仍存在 |
| 同页发布单与项目 A→B | 桌面/手机共 4 项失败，URL 为 B、内容仍为 A | 同页切换、旧内容消失与发布单后退恢复 A 均通过 |
| 历史联动→同 URL 当前项目 | 桌面/手机共 2 项失败，页签没有激活 | 同项目及另一项目通知均激活“项目中心” |

回归测试位于 `studio/tests/e2e/inbox.spec.ts`、`conductor/internal/api/notification_copy_test.go`。

JSON 故障注入位于 `conductor/internal/store/notification_reader_failures_test.go`：单条已读、全部已读、读状态压缩清理 × 部分 Write/Sync/Rename 失败，共 **9 项通过**。每项验证错误返回、原文件字节不变、当前实例和重开实例已读状态不变、其他读者隔离、临时文件关闭/删除、重试持久化；压缩重试验证 tombstone 与重复清理幂等。这里验证进程内文件操作失败的恢复，不覆盖操作系统崩溃/断电持久性，也未注入临时文件 Remove 自身失败。

## 本轮验证结果

| 验证 | 结果 |
|---|---|
| Go 针对性测试 | 脱敏调用链、既有中文与凭据测试、JSON 读状态与故障注入通过 |
| `go test -race -count=1 ./internal/api ./internal/store ./internal/domain` | 三个包通过，exit 0 |
| Studio `npm run typecheck` | 通过，exit 0 |
| Studio Vitest | 26 个文件、218 项通过 |
| 通知专项 Playwright | 桌面/手机 16 项通过 |
| 全量 Studio Playwright | 61 项通过，包含新增 6 项桌面/手机回归 |
| Python unittest | 早先两轮 145 项通过；最终一轮运行 145 项，1 项 error，exit 1；完整 traceback 已保留，见下文 |
| 累计 static/unit/e2e | 最终 17 项 ok、2 项 fail，exit 1；Go 全套、核心 race、Studio 生产构建、生命周期与 Runner 协议 fixture 通过 |
| `git diff --check` | 通过；预存三文件仅有既有 CRLF 提示 |

累计验证使用本地 `.tmp/inbox-review/capture_verify.py` 调用原 `verify_cli.execute_suites(root, "e2e", only_suite=False, runner_exec=capture)`，与 `python scripts/verify_cli.py check --suite e2e --json` 使用相同累计门禁；包装仅保存每个子进程的完整 stdout/stderr、退出码和耗时，未修改项目验收器。

本地完整证据（`.tmp` 被忽略，不提交）：

- [最终累计 JSON](../../../.tmp/inbox-review/cumulative.json)、[采集输出](../../../.tmp/inbox-review/cumulative-console.log)。
- [修复前 Go 输出](../../../.tmp/inbox-review/red-go.log)、[修复后 Go 输出](../../../.tmp/inbox-review/green-go-final.log)、[API/Store/Domain race](../../../.tmp/inbox-review/go-race.log)。
- [修复前 A→B](../../../.tmp/inbox-review/red-playwright.log)、[修复前历史页签](../../../.tmp/inbox-review/red-tabs.log)、[修复后通知专项](../../../.tmp/inbox-review/green-inbox-playwright.log)。
- [最终 Python 完整输出](../../../.tmp/inbox-review/gate-13.log)、[最终 Vitest](../../../.tmp/inbox-review/gate-11.log)、[最终全量 Playwright](../../../.tmp/inbox-review/gate-16.log)。
- [Kettu 浏览器页面快照](../../../.tmp/inbox-review/browser-snapshots.txt)。

采集包装脚本曾在 GBK 控制台输出非 ASCII 的“✓”时发生 `UnicodeEncodeError`，发生在门禁执行及 JSON 写入之后。该次完整输出与 traceback 保留为 [cumulative-console-gbk-failure.log](../../../.tmp/inbox-review/cumulative-console-gbk-failure.log)。仅调整临时脚本的报告输出序列化后重跑；这不是 Python unittest 失败。

最终 Python unittest 出错的完整名称是 `windows_runner_check_cli_test.WindowsRunnerCheckCliTest.test_fixture_packager_and_signing_are_rejected`。调用链为测试第 70 行 → `validate_readiness` → `api_connectivity` 第 240 行的 `urllib.request.urlopen(request, timeout=15)` → `http.client` 读取响应 → `TimeoutError: timed out`。该轮共运行 145 项、36.005 秒，`FAILED (errors=1)`；完整 stdout/stderr 在 `gate-13.log`，不是末三行摘要。已确认这是本轮失败路径；早期复审提及的原始 Python 异常没有完整堆栈，不能断言二者同源。Windows readiness 源码和测试不属于本任务修改，保留为未解决的累计门禁阻塞。

## Kettu 浏览器检查与边界

使用可见终端启动本工作树 Vite dev server（127.0.0.1:4176）和独立合成 API（127.0.0.1:4186），通过 `browser_navigate` 打开 Studio；实际点击发布单 A→B、项目 A→B、历史联动→当前项目 B，确认资源 ID/版本/路径与 URL 一致，目标页签激活。检查页面截图，控制台没有 error。该检查使用合成数据，不等于真实后端验收；桌面和手机自动化覆盖见上表。

Runner `typecheck` 报 `bun: command not found: tsc`；基线 `7d94cc3` 与修复基线 HEAD 的 `runner/package.json` 对象一致。没有为此安装或添加依赖。真实 PG18、IdP、Nomad Runner 与真实构建通知未在本轮验收；未连接或操作既有容器，未访问 `*:8081`。不推送、不部署。

预存 `.env.example`、`docs/api.md`、`docs/openapi.yaml` 已核对 SHA256 未变，不纳入提交；仅提交本任务源码、测试和本记录，提交消息以 `[WIP]` 开头。

后续验收建议：

1. 对本任务新提交进行独立复审，重点核对同页路由、同 URL 项目页签与脱敏边界。
2. 单独处理基线 Runner TypeScript 工具链可复现性和 Windows readiness 测试的 HTTP 超时，再执行累计门禁；不将本轮 17/19 宣称为全部通过。
3. 在另行授权的隔离环境验证 PG18 双账号/重启、真实构建中文通知与浏览器行为；本轮 fixture 不替代这些 live 验收。
