import { useEffect, useState } from "react";
import { Button, Card, Input, Popconfirm, Select, Space, Tag, Typography } from "antd";
import { DeleteOutlined } from "@ant-design/icons";
import type { AutomationWorkflowNode, JSONObject } from "../types/vela";

const { Text } = Typography;
const notificationKinds = new Set(["notify", "webhook", "dingtalk_notify"]);

export interface WorkflowSelectOption {
  value: string;
  label: string;
}

export interface AutomationWorkflowNodeCardProps {
  node: AutomationWorkflowNode;
  index: number;
  canManage?: boolean;
  kindOptions: WorkflowSelectOption[];
  routeOptions: WorkflowSelectOption[];
  onPatch: <K extends keyof AutomationWorkflowNode>(
    index: number,
    key: K,
    value: AutomationWorkflowNode[K],
  ) => void;
  onPatchConfig: (index: number, key: string, value: unknown) => void;
  onRemove: () => void;
}

function configString(config: JSONObject | undefined, key: string): string {
  const value = config?.[key];
  return typeof value === "string" ? value : "";
}

export function AutomationWorkflowNodeCard({
  node,
  index,
  canManage,
  kindOptions,
  routeOptions,
  onPatch,
  onPatchConfig,
  onRemove,
}: AutomationWorkflowNodeCardProps) {
  const [variablesText, setVariablesText] = useState(() => JSON.stringify(node.config?.variables || {}, null, 2));
  const [variablesError, setVariablesError] = useState("");
  useEffect(() => {
    setVariablesText(JSON.stringify(node.config?.variables || {}, null, 2));
    setVariablesError("");
  }, [node.id]);
  const saveVariables = () => {
    try {
      const value: unknown = JSON.parse(variablesText || "{}");
      if (value && typeof value === "object" && !Array.isArray(value)) {
        onPatchConfig(index, "variables", value);
        setVariablesError("");
      } else {
        setVariablesError("变量必须是 JSON 对象。");
      }
    } catch {
      setVariablesError("请输入有效的 JSON 对象。保存工作流前需要先修正。");
    }
  };
  return (
    <Card
      className="automation-node-card"
      size="small"
      title={
        <Space>
          <Tag>{node.kind}</Tag>
          <Text strong>{node.name || "未命名节点"}</Text>
        </Space>
      }
      extra={
        <Popconfirm
          title={`删除节点 ${node.name || node.id}？`}
          okText="删除"
          cancelText="取消"
          onConfirm={onRemove}
        >
          <Button size="small" danger icon={<DeleteOutlined />} disabled={!canManage}>
            删除
          </Button>
        </Popconfirm>
      }
    >
      <div className="automation-field-grid">
        <label>
          <span>节点 ID</span>
          <Input value={node.id} disabled={!canManage} onChange={(event) => onPatch(index, "id", event.target.value)} />
        </label>
        <label>
          <span>显示名称</span>
          <Input
            value={node.name}
            disabled={!canManage}
            onChange={(event) => onPatch(index, "name", event.target.value)}
          />
        </label>
        <label>
          <span>节点类型</span>
          <Select
            value={node.kind}
            disabled={!canManage}
            options={kindOptions}
            onChange={(value: string) => onPatch(index, "kind", value)}
          />
        </label>
        {notificationKinds.has(node.kind) && (
          <>
            <label>
              <span>通知路由</span>
              <Select
                value={configString(node.config, "routeId") || undefined}
                disabled={!canManage}
                allowClear
                options={routeOptions}
                placeholder="选择启用的通知路由"
                onChange={(value?: string) => onPatchConfig(index, "routeId", value || "")}
              />
            </label>
            <label>
              <span>执行方式</span>
              <Select
                value={configString(node.config, "executionMode") || "manual"}
                disabled={!canManage}
                options={[
                  { value: "manual", label: "人工确认" },
                  { value: "auto", label: "依赖满足后自动执行" },
                ]}
                onChange={(value: string) => onPatchConfig(index, "executionMode", value)}
              />
            </label>
          </>
        )}
        {node.kind === "gitlab_pipeline_trigger" && (
          <>
            <label>
              <span>GitLab Provider ID</span>
              <Input
                value={configString(node.config, "providerId")}
                disabled={!canManage}
                onChange={(event) => onPatchConfig(index, "providerId", event.target.value)}
                placeholder="例如 corp-gitlab"
              />
            </label>
            <label>
              <span>项目</span>
              <Input
                value={configString(node.config, "project")}
                disabled={!canManage}
                onChange={(event) => onPatchConfig(index, "project", event.target.value)}
                placeholder="项目 ID 或路径"
              />
            </label>
            <label>
              <span>Ref</span>
              <Input
                value={configString(node.config, "ref")}
                disabled={!canManage}
                onChange={(event) => onPatchConfig(index, "ref", event.target.value)}
                placeholder="main"
              />
            </label>
            <label>
              <span>执行方式</span>
              <Select
                value={configString(node.config, "executionMode") || "manual"}
                disabled={!canManage}
                options={[
                  { value: "manual", label: "人工确认" },
                  { value: "auto", label: "依赖满足后自动执行" },
                ]}
                onChange={(value: string) => onPatchConfig(index, "executionMode", value)}
              />
            </label>
            <label className="automation-field-wide">
              <span>Variables JSON</span>
              <Input.TextArea
                value={variablesText}
                disabled={!canManage}
                autoSize={{ minRows: 3, maxRows: 8 }}
                onChange={(event) => setVariablesText(event.target.value)}
                onBlur={saveVariables}
                placeholder='{"VELA_BUILD":"{{build.id}}"}'
              />
              {variablesError && <small className="automation-field-error">{variablesError}</small>}
            </label>
          </>
        )}
      </div>
    </Card>
  );
}
