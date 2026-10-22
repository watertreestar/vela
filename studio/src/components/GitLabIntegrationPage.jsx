import { useEffect, useMemo, useState } from "react";
import { Alert, Button, Empty, Form, Input, Select, Space, Table, Tag, Typography, message } from "antd";
import {
  listGitLabIntegrationEvents,
  getSourceProviderReadiness,
  listSourceProviderProjects,
  listSourceProviders,
  triggerGitLabPipeline,
} from "../lib/api";
import "./gitlab-integration-page.css";
import { GitLabProviderSettingsPanel } from "./GitLabProviderSettingsPanel";

const { Title, Text } = Typography;

const eventState = {
  candidate_registered: ["候选已登记", "blue"],
  preview_pending_approval: ["Preview 待审批", "gold"],
  ignored: ["已忽略", "default"],
  rejected: ["规则拒绝", "error"],
  failed: ["处理失败", "error"],
};

function stateTag(value) {
  const [label, color] = eventState[value] || [value || "未知", "default"];
  return <Tag color={color}>{label}</Tag>;
}
function shortSHA(value) {
  return value ? String(value).slice(0, 10) : "—";
}

function when(value) {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
}

function parseVariables(value) {
  const parsed = JSON.parse(value || "{}");
  if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") throw new Error("Pipeline 变量必须是 JSON 对象");
  const entries = Object.entries(parsed);
  if (entries.length > 50 || entries.some(([key, item]) => !key.trim() || typeof item !== "string")) {
    throw new Error("Pipeline 变量最多 50 项，且键和值都必须是字符串");
  }
  return parsed;
}

function errorMessage(error) {
  if (error?.code === "GITLAB_CIRCUIT_OPEN") return "GitLab Provider 因连续瞬态失败已熔断，请等待探测恢复后重试。";
  if (error?.code === "GITLAB_API_FAILED") return "无法读取 GitLab 项目。检查 Provider 地址、凭据和网络后重试。";
  if (error?.code === "GITLAB_PIPELINE_TRIGGER_FORBIDDEN") return "当前项目或 ref 未命中允许触发的 automation rule。";
  return error?.message || String(error);
}

