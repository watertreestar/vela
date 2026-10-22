# GitLab 组件源集成设计

> 本文定义 Vela 与 GitLab 的组件供应链集成边界、目标模型和分阶段实施计划。
> 当前实现仍以 `ComponentSource`、`BuildLock` 和 Release Gate 为权威；本文中的目标能力在对应 Phase 验收前不得描述为已实现。

## 1. 背景与目标

Vela 产品中的 Workload 由产品 Manifest 声明，Workload 通过 `component` 字段引用实际交付内容。团队的组件源码、CI 流水线、构建产物和容器镜像主要托管在 GitLab，因此 Vela 不应要求操作者为每次构建重复上传文件或复制下载 URL。

集成目标是让操作者能够在 Vela 中按 GitLab 项目和不可变版本选择组件，由 Vela 解析、校验并锁定实际制品，再继续现有的审批、Nomad 调度、Dagger 打包、Preview 验证和 Release 发布流程。

目标职责划分：

```mermaid
flowchart LR
  Source[GitLab 组件源码仓库] --> CI[GitLab CI<br/>编译 / 测试 / 构建]
  CI --> Packages[Generic Package Registry]
  CI --> Images[Container Registry]
  CI --> Jobs[Job Artifacts]

  Operator[操作者] --> Vela[Vela Conductor / Studio]
  Packages --> Vela
  Images --> Vela
  Jobs --> Vela
  Vela --> Lock[不可变 BuildLock]
  Lock --> Nomad[Nomad Runner]
  Nomad --> Dagger[Dagger / Windows Packager]
  Dagger --> Output[安装包、校验和与发布证据]
```

核心原则：

- GitLab 负责单个组件的源码构建、测试和组件级制品发布。
- Vela 负责多组件版本选择、解析锁定、产品组装、审批和发布治理。
- Vela 默认消费已经通过 GitLab CI 产出的制品，不在 Runner 中隐式克隆任意源码并重新解释组件项目的构建逻辑。
- Preview 可以使用可变选择器；Release 必须锁定到精确文件 SHA-256、容器 digest 或等价的不可变身份。
- GitLab 凭据只保存在服务端 Secret Backend 中，不进入 Manifest、构建请求、BuildLock、浏览器或普通日志。

## 2. 当前能力与限制

### 2.1 已实现

当前 `ComponentSource` 支持：

| `kind` | 用途 |
|---|---|
| `artifact-repository` | 从本地、RustFS/MinIO 或 GitLab Generic Package Registry 解析组件 |
| `gitlab-package` | 通过一等 GitLab Provider 选择 Generic Package 的精确版本与文件 |
| `gitlab-job-artifact` | 从成功 Pipeline/Job 的 ZIP 制品中选择精确文件，用于 Preview |
| `gitlab-container-image` | 从 GitLab Container Registry 选择镜像 tag/digest、平台和在线/离线交付模式 |
| `manual-upload` | 为一次构建上传组件 |
| `fixed-url` | 使用显式下载地址 |
| `previous-build` | 复用历史构建制品 |

GitLab Generic Package Registry 已支持精确文件解析：

```json
{
  "kind": "artifact-repository",
  "repository": "gitlab:42",
  "path": "location-guard/{{version}}/location-guard.tar.gz"
}
```

它会解析为：

```text
GET /api/v4/projects/42/packages/generic/location-guard/<version>/location-guard.tar.gz
```

Conductor 下载文件并计算 SHA-256。Runner 使用 build-scoped capability 经 Conductor 代理下载同一锁定内容，Conductor 再次校验摘要，因此 Runner 不持有 GitLab token。生产检查能够验证 HTTPS、精确文件路径、凭据存在性和期望摘要。

### 2.2 当前限制

- GitLab Generic Package 已有一等的 Provider 与 `gitlab-package` 来源模型；旧 `artifact-repository + repository=gitlab:<project>` 路径继续兼容。
- Studio 已能通过 Conductor 浏览 allowlist 内项目、Generic Package、成功 Pipeline、可用 Job Artifact、Container Registry repository/tag 和精确文件。
- GitLab CI Job Artifact 已支持 Preview 解析；Release Gate 默认阻止直接发布，要求先晋升为 Generic Package 或受控长期制品。
- GitLab Container Registry 镜像已支持平台 manifest digest 锁定、在线 digest-pinned Compose 和离线 OCI archive；可信签名验证器与漏洞扫描器集成仍属于 Phase 6。
- Vela 已支持异步触发 GitLab Pipeline，并通过后续 webhook 关联最终状态；当前不在触发请求中同步等待流水线完成。
- 构建请求已支持 `componentVersions`，同一次产品构建可以为不同组件选择独立版本。
- GitLab Generic Package 不支持通配符，必须提供精确文件名。
- Provider 已按场景支持三种认证：`private-token` 发送 `PRIVATE-TOKEN`；`deploy-token` 使用 `GITLAB_PROVIDER_USERNAME` 与 Secret Backend 中的密码执行 Basic Auth；`job-token`/`ci-job-token` 对 API 发送 `JOB-TOKEN`，对 Registry 使用固定用户名 `gitlab-ci-token`。Provider token 支持 env/file/SOPS/Vault/Nomad Variables Secret Backend 引用，常驻生产推荐只读 Deploy Token 或 Project Access Token，CI Job Token 仅用于受控 CI 生命周期。
- Product Manifest 已改为厂商无关的 `managed/sourceRef`；默认部署绑定指向 S3-compatible 存储，生产可通过 `COMPONENT_SOURCE_BINDINGS_FILE` 切换为 GitLab，而无需修改 Manifest。

