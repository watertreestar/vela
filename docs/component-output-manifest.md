# CI 组件产出清单 v1

状态：首批数据契约已实现；拉取协调器、GitLab 核验、对象验证与外部 API 尚未接通。2026-12-04 用户确认组件输入和最终安装包均支持 Astrum raw / S3 raw file，输入、输出仓库及凭据独立；组件产出继续由 Vela 拉取清单回收，不建设 CI `register` 回调；历史制品和记录保持不动。

Schema：[component-output-manifest.schema.json](component-output-manifest.schema.json)。Go 语义校验：`conductor/internal/domain/component_catalog.go`。
后续实现以[详细需求 5.2 节](requirements/release-and-gitlab-hub.ai-spec.md#52-文件制品双后端astrum-raw--s3-raw-file)为准。以下是既有 v1 声明格式，Schema 和 Go 类型本轮均未修改；新增 Astrum 适配不要求 CI 在清单里选择后端。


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
- 字段语法正确不等于对象正确或 GitLab 来源可信；后续消费者必须额外核对 request、预期组件集合、project/commit/pipeline/job、允许 prefix、真实字节摘要/大小。
- 后续受控协议固定组件目录为 `requests/{requestId}/{pipelineId}/`，清单为该目录下的 `outputs.json`。每次执行使用唯一请求标识，CI 先上传全部文件、最后上传清单，Vela 按请求绑定的精确位置拉取，不扫描目录选最新；触发、重启、取消和提交不明的恢复行为见详细需求。此约定不是已有生产部署声明。

## 内部组件目录

当前 `ComponentVersion` 保存不可变产出声明、Provider/bucket、可选请求及 GitLab 声明和登记时间，没有 verified/ready 状态；登记本身不赋予可信或可交付资格。后续新条目须保存后端中立的位置与独立核验证据，但不补写、迁移或重新解释历史条目，不把历史声明自动升级为已核验。

`RegisterComponentVersion`：同组件/版本/平台的完全相同登记忽略新登记时间并幂等返回；内容、位置或来源变化报冲突，禁止静默覆盖。重新构建产生不同来源时需新版本身份或后续显式来源关系设计，本批不自动合并。

当前 JSON 使用原子文件写入，PostgreSQL 暂用 `system_settings` 的 `component-versions-v1` 单文档事务锁；这是小型单实例目录的最小实现，非大规模索引设计。列表按字符串排序，不承诺 SemVer 排序；无删除/分页/API。后续若为新条目建立独立索引表，历史集合保持只读，不在本次双后端改造中回填或重写。

已有测试覆盖语义拒绝、幂等、冲突、JSON 重启及同实例并发重放，这些是历史测试范围，不代表本次重新执行。PostgreSQL 路径没有真实数据库验收证据；本次仅修订文档，未连接 GitLab、Astrum 或 S3。
