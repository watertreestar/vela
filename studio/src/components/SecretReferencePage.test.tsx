import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { SecretReferencePage } from "./SecretReferencePage";
import type { SecretReference, SecretReferenceReadiness } from "../types/vela";

const reference: SecretReference = {
  id: "gitlab-reader",
  name: "GitLab 制品读取",
  secretRef: "secret:gitlab/corp-reader",
  purpose: "读取 Package",
  owner: "release-platform",
  status: "enabled",
  version: "v3",
  lastCheckAt: "2026-10-20T06:00:00Z",
  lastSuccessAt: "2026-10-20T06:00:00Z",
  createdAt: "2026-10-20T05:00:00Z",
  updatedAt: "2026-10-20T06:00:00Z",
};

interface RecordedCall {
  path: string;
  method: string;
  body: BodyInit | null | undefined;
}

interface SetupOptions {
  createStatus?: number;
  references?: SecretReference[];
  readiness?: SecretReferenceReadiness | null;
  verifyResponse?: Promise<Response> | null;
}

function response(body: unknown, status = 200): Promise<Response> {
  return Promise.resolve(
    new Response(status === 204 ? null : JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    }),
  );
}

function deferred<T = Response>(): { promise: Promise<T>; resolve: (value: T) => void } {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((complete) => {
    resolve = complete;
  });
  return { promise, resolve };
}

function setup({
  createStatus = 201,
  references = [reference],
  readiness = null,
  verifyResponse = null,
}: SetupOptions = {}): RecordedCall[] {
  const readinessState: SecretReferenceReadiness = readiness || {
    status: "ready",
    total: references.length,
    enabled: references.length,
    healthy: references.length,
    failing: 0,
    unchecked: 0,
    expiring: 0,
    expired: 0,
    stale: 0,
    inUse: references.length,
    unmanaged: 0,
    disabledInUse: 0,
    backendEnabled: true,
    inventoryComplete: true,
  };
  const calls: RecordedCall[] = [];
  globalThis.fetch = vi.fn<typeof fetch>((url, options = {}) => {
    const path = new URL(String(url), "http://localhost").pathname;
    const method = options.method || "GET";
    calls.push({ path, method, body: options.body });
    if (method === "GET" && path === "/api/secret-references") return response(references);
    if (method === "GET" && path.endsWith("/readiness")) return response(readinessState);
    if (method === "POST" && path.endsWith("/verify")) return verifyResponse || response(reference);
    if (method === "POST" && path === "/api/secret-references") {
      const input = JSON.parse(String(options.body || "{}")) as Partial<SecretReference>;
      if (createStatus === 409) {
        return response({ error: { code: "CONFLICT", message: "密钥引用 ID 已存在" } }, 409);
      }
      return response({ ...reference, ...input, id: input.id || "generated-reference" }, createStatus);
    }
    if (method === "PUT") {
      const input = JSON.parse(String(options.body || "{}")) as Partial<SecretReference>;
      return response({ ...reference, name: input.name });
    }
    if (method === "DELETE") return response(null, 204);
    return response({ error: { message: `Unhandled ${method} ${path}` } }, 500);
  });
  return calls;
}

beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation(
    (query: string): MediaQueryList => ({
      matches: false,
      media: query,
      onchange: null,
      addListener() {},
      removeListener() {},
      addEventListener() {},
      removeEventListener() {},
      dispatchEvent() {
        return false;
      },
    }),
  );
});
afterEach(() => vi.restoreAllMocks());

it("shows governed metadata in table and detail drawer and verifies without rendering a secret value", async () => {
  const calls = setup();
  const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  expect(await screen.findByText("GitLab 制品读取")).toBeInTheDocument();
  expect(screen.getByText("secret:gitlab/corp-reader")).toBeInTheDocument();
  expect(screen.queryByText("top-secret-value")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: /详\s*情/ }));
  const drawer = await screen.findByRole("dialog", { name: "GitLab 制品读取" });
  expect(within(drawer).getByText("secret:gitlab/corp-reader")).toBeInTheDocument();
  await user.click(within(drawer).getByRole("button", { name: /在线验证/ }));
  await waitFor(() => expect(calls.some((call) => call.path.endsWith("/verify") && call.method === "POST")).toBe(true));
  expect(await screen.findByText("引用验证通过，密钥值未被返回")).toBeInTheDocument();
});

it("edits governance fields via modal while keeping the reference value-only boundary explicit", async () => {
  const calls = setup();
  const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  await screen.findByText("GitLab 制品读取");
  await user.click(screen.getByRole("button", { name: /编\s*辑/ }));
  const dialog = screen.getByRole("dialog", { name: "编辑密钥引用" });
  const name = within(dialog).getByPlaceholderText("GitLab 制品读取凭据");
  await user.clear(name);
  await user.type(name, "GitLab 只读凭据");
  await user.click(within(dialog).getByRole("button", { name: /保\s*存/ }));
  await waitFor(() =>
    expect(
      calls.some(
        (call) =>
          call.method === "PUT" && (JSON.parse(String(call.body || "{}")) as Partial<SecretReference>).name === "GitLab 只读凭据",
      ),
    ).toBe(true),
  );
  expect(await screen.findByText("密钥引用已更新")).toBeInTheDocument();
  expect(within(dialog).queryByDisplayValue(/token|password|private-key/i)).not.toBeInTheDocument();
});

