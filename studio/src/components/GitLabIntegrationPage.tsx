import { useEffect, useMemo, useRef, useState } from "react";
import { Alert, Badge, Button, Drawer, Empty, Form, Input, Popconfirm, Select, Space, Table, Tag, Typography, message } from "antd";
import { PlusOutlined, ReloadOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import {
  deleteGitLabProjectWebhook,
  ensureGitLabProjectWebhook,
  getGitLabProjectWebhookStatus,
  getSourceProviderReadiness,
  listGitLabIntegrationEvents,
  listSourceProviderProjects,
  listSourceProviders,
  triggerGitLabPipeline,
} from "../lib/api";
import type {
  BuildRecord,
  GitLabIntegrationEvent,
  GitLabProject,
  GitLabProjectWebhookStatus,
  GitLabProviderReadiness,
  SourceProvider,
} from "../types/vela";
import { InlineNotice } from "./InlineNotice";
import "./gitlab-integration-page.css";
import { GitLabProviderSettingsPanel } from "./GitLabProviderSettingsPanel";

const { Text } = Typography;

export interface GitLabIntegrationPageProps<TBuild extends { id: string } = BuildRecord> {
  builds?: TBuild[];
  onOpenBuild?: (build: TBuild | undefined, buildId: string) => void;
  canTrigger?: boolean;
  canManage?: boolean;
}

const eventState: Record<string, [string, string]> = {
  candidate_registered: ["候选已登记", "blue"],
  preview_pending_approval: ["Preview 待审批", "gold"],
  ignored: ["已忽略", "default"],
  rejected: ["规则拒绝", "error"],
  failed: ["处理失败", "error"],
};

function stateTag(value?: string) {
  const [label, color] = (value ? eventState[value] : undefined) || [value || "未知", "default"];
  return <Tag color={color}>{label}</Tag>;
}

function shortSHA(value?: string): string {
  return value ? String(value).slice(0, 10) : "—";
}

function when(value?: string): string {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
}

function parseVariables(value: string): Record<string, string> {
  const parsed: unknown = JSON.parse(value || "{}");
  if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") {
    throw new Error("Pipeline 变量必须是 JSON 对象");
  }
  const entries = Object.entries(parsed as Record<string, unknown>);
  if (entries.length > 50 || entries.some(([key, item]) => !key.trim() || typeof item !== "string")) {
    throw new Error("Pipeline 变量最多 50 项，且键和值都必须是字符串");
  }
  return parsed as Record<string, string>;
}

function getErrorCode(error: unknown): string | undefined {
  if (error && typeof error === "object" && "code" in error && typeof error.code === "string") {
    return error.code;
  }
  return undefined;
}

function errorMessage(error: unknown): string {
  const code = getErrorCode(error);
  if (code === "GITLAB_CIRCUIT_OPEN") return "GitLab Provider 因连续瞬态失败已熔断，请等待探测恢复后重试。";
  if (code === "GITLAB_API_FAILED") return "无法读取 GitLab 项目。检查 Provider 地址、凭据和网络后重试。";
  if (code === "GITLAB_PIPELINE_TRIGGER_FORBIDDEN") return "当前项目或 ref 未命中允许触发的 automation rule。";
  if (code === "GITLAB_WEBHOOK_MANAGEMENT_NOT_CONFIGURED") {
    return "请先在 Provider 接入中配置 Vela Webhook URL、回调校验密钥引用和 Webhook 管理凭据引用。";
  }
  if (code === "GITLAB_WEBHOOK_MANAGEMENT_FAILED") {
    return "GitLab 拒绝 Webhook 管理请求。检查管理 Token 的 api scope 和目标项目 Maintainer 权限。";
  }
  if (error instanceof Error && error.message) return error.message;
  if (error && typeof error === "object" && "message" in error && typeof error.message === "string" && error.message) {
    return error.message;
  }
  return String(error);
}

