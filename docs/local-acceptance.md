# 一键本地验收流程

## Windows 候选安装包

在已安装 Python 3、Go、Bun、Node.js（支持 `--experimental-strip-types`）、Studio 和 Runner 依赖、Playwright Chromium 及 Inno Setup 的 Windows 主机上，从仓库根目录运行：

```text
python scripts/windows_local_acceptance.py
```

脚本临时启动仅限回环地址的 Conductor 和 Studio。Go 构建通过临时 overlay 限制监听地址，产品与 JSON 存储位于临时目录。浏览器先检查必需组件缺失时无法继续，再上传示例程序和 JSON 配置，发起无需审批、跳过签名的候选构建。Windows Runner 直接领取任务，调用 Inno 编译并回传安装包与校验文件。

验收检查构建状态、签名跳过状态、两个输入的锁定摘要、下载文件的 PE 头和服务端 SHA-256。下载结果保存在 `.artifacts/windows-local/`，文件名含构建 ID。脚本不安装、不发布，不连接生产服务。调度使用 `DRY_RUN=true`，因此不覆盖 Nomad、生产鉴权、远端对象存储、签名或客户机安装升级。

## Docker 与 Dagger 候选构建

本文档说明如何在本机用一条命令验证 Vela 的核心闭环：

```text
PostgreSQL -> API -> candidate Build -> Docker Runner -> Dagger -> Artifact Upload -> QA qualification -> channel release-check
```

