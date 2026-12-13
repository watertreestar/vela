import { useLayoutEffect, useRef, useState } from "react";
import { Button, Empty, Popover, Tooltip } from "antd";
import { CheckCircleFilled, ClockCircleOutlined, CloseCircleFilled, InfoCircleOutlined,
  MinusCircleOutlined, PauseCircleFilled, RightOutlined, StopOutlined } from "@ant-design/icons";
import type { BuildRecord, ExecutionGraph, ExecutionGraphNode } from "../types/vela";
import "./execution-graph.css";

const icons: Record<string, typeof CheckCircleFilled> = {
  pending: ClockCircleOutlined, succeeded: CheckCircleFilled, failed: CloseCircleFilled,
  blocked: PauseCircleFilled, skipped: MinusCircleOutlined, canceled: StopOutlined,
};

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
  const rail = useRef<HTMLOListElement>(null);
  const [columns, setColumns] = useState(1);
  const count = graph?.nodes?.length ?? 0;
  useLayoutEffect(() => {
    const list = rail.current;
    if (!list || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(([entry]) => {
      // Allow 146px for a node and 22px for the next arrow. Balance the last row.
      const capacity = Math.max(1, Math.floor((entry.contentRect.width + 22) / 168));
      setColumns(Math.ceil(count / Math.ceil(count / capacity)));
    });
    observer.observe(list);
    return () => observer.disconnect();
  }, [count]);

  if (!graph?.nodes?.length) {
    return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="服务端尚未返回运行图，可稍后刷新构建详情。" />;
  }
  const completed = graph.nodes.filter(node => node.status === "succeeded").length;
  return (
    <section className="vela-execution-graph" aria-label={`构建 ${build?.id || graph.buildId || ""} 的运行图`}>
      <header>
        <h3>构建运行图</h3>
        <Tooltip title="节点依据构建记录和 Runner 输出推导，最终结果以 BuildLock 和发布门禁为准。">
          <InfoCircleOutlined tabIndex={0} aria-label="运行图数据来源" />
        </Tooltip>
        <span role="status">已完成 {completed} / {count}</span>
      </header>
      <ol ref={rail} style={{ gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` }}>
        {graph.nodes.map((node, index) => {
          const { label, tone } = nodeMeta(node.status);
          const Icon = icons[tone] ?? ClockCircleOutlined;
          const row = Math.floor(index / columns);
          const offset = index % columns;
          const reverse = row % 2 === 1;
          const direction = offset === columns - 1 ? "down" : reverse ? "left" : "right";
          return (
            <li key={node.id} className={`is-${tone}`}
              style={{ gridRow: row + 1, gridColumn: reverse ? columns - offset : offset + 1 }}>
              <Popover trigger="click" placement="top" title={node.title} content={
                <div className="vela-graph-details">
                  {node.summary && <p>{node.summary}</p>}
                  <div>开始　{timestamp(node.startedAt)}</div>
                  <div>完成　{timestamp(node.completedAt)}</div>
                </div>
              }>
                <Button type="text" htmlType="button" className="vela-graph-step" aria-busy={tone === "running"}>
                  <span className="vela-graph-index">{String(index + 1).padStart(2, "0")}</span>
                  <strong>{node.title}</strong>
                  <span className="vela-graph-state">
                    {tone === "running" ? <span className="vela-graph-spinner" aria-hidden /> : <Icon aria-hidden />}
                    {label}
                  </span>
                </Button>
              </Popover>
              {index < count - 1 && <RightOutlined aria-hidden className={`vela-graph-arrow to-${direction}`} />}
            </li>
          );
        })}
      </ol>
      {graph.nodes.map(node => node.error && (
        <div className="vela-graph-error" key={node.id}><strong>{node.title}</strong>　<span>{node.error}</span></div>
      ))}
    </section>
  );
}
