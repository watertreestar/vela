import { Empty, Tag, Tooltip, Typography } from "antd";
import type { BuildRecord, ExecutionGraph, ExecutionGraphNode } from "../types/vela";
import "./execution-graph.css";

const { Text } = Typography;

interface StatusMetaEntry {
  label: string;
  tone: string;
}

const statusMeta: Record<string, StatusMetaEntry> = {
  pending: { label: "未开始", tone: "pending" },
  running: { label: "进行中", tone: "running" },
  succeeded: { label: "完成", tone: "succeeded" },
  failed: { label: "失败", tone: "failed" },
  blocked: { label: "阻塞", tone: "blocked" },
  skipped: { label: "跳过", tone: "skipped" },
  canceled: { label: "已取消", tone: "canceled" },
};

function timestamp(value?: string): string {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
}

function nodeMeta(status?: string): StatusMetaEntry {
  return (status ? statusMeta[status] : undefined) || { label: status || "未知", tone: "pending" };
}

export interface BuildExecutionGraphNode extends Partial<ExecutionGraphNode> {
  id: string;
  title: string;
  status: string;
}

export interface BuildExecutionGraphData extends Omit<ExecutionGraph, "nodes" | "edges"> {
  nodes?: BuildExecutionGraphNode[];
  edges?: ExecutionGraph["edges"];
}

export interface BuildExecutionGraphProps {
  graph?: BuildExecutionGraphData | null;
  build?: Pick<BuildRecord, "id"> | null;
}

export function BuildExecutionGraph({ graph, build }: BuildExecutionGraphProps) {
  if (!graph?.nodes?.length) {
    return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="服务端尚未返回运行图；可稍后刷新构建详情。" />;
  }
  const completed = graph.nodes.filter((node) => node.status === "succeeded").length;
  return (
    <section className="vela-execution-graph" aria-label={`构建 ${build?.id || graph.buildId || ""} 的运行图`}>
      <header className="vela-execution-graph-heading">
        <div>
          <Text className="vela-execution-graph-kicker">派生的运行视图</Text>
          <h3>构建运行图</h3>
          <Text type="secondary">
            节点由服务端的构建状态、时间戳和已记录的 Runner 输出推导；BuildLock 与 Release Gate 仍是最终依据。
          </Text>
        </div>
        <div
          className="vela-execution-graph-progress"
          aria-label={`已完成 ${completed} 个节点，共 ${graph.nodes.length} 个节点`}
        >
          <strong>{completed}</strong>
          <span> / {graph.nodes.length} 完成</span>
        </div>
      </header>
      <div className="vela-execution-graph-scroll">
        <ol className="vela-execution-graph-rail">
          {graph.nodes.map((node, index) => {
            const meta = nodeMeta(node.status);
            return (
              <li className={`vela-execution-graph-node is-${meta.tone}`} key={node.id}>
                <span className="vela-execution-graph-connector" aria-hidden="true" />
                <article className="vela-execution-graph-card" tabIndex={0}>
                  <div className="vela-execution-graph-card-top">
                    <span className="vela-execution-graph-marker" aria-hidden="true">
                      {index + 1}
                    </span>
                    <Tag bordered={false} className={`vela-execution-graph-status is-${meta.tone}`}>
                      {meta.label}
                    </Tag>
                  </div>
                  <h4>{node.title}</h4>
                  <p>{node.summary || "等待服务端返回阶段说明。"}</p>
                  <dl>
                    <div>
                      <dt>开始</dt>
                      <dd>{timestamp(node.startedAt)}</dd>
                    </div>
                    <div>
                      <dt>完成</dt>
                      <dd>{timestamp(node.completedAt)}</dd>
                    </div>
                  </dl>
                  {node.error && (
                    <Tooltip title={node.error}>
                      <div className="vela-execution-graph-error">{node.error}</div>
                    </Tooltip>
                  )}
                </article>
              </li>
            );
          })}
        </ol>
      </div>
    </section>
  );
}
