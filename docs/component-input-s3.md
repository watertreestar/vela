# 独立组件输入 S3 配置

组件输入和最终输出独立：GitLab CI 将组件上传到输入 bucket，Vela 读取并组装；最终输出仍由 `ARTIFACT_STORE`、`S3_*` 或后台输出存储设置控制。输入配置不改变输出 Provider。

## 部署配置

```dotenv
COMPONENT_INPUT_S3_ENDPOINT=https://input-s3.example.com
COMPONENT_INPUT_S3_BUCKET=components
COMPONENT_INPUT_S3_REGION=us-east-1
COMPONENT_INPUT_S3_USE_SSL=true
COMPONENT_INPUT_S3_FORCE_PATH_STYLE=true
# 单组件读取上限，默认 8 GiB；解析与下载各自超时默认 300 秒
COMPONENT_INPUT_S3_MAX_BYTES=8589934592
COMPONENT_INPUT_S3_TIMEOUT_SECONDS=300
# 解析+下载并发上限；下载临时文件的进程内预留总额
COMPONENT_INPUT_S3_MAX_CONCURRENT=4
COMPONENT_INPUT_S3_TEMP_MAX_BYTES=17179869184
COMPONENT_INPUT_S3_ACCESS_KEY_SECRET_REF=secret:component-reader-access
COMPONENT_INPUT_S3_SECRET_KEY_SECRET_REF=secret:component-reader-key
# 可选临时凭据引用
# COMPONENT_INPUT_S3_SESSION_TOKEN_SECRET_REF=secret:component-reader-session
```

也可设置 `COMPONENT_INPUT_S3_USE_IAM=true`，此时不允许同时指定上述凭据引用。IAM 的实际读写权限由部署身份策略决定；应用分离客户端不等于自动隔离云身份。

- `secret:*` 必须指向部署已配置的 Secret Backend 中可解析的引用。客户端每次签名重新解析相同引用的值，支持值轮换，无需重建 Store；引用名称或输入部署配置改变仍需重启服务。Secret Backend 自身的缓存/刷新语义决定实际生效时点。
- 引用解析失败或返回空值时拒绝签名，不使用上次密钥兜底。IAM 继续由 SDK 刷新；bootstrap 静态环境密钥不自动刷新。多字段读取不是原子凭据快照，轮换 access/key/token 应保留短期重叠有效窗口，避免新旧值混用导致临时失败。
- 未指定 `USE_SSL` 时根据 endpoint 的 `https://` 前缀推导；不要在明文 HTTP endpoint 上发送生产凭据。
- 输入客户端只用于 HEAD/GET/LIST，不检查/创建 bucket，不写对象或配置 Object Lock。输入 bucket 必须由运维预先创建。
- IAM/bucket policy 应只授予所需 bucket/prefix 的 ListBucket/GetObject；CI 上传身份与 Vela 读取身份分开。当前仅支持一个独立输入 bucket，没有可配置 prefix allowlist。
- 独立输入不使用输出的静态密钥或 Secret References。错误/不完整配置直接报错，不回退输出凭据。

## 来源绑定

`products/source-bindings.json` 中使用 `artifact-repository`：

```json
{
  "kind": "artifact-repository",
  "repository": "s3",
  "path": "Publish/engine/{{version}}/engine.tar.gz"
}
```

`path` 为 bucket 内相对 key，不包含 bucket 名。`repository` 可为 `s3`、`minio` 或配置的输入 bucket；其它 bucket 被拒绝。配置独立输入后，该路径优先于旧 `ARTIFACT_ROOT` 与输出 S3 的组件解析路径。GitLab 原生来源不受影响。

未配置独立输入 endpoint 时保留原有组件来源行为，不自动重写来源绑定。该兼容模式不代表输入输出已做凭据隔离。

## 上传请求限制

Conductor 的通用上传与 Runner final/checksum 上传使用 `UPLOAD_MAX_BYTES`（默认 8 GiB）限制完整 HTTP 请求体，包含 multipart 边界和字段，不是单文件净大小。超限返回 HTTP 413，未知 Content-Length 同样受限。恰好 8 GiB 的包需要提高此上限以容纳 multipart 开销。

multipart 内存阈值为 8 MiB，成功解析后的临时文件在 handler 退出时移除；解析失败也清理可取得的表单资源。不覆盖进程崩溃遗留、上传并发总磁盘预算、总上传时长或存储写入后的孤儿协调，部署仍需代理超时/速率限制与独立临时卷。

## 边界与验收

- 当前输入配置通过部署环境加载，无管理后台；新 S3 锁记录 `s3ProviderId`，Manager 按持久化 Provider 清单恢复旧 endpoint 和认证引用，不跟随新默认输入。必须保留 Provider 清单和 Secret References；迁移到新实例时需一并恢复设置数据。
- 旧锁缺少 `s3ProviderId` 时仍走原兼容路径，不推断历史 endpoint；本环境已确认不实施旧制品迁移。直接 Store 调用不能恢复旧 Provider，只会拒绝不匹配的显式锁。
- 输入以精确 URI + 内容 SHA-256 校验；解析时保存可用的 S3 versionId，摘要读取和后续下载指定该版本。无版本控制时仅靠摘要检测覆盖，不能保证旧内容仍可取得。
- 解析（含通配符列举）与下载分别有读取超时；流式读取超过 MAX_BYTES 即拒绝，下载校验完成前不向 Runner 发送对象内容。限额也覆盖兼容的输出 S3 组件来源路径。解析/下载共用进程内并发额度（默认 4），下载还按单文件 MAX_BYTES + 1 预留最坏临时空间直到响应结束，超过总额直接拒绝、不排队。默认总额 16 GiB，配合 8 GiB 单文件上限时只能同时接纳一个下载（含一字节越界探测）；小文件也按上限预留，可根据包体和磁盘容量调整。当前/历史 Provider 共用额度，热切换不重置。
- 此配额不统计进程崩溃留下的文件、其它协议/输出、文件系统块开销或其它进程占用，不是操作系统硬磁盘配额；需独立卷、容量监控和受控孤儿文件清理。验证缓存、跨实例限流仍待实现。
- 历史输出 Provider 懒恢复不加载组件输入客户端，避免输出下载依赖输入仓库认证。
- 当前测试为 S3 HTTP fixture：独立凭据签名、只读请求、本地输出不受影响、跨 bucket 拒绝、缺失输入凭据拒绝。真实 S3 IAM、TLS、region、权限和大包验收需要授权隔离环境，不以 fixture 代替。
