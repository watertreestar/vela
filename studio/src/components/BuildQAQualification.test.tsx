import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { clearAuthState } from "../lib/api";
import type { BuildRecord } from "../types/vela";
import { BuildQAQualification } from "./BuildQAQualification";

const candidate: BuildRecord = {
  id: "qa-source",
  productId: "product-a",
  target: "linux",
  version: "2.4.0",
  kind: "candidate",
  status: "succeeded",
};

beforeEach(() => {
  clearAuthState();
  vi.stubGlobal("matchMedia", vi.fn().mockImplementation((media: string): MediaQueryList => ({ matches: false, media, onchange: null, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } })));
});
afterEach(() => {
  cleanup();
  clearAuthState();
  vi.unstubAllGlobals();
});

describe("build QA qualification", () => {
  it("sends the real qualification request and delivers the server-saved build", async () => {
    const saved: BuildRecord = {
      ...candidate,
      qaQualification: { status: "release_eligible", eligibleChannels: ["beta"], summary: "Linux smoke passed", testReportUrl: "https://qa.example.test/report/42", knownIssues: "None", verifiedBy: "qa-user", verifiedAt: "2026-12-05T10:00:00Z" },
    };
    const http = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify(saved), { status: 200, headers: { "Content-Type": "application/json" } }));
    vi.stubGlobal("fetch", http);
    const onSaved = vi.fn<(build: BuildRecord) => void>();
    render(<BuildQAQualification channel="beta" rejectOnly={false} onCancel={vi.fn()} build={candidate} auth={{ token: "qa-token", role: "qa" }} onSaved={onSaved} />);
    const user = userEvent.setup();
    await user.click(screen.getByText("通过"));
    expect(screen.getByRole("checkbox", { name: "Beta" })).toBeChecked();
    await user.click(screen.getByText("补充测试报告和已知问题"));
    await user.type(screen.getByLabelText("测试摘要"), "Linux smoke passed");
    await user.type(screen.getByLabelText("测试报告 URL"), "https://qa.example.test/report/42");
    await user.type(screen.getByLabelText("已知问题"), "None");
    await user.click(screen.getByRole("button", { name: "下一步" }));
    expect(http).not.toHaveBeenCalled();
    await user.click(await screen.findByRole("button", { name: "确认提交" }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
    expect(onSaved).toHaveBeenCalledWith(saved);
    expect(http).toHaveBeenCalledTimes(1);
    const [url, options] = http.mock.calls[0]!;
    expect(new URL(String(url)).pathname).toBe("/api/builds/qa-source/qa-qualification");
    expect(options?.method).toBe("PUT");
    expect(JSON.parse(String(options?.body))).toEqual({ status: "release_eligible", eligibleChannels: ["beta"], summary: "Linux smoke passed", testReportUrl: "https://qa.example.test/report/42", knownIssues: "None" });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("keeps a server gate failure and the unsaved QA draft visible without calling onSaved", async () => {
    const http = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({ error: { code: "BUILD_RELEASE_GATE_BLOCKED", message: "Stable provenance missing" } }), { status: 422, headers: { "Content-Type": "application/json" } }));
    vi.stubGlobal("fetch", http);
    const onSaved = vi.fn();
    render(<BuildQAQualification channel="stable" rejectOnly={false} onCancel={vi.fn()} build={{ ...candidate, qaQualification: { status: "release_eligible", eligibleChannels: ["stable"], summary: "Initial summary" } }} auth={{ token: "qa-token", role: "qa" }} onSaved={onSaved} />);
    const user = userEvent.setup();
    await user.click(screen.getByText("通过"));
    await user.clear(screen.getByLabelText("测试摘要"));
    await user.type(screen.getByLabelText("测试摘要"), "Keep this QA draft");
    await user.click(screen.getByRole("button", { name: "下一步" }));
    expect(http).not.toHaveBeenCalled();
    await user.click(await screen.findByRole("button", { name: "确认提交" }));
    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText("BUILD_RELEASE_GATE_BLOCKED")).toBeInTheDocument();
    expect(screen.getByLabelText("测试摘要")).toHaveValue("Keep this QA draft");
    await user.click(screen.getByText("补充测试报告和已知问题"));
    await user.type(screen.getByLabelText("已知问题"), "Provenance review pending");
    expect(within(alert).getByText("BUILD_RELEASE_GATE_BLOCKED")).toBeInTheDocument();
    expect(onSaved).not.toHaveBeenCalled();
    expect(http).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "下一步" })).toBeEnabled();
  });

  it("does not send an eligible qualification without a selected channel", async () => {
    const http = vi.fn<typeof fetch>();
    vi.stubGlobal("fetch", http);
    render(<BuildQAQualification channel="beta" rejectOnly={false} onCancel={vi.fn()} build={candidate} auth={{ token: "qa-token", role: "qa" }} onSaved={vi.fn()} />);
    const user = userEvent.setup();
    await user.click(screen.getByText("通过"));
    await user.click(screen.getByText("Beta"));
    await user.click(screen.getByRole("button", { name: "下一步" }));
    expect(await screen.findByText("至少选择一个发布通道")).toBeInTheDocument();
    expect(http).not.toHaveBeenCalled();
  });

  it.each([
    { kind: "release_repackage" as const, status: "succeeded" },
    { kind: "candidate" as const, status: "failed" },
    { kind: "candidate" as const, status: "running" },
    { kind: "candidate" as const, status: "pending_approval" },
  ])("disables QA for $kind / $status without a request", async ({ kind, status }) => {
    const http = vi.fn<typeof fetch>();
    vi.stubGlobal("fetch", http);
    render(<BuildQAQualification channel="beta" rejectOnly={false} onCancel={vi.fn()} build={{ ...candidate, kind, status }} auth={{ token: "admin-token", role: "admin" }} onSaved={vi.fn()} />);
    expect(screen.getByText("当前无法提交 QA 验收。")).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(http).not.toHaveBeenCalled();
  });

  it.each(["operator", "product", "viewer"])("does not let %s substitute for QA", async (role) => {
    const http = vi.fn<typeof fetch>();
    vi.stubGlobal("fetch", http);
    render(<BuildQAQualification channel="beta" rejectOnly={false} onCancel={vi.fn()} build={candidate} auth={{ token: "authenticated", role }} onSaved={vi.fn()} />);
    expect(screen.getByText("当前无法提交 QA 验收。")).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(http).not.toHaveBeenCalled();
  });
});
