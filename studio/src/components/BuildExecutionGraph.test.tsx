import { render, screen } from "@testing-library/react";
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
    expect(screen.getByText("Runner 执行")).toBeInTheDocument();
    expect(screen.getByText("失败")).toBeInTheDocument();
    expect(screen.getByText("dagger exited with status 1")).toBeInTheDocument();
  });
});
