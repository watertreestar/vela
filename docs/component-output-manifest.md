# CI 组件产出清单 v1

状态：首批数据契约已实现；拉取协调器、GitLab 核验、对象验证与外部 API 尚未接通。用户已确认采用 S3 清单拉取回收。

Schema：[component-output-manifest.schema.json](component-output-manifest.schema.json)。Go 语义校验：`conductor/internal/domain/component_catalog.go`。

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

- CI 不提供 endpoint、bucket、凭据或下载 URL；这些来自受控请求和 Provider 配置。
- commit 为完整 40/64 位 hex；一份清单 1–100 个产出；同组件/版本/平台不能重复。
- key 必须是精确规范相对路径，不接受通配符、路径穿越、反斜杠和控制换行；摘要为小写 SHA-256，大小为正整数。
- 字段语法正确不等于对象正确或 GitLab 来源可信；后续消费者必须额外核对 request、预期组件集合、project/commit/pipeline/job、允许 prefix、真实字节摘要/大小。
- 清单精确 key 的生成及受控 CI 模板在构建请求切片中实现，不能依据本示例推断已有生产部署协议。

## 内部组件目录

`ComponentVersion` 保存不可变产出声明、Provider/bucket、可选请求及 GitLab 声明和登记时间。当前没有 verified/ready 状态，登记本身不赋予可信或可交付资格；后续独立验证证据决定是否可用于计划。

`RegisterComponentVersion`：同组件/版本/平台的完全相同登记忽略新登记时间并幂等返回；内容、位置或来源变化报冲突，禁止静默覆盖。重新构建产生不同来源时需新版本身份或后续显式来源关系设计，本批不自动合并。

JSON 使用原子文件写入，PostgreSQL 暂用 `system_settings` 的 `component-versions-v1` 单文档事务锁；这是小型单实例目录的最小实现，非大规模索引设计。列表按字符串排序，不承诺 SemVer 排序；无删除/分页/API。若规模或查询需求增长，再迁移独立表，不能将全量文档方案当最终仓库架构。

测试覆盖语义拒绝、幂等、冲突、JSON 重启及同实例并发重放。PostgreSQL 路径仅编译/静态检查，未做真实数据库验收；未连接 GitLab/S3。
