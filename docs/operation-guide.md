# Vela 操作文档

本文档面向 Vela 的产品、QA、研发、发布和运维人员，说明产品配置、候选构建、QA 资格、双轨发布说明、受控 Repackage 和通道分发的操作流程。

## 1. 系统定位

Vela 是一个内部安装包构建控制台，用来集中管理产品打包配置，并把实际构建任务交给受控 Runner 执行。

当前系统覆盖的核心目标：

- 管理产品 Manifest、Profile 覆盖、客户覆盖和历史版本。
- 支持 Linux 与 Windows 两类构建目标。
- 构建候选安装包，QA 按 beta、rc、stable 通道授予资格，Build 状态保持 `succeeded`。
- 产品说明与研发说明独立确认，发布单绑定同版本 QA Build 后按原 BuildLock 重封包。
- 通过文档、漂移、字节完整性和冒烟检查后原子切换通道指针；stable 要求管理员终审和职责分离。
- Runner 可以本地单次执行，也可以通过 Nomad 调度到 Linux Docker Runner 或 Windows raw_exec Runner。

当前不覆盖的内容：

- 用户认证和权限控制目前是 P1 基础能力：本地默认关闭；生产可通过 `AUTH_ENABLED=true` 和 bearer token 开启；静态 token、OIDC/JWKS JWT、前端 OIDC 登录、Authorization Code + PKCE、可选服务端 session/token broker、持久化 session store 和 logout/revoke 已有 MVP，生产 IdP 真实验收和 refresh-token 轮换策略仍属于 P1 后续工作。
- 产品真实业务打包脚本仍需要由产品侧提供，例如 Inno Setup、WiX、签名命令、定制 Linux 打包命令。
- Windows 默认使用锁定 `setup.iss` 与本机 ISCC 生成真实安装器；缺模板/编译器明确失败。候选可显式用 fixture 验控制面，release_repackage 不能用 fixture；配置签名后必须真实 sign 和 verify。

## 2. 角色与职责

认证开启时按动作授权，角色不是简单的权限继承：

| 角色 | 主要操作 |
|---|---|
| `admin` | 配置、QA、发布；stable 终审、通道策略与回滚；终审身份必须不同于创建人及所有源 QA 验证人 |
| `operator` | Manifest/Overlay、候选构建、研发说明、漂移确认、建发布单、Repackage、beta/rc 发布；不能替 QA 验收或确认产品说明 |
| `qa` | 候选构建、上传覆盖、QA 资格、绑定/解绑、Repackage、beta/rc 发布、单组件下载；不能改产品配置或研发说明 |
| `product` | 查看平台数据、编写/确认产品说明；发布后仅修改产品说明块 |
| `viewer` | 只读观测及平台安装包下载；新组件目录可浏览但不能下载组件字节 |
| `runner` | 仅执行 attempt 范围系统 API，不参与用户登录或发布决策 |

## 3. 系统组成

主要目录：

```text
conductor/              Go API 服务
studio/             React 18 + Ant Design 5 + Strict TypeScript 管理后台
products/             产品 Manifest、Profile 覆盖、客户覆盖
runner/               Bun Runner，负责领取任务和执行打包
infra/nomad/          Nomad Linux/Windows 节点配置
infra/windows/        Windows Runner 准备和启动脚本
docs/                 架构、API、Runner 生命周期和本文档
lsapctl/              Linux 包生命周期管理工具
```

运行时组件：

```text
管理后台 -> Go API -> PostgreSQL/JSON Store
                  -> 产品 Manifest 文件
                  -> Nomad
                  -> MinIO 或本地制品存储

Nomad -> Linux Runner: Docker + Bun + Dagger
Nomad -> Windows Runner: raw_exec + Bun + Inno Setup/WiX/SignTool
```

## 4. 本地启动

### 4.1 启动 PostgreSQL

默认使用 PostgreSQL：

```bash
docker run -d --name packaging-postgres \
  -e POSTGRES_USER=packaging \
  -e POSTGRES_PASSWORD=packaging \
  -e POSTGRES_DB=packaging \
  -p 5432:5432 postgres:16
```

默认数据库连接：

```text
postgres://packaging:packaging@127.0.0.1:5432/packaging?sslmode=disable
```

### 4.2 启动后端

```bash
cd conductor
go run ./cmd/server
```

常用环境变量：

```bash
PORT=8080
STORE_DRIVER=postgres
DATABASE_URL=postgres://packaging:packaging@127.0.0.1:5432/packaging?sslmode=disable
PRODUCTS_DIR=../products
DRY_RUN=true
```

说明：

- `DRY_RUN=true` 时不会真正提交 Nomad，只进入队列，便于本地调试；默认候选创建即入队。
- 如果要接入真实 Nomad，需要设置 `DRY_RUN=false`、`NOMAD_ADDR`、`PACKAGING_RUNNER_IMAGE`、`PACKAGING_API_URL` 等变量。
- 本地默认 `AUTH_ENABLED=false`，无需登录即可走完整流程。
- 生产或权限验收可以设置：

```bash
AUTH_ENABLED=true
AUTH_ADMIN_TOKEN=<admin-token>
AUTH_OPERATOR_TOKEN=<operator-token>
AUTH_QA_TOKEN=<qa-token>
AUTH_PRODUCT_TOKEN=<product-token>
AUTH_VIEWER_TOKEN=<viewer-token>
AUTH_RUNNER_TOKEN=<runner-token>
```

所有受保护 API 都校验 bearer token。beta/rc 发布允许 admin/operator/qa，stable 仅 admin，且认证开启时执行职责分离。原有上传下载策略保持不变；新增通道 latest/download 使用独立的 platform/token/public 策略。Runner 仍需系统 bearer 与本次派发 capability，不能使用用户令牌。

如果要接入企业身份源，可以在 `AUTH_ENABLED=true` 的基础上启用 OIDC/JWKS bearer JWT 验证：

```bash
OIDC_ISSUER=https://idp.example.com/realms/packaging
OIDC_AUDIENCE=vela
OIDC_JWKS_URL=https://idp.example.com/realms/packaging/protocol/openid-connect/certs
OIDC_TOKEN_URL=https://idp.example.com/realms/packaging/protocol/openid-connect/token
OIDC_CLIENT_ID=packaging-admin
# 如果 IdP 使用 confidential client，再配置 OIDC_CLIENT_SECRET
OIDC_CLIENT_SECRET=
OIDC_ROLE_CLAIM=roles
OIDC_ADMIN_ROLE=admin
OIDC_OPERATOR_ROLE=operator
OIDC_QA_ROLE=qa
OIDC_PRODUCT_ROLE=product
OIDC_VIEWER_ROLE=viewer
# 可选：启用后端 token broker，让浏览器拿平台 session token 而不是直接保存 IdP token
AUTH_SESSION_HMAC_KEY=<32+ bytes random secret>
AUTH_SESSION_TTL_SECONDS=3600
# 可选：生产建议开启，支持服务端 session 撤销和 logout
AUTH_SESSION_STORE_ENABLED=true
```

后端支持 RS256 JWT，并校验签名、issuer、audience、`exp` 和可选 `nbf`。角色 claim 可为字符串、空格/逗号分隔字符串或字符串数组；多角色按 `admin > operator > qa > product > viewer` 映射。OIDC principal 以 `oidc:<sub>` 记录审计身份。Runner 使用独立 `AUTH_RUNNER_TOKEN`，不参与 OIDC 角色映射。

如果配置了 `OIDC_TOKEN_URL`、`OIDC_CLIENT_ID` 和 `AUTH_SESSION_HMAC_KEY`，后端会启用 `POST /api/auth/oidc/token`。该接口接收浏览器回调中的 `code`、PKCE `codeVerifier` 和 `redirectUri`，由后端向 IdP token endpoint 换取 token，再用同一套 OIDC/JWKS 规则校验身份，最后签发平台短期 session token。这样浏览器后续保存的是平台 token，IdP access token 不必直接暴露给前端业务代码。

默认 session token 是 HMAC 签名的短期 bearer token，后端只校验签名和过期时间。生产建议设置 `AUTH_SESSION_STORE_ENABLED=true`，此时 broker 会把 session 写入当前 backend store，token 内包含 `sessionId`，后端每次认证都会确认 session 未过期且未撤销。管理后台“清除令牌”会调用 `POST /api/auth/logout`，服务端会撤销持久化 session；静态 token 或原始 IdP token 的 logout 是服务端 no-op，只清除浏览器本地 token。当前 token 仍是 bearer token，不是 HttpOnly Cookie；如果要做 refresh token 隔离，可以在此 session store 基础上继续增加 refresh token 轮换。

OIDC 配置可以用 Python 验收脚本检查：

```bash
python scripts/oidc_check_cli.py check \
  --issuer "$OIDC_ISSUER" \
  --audience "$OIDC_AUDIENCE" \
  --jwks-url "$OIDC_JWKS_URL" \
  --discovery-url "$OIDC_ISSUER/.well-known/openid-configuration" \
  --authorization-url "$OIDC_AUTHORIZATION_URL" \
  --token-url "$OIDC_TOKEN_URL" \
  --role-claim roles \
  --expected-role operator \
  --token "$OIDC_CHECK_TOKEN" \
  --api-url http://127.0.0.1:8080
```

脚本会检查 discovery 文档、JWKS 是否包含可用 RS256 signing key、token 的 issuer/audience/role/subject/exp claim，并可调用后端受保护接口验证后端是否真正接受该 token。生产验收建议加 `--production`，它会要求 HTTPS、discovery 对齐、提供 token，并要求 `--api-url` 完成 live acceptance。签名验收由后端完成；脚本本身不保存 token，也不输出 token 内容。

生产模式还会强制提供 authorization endpoint、token endpoint 和 expected role，并校验 JWT 未过期；如果 token 带 `nbf`，脚本会确认它已经生效。这样可以避免只验证了“有一个 JWKS 和 token”，但没有验证真实登录流、角色映射和后端受保护接口的情况。

如果生产启用了服务端 broker，还可以用一次性 Authorization Code + PKCE verifier 做 live 验收：

```bash
python scripts/oidc_check_cli.py check \
  --api-url https://packaging-api.example.com \
  --broker-live \
  --broker-code "$OIDC_BROKER_CODE" \
  --broker-code-verifier "$OIDC_BROKER_CODE_VERIFIER" \
  --broker-redirect-uri "$OIDC_REDIRECT_URI" \
  --broker-logout \
  --require-session-store
```

该检查会调用 `/api/auth/oidc/token` 换取平台 session token，再用这个 token 调后端受保护接口；`--broker-logout --require-session-store` 会要求 broker 返回 `sessionId`、logout 返回 `revoked=true`，并在 logout 后再次使用同一 token 调受保护接口，必须得到 401/403，用于确认持久化 session store 和撤销链路生效。完整验收说明见 [生产级身份与对象锁验收](production-readiness.md)。

管理后台通过 `GET /api/auth/config` 动态显示 OIDC 登录入口。生产配置应在“平台 → 安全设置”中维护并先执行 JWKS 测试；以下前端构建变量只作为 API 不可达时的灾备 fallback：

```bash
VITE_OIDC_AUTHORIZATION_URL=https://idp.example.com/realms/packaging/protocol/openid-connect/auth
VITE_OIDC_CLIENT_ID=packaging-admin
VITE_OIDC_SCOPE="openid profile email"
VITE_OIDC_RESPONSE_TYPE=code
VITE_OIDC_TOKEN_URL=https://idp.example.com/realms/packaging/protocol/openid-connect/token
# 如果使用后端 broker，改用：
# VITE_OIDC_BROKER_URL=/api/auth/oidc/token
VITE_OIDC_REDIRECT_URI=http://localhost:5173/
VITE_OIDC_ROLE_CLAIM=roles
VITE_OIDC_ADMIN_ROLE=admin
VITE_OIDC_OPERATOR_ROLE=operator
VITE_OIDC_QA_ROLE=qa
VITE_OIDC_PRODUCT_ROLE=product
VITE_OIDC_VIEWER_ROLE=viewer
```

配置后，“访问令牌”弹窗会出现“使用 OIDC 登录”。推荐生产配置使用 `VITE_OIDC_RESPONSE_TYPE=code`，前端会生成 PKCE `code_verifier` / `code_challenge`。如果配置 `VITE_OIDC_BROKER_URL=/api/auth/oidc/token`，回调拿到 `code` 后会交给后端 broker 换取平台 session token；如果配置 `VITE_OIDC_TOKEN_URL`，则由浏览器直接向 IdP token endpoint 换取 `access_token` 或 `id_token`。如果企业 IdP 或本地测试仍使用旧模式，可以设置 `VITE_OIDC_RESPONSE_TYPE=token`，登录回调直接携带 `access_token`。

“安全设置”只需先填写 Issuer，点击“从 Issuer 发现”即可读取标准 OpenID Configuration 并自动填入 Authorization、Token 和 JWKS 端点；服务端会拒绝 issuer 不一致或端点格式不安全的发现文档。保存认证配置时会先解析 OIDC Client Secret / Session HMAC 的 Secret Reference、请求 JWKS 并确认至少存在一个 key，然后热应用并写入 `system_settings`。启用认证但既没有完整 OIDC，也没有启动 `AUTH_ADMIN_TOKEN` 时会被拒绝，避免锁死管理面。静态 admin/operator/viewer/runner token 不可在 UI 中编辑、不会写入数据库；它们只保留为部署和灾难恢复信任根。

前端把最终 token 存入当前浏览器 `localStorage`，后续 API 请求自动带 `Authorization: Bearer ...`。前端会从 JWT role claim 或 broker 返回角色推导按钮权限显示；最终权限仍以后端 OIDC/JWKS 校验、session token 验签、session store 撤销状态和角色映射为准。

### 4.3 启动前端

```bash
cd studio
npm install
npm run dev
```

前端默认访问：

```text
http://localhost:5173
```

如果后端开启了 `AUTH_ENABLED=true`，打开管理后台后点击顶部的“免登录/角色”按钮，填入对应 token。这个 token 可以是平台静态 token，也可以是符合后端 OIDC 配置的 access token：

- 管理员：`AUTH_ADMIN_TOKEN`，执行管理动作；stable 终审仍受身份分离约束。
- 操作员：`AUTH_OPERATOR_TOKEN`，维护配置、候选构建和研发说明，确认漂移，执行 beta/rc 发布。
- QA：`AUTH_QA_TOKEN`，验收成功候选、绑定发布单、Repackage 和 beta/rc 发布。
- 产品：`AUTH_PRODUCT_TOKEN`，编写和确认产品说明。
- 只读：`AUTH_VIEWER_TOKEN`，查看平台数据并按下载策略获取安装包。

