import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { BuildExecutionGraph } from "./BuildExecutionGraph";

describe("BuildExecutionGraph", () => {
  it("renders server-derived node state and failure evidence", () => {
    render(
      <BuildExecutionGraph
        build={{ id: "build-1" }}
        graph={{
          buildId: "build-1",
          nodes: [
            {
              id: "request",
              title: "创建构建",
              status: "succeeded",
              summary: "BuildLock 已生成。",
              startedAt: "2026-10-23T03:00:00Z",
              completedAt: "2026-10-23T03:00:00Z",
            },
            {
              id: "runner",
              title: "Runner 执行",
              status: "failed",
              summary: "Runner 报告失败。",
              error: "dagger exited with status 1",
            },
          ],
        }}
      />,
    );

    expect(screen.getByRole("heading", { name: "构建运行图" })).toBeInTheDocument();
    expect(screen.getByText("创建构建")).toBeInTheDocument();
    const failedBtn = screen.getByRole("button", { name: /Runner 执行/ });
    expect(failedBtn).toBeInTheDocument();
    expect(failedBtn).toHaveClass("ant-btn", "ant-btn-text", "vela-graph-step");
    expect(failedBtn).toHaveAttribute("type", "button");
    expect(screen.getByText("失败")).toBeInTheDocument();
    expect(screen.getByText("dagger exited with status 1")).toBeInTheDocument();
  });

  it("renders empty state when graph or nodes are missing", () => {
    const { rerender } = render(<BuildExecutionGraph graph={null} />);
    expect(screen.getByText("服务端尚未返回运行图，可稍后刷新构建详情。")).toBeInTheDocument();
    rerender(<BuildExecutionGraph graph={{ buildId: "build-empty", nodes: [] }} />);
    expect(screen.getByText("服务端尚未返回运行图，可稍后刷新构建详情。")).toBeInTheDocument();
  });

  it("marks only active stages busy and exposes details on demand", async () => {
    const nodes = ["succeeded", "running", "pending", "skipped", "blocked", "canceled"].map(status =>
      ({ id: status, title: status, status, summary: "说明 " + status }));
    const { rerender } = render(<BuildExecutionGraph graph={{ nodes }} />);
    expect(screen.getByRole("status")).toHaveTextContent("已完成 1 / 6");
    expect(screen.getAllByRole("button", { busy: true })).toHaveLength(1);
    expect(screen.queryByText("说明 running")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /进行中/ }));
    await waitFor(() => expect(screen.getByText("说明 running")).toBeVisible());
    rerender(<BuildExecutionGraph graph={{ nodes: nodes.slice(2) }} />);
    expect(screen.queryByRole("button", { busy: true })).toBeNull();
  });
});
