import type { AutomationWorkflowEdge, AutomationWorkflowNode } from "../types/vela";
import "./automation-workflow-preview.css";

const labels: Record<string, string> = {
  build_trigger: "Build Trigger",
  approval: "Approval Gate",
  preview_validation: "Preview Validation",
  release_gate: "Release Gate",
  notify: "Notify",
  webhook: "Webhook",
  dingtalk_notify: "DingTalk Notify",
  gitlab_pipeline_trigger: "GitLab Pipeline",
};

function layout(nodes: AutomationWorkflowNode[], edges: AutomationWorkflowEdge[]): AutomationWorkflowNode[][] {
  const depth = new Map<string, number>(nodes.map((node) => [node.id, 0]));
  for (let pass = 0; pass < nodes.length; pass += 1) {
    for (const edge of edges) {
      depth.set(edge.target, Math.max(depth.get(edge.target) || 0, (depth.get(edge.source) || 0) + 1));
    }
  }
  const columns: AutomationWorkflowNode[][] = Array.from({ length: Math.max(0, ...depth.values()) + 1 }, () => []);
  nodes.forEach((node) => columns[depth.get(node.id) || 0].push(node));
  return columns;
}

export interface AutomationWorkflowPreviewProps {
  nodes?: AutomationWorkflowNode[];
  edges?: AutomationWorkflowEdge[];
}

export function AutomationWorkflowPreview({ nodes = [], edges = [] }: AutomationWorkflowPreviewProps) {
  const nodeById = new Map<string, AutomationWorkflowNode>(nodes.map((node) => [node.id, node]));
  const columns = layout(nodes, edges);
  return (
    <section className="automation-preview" aria-label="工作流概览">
      <header>
        <div>
          <span>受限流程概览</span>
          <h3>节点与连接</h3>
        </div>
        <strong>
          {nodes.length} 节点 / {edges.length} 连接
        </strong>
      </header>
      {!nodes.length ? (
        <div className="automation-preview-empty">从右侧添加一个 Build Trigger 节点开始。</div>
      ) : (
        <div className="automation-preview-scroll">
          <div
            className="automation-preview-lanes"
            style={{ gridTemplateColumns: `repeat(${columns.length}, minmax(180px, 1fr))` }}
          >
            {columns.map((lane, index) => (
              <section key={index} className="automation-preview-lane">
                <span className="automation-preview-lane-title">阶段 {index + 1}</span>
                {lane.map((node) => {
                  const routeId = typeof node.config?.routeId === "string" ? node.config.routeId : "";
                  return (
                    <article key={node.id}>
                      <b>{node.id}</b>
                      <div>
                        <strong>{node.name || node.id}</strong>
                        <span>{labels[node.kind] || node.kind}</span>
                        {routeId && <em>route: {routeId}</em>}
                      </div>
                    </article>
                  );
                })}
              </section>
            ))}
          </div>
          <div className="automation-preview-edges" aria-label="显式连接">
            {edges.length ? (
              edges.map((edge) => (
                <span key={edge.id}>
                  {nodeById.get(edge.source)?.name || edge.source} → {nodeById.get(edge.target)?.name || edge.target}
                </span>
              ))
            ) : (
              <span>尚未定义连接</span>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