前端会把 token 保存在当前浏览器 `localStorage`，后续 API 请求和制品下载会自动带上 `Authorization: Bearer ...`。角色选择用于前端按钮禁用和提示；最终权限以后端 token 校验为准。清除令牌后前端回到本地免登录显示模式。

前端 API 地址：

```bash
VITE_API_URL=http://localhost:8080
```

## 5. 管理后台页面说明

当前管理后台是 Dashboard Admin 风格，主要页面如下：

| 页面 | 用途 |
|---|---|
| 总览 | 查看活跃任务、成功率、可发布 Release、发布阻塞、最近构建和平台资产 |
| 创建构建 | 选择产品、target、profile、customer、version、组件来源和配置覆盖，提交构建申请 |
| 构建记录 | 审批、拒绝、取消、重试、验证 Preview、发布 Release、查看详情 |
| Manifest | 编辑产品 Manifest，执行结构化编辑、校验、功能检查、Dry Run、历史恢复和差异查看 |
| 覆盖配置 | 管理 Profile 覆盖和客户覆盖 |
| 制品上传 | 上传手动制品，供组件选择 `manual-upload` 时使用 |
| 审计中心 | 查询审计事件，按 action/resource/build/product/upload 过滤，并导出带 digest、签名和对象锁证据的归档 |
| 构建详情 | 查看概要、最终配置、组件锁定、workloads、发布门禁、可复现报告、审计、Build Lock 和日志 |

操作建议：

1. 先在 Manifest 页面维护产品定义。
2. 使用 Dry Run 检查 Manifest 能否生成 Build Lock。
3. 在创建构建页面创建 Preview。
4. 构建成功后进入构建详情检查日志、制品、Build Lock 和发布门禁。
5. Preview 验证通过后，再尝试 Release 发布。

## 6. 产品 Manifest 管理

产品 Manifest 默认存放在：

```text
products/{productId}/product.json
```

示例：

```text
products/lsap/product.json
```

Manifest 主要字段：

| 字段 | 说明 |
|---|---|
| `id` | 产品 ID，和目录名保持一致 |
| `name` | 产品中文名称 |
| `description` | 产品说明 |
| `targets` | 支持的构建目标，只允许 `linux`、`windows` |
| `targetConfig` | 每个 target 的安装目录、包名、模板和目标默认配置 |
| `profiles` | 环境列表，例如 `qa`、`prod` |
| `versions` | 可选版本，例如 `latest`、`1.0.0` |
| `components` | 构建输入组件列表 |
| `workloads` | 安装后运行负载，例如 Docker 容器或 systemd 服务 |
| `config` | 产品默认配置，例如端口、客户信息、模块开关 |

### 6.1 target 配置

Linux 示例：

```json
{
  "installDir": "/opt/lsap",
  "packageName": "lsap-linux-x86_64",
  "templates": {
    "lsap-version.txt": "linux/version.template.txt"
  },
  "config": {
    "runtime": "docker-compose"
  }
}
```

Windows 示例：

```json
{
  "installDir": "C:\\Program Files\\LSAP",
  "packageName": "lsap-windows-x64-setup",
  "templates": {
    "lsap-version.txt": "windows/version.template.txt"
  },
  "config": {
    "installer": "inno"
  }
}
```

`templates` 的键为打包上下文内的安全输出相对路径，值为产品目录内 UTF-8 模板源文件相对路径。例如源文件内容为 `LSAP {{version}}`，生成候选 Build 时将内容快照写入 `BuildLock.templates`，Runner 只渲染快照，不在重封包时回读磁盘。`docker-compose.yml` 与 `setup.iss` 可分别覆盖 Linux/Windows 打包模板；其它输出路径用于配置文件。禁止越界、绝对路径及控制字符，单模板最多 1 MiB；源文件缺失会失败。现有 BuildLock 不回填模板。

功能检查会关注：

- `targets` 是否同时覆盖 Linux/Windows。
- 每个 target 是否存在 `targetConfig`。
- 每个 target 是否配置 `installDir` 和 `packageName`。

### 6.2 组件来源

组件定义在 `components` 中。当前支持四类来源：

| kind | 用途 |
|---|---|
| `artifact-repository` | 从制品仓库读取，例如 S3 bucket/object |
| `manual-upload` | 使用后台上传的文件 |
| `fixed-url` | 使用固定 URL 或对象地址 |
| `previous-build` | 使用历史构建输出 |

制品仓库组件示例：

```json
{
  "id": "location-guard",
  "type": "docker-image",
  "required": true,
  "source": {
    "kind": "artifact-repository",
    "repository": "s3",
    "path": "artifact/Publish/location-guard/main/{{version}}/location-guard-*.tar.gz"
  }
}
```

仓库路径约定：

- `repository=s3` 或空值：`path` 可以写 `bucket/object`，也可以在配置了默认 `S3_BUCKET` 时只写 `object`；S3-compatible 后端和本地 `ARTIFACT_ROOT` 支持 `*` 通配符，Preview 会解析为最新匹配文件并计算 sha256。
- `repository=<bucket>`：S3-compatible 后端会把 `repository` 当作 bucket，`path` 当作 object key。
- `repository=minio` 仅是历史绑定兼容别名，新配置不要使用。
- `repository=gitlab`：需要配置 `GITLAB_PACKAGE_BASE_URL`，`path` 写 `project/package/{{version}}/file`，例如 `42/location-guard/{{version}}/location-guard.tar.gz`。
- `repository=gitlab:<project>`：project 写在 repository 中，`path` 写 `package/{{version}}/file`，例如 `location-guard/{{version}}/location-guard.tar.gz`。
- GitLab project 可以使用数字 ID，也可以使用 URL 编码后的项目路径，例如 `platform%2Fbackend`。GitLab source 目前只支持精确文件，不支持通配符；API 会下载 package 文件计算 sha256，Runner 随后通过 build-scoped Conductor proxy 获取并复核同一锁定内容，不持有 GitLab 凭据。
- 生产环境应设置 `GITLAB_PACKAGE_ALLOWED_PROJECTS`。条目可以是精确 project ID/path，或以 `/*` 结尾的 namespace，例如 `42,platform/*`。未配置时为兼容旧部署允许全部项目。
- 设置 `GITLAB_PACKAGE_REQUIRE_SHA256=true` 后，Conductor 还会下载 `<file>.sha256`，并在创建 BuildLock 前拒绝缺失、格式错误或摘要不匹配的组件。
- Runner 下载任何带 BuildLock `sha256` 的组件后都会重新计算摘要；GitLab 中同名文件在解析后被替换会导致任务失败，而不会被静默打入安装包。

手动上传组件示例：

```json
{
  "id": "license",
  "type": "license",
  "required": false,
  "source": {
    "kind": "manual-upload",
    "accept": [".lic", ".json"]
  }
}
```

Release 可复现要求：

- Release 不允许组件版本仍是 `latest`。
- Release 不允许组件 URI 包含 `*` 通配符。
- 必需组件必须在 Build Lock 中锁定具体 URI。
- Preview 阶段可以使用 `latest` 和通配符做验证，但不能直接发布为 Release。

### 6.3 workload 配置

`workloads` 描述安装后服务如何运行。

Docker workload 示例：

```json
{
  "id": "location-guard",
  "runtime": "docker",
  "component": "location-guard",
  "module": "map",
  "docker": {
    "image": "location-guard:{{version}}",
    "containerName": "lsap-location-guard",
    "ports": ["{{ports.web}}:8080"],
    "volumes": [
      "{{installDir}}/conf/location-guard:/app/conf",
      "{{installDir}}/logs/location-guard:/app/logs"
    ],
    "environment": {
      "CUSTOMER_NAME": "{{customer.name}}",
      "MYSQL_ROOT_PASSWORD": "secret:db/root-password"
    },
    "restart": "unless-stopped"
  }
}
```

`secret:<name>` 或 `secret://<name>` 表示 secret 引用，不应写入明文。Build Lock 会保留引用；真实值只在 Runner 渲染安装上下文时注入。

systemd workload 示例：

```json
{
  "id": "location-worker",
  "runtime": "systemd",
  "component": "location-worker",
  "module": "camera",
  "systemd": {
    "unitName": "lsap-location-worker.service",
    "workingDirectory": "{{installDir}}/services/location-worker",
    "execStart": "{{installDir}}/services/location-worker/location-worker --config {{installDir}}/conf/location-worker.yaml",
    "restart": "always"
  }
}
```

校验规则：

- `runtime` 只能是 `docker` 或 `systemd`。
- workload 引用的 `component` 必须存在。
- workload 可以通过 `module` 和 `config.modules` 联动开关。

### 6.4 Profile 和客户覆盖

Profile 覆盖：

```text
products/{productId}/profiles/{profile}.json
```

客户覆盖：

```text
products/{productId}/customers/{customer}.json
```

配置合并优先级：

```text
构建表单覆盖 > 构建变量 > 客户覆盖 > Profile 覆盖 > target 默认配置 > 产品默认配置
```

建议：

- `qa` 或 `preview` 用于 Preview 验证。
- `prod` 或 `release` 用于 Release 候选。
- 客户差异尽量放在客户覆盖里，不要复制整份 Manifest。

### 6.5 Manifest 编辑流程

在管理后台进入 Manifest 页面：

1. 选择产品。
2. 点击“加载”读取当前 Manifest。
3. 在“编辑”页签修改 JSON，或在“结构化”页签修改常见字段。
4. 在“校验”页签查看 schema 和业务校验结果。
5. 在“功能检查”页签确认 Linux/Windows、Preview、Release 可复现能力。
6. 点击“Dry Run”用当前构建参数解析 Manifest，检查 Build Lock 预览。
7. 确认无误后点击“保存 Manifest”。
8. 如果保存后发现问题，可在“历史”页签恢复到旧 revision。

Manifest API：

```http
GET /api/products/{id}/manifest
PUT /api/products/{id}/manifest
POST /api/products/{id}/manifest/dry-run
GET /api/products/{id}/manifest/revisions
POST /api/products/{id}/manifest/revisions/{revision}/restore
```

Dry Run 请求示例：

```json
{
  "manifest": {},
  "target": "linux",
  "profile": "qa",
  "customer": "example-customer",
  "version": "1.0.0",
  "releaseChannel": "preview",
  "configOverrides": {},
  "componentOverrides": {},
  "variables": {}
}
```

Dry Run 只验证和解析，不创建构建记录。

## 7. 创建候选构建

在“创建构建”页面填写：

| 字段 | 说明 |
|---|---|
| 产品 | 选择产品 Manifest |
| 构建目标 | `linux` 或 `windows` |
| Profile | 例如 `qa`、`prod` |
| 客户 | 可选客户覆盖 |
| 版本 | Preview 可以用 `latest` 或固定版本；Release 必须最终使用固定版本 |
| 构建通道 | 当前建议直接创建 `preview` |
| 配置覆盖 | 安装目录、端口、客户名、license、密码策略、模块开关 |
| 组件来源 | 仓库、上传文件、固定 URL、历史构建 |
| 构建变量 | 参与解析的动态变量 |

创建构建 API：

```http
POST /api/builds
```

请求示例：

```json
{
  "productId": "lsap",
  "target": "linux",
  "profile": "qa",
  "customer": "example-customer",
  "version": "1.0.0",
  "releaseChannel": "preview",
  "configOverrides": {
    "installDir": "/opt/customer-lsap",
    "ports": {
      "web": 49000
    },
    "customer": {
      "name": "Customer A",
      "license": "enterprise"
    },
    "database": {
      "passwordPolicy": "strong"
    },
    "modules": {
      "camera": false,
      "push": true
    }
  },
  "componentOverrides": {
    "ui": {
      "kind": "fixed-url",
      "url": "https://artifacts.example.com/ui/dist.zip"
    }
  },
  "variables": {
    "defaultPort": "48000"
  }
}
```

创建成功后默认直接进入 `queued`，并已生成 BuildLock、最终配置与组件锁定信息。产品 Manifest 仅在显式配置 `"candidateApprovalRequired": true` 时让候选停在 `pending_approval`，经审批才入队。用户创建只允许 `kind=candidate`（可省略）；`release_repackage` 仅由发布单内部创建。

## 8. 审批和构建执行

构建状态流转：

```text
queued -> running -> succeeded
pending_approval -> queued -> running -> succeeded  # 仅显式开启候选审批时
pending_approval -> rejected
running -> failed
pending_approval|queued|running -> canceled
failed|canceled -> queued
```

操作说明：

| 操作 | 前置状态 | 结果 |
|---|---|---|
| 审批通过 | `pending_approval` | 进入 `queued`，并在真实模式下提交 Nomad job |
| 拒绝 | `pending_approval` | 进入 `rejected` |
| 取消 | `pending_approval`、`queued`、`running` | 进入 `canceled`，真实模式下会注销 Nomad job |
| 重试 | `failed`、`canceled` | 重新进入 `queued` |
| Runner claim | `queued` | 进入 `running` |
| Runner complete | `running` | 成功进入 `succeeded`，失败进入 `failed` |

审批 API：

```http
POST /api/builds/{id}/approve
POST /api/builds/{id}/reject
POST /api/builds/{id}/cancel
POST /api/builds/{id}/retry
```

Runner API：

```http
POST /api/runner/tasks/claim
POST /api/runner/heartbeat
POST /api/builds/{id}/logs
POST /api/runner/tasks/{id}/complete
```

Runner 领取任务请求：

```json
{
  "runnerId": "linux-builder-01",
  "target": "linux"
}
```

Runner 完成任务请求：

```json
{
  "status": "succeeded",
  "artifactUri": "s3://packaging-artifacts/products/lsap/qa/1.0.0/linux/build-id",
  "downloadUrl": "https://artifact.example.com/lsap/1.0.0/linux.tar.gz"
}
```

## 9. QA 资格验收

QA/admin 对 `kind=candidate` 且 `status=succeeded` 的候选验收。Build 状态不因 QA 或发布变为另一状态。

```http
PUT /api/builds/{id}/qa-qualification
Content-Type: application/json

{"status":"release_eligible","eligibleChannels":["beta","rc","stable"],"summary":"回归测试通过","testReportUrl":"https://qa.example.com/reports/1.0.0","knownIssues":""}
```

至少选择一个 beta/rc/stable 通道。服务端校验最终包、checksum、输出核验证据与保留期，并记录 `verifiedBy`、`verifiedRole`、`verifiedAt`；合格包及 checksum 加 RetentionHold。stable 还要求非 latest 固定版本、精确组件 URI、完整 GitLab 来源与 SHA-256，Job Artifact 不能直发 stable。