it("formats UTC instants as local datetime values using the date timezone offset", async () => {
  vi.spyOn(Date.prototype, "getTimezoneOffset").mockReturnValue(-8 * 60);
  setup({ references: [{ ...reference, rotatedAt: "2026-10-20T06:30:00.000Z", expiresAt: "2026-10-21T07:45:00.000Z" }] });
  const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  await screen.findByText("GitLab 制品读取");
  await user.click(screen.getByRole("button", { name: /编\s*辑/ }));

  const dialog = screen.getByRole("dialog", { name: "编辑密钥引用" });
  expect(within(dialog).getByDisplayValue("2026-10-20T14:30")).toBeInTheDocument();
  expect(within(dialog).getByDisplayValue("2026-10-21T15:45")).toBeInTheDocument();
});

it("round-trips unchanged datetime-local values back to the same UTC instants", async () => {
  const rotatedAt = "2026-10-20T06:30:00.000Z";
  const expiresAt = "2026-10-21T07:45:00.000Z";
  const calls = setup({ references: [{ ...reference, rotatedAt, expiresAt }] });
  const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  await screen.findByText("GitLab 制品读取");
  await user.click(screen.getByRole("button", { name: /编\s*辑/ }));
  await user.click(within(screen.getByRole("dialog", { name: "编辑密钥引用" })).getByRole("button", { name: /保\s*存/ }));

  await waitFor(() => expect(calls.some((call) => call.method === "PUT")).toBe(true));
  const putCall = calls.find((call) => call.method === "PUT");
  const payload = JSON.parse(String(putCall?.body || "{}")) as Partial<SecretReference>;
  expect(payload.rotatedAt).toBe(rotatedAt);
  expect(payload.expiresAt).toBe(expiresAt);
});

it("keeps the custom ID field visible and always creates in create mode", async () => {
  const calls = setup();
  const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  await screen.findByText("GitLab 制品读取");
  await user.click(screen.getByRole("button", { name: /新建密钥引用/ }));

  const dialog = screen.getByRole("dialog", { name: "新建密钥引用" });
  const id = within(dialog).getByPlaceholderText("gitlab-reader");
  await user.type(id, "gitlab-reader");
  expect(id).toBeVisible();
  expect(id).toHaveValue("gitlab-reader");
  await user.type(within(dialog).getByPlaceholderText("GitLab 制品读取凭据"), "新凭据");
  await user.type(within(dialog).getByPlaceholderText("secret:gitlab/corp-reader"), "secret:gitlab/new-reader");
  await user.click(within(dialog).getByRole("button", { name: /保\s*存/ }));

  await waitFor(() =>
    expect(
      calls.some(
        (call) =>
          call.method === "POST" &&
          call.path === "/api/secret-references" &&
          (JSON.parse(String(call.body || "{}")) as Partial<SecretReference>).id === "gitlab-reader",
      ),
    ).toBe(true),
  );
  expect(calls.some((call) => call.method === "PUT")).toBe(false);
  expect(await screen.findByText("密钥引用已创建")).toBeInTheDocument();
});

it("submits a duplicate selected ID as create and surfaces the conflict", async () => {
  const calls = setup({ createStatus: 409 });
  const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  await screen.findByText("GitLab 制品读取");
  await user.click(screen.getByRole("button", { name: /新建密钥引用/ }));

  const dialog = screen.getByRole("dialog", { name: "新建密钥引用" });
  await user.type(within(dialog).getByPlaceholderText("gitlab-reader"), reference.id);
  await user.type(within(dialog).getByPlaceholderText("GitLab 制品读取凭据"), "重复凭据");
  await user.type(within(dialog).getByPlaceholderText("secret:gitlab/corp-reader"), "secret:gitlab/duplicate");
  await user.click(within(dialog).getByRole("button", { name: /保\s*存/ }));

  expect(await screen.findByText("密钥引用 ID 已存在")).toBeInTheDocument();
  expect(screen.getByRole("dialog", { name: "新建密钥引用" })).toBeInTheDocument();
  expect(calls.some((call) => call.method === "POST" && call.path === "/api/secret-references")).toBe(true);
  expect(calls.some((call) => call.method === "PUT")).toBe(false);
});

it("disables management and verification actions without permission", async () => {
  setup();
  render(<SecretReferencePage canManage={false} canVerify={false} />);
  await screen.findByText("GitLab 制品读取");

  expect(screen.getByRole("button", { name: /新建密钥引用/ })).toBeDisabled();
  expect(screen.getByRole("button", { name: /验\s*证/ })).toBeDisabled();
  expect(screen.getByRole("button", { name: /编\s*辑/ })).toBeDisabled();
  expect(screen.getByRole("button", { name: /删\s*除/ })).toBeDisabled();
});

