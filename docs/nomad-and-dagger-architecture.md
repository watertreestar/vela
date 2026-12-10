# Vela 中 Nomad 与 Dagger 架构专题

> **文档状态**：基于当前仓库实现核实（Conductor Go 控制面 + Nomad 调度 + Bun Runner + 可选 Dagger Linux 打包内核 + Windows `raw_exec`）。  
> **配套文档**：[整体架构概览](architecture.md) · [Nomad Runner 生命周期与运维](nomad-runner-lifecycle.md) · [Runner 认证 E2E 契约](runner-auth-e2e.md) · [lsapctl 运行时契约](lsapctl-runtime.md)

---

## 1. 一句话定位：Nomad 和 Dagger 各自管什么？

在 Vela 里，**Nomad 与 Dagger 不是二选一的替代关系，而是上下两层职责完全正交的组件**：

| 层级 | 组件 | 核心职责 | 不负责什么 |
|---|---|---|---|
| **控制面** | **Conductor（Go）** | 解析产品定义（Manifest）、锁定组件摘要（BuildLock）、签发单次构建执行能力凭证、写入 Nomad Task Variable、记录构建状态/发布单/审计与产物元数据 | 不在本机直接打包，不把明文凭据写入 BuildLock 或任务环境变量 |
| **调度与隔离层** | **HashiCorp Nomad** | 决定一次性 `batch` 任务落在哪台 Linux/Windows 宿主机（`meta.node_class`）、限制 CPU/内存/磁盘、通过 Workload Identity 把短生命周期凭证渲染到 `$NOMAD_SECRETS_DIR`、负责任务回收与生命周期对账 | 不理解 Vela 产品清单、不拉组件、不生成 `.tar.gz` 或 `-setup.exe` |
| **执行协议层** | **Bun Runner（`runner/package-runner.ts`）** | 领取指定构建、发心跳、通过 Conductor 代理下载锁定的组件并校验 SHA-256 / OCI digest、渲染配置/模板/发布文档、调用对应平台打包器、计算校验和并回传成品 | 不做权限审批，不直接持有长期 S3/GitLab 凭据 |
| **Linux 打包内核（可选）** | **Dagger（`runner/dagger/linux-package.ts`）** | 仅在 Linux 且 `USE_DAGGER_FOR_LINUX=true` 时生效：在干净的 Linux 基础镜像（支持在线镜像或离线 tar 镜像）中安装打包工具、执行 `lsapctl` 编译与 `.tar.gz` 打包，实现构建环境隔离与可复现 | 不做节点调度、不跑 Windows Inno Setup / SignTool |

---

## 2. 端到端架构拓扑与数据流

```mermaid
flowchart TB
  subgraph ControlPlane["控制面（Conductor + PostgreSQL + 对象存储）"]
    Studio["Vela Studio（React + Ant Design）"] --> API["Conductor API（Go）"]
    API --> PG[("PostgreSQL / JSONStore<br/>清单 · BuildLock · 发布单 · 审计")]
    API --> S3[("S3 / RustFS / Astrum<br/>组件输入 · 最终安装包 · 证据归档")]
  end

  subgraph Scheduler["调度编排层（HashiCorp Nomad）"]
    NomadServer["Nomad Server（ACL + Task Variable）"]
    LinuxNode["Linux Client 节点<br/>meta.node_class = linux-packager<br/>Driver: docker"]
    WinNode["Windows Client 节点<br/>meta.node_class = windows-packager<br/>Driver: raw_exec"]
    NomadServer --> LinuxNode
    NomadServer --> WinNode
  end

  subgraph LinuxExec["Linux 打包执行（Docker 容器内）"]
    LRunner["Bun Runner<br/>package-runner.ts"]
    DaggerPath["Dagger 路径<br/>USE_DAGGER_FOR_LINUX=true<br/>dagger run -- bun dagger/linux-package.ts"]
    DirectPath["直打路径（无嵌套容器）<br/>USE_DAGGER_FOR_LINUX=false<br/>LSAPCTL_BUILD_CMD + tar -czf"]
    LRunner -->|"开启 Dagger"| DaggerPath
    LRunner -->|"关闭 Dagger"| DirectPath
  end

  subgraph WinExec["Windows 打包执行（宿主机原生）"]
    WRunner["Bun Runner<br/>package-runner.ts"]
    Inno["Inno Setup（ISCC.exe）<br/>生成 *-setup.exe"]
    Sign["SignTool.exe（可选）<br/>按本次构建/发布勾选决定是否签名"]
    WRunner --> Inno --> Sign
  end

  API -->|"1. 写 nomad/jobs/{jobId}/builder/package<br/>2. 注册 batch Job"| NomadServer
  LinuxNode --> LRunner
  WinNode --> WRunner
  LRunner -->|"claim / heartbeat / 代理下载组件 / 上传产物 / complete"| API
  WRunner -->|"claim / heartbeat / 代理下载组件 / 上传产物 / complete"| API
```