拒绝或撤销使用 `{"status":"rejected","summary":"回归失败，等待修复"}`。若被未取消或已发布的发布单引用，撤销或删去对应通道会返回 `BUILD_IN_USE_BY_RELEASE`；不得通过修改历史记录绕过。

```http
GET /api/builds/{id}/release-check?channel=stable
```

`channel` 可选 beta/rc/stable，默认 stable。`previewReady` 仍表示字节、输出和 BuildLock 就绪，`releaseReady` 还要求所选通道的 QA 资格，stable 加固定身份门禁。此查询不代替发布单文档确认和重封包检查。失败时看 `checks[].id` 和稳定错误码，不能强制放行。

## 10. ProductRelease 发布

发布不再调用 Build 写接口。历史 `preview_validated`、`published` Build 及其原字段保持只读，旧 validate-preview/publish 路由已移除，不重新解释或改写历史字节和 BuildLock。

### 10.1 创建发布单和双轨说明

admin/operator/qa 创建发布单：

```http
POST /api/product-releases
Content-Type: application/json

{"productId":"lsap","version":"1.0.0","targetChannel":"stable","targetPlatforms":["linux","windows"]}
```

返回 `201`，记录 `id` 和 `revision`。版本必须固定，目标平台必须在 Manifest 中配置；同产品/版本/通道不能同时有两张未终结单。可选 `cloneFromReleaseId` 从同产品同版本复制说明，双方确认均重置。`GET /api/product-releases` 支持 productId、channel、releaseStatus、docsStatus、buildId 筛选。

产品人员或 admin 确认产品说明，使用当前 `productNotesRevision`：

```http
PUT /api/product-releases/{id}/product-notes
Content-Type: application/json

{"expectedProductNotesRevision":0,"releaseTitle":"LSAP 1.0.0","releaseNotesMarkdown":"## 更新\n定位刷新问题已修复。","changeItems":[{"type":"fix","text":"修复定位刷新问题"}],"upgradeNotice":"升级前备份配置。","confirmed":true}
```

operator/admin 独立确认研发说明，使用当前 `engineeringNotesRevision`：

```http
PUT /api/product-releases/{id}/engineering-notes
Content-Type: application/json

{"expectedEngineeringNotesRevision":0,"noMigrationRequired":true,"noBreakingChanges":true,"rollbackGuide":"使用通道回滚恢复上一包。","baselineComponentCommits":{},"confirmed":true}
```

需要迁移时改为 `migrationGuide`，有不兼容变更时提供 `breakingChanges[]`；各自与 noMigrationRequired/noBreakingChanges 互斥。基线按组件 ID 保存 `commit:<sha>`、`digest:sha256:<digest>`、`sha256:<sha>` 或 `version:<version>` 指纹。两块均确认才为 `docsStatus=approved`，一块确认为 pending_review，均未确认为 drafting。请求体为平铺字段，不套 productNotes/engineeringNotes。

### 10.2 绑定 QA Build、确认漂移并重封包

以下动作的 `expectedRevision` 均使用最近响应或重新 GET 的值，不能假定异步完成后 revision 不变。QA/admin 为每个 target 绑定同产品、同版本、已获目标通道资格的 succeeded 候选：

```http
POST /api/product-releases/{id}/bind-build
Content-Type: application/json

{"expectedRevision":3,"buildId":"qa-linux-build-id"}
```

绑定/解绑仅允许 open。解绑使用 `DELETE /api/product-releases/{id}/bind-build/linux`，JSON 为 `{"expectedRevision":4}`。全部 target 绑定后 `artifactsStatus=ready`。绑定记录保存 sourceQaBuildId、sourceQaSha256、buildLockHash、driftStatus 和重封包结果。

出现 drift_detected 时由 operator/admin 确认，不允许 QA 自行跳过：

```http
POST /api/product-releases/{id}/acknowledge-drift
Content-Type: application/json

{"expectedRevision":5,"target":"linux","comment":"已核对兼容性，迁移步骤不受影响。"}
```

省略 target 表示确认全部检测到的漂移。说明已批准、产物已齐备且无未确认漂移后，admin/operator/qa 发起：

```http
POST /api/product-releases/{id}/repackage
Content-Type: application/json

{"expectedRevision":6}
```

返回 `202`。局部重试指定 `{"expectedRevision":7,"targets":["windows"]}`，只能选择 failed/not_started 的 target；已成功平台保留。重封包新建 `kind=release_repackage` Build，复制原 BuildLock，不重新解析来源；Runner 注入只读 release-docs 快照并执行打包、签名及冒烟，Conductor 二次核对 buildLockHash、releaseDocsSha256、smokeVerified 和已核验 final/checksum。失败保留明确错误与原位置，不静默换仓库。发布前改说明或绑定会使旧封包失效，必须重跑。

### 10.3 原子发布与职责分离

所有 target 重封包成功且冒烟通过后，beta/rc 在 open 状态可由 admin/operator/qa 发布。stable 自动进入 pending_final_approval，由 admin 终审；认证开启时终审人必须不同于发布单创建人及每一个源 QA 验证人，否则返回 `RELEASE_APPROVAL_SOD_VIOLATION`。

```http
POST /api/product-releases/{id}/publish
Content-Type: application/json

{"expectedRevision":8,"comment":"已核对全部平台、文档、来源及冒烟证据。"}
```

发布与待终审通知连同路由快照在同一事务持久化，再由后台最多尝试一次发送。发送已认领后崩溃或网络结果不确定时，投递显示 `delivery_unknown`，不重发，也不能当成已送达；已有 notification-deliveries 可查询 queued/sending/sent/failed/delivery_unknown，无新增 outbox 管理接口。发布投递 ID 使用 `release_ntd_` 前缀，通用 retry 接口对它们返回 `NOTIFICATION_DELIVERY_NOT_RETRYABLE`，即使状态为 failed 也不允许重发；其他符合条件的非发布失败投递保留原重试入口。

服务端单事务更新发布状态、所有平台 ChannelPointer、history、RetentionHold 和审计；stable final/checksum 永久保留。源 QA Build 仍是 succeeded。发布单状态为 open/pending_final_approval/published/canceled；published 不可取消。取消未发布单使用 `POST /api/product-releases/{id}/cancel` 和当前 expectedRevision。

### 10.4 发布后改文案与文档修订包

`PATCH /api/product-releases/{id}/notes` 仅针对 published，必填当前 expectedRevision、2 至 500 字 reason，以及 productNotes 或 engineeringNotes 对象。admin 可改两块，product 仅产品块，operator 仅研发块。它追加 notesRevisions，不改变包内字节或已生效指针的快照。

```json
{"expectedRevision":9,"reason":"补充升级备份说明","productNotes":{"releaseTitle":"LSAP 1.0.0","releaseNotesMarkdown":"## 更新\n定位刷新问题已修复，升级前备份配置。","confirmed":true}}
```

需要把新说明装入安装包时，确认最新两块说明，再 `POST /api/product-releases/{id}/repackage-notes`，请求为 `{"expectedRevision":10}`。严格复用原 sourceQaBuildId 和 buildLockHash，不替换测试包。beta/rc 冒烟成功后刷新指针；stable 重新终审才切指针。原包保留在历史中。

### 10.5 通道策略、下载和回滚

平台用户通过 `GET /api/products/{id}/channels?channel=stable` 查看 `{pointers,policies}`。admin 设置产品整套策略，target 可选覆盖：

```http
PUT /api/products/lsap/channel-policies
Content-Type: application/json

{"policies":[{"channel":"beta","accessMode":"platform"},{"channel":"rc","accessMode":"token","tokenSecretRef":"secret:release/lsap-rc"},{"channel":"stable","accessMode":"public"}]}
```

默认 platform 要求平台用户认证。token 接受平台用户身份，或 `X-Release-Token`/Bearer 中对应通道的只读令牌；令牌只由 SecretRef 解析并常量时间比较，不能调用管理接口。public 允许匿名查询/下载。以下是实际分发接口，不发送内部存储凭据：

```http
GET /api/releases/lsap/linux/stable/latest
GET /api/releases/lsap/linux/stable/download
```

latest 仅返回产品/平台/通道、版本、文件名、SHA-256、大小、已生效文档快照摘要/内容和更新时间，不返回 BuildLock、内部 GitLab URL、仓库位置或 SecretRef。下载返回 `X-Artifact-Sha256`，客户端应计算实际字节摘要；位置失效或过期明确失败，不回退默认仓库。

admin 回滚时，先从管理指针的 history 选出仍可下载的历史 final Build：

```http
POST /api/products/lsap/channels/linux/stable/rollback
Content-Type: application/json

{"targetBuildId":"historical-final-build-id","reason":"恢复上一个已验证安装包"}
```

回滚只更新此 target/channel 指针并追加审计历史，不覆盖文件、不重写原始构建。

## 11. 构建详情与审计

在构建记录中点击详情，可以查看：

| 页签 | 内容 |
|---|---|
| 概要 | 构建 ID、产品、target、profile、version、状态、runner、制品地址、时间 |
| 最终配置 | 合并后的配置结果 |
| 组件锁定 | 每个组件的来源、版本、URI、required 状态 |
| Workloads | 解析后的 Docker/systemd 运行负载 |
| 发布门禁 | 候选字节就绪、QA 通道资格及 stable 固定身份检查 |
| 可复现报告 | 源组件、最终制品、Runner、生命周期和签名 Release 证据导出 |
| 审计 | Build Lock 的关键摘要 |
| Build Lock | 完整 Build Lock JSON |
| 日志 | 系统日志和 Runner 日志 |

Build Lock 是可复现构建的关键证据，应该用于追踪：

- 使用了哪个产品 Manifest。
- 使用了哪个 target、profile、customer 和 version。
- 每个组件解析到了哪个固定 URI。
- 最终配置和 workload 是否符合预期。

“可复现报告”页签中，“下载报告”会下载当前报告 JSON；“签名证据”会调用 `GET /api/builds/{id}/release-evidence/archive`，生成包含 `digest`、可选 HMAC `signature`、`signatureKeyId`、`archiveUri` 和对象锁证据的 Release evidence archive。该归档会存储在 `release-evidence/sha256/<digest>.json`，并写入 `release.evidence.archive.export` 审计事件。

报告可包含原子采集的 `releaseLineage`：Build kind/父子关系、QA 资格、文档/BuildLock hash、冒烟、完整 ProductRelease、当前/历史通道指针、相关 BuildLock 和 final/checksum Upload 固定位置及保留引用。`outputArtifact.location` 记录实际 Provider/backend/objectKey/versionId，不从新默认配置推断。归档 digest 和配置后的 HMAC 覆盖该报告，现有 WORM/object-lock 门禁不变；Astrum ALLOW_ONCE 不是 WORM，不支持的归档配置明确拒绝。该内部证据不是匿名 latest 响应，也不改写历史记录。

## 12. 制品上传

后台支持手动上传制品：

```http
POST /api/uploads
GET /api/uploads
GET /api/uploads/{id}/download
```

上传接口使用 multipart 字段：

```text
file
```

返回示例：

```json
{
  "id": "upload-id",
  "fileName": "license.lic",
  "uri": "local-upload://upload-id/license.lic",
  "downloadUrl": "http://127.0.0.1:8080/api/uploads/upload-id/download",
  "sha256": "..."
}
```

使用方式：

1. 在“制品上传”页面上传文件。
2. 在“创建构建”的组件来源中选择 `manual-upload`。
3. 选择刚上传的文件。
4. 提交构建后，该 URI 会写入 Build Lock。

## 13. Runner 部署和执行

### 13.1 本地单次 Runner

用于调试一个已排队构建：

```bash
cd runner
PACKAGING_API_URL=http://localhost:8080 \
TARGET=linux \
S3_PUBLIC_URL=http://localhost:9000 \
bun package-runner.ts
```

Windows PowerShell 示例：

```powershell
cd runner
$env:PACKAGING_API_URL="http://localhost:8080"
$env:TARGET="windows"
$env:S3_PUBLIC_URL="http://localhost:9000"
bun package-runner.ts
```

本地调试流程：

1. 启动 API。
2. 创建 Preview 构建。
3. 审批构建，使状态进入 `queued`。
4. 启动本地 Runner。
5. 检查构建是否从 `queued` 进入 `running`，最终进入 `succeeded` 或 `failed`。
6. 查看构建详情中的日志、制品 URI 和发布门禁。

### 13.2 Linux Nomad Runner

Linux 生产拓扑：

```text
Packaging API -> Nomad server -> Linux Nomad client -> Docker runner image -> Dagger -> API upload endpoint
```

Linux Runner 主机要求：

- 安装 Nomad client。
- 安装 Docker。
- Docker socket 可访问，或配置远程 Dagger engine。
- Runner 能访问 Packaging API 和 MinIO public URL。
- 准备稳定缓存目录。

构建 Runner 镜像：

```bash
cd runner
docker build -t packaging-runner:local .
```

准备缓存：

```bash
sudo mkdir -p /var/cache/packaging/{bun,dagger,artifacts}
sudo chmod -R 0777 /var/cache/packaging
```

启动 Linux Nomad client：

```bash
sudo nomad agent -config infra/nomad/linux-client.hcl
```

API 侧关键变量：

```bash
DRY_RUN=false
NOMAD_ADDR=http://<nomad-server>:4646
PACKAGING_API_URL=http://<api-host>:8080
PACKAGING_RUNNER_IMAGE=packaging-runner:local
PACKAGING_RUNNER_COMMAND='bun /app/package-runner.ts'
NOMAD_LINUX_NODE_CLASS=linux-packager
RUNNER_BUN_CACHE_DIR=/var/cache/packaging/bun
RUNNER_DAGGER_CACHE_DIR=/var/cache/packaging/dagger
ARTIFACT_ROOT=/var/cache/packaging/artifacts
DAGGER_DOCKER_SOCKET=/var/run/docker.sock
```

Nomad 生产任务策略：

```bash
RUNNER_CPU=2000
RUNNER_MEMORY_MB=4096
RUNNER_MEMORY_MAX_MB=0
RUNNER_DISK_MB=4096
RUNNER_LOG_MAX_FILES=10
RUNNER_LOG_MAX_FILE_MB=20
RUNNER_KILL_TIMEOUT_SECONDS=30
RUNNER_MAX_RUN_SECONDS=3600
RUNNER_RESTART_ATTEMPTS=0
RUNNER_RESCHEDULE_ATTEMPTS=0
RUNNER_DOCKER_PRIVILEGED=false
```