export function GitLabIntegrationPage<TBuild extends { id: string } = BuildRecord>({
  builds = [],
  onOpenBuild,
  canTrigger = true,
  canManage = false,
}: GitLabIntegrationPageProps<TBuild>) {
  const [notice, holder] = message.useMessage();
  const [events, setEvents] = useState<GitLabIntegrationEvent[]>([]);
  const [providers, setProviders] = useState<SourceProvider[]>([]);
  const [projects, setProjects] = useState<GitLabProject[]>([]);
  const [readiness, setReadiness] = useState<GitLabProviderReadiness | null>(null);
  const [providerId, setProviderId] = useState<string>("");
  const [project, setProject] = useState<string>("");
  const [projectSearch, setProjectSearch] = useState<string>("");
  const [ref, setRef] = useState<string>("main");
  const [variables, setVariables] = useState<string>("{}");
  const [loading, setLoading] = useState<boolean>(true);
  const [projectsLoading, setProjectsLoading] = useState<boolean>(false);
  const [triggering, setTriggering] = useState<boolean>(false);
  const [webhookStatus, setWebhookStatus] = useState<GitLabProjectWebhookStatus | null>(null);
  const [webhookLoading, setWebhookLoading] = useState<boolean>(false);
  const [webhookMutating, setWebhookMutating] = useState<boolean>(false);
  const [webhookRefresh, setWebhookRefresh] = useState<number>(0);
  const [activeDrawer, setActiveDrawer] = useState<"provider" | "webhook" | "trigger" | null>(null);
  const webhookRequest = useRef<number>(0);
  const [error, setError] = useState<unknown>("");

  const buildById = useMemo(() => new Map<string, TBuild>(builds.map((item) => [item.id, item])), [builds]);

  async function load(): Promise<void> {
    setLoading(true);
    setError("");
    try {
      const [nextEvents, nextProviders] = await Promise.all([
        listGitLabIntegrationEvents({ limit: 100 }),
        listSourceProviders(),
      ]);
      setEvents(Array.isArray(nextEvents) ? nextEvents : []);
      const enabledProviders = (nextProviders || []).filter((item) => item.kind === "gitlab" && item.enabled !== false);
      setProviders(enabledProviders);
      setProviderId((current) =>
        enabledProviders.some((item) => item.id === current) ? current : enabledProviders[0]?.id || "",
      );
    } catch (cause) {
      setError(cause);
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, []);

  useEffect(() => {
    if (!providerId) {
      setReadiness(null);
      return;
    }
    let active = true;
    getSourceProviderReadiness(providerId)
      .then((result) => {
        if (active) setReadiness(result);
      })
      .catch((cause: unknown) => {
        if (active) setError(cause);
      });
    return () => {
      active = false;
    };
  }, [providerId]);

  useEffect(() => {
    if (!providerId) {
      setProjects([]);
      setProjectsLoading(false);
      return;
    }
    let active = true;
    setProjectsLoading(true);
    const timer = window.setTimeout(() => {
      listSourceProviderProjects(providerId, { search: projectSearch.trim(), page: 1, perPage: 100 })
        .then((result) => {
          if (active) setProjects(result?.items || []);
        })
        .catch((cause: unknown) => {
          if (active) setError(cause);
        })
        .finally(() => {
          if (active) setProjectsLoading(false);
        });
    }, 180);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [providerId, projectSearch]);

  async function loadWebhookStatus(): Promise<void> {
    const requestId = ++webhookRequest.current;
    if (!canManage || !providerId || !project) {
      setWebhookStatus(null);
      return;
    }
    setWebhookLoading(true);
    try {
      const result = await getGitLabProjectWebhookStatus(providerId, project);
      if (webhookRequest.current === requestId) setWebhookStatus(result);
    } catch (cause) {
      if (webhookRequest.current !== requestId) return;
      if (getErrorCode(cause) === "GITLAB_WEBHOOK_MANAGEMENT_NOT_CONFIGURED") setWebhookStatus({ unconfigured: true });
      else setError(cause);
    } finally {
      if (webhookRequest.current === requestId) setWebhookLoading(false);
    }
  }

  useEffect(() => {
    void loadWebhookStatus();
  }, [canManage, providerId, project, webhookRefresh]);

  async function ensureWebhook(): Promise<void> {
    if (!providerId || !project) return;
    setWebhookMutating(true);
    setError("");
    try {
      const result = await ensureGitLabProjectWebhook(providerId, project);
      notice.success(result.created ? "项目 Webhook 已由 Vela 创建" : "项目 Webhook 已校准并轮换 secret");
      await loadWebhookStatus();
    } catch (cause) {
      setError(cause);
    } finally {
      setWebhookMutating(false);
    }
  }

  async function removeWebhook(hookId: number): Promise<void> {
    setWebhookMutating(true);
    setError("");
    try {
      await deleteGitLabProjectWebhook(providerId, project, hookId);
      notice.success("Vela 托管的项目 Webhook 已删除");
      await loadWebhookStatus();
    } catch (cause) {
      setError(cause);
    } finally {
      setWebhookMutating(false);
    }
  }

  async function trigger(): Promise<void> {
    if (!providerId || !project.trim() || !ref.trim()) {
      setError("请选择 Provider 和项目，并填写 ref");
      return;
    }
    setTriggering(true);
    setError("");
    try {
      const pipeline = await triggerGitLabPipeline(providerId, {
        project: project.trim(),
        ref: ref.trim(),
        variables: parseVariables(variables),
      });
      notice.success(`Pipeline ${pipeline.id || ""} 已创建，等待 GitLab 回调`.trim());
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setTriggering(false);
    }
  }

  const columns: ColumnsType<GitLabIntegrationEvent> = [
    {
      title: "项目 / ref",
      key: "source",
      render: (_, item) => (
        <Space direction="vertical" size={0}>
          <Text strong>{item.projectPath || item.projectId}</Text>
          <Text type="secondary">{item.ref || "—"}</Text>
        </Space>
      ),
    },
    {
      title: "Pipeline",
      key: "pipeline",
      responsive: ["sm"],
      render: (_, item) => (
        <Space direction="vertical" size={0}>
          {item.pipelineUrl ? (
            <a href={item.pipelineUrl} target="_blank" rel="noreferrer">#{item.pipelineId}</a>
          ) : (
            <Text>#{item.pipelineId || "—"}</Text>
          )}
          <Text type="secondary">{shortSHA(item.commitSha)}</Text>
        </Space>
      ),
    },
    { title: "Vela 状态", dataIndex: "state", render: stateTag },
    {
      title: "关联构建",
      dataIndex: "buildId",
      render: (buildId?: string) =>
        buildId ? (
          <Button
            type="link"
            className="vela-gitlab-build-link"
            onClick={() => onOpenBuild?.(buildById.get(buildId), buildId)}
          >
            {buildId}
          </Button>
        ) : (
          <Text type="secondary">尚未创建</Text>
        ),
    },
    { title: "接收时间", dataIndex: "receivedAt", responsive: ["lg"], render: when },
  ];

  return (
    <div className="vela-gitlab-page">
      {holder}
      <div className="vela-panel-bar">
        <Space wrap size={10}>
          {readiness && (
            <>
              <Badge
                status={readiness.status === "ready" ? "success" : readiness.status === "degraded" ? "warning" : "error"}
                text={
                  readiness.status === "ready"
                    ? "GitLab Provider 在线"
                    : readiness.status === "degraded"
                      ? "GitLab Provider 可用但需要迁移"
                      : "GitLab Provider 未就绪"
                }
              />
              <Tag>{readiness.authMode || "未知认证"}</Tag>
              {readiness.circuitState && (
                <Tag color={readiness.circuitState === "closed" ? "success" : readiness.circuitState === "half_open" ? "warning" : "error"}>
                  {readiness.circuitState === "closed"
                    ? "熔断器正常"
                    : readiness.circuitState === "half_open"
                      ? "熔断探测中"
                      : "熔断器已打开"}
                </Tag>
              )}
              {typeof readiness.requestsTotal === "number" && readiness.requestsTotal >= 0 && (
                <Text type="secondary">
                  请求 {readiness.requestsTotal || 0} · 重试 {readiness.retriesTotal || 0} · 缓存命中 {readiness.catalogCacheHits || 0}
                </Text>
              )}
            </>
          )}
        </Space>
        <Space wrap size="small">
          {canManage && (
            <Button onClick={() => setActiveDrawer("provider")}>Provider 接入</Button>
          )}
          {canManage && (
            <Button onClick={() => setActiveDrawer("webhook")}>项目 Webhook</Button>
          )}
          <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={load} loading={loading}>刷新</Button>
          <Button
            type="primary"
            icon={<PlusOutlined aria-hidden="true" />}
            disabled={!canTrigger}
            onClick={() => setActiveDrawer("trigger")}
          >
            {canTrigger ? "发起组件流水线" : "当前角色不可创建 Pipeline"}
          </Button>
        </Space>
      </div>
      {Boolean(error) && (
        <InlineNotice
          title="GitLab 联动请求失败"
          detail={errorMessage(error)}
          onClose={() => setError("")}
        />
      )}
      <div className="vela-table-surface">
        <Table<GitLabIntegrationEvent>
          size="small"
          rowKey="id"
          loading={loading}
          dataSource={events}
          columns={columns}
          pagination={{ pageSize: 10, showSizeChanger: false, showTotal: (total) => `共 ${total} 次回调` }}
          locale={{
            emptyText: (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description="还没有 Pipeline 回调；点击「项目 Webhook」或「发起组件流水线」开始联动"
              />
            ),
          }}
          expandable={{
            expandedRowRender: (item) => (
              <div className="vela-gitlab-event-detail">
                <div>
                  <Text type="secondary">Pipeline 状态</Text>
                  <strong>{item.pipelineStatus || "—"}</strong>
                </div>
                <div>
                  <Text type="secondary">产品 / 兼容矩阵</Text>
                  <strong>{item.productId || "—"} / {item.compatibilityId || "—"}</strong>
                </div>
                <div>
                  <Text type="secondary">Delivery ID</Text>
                  <code>{item.deliveryId}</code>
                </div>
                {item.failureReason && (
                  <Alert type="warning" showIcon message="处理说明" description={item.failureReason} />
                )}
              </div>
            ),
          }}
        />
      </div>
      <Drawer
        title="Provider 接入"
        open={activeDrawer === "provider"}
        onClose={() => setActiveDrawer(null)}
        width={640}
        destroyOnHidden
      >
        <GitLabProviderSettingsPanel
          canManage={canManage}
          onApplied={() => {
            setWebhookRefresh((value) => value + 1);
            void load();
          }}
        />
      </Drawer>
      <Drawer
        title="项目 Webhook"
        open={activeDrawer === "webhook"}
        onClose={() => setActiveDrawer(null)}
        width={580}
        destroyOnHidden
      >
        <section className="vela-gitlab-webhook">
          <Text type="secondary">选择项目后由 Vela 调用 GitLab API 创建或校准，只启用 Pipeline events，并强制 SSL 校验。</Text>
          <div className="vela-gitlab-webhook-controls">
            <Select<string>
              aria-label="Webhook Provider"
              value={providerId || undefined}
              placeholder="选择 Provider"
              onChange={(value) => {
                setProviderId(value);
                setProject("");
                setProjectSearch("");
              }}
              options={providers.map((item) => ({ value: item.id, label: item.name || item.id }))}
            />
            <Select<string>
              showSearch
              filterOption={false}
              onSearch={setProjectSearch}
              aria-label="Webhook 项目"
              loading={projectsLoading}
              value={project || undefined}
              placeholder={providerId ? "搜索并选择项目" : "先选择 Provider"}
              onChange={setProject}
              options={projects.map((item) => ({ value: String(item.id), label: item.pathWithNamespace || item.name }))}
            />
            <Button
              type="primary"
              loading={webhookMutating}
              disabled={!providerId || !project || webhookStatus?.unconfigured}
              onClick={ensureWebhook}
            >
              {webhookStatus?.configured ? "校准并轮换密钥" : "由 Vela 创建 Webhook"}
            </Button>
          </div>
          {!project && <Text type="secondary">请选择一个项目查看托管状态。</Text>}
          {project && webhookLoading && <Text type="secondary">正在读取 GitLab Project Hook 状态…</Text>}
          {project && !webhookLoading && webhookStatus?.unconfigured && (
            <Alert
              type="warning"
              showIcon
              message="Webhook 自动托管尚未配置"
              description="先在「Provider 接入」中填写 Vela Webhook URL，并选择回调校验和 Hook 管理凭据引用。"
            />
          )}
          {project && !webhookLoading && webhookStatus && !webhookStatus.unconfigured && (
            <div className="vela-gitlab-webhook-status">
              <div>
                <Tag color={webhookStatus.configured ? "success" : "default"}>
                  {webhookStatus.configured ? "已托管" : "未创建"}
                </Tag>
                <Text strong>{webhookStatus.project?.pathWithNamespace || project}</Text>
              </div>
              <Text code copyable>{webhookStatus.callbackUrl}</Text>
              {(webhookStatus.duplicateCount ?? 0) > 0 && (
                <Alert
                  type="warning"
                  showIcon
                  message={`检测到 ${webhookStatus.duplicateCount} 个重复 Webhook，请逐个清理`}
                />
              )}
              {(webhookStatus.items || []).map((hook) => (
                <div className="vela-gitlab-webhook-item" key={hook.id}>
                  <Space wrap>
                    <Tag>#{hook.id}</Tag>
                    <Tag color={hook.pipelineEvents ? "success" : "error"}>
                      {hook.pipelineEvents ? "Pipeline 已启用" : "Pipeline 未启用"}
                    </Tag>
                    <Tag color={hook.enableSslVerification ? "success" : "error"}>
                      {hook.enableSslVerification ? "SSL 校验" : "SSL 未校验"}
                    </Tag>
                    {hook.alertStatus && (
                      <Tag color={hook.alertStatus === "executable" ? "success" : "warning"}>{hook.alertStatus}</Tag>
                    )}
                  </Space>
                  <Popconfirm
                    title="删除此项目 Webhook？"
                    description="只会删除 URL 与当前 Vela 回调完全匹配的 Hook。"
                    okText="删除"
                    cancelText="取消"
                    onConfirm={() => removeWebhook(hook.id)}
                  >
                    <Button danger loading={webhookMutating}>删除</Button>
                  </Popconfirm>
                </div>
              ))}
            </div>
          )}
        </section>
      </Drawer>
      <Drawer
        title="发起组件流水线"
        open={activeDrawer === "trigger"}
        onClose={() => setActiveDrawer(null)}
        width={540}
        destroyOnHidden
      >
        <section className="vela-gitlab-trigger">
          <Text type="secondary">请求只负责创建 Pipeline，页面不会阻塞等待。项目和 ref 必须命中服务端 automation rule。</Text>
          <Form
            layout="vertical"
            className="vela-gitlab-trigger-form"
            onFinish={async () => {
              await trigger();
              setActiveDrawer(null);
            }}
          >
            <Form.Item label="Provider" required>
              <Select<string>
                aria-label="GitLab Provider"
                value={providerId || undefined}
                placeholder="选择 GitLab Provider"
                onChange={(value) => {
                  setProviderId(value);
                  setProject("");
                  setProjectSearch("");
                }}
                options={providers.map((item) => ({ value: item.id, label: item.name || item.id }))}
              />
            </Form.Item>
            <Form.Item label="项目" required>
              <Select<string>
                showSearch
                filterOption={false}
                onSearch={setProjectSearch}
                aria-label="GitLab 项目"
                loading={projectsLoading}
                value={project || undefined}
                placeholder={providerId ? "搜索 allowlist 内项目" : "先选择 Provider"}
                onChange={setProject}
                options={projects.map((item) => ({ value: String(item.id), label: item.pathWithNamespace || item.name }))}
                notFoundContent={providerId ? "没有可用项目；检查 Provider allowlist" : "先选择 Provider"}
              />
            </Form.Item>
            <Form.Item label="分支或 tag" required>
              <Input
                aria-label="Pipeline ref"
                value={ref}
                onChange={(event) => setRef(event.target.value)}
                placeholder="例如 main 或 release/2026.10"
              />
            </Form.Item>
            <Form.Item label="变量 JSON" className="is-wide" extra="变量值只发送给 GitLab，不进入 Vela 审计记录。">
              <Input.TextArea
                aria-label="Pipeline 变量 JSON"
                rows={3}
                value={variables}
                onChange={(event) => setVariables(event.target.value)}
                spellCheck={false}
              />
            </Form.Item>
            <div className="vela-gitlab-trigger-action">
              <Button
                type="primary"
                htmlType="submit"
                loading={triggering}
                disabled={!canTrigger || !providerId || !project || !ref.trim()}
              >
                {canTrigger ? "创建 Pipeline" : "当前角色不可创建 Pipeline"}
              </Button>
            </div>
          </Form>
        </section>
      </Drawer>
    </div>
  );
}