it("explains governance readiness and marks stale verification as needing recheck", async () => {
  const staleReference: SecretReference = {
    ...reference,
    lastCheckAt: new Date(Date.now() - 8 * 24 * 60 * 60 * 1000).toISOString(),
    lastSuccessAt: new Date(Date.now() - 8 * 24 * 60 * 60 * 1000).toISOString(),
  };
  setup({
    references: [staleReference],
    readiness: {
      status: "not_ready",
      total: 1,
      enabled: 1,
      healthy: 0,
      failing: 0,
      unchecked: 0,
      expiring: 0,
      expired: 0,
      stale: 1,
      inUse: 3,
      unmanaged: 1,
      disabledInUse: 1,
      backendEnabled: false,
      inventoryComplete: false,
    },
  });
  render(<SecretReferencePage canManage canVerify />);

  expect((await screen.findAllByText("未就绪")).length).toBeGreaterThan(0);
  expect(screen.getByText("解析后端未启用")).toBeInTheDocument();
  expect(screen.getByText("使用清单盘点不完整")).toBeInTheDocument();
  expect(screen.getByText("未登记且使用中 1")).toBeInTheDocument();
  expect(screen.getByText("已停用但使用中 1")).toBeInTheDocument();
  expect(screen.getByText("待复验 1")).toBeInTheDocument();
  expect(screen.getByText("1 / 3")).toBeInTheDocument();
  expect(screen.getByText("待复验")).toBeInTheDocument();
  expect(screen.queryByText("可用", { selector: ".ant-tag" })).not.toBeInTheDocument();
});

it("keeps the user's current drawer selection when verification refresh completes", async () => {
  const verification = deferred();
  const databaseReference: SecretReference = {
    ...reference,
    id: "database-reader",
    name: "数据库凭据",
    secretRef: "secret:database/reader",
  };
  setup({ references: [reference, databaseReference], verifyResponse: verification.promise });
  const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  await screen.findByText("GitLab 制品读取");

  const detailButtons = screen.getAllByRole("button", { name: /详\s*情/ });
  const verifyButtons = screen.getAllByRole("button", { name: /验\s*证/ });
  await user.click(verifyButtons[0]!);
  await user.click(detailButtons[1]!);
  expect(await screen.findByRole("dialog", { name: "数据库凭据" })).toBeInTheDocument();
  verification.resolve(
    new Response(JSON.stringify(reference), { status: 200, headers: { "Content-Type": "application/json" } }),
  );

  expect(await screen.findByText("引用验证通过，密钥值未被返回")).toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole("dialog", { name: "数据库凭据" })).toBeInTheDocument());
});

it("ignores an older refresh response that finishes after the latest refresh", async () => {
  const oldList = deferred();
  const oldReadiness = deferred();
  const latestList = deferred();
  const latestReadiness = deferred();
  let listCalls = 0;
  let readinessCalls = 0;
  globalThis.fetch = vi.fn<typeof fetch>((url) => {
    const path = new URL(String(url), "http://localhost").pathname;
    if (path === "/api/secret-references") {
      listCalls += 1;
      if (listCalls === 1) return response([reference]);
      return listCalls === 2 ? oldList.promise : latestList.promise;
    }
    if (path.endsWith("/readiness")) {
      readinessCalls += 1;
      if (readinessCalls === 1) {
        return response({ status: "ready", enabled: 1, healthy: 1, inUse: 1, backendEnabled: true, inventoryComplete: true });
      }
      return readinessCalls === 2 ? oldReadiness.promise : latestReadiness.promise;
    }
    return response({ error: { message: "unexpected request" } }, 500);
  });
  const user = userEvent.setup();
  render(<SecretReferencePage canManage canVerify />);
  await screen.findByText("GitLab 制品读取");
  const refresh = screen.getByRole("button", { name: /刷新/ });
  await user.click(refresh);
  await user.click(refresh);

  const latestReference: SecretReference = { ...reference, name: "最新记录" };
  await act(async () => {
    latestList.resolve(
      new Response(JSON.stringify([latestReference]), { status: 200, headers: { "Content-Type": "application/json" } }),
    );
    latestReadiness.resolve(
      new Response(
        JSON.stringify({ status: "ready", enabled: 1, healthy: 1, inUse: 1, backendEnabled: true, inventoryComplete: true }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );
  });
  expect(await screen.findByText("最新记录")).toBeInTheDocument();

  await act(async () => {
    oldList.resolve(
      new Response(JSON.stringify([{ ...reference, name: "过期响应" }]), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    oldReadiness.resolve(
      new Response(
        JSON.stringify({ status: "not_ready", enabled: 0, healthy: 0, inUse: 0, backendEnabled: false, inventoryComplete: false }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );
  });
  expect(screen.getByText("最新记录")).toBeInTheDocument();
  expect(screen.queryByText("过期响应")).not.toBeInTheDocument();
});
