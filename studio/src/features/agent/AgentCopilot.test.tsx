import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { AgentCopilotPanel } from "./AgentCopilot";

it("keeps the unavailable assistant readable without allowing draft or prompt submission", async () => {
  const send = vi.fn();
  render(<AgentCopilotPanel open onSend={send} starterPrompts={["检查构建"]} unavailableReason="尚未配置 Agent 服务，暂不能发送消息。" />);
  expect(screen.getByText("尚未配置 Agent 服务，暂不能发送消息。")).toBeInTheDocument();
  expect(screen.getByRole("textbox", { name: "Agent 消息输入" })).toBeDisabled();
  expect(screen.getByRole("button", { name: /发送/ })).toBeDisabled();
  expect(screen.queryByRole("button", { name: "检查构建" })).not.toBeInTheDocument();
  expect(screen.queryByText("当前为说明模式")).not.toBeInTheDocument();
  expect(send).not.toHaveBeenCalled();
});