该流程核对本地候选构建、输出字节和 QA 门禁，不代表 ProductRelease 全链或生产 live 通过。双轨文档、绑定、Repackage、终审、通道策略和回滚按 [操作文档第 10 节](operation-guide.md#10-productrelease-发布) 与 [HTTP 请求集](platform-api.http) 另验收。

`acceptance_cli.py --auth-enabled` 会故意拒绝本地 Docker fixture 和进程环境中的 runner bearer/capability/HMAC；本地 fixture 只能验证控制面，不是 auth-enabled Nomad 生产验收。真实部署请在 dispatch 后使用 `runner_e2e_cli.py check --live`。

## 1. 前置条件

需要先确认以下依赖可用：

- Python 3。
- Go 工具链。
- Docker 可运行 Linux 容器。
- PostgreSQL 容器已启动，默认容器名为 `packaging-postgres`。
- 本地已有或可拉取以下镜像：
  - `debian:stable-slim`
  - `alpine:latest`
  - `registry.dagger.io/engine:v0.21.3`
- runner 镜像可构建，默认镜像名为 `packaging-runner:local`。

默认数据库连接：

```bash
postgres://packaging:packaging@127.0.0.1:5432/packaging?sslmode=disable
```

如果你的数据库连接不同，可以通过 `--database-url` 指定。

## 2. 最短使用方式

在仓库根目录执行：

```bash
python scripts/acceptance_cli.py run
```

默认行为：

1. 如果 `http://127.0.0.1:8080/api/health` 不可用，脚本会启动一个 Docker 化 API 容器。
2. API 容器名默认为 `packaging-api-acceptance`。
3. API 容器会加入 Docker 网络 `packaging-net`。
4. 脚本会把 `packaging-postgres` 连接到 `packaging-net`。
5. 脚本会构建临时 Linux API 二进制并挂载仓库到 API 容器。
6. 脚本上传测试组件并创建 Linux candidate；默认直接 queued，只有产品 `candidateApprovalRequired=true` 时才审批。
7. 脚本运行 `packaging-runner:local`，runner 内部调用 Dagger。
8. 成功后核对最终包/checksum 和下载，再对候选授予 QA `release_eligible` 并查询所选通道 release-check；Build 仍为 `succeeded`。
9. 脚本结束时会停止临时 API 容器并清理临时 API 二进制。

成功判据以 API 事实和脚本报告为准，不以历史输出文本当作当前证据：候选 `status=succeeded`、final/checksum 完成服务端核验、下载摘要一致、`qaQualification.status=release_eligible`，且其 eligibleChannels 包含查询通道。`previewReady=true` 仅证明字节/锁就绪；所选通道 `releaseReady=true` 还需 QA 资格，stable 加固定身份限制。

## 3. 只检查环境

如果只想确认前置条件，不创建构建、不运行 runner：

```bash
python scripts/acceptance_cli.py check
```

通过时会显示：

```text
Confirmation lights:
  [OK] Packaging API: http://127.0.0.1:8080/api/health
  [OK] Docker daemon: ...
  [OK] Product manifest: lsap
  [OK] Runner queue isolation: no queued target build
```

## 4. 检查 RustFS 存储（不使用 MinIO）

如果本机已经启动 RustFS 容器，可以验证制品仓库解析能力：

```bash
python scripts/rustfs_check.py
```

默认参数：

- 容器名：`packaging-rustfs`
- Endpoint：`127.0.0.1:9000`
- 凭据：`rustfsadmin` / `rustfsadmin`

该检查会在需要时把容器连接到 Docker `bridge`，确认 TCP 端口可访问，然后运行后端 RustFS 集成测试。测试会创建临时 bucket，上传组件制品和 `.sha256` sidecar，解析 `artifact-repository` 通配符来源，并确认结果可以锁定为精确 `s3://bucket/object` URI 和 sha256。

如果要同时验证审计归档对象锁：

```bash
python scripts/rustfs_check.py \
  --object-lock \
  --object-lock-bucket packaging-audit-lock
```

如果目标是托管 RustFS 服务而不是本地 Docker 容器：

```bash
python scripts/rustfs_check.py \
  --production \
  --skip-container-check \
  --endpoint rustfs.example.com:9000 \
  --access-key "$RUSTFS_ACCESS_KEY" \
  --secret-key "$RUSTFS_SECRET_KEY" \
  --use-ssl \
  --object-lock \
  --object-lock-bucket packaging-audit-lock \
  --retention-mode COMPLIANCE \
  --retention-days 3650 \
  --legal-hold
```

生产模式会拒绝未开启 `--object-lock`、未显式指定 bucket、retention mode 非 `GOVERNANCE`/`COMPLIANCE` 或 retention days 小于 1 的验收，避免用临时 bucket 或无效策略冒充对象锁 live 验收。

## 5. 强制重建 Runner

如果刚修改过 `runner/`，建议强制重建 runner 镜像：

```bash
python scripts/acceptance_cli.py run --rebuild-runner
```

脚本会执行等价于下面的构建：

```bash
docker build -t packaging-runner:local runner
```

## 6. Windows Preview Fixture 验收

Windows 候选可显式使用内置 setup fixture 验证控制面，但 fixture 不是安装器或真实签名证据。未配置自定义 `WINDOWS_PACKAGER_CMD` 时，真实 Windows Runner 使用 BuildLock 快照的 `setup.iss` 和本机 `ISCC.exe`（可通过 `INNO_SETUP_COMPILER` 指定）生成安装器；缺少模板/编译器会失败，不再生成占位 exe。`release_repackage` 不采纳自定义 fixture 打包命令，强制使用快照模板和原生 Inno Setup。签名可选；配置后必须执行真实 `signtool sign` 及 `verify /pa`，不能用 fixture 替代。

```bash
python scripts/acceptance_cli.py run --target windows --rebuild-runner
```

默认行为：

1. acceptance CLI 会把 `WINDOWS_PACKAGER_CMD` 设置为 `python3 /app/fixtures/windows_setup_packager.py`。
2. acceptance CLI 会把 `WINDOWS_SIGNING_CMD` 设置为 `python3 /app/fixtures/windows_signing_fixture.py`。
3. packager fixture 从 runner workspace 的 `context/build-lock.json`、`context/final-config.json`、`context/rendered/components.json` 和组件文件生成一个 `*-setup.exe` fixture 文件。
4. signing fixture 在 runner 计算 sha256 和上传之前追加固定 marker `PACKAGING_PLATFORM_WINDOWS_SIGNING_FIXTURE_V1` 和确定性签名元数据。
5. 生成内容包含固定 marker `PACKAGING_PLATFORM_WINDOWS_SETUP_FIXTURE_V1`、build id、产品、版本、组件数量、上下文 checksum 和签名 fixture marker。
6. 脚本下载最终制品后会校验 setup marker、signing marker 和 build id，防止误把 runner 的占位文件或未签名 fixture 当成通过。

如果要用真实 Windows 打包命令，可以覆盖：

```bash
python scripts/windows_runner_check_cli.py check \
  --packager-command "iscc C:\\packaging-runner\\context\\rendered\\setup.iss" \
  --signing-command "signtool sign /fd SHA256 /tr http://timestamp.digicert.com /td SHA256 %OUTPUT%"

python scripts/acceptance_cli.py run \
  --target windows \
  --windows-packager-command "iscc C:\\packaging-runner\\context\\rendered\\setup.iss" \
  --windows-signing-command "signtool sign /fd SHA256 /tr http://timestamp.digicert.com /td SHA256 %OUTPUT%" \
  --no-verify-windows-fixture
```

`windows_runner_check_cli.py` 在真实 Windows Runner 主机检查工具链，不把 fixture 当成正式发布证据。关闭本地 fixture 的参数仍可用于原生工具链验收，但必须有快照 setup.iss 和可执行 ISCC；缺少工具链是明确失败，不是旧占位路径。完整 release_repackage 必须继续验证包内文档和 Conductor 完整性回调。

## 7. Linux Dagger Fixture 验收

Linux 生产打包最终应由产品侧提供真实 `DAGGER_LINUX_PACKAGE_CMD` 或默认 tar 包逻辑。为了让本地和 CI 可以验证 Dagger 路径、组件下载、上下文渲染、上传和 Preview gate，runner 镜像内置了一个确定性的 Linux package fixture：

```bash
python scripts/acceptance_cli.py run --linux-packager-fixture --rebuild-runner
```

默认行为：

1. acceptance CLI 会把 `DAGGER_LINUX_PACKAGE_CMD` 设置为 `python3 /workspace/context/rendered/linux_package_packager.py`。
2. runner 会把 `runner/fixtures/linux_package_packager.py` 复制到 Dagger context 的 `context/rendered/`。
3. 如果 `--dagger-install-tools` 仍是默认 `skip`，acceptance CLI 会为 fixture 设置 `apk add --no-cache python3 tar gzip coreutils bash`，适配默认 Alpine base image。
4. fixture 会生成一个 `.tar.gz`，包含固定 marker `PACKAGING_PLATFORM_LINUX_PACKAGE_FIXTURE_V1`、build id、产品、版本、组件/工作负载数量和上下文 checksum。
5. 脚本下载最终制品后会校验 marker 和 build id，防止误把普通 tar 包当成 Dagger fixture 验收通过。

如果你要验证真实 Linux 打包命令，不要开启 `--linux-packager-fixture`，而是通过环境变量或 Nomad 配置设置 `DAGGER_LINUX_PACKAGE_CMD` / `LINUX_PACKAGER_CMD`。

## 8. 使用宿主机已有 API

默认模式会启动 Docker 化 API。若你已经在宿主机启动了 API，可以使用 host 模式：

```bash
python scripts/acceptance_cli.py run \
  --api-mode host \
  --runner-api-url http://host.docker.internal:8080
```

注意：

- Windows 或 Docker Desktop 环境中，`host.docker.internal` 通常可用。
- 如果 runner 容器无法访问宿主机 API，请改用默认 Docker API 模式。

## 9. 使用自定义端口或容器名

如果 8080 已被占用，可以改用 8081：

```bash
python scripts/acceptance_cli.py run \
  --api-url http://127.0.0.1:8081 \
  --api-container packaging-api-docker \
  --runner-api-url http://packaging-api-docker:8080
```

此时：

- 浏览器和宿主机访问 `http://127.0.0.1:8081`。
- runner 容器访问 `http://packaging-api-docker:8080`。

## 10. 常用参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--api-url` | `http://127.0.0.1:8080` | 宿主机访问 API 的地址 |
| `--runner-api-url` | 自动推导 | runner 容器访问 API 的地址 |
| `--api-mode` | `docker` | `docker` 或 `host` |
| `--api-container` | `packaging-api-acceptance` | 临时 API 容器名 |
| `--api-docker-network` | `packaging-net` | API 和 runner 使用的 Docker 网络 |
| `--postgres-container` | `packaging-postgres` | PostgreSQL 容器名 |
| `--database-url` | 默认 PostgreSQL URL | 数据库连接 |
| `--artifact-store` | `local` | `local` 或 `s3`；`minio` 仅为弃用兼容别名 |
| `--s3-container` | `packaging-rustfs` | 本地 S3-compatible 测试容器名，Docker API 模式下会连接到验收网络 |
| `--s3-endpoint` | `127.0.0.1:9000` | 宿主机访问 S3 Provider 的 endpoint |
| `--api-s3-endpoint` | 自动推导 | API 容器访问对象存储的 endpoint，默认使用 `--s3-container:9000` |
| `--runner-s3-public-url` | 自动推导 | 可选的公开对象 HTTP base URL；私有锁定组件通过 API 代理 |
| `--runner-image` | `packaging-runner:local` | runner 镜像名 |
| `--rebuild-runner` | false | 是否强制重建 runner 镜像 |
| `--dagger-base-image-source` | `host` | Dagger 基础镜像来源 |
| `--dagger-base-image` | `alpine:latest` | Linux 打包基础镜像 |
| `--dagger-install-tools` | `skip` | 是否跳过基础工具安装 |
| `--linux-packager-fixture` | false | Linux 目标显式使用内置 Dagger fixture，生成可校验的 `.tar.gz` |
| `--linux-fixture-command` | `python3 /workspace/context/rendered/linux_package_packager.py` | Linux fixture 在 Dagger 容器中的命令 |
| `--verify-linux-fixture` | true | 使用 Linux fixture 时下载产物并校验 marker 和 build id |
| `--windows-packager-fixture` | true | Windows 目标默认使用内置 fixture packager，生成可校验的 `setup.exe` fixture |
| `--windows-packager-command` | 空 | 自定义 Windows 打包命令；设置后优先于内置 fixture |
| `--verify-windows-fixture` | true | 使用内置 fixture 时下载产物并校验 marker 和 build id |
| `--windows-signing-fixture` | true | Windows 目标默认使用内置 signing fixture，验证签名 hook 在 checksum/upload 前执行 |
| `--windows-signing-command` | 空 | 自定义 Windows 签名命令；设置后优先于内置 signing fixture |
| `--verify-windows-signing-fixture` | true | 使用内置 signing fixture 时下载产物并校验 signing marker 和 build id |
| `--keep-api` | false | 验收结束后是否保留临时 API |

## 11. 队列隔离

脚本默认会拒绝在已有 Linux `queued` 构建时运行，避免 runner 领错任务。

如果你确认队列里的任务可以被当前验收流程处理，可以显式允许：

```bash
python scripts/acceptance_cli.py run --allow-existing-queued
```

脚本还会自动取消上一次 `acceptance_cli.py` 遗留的 `pending_approval`、`queued` 或 `running` 构建。可关闭：

```bash
python scripts/acceptance_cli.py run --no-cancel-stale-acceptance
```

## 12. 验收完成后看什么

脚本成功后，重点看：

- `buildId`：本次验收构建 ID。
- Build 状态应为 `succeeded`，QA 后保持不变；`qaQualification.status` 为 `release_eligible`，eligibleChannels 包含验收通道。
- `artifactUri` 应为 `local-upload://...`。
- `downloadUrl` 应可下载。
- `/api/builds/{buildId}/release-check?channel=stable` 应在候选获 stable QA 资格后返回以下字段；不表示发布单已发布：

```json
{
  "previewReady": true,
  "releaseReady": true,
  "blockingCount": 0
}
```

如果使用 RustFS 作为 S3-compatible 测试实现：

```bash
python scripts/acceptance_cli.py run \
  --artifact-store s3 \
  --s3-container packaging-rustfs \
  --s3-endpoint 127.0.0.1:9000 \
  --s3-access-key rustfsadmin \
  --s3-secret-key rustfsadmin \
  --s3-bucket packaging-artifacts \
  --s3-force-path-style
```

此模式会启动临时 API 时设置 `ARTIFACT_STORE=s3` 和 `S3_*` 连接参数，runner 仍通过 API 上传最终安装包，API 会把最终制品写入 S3-compatible 存储。脚本会额外校验最终 `artifactUri` 必须以 `s3://` 开头，`downloadUrl` 仍通过 API 下载验证。旧 `--minio-*` 参数仍作为命令行 alias 保留一个迁移周期。

## 12. 清理命令

通常脚本会自动清理临时 API 容器。若中途强制退出，可以手工清理：

```bash
docker rm -f packaging-api-acceptance
```

Dagger engine 容器如果不再需要，也可以停止：

```bash
docker rm -f dagger-engine-v0.21.3
```

不要清理 `packaging-postgres`，除非你明确要删除本地数据库。

## 13. 常见问题

### runner 无法连接 API

症状：

```text
Unable to connect. Is the computer able to access the url?
```

处理：

- 优先使用默认 `--api-mode docker`。
- 如果使用 `--api-mode host`，确认 `--runner-api-url http://host.docker.internal:8080` 在 runner 容器内可访问。

### Docker 镜像缺失或拉取失败

脚本默认会尝试拉取缺失镜像。如果你的网络不能访问公网 registry，先手工准备镜像：

```bash
docker pull debian:stable-slim
docker pull alpine:latest
docker pull registry.dagger.io/engine:v0.21.3
```

也可以改用已存在的本地基础镜像：

```bash
python scripts/acceptance_cli.py run --dagger-base-image alpine:latest
```

### 有 queued 构建导致检查失败

症状：

```text
[FAIL] Runner queue isolation: 1 queued linux build(s) exist
```

处理：

- 在管理后台取消 queued 构建。
- 或确认安全后使用 `--allow-existing-queued`。

### PostgreSQL 容器名不是 packaging-postgres

指定你的容器名：

```bash
python scripts/acceptance_cli.py run --postgres-container <your-postgres-container>
```

如果 PostgreSQL 不在 Docker 网络内，需要确保 API 容器可以访问 `--database-url` 中的主机名。