因此，“组件已托管在 GitLab”不再要求操作者上传组件或复制下载 URL。Provider 配置完成后，操作者可在 Studio 选择项目、Generic Package、指定成功 Pipeline 的 Job Artifact 精确文件，或 Container Registry 的 repository、tag、平台与交付模式。Generic Package 仍是非镜像组件的推荐 Release 接口；Job Artifact 只适合作为会过期的 Preview 候选来源。容器镜像则锁定到平台 manifest digest，可在线拉取或进入离线安装包。源码仓库本身不会由 Vela Runner 隐式克隆并重新构建。

## 3. 目标用户流程

### 3.1 消费已经发布的组件

1. 操作者选择产品、目标和产品版本。
2. Studio 展示 Manifest 中的组件及其默认 GitLab 项目。
3. 操作者为每个组件选择 Package 版本、Job Artifact，或 Container Registry repository、tag/digest、目标平台和在线/离线交付模式。
4. Conductor 使用服务端凭据向 GitLab 解析选择器。
5. Conductor 生成包含不可变来源身份的 BuildLock。
6. 审批后 Runner 只下载 BuildLock 中已经锁定的内容。

### 3.2 使用组件独立版本

产品版本和组件版本必须解耦。例如产品 `2026.10.0` 可以由以下组件组成：

```text
location-engine  2.3.1
location-guard   1.8.0
location-push    2.2.7
ui               4.2.5
```

产品版本用于标识最终交付物；组件版本用于 GitLab 制品解析。Vela 应将最终组合完整记录在 BuildLock 中。

### 3.3 从组件流水线联动组装

后续 Phase 中，GitLab 组件流水线成功后可以调用 Vela API，提交以下来源身份：

- GitLab provider；
- project ID/path；
- commit SHA；
- pipeline ID 和 job ID；
- package/version/file 或 image digest；
- GitLab 已知的 checksum（如有）。

Vela 必须再次解析和验证来源，不能直接信任回调中的 URL 或摘要。

## 4. 目标领域模型

### 4.1 GitLab Provider

引入服务端 `GitLabProvider`，避免把 base URL 和 token 分散到每个组件：

```json
{
  "id": "corp-gitlab",
  "name": "公司 GitLab",
  "baseUrl": "https://gitlab.example.com",
  "credentialType": "service-account-pat",
  "secretRef": "secret:gitlab/corp-project-reader",
  "allowedProjects": [],
  "enabled": true
}
```

约束：

- `secretRef` 只允许服务端读取；API 返回值不得包含解析后的 secret。
- 跨多个 Group 时推荐专用 Service Account PAT；单个 Group 推荐 Group Access Token。两者至少需要 `read_api`，Project Access Token 仅适合单项目。
- Studio 管理员通过 `GET/POST/PUT /api/settings/gitlab-provider` 读取、测试和热切换 Provider；数据库只保存 `secretRef` 等安全元数据。
- 项目目录使用 `membership=true`、搜索和分页列出该身份有权访问的项目；空 allowlist 表示以 GitLab 身份权限为边界，非空 allowlist 可进一步收窄到 ID、精确路径或 `group/*`。
- 生产 Provider 必须使用 HTTPS，并支持自定义 CA 配置但不得跳过 TLS 校验。
- GitLab API 调用必须设置超时、响应大小上限和结构化审计事件。

#### 4.1.1 创建组织级访问身份

Vela 不要求为每个 Project 分别登记 token。推荐按 GitLab 权限边界创建一个只读组织身份，再由 Studio 搜索和选择该身份可见的项目：

**同一个顶级 Group 下的项目：优先使用 Group Access Token**

