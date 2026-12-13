# Vela 生产部署、备份与回滚运维手册

本手册面向 Vela 生产环境的首次部署、TLS 反向代理接入、安全基线配置、PostgreSQL 定时备份/恢复演练以及版本升级与回滚。

相关文件：
- 生产编排：[infra/deploy/docker-compose.prod.yml](../infra/deploy/docker-compose.prod.yml)
- 环境变量模板：[infra/deploy/.env.production.example](../infra/deploy/.env.production.example)
- 定时备份单元：[infra/deploy/vela-pg-backup.service](../infra/deploy/vela-pg-backup.service) / [infra/deploy/vela-pg-backup.timer](../infra/deploy/vela-pg-backup.timer)
- 备份脚本：[scripts/pg_backup_cli.py](../scripts/pg_backup_cli.py)
- 告警与监控：[infra/prometheus/vela-rules.yml](../infra/prometheus/vela-rules.yml) / [infra/grafana/vela-overview-dashboard.json](../infra/grafana/vela-overview-dashboard.json)

---

## 1. 上线前检查清单

- [ ] 宿主已安装 Docker Engine 24+ 与 Docker Compose v2，以及 `pg_dump` / `pg_restore`（供定时备份脚本使用）与 Python 3.10+。
- [ ] 已从 `infra/deploy/.env.production.example` 复制生成私有环境文件（例如 `/etc/vela/prod.env`），权限设为 `0600`，且**不纳入 Git 跟踪**。
- [ ] 已使用 `openssl rand -hex 32` 为以下必填项生成独立高强度随机值：
  - `POSTGRES_PASSWORD`（建议纯 hex/URL 安全字符）
  - `AUTH_SESSION_HMAC_KEY`
  - `AUTH_RUNNER_TOKEN`
  - `RUNNER_EXECUTION_HMAC_KEY`
  - `AUDIT_ARCHIVE_HMAC_KEY`
- [ ] 已确认 `DRY_RUN=false`、`AUTH_ENABLED=true`、`AUTH_SESSION_STORE_ENABLED=true`、`RUNNER_AUTH_REQUIRED=true`。
- [ ] `postgres` 仅挂接 Compose 内网 `vela-internal`，**不向宿主机公网网卡暴露 `5432` 端口**。
- [ ] `studio` 默认仅监听 `127.0.0.1:8080`，由前置 Nginx / Caddy 终结 TLS。
- [ ] 已完成静态与规则校验：
  ```bash
  python3 scripts/observability_rules_cli.py check
  python3 scripts/git_hooks_cli.py check
  ```

---

## 2. Docker Compose 生产部署

### 2.1 准备环境文件

```bash
sudo install -d -m 0750 /etc/vela /var/backups/vela/postgres
sudo cp infra/deploy/.env.production.example /etc/vela/prod.env
sudo chmod 0600 /etc/vela/prod.env
# 编辑 /etc/vela/prod.env，替换全部 CHANGE_ME 占位值
```

### 2.2 校验配置并启动服务

```bash
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env config --quiet
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env up -d --build
```

> 若使用预先推送到私有镜像仓库的镜像，可在 `/etc/vela/prod.env` 指定 `VELA_CONDUCTOR_IMAGE` 与 `VELA_STUDIO_IMAGE`，并执行 `docker compose ... pull && docker compose ... up -d --no-build`。

### 2.3 上线健康验证

```bash
# 1. 容器健康状态
docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env ps

# 2. 同源页面与 API 健康检查
curl -fsS -I http://127.0.0.1:8080/
curl -fsS http://127.0.0.1:8080/api/health

# 3. 核验安全响应头与同源 CORS 收口（未配置 CORS_ALLOWED_ORIGINS 时不应返回 Access-Control-Allow-Origin）
curl -fsS -D - -o /dev/null -H "Origin: https://untrusted.example.com" http://127.0.0.1:8080/api/health
```

首次使用 `AUTH_BOOTSTRAP_ADMIN_USERNAME` / `AUTH_BOOTSTRAP_ADMIN_PASSWORD` 登录后，请立即在控制台修改密码或移除环境文件中的 bootstrap 口令并重建 `conductor`。

---

## 3. TLS 反向代理配置示例

### 3.1 Nginx 示例

