import { useEffect, useMemo, useState } from "react";
import { Alert, Button, Space, Typography, message } from "antd";
import { PlusOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import { getAutomationWorkflow, getNotificationRoutingSettings, updateAutomationWorkflow } from "../lib/api";
import type {
  AutomationWorkflow,
  AutomationWorkflowEdge,
  AutomationWorkflowNode,
  NotificationRoute,
} from "../types/vela";
import { AutomationWorkflowPreview } from "./AutomationWorkflowPreview";
import { AutomationWorkflowNodeCard, type WorkflowSelectOption } from "./AutomationWorkflowNodeCard";
import { AutomationWorkflowEdgeEditor } from "./AutomationWorkflowEdgeEditor";
import "./automation-workflow.css";

const { Text, Title } = Typography;

const kindOptions: WorkflowSelectOption[] = [
  ["build_trigger", "Build Trigger"],
  ["approval", "Approval Gate"],
  ["preview_validation", "Preview Validation"],
  ["release_gate", "Release Gate"],
  ["notify", "Notify"],
  ["webhook", "Webhook"],
  ["dingtalk_notify", "DingTalk Notify"],
  ["gitlab_pipeline_trigger", "GitLab Pipeline Trigger"],
].map(([value, label]) => ({ value, label }));

const newNode = (kind = "notify"): AutomationWorkflowNode => ({
  id: `node-${Date.now().toString(36)}`,
  kind,
  name: kindOptions.find((item) => item.value === kind)?.label || kind,
  config: {},
});

const newEdge = (): AutomationWorkflowEdge => ({
  id: `edge-${Date.now().toString(36)}`,
  source: "",
  target: "",
});

function toErrorMessage(cause: unknown): string {
  if (cause && typeof cause === "object" && "message" in cause && typeof cause.message === "string" && cause.message) {
    return cause.message;
  }
  return String(cause);
}

export interface AutomationWorkflowPageProps {
  canManage?: boolean;
}

export function AutomationWorkflowPage({ canManage }: AutomationWorkflowPageProps) {
  const [workflow, setWorkflow] = useState<AutomationWorkflow>({ version: 1, nodes: [], edges: [] });
  const [routes, setRoutes] = useState<NotificationRoute[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, holder] = message.useMessage();
  const routeOptions = useMemo<WorkflowSelectOption[]>(
    () => routes.filter((route) => route.enabled).map((route) => ({ value: route.id, label: `${route.name} · ${route.kind}` })),
    [routes],
  );
  const load = async () => {
    setLoading(true);
    setError("");
    try {
      const [current, notificationSettings] = await Promise.all([
        getAutomationWorkflow(),
        getNotificationRoutingSettings(),
      ]);
      setWorkflow({ ...current, nodes: current.nodes || [], edges: current.edges || [] });
      setRoutes(notificationSettings.routes || []);
    } catch (cause) {
      setError(toErrorMessage(cause));
    } finally {
      setLoading(false);
    }
  };
  useEffect(() => {
    void load();
  }, []);
  const patchNode = <K extends keyof AutomationWorkflowNode>(
    index: number,
    key: K,
    value: AutomationWorkflowNode[K],
  ) =>
    setWorkflow((current) => ({
      ...current,
      nodes: current.nodes.map((node, nodeIndex) => (nodeIndex === index ? { ...node, [key]: value } : node)),
    }));
  const patchNodeConfig = (index: number, key: string, value: unknown) =>
    setWorkflow((current) => ({
      ...current,
      nodes: current.nodes.map((node, nodeIndex) =>
        nodeIndex === index ? { ...node, config: { ...(node.config || {}), [key]: value } } : node,
      ),
    }));
  const patchEdge = <K extends keyof AutomationWorkflowEdge>(
    index: number,
    key: K,
    value: AutomationWorkflowEdge[K],
  ) =>
    setWorkflow((current) => ({
      ...current,
      edges: current.edges.map((edge, edgeIndex) => (edgeIndex === index ? { ...edge, [key]: value } : edge)),
    }));
  const save = async () => {
    setSaving(true);
    setError("");
    try {
      const result = await updateAutomationWorkflow({
        version: workflow.version,
        nodes: workflow.nodes,
        edges: workflow.edges,
      });
      setWorkflow(result);
      notice.success(`工作流 v${result.version} 已保存`);
    } catch (cause) {
      setError(toErrorMessage(cause));
    } finally {
      setSaving(false);
    }
  };
  return (
    <div className="storage-page automation-workflow-page">
      {holder}
      {error && (
        <Alert type="error" showIcon closable onClose={() => setError("")} message="工作流操作失败" description={error} />
      )}
      <section className="storage-status">
        <div>
          <span>版本</span>
          <strong>v{workflow.version || 1}</strong>
        </div>
        <div>
          <span>节点</span>
          <strong>{workflow.nodes.length}</strong>
        </div>
        <div>
          <span>连接</span>
          <strong>{workflow.edges.length}</strong>
        </div>
        <Button icon={<ReloadOutlined />} onClick={() => void load()} loading={loading}>
          刷新
        </Button>
      </section>
      <div className="storage-layout">
        <aside className="storage-guidance">
          <Title level={2}>交付工作流</Title>
          <Text>工作流定义受限节点与有向边。保存时服务端校验唯一 Build Trigger、节点类型与 DAG 结构。</Text>
          <div className="storage-boundary">
            <strong>执行边界</strong>
            <ul>
              <li>当前定义只保存和审计，不替代现有 Build 状态机。</li>
              <li>不支持 Shell、JavaScript 或未治理的外部请求。</li>
              <li>钉钉节点仅引用已配置的通知路由。</li>
            </ul>
          </div>
        </aside>
        <main className="storage-editor">
          <div className="storage-editor-heading">
            <div>
              <Title level={2}>节点与连接</Title>
              <Text type="secondary">先定义节点，再添加从上游到下游的连接。图必须无环。</Text>
            </div>
            <Space>
              <Button
                type="primary"
                icon={<SaveOutlined />}
                disabled={!canManage}
                loading={saving}
                onClick={() => void save()}
              >
                保存工作流
              </Button>
            </Space>
          </div>
          {!canManage && <Alert type="info" showIcon message="当前为只读视图" description="只有管理员可以编辑工作流。" />}
          <AutomationWorkflowPreview nodes={workflow.nodes} edges={workflow.edges} />
          <section className="automation-section">
            <div className="automation-section-heading">
              <Title level={3}>节点</Title>
              <Button
                icon={<PlusOutlined />}
                disabled={!canManage}
                onClick={() => setWorkflow((value) => ({ ...value, nodes: [...value.nodes, newNode()] }))}
              >
                添加节点
              </Button>
            </div>
            <div className="notification-route-list">
              {workflow.nodes.map((node, index) => (
                <AutomationWorkflowNodeCard
                  key={`${node.id}-${index}`}
                  node={node}
                  index={index}
                  canManage={canManage}
                  kindOptions={kindOptions}
                  routeOptions={routeOptions}
                  onPatch={patchNode}
                  onPatchConfig={patchNodeConfig}
                  onRemove={() =>
                    setWorkflow((value) => ({
                      ...value,
                      nodes: value.nodes.filter((_, itemIndex) => itemIndex !== index),
                      edges: value.edges.filter((edge) => edge.source !== node.id && edge.target !== node.id),
                    }))
                  }
                />
              ))}
            </div>
          </section>
          <section className="automation-section">
            <div className="automation-section-heading">
              <Title level={3}>连接</Title>
              <Button
                icon={<PlusOutlined />}
                disabled={!canManage || workflow.nodes.length < 2}
                onClick={() => setWorkflow((value) => ({ ...value, edges: [...value.edges, newEdge()] }))}
              >
                添加连接
              </Button>
            </div>
            <AutomationWorkflowEdgeEditor
              edges={workflow.edges}
              nodes={workflow.nodes}
              canManage={canManage}
              onPatch={patchEdge}
              onRemove={(index) =>
                setWorkflow((value) => ({
                  ...value,
                  edges: value.edges.filter((_, edgeIndex) => edgeIndex !== index),
                }))
              }
            />
          </section>
        </main>
      </div>
    </div>
  );
}