---

## 3. 关键源码映射（以当前仓库为准）

| 环节 | 源码位置 | 关键行为 |
|---|---|---|
| Nomad Job 生成与约束 | [conductor/internal/nomad/scheduler.go](../conductor/internal/nomad/scheduler.go) | Linux 使用 `docker` driver + `${attr.kernel.name}=linux` + `${meta.node_class}=linux-packager`；Windows 使用 `raw_exec` driver + `${attr.kernel.name}=windows` + `${meta.node_class}=windows-packager`。资源配额、日志轮转、默认不自动重启（`RUNNER_RESTART_ATTEMPTS=0`）均在此定义。 |
| 凭据注入（零环境变量泄露） | `runnerAuthTemplates` & `runnerWorkloadIdentities`（[scheduler.go](../conductor/internal/nomad/scheduler.go)） | 每次派发在 `nomad/jobs/<jobID>/builder/package` 写入 `runner_bearer` 与短期 HMAC `execution_capability`，通过 Nomad Template 渲染到 `$NOMAD_SECRETS_DIR/vela-runner-auth`（Linux `0400`）与 `vela-runner-execution`，从不进入 `Task.Env` 或日志。 |
| 生命周期对账 | [conductor/internal/lifecycle/monitor.go](../conductor/internal/lifecycle/monitor.go) | 定时检查运行中/排队中构建：处理 Nomad Allocation 失败、过早完成未回调、Runner 心跳超时离线，并在离线时写入站内信通知。 |
| Runner 主流程 | [runner/package-runner.ts](../runner/package-runner.ts) | `main()` 校验 bearer/capability → `claim` → `resolveBuildSecrets` → `downloadComponents`（所有私仓/S3/手动上传输入均经 Conductor 构建级代理下载并验哈希）→ `renderConfigs` → `writeDaggerPlan` → 平台打包 → 计算 SHA-256 → 上传 `final` 与 `checksum` → `complete`。 |
| Linux Dagger 流水线 | [runner/dagger/linux-package.ts](../runner/dagger/linux-package.ts) | 导出 `renderWorkloadFiles`（生成 `docker-compose.yml`、`systemd/*.service`、`rendered/lsapctl-runtime.json`）供双路径复用；仅当以 CLI 运行 Dagger 流水线时才动态加载 `@dagger.io/dagger`，按 `baseImageSource`（`registry` / `host` / 离线 `baseImageTar`）拉起干净容器执行打包并导出 `.tar.gz`。 |

---

## 4. Linux 两条打包路径对比：`USE_DAGGER_FOR_LINUX`

Vela 在 Linux Runner 中同时支持 **Dagger 路径** 与 **非 Dagger 直打路径**（见 `runner/package-runner.ts` 中 `USE_DAGGER_FOR_LINUX !== "false"` 判断）：

| 维度 | `USE_DAGGER_FOR_LINUX=true`（Dagger 路径） | `USE_DAGGER_FOR_LINUX=false`（直打路径，当前 `ubuntu-a` 协作环境） |
|---|---|---|
| **打包环境隔离** | 在干净的基础镜像（默认 `alpine:3.20` 或指定离线 tar 镜像）中执行，独立于 Runner 容器自身 OS 依赖 | 直接在 Runner 容器（如 `vela-linux-runner:collab`）中运行 `LSAPCTL_BUILD_CMD` 与 `tar -czf` |
| **容器/宿主机依赖** | 需要挂载 `/var/run/docker.sock`（`DAGGER_DOCKER_SOCKET`）或配置远程 `DAGGER_RUNNER_HOST`，且需要下载/缓存 Dagger Engine 镜像与基础镜像 | **无需嵌套 Docker / Dagger Engine**，离线可用、零外部镜像拉取 |
| **资源与速度** | 冷启动开销高（需起 Dagger Engine + 拉取工具层），需要较大内存与磁盘缓存（`/root/.cache/dagger`） | 512 MiB 内存即可在数秒内稳定完成，极适合单机受控协作环境 |
| **产物结构一致性** | 产出相同的 `rendered/lsapctl-runtime.json`、`docker-compose.yml`、`systemd/*.service`、`lsapctl` 与 `components/*` | 与 Dagger 路径复用同一份 `renderWorkloadFiles`，产物目录结构完全一致 |
| **适用场景** | 多产品需要不同 Linux 基础镜像、多架构（amd64/arm64）或严格工具链容器化复现 | 单一受控 Linux 节点、内网离线环境、低内存宿主或快速交付 |