默认策略会在 Nomad job 上设置 resources、ephemeral disk、allocation log rotation、kill timeout、max run duration、restart 和 reschedule。`RUNNER_RESTART_ATTEMPTS=0` 与 `RUNNER_RESCHEDULE_ATTEMPTS=0` 表示失败由平台记录并通过 UI/API retry，不让 Nomad 隐式反复执行同一个打包任务。

如果 Linux 包需要包含 `lsapctl`：

```bash
LSAPCTL_SOURCE_DIR=/opt/vela/lsapctl
LSAPCTL_BUILD_CMD='cd /workspace/context/lsapctl-src && GOOS=linux GOARCH=amd64 go build -o "$OUTPUT_DIR/lsapctl" .'
```

验证步骤：

1. `nomad node status` 能看到 Linux 节点。
2. 节点 meta 中 `node_class` 是 `linux-packager`。
3. 创建并审批一个 Linux Preview 构建。
4. `nomad job status <job-id>` 能看到 API 提交的 job。
5. allocation 日志能看到 Runner claim、下载组件、打包、上传。
6. 构建进入 `succeeded`。
7. 管理后台 Preview 门禁通过。

### 13.3 Windows Nomad Runner

Windows 生产拓扑：

```text
Packaging API -> Nomad server -> Windows Nomad client raw_exec -> Bun runner -> Inno Setup/WiX/SignTool -> API upload endpoint
```

Windows Runner 主机要求：

- Windows Server 或专用 Windows 工作站。
- Nomad client，以 Administrator 运行。
- Bun 已安装并在 `PATH` 中。
- 真实 `setup.exe` 输出需要安装 Inno Setup 或 WiX。
- 如需签名，需要 SignTool 和证书。
- Runner 能访问 Packaging API 和 MinIO public URL。

准备 Runner 文件：

```powershell
powershell -ExecutionPolicy Bypass -File infra\windows\prepare-runner.ps1 `
  -RunnerDir C:\packaging-runner `
  -ApiUrl http://<api-host>:8080 `
  -MinioPublicUrl http://<minio-host>:9000 `
  -WindowsPackagerCmd 'iscc C:\packaging-runner\context\rendered\setup.iss'
```

准备缓存：

```powershell
New-Item -ItemType Directory -Force -Path C:\packaging-cache\bun | Out-Null
New-Item -ItemType Directory -Force -Path C:\packaging-cache\artifacts | Out-Null

[Environment]::SetEnvironmentVariable("BUN_INSTALL_CACHE_DIR", "C:\packaging-cache\bun", "Machine")
[Environment]::SetEnvironmentVariable("ARTIFACT_ROOT", "C:\packaging-cache\artifacts", "Machine")
```

启动 Windows Nomad client：

```powershell
powershell -ExecutionPolicy Bypass -File infra\windows\start-nomad-client.ps1 `
  -NomadExe C:\tools\nomad\nomad.exe `
  -ServerAddr <nomad-server-ip>:4647
```

API 侧关键变量：

```bash
DRY_RUN=false
NOMAD_ADDR=http://<nomad-server>:4646
PACKAGING_API_URL=http://<api-host>:8080
NOMAD_WINDOWS_NODE_CLASS=windows-packager
WINDOWS_RUNNER_COMMAND='bun C:\packaging-runner\package-runner.ts'
```

真实 Windows 安装包命令示例：

```powershell
[Environment]::SetEnvironmentVariable(
  "WINDOWS_PACKAGER_CMD",
  "iscc C:\packaging-runner\context\rendered\setup.iss",
  "Machine"
)

[Environment]::SetEnvironmentVariable(
  "WINDOWS_SIGNING_CMD",
  "signtool sign /fd SHA256 /tr http://timestamp.digicert.com /td SHA256 %OUTPUT%",
  "Machine"
)
```

注意：

- 未配置自定义 `WINDOWS_PACKAGER_CMD` 时，必须有 BuildLock 快照 `setup.iss` 和本机 `ISCC.exe`；`INNO_SETUP_COMPILER` 可指定编译器。缺少时失败，不生成占位 exe。
- `release_repackage` 忽略自定义 fixture/打包命令，使用锁定模板、原生 Inno Setup 与只读 release-docs；不会回读当前产品目录或重选组件。
- `WINDOWS_SIGNING_CMD` 在包生成后、摘要和上传前执行，接收 `OUTPUT`、`ARTIFACT`、`BUILD_ID`、`PRODUCT_ID`、`TARGET`、`VERSION`。签名可选；启用时重封包要求真实 `signtool sign`，并用 `WINDOWS_SIGNTOOL`（默认 signtool.exe）执行 `verify /pa`。
- 候选本地/CI 可显式用 `python3 /app/fixtures/windows_setup_packager.py` 和 `python3 /app/fixtures/windows_signing_fixture.py`；它们只证明控制面、上传和摘要链，不代表安装器、真实签名或正式 Repackage 验收。
- 如果使用签名证书，证书权限必须对 Nomad 运行用户可用。

Windows Release 候选主机在跑真实 Preview 前，建议先执行 readiness check：

```powershell
python scripts\windows_runner_check_cli.py check `
  --api-url http://<api-host>:8080 `
  --packager-command "iscc C:\packaging-runner\context\rendered\setup.iss" `
  --signing-command "signtool sign /fd SHA256 /tr http://timestamp.digicert.com /td SHA256 %OUTPUT%"
```

该检查会确认当前主机是 Windows、Packaging API URL 和 Nomad node class 已配置、runner 命令可用、`WINDOWS_PACKAGER_CMD` 不是 fixture、签名要求开启时 `WINDOWS_SIGNING_CMD` 不是 fixture，并按命令类型检查 Inno Setup、WiX 或 SignTool 是否能从 PATH 找到。生产 Release 候选默认要求签名；只有明确的未签名 Preview 环境才使用 `--no-require-signing`。

## 14. Secret 管理

Manifest、覆盖配置和构建变量中可以使用 secret 引用：

```json
{
  "config": {
    "database": {
      "rootPassword": "secret:db/root-password"
    }
  }
}
```

支持格式：

- `secret:<name>`
- `secret://<name>`

推荐先用环境变量完成首次启动，再进入 Studio“平台 → 安全设置”迁移 Secret Backend 元数据。页面支持 `env`、JSON file、SOPS、Vault KV v2、Nomad Variables 和 disabled，提供不回显值的引用测试；即使未选择测试引用，Vault 也会通过 `lookup-self` 验证启动 token，Nomad 在存在 token 时会通过 `acl/token/self` 验证身份。保存时还会验证全部 enabled Secret Reference，成功后立即热切换。PostgreSQL 使用 `system_settings`，JSON store 使用 `secret_backend.json` 持久化安全元数据。`VAULT_TOKEN`、`NOMAD_TOKEN` 和任何实际密钥值始终由部署环境托管，不能通过该 API/UI 写入。

本地或简单生产环境可以使用环境变量 backend：

```bash
SECRET_BACKEND=env
SECRET_ENV_PREFIX=PACKAGING_SECRET_
PACKAGING_SECRET_DB_ROOT_PASSWORD=<real-password>
```

命名规则：`secret:db/root-password` 会映射成 `PACKAGING_SECRET_DB_ROOT_PASSWORD`，非字母数字字符会转为 `_`。

也可以使用 JSON 文件 backend：

```bash
SECRET_BACKEND=file
SECRET_FILE=/etc/packaging/secrets.json
```

`/etc/packaging/secrets.json`：

```json
{
  "db/root-password": "<real-password>",
  "signing/cert-password": "<cert-password>"
}
```

如果团队使用 SOPS 管理加密文件，可以使用 SOPS backend。后端提交 runner job 时会调用 SOPS CLI 解密 JSON 到内存，不会把明文写回仓库或 Build Lock：

```bash
SECRET_BACKEND=sops
SOPS_FILE=/etc/packaging/secrets.enc.json
SOPS_COMMAND=sops                 # 默认 sops；也可以设置为绝对路径
SOPS_SECRET_FIELD=value           # 默认 value
```

`/etc/packaging/secrets.enc.json` 解密后的 JSON 可以使用精确 key：

```json
{
  "db/root-password": "<real-password>",
  "signing/cert-password": "<cert-password>"
}
```

也可以使用嵌套结构，`secret:db/root-password` 会读取 `db.root-password.<SOPS_SECRET_FIELD>`：

```json
{
  "db": {
    "root-password": {
      "value": "<real-password>"
    }
  }
}
```

SOPS 生产注意事项：

- 后端主机或容器必须能执行 `SOPS_COMMAND --decrypt --output-type json "$SOPS_FILE"`。
- Age、GPG、KMS、云账号或外部 KMS 凭据由 SOPS 自己通过环境变量、实例身份或本机配置读取。
- `SOPS_FILE` 可以放在只读配置目录；不要把解密后的 JSON 落盘。
- 如果同时存在精确 key 和嵌套路径，精确 key 优先。

生产环境可以使用 Vault KV v2 backend：

```bash
SECRET_BACKEND=vault
VAULT_ADDR=https://vault.internal
VAULT_TOKEN=<vault-token>
VAULT_NAMESPACE=<namespace>        # 可选
VAULT_KV_MOUNT=secret              # 默认 secret
VAULT_SECRET_FIELD=value           # 默认 value
```

解析规则：`secret:db/root-password` 会读取：

```text
GET /v1/<VAULT_KV_MOUNT>/data/db/root-password
X-Vault-Token: <VAULT_TOKEN>
X-Vault-Namespace: <VAULT_NAMESPACE>   # 设置时发送
```

Vault KV v2 返回体中会读取 `data.data.<VAULT_SECRET_FIELD>`，默认字段是 `value`。例如：

```json
{
  "data": {
    "data": {
      "value": "<real-password>"
    }
  }
}
```

如果平台已经使用 Nomad ACL 和 Variables，可以使用 Nomad Variables backend：

```bash
SECRET_BACKEND=nomad
NOMAD_ADDR=http://nomad.service.consul:4646
NOMAD_TOKEN=<nomad-token>
NOMAD_NAMESPACE=packaging
NOMAD_REGION=global
NOMAD_VARIABLE_PATH_PREFIX=packaging/secrets
NOMAD_VARIABLE_ITEM_KEY=value
```

解析规则：`secret:db/root-password` 会读取：

```text
GET /v1/var/packaging/secrets/db/root-password?namespace=packaging&region=global
X-Nomad-Token: <NOMAD_TOKEN>
```

Nomad Variable 返回体中会读取 `Items.<NOMAD_VARIABLE_ITEM_KEY>`，默认字段是 `value`。例如：

```json
{
  "Items": {
    "value": "<real-password>"
  }
}
```

处理边界：

- Manifest、Build Lock、审计事件和可复现报告只保存 `secret:<name>` 引用。
- API 在提交 Nomad job 时解析 secret，并把值注入为 `PACKAGING_SECRET_*` runner 环境变量。
- API 在 approve/retry 触发 runner 调度时会记录 `secret.resolve` 审计事件，metadata 只包含 secret 引用名、数量、target 和阶段，不包含真实值或环境变量值。
- Runner 在生成 workspace 前把 `secret:<name>` 替换为真实值，用于渲染 `docker-compose.yml`、systemd unit 或产品打包脚本。
- 如果缺少 secret，真实 Nomad 提交会失败并返回调度错误；本地 `DRY_RUN=true` 不会提交真实 runner job。
- 当前实现支持 env/file/SOPS/Vault KV v2/Nomad Variables backend；后续可以按生产密钥体系继续增加云 KMS 原生 backend。

不要把真实密码、证书口令、token 写入 `product.json`、overlay、Build Lock、`.http` 示例或 Git 仓库。

## 15. 制品存储

系统支持本地存储和厂商无关的 S3-compatible 对象存储。MinIO、RustFS、AWS S3、Ceph RGW、Cloudflare R2 等只是该协议的不同实现。日常配置入口是 Studio 的 **平台 → 制品存储**，不是修改部署环境变量。

推荐操作流程：

1. 在 **密钥引用** 页面登记并在线验证只读/最小权限的 Access Key 与 Secret Key 引用；使用 IAM、实例角色或 workload identity 时可跳过此步。
2. 在 **制品存储** 页面选择 `S3-compatible`，填写 endpoint、bucket、region、TLS、path-style、公开地址和自动建桶策略。
3. 选择已登记的密钥引用或 IAM 身份，点击 **测试连接**。测试不会创建 bucket 或写入对象；当 Provider 可达但 bucket 不存在且允许自动创建时，页面显示可恢复警告。
4. 点击 **保存并应用**。Conductor 会再次验证；只有启用“自动创建 Bucket”且确认错误仅为 bucket 缺失时才创建 bucket，随后持久化安全元数据并热切换，无需重启。

Vela 数据库只保存连接元数据和 `secret:` 引用，不保存 Access Key、Secret Key 或 Session Token 的值。管理员之外的角色只能查看当前配置，不能测试或变更。

本地存储适合开发测试：

```bash
ARTIFACT_STORE=local
ARTIFACT_ROOT=./data/artifacts
```

以下 S3-compatible 环境变量只用于首次启动、旧部署迁移或灾备恢复；管理后台保存配置后，以数据库中的托管配置为准：

```bash
ARTIFACT_STORE=s3
S3_ENDPOINT=https://objects.example.com
S3_ACCESS_KEY=<access-key>
S3_SECRET_KEY=<secret-key>
S3_SESSION_TOKEN=
S3_BUCKET=packaging-artifacts
S3_REGION=<provider-region>
S3_USE_SSL=true
S3_FORCE_PATH_STYLE=false
S3_AUTO_CREATE_BUCKET=false
S3_USE_IAM=false
# 可选公开/CDN 地址；私有锁定组件不依赖它：
S3_PUBLIC_URL=https://objects.example.com
```

Conductor 持有 S3 凭据并完成上传、解析和私有组件代理下载；Runner 不接收 access key、secret key 或 session token。`S3_PUBLIC_URL` 只用于公开对象或历史未锁定输入。正式 URI 为 `s3://bucket/key`；`ARTIFACT_STORE=minio`、`MINIO_*` 和 `minio://` 仅在迁移期兼容读取。`S3_AUTO_CREATE_BUCKET` 控制应用配置时能否创建缺失 bucket；无论其值如何，Studio 的连接测试始终只读。

如果组件来源使用 GitLab Generic Package Registry，额外配置：

