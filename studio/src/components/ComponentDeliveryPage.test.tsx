import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ComponentDeliveryPage } from "./ComponentDeliveryPage";

function response(value: unknown): Promise<Response> { return Promise.resolve(new Response(JSON.stringify(value), { headers: { "Content-Type": "application/json" } })); }
beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation((query: string): MediaQueryList => ({ matches: false, media: query, onchange: null, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
});
afterEach(() => vi.restoreAllMocks());
it("labels legacy rows unverified and never downloads an identity-less legacy version", async () => {
  globalThis.fetch = vi.fn<typeof fetch>((url) => {
    const path = new URL(String(url)).pathname;
    return response(path === "/api/component-versions" ? { items: [{ output: { componentId: "legacy", version: "1", platform: "linux", size: 1, objectKey: "legacy/file.tar", sha256: "a".repeat(64) }, providerId: "storage-legacy" }], total: 1 } : []);
  });
  render(<ComponentDeliveryPage />);
  expect(await screen.findByText("历史版本，未验证")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "授权下载" })).toBeDisabled();
});
it("uses empty policy as a hard disabled state for request creation", async () => {
  globalThis.fetch = vi.fn<typeof fetch>((url) => response(new URL(String(url)).pathname === "/api/component-versions" ? { items: [], total: 0 } : []));
  const user = userEvent.setup();
  render(<ComponentDeliveryPage canOperate />);
  await user.click(screen.getByRole("tab", { name: "构建请求" }));
  expect(await screen.findByText(/尚未配置组件构建策略/)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "创建构建请求" })).toBeDisabled();
});