1. 进入顶级 Group 的 **Settings → Access Tokens**。
2. 创建例如 `vela-provider-reader` 的 token，设置明确的过期时间和轮换责任人。
3. Role 选择 `Reporter`；scope 至少选择 `read_api`，需要读取 Container Registry 时再选择 `read_registry`。
4. 将 token 值写入 Vault、Nomad Variables、SOPS 或其他已配置的 Secret Backend；在 Vela 密钥引用模块登记引用，例如 `secret:gitlab/corp-provider`。
5. 在 Studio **GitLab 联动 → Provider 接入**中选择 `group-access-token` 和该 Secret Reference。allowlist 留空时，项目下拉框显示此 bot 身份有权访问的全部项目；填写 allowlist 时只会进一步收窄。

GitLab 会为 Group Access Token 创建对应的 bot 身份。不要为项目浏览使用 Owner、Administrator 或无期限 token。

**跨多个互不隶属的顶级 Group：使用专用 Service Account PAT**

1. 如果 GitLab 实例支持原生 Service Account，在组织规定的顶级 Group 中创建专用 Service Account；否则创建一个禁止交互式日常使用的独立 bot 用户，例如 `vela-bot`。
2. 将该身份分别加入需要接入的 Group，通常授予 `Reporter`。不要加入无关 Group。
3. 为该身份创建有过期时间的 Personal Access Token：项目目录和 Package/Artifact 读取使用 `read_api`，Registry 读取增加 `read_registry`；只有确实需要 Vela 触发 Pipeline 或回写 commit status 时才增加 `api`。
4. 把 PAT 写入 Secret Backend并登记 Secret Reference，然后在 Provider 接入页选择 `service-account-pat`。Registry username 填该 Service Account/bot 的 GitLab 用户名。

一个 Provider 对应一个组织访问边界。若不同业务域需要不同权限或轮换责任，应创建多个独立 Provider，而不是给单一身份扩大权限。

#### 4.1.2 Provider token 与 Webhook secret

三个凭据承担不同职责，回调校验 secret 绝不能复用任何 GitLab API token：

| 能力 | Provider token | Webhook 管理 token | 回调校验 secret |
| --- | --- | --- | --- |
| Studio 搜索项目、Package、Pipeline、Job 和 Registry | 必需 | 不需要 | 不需要 |
| 手工选择来源并创建 BuildLock | 必需 | 不需要 | 不需要 |
| Vela 在 GitLab 项目中创建、校准或删除 Hook | 用于复核项目权限与 allowlist | 需要 `api` scope 和项目 Maintainer 权限 | 创建/校准时写入 GitLab |
| GitLab Pipeline 完成后自动登记候选、组装 Preview | 收到事件后再次复核项目 | 运行时不需要 | 必需 |

需要事件驱动联动时，由 Vela 创建 Project Webhook，正常流程不要求管理员进入 GitLab 项目逐个填写：

1. 在 Secret Backend 生成独立的高熵随机值并登记回调校验引用，例如 `secret:gitlab/corp-webhook`。不要复用 Provider PAT。
2. 单独创建一个 GitLab PAT 或 Group Access Token 作为 Webhook 管理凭据，授予 `api` scope，并让其在目标项目具有 Maintainer 权限；将其登记为例如 `secret:gitlab/corp-webhook-manager`。该凭据只在显式的 Hook 管理操作中使用，Provider 日常目录读取仍可保持 `Reporter` + `read_api`。
3. 在 Studio **GitLab 联动 → Provider 接入 → Webhook 自动托管**中填写外部 GitLab Server 可访问的 `https://<vela-host>/api/integrations/gitlab/events/<providerId>`，并选择上述两个 Secret Reference。URL 路径中的 Provider ID 必须与当前 Provider 完全一致。
4. 保存 Provider 后，在 **GitLab 联动 → 项目 Webhook**中选择项目并点击 **由 Vela 创建 Webhook**。
5. Conductor 先用 Provider 身份重新解析项目并执行 allowlist 检查，再用 Webhook 管理凭据调用 GitLab Project Hooks API。创建内容固定为 `Pipeline events=true`、`Push/Tag/Job 等事件=false`、`SSL verification=true`。
6. 对同一回调 URL 重复点击是幂等校准：Vela 更新已有 Hook 并写入当前回调 secret，因此也可用于 secret 轮换。检测到重复 Hook 时 Studio 会告警，但不会擅自删除额外 Hook。
7. 删除操作只允许删除 URL 与当前 Vela 回调完全匹配的 Hook，不能通过该 API 删除项目中的其他集成。
8. 在 Vela 配置显式的 project/ref 自动化规则；没有匹配规则时即使签名合法也会 fail closed，不会自动创建 Preview。
9. 运行一条 canary Pipeline，验证 `202` 回调、Pipeline 回调列表、审计记录和重复投递幂等。

测试前至少配置一条匹配规则。例如只允许项目 `42` 的 `main` 和 `release/*` Pipeline 登记候选：

```json
[
  {
    "providerId": "corp-gitlab",
    "project": "42",
    "refs": ["main", "release/*"]
  }
]
```

