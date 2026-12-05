# CI 组件产出清单 v1

状态：组件请求 API、拉取协调器、GitLab commit/Pipeline/Job 核验、真实对象摘要/大小核验和已核验组件目录已接入实现。组件输入和最终安装包分别支持 Astrum raw / S3 raw file，仓库和凭据独立；本地输出仍可用。CI 不调用 `register` 回调。历史制品和记录保持不动，不自动升级为已核验。

Schema：[component-output-manifest.schema.json](component-output-manifest.schema.json)。Go 契约：`conductor/internal/domain/component_catalog.go`、`component_requests.go`；协调器：`conductor/internal/api/component_build_requests.go`；HTTP 契约：[api.md](api.md)、[openapi.yaml](openapi.yaml)。2026-12-04 的 static、unit、e2e 已执行通过；真实存储专项与完整 live 的区别见文末验收记录，不声明整个 Milestone MVP 或生产验收完成。


```json
{
  "schemaVersion": "vela.component-outputs/v1",
  "requestId": "component-request-example",
  "gitlab": {
    "projectId": 123,
    "commit": "0123456789abcdef0123456789abcdef01234567",
    "pipelineId": 456,
    "jobId": 789
  },
  "outputs": [
    {
      "componentId": "engine",
      "version": "1.0.0",
      "platform": "linux-amd64",
      "objectKey": "requests/component-request-example/456/engine.tar.gz",
      "versionId": "optional-s3-version-id",
      "sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      "size": 1024
    }
  ]
}
```

示例摘要/大小为占位声明，不是可验收制品。

## 契约边界

- CI 不提供 endpoint、仓库名、bucket、凭据或下载 URL；这些来自持久化请求和 Provider 配置。`objectKey` 对 Astrum 表示 hosted raw 仓库内相对路径，对 S3 表示 bucket 内 key；Astrum 不接受 `versionId`，S3 有对象版本时保留该值。
- commit 为完整 40/64 位 hex；一份清单 1–100 个产出；同组件/版本/平台不能重复。
- key 必须是精确规范相对路径，不接受通配符、路径穿越、反斜杠和控制换行；摘要为小写 SHA-256，大小为正整数。
- 消费者核对 request、完整预期组件集合、project/commit/pipeline/job、允许 prefix、真实字节摘要/大小。只有绑定 Pipeline 与 Job 均成功且来源一致，全部产出验证成功后才原子采纳；部分成功不创建可交付目录集合。
- 固定组件目录为 `{allowedPrefix}/requests/{requestId}/{pipelineId}/`，清单为该目录下的 `outputs.json`。CI 先上传全部文件、最后上传清单，Vela 按请求绑定的精确位置拉取，不扫描目录选最新。`allowedPrefix` 为空时从 `requests/` 开始。请求保存固定输入 Provider，切换设置不改变已有请求的来源。

## 内部组件目录

`ComponentVersion` 保留原有 `output`、`providerId`、`bucket`、可选 `requestId` / `gitlab` 和 `registeredAt`。新核验条目另有稳定 `id`、后端中立的 `location: {providerId, backend, objectKey, versionId?}` 和 `verification: {status: "verified", verifiedAt, manifestKey}`。没有这些证据的历史声明可在列表中查看，但不能当作已核验组件下载或参与新构建。

同组件/版本/平台的稳定 ID 为 `cv-` 加三字段以 NUL 分隔后计算的 SHA-256。相同登记幂等，内容、位置或来源变化报冲突，禁止静默覆盖。不同构建不能通过重用版本身份替换已登记产出。

`GET /api/component-versions` 支持 `componentId`、`platform`、`search`、`limit` (默认 50，1 至 200) 和 `offset`，返回 `{items, total}`；字符串排序不是 SemVer 排序。目录 JSON 使用原子文件写入，PostgreSQL 使用 `system_settings` 中的单文档事务锁，适用于当前单实例协调器。历史集合不回填、不重写。

## CI 上传工具与运维边界

使用 [scripts/component_output_cli.py](../scripts/component_output_cli.py) 上传文件并最后发布 `outputs.json`。工具接受 `--backend astrum|s3`、`--endpoint`、Astrum 的 `--repository` 或 S3 的 `--bucket`，以及可重复的 `--output COMPONENT VERSION PLATFORM FILE`；`--prefix` 可省略并读取 `VELA_COMPONENT_OUTPUT_PREFIX`。请求标识读取 `VELA_COMPONENT_REQUEST_ID`，来源身份读取 GitLab CI 环境；凭据仅来自环境变量，不写入清单。具体凭据环境变量与完整选项以工具 `--help` 和源代码为准。