---

## 5. 为什么 Windows 不走 Dagger？

1. **工具链强依赖 Windows 原生环境**：Windows 安装包编译（Inno Setup `ISCC.exe`）与代码签名（`SignTool.exe`、证书存储/硬件令牌/时间戳服务）依赖 Windows 用户态 API，无法放进 Linux 容器化的 Dagger Engine。
2. **Nomad `raw_exec` 已完成调度与凭证隔离**：Conductor 通过 `meta.node_class=windows-packager` 将 Windows 任务精准路由到 Windows 宿主机；Nomad 分配独立工作目录与 Allocation Secrets ACL；Runner 在受控目录完成 `setup.controlled.iss` 渲染、`ISCC.exe` 编译、可选 `SignTool` 签名与 PE 校验后自动回传产物。

---

## 6. 两种典型部署拓扑与 Milestone A 演进方向

### 6.1 当前已落地拓扑（MVP / `ubuntu-a` 协作环境）
- 单节点 Nomad（`127.0.0.1:4646`，开启 ACL，`meta.node_class=linux-packager`），Docker Driver 禁止特权容器（`allow_privileged = false`）。
- 预构建离线镜像 `vela-linux-runner:collab`（内置 Bun、Runner 脚本与预编译 `lsapctl`），环境变量 `USE_DAGGER_FOR_LINUX=false`。
- 优点：结构最简单、故障面最小、低配机器也能 100% 离线稳定出包。

### 6.2 下一阶段演进（Milestone A：远程共享 Dagger Engine）
当团队需要多基础镜像矩阵或跨架构打包时，无需改动 Conductor 调度协议，只需按以下方式平滑切换：
1. 在独立高配 Linux 主机部署持久化的 **远程 Dagger Engine**（通过内网 TLS/Unix-SSH 暴露 `DAGGER_RUNNER_HOST`），并预加载内网基础镜像 tar 或私有镜像仓库镜像。
2. Nomad 的 Linux Runner 容器不再需要挂载宿主机 `/var/run/docker.sock`（彻底消除 Docker socket 提权面），仅通过 `DAGGER_RUNNER_HOST` 连接远程 Dagger Engine。
3. 将 Runner 环境变量切换为 `USE_DAGGER_FOR_LINUX=true`，即可复用现有 `runner/dagger/linux-package.ts` 与共享层缓存，而 Conductor、Nomad ACL、BuildLock 与发布门禁均保持零侵入。

---

## 7. 运维排查速查表

| 现象 | 优先检查层 | 定位要点 |
|---|---|---|
| 构建一直停在 `queued`，无 Runner 日志 | **Nomad** | 检查 `nomad job allocs <jobId>`：常见原因是节点 `meta.node_class` 不匹配、内存/CPU/磁盘配额超出节点可用资源、或 Nomad ACL 拒绝写入 `nomad/jobs/*` Variable。 |
| Allocation 启动秒退 `Exit Code: 1` | **Nomad + Runner** | 查看 `nomad alloc logs -stderr <allocId>`：检查镜像是否存在、`PACKAGING_API_URL` 在容器内是否可达（不能是容器自己的 `127.0.0.1`）、`$NOMAD_SECRETS_DIR` 模板是否渲染成功。 |
| Runner 已 `claim` 但在下载组件报 403/502 | **Conductor** | 检查 `conductor.log`：确认组件是否在 `BuildLock` 中精确锁定、S3/GitLab/OCI 凭据 SecretRef 状态是否健康、手动上传是否已过期。 |
| Dagger 模式报 `cannot connect to dagger` | **Dagger** | 检查 `USE_DAGGER_FOR_LINUX`、`DAGGER_DOCKER_SOCKET` 挂载或 `DAGGER_RUNNER_HOST` 连通性；若无嵌套容器需求，直接设为 `USE_DAGGER_FOR_LINUX=false` 走直打路径。 |