该 JSON 当前通过 `GITLAB_AUTOMATION_RULES_JSON` 装载。测试成功时 Vela 通常返回 `202`，重复 delivery 返回 `200`。常见失败含义：`401` 表示 Secret token 不一致；`403` 表示项目不在 Provider 权限/allowlist 中或 project/ref 规则不匹配；`422` 表示收到的不是完整 Pipeline Hook；`503` 表示 webhook Secret Reference 无法解析或自动化服务不可用。

因此，只做项目目录浏览、来源选择和手工构建时不要求 Webhook；要启用 Pipeline 最终状态回传、自动候选登记或自动 Preview 时必须配置。Provider、Webhook 回调引用、Webhook 管理引用和项目 Hook 均可在 Studio 中管理；`GITLAB_WEBHOOK_URL`、`GITLAB_WEBHOOK_SECRET_REF` 和 `GITLAB_WEBHOOK_MANAGEMENT_SECRET_REF` 仅保留为 bootstrap/灾备配置。

### 4.2 组件来源

保留现有四种 source kind 兼容性，新增明确的 GitLab source kind：

#### Generic Package

```json
{
  "kind": "gitlab-package",
  "providerId": "corp-gitlab",
  "project": "platform/location-guard",
  "packageName": "location-guard",
  "packageVersion": "1.8.0",
  "file": "location-guard.tar.gz"
}
```

#### Job Artifact

```json
{
  "kind": "gitlab-job-artifact",
  "providerId": "corp-gitlab",
  "project": "platform/location-guard",
  "ref": "main",
  "commitSha": "a31f98c...",
  "pipelineId": 1842,
  "jobId": 9917,
  "artifactPath": "dist/location-guard.tar.gz"
}
```

#### Container Image

```json
{
  "kind": "gitlab-container-image",
  "providerId": "corp-gitlab",
  "project": "platform/location-guard",
  "registryRepositoryId": 73,
  "imageRepository": "registry.gitlab.example.com/platform/location-guard",
  "tag": "1.8.0",
  "platform": "linux/amd64",
  "deliveryMode": "offline"
}
```

请求可以只提供可变选择器，例如 tag；解析后的 BuildLock 必须保存 digest。Release 阶段不得仅依赖 tag。

### 4.3 独立组件版本

`BuildRequest` 增加组件版本映射，并保持顶层版本作为兼容默认值：

```json
{
  "version": "2026.10.0",
  "componentVersions": {
    "location-engine": "2.3.1",
    "location-guard": "1.8.0",
    "ui": "4.2.5"
  }
}
```

解析优先级：

```text
component override 显式版本
> componentVersions[componentId]
> Manifest 组件默认版本
> BuildRequest.version（兼容默认）
```

### 4.4 BuildLock 来源身份

BuildLock 中的每个 GitLab 组件至少记录：

```json
{
  "id": "location-guard",
  "version": "1.8.0",
  "uri": "https://gitlab.example.com/api/v4/projects/42/packages/generic/location-guard/1.8.0/location-guard.tar.gz",
  "sha256": "...",
  "sourceIdentity": {
    "providerId": "corp-gitlab",
    "projectId": 42,
    "projectPath": "platform/location-guard",
    "commitSha": "a31f98c...",
    "pipelineId": 1842,
    "jobId": 9917,
    "packageName": "location-guard",
    "packageVersion": "1.8.0",
    "file": "location-guard.tar.gz"
  }
}
```

不同来源允许部分字段为空，但不可变定位信息、内容摘要和解析时间必须存在。凭据、带 secret 的查询参数和临时 token 不得写入 URI 或来源身份。

## 5. 后端边界

建议将 GitLab API 客户端从通用 artifact store 中拆出：

```text
internal/source
  resolver.go                统一 ComponentSourceResolver
  gitlab/
    client.go                GitLab API、认证、分页、错误映射
    package_resolver.go      Generic Package
    job_artifact_resolver.go Job Artifact
    image_resolver.go        Container Registry manifest/digest
```

解析流程：

1. 校验 source schema 和 Provider allowlist。
2. 将 project path 解析为稳定 project ID。
3. 将版本、tag、pipeline/ref 等选择器解析为精确对象。
4. 下载或读取 manifest 并计算 SHA-256/digest。
5. 返回规范化 URI、摘要和 `sourceIdentity`。
6. Conductor 将结果写入 BuildLock，Runner 不再执行二次“最新版本”选择。

建议 API：