CI 必须提供 `VELA_COMPONENT_REQUEST_ID`、`VELA_COMPONENT_OUTPUTS`，以及 `CI_PROJECT_ID`、`CI_COMMIT_SHA`、`CI_PIPELINE_ID`、`CI_JOB_ID`。使用 Vela 注入的 `VELA_COMPONENT_OUTPUT_PREFIX`，或通过 `--prefix` 显式提供同一请求 prefix。工具校对完整预期集合，并在请求 prefix 后追加 Pipeline ID；不要提前把 Pipeline ID 拼入 `--prefix`。Astrum 凭据为 `ASTRUM_TOKEN` (Bearer)，或 `ASTRUM_USERNAME` / `ASTRUM_PASSWORD` (Basic)，两者不能混用。S3 凭据为 `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY`，可选 `AWS_SESSION_TOKEN`；S3 使用 path-style，`--region` 默认 `us-east-1`。`--timeout` 默认 60 秒，范围 1 至 300 秒。不要将 Conductor 的 Secret Reference 标识当成 CI 凭据值。

```sh
python scripts/component_output_cli.py --backend astrum \
  --endpoint https://astrum.example.internal --repository ci-components \
  --output engine 1.0.0 linux-amd64 dist/engine.tar.gz \
  --output ui 1.0.0 linux-amd64 dist/ui.tar.gz
```

命令使用 GitLab/Vela 注入的身份与 prefix；例中组件集合必须与当前请求的 `VELA_COMPONENT_OUTPUTS` 一致。上传失败不盲目重试，不发布完整清单；已上传的文件可能仍存在，应按请求恢复或新建执行，不覆盖已有产出。

输入设置的 backend 为 `""` (停用)、`astrum` 或 `s3`；不使用输出 public URL、bootstrap 凭据、自动创建 bucket 或 WORM。输出 backend 为 `local`、`s3` 或 `astrum`。Astrum 输出必须为 online hosted raw 且 `ALLOW_ONCE`，测试凭据必须具备 repository read-config 权限以读取写入策略；此策略不是 WORM。Astrum 不支持的审计/Release Evidence archive retention API 明确拒绝，不退回本地存储。

提交前持久化 `submitting`，提交结果不明或该状态重启后进入 `submission_unknown`，只按精确请求标记查找 Pipeline，不盲目重提。唯一匹配可恢复绑定；admin 可绑定唯一匹配的 Pipeline，或填写原因将 unknown 标记失败。operator/admin 可取消非终态请求或重试 failed/canceled；取消先落盘，再尝试取消外部 Pipeline，失败保留 `cancellationError`。重试创建新请求并重新锁定 ref。普通请求截止时间为创建后 24 小时，提交不明状态保留人工恢复入口。

## 本轮验收记录（2026-12-04）

- static 8 项、unit 6 项、e2e 4 项门禁通过；Studio 97 个、Runner 13 个、Python 139 个单测通过。这些是本记录对应版本的历史证据，不代表后续修改自动通过。组件交付 E2E 另覆盖标签切换与安全空态；桌面和手机布局已在 Kettu 浏览器检查。
- 实际 Astrum hosted raw 与 RustFS S3 的四种输入输出组合通过：Python 工具上传组件及清单，Vela 核验收录，真实 Bun Runner 组装，Conductor 写入固定 final/checksum 位置，viewer 授权下载核对摘要与包内组件字节。切换默认输入输出并恢复 Provider 后仍使用原位置，目录记录不变。输入只读身份禁止 PUT，CI 身份不能访问输出仓库。
- 实际 PostgreSQL 18 的组件请求与目录契约 9 个场景通过，涵盖幂等、重启、取消并发、整集合采纳、失败回滚、历史不改写和输入输出独立。专项命令：设置隔离环境 `VELA_TEST_POSTGRES_URL` 后执行 `go test ./internal/store -run '^TestPostgresComponentDeliveryLedger$' -count=1 -v`。
- 四组合测试中的 GitLab commit/Pipeline/Job 使用 HTTP fixture；Runner 直接以 Bun 启动，不是 Nomad 派发，也未验证 Dagger 或正式签名。临时矩阵脚本已删除，结果不是生产验收。
- 完整 live 要求的 GitLab、Nomad、Windows 签名、OIDC、Object Lock、保留及通知路由检查未执行，强制门禁报告失败而非跳过后成功。执行记录位于本地 `conductor/.tmp/artifact-preview/` 的 `l0-report.json`、`l1-report.json`、`l2-report.json`、`l3-report.json` 和 `live-blockers.json`；这些是未转换的历史报告原文件名，临时目录不进入提交。
- Astrum 镜像固定记录：`globalartltd/astrum-repository@sha256:2be8e0a80cb388848d1c654ade5d3884a4906057deeb417f5ab43b9c5d368ed5`；S3：`rustfs/rustfs@sha256:69bd3c4d8d79b74723bfd68c9fbd9085155d4d4b44a5a136d87502f3075cc68c`。这些是本次验证镜像，不是生产版本选型。
