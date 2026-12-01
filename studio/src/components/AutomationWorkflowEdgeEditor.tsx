import { Button, Card, Input, Select, Space, Typography } from "antd";
import { DeleteOutlined } from "@ant-design/icons";
import type { AutomationWorkflowEdge, AutomationWorkflowNode } from "../types/vela";

const { Text } = Typography;

export interface AutomationWorkflowEdgeEditorProps {
  edges: AutomationWorkflowEdge[];
  nodes: AutomationWorkflowNode[];
  canManage?: boolean;
  onPatch: <K extends keyof AutomationWorkflowEdge>(
    index: number,
    key: K,
    value: AutomationWorkflowEdge[K],
  ) => void;
  onRemove: (index: number) => void;
}

export function AutomationWorkflowEdgeEditor({
  edges,
  nodes,
  canManage,
  onPatch,
  onRemove,
}: AutomationWorkflowEdgeEditorProps) {
  const options = nodes.map((node) => ({ value: node.id, label: node.name || node.id }));
  return (
    <div className="automation-edge-list">
      {edges.map((edge, index) => (
        <Card size="small" key={`${edge.id}-${index}`} className="automation-edge">
          <Space wrap>
            <label>
              <Text type="secondary">连接 ID</Text>
              <Input
                value={edge.id}
                disabled={!canManage}
                onChange={(event) => onPatch(index, "id", event.target.value)}
              />
            </label>
            <label>
              <Text type="secondary">上游节点</Text>
              <Select
                value={edge.source || undefined}
                disabled={!canManage}
                placeholder="上游节点"
                options={options}
                onChange={(value: string) => onPatch(index, "source", value)}
              />
            </label>
            <span className="automation-edge-arrow">→</span>
            <label>
              <Text type="secondary">下游节点</Text>
              <Select
                value={edge.target || undefined}
                disabled={!canManage}
                placeholder="下游节点"
                options={options}
                onChange={(value: string) => onPatch(index, "target", value)}
              />
            </label>
            <Button
              size="small"
              danger
              icon={<DeleteOutlined />}
              disabled={!canManage}
              onClick={() => onRemove(index)}
            >
              删除
            </Button>
          </Space>
        </Card>
      ))}
    </div>
  );
}