| API | 用途 |
|---|---|
| `GET /api/source-providers` | 返回用户有权使用的 Provider，不返回 secret |
| `GET /api/source-providers/{id}/projects?search=&page=&perPage=` | 搜索 allowlist 内项目 |
| `GET /api/source-providers/{id}/packages?project=&search=&page=&perPage=` | 列出 Generic Packages 与版本 |
| `GET /api/source-providers/{id}/package-files?project=&packageId=&page=&perPage=` | 列出指定 Package 版本的精确文件 |
| `GET /api/source-providers/{id}/pipelines?project=&ref=&sha=&page=&perPage=` | 列出匹配 ref/commit 的成功 Pipeline |
| `GET /api/source-providers/{id}/jobs?project=&pipelineId=&page=&perPage=` | 列出成功且制品可用的 Job |
| `GET /api/source-providers/{id}/job-artifact-files?project=&jobId=&page=&perPage=` | 分页列出 Job Artifact ZIP 内的安全精确路径 |
| `POST /api/component-sources/resolve` | 解析并校验来源，返回不可变 URI、摘要和来源身份 |
| `POST /api/integrations/gitlab/events/{providerId}` | 接收经过签名校验的 GitLab webhook |

列表 API 必须有分页、搜索、短时缓存和速率限制；错误应映射为 Vela 结构化错误，不能把 GitLab 原始响应或 token 回显到客户端。

## 6. Studio 交互

组件来源页应将当前自由文本“仓库路径”升级为渐进式选择器：

1. 来源类型：产品默认 / GitLab Package / GitLab Job Artifact / GitLab Container Image / 上传 / URL / 历史构建。
2. GitLab Provider。
3. Project。
4. Package、Pipeline/Job 或镜像仓库。
5. 组件版本、精确文件或 digest。
6. 解析预览：commit、pipeline、文件大小、SHA-256/digest 和发布时间。

为支持大规模产品，界面还应提供：

- 全部使用 Manifest 默认来源；
- 按产品版本推荐兼容组件集合；
- 只显示本次覆盖的组件；
- 批量导入组件版本矩阵；
- 清楚区分可变选择器和已经锁定的不可变来源。

Studio 不得直接请求 GitLab；所有请求必须经 Conductor，以统一执行授权、allowlist、审计和凭据保护。

## 7. GitLab CI 发布约定

Generic Package 是近期推荐的默认交付接口。各组件仓库应统一为：

```text
package name:    <component-id>
package version: <SemVer 或受控发布版本>
file:            <component-id>-<target>.<ext>
```

例如：

```text
location-guard/1.8.0/location-guard-linux-amd64.tar.gz
location-guard/1.8.0/location-guard-windows-amd64.zip
```

流水线发布时应同时产生：

- 组件文件；
- SHA-256；
- 可选 SBOM；
- commit SHA、pipeline ID、构建时间和工具链版本等 provenance 元数据。

CI 上传可使用短期 `CI_JOB_TOKEN`。Vela 在流水线结束后读取私有制品时，应使用只读 Deploy Token 或最小权限 Project Access Token，不能使用个人 PAT。

## 8. 分阶段实施计划

### Phase 1 - Generic Package 产品化与迁移

目标：在不改变现有构建主流程的前提下，让所有现有 Workload 组件无需手工上传或填写 URL 即可从 GitLab 构建产物解析。

实施状态：解析器的项目 allowlist、可强制 `.sha256` sidecar、下载大小/超时限制、Runner 二次摘要验证以及 live gate sidecar 检查已经实现。`products/lsap/product.json` 已迁移为厂商无关的逻辑来源；默认绑定使用正式 `repository=s3`，旧 `repository=minio` 仅作为兼容输入。切换真实 GitLab 绑定与私有 GitLab live 验收仍需部署方提供 base URL、项目 ID/path、Package 名称与文件名约定。

交付：

- 定义组件仓库的 Generic Package 命名、版本、文件名和 checksum 规范。
- 为生产 GitLab 配置只读凭据和项目 allowlist。
- 将现有 `artifact-repository + repository=gitlab:<project>` 能力纳入正式配置和运行手册。
- 将 `products/lsap/product.json` 中适用的 MinIO 默认源迁移为 GitLab 精确 Package 路径。
- CI 为各组件发布 Generic Package 和 SHA-256。
- GitLab live gate 纳入发布前强制检查。
- 增加迁移回退说明；迁移期间允许 GitLab 与 MinIO 来源并存。

验收：

- 一个包含多个 Workload 的 Preview 构建能够完全从私有 GitLab Generic Packages 获取必需组件。
- 操作者只选择产品版本，不上传组件、不复制下载 URL。
- BuildLock 中每个必需组件都有精确 URI 和 SHA-256。
- 无效 token、缺失文件、通配符和 checksum 不一致会产生稳定的结构化错误。
- 现有 MinIO、上传、固定 URL 和历史构建来源保持兼容。

### Phase 2 - 一等 GitLab Provider 与独立组件版本

目标：消除自由文本路径和“所有组件共用一个版本”的限制。