```bash
GITLAB_PACKAGE_BASE_URL=https://gitlab.example.com
GITLAB_PROVIDER_ID=corp-gitlab
GITLAB_PROVIDER_AUTH_MODE=deploy-token
GITLAB_PROVIDER_USERNAME=gitlab+deploy-token-7
GITLAB_PROVIDER_SECRET_REF=secret:gitlab/corp-package-reader
GITLAB_WEBHOOK_URL=https://vela.example.com/api/integrations/gitlab/events/corp-gitlab
GITLAB_WEBHOOK_SECRET_REF=secret:gitlab/corp-webhook
GITLAB_WEBHOOK_MANAGEMENT_SECRET_REF=secret:gitlab/corp-webhook-manager
GITLAB_REQUIRE_SECRET_REFS=true
COMPONENT_SOURCE_BINDINGS_FILE=/etc/vela/source-bindings.json
# 仅用于迁移兼容；设置 secret ref 后不再读取：
# GITLAB_PACKAGE_TOKEN=<token>
GITLAB_PACKAGE_ALLOWED_PROJECTS=42,platform/*
GITLAB_PROVIDER_READINESS_PROJECT=42
GITLAB_READINESS_CACHE_SECONDS=30
GITLAB_MAX_CONCURRENT_REQUESTS=8
GITLAB_REQUESTS_PER_SECOND=10
GITLAB_RETRY_MAX_ATTEMPTS=3
GITLAB_CIRCUIT_FAILURE_THRESHOLD=5
GITLAB_CIRCUIT_OPEN_SECONDS=30
GITLAB_CATALOG_CACHE_SECONDS=15
GITLAB_LEGACY_TOKEN_POLICY=deny
GITLAB_PACKAGE_REQUIRE_SHA256=true
GITLAB_PACKAGE_MAX_BYTES=1073741824
GITLAB_PACKAGE_TIMEOUT_SECONDS=30
GITLAB_REGISTRY_USERNAME=oauth2
GITLAB_REGISTRY_MAX_BYTES=8589934592
GITLAB_REGISTRY_ALLOWED_PLATFORMS=linux/amd64,linux/arm64
# 仅限受控本地 HTTP Registry；生产环境省略并使用自动 HTTPS：
# GITLAB_REGISTRY_SCHEME=http
```

这些变量现在只承担 bootstrap/灾备兜底。常规生产接入应在 Studio 的“GitLab 联动 → Provider 接入”中填写 Base URL、凭证类型和 Secret Reference；保存后配置写入 `system_settings` 并热切换，无需重启。跨多个 Group 推荐专用 Service Account PAT，单 Group 推荐 Group Access Token，至少授予 `read_api`；读取 Registry 时再授予 `read_registry`。项目 allowlist 留空表示允许该身份有权访问的全部项目，填写后则作为 Vela 的二次权限边界。

组织级身份按以下方式创建：

- 项目都位于同一个顶级 Group 时，进入该 Group 的 **Settings → Access Tokens** 创建 Group Access Token。使用 `Reporter` 角色、`read_api` scope；需要读取镜像时增加 `read_registry`。GitLab 会自动创建对应 bot 身份。
- 项目跨多个互不隶属的顶级 Group 时，使用 GitLab 原生 Service Account（实例支持时）或独立 bot 用户，并以 `Reporter` 身份加入每个目标 Group。为它创建有过期时间的 PAT：默认 `read_api`，读取 Registry 增加 `read_registry`，只有 Pipeline trigger 或 commit status 回写确有需要时才增加 `api`。
- token 实际值只写入 Secret Backend；在 Vela 密钥引用模块登记后，Provider 页面只选择 Secret Reference。不要使用 GitLab 管理员、Owner、无期限 token，也不要把 token 复制进 Product Manifest 或 source binding。
- 一个 Provider 应对应一个组织访问边界。不同权限域使用不同身份和 Provider，项目 allowlist 只作为 GitLab membership 之外的第二层收窄。

Webhook 使用两类独立凭据。仅浏览项目、选择 GitLab 来源和手工创建构建时不需要 Webhook；Pipeline 最终状态回传、自动候选登记或自动 Preview 才需要。项目 Hook 由 Vela 创建，正常流程如下：

1. 在 Secret Backend 创建独立随机值并登记例如 `secret:gitlab/corp-webhook` 的回调校验 Secret Reference，不得复用 Provider PAT。
2. 创建专用于 Hook 管理的 GitLab PAT/Group Access Token，授予 `api` scope 和目标项目 Maintainer 权限，并登记例如 `secret:gitlab/corp-webhook-manager`。推荐与 `Reporter` + `read_api` 的日常 Provider token 分离。
3. 进入 Studio **GitLab 联动 → Provider 接入 → Webhook 自动托管**，填写外部 GitLab Server 可访问的 `https://<vela-host>/api/integrations/gitlab/events/<providerId>`，选择“回调校验密钥引用”和“Webhook 管理凭据引用”，然后保存。非本机开发 URL 必须使用 HTTPS，路径中的 Provider ID 必须精确匹配。
4. 进入同页的 **项目 Webhook**，选择 Provider 和项目，点击 **由 Vela 创建 Webhook**。Vela 会复核项目 ID/path 和 allowlist，再调用 GitLab Project Hooks API，只启用 Pipeline events 并强制 SSL verification。
5. 重复执行会更新同一 URL 的 Hook 并重新写入当前回调 secret，可用于轮换；如果存在多个同 URL Hook，页面会告警但不会自动删除。删除按钮也只允许删除与当前 Vela URL 精确匹配的 Hook。
6. 为允许联动的 project/ref 配置 `GITLAB_AUTOMATION_RULES_JSON`；规则缺失或不匹配时系统返回 `403`。例如：`[{"providerId":"corp-gitlab","project":"42","refs":["main","release/*"]}]`。
7. 运行一条 canary Pipeline。正常接收返回 `202`，重复投递返回 `200`；`401` 检查回调 secret，`403` 检查 Provider allowlist 和自动化规则，`422` 检查事件类型，`503` 检查 Secret Reference 解析和 Conductor 状态。

对应管理 API 为 `GET /api/source-providers/{id}/project-webhooks?project=<id>`、`PUT /api/source-providers/{id}/project-webhooks`（body 为 `{"project":"<id>"}`）和 `DELETE /api/source-providers/{id}/project-webhooks/{hookId}?project=<id>`，全部仅允许 admin。响应不会包含回调 secret、Provider token 或管理 token。只有在 Vela 控制面不可用的灾备情况下，才需要进入 GitLab **Settings → Webhooks** 手工创建相同配置。