```nginx
server {
    listen 443 ssl http2;
    server_name vela.example.com;

    ssl_certificate     /etc/letsencrypt/live/vela.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/vela.example.com/privkey.pem;
    ssl_protocols       TLSv1.2 TLSv1.3;

    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;

    client_max_body_size 2g;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header Connection "";
        # 保障构建实时日志流（SSE）与大产物上传不缓冲阻塞
        proxy_buffering off;
        proxy_request_buffering off;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

### 3.2 Caddy 示例

```caddyfile
vela.example.com {
    header Strict-Transport-Security "max-age=31536000; includeSubDomains"
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}
```

---

## 4. 安全与保留配置说明

| 环境变量 | 生产推荐值 | 说明 |
| --- | --- | --- |
| `CORS_ALLOWED_ORIGINS` | 留空（同源） | `DRY_RUN=false` 且留空时默认仅允许同源，不回显 `Access-Control-Allow-Origin`；仅在确有独立前端域名时填入精确白名单（逗号分隔 `scheme://host[:port]`）。 |
| `MAX_JSON_BODY_BYTES` | `4194304`（4 MiB） | 对普通 `POST`/`PUT`/`PATCH` JSON 请求强制体积上限（超限返回 `413`），大产物上传路径继续由 `UPLOAD_MAX_BYTES` 独立控制。 |
| `NOTIFICATION_ALLOW_PRIVATE_NETWORKS` | `false` | 默认拦截回环、RFC1918 私网、链路本地、云元数据（`169.254.169.254`）与 3xx 重定向，防止 Webhook SSRF 与 DNS 重绑定。 |
| `NOTIFICATION_ALLOWED_HOSTS` | 按需填写 | 仅放行经审批的内网通知接收主机（逗号分隔 `host` 或 `host:port`），例如 `alertmanager.internal:9093`。 |
| `UPLOAD_PRUNE_ENABLED` | `true` | 按保留策略定期清理已过期上传产物，防止对象存储或本地磁盘无限增长（配合 `UPLOAD_PRUNE_INTERVAL_SECONDS` / `UPLOAD_PRUNE_BATCH_LIMIT`）。 |
| `AUTH_SESSION_PRUNE_ENABLED` | `true` | 定期清理已过期或撤销并超过宽限期（`AUTH_SESSION_PRUNE_GRACE_HOURS`）的会话记录，控制 `auth_sessions` 表体积。 |

同时，Conductor 与 Studio Nginx 均统一输出安全响应头：`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: strict-origin-when-cross-origin`。

---

## 5. PostgreSQL 备份、校验、轮转与恢复演练

### 5.1 手动执行备份、校验与轮转

```bash
export DATABASE_URL="postgres://vela:<PASSWORD>@<PG_HOST>:5432/vela?sslmode=disable"

# 1. 创建 custom 格式逻辑备份（同时生成 .dump.sha256 与 .meta.json）
python3 scripts/pg_backup_cli.py backup \
  --database-url env:DATABASE_URL \
  --output-dir /var/backups/vela/postgres \
  --label manual \
  --json

# 2. 校验 SHA-256、元数据与 pg_restore --list TOC
python3 scripts/pg_backup_cli.py verify \
  --backup-file /var/backups/vela/postgres/vela-pg-vela-<STAMP>-manual.dump

# 3. 演练轮转清理（--dry-run 仅预览不删除；始终至少保留最新 --retain-count 份）
python3 scripts/pg_backup_cli.py prune \
  --backup-dir /var/backups/vela/postgres \
  --retain-days 30 \
  --retain-count 7 \
  --dry-run

# 4. 执行轮转清理
python3 scripts/pg_backup_cli.py prune \
  --backup-dir /var/backups/vela/postgres \
  --retain-days 30 \
  --retain-count 7
```

> `prune` 仅管理 `vela-pg-*.dump` 及其配套 `.dump.sha256`、`.meta.json`，不会触碰目录内其他文件；即使全部备份均超过 `--retain-days`，也强制保留最新 `--retain-count`（最小 `1`）份。

### 5.2 启用 systemd 每日定时备份

```bash
# 1. 准备仅含 DATABASE_URL 的受保护凭据文件
sudo install -m 0600 /dev/null /etc/vela/pg-backup.env
# 写入: DATABASE_URL=postgres://vela:<PASSWORD>@127.0.0.1:5432/vela?sslmode=disable
sudo chown vela:vela /etc/vela/pg-backup.env

# 2. 安装并启用单元
sudo cp infra/deploy/vela-pg-backup.service /etc/systemd/system/
sudo cp infra/deploy/vela-pg-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now vela-pg-backup.timer

# 3. 立即触发一次验证并查看日志
sudo systemctl start vela-pg-backup.service
sudo journalctl -u vela-pg-backup.service -n 50 --no-pager
systemctl list-timers vela-pg-backup.timer
```