实施状态：后端领域模型已加入 `gitlab-package`、`componentVersions` 和 BuildLock `sourceIdentity`，并保留旧 `artifact-repository` 转换路径。Conductor 已提供安全 Provider 元数据、基于 `membership=true` 的凭证可见项目搜索、可选 allowlist、Generic Package/文件分页查询和来源解析预览 API，并记录目录/解析审计事件。Provider 可在 Studio 通过 `GET/POST/PUT /api/settings/gitlab-provider` 使用组织级 Service Account PAT 或 Group Access Token 配置、测试、持久化并热切换，token 只通过统一 Secret Backend 引用解析。Studio 已实现 Provider → Project → Package → Version → File 级联选择；BuildLock 同时保存 GitLab 数字 project ID 和服务端解析的 namespace path 快照。GitLab 组件由 Runner 通过 build-scoped Conductor proxy 下载，Nomad task environment 不注入 GitLab token。真实私有 GitLab live 验收仍需部署方登记 Provider 与 Package 约定后完成。

交付：

- `GitLabProvider` 配置、Secret Backend 引用和项目 allowlist。
- `gitlab-package` source schema 与旧 `artifact-repository` 兼容转换。
- `componentVersions` 请求字段、Manifest 默认组件版本和解析优先级。
- BuildLock `sourceIdentity`、数据库迁移、OpenAPI 和 JSON Schema 更新。
- GitLab 项目、Package、版本和文件查询 API。
- Studio 的 Provider → Project → Package → Version → File 选择器。
- Provider、项目和制品解析审计事件。

验收：

- 同一次产品构建可以选择至少两个不同的组件版本。
- Studio 不要求用户输入 GitLab API URL 或编码后的 project path。
- token 不出现在 API 响应、BuildLock、Nomad task environment 或日志中。
- Release Gate 拒绝未固定组件版本或未计算摘要的 GitLab Package。
- 旧 Manifest 无需立即修改即可继续构建。

### Phase 3 - GitLab CI Job Artifact

目标：消费尚未发布为正式 Package、但已经由成功 CI Job 产出的 Preview 制品。

实施状态：`gitlab-job-artifact` 后端解析、成功 Pipeline/Job 目录 API、受限 ZIP 文件枚举、过期/擦除/身份漂移校验、BuildLock 来源身份、Runner 代理二次摘要校验和 Release 默认阻止策略已经实现。Studio 已提供 Provider → Project → ref/commit → Pipeline → Job → artifact path 选择器，并明确显示过期时间与“仅 Preview”策略。真实私有 GitLab live 验收仍需部署方提供 Provider、项目、Pipeline/Job 和 Artifact 保留策略后完成。

交付：

- `gitlab-job-artifact` source schema。
- 按 branch/tag/commit 查询成功 Pipeline 和 Job Artifact 的 API。
- Job Artifact 内精确文件解析、大小限制、流式下载和 SHA-256。
- Studio 的 Pipeline、Job 和 artifact path 选择器。
- BuildLock 记录 project、commit、pipeline、job 和 artifact path。
- Job Artifact 过期检测和清晰的构建前错误。

验收：

- 操作者可以从指定 commit 的成功 Pipeline 选择单个文件进行 Preview 构建。
- Vela 不接受运行中、失败或被取消 Job 的制品。
- 相同 BuildLock 重试时仍指向相同 pipeline/job/file；制品已过期时明确失败，不静默选择新流水线。
- 默认禁止将有过期策略的 Job Artifact 直接发布为 Release，除非已晋升到 Generic Package 或受控对象存储。

### Phase 4 - GitLab Container Registry 与离线镜像

目标：对 Docker Workload 使用镜像 digest，而不是要求 GitLab CI 额外导出未关联的 tar.gz。

实施状态：后端、Runner 与 Studio 已实现。Conductor 使用服务端 Provider 凭据浏览 allowlist 内项目的 Registry repository/tag，将 tag 或输入 digest 解析为指定 `linux/amd64` 或 `linux/arm64` 平台的 OCI/Docker manifest digest，并校验 repository 归属、digest、平台、manifest/config/layer 摘要与镜像总大小。BuildLock 已记录 repository、tag、digest、平台、media type、大小、交付模式、策略状态及可选 SBOM/provenance URI。在线模式将 Workload image 改写为 `repository@sha256:...`；离线模式由 Conductor 流式构造 OCI archive，Runner 通过 build-scoped proxy 下载并再次校验 `index.json` 与锁定 manifest blob。Release Gate 已加入 `release.gitlab-image-digest` 与 `release.gitlab-image-policy`；签名和漏洞状态当前默认为 `not-required`，可信 verifier/scanner 接入仍属于 Phase 6，Manifest 自报状态不会被信任。Studio 已实现 Provider → Project → Repository → Tag → Platform → Delivery Mode 级联选择、解析预览，并通过单元测试、桌面和窄屏浏览器验收。真实私有 GitLab live 验收仍需部署方提供 Provider、Registry、项目、镜像/tag、目标平台与保留/安全策略。