export function GitLabIntegrationPage({ builds = [], onOpenBuild, canTrigger = true, canManage = false }) {
  const [notice, holder] = message.useMessage();
  const [events, setEvents] = useState([]);
  const [providers, setProviders] = useState([]);
  const [projects, setProjects] = useState([]);
  const [readiness, setReadiness] = useState(null);
  const [providerId, setProviderId] = useState("");
  const [project, setProject] = useState("");
  const [ref, setRef] = useState("main");
  const [variables, setVariables] = useState("{}");
  const [loading, setLoading] = useState(true);
  const [projectsLoading, setProjectsLoading] = useState(false);
  const [triggering, setTriggering] = useState(false);
  const [error, setError] = useState("");

  const buildById = useMemo(() => new Map(builds.map((item) => [item.id, item])), [builds]);

  async function load() {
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
      setProviderId((current) => enabledProviders.some((item) => item.id === current) ? current : enabledProviders[0]?.id || "");
    } catch (cause) {
      setError(cause);
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => { load(); }, []);

  useEffect(() => {
    if (!providerId) { setProjects([]); setReadiness(null); return; }
    let active = true;
    setProjectsLoading(true);
    listSourceProviderProjects(providerId, { page: 1, perPage: 100 })
      .then((result) => { if (active) setProjects(result?.items || []); })
      .catch((cause) => { if (active) setError(cause); })
      .finally(() => { if (active) setProjectsLoading(false); });
    getSourceProviderReadiness(providerId)
      .then((result) => { if (active) setReadiness(result); })
      .catch((cause) => { if (active) setError(cause); });
    return () => { active = false; };
  }, [providerId]);

  async function trigger() {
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

  const columns = [
    {
      title: "项目 / ref",
      key: "source",
      render: (_, item) => <Space direction="vertical" size={0}><Text strong>{item.projectPath || item.projectId}</Text><Text type="secondary">{item.ref || "—"}</Text></Space>,
    },
    {
      title: "Pipeline",
      key: "pipeline",
      responsive: ["sm"],
      render: (_, item) => <Space direction="vertical" size={0}>{item.pipelineUrl ? <a href={item.pipelineUrl} target="_blank" rel="noreferrer">#{item.pipelineId}</a> : <Text>#{item.pipelineId || "—"}</Text>}<Text type="secondary">{shortSHA(item.commitSha)}</Text></Space>,
    },
    { title: "Vela 状态", dataIndex: "state", render: stateTag },
    {
      title: "关联构建",
      dataIndex: "buildId",
      render: (buildId) => buildId
        ? <Button type="link" className="vela-gitlab-build-link" onClick={() => onOpenBuild?.(buildById.get(buildId), buildId)}>{buildId}</Button>
        : <Text type="secondary">尚未创建</Text>,
    },
    { title: "接收时间", dataIndex: "receivedAt", responsive: ["lg"], render: when },
  ];

  return <div className="vela-gitlab-page">
    {holder}
    <GitLabProviderSettingsPanel canManage={canManage} onApplied={load} />
    <Alert
      type="info"
      showIcon
      message="GitLab success 不等于 Vela Release"
      description="流水线成功只登记候选，或按服务端规则创建待审批 Preview。审批、Preview 验证和 Release Gate 仍由 Vela 决定。"
    />
    {readiness && <Alert
      type={readiness.status === "ready" ? "success" : readiness.status === "degraded" ? "warning" : "error"}
      showIcon
      message={readiness.status === "ready" ? "GitLab Provider 在线" : readiness.status === "degraded" ? "GitLab Provider 可用但需要迁移" : "GitLab Provider 未就绪"}
      description={<Space wrap>
        <Tag color={readiness.reachable ? "success" : "error"}>{readiness.reachable ? "网络可达" : "网络不可达"}</Tag>
        <Tag color={readiness.authenticated ? "success" : "error"}>{readiness.authenticated ? "凭据有效" : "凭据未通过"}</Tag>
        <Tag>{readiness.authMode || "未知认证"}</Tag>
        {readiness.circuitState && <Tag color={readiness.circuitState === "closed" ? "success" : readiness.circuitState === "half_open" ? "warning" : "error"}>{readiness.circuitState === "closed" ? "熔断器正常" : readiness.circuitState === "half_open" ? "熔断探测中" : "熔断器已打开"}</Tag>}
        {readiness.legacyCredential && <Tag color="warning">旧 GITLAB_PACKAGE_TOKEN 待迁移</Tag>}
        {readiness.latencyMillis >= 0 && <Text type="secondary">{readiness.latencyMillis} ms</Text>}
        {readiness.requestsTotal >= 0 && <Text type="secondary">请求 {readiness.requestsTotal || 0} · 重试 {readiness.retriesTotal || 0} · 缓存命中 {readiness.catalogCacheHits || 0}</Text>}
        {readiness.message && <Text type="secondary">{readiness.message}</Text>}
      </Space>}
    />}
    {error && <Alert closable type="error" showIcon message="GitLab 联动请求失败" description={errorMessage(error)} onClose={() => setError("")} />}
    <section className="vela-gitlab-trigger" aria-labelledby="gitlab-trigger-title">
      <div className="vela-gitlab-trigger-copy">
        <Title id="gitlab-trigger-title" level={2}>发起组件流水线</Title>
        <Text type="secondary">请求只负责创建 Pipeline，页面不会阻塞等待。项目和 ref 必须命中服务端 automation rule。</Text>
      </div>
      <Form layout="vertical" className="vela-gitlab-trigger-form" onFinish={trigger}>
        <Form.Item label="Provider" required>
          <Select aria-label="GitLab Provider" value={providerId || undefined} placeholder="选择 GitLab Provider" onChange={(value) => { setProviderId(value); setProject(""); }} options={providers.map((item) => ({ value: item.id, label: item.name || item.id }))} />
        </Form.Item>
        <Form.Item label="项目" required>
          <Select showSearch aria-label="GitLab 项目" loading={projectsLoading} value={project || undefined} placeholder={providerId ? "选择 allowlist 内项目" : "先选择 Provider"} onChange={setProject} options={projects.map((item) => ({ value: String(item.id), label: item.pathWithNamespace || item.name }))} notFoundContent={providerId ? "没有可用项目；检查 Provider allowlist" : "先选择 Provider"} />
        </Form.Item>
        <Form.Item label="分支或 tag" required>
          <Input aria-label="Pipeline ref" value={ref} onChange={(event) => setRef(event.target.value)} placeholder="例如 main 或 release/2026.10" />
        </Form.Item>
        <Form.Item label="变量 JSON" className="is-wide" extra="变量值只发送给 GitLab，不进入 Vela 审计记录。">
          <Input.TextArea aria-label="Pipeline 变量 JSON" rows={3} value={variables} onChange={(event) => setVariables(event.target.value)} spellCheck={false} />
        </Form.Item>
        <div className="vela-gitlab-trigger-action">
          <Button type="primary" htmlType="submit" loading={triggering} disabled={!canTrigger || !providerId || !project || !ref.trim()}>{canTrigger ? "创建 Pipeline" : "当前角色不可创建 Pipeline"}</Button>
        </div>
      </Form>
    </section>
    <section aria-labelledby="gitlab-events-title">
      <div className="vela-gitlab-events-heading">
        <div><Title id="gitlab-events-title" level={2}>最近 Pipeline 回调</Title><Text type="secondary">来源身份、失败原因和关联 Preview 均来自服务端审计记录。</Text></div>
        <Button onClick={load} loading={loading}>刷新</Button>
      </div>
      <div className="vela-table-surface">
        <Table
          size="small"
          rowKey="id"
          loading={loading}
          dataSource={events}
          columns={columns}
          pagination={{ pageSize: 10, showSizeChanger: false, showTotal: (total) => `共 ${total} 次回调` }}
          locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有 Pipeline 回调；在 GitLab 配置 webhook，或先创建一条允许的 Pipeline" /> }}
          expandable={{ expandedRowRender: (item) => <div className="vela-gitlab-event-detail"><div><Text type="secondary">Pipeline 状态</Text><strong>{item.pipelineStatus || "—"}</strong></div><div><Text type="secondary">产品 / 兼容矩阵</Text><strong>{item.productId || "—"} / {item.compatibilityId || "—"}</strong></div><div><Text type="secondary">Delivery ID</Text><code>{item.deliveryId}</code></div>{item.failureReason && <Alert type="warning" showIcon message="处理说明" description={item.failureReason} />}</div> }}
        />
      </div>
    </section>
  </div>;
}