完整的权限选择、Webhook 能力矩阵和安全边界见 [`gitlab-component-integration.md`](gitlab-component-integration.md#411-创建组织级访问身份)。

Product Manifest 推荐只写 `{"kind":"managed","sourceRef":"<product>.<component>"}`。`COMPONENT_SOURCE_BINDINGS_FILE` 是部署配置，将逻辑引用映射到 `artifact-repository`、`gitlab-package`、`gitlab-job-artifact` 或 `gitlab-container-image`；该文件不得包含 token。默认示例 `products/source-bindings.json` 使用 S3 回退，生产部署可以换成 GitLab 坐标而无需修改产品 Manifest。缺失、嵌套或不支持的绑定会直接阻止构建。文件结构由 [`component-source-bindings.schema.json`](component-source-bindings.schema.json) 约束。

GitLab resolver 会访问 `/api/v4/projects/<project>/packages/generic/<package>/<version>/<file>`，并把响应内容的 sha256 写入 Build Lock。启用 sidecar 策略后还会读取 `<file>.sha256` 并比较摘要。Provider、Webhook 回调和 Webhook 管理凭据引用通过当前 `SECRET_BACKEND` 在每次相关请求时重新解析，因此 Vault、Nomad Variables、env/file/SOPS 中的轮换无需重启 Conductor。`GITLAB_REQUIRE_SECRET_REFS=true` 会拒绝仅配置原始 `GITLAB_PACKAGE_TOKEN` 或 `GITLAB_WEBHOOK_SECRET` 的生产启动。

`GITLAB_PROVIDER_AUTH_MODE` 支持三种协议场景：`private-token` 使用 `PRIVATE-TOKEN`，适用于 Service Account PAT、Group Access Token 或 Project Access Token；`deploy-token` 使用 `GITLAB_PROVIDER_USERNAME` 与 Secret Backend 中的密码执行 Basic Auth，Registry 同样使用该用户名；`job-token` 对 API 使用 `JOB-TOKEN`，Registry 使用固定用户名 `gitlab-ci-token`。CI Job Token 只应在受控 CI 生命周期和 GitLab job-token allowlist 范围内使用，Deploy Token 不适合跨项目目录发现，Project Access Token 也只能覆盖单项目。

旧 `GITLAB_PACKAGE_TOKEN` 的弃用分三步执行：`GITLAB_LEGACY_TOKEN_POLICY=allow` 仅用于短期回退；默认 `warn` 继续兼容，但 readiness 为 `degraded`、启动写入不含值的告警日志并暴露 `vela_gitlab_provider_legacy_credential=1`；完成 Secret Backend 迁移后生产设置 `deny`，旧变量存在即拒绝启动。`GITLAB_REQUIRE_SECRET_REFS=true` 保留为同时约束 Provider 与 webhook 原始 secret 的生产强门禁。

`GET /api/source-providers/{id}/readiness` 默认通过 `GET /api/v4/projects?membership=true&simple=true&per_page=1` 验证组织级身份和项目目录权限，不再强制要求固定测试项目。若配置 `readinessProject`（bootstrap 对应 `GITLAB_PROVIDER_READINESS_PROJECT`），则额外以该精确项目的 Generic Package 列表作为探针。结果按 `GITLAB_READINESS_CACHE_SECONDS` 短时缓存。所有 GitLab API、Package 和 Registry 出站请求共享并发/速率限制；只有 GET/HEAD 会针对网络错误、`429` 和 `5xx` 退避重试，Pipeline trigger 与状态回写等 POST 不会自动重放。连续瞬态失败达到阈值后请求 fail-fast，等待半开探测恢复。Catalog JSON 页面按 `GITLAB_CATALOG_CACHE_SECONDS` 缓存，最多保留 256 个查询键，成功写操作会清空缓存。

指标除 readiness、认证和旧凭据状态外，还包含 `vela_gitlab_provider_circuit_open`、in-flight 请求数、请求/失败/重试/熔断拒绝计数以及 catalog cache hit/miss。所有标签保持低基数，不包含 token、URL、项目或 ref。

Grafana 可导入 `infra/grafana/vela-gitlab-provider-dashboard.json` 查看 Provider 在线状态、凭据接受状态、熔断器、重试/缓存速率、旧凭据迁移状态和 readiness 延迟历史。`infra/prometheus/vela-rules.yml` 的 GitLab 告警带 `category="gitlab"`，由 `infra/prometheus/alertmanager-vela.yml` 路由到 `packaging-gitlab-ops`；部署时必须把示例 webhook URL 替换为真实通知入口并保留恢复通知。

Runner 不直接连接私有 GitLab。它使用 runner bearer 和本次 build execution capability 请求 `/api/runner/tasks/{buildId}/components/{componentId}/download`；Conductor 只接受 BuildLock 中带 Provider 身份和 SHA-256 的组件，在服务端下载并重新校验后返回。Nomad task environment 不包含 `GITLAB_PACKAGE_BASE_URL` 或 `GITLAB_PACKAGE_TOKEN`。

Studio 或其他客户端浏览 GitLab 时必须使用 Conductor 的 `/api/source-providers`、`/{id}/projects`、`/{id}/packages`、`/{id}/package-files`、`/{id}/pipelines`、`/{id}/jobs`、`/{id}/job-artifact-files`、`/{id}/registry-repositories` 和 `/{id}/registry-tags` API；不得直接连接 GitLab。目录 API 需要 viewer/operator/admin bearer，支持 `page`/`perPage` 和服务端搜索，项目结果按当前托管 allowlist（或 bootstrap `GITLAB_PACKAGE_ALLOWED_PROJECTS`）过滤。Package、Pipeline、Job、文件和 Registry 查询都会先向 GitLab 重新解析项目，再同时按 project ID 与 namespace path 校验 allowlist；BuildLock 保存数字 ID 和 namespace path 快照。`POST /api/component-sources/resolve` 可在不创建 Build 的情况下预览精确 URI、SHA-256/digest 和来源身份。以上响应和审计记录不会包含 GitLab token。

GitLab Job Artifact 仅用于 Preview 候选制品。Studio 按 Project → branch/tag/commit → 成功 Pipeline → 成功且有未过期制品的 Job → ZIP 内精确文件选择。Conductor 在解析时重新核对 pipeline/ref/commit/job 归属、成功状态、擦除与过期状态，然后将 project、commit、pipeline、job、artifact path、SHA-256 和 GitLab 返回的过期时间写入 BuildLock。Runner 仍通过 build-scoped Conductor proxy 下载并二次校验摘要；Runner 和浏览器都不会获得 GitLab token。

不要把 Job Artifact 当作长期发布仓库。stable 门禁 `release.gitlab-job-artifact-policy` 阻止直接资格授予；新文件组件应经 Astrum/S3 受控清单核验目录供构建选择。历史 Packages/Job Artifacts 保持原接口读取与原权限，不补写来源或迁移字节。过期、擦除、失败或身份漂移必须失败，不自动改选新 Pipeline。

GitLab Container Registry 来源按 Project → Registry Repository → tag → platform 选择。Conductor 不把 tag 当作构建锁：解析时通过 Registry V2 获取 OCI/Docker manifest，选择 `linux/amd64` 或 `linux/arm64` 的平台 manifest，并将实际 `sha256:` digest、媒体类型、估算体积、平台和策略状态写入 BuildLock。Repository 必须属于选中的 allowlist 项目；Registry Bearer challenge 的 realm 必须属于 GitLab Provider 或 Registry origin，跨域 realm 和 digest/平台漂移都会失败。

`deliveryMode=online` 会把 Docker Workload 的 `image` 改写为 `repository@sha256:...`。`deliveryMode=offline` 会让 Runner 通过 build-scoped Conductor proxy 下载 OCI archive，校验 `index.json` 引用和 manifest blob digest 后把 `<component>.oci.tar` 纳入 Linux 安装包。Runner 不持有 Registry token。`release.gitlab-image-digest` 与 `release.gitlab-image-policy` 会阻止未锁定 digest/platform、超限或策略状态失败的镜像；当前签名和漏洞状态默认为 `not-required`，接入可信 verifier/scanner 后必须由服务端写入验证结果，不能接受 Manifest 中的自报结果。

GitLab live 验收可以在发布前单独执行：

```bash
python scripts/gitlab_package_check_cli.py check \
  --production \
  --base-url "$GITLAB_PACKAGE_BASE_URL" \
  --auth-mode "$GITLAB_PROVIDER_AUTH_MODE" \
  --username "$GITLAB_PROVIDER_USERNAME" \
  --path "42/engine/1.2.3/engine.tar.gz" \
  --expected-sha256 "$GITLAB_PACKAGE_EXPECTED_SHA256" \
  --require-token \
  --require-sidecar
```

生产模式会要求 GitLab base URL 使用 HTTPS，并拒绝通配符路径。私有项目应加 `--require-token`；启用生产 sidecar 策略时应同时加 `--require-sidecar`。如果没有 `--expected-sha256`，脚本仍会输出计算值；当 sidecar 已强制且匹配时可以作为来源完整性证据，否则 warning 不能作为强发布门禁。

### 15.4 多 OCI Registry

平台的 OCI Registry 页面支持 Harbor、Zot、Registry v2、Nexus、GitLab 多实例。所有用户角色可浏览，admin 管理与测试。创建/替换 API 为 `POST /api/oci-registries`、`PUT /api/oci-registries/{id}`，删除为 DELETE 同路径，测试为 `POST /api/oci-registries/{id}/test`。完整请求见 [API](api.md#multi-oci-registry-management) 和 [HTTP 请求集](platform-api.http)。配置示例：

```json
{"id":"harbor-main","name":"Production Harbor","driver":"harbor","endpoint":"https://registry.example.com","insecure":false,"authMode":"basic","username":"robot$vela","secretRef":"secret:oci/harbor","allowedRepositories":["lsap/*"],"allowedTokenRealmOrigins":[],"enabled":true}
```

认证可选 anonymous/basic/bearer-robot，非匿名只保存 SecretRef。仅本机 loopback 测试允许显式 insecure HTTP；生产保持 HTTPS。默认只信任同源 token realm，跨源认证必须由管理员精确配置 HTTPS origin，不能由 challenge 自动授信。标签 `GET /api/oci-registries/{id}/tags?repository=lsap/engine` 返回 repository/tags/next，下一页将 next 传作 last。

新组件主推 `{"kind":"oci-image","providerId":"harbor-main","imageRepository":"lsap/engine","tag":"1.0.0","platform":"linux/amd64","deliveryMode":"reference"}`，可用 digest 替代 tag，交付模式为 reference/tarball。解析锁定不可变 digest、manifest mediaType/size，仓库受 allowedRepositories 约束。已有 gitlab-container-image 的 online/offline 不改名、不迁移。

### 15.5 GitLab 纳管项目中心

admin 使用 `POST /api/gitlab-projects` 或 PUT/DELETE `/api/gitlab-projects/{id}` 管理项目。保存 providerId、数值 projectId、name、stack（go/node/python/java/mixed）、可选 componentId、allowedTriggerRefs、defaultVariables、notificationRouteIds、notifyOn、webhookManaged、enabled。服务端解析 projectPath，provider/project 身份不可在更新时替换；通知路由必须存在，Webhook 使用独立治理凭据。默认不自动对外操作，按部署授权后启用 webhookManaged 和通知路由。

```json
{"providerId":"corp-gitlab","projectId":42,"name":"Location engine","stack":"go","componentId":"engine","allowedTriggerRefs":["main","release/*"],"defaultVariables":{},"notificationRouteIds":[],"notifyOn":["success","failed"],"webhookManaged":false,"enabled":true}
```

所有用户可 GET 项目、`/refs`、`/pipelines`、`/pipelines/{pipelineId}/jobs`、`/jobs/{jobId}/log-tail?lines=200`。admin/operator/qa 可 POST `/pipelines`，body 为 `{"ref":"main","variables":{}}`，也可 POST `/pipelines/{pipelineId}/cancel` 或 `/retry`。ref/变量必须同时命中纳管项目与 automation 规则，默认变量也不能绕过白名单；不允许 CI_/VELA_ 保留变量名。Webhook 与持久化轮询补偿观测，按 provider/project/pipeline 幂等收录与通知，不能把通用流水线 success 当成组件核验或发布资格。

### 15.6 Phase 13 组件 CI 模板

受控模板位于 [`infra/ci/component-outputs.gitlab-ci.yml`](../infra/ci/component-outputs.gitlab-ci.yml)。它实际打包 `scripts/component_output_cli.py` 为非空 zip，并调用同一工具发布 component-output-cli 组件。请求预期集合须为该组件、明确版本及 linux-amd64，版本与 CI `COMPONENT_VERSION` 一致。模板仅在有 Vela 请求 ID 且显式选择后端时执行，不默认触发发布或通知。采用其他产品组件时，先用产品真实构建 job 生成文件，再按相同 CLI 四参数 output 契约配置精确预期集合。

管理员在 GitLab 受保护环境配置 COMPONENT_UPLOAD_BACKEND、COMPONENT_UPLOAD_ENDPOINT、Astrum 的 COMPONENT_UPLOAD_REPOSITORY 或 S3 的 COMPONENT_UPLOAD_BUCKET/AWS_DEFAULT_REGION。上传凭据为 masked/protected 环境变量：Astrum 用 ASTRUM_TOKEN 或 ASTRUM_USERNAME/ASTRUM_PASSWORD，S3 用 AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY（可选 AWS_SESSION_TOKEN），无任何秘密默认值。Vela 注入 VELA_COMPONENT_REQUEST_ID、VELA_COMPONENT_OUTPUT_PREFIX、VELA_COMPONENT_OUTPUTS；工具从 GitLab 的 CI_PROJECT_ID/CI_COMMIT_SHA/CI_PIPELINE_ID/CI_JOB_ID 取身份，自己追加 Pipeline ID，不能重复拼接 prefix。

模板只发布组件字节与清单，不持有 Vela 管理令牌。请求创建可使用 `POST /api/component-build-requests`，body 为 `{"providerId":"corp-gitlab","project":"42","ref":"main","expected":[{"componentId":"component-output-cli","version":"1.0.0","platform":"linux-amd64"}],"variables":{"COMPONENT_VERSION":"1.0.0"}}`。版本变量须在受控 automation variableKeys 中显式允许；仓库复制已审查的 uploader 与模板，不能仅 include YAML 却缺少 scripts/component_output_cli.py。

工具实际接受 `--output COMPONENT VERSION PLATFORM FILE`，先计算并上传所有组件文件，最后上传固定 outputs.json。失败不自动重传、不发布成功清单，不存在 CI Vela register token、回调或直接置 ready 接口。输入只读身份、CI 写组件身份、Conductor 写 final/checksum 身份三者独立，CI 必须无最终包输出权限；ACL/IAM 限定受控项目/请求 prefix，出站仅允许配置的上传端点。固定模板 ref、权限隔离和真实 GitLab 来源核验需在部署环境单独验收，清单摘要本身不是来源证明，模板未声明 live 已通过。

## 16. 代理和网络

如果构建节点需要代理访问外部制品源，需要在 API 和 Runner 环境中配置：

```bash
HTTP_PROXY=http://proxy.internal:8080
HTTPS_PROXY=http://proxy.internal:8080
NO_PROXY=localhost,127.0.0.1,<api-host>,<s3-endpoint-host>,<nomad-host>
```

这些变量会被传给 Nomad Runner task。

排查网络问题时优先确认：

- Runner 主机能访问 `PACKAGING_API_URL`。
- 使用公开对象直连时，Runner 主机能访问 `S3_PUBLIC_URL`；私有锁定组件只需访问 Conductor。
- Runner 主机能解析组件固定 URL。
- `NO_PROXY` 包含 API、S3 endpoint、Nomad 内网地址。

## 17. 自动化测试

### 16.1 后端 API 测试

```bash
cd conductor
go test ./... -count=1
```

覆盖范围：

- 产品和 Manifest API。
- Manifest 校验和 Dry Run。
- 构建创建、审批、取消、重试、日志、Runner claim/complete。
- Preview 验证和 Release 发布门禁。
- 上传记录和下载信息。

### 16.2 前端单元测试

```bash
cd studio
npm test -- --run
```

覆盖范围：

- 管理后台核心渲染。
- 表单和状态展示。
- 门禁和构建数据展示逻辑。

### 16.3 E2E UI 测试

```bash
cd studio
npm run test:e2e
```

E2E 使用 Playwright 和 mock API 数据，覆盖：

- Dashboard 关键指标。
- 构建记录、发布门禁和详情页。
- 创建构建流程。
- 桌面和移动 Chromium 视口。

### 16.4 前端构建

```bash
cd studio
npm run build
```

### 16.5 自动化监测

本地或 CI 可以使用 Python 监测脚本做一次性健康检查：

```bash
python scripts/monitor_cli.py check --api-url http://127.0.0.1:8080
```

持续监测：

```bash
python scripts/monitor_cli.py watch \
  --api-url http://127.0.0.1:8080 \
  --interval 30
```

CI 中建议把告警提升为失败：

```bash
python scripts/monitor_cli.py check \
  --api-url http://127.0.0.1:8080 \
  --fail-on-warning
```

如果需要给外部监控系统采集结构化结果：

```bash
python scripts/monitor_cli.py check --json
```

脚本会输出 confirmation lights：

```text
[OK]    可继续
[WARN]  有风险，默认不让命令失败
[FAIL]  接口不可用或契约损坏，命令返回非 0
```

当前监测项：

| 检查项 | 失败条件 | 告警条件 |
|---|---|---|
| API health | `/api/health` 不可达或不是 `ok` | 无 |
| Product manifests | `/api/products` 契约错误 | 未加载任何产品 |
| Build API | `/api/builds` 契约错误 | 队列超过阈值、running build 没有 runner、失败构建超过阈值 |
| Release gate summary | 无 | 存在阻塞门禁 |
| Build log stream | 有日志样本但 SSE 契约错误 | 无 |
| Upload API | `/api/uploads` 契约错误 | 无 |
| Artifact metadata contract | 缺少 `sha256`、`downloadUrl` 或 `downloadPolicy` | 无 |
| Artifact retention | 无 | 过期制品超过阈值 |
| Runner API | `/api/runners` 契约错误 | 无 |
| Runner availability | 无 | stale、offline、unknown runner 超过阈值 |
| Active runner heartbeat | 无 | active runner 心跳或日志超过阈值 |

链路排查使用 `requestId` 或 `correlationId`：

```bash
python scripts/correlation_trace_cli.py trace \
  --api-url http://127.0.0.1:8080 \
  --correlation-id corr_xxx
```

脚本会只读查询审计事件、构建记录、构建日志、上传元数据和通知，输出每类资源的匹配数量。需要机器可读证据时使用：

```bash
python scripts/correlation_trace_cli.py trace \
  --api-url http://127.0.0.1:8080 \
  --request-id req_xxx \
  --json
```

默认使用 `/api/builds` 返回的内嵌日志；如果要逐个读取 `/api/builds/{id}/logs`，加 `--scan-build-log-endpoints`。当 `AUTH_ENABLED=true` 时，传入 `--token`，或设置 `PACKAGING_API_TOKEN` / `AUTH_ADMIN_TOKEN`。

Prometheus 风格指标：

```bash
curl http://127.0.0.1:8080/metrics
```

当 `AUTH_ENABLED=true` 时，`/metrics` 需要 viewer、operator 或 admin bearer token：

```bash
curl -H "Authorization: Bearer ${AUTH_VIEWER_TOKEN}" http://127.0.0.1:8080/metrics
```

当前指标包括：

| 指标 | 说明 |
|---|---|
| `packaging_builds_total` | 按 status、target、release channel 统计构建数量 |
| `packaging_release_gate_blockers_total` | 按 preview/release 阶段统计发布门禁阻塞项 |
| `packaging_preview_ready_builds_total` | 当前满足 Preview 验证门禁的构建数量 |
| `packaging_release_ready_builds_total` | 当前满足 Release 发布门禁的构建数量 |
| `packaging_uploads_total` | 按保留状态和下载策略统计上传制品 |
| `packaging_upload_bytes_total` | 按保留状态和下载策略统计上传制品字节数 |
| `packaging_runners_total` | 按状态和 target 统计 Runner |
| `packaging_runner_running_builds` | 每个 Runner 当前运行构建数量 |
| `packaging_runner_last_heartbeat_age_seconds` | Runner 最近 heartbeat/log 距当前秒数 |
| `packaging_runner_cache_entries` | 按 runner、target、stage、cache、status 暴露最近 cache 状态 |
| `packaging_runner_cache_bytes` | 从最近 cache heartbeat/log 摘要解析出的 cache 字节数 |
| `packaging_runner_cache_files` | 从最近 cache heartbeat/log 摘要解析出的 cache 文件数 |
| `packaging_runner_cache_scan_truncated` | Runner cache 扫描是否触达 `RUNNER_CACHE_SCAN_FILE_LIMIT` |

Prometheus 告警规则：

```bash
python scripts/observability_rules_cli.py check
```

规则文件位于 `infra/prometheus/vela-rules.yml`，可以按 Prometheus rule_files 方式加载：

```yaml
rule_files:
  - /etc/prometheus/rules/vela-rules.yml
```

当前告警覆盖：

| Alert | Severity | 触发条件 |
|---|---|---|
| `VelaAPIDown` | critical | Prometheus 无法抓取 Vela API |
| `VelaRunnerUnavailable` | warning | 存在 stale、offline 或 unknown Runner |
| `VelaActiveRunnerHeartbeatStale` | critical | Runner 有运行中构建但 heartbeat/log 超过 5 分钟 |
| `VelaRunnerCacheScanTruncated` | warning | Runner cache 扫描持续触达文件数上限 |
| `VelaBuildQueueBacklog` | warning | queued 构建超过 10 个并持续 10 分钟 |
| `VelaFailedBuildVolume` | warning | failed 构建超过 20 个并持续 15 分钟 |
| `VelaReleaseGateBlocked` | warning | Release gate 阻塞持续 30 分钟 |
| `VelaExpiredArtifactsPresent` | warning | 存在过期制品持续 30 分钟 |

规则校验会检查必备 alert、基础 Prometheus rule 结构、关键指标引用和 tab 缩进。生产环境可以按团队容量调整阈值，但不要删除 release gate、runner heartbeat 和 artifact retention 这三类告警。

Alertmanager 路由示例：

```bash
python scripts/alertmanager_config_cli.py check
```

示例文件位于 `infra/prometheus/alertmanager-vela.yml`，可以作为 Alertmanager 配置模板。生产 Prometheus 通过 `alerting.alertmanagers` 指向 Alertmanager：

```yaml
alerting:
  alertmanagers:
    - static_configs:
        - targets:
            - alertmanager.internal:9093
```

当前路由意图：

| Receiver | 匹配条件 | 用途 |
|---|---|---|
| `packaging-critical-oncall` | `severity="critical"` | API down、active runner heartbeat stale 等需要快速响应的问题 |
| `packaging-runner-ops` | `category="runner"` | Runner 离线、心跳异常、运行中任务异常 |
| `packaging-release-managers` | `category="release-gate"` | Release gate 长时间阻塞 |
| `packaging-artifact-ops` | `category="artifact"` | 过期制品、保留策略和清理问题 |
| `packaging-build-ops` | `category="build"` | 队列积压和失败构建堆积 |
| `packaging-default` | 默认路由 | 未匹配的 Vela 告警 |

示例 receiver 使用 webhook placeholder：`http://alert-router.internal/packaging/...`。生产环境可以替换为真实 webhook，也可以改成 Email、Slack、PagerDuty 或企业内部通知系统。保留 `send_resolved: true`，这样恢复事件也能进入通知闭环。

独立审计事件：

```bash
curl http://127.0.0.1:8080/api/audit-events
curl "http://127.0.0.1:8080/api/audit-events?buildId=<build-id>"
curl "http://127.0.0.1:8080/api/audit-events?uploadId=<upload-id>"
curl "http://127.0.0.1:8080/api/audit-events/archive?buildId=<build-id>"
```

认证开启时所有用户角色可读审计与导出归档。审计记录候选生命周期、QA 合格/拒绝/撤销、发布单双轨说明/绑定/漂移/Repackage/发布、通道策略与回滚、配置和制品动作。每条事件包含 actor、role、requestId、correlationId、resource、buildId/productId/uploadId 和动作元数据；不再产生新的旧 Build Preview 验证/发布写操作。

管理后台“审计中心”提供同一能力的 UI 入口：可以按 `action`、`resourceType`、`resourceId`、`productId`、`buildId`、`uploadId` 和 `limit` 过滤，查看 actor、role、requestId/correlationId 和 metadata 摘要，并导出当前筛选归档。导出成功后页面会显示最近一次归档的 `digest`、`signatureKeyId`、`archiveUri`、`archiveRetentionMode`、`archiveRetainUntil` 和 `archiveLegalHold`。

审计归档：

- `GET /api/audit-events/archive` 使用与审计查询相同的 filter。
- 返回 `schemaVersion=packaging.audit.archive/v1`、`generatedAt`、`archiveUri`、`archiveStoredAt`、`eventCount`、`filter`、`events`、`digestAlgorithm=sha256` 和 `digest`。
- 如果配置 `AUDIT_ARCHIVE_HMAC_KEY`，响应会包含 `signatureAlgorithm=hmac-sha256` 和 `signature`；如果同时配置 `AUDIT_ARCHIVE_HMAC_KEY_ID`，响应会包含非敏感的 `signatureKeyId`，用于说明当前使用哪一代 HMAC key。
- API 会把归档 payload 按 digest 写入当前 artifact store：本地为 `DATA_DIR/audit-archives/sha256/<digest>.json`，S3 为 `s3://<bucket>/audit-archives/sha256/<digest>.json`。同 digest 已存在时复用，不覆盖。
- 生产 WORM/对象锁可以配置：

```bash
AUDIT_ARCHIVE_RETENTION_MODE=COMPLIANCE   # 或 GOVERNANCE
AUDIT_ARCHIVE_RETENTION_DAYS=3650
AUDIT_ARCHIVE_LEGAL_HOLD=true
```

- 这些对象锁字段只在 `ARTIFACT_STORE=s3` 时生效；返回体会包含 `archiveRetentionMode`、`archiveRetainUntil` 和 `archiveLegalHold` 作为存储证据。本地文件系统只保证 digest-addressed 和首次写入不覆盖，不声称具备合规 WORM。
- S3 bucket 必须在创建时启用 Object Lock；如果对未启用对象锁的 bucket 写入 retention/legal hold headers，对象存储会拒绝写入。新 bucket 由平台创建时会按上述配置请求 `ObjectLocking=true`；已有 bucket 需要提前由运维创建并验证。
- 导出归档会额外写入一条 `audit.archive.export` 审计事件，但该事件不会包含在当前归档内容里。
- 归档可用于离线留存和验真；生产环境应把 HMAC key 放入 secret backend 或平台密钥管理系统，不要写入仓库。

对象锁 live 验收：

```bash
python scripts/rustfs_check.py \
  --endpoint 127.0.0.1:9000 \
  --access-key rustfsadmin \
  --secret-key rustfsadmin \
  --object-lock \
  --object-lock-bucket packaging-audit-lock
```

`--object-lock` 会运行额外的 Go 集成测试：创建或使用 object-lock bucket，写入 `audit-archives/sha256/<digest>.json`，再通过 S3 API 读取 object retention 和 legal hold 状态。生产验收必须使用 `--production` 并显式指定 `--object-lock-bucket` 或 `--bucket`；如果对象存储不是本机 Docker 容器，增加 `--skip-container-check`：

```bash
python scripts/rustfs_check.py \
  --production \
  --skip-container-check \
  --endpoint rustfs.example.com:9000 \
  --access-key "$S3_ACCESS_KEY" \
  --secret-key "$S3_SECRET_KEY" \
  --use-ssl \
  --object-lock \
  --object-lock-bucket packaging-audit-lock \
  --retention-mode COMPLIANCE \
  --retention-days 3650 \
  --legal-hold
```

生产模式会拒绝未开启 `--object-lock`、未显式指定 bucket、retention mode 非 `GOVERNANCE`/`COMPLIANCE` 或 retention days 小于 1 的验收。生产验收时建议使用一个新的生产同配置临时 bucket，避免已有 bucket 未启用 Object Lock 导致存储端拒绝 retention/legal hold header。

Runner cache 观测：

- Runner 每次构建会在 Build log 中写入 `cache before`、`cache components`、`cache after`。
- `/api/runners` 的 recent messages 也能看到 cache heartbeat 摘要。
- `/metrics` 会从最近 cache heartbeat/log 摘要导出 `packaging_runner_cache_entries`、`packaging_runner_cache_bytes`、`packaging_runner_cache_files` 和 `packaging_runner_cache_scan_truncated`。
- Runner workspace 会生成 `context/rendered/runner-cache-before.json`、`runner-cache-components.json`、`runner-cache-after.json`。
- 可通过 `RUNNER_CACHE_SCAN_FILE_LIMIT` 控制每个 cache 路径最多扫描的文件数，默认 `5000`。

Runner 主机 cache 巡检：

```bash
python scripts/runner_cache_cli.py report \
  --path bun=/var/cache/packaging/bun \
  --path dagger=/var/cache/packaging/dagger \
  --path artifacts=/var/cache/packaging/artifacts
```

Runner cache 清理默认是 dry-run：

```bash
python scripts/runner_cache_cli.py cleanup --path artifacts=/var/cache/packaging/artifacts
python scripts/runner_cache_cli.py cleanup --apply --path artifacts=/var/cache/packaging/artifacts
```

`cleanup --apply` 只删除 cache 目录下的子项，不删除 cache 根目录；脚本会拒绝看起来不像 cache 或 packaging 的路径。

常用阈值参数：

```bash
python scripts/monitor_cli.py check \
  --max-queued-builds 20 \
  --max-failed-builds 50 \
  --max-expired-artifacts 5 \
  --max-unhealthy-runners 1 \
  --runner-stale-minutes 10
```

监测脚本的单元测试：

```bash
python -m unittest scripts.monitor_cli_test
python -m unittest scripts.observability_rules_cli_test
python -m unittest scripts.alertmanager_config_cli_test
python -m unittest scripts.gitlab_package_check_cli_test
python -m unittest scripts.lifecycle_cli_test
python -m unittest scripts.fixture_golden_cli_test
python -m unittest scripts.correlation_trace_cli_test
python -m unittest scripts.oidc_check_cli_test
python -m unittest scripts.production_readiness_cli_test
python -m unittest scripts.windows_runner_check_cli_test
```

生产 readiness 聚合门禁：

```bash
python scripts/production_readiness_cli.py check
```

默认会运行本地治理检查，包括 Prometheus 规则、Alertmanager 路由示例、生命周期回收检查和 runner fixture golden artifact 检查；需要真实外部系统的 live gate 默认显示 `[WARN] skipped`。发布前自动化应显式要求 live gate，避免漏跑：

```bash
python scripts/production_readiness_cli.py check \
  --full-conductor \
  --require-idp-live \
  --idp-live \
  --require-object-lock-live \
  --object-lock-live \
  --require-gitlab-live \
  --gitlab-live \
  --require-windows-live \
  --windows-live \
  --require-nomad-live \
  --nomad-live \
  --nomad-require-token \
  --nomad-require-acl \
  --nomad-require-mtls \
  --require-nomad-linux-node \
  --require-nomad-windows-node \
  --require-artifact-retention-live \
  --artifact-retention-live \
  --require-notification-routing-live \
  --notification-routing-live \
  --notification-route critical=https://alert-router.internal/packaging/critical \
  --notification-route error=https://alert-router.internal/packaging/default \
  --report-file artifacts/production-readiness.json
```

`--report-file` 会保留终端里的 `Confirmation lights`，同时写出机器可读 JSON；如果流水线只需要 JSON 输出，可以使用 `--json`。报表 schema 是 `packaging.production_readiness.report/v1`，字段包括 `generatedAt`、`status`、`exitCode`、`summary` 和 `gates`，可直接作为发布门禁证据归档。

如果生产启用 server-side session/token broker，聚合门禁需要把 broker 作为 IdP live 的强制子检查运行：

```bash
python scripts/production_readiness_cli.py check \
  --idp-live \
  --broker-live \
  --require-broker \
  --broker-code "$OIDC_BROKER_CODE" \
  --broker-code-verifier "$OIDC_BROKER_CODE_VERIFIER" \
  --broker-redirect-uri "$OIDC_REDIRECT_URI" \
  --broker-logout \
  --require-session-store
```

生产环境可以把 IdP、RustFS、GitLab、Windows runner、Nomad、通知路由和后端 API 参数通过命令行传入，也可以使用 `OIDC_*`、`RUSTFS_*`、`GITLAB_*`、`WINDOWS_*`、`NOMAD_*`、`PACKAGING_API_URL`、`PACKAGING_API_TOKEN` 等环境变量。聚合脚本只负责编排专项脚本；实际 OIDC/JWKS、broker、object-lock bucket、GitLab package、Windows packager/signing、Nomad leader/node class、Artifact retention API 行为、Notification routing 的校验仍由对应专项脚本完成。

Nomad 生命周期回收检查：

```bash
python scripts/lifecycle_cli.py check
python scripts/lifecycle_cli.py check --full-conductor
python scripts/nomad_check_cli.py check \
  --production \
  --address "$NOMAD_ADDR" \
  --ca-cert "$NOMAD_CACERT" \
  --client-cert "$NOMAD_CLIENT_CERT" \
  --client-key "$NOMAD_CLIENT_KEY" \
  --require-token \
  --require-acl \
  --require-mtls \
  --require-linux-node \
  --require-windows-node
python scripts/artifact_retention_cli.py check \
  --api-url "$PACKAGING_API_URL" \
  --token "$PACKAGING_API_TOKEN" \
  --max-expired-artifacts 0
python scripts/notification_routing_cli.py check \
  --api-url "$PACKAGING_API_URL" \
  --token "$PACKAGING_API_TOKEN" \
  --route critical=https://alert-router.internal/packaging/critical \
  --route error=https://alert-router.internal/packaging/default
```

`lifecycle_cli.py` 使用 fake scheduler 覆盖 Nomad allocation failed/lost、Nomad 提前 complete、Runner heartbeat timeout、终态构建不被回收、Nomad inspect 错误可观测等场景，不需要真实 Nomad 集群。`nomad_check_cli.py` 是真实集群 live readiness 检查，会确认 leader、ready nodes，以及可选的 Linux/Windows node class；生产模式默认要求 HTTPS，内部 HTTP 集群必须显式增加 `--allow-http`。

`artifact_retention_cli.py` 是真实 API 行为检查，会确认上传记录包含 sha256、downloadUrl、downloadPolicy 和 retentionStatus，并抽样请求 expired 上传的 downloadUrl，期望返回 HTTP 410。它用于验证平台保留策略和下载门禁；对象锁、retention mode、legal hold 仍由 `rustfs_check.py --object-lock` 验证。

`notification_routing_cli.py` 是通知外部接收器检查，会确认通知 severity 使用稳定枚举，并验证高风险 severity 已配置 webhook route。默认 dry-run，不会向外部发送；加 `--send` 后才会把匹配通知 POST 到对应 route，payload schema 为 `packaging.notification.dispatch/v1`。

### 16.6 文档和格式检查

```bash
git diff --check
```

### 16.7 错误提示、日志和国际化

错误处理设计见 [Error Handling](error-handling.md)。

当前约定：

- 前端用户提示使用中文，后续通过 `error.code` 和 `error.details[].code` 做国际化。
- 后端服务日志、Runner 日志和构建技术日志可以使用英文。
- API 错误返回结构化字段，包括 `status`、`code`、`messageKey`、`severity`、`category`、`retryable`、`requestId`、`correlationId` 和 `details`。
- 前端不能依赖后端 `message` 或英文 `reason` 判断错误类型；这些文本只作为 fallback 或技术详情。
- API/audit/build/runner 请求日志会持久化 requestId/correlationId；artifact metadata 会记录上传创建请求的链路字段，下载请求通过 `upload.download` audit event 关联。

## 18. 常见故障处理

### 17.1 Manifest 保存失败

现象：

- 保存时提示 `manifest validation failed`。

检查：

- 是否缺少 `id`、`name`、`targets`、`profiles`、`versions`、`components`、`config`。
- `targets` 是否只包含 `linux` 或 `windows`。
- 每个 target 是否有 `targetConfig`。
- 组件 source 是否有合法 `kind`。
- workload runtime 是否为 `docker` 或 `systemd`。
- workload 引用的 component 是否存在。

### 17.2 Dry Run 不通过

检查：

- 当前选择的 target 是否在 Manifest 中声明。
- 当前 profile/customer 覆盖 JSON 是否有效。
- required 组件是否能解析出 URI。
- 模板变量是否能从 config、variables、targetConfig 中取得。

### 17.3 构建一直停在 pending_approval

说明：

- 构建创建后默认等待审批。

处理：

- 在构建记录页面点击“审批通过”。
- 或调用 `POST /api/builds/{id}/approve`。

### 17.4 构建一直停在 queued

检查：

- 本地调试时是否启动了 Runner。
- 真实模式下 API 是否设置 `DRY_RUN=false`。
- Nomad server 是否可用。
- Nomad client 是否在线。
- target 是否匹配 Runner，例如 Linux 构建不能被 Windows Runner 领取。
- node class 是否匹配 `linux-packager` 或 `windows-packager`。

### 17.5 构建 running 后超时或失败

检查：

- Runner 日志是否能看到心跳。
- Runner 是否能下载组件。
- 仅启用公开对象直连时检查 `S3_PUBLIC_URL` 是否可访问；私有锁定组件检查 Conductor 代理端点。
- `ARTIFACT_ROOT` 是否正确。
- Linux Dagger 是否能访问 Docker socket。
- Windows `WINDOWS_PACKAGER_CMD` 是否存在且能在宿主机运行。
- `RUNNER_TIMEOUT_SECONDS` 是否过短。

### 17.6 QA 资格被阻塞

检查候选是否 succeeded、final/checksum 是否由同一次 attempt 核验、保留期是否有效、BuildLock 与参数是否一致，以及所选通道是否符合来源限制。stable 不能使用 latest、通配符 URI 或直接 Job Artifact。

### 17.7 ProductRelease 发布被阻塞

查看发布单四段状态和稳定错误码：产品/研发说明是否均确认、目标平台是否全部绑定、QA 资格是否包含通道、漂移是否经研发确认、重封包与冒烟是否成功。stable 还要求 pending_final_approval 与独立管理员身份。修复对应输入并使用最新 revision 重试，不恢复旧 Build 发布路由。

## 19. 需求核对清单

可用以下清单核对当前实现与需求是否一致：

| 需求 | 当前状态 | 核对方式 |
|---|---|---|
| 管理后台中文化 | 已覆盖 | 前端页面和关键操作文案为中文 |
| Dashboard Admin 风格 | 已覆盖 | 总览指标、构建队列、资产、最近构建、详情抽屉 |
| 产品 Manifest 管理 | 已覆盖 | Manifest 页面支持编辑、结构化、校验、功能检查、Dry Run |
| Manifest 历史恢复 | 已覆盖 | Manifest 历史页签和 revision restore API |
| Profile/客户覆盖 | 已覆盖 | 覆盖配置页面和 overlay API |
| Linux/Windows target | 已覆盖 | Manifest targets、targetConfig、Runner target claim |
| 候选安装包构建 | 按契约核对 | 默认直接 queued，显式 candidateApprovalRequired 才审批 |
| QA 资格与发布单 | 按契约核对 | QA PUT、双轨说明、绑定、Repackage、ProductRelease publish |
| stable 可复现与职责分离 | 按契约核对 | fixed identity、QA eligible、完整输出/冒烟证据、独立 admin |
| 发布门禁前后端对齐 | 按契约核对 | `/release-check?channel=stable` 与发布单四段门禁分开 |
| 自动化监测 | 已覆盖 | `python scripts/monitor_cli.py check` |
| Linux Runner 部署文档 | 已覆盖 | 本文档和 `docs/nomad-runner-lifecycle.md` |
| Windows Runner 部署文档 | 已覆盖 | 本文档和 `runner/README.md` |
| API 自动化测试 | 已覆盖 | `go test ./... -count=1` |
| 前端 E2E UI 测试 | 已覆盖 | `npm run test:e2e` |
| 认证和权限 | 基础覆盖 | 默认关闭；开启后保护写操作、构建动作、Runner API 和下载策略；OIDC/JWKS JWT、前端 OIDC Code + PKCE、服务端 session/token broker、持久化 session store 和 logout/revoke 已有 MVP，生产 IdP 验收和 refresh-token 轮换仍在 P1 |
| 审计中心 | 已覆盖 MVP | 审计事件查询、筛选、归档导出和 digest/signature/object-lock evidence 展示 |
| 通知中心 | 已覆盖 MVP | 顶部通知入口、未读数、单条/全部已读、构建生命周期通知、Runner 离线通知、存储异常通知、已读通知保留策略和构建详情跳转 |

## 20. 一键本地验收流程

本地完整链路建议优先使用 Python 验收脚本：

```bash
python scripts/acceptance_cli.py run
```

脚本会执行以下动作：

1. 检查或启动本地 API。默认会启动 Docker 化 API 容器，并加入 `packaging-net`。
2. 检查 Docker daemon、runner 镜像、Dagger engine 镜像、Dagger 基础镜像和队列隔离。
3. 上传本地测试组件，作为 `manual-upload` 组件来源。
4. 创建 Linux Preview 构建，版本固定为 `1.0.0`。
5. 默认直接进入队列；仅显式开启候选审批时调用 approve。
6. 运行 Docker runner，runner 内部调用 Dagger 生成 `tar.gz`。
7. 校验候选成功、制品下载、QA 资格及所选通道 release-check；这不是完整 ProductRelease 或 live 验收。

默认前提：

- PostgreSQL 容器 `packaging-postgres` 已启动；脚本会把它连接到 `packaging-net`。
- Docker 可以运行 Linux 容器。
- Docker runner 可以挂载 `/var/run/docker.sock`。
- 本地没有其他 `queued` 的 Linux 构建，避免 runner 领错任务。

常用命令：

```bash
# 只检查前置条件
python scripts/acceptance_cli.py check

# 强制重建 runner 镜像
python scripts/acceptance_cli.py run --rebuild-runner

# 使用宿主机上已有的 API
python scripts/acceptance_cli.py run \
  --api-mode host \
  --runner-api-url http://host.docker.internal:8080

# 复用或指定 Docker API 容器名
python scripts/acceptance_cli.py run \
  --api-url http://127.0.0.1:8081 \
  --api-container packaging-api-docker \
  --runner-api-url http://packaging-api-docker:8080

# 使用 RustFS 作为 S3-compatible 测试实现跑完整验收
python scripts/acceptance_cli.py run \
  --artifact-store s3 \
  --s3-container packaging-rustfs \
  --s3-endpoint 127.0.0.1:9000 \
  --s3-access-key rustfsadmin \
  --s3-secret-key rustfsadmin \
  --s3-bucket packaging-artifacts \
  --s3-force-path-style

# Windows Preview fixture 验收
python scripts/acceptance_cli.py run --target windows --rebuild-runner
```

成功后应看到：

- build 默认从 `queued -> running -> succeeded`，QA 后仍为 succeeded；显式审批策略才包含 pending_approval。
- `artifactUri` 指向 `local-upload://...`。
- `downloadUrl` 可下载。
- QA 合格后 `/api/builds/{id}/release-check?channel=stable` 返回 `releaseReady=true`；发布单端到端需另按第 10 节验收。

使用 `--artifact-store s3` 时，成功结果中的 `artifactUri` 应指向 `s3://...`，用于验证最终制品已经写入配置的 S3-compatible 存储。

Windows fixture 验收会默认把 runner 的 `WINDOWS_PACKAGER_CMD` 设置为 `python3 /app/fixtures/windows_setup_packager.py`，把 `WINDOWS_SIGNING_CMD` 设置为 `python3 /app/fixtures/windows_signing_fixture.py`。验收脚本会下载最终制品并校验 `PACKAGING_PLATFORM_WINDOWS_SETUP_FIXTURE_V1`、`PACKAGING_PLATFORM_WINDOWS_SIGNING_FIXTURE_V1` marker 和 build id，确保 Windows 目标没有退回到占位包，也没有跳过签名 hook。使用真实 Inno/WiX/SignTool 命令时可以传入 `--windows-packager-command` 和 `--windows-signing-command`；如果不用内置 fixture，可以配合 `--no-verify-windows-fixture` / `--no-verify-windows-signing-fixture` 关闭 fixture marker 校验。

### 20.1 隔离 GitLab CE 测试实例

`infra/gitlab/docker-compose.yml` 与 `infra/gitlab/gitlab.rb` 固定 Linux amd64 GitLab CE 19.5.9 和 Runner 19.5.5 的镜像摘要。这是小型临时测试实例，不是生产容量配置；GitLab 限制 3 GiB RAM / 4 GiB RAM+swap / 2 CPU，Runner manager 限制 192 MiB RAM，CI 单任务运行。按官方低内存指引启用 swap、降低 Puma/Sidekiq 并发、关闭监控与邮件；不能将其视为通用安装规格已满足。

当前部署目录为 `ubuntu-a:/home/airocov/vela-gitlab-acceptance`。配置文件与仓库副本一致，`runner/config.toml` 含 Runner authentication token，权限必须为 `0600`，不得提交或打印。GitLab config/logs/data 使用本项目命名卷，不共用已有制品服务的数据卷。

```bash
# 本机访问：保持此 SSH 会话运行，再打开 http://localhost:18929。
ssh -NT -o ExitOnForwardFailure=yes -o ServerAliveInterval=30 \
  -L 127.0.0.1:18929:127.0.0.1:18929 ubuntu-a

# 查看服务状态；Docker health 通过不等于 NGINX 已就绪。
ssh ubuntu-a 'cd /home/airocov/vela-gitlab-acceptance && docker compose ps'
ssh ubuntu-a 'curl --fail --noproxy "*" -o /dev/null http://127.0.0.1:18929/users/sign_in'

# 停止并保留数据；重新启动不重新注册 Runner。
ssh ubuntu-a 'cd /home/airocov/vela-gitlab-acceptance && docker compose stop'
ssh ubuntu-a 'cd /home/airocov/vela-gitlab-acceptance && docker compose up -d'
```

初始管理员名为 `root`，初始密码位于该实例 config 卷内 `/etc/gitlab/initial_root_password`，仅由管理员在本机终端读取并登录后修改；不要在聊天、日志或验收证据中输出密码。初始密码文件会按 GitLab 自身生命周期删除，之后使用官方密码重置流程。

只发布 `127.0.0.1:18929`，不发布 SSH/HTTPS/Registry 端口。Runner manager 的 Docker socket 属于可信管理面；CI job 不挂载 socket、不启用 privileged，且仅允许预拉取的固定 Python 镜像。作业网络使用 Docker `internal` + `gateway_mode_ipv4=isolated`，桥上没有宿主地址，GitLab 容器同时关闭 IP forwarding，防止访问宿主 `0.0.0.0:2375` Docker API。普通 `internal` 网络不足以隔离宿主监听器，不得退回普通桥或 host 网络。

持久部署的 CI 网络不连接 Astrum/S3，也没有外网。部署冒烟仅证明真实 GitLab checkout、打包及作业网络隔离；不证明组件上传、Conductor 回收、存储 ACL 或完整 live 验收通过。接通存储前必须单独配置最小权限身份和仅到授权存储端点的连通性，不能为方便将作业接入 manager 网络或暴露宿主 Docker API。

回滚部署使用上述 `docker compose stop`，保留数据与现有服务；永久删除须另行确认，仅针对 `vela-gitlab-acceptance` 项目的容器、网络、卷和专用 GitLab 项目。不得运行全局 `docker system prune --volumes` 或删除其他项目数据库卷。

配置依据：[GitLab Docker 安装](https://docs.gitlab.com/install/docker/installation/)、[官方低内存指引](https://docs.gitlab.com/omnibus/settings/memory_constrained_envs/)、[Docker isolated 网关](https://docs.docker.com/engine/network/port-publishing/#gateway-modes)。低内存指引明确提示功能或性能可能降级，部署冒烟不能代替长期稳定性和生产容量验收。

2026-12-06 组件交付专项临时增加固定到 RustFS `9000` 的 TCP 转发容器，无宿主端口、无 IP forwarding、只读文件系统且删除全部 capability。CI 作业仍在 isolated 网络，不直接连接现有制品服务网络。实际 Pipeline `2` 使用原样 `scripts/component_output_cli.py` 与 `infra/ci/component-outputs.gitlab-ci.yml` 完成组件先传、清单最后上传，再由独立 Conductor 核验并登记。Pipeline `3/4/5` 分别验证大小、摘要和跨 Pipeline Job 拒绝，不修改 GitLab 真实状态。

专项 IAM 使用两个专用 bucket 和三套互不复用的凭据：CI 仅可 PUT 自有输入 prefix，Conductor 输入身份仅可 GET 自有输入，最终输出身份仅可读写另一 bucket 的自有输出 prefix。越权 PUT/GET/DELETE 均以实际存储返回 403 为证，不以应用清单校验代替 ACL。Conductor 的 GitLab 凭据为次日到期的项目 bot token，通过 SecretRef 引用；现有受保护 ref 和 Pipeline 变量权限要求该 bot 为项目 Maintainer，不是管理员。CI 中只配置 protected/masked 的输入写凭据，不注入 Conductor 或最终输出凭据。

专项完成后已撤销临时管理员和项目 token，删除本次项目变量、IAM 用户/策略、自有 bucket/对象及固定转发容器，停止自有 Conductor。GitLab/Runner、原有服务和私有项目的真实 Pipeline 历史保留，CI 恢复为无存储连通性。脱敏证据位于 `.tmp/gitlab-live-20261206/`，计划中的通过项限 S3/RustFS 来源和字节核验，不涵盖 Astrum ACL、生产 TLS、真实 Nomad 打包或完整 live 集成部署。

## 21. 手工推荐验收流程

建议按下面顺序验收：

1. 启动 PostgreSQL、后端和前端。
2. 打开管理后台，确认总览、创建构建、构建记录、Manifest、覆盖配置、制品上传都能进入。
3. 在 Manifest 页面加载 `lsap`，检查校验、功能检查、Dry Run。
4. 上传一个测试制品，确认上传记录、URI、sha256 和下载链接正常。
5. 创建 Linux candidate，使用固定版本 `1.0.0`；确认默认直接入队，再对显式审批策略单独验收。
6. 用本地或 Nomad Runner 完成候选，检查 BuildLock、输出/checksum、日志及 byte readiness。
7. QA 调用资格接口选择目标通道，确认 Build 保持 succeeded，并检查 channel release-check。
8. 创建发布单，由 product/operator 分别确认说明，QA 绑定每个平台，研发确认漂移。
9. 触发 Repackage，核对包内 release-docs、hash 与冒烟；stable 由独立 admin 终审，检查全部指针原子更新。
10. 验收 latest/download 的 platform/token/public 策略、SHA-256、无秘密元数据、历史回滚、在线文案与文档修订包；latest/通配符/职责冲突应被 stable 门禁拒绝。
11. 对 Windows 重复候选与重封包；fixture 仅证明控制面，生产仍需真实 Inno/SignTool/Nomad 链路，不能计作 live 通过。
12. 执行后端 API 测试、前端单测、E2E UI 测试和前端构建。

## 22. 关联文档

- [Architecture](architecture.md)
- [API](api.md)
- [Local Acceptance](local-acceptance.md)
- [Nomad Runner Lifecycle](nomad-runner-lifecycle.md)
- [Runner README](../runner/README.md)
- [lsapctl Runtime Contract](lsapctl-runtime.md)
- [Product Manifest Schema](product-manifest.schema.json)
