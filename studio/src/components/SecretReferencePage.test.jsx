import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { SecretReferencePage } from "./SecretReferencePage";

const reference = {
  id: "gitlab-reader", name: "GitLab 制品读取", secretRef: "secret:gitlab/corp-reader",
  purpose: "读取 Package", owner: "release-platform", status: "enabled", version: "v3",
  lastCheckAt: "2026-10-20T06:00:00Z", lastSuccessAt: "2026-10-20T06:00:00Z",
  createdAt: "2026-10-20T05:00:00Z", updatedAt: "2026-10-20T06:00:00Z",
};

function response(body, status = 200) { return Promise.resolve(new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })); }
function setup() {
  const calls = [];
  global.fetch = vi.fn((url, options = {}) => {
    const path = new URL(String(url), "http://localhost").pathname;
    const method = options.method || "GET"; calls.push({ path, method, body: options.body });
    if (method === "GET" && path === "/api/secret-references") return response([reference]);
    if (method === "GET" && path.endsWith("/readiness")) return response({ status: "ready", total: 1, enabled: 1, healthy: 1, failing: 0, unchecked: 0, expiring: 0, expired: 0, backendEnabled: true });
    if (method === "POST" && path.endsWith("/verify")) return response(reference);
    if (method === "PUT") return response({ ...reference, name: JSON.parse(options.body).name });
    if (method === "DELETE") return response(null, 204);
    return response({ error: { message: `Unhandled ${method} ${path}` } }, 500);
  });
  return calls;
}

beforeEach(() => { window.matchMedia = vi.fn().mockReturnValue({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }); });
afterEach(() => vi.restoreAllMocks());

it("shows governed metadata and verifies without rendering a secret value", async () => {
  const calls = setup(); const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  expect(await screen.findByRole("heading", { name: "GitLab 制品读取" })).toBeInTheDocument();
  expect(screen.getAllByText("secret:gitlab/corp-reader")).toHaveLength(2);
  expect(screen.queryByText("top-secret-value")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: /在线验证/ }));
  await waitFor(() => expect(calls.some((call) => call.path.endsWith("/verify") && call.method === "POST")).toBe(true));
  expect(await screen.findByText("引用验证通过，密钥值未被返回")).toBeInTheDocument();
});

it("edits governance fields while keeping the reference value-only boundary explicit", async () => {
  const calls = setup(); const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  await screen.findByRole("heading", { name: "GitLab 制品读取" });
  await user.click(screen.getByRole("button", { name: /编\s*辑/ }));
  const dialog = screen.getByRole("dialog", { name: "编辑密钥引用" });
  const name = within(dialog).getByPlaceholderText("GitLab 制品读取凭据");
  await user.clear(name); await user.type(name, "GitLab 只读凭据");
  await user.click(within(dialog).getByRole("button", { name: /保\s*存/ }));
  await waitFor(() => expect(calls.some((call) => call.method === "PUT" && JSON.parse(call.body).name === "GitLab 只读凭据")).toBe(true));
  expect(within(dialog).queryByDisplayValue(/token|password|private-key/i)).not.toBeInTheDocument();
});