交付：

- `gitlab-container-image` source schema。
- tag → OCI manifest digest 解析、多架构 manifest 选择和 registry 认证。
- BuildLock 记录仓库、平台、digest 和可选 SBOM/provenance。
- 在线交付模式生成 digest-pinned Compose image。
- 离线交付模式由 Conductor 流式构造 OCI archive，Runner 经 build-scoped proxy 下载并复核锁定摘要。
- 镜像体积、平台、digest 与供应链策略门禁；可信签名和漏洞状态由 Phase 6 verifier/scanner 提供。

验收：

- 同一个 tag 后续被移动不会改变已生成 BuildLock 的实际镜像。
- Linux 安装包能在在线模式使用 digest 拉取，或在离线模式包含可导入镜像。
- amd64/arm64 选择明确，平台不匹配在调度前失败。
- Release Gate 能拒绝未锁定 digest 或不满足安全策略的镜像。

### Phase 5 - GitLab Pipeline 联动与自动组装

目标：减少人工选择，在组件流水线和 Vela 产品构建之间建立受控联动。

实施状态：后端与 Studio 联动能力均已实现。Conductor 提供独立鉴权的 Pipeline webhook、基于 delivery UUID 的确定性幂等、Provider 项目二次校验、项目/ref 自动化规则、候选登记、受控 release manifest 自动组装、异步 Pipeline trigger、BuildLock Pipeline 身份和 GitLab commit status 回写。Vela 还可使用独立的 `api`/Maintainer 管理凭据创建、幂等校准、检查或安全删除项目 Pipeline Hook，日常 Provider token 仍可保持只读。自动组装只创建 `pending_approval` Preview，不会把 GitLab success 直接提升为 Release。Studio 已提供 Provider/project/ref/variables trigger、Project Webhook 管理和 Pipeline 回调列表，可追踪 pipeline/commit、Vela 状态、关联 Build、失败原因与 compatibility ID；viewer 无法触发 Pipeline 或管理 Hook，变量值不会在事件表中回显。真实私有 GitLab live 验收仍需部署方登记三个凭据边界、规则、项目/ref 并执行 canary。

交付：

- GitLab webhook endpoint、签名/secret 校验、幂等键和重放保护。
- 组件流水线成功后登记候选制品或触发产品 Preview。
- 可选的 Vela → GitLab pipeline trigger；异步等待而非长 HTTP 请求阻塞。
- 产品兼容矩阵或 release manifest，声明一组已验证组件版本。
- Pipeline 状态、失败原因和来源身份在 Studio 中可追踪。
- GitLab deployment/status 回写，但 Vela 仍是产品发布状态的权威来源。

当前回调契约：

- `POST /api/integrations/gitlab/events/{providerId}` 接受 GitLab Pipeline Hook；请求必须携带 `X-Gitlab-Event-UUID`，并使用 `X-Gitlab-Token`，或 `X-Vela-Signature: sha256=<HMAC>`。
- 原生 Pipeline Hook 无 `releaseManifest` 时，成功流水线只登记为候选。CI 可在同一 envelope 顶层附加 `releaseManifest`，声明 `productId`、target/profile、版本、兼容矩阵 ID、组件版本和来源覆盖。
- `GITLAB_AUTOMATION_RULES_JSON` 为空或无匹配项时默认拒绝。只有 rule 与 release manifest 都显式开启 `autoPreview`，才创建 Preview。
- release manifest 只接受 GitLab Package、Job Artifact 或 Container Image；Job Artifact 的 commit/pipeline 必须与 webhook 完全一致。
- delivery audit ID 与 Build ID 由 provider + delivery UUID 确定性派生；JSON/PostgreSQL store 都按 ID 去重。
- `POST /api/source-providers/{id}/pipeline-triggers` 只创建 GitLab Pipeline 并返回 `202`，不在请求内等待完成；最终状态由后续 webhook 关联。
- 状态回写为 best-effort。审批、Runner、Preview 验证和 Release Gate 始终由 Vela 判定，回写失败只产生 warning 审计。

验收：

- 重复 webhook 不会创建重复构建。
- 不在 allowlist 的项目、分支或 pipeline 不能触发产品构建。
- 从组件 commit 到最终 Vela Release Evidence 可以双向追踪。
- GitLab pipeline 成功不等于 Vela Release；仍必须通过审批、Preview 验证和 Release Gate。

### Phase 6 - 生产安全与供应链治理

目标：把 GitLab 集成提升为可长期运行、可审计和可恢复的生产供应链。

