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
  await user.click(screen.getByRole("tab", { name: "组件构建记录" }));
  expect(await screen.findByText(/尚未配置组件构建策略/)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "创建构建请求" })).toBeDisabled();
});
it("separates unverified raw storage browsing from verified catalog and enforces download role", async () => {
  const requests: string[] = [];
  globalThis.fetch = vi.fn<typeof fetch>((url) => {
    const parsed = new URL(String(url));
    requests.push(`${parsed.pathname}${parsed.search}`);
    if (parsed.pathname === "/api/component-versions") return response({ items: [], total: 0 });
    if (parsed.pathname === "/api/component-storage/objects") {
      return response([{ key: "raw/app-1.0.tar.gz", size: 2048, versionId: "v1", verified: false }]);
    }
    return response([]);
  });
  const user = userEvent.setup();
  const { rerender } = render(<ComponentDeliveryPage canOperate={false} />);
  await screen.findByText("尚无已核验组件。可在「组件构建记录」请求 GitLab 构建，已有文件请使用「手动上传」。");
  expect(requests.some((entry) => entry.startsWith("/api/component-storage/objects"))).toBe(false);
  expect(screen.queryByRole("tab", { name: "原始存储" })).not.toBeInTheDocument();
  rerender(<ComponentDeliveryPage canOperate={false} initialTab="input" />);
  await screen.findByRole("tab", { name: "输入存储" });
  await user.click(screen.getByRole("tab", { name: "原始存储" }));
  expect(await screen.findByText("未核验 · 不可用于组装")).toBeInTheDocument();
  expect(screen.getByText("原始对象未核验 · 不可用于组装")).toBeInTheDocument();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "查看原始存储使用说明" }));
  expect(await screen.findByText(/原始对象不能直接用于产品组装/)).toBeInTheDocument();
  expect(screen.getByText("raw/app-1.0.tar.gz")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "下载原始对象" })).toBeDisabled();
  await user.type(screen.getByRole("searchbox", { name: "按前缀浏览原始存储" }), "raw/{enter}");
  expect(requests).toContain("/api/component-storage/objects?prefix=raw%2F");
});
it("renders cleanly in non-secure HTTP contexts where crypto.randomUUID is unavailable", async () => {
  const originalCrypto = globalThis.crypto;
  Object.defineProperty(globalThis, "crypto", {
    configurable: true,
    value: { getRandomValues: originalCrypto.getRandomValues.bind(originalCrypto) },
  });
  try {
    globalThis.fetch = vi.fn<typeof fetch>((url) => response(new URL(String(url)).pathname === "/api/component-versions" ? { items: [], total: 0 } : []));
    render(<ComponentDeliveryPage canOperate />);
    expect(await screen.findByText("尚无已核验组件。可在「组件构建记录」请求 GitLab 构建，已有文件请使用「手动上传」。")).toBeInTheDocument();
  } finally {
    Object.defineProperty(globalThis, "crypto", { configurable: true, value: originalCrypto });
  }
});