> 若 PostgreSQL 仅运行在 Docker Compose 内网，可通过 `docker exec` 在容器内执行 `pg_dump`，或在运维专用内网接口为备份账号开放最小权限连接。

### 5.3 隔离恢复演练（建议每月执行一次）

**严禁直接向生产库演练恢复**。请创建独立演练库（例如 `vela_restore_drill`）：

```bash
# 1. 创建空演练库后执行校验并恢复（必须显式传 --yes）
python3 scripts/pg_backup_cli.py restore \
  --backup-file /var/backups/vela/postgres/vela-pg-vela-<STAMP>-daily.dump \
  --database-url "postgres://vela:<PASSWORD>@<PG_HOST>:5432/vela_restore_drill?sslmode=disable" \
  --clean \
  --yes

# 2. 抽样核对关键业务表行数
psql "postgres://vela:<PASSWORD>@<PG_HOST>:5432/vela_restore_drill" -c \
  "SELECT 'products' AS tbl, count(*) FROM products UNION ALL SELECT 'builds', count(*) FROM builds UNION ALL SELECT 'product_releases', count(*) FROM product_releases UNION ALL SELECT 'audit_events', count(*) FROM audit_events;"
```

演练完成后删除 `vela_restore_drill` 并记录演练耗时（RTO）与备份点时间戳（RPO）。

---

## 6. 监控与告警接入

1. **Prometheus**：抓取 `conductor:8080/metrics`（`job="vela"`），加载 [infra/prometheus/vela-rules.yml](../infra/prometheus/vela-rules.yml)。
2. **Alertmanager**：参考 [infra/prometheus/alertmanager-vela.yml](../infra/prometheus/alertmanager-vela.yml) 配置按 `category` 路由。
3. **Grafana**：导入两份看板：
   - 平台总览：[infra/grafana/vela-overview-dashboard.json](../infra/grafana/vela-overview-dashboard.json)
   - GitLab Provider 专项：[infra/grafana/vela-gitlab-provider-dashboard.json](../infra/grafana/vela-gitlab-provider-dashboard.json)

---

## 7. 升级与回滚

### 7.1 标准升级步骤

1. **升级前强制备份与记录基线**：
   ```bash
   # 记录当前运行镜像 ID / Tag 与 Git 提交
   docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env images
   # 执行升级前备份并校验
   python3 scripts/pg_backup_cli.py backup --database-url env:DATABASE_URL --output-dir /var/backups/vela/postgres --label pre-upgrade
   ```
2. **更新代码或镜像 Tag**：拉取新版本代码，或在 `/etc/vela/prod.env` 更新 `VELA_CONDUCTOR_IMAGE` 与 `VELA_STUDIO_IMAGE` 为新版本不可变 Tag。
3. **滚动重建 `conductor` 与 `studio`**（保留 `postgres` 与数据卷）：
   ```bash
   docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env up -d --build conductor studio
   ```
4. **升级后验收**：
   - 检查 `curl -fsS http://127.0.0.1:8080/api/health` 返回 `200 OK`；
   - 检查容器日志无启动/迁移报错；
   - 在 Studio 核对产品列表、历史构建、Runner 状态与审计事件正常可读。

### 7.2 失败回滚步骤

1. **应用层回滚**（无破坏性数据库变更时）：
   - 将 `/etc/vela/prod.env` 中的 `VELA_CONDUCTOR_IMAGE` / `VELA_STUDIO_IMAGE` 恢复为升级前记录的旧 Tag（或切回旧 Git 提交）；
   - 执行重建：
     ```bash
     docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env up -d --no-build conductor studio
     ```
2. **数据库回滚**（仅当升级引入不可逆数据变更时）：
   - 先停止写入服务：`docker compose -f infra/deploy/docker-compose.prod.yml --env-file /etc/vela/prod.env stop studio conductor`；
   - 使用升级前 `pre-upgrade` 备份执行 `pg_backup_cli.py restore --clean --yes`；
   - 重新启动旧版本 `conductor` 与 `studio`，复核 `/api/health` 与核心数据完整性。
