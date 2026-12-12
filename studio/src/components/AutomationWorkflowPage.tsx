import { useEffect, useMemo, useState } from "react";
import { Button, Space, Tag, Typography, message } from "antd";
import { InlineNotice } from "./InlineNotice";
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
  ["build_trigger", "构建触发"],
  ["approval", "审批门禁"],
  ["preview_validation", "QA 验收"],
  ["release_gate", "发布门禁"],
  ["notify", "平台通知"],
  ["webhook", "Webhook 回调"],
  ["dingtalk_notify", "钉钉通知"],
  ["gitlab_pipeline_trigger", "触发 GitLab 流水线"],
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
  const [saved, setSaved] = useState(workflow);
  const [routes, setRoutes] = useState<NotificationRoute[]>([]);
  const [loading, setLoading] = useState(true);
  const [editing, setEditing] = useState(false);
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
      setSaved({ ...current, nodes: current.nodes || [], edges: current.edges || [] });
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
      setSaved(result);
      setEditing(false);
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
        <InlineNotice title="工作流操作失败" detail={error} onClose={() => setError("")} />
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
        <Button icon={<ReloadOutlined />} disabled={editing} onClick={() => void load()} loading={loading}>
          刷新
        </Button>
      </section>
      <div className="storage-layout">
        <main className="storage-editor">
          {!editing ? <>
            <div className="storage-editor-heading">
              <strong>工作流</strong>
              {canManage ? <Button onClick={() => setEditing(true)}>编辑工作流</Button> : <Tag>当前为只读视图</Tag>}
            </div>
            <AutomationWorkflowPreview nodes={workflow.nodes} edges={workflow.edges} />
          </> : <>
            <Button disabled={saving} onClick={() => {
              setWorkflow(saved);
              setEditing(false);
            }}>取消编辑</Button>
          <div className="storage-editor-heading">
            <Space size={10} wrap>
              <Tag>v{workflow.version || 1}</Tag>
              {!canManage && <Tag>当前为只读视图</Tag>}
            </Space>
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
        </>}
        </main>
      </div>
    </div>
  );
}