实施状态：密钥引用治理、分场景认证、Provider live readiness、可观测性和 Provider 韧性批次已完成。Product Manifest 使用厂商无关的 `managed/sourceRef`，部署侧 `COMPONENT_SOURCE_BINDINGS_FILE` 可绑定 S3-compatible、GitLab 或其他受控来源，BuildLock 保存解析后的具体来源和不可变身份。默认 `products/source-bindings.json` 保留 S3 回退；`products/source-bindings.gitlab-canary.json` 仅切换一个组件；`products/source-bindings.gitlab.json` 是全量 GitLab 模板。GitLab Provider 已迁入管理后台：管理员登记一次组织级 token 引用，即可通过搜索下拉选择该身份可见项目；空 allowlist 以 GitLab 权限为边界，非空 allowlist 再做平台侧收窄。Provider token、Webhook 回调 secret 和 Project Hooks 管理 token 均使用受治理引用并按请求解析；Vela 可在选定项目创建/校准/删除精确回调 URL 的 Pipeline Hook。`GITLAB_REQUIRE_SECRET_REFS=true` 可禁止原始 token/secret。Vela 提供密钥引用 CRUD、RBAC、在线验证、版本/轮换/到期元数据、共享并发/速率限制、GET/HEAD 退避重试、熔断器、短期 Catalog 缓存、Provider readiness API、低基数 GitLab 指标、Prometheus 告警、Grafana Dashboard、Alertmanager GitLab 专项路由和 Studio 状态页。可信签名/漏洞验证器与真实私有 GitLab live acceptance 仍待完成。

交付：

- Deploy Token、Project Access Token、CI Job Token 的分场景认证适配。（已完成）
- GitLab 凭据通过 Vault/Nomad Variables 等 Secret Backend 注入并支持轮换。
- API 限流、分页缓存、熔断、超时、下载大小和并发限制。（已完成）
- SBOM、签名、provenance 和漏洞策略接入 Release Gate。
- GitLab 不可用、token 过期、Package 被删除和 Job Artifact 过期的告警与恢复流程。
- Provider live readiness、指标、Studio/Grafana 仪表盘和通知路由。（已完成）
- 旧 `GITLAB_PACKAGE_TOKEN` 环境变量迁移与弃用周期。（已完成：`allow` → 默认 `warn` → 生产 `deny`）

验收：

- 凭据轮换不需要修改 Product Manifest。
- 生产 Release 可证明组件来自允许的项目、不可变 commit/pipeline 和已验证摘要或 digest。
- GitLab 故障不会造成错误来源回退或错误发布；失败状态可观测且可安全重试。
- 安全审计能够从 Release Evidence 还原每个组件的来源和验证结果，但无法获得任何 secret。

## 9. Phase 依赖与建议顺序

```mermaid
flowchart LR
  P1[Phase 1<br/>Generic Package 产品化] --> P2[Phase 2<br/>Provider + 独立版本]
  P2 --> P3[Phase 3<br/>Job Artifact]
  P2 --> P4[Phase 4<br/>Container Registry]
  P3 --> P5[Phase 5<br/>Pipeline 联动]
  P4 --> P5
  P2 --> P6[Phase 6<br/>生产治理]
  P5 --> P6
```

建议先完成 Phase 1 和 Phase 2。它们解决当前最直接的问题：取消重复上传/URL 输入，并支持不同 Workload 组件独立版本。Job Artifact 和主动触发 Pipeline 应在一等 Provider、独立版本和不可变来源身份稳定后再实现。

Phase 3 与 Phase 4 可以独立排期：大量非容器组件优先 Phase 3；以 Docker Workload 和离线交付为主时优先 Phase 4。Phase 6 的基础安全要求应随各 Phase 同步实现，最终再做统一生产验收。

## 10. 非目标与决策记录

- 不把 GitLab 当作 Vela 的审批和 Release 状态机替代品。
- 不允许 Studio 直接持有 GitLab token 或绕过 Conductor 访问 GitLab。
- 不默认在 Vela Runner 中执行任意 GitLab 仓库的 `.gitlab-ci.yml` 或未经审查的构建脚本。
- 不用短期 Job Artifact 替代需要长期保留或 WORM 的 Release 制品与审计证据。
- 不把可移动 tag、branch、`latest` 或“最近一次成功流水线”直接写成 Release 的最终来源。
- 不为 GitLab 通配符检索牺牲可复现性；可变选择只用于解析阶段，BuildLock 始终保存精确结果。

## 11. 文档与契约同步清单

每个实现 Phase 完成时同步更新：

- `docs/openapi.yaml`；
- `docs/product-manifest.schema.json`；
- `docs/api.md`；
- `docs/operation-guide.md`；
- `docs/production-readiness.md`；
- `docs/backend-architecture.md`；
- `.env.example`；
- 对应的数据库迁移、单元测试、集成测试和 live gate。
