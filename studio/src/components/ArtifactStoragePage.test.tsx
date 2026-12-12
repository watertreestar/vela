import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ArtifactStoragePage } from "./ArtifactStoragePage";
import type { ArtifactStorageSettings, JSONObject, SecretReference } from "../types/vela";

const settings: ArtifactStorageSettings = {
  backend: "s3",
  endpoint: "https://objects.example.test",
  bucket: "packaging-artifacts",
  publicUrl: "",
  region: "cn-test-1",
  useSSL: true,
  forcePathStyle: false,
  autoCreateBucket: false,
  credentialMode: "secret-refs",
  accessKeySecretRef: "secret:s3/access-key",
  secretKeySecretRef: "secret:s3/secret-key",
  sessionTokenSecretRef: "",
  archiveRetentionMode: "GOVERNANCE",
  archiveRetentionDays: 30,
  archiveLegalHold: false,
  origin: "managed",
};

const references: SecretReference[] = [
  { id: "s3-access", name: "S3 Access Key", secretRef: "secret:s3/access-key", status: "enabled" },
  { id: "s3-secret", name: "S3 Secret Key", secretRef: "secret:s3/secret-key", status: "enabled" },
];

interface RecordedCall {
  path: string;
  method: string;
  body: BodyInit | null | undefined;
}

function response(body: unknown, status = 200): Promise<Response> {
  return Promise.resolve(
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }),
  );
}

function setup(
  initialSettings: ArtifactStorageSettings = settings,
  testResult: JSONObject = { status: "ready", checkedAt: "2026-10-21T06:00:00Z" },
): RecordedCall[] {
  const calls: RecordedCall[] = [];
  globalThis.fetch = vi.fn<typeof fetch>((url, options = {}) => {
    const path = new URL(String(url), "http://localhost").pathname;
    const method = options.method || "GET";
    calls.push({ path, method, body: options.body });
    if (method === "GET" && ["/api/settings/artifact-storage", "/api/settings/component-storage"].includes(path)) return response(initialSettings);
    if (method === "GET" && path === "/api/secret-references") return response(references);
    if (method === "POST" && path === "/api/settings/artifact-storage/test") return response(testResult);
    if (method === "PUT" && ["/api/settings/artifact-storage", "/api/settings/component-storage"].includes(path)) {
      return response({ ...initialSettings, ...JSON.parse(String(options.body || "{}")), origin: "managed" });
    }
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

it("loads managed S3 settings and secret references without rendering raw credential inputs", async () => {
  setup();
  render(<ArtifactStoragePage canManage />);
  await userEvent.click(await screen.findByRole("button", { name: "编辑存储配置" }));

  expect(await screen.findByDisplayValue("https://objects.example.test")).toBeInTheDocument();
  expect(screen.getByDisplayValue("packaging-artifacts")).toBeInTheDocument();
  expect(screen.getByText("S3 Access Key · secret:s3/access-key")).toBeInTheDocument();
  expect(screen.queryByLabelText(/password|secret key value|access key value/i)).not.toBeInTheDocument();
  expect(screen.queryByDisplayValue(/top-secret|plaintext-credential/i)).not.toBeInTheDocument();
  expect(screen.getAllByText("GOVERNANCE").length).toBeGreaterThan(0);
  expect(screen.getByRole("spinbutton", { name: "归档保留天数" })).toHaveValue("30");
});

it("tests the current connection and saves it through the managed settings endpoints", async () => {
  const calls = setup();
  const user = userEvent.setup();
  render(<ArtifactStoragePage canManage />);
  await userEvent.click(await screen.findByRole("button", { name: "编辑存储配置" }));
  await screen.findByDisplayValue("https://objects.example.test");

  await user.click(screen.getByRole("button", { name: "测试连接" }));
  await waitFor(() => expect(calls.some((call) => call.path.endsWith("/test") && call.method === "POST")).toBe(true));
  expect(await screen.findByText(/连接可用：Endpoint、凭据、bucket 访问和 Object Lock 能力已验证/)).toBeInTheDocument();
  expect(screen.queryByRole("alert", { name: "连接可用" })).not.toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "保存并应用" }));
  await waitFor(() =>
    expect(calls.some((call) => call.path === "/api/settings/artifact-storage" && call.method === "PUT")).toBe(true),
  );
  const putCall = calls.find((call) => call.method === "PUT");
  const saved = JSON.parse(String(putCall?.body || "{}")) as Record<string, unknown>;
  expect(saved).toMatchObject({
    backend: "s3",
    credentialMode: "secret-refs",
    accessKeySecretRef: "secret:s3/access-key",
    archiveRetentionMode: "GOVERNANCE",
    archiveRetentionDays: 30,
  });
  expect(saved).not.toHaveProperty("origin");
});

it("keeps the form and mutation actions read-only without storage management permission", async () => {
  setup();
  render(<ArtifactStoragePage canManage={false} />);

  expect(await screen.findByText("当前为只读视图")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "测试连接" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "保存并应用" })).not.toBeInTheDocument();
  expect(screen.queryByDisplayValue("https://objects.example.test")).not.toBeInTheDocument();
});

it("shows a recoverable warning when the provider is reachable and apply may create the bucket", async () => {
  setup(
    { ...settings, autoCreateBucket: true },
    { status: "bucket_missing", bucketExists: false, canCreateOnApply: true, checkedAt: "2026-10-21T06:00:00Z" },
  );
  const user = userEvent.setup();
  render(<ArtifactStoragePage canManage />);
  await userEvent.click(await screen.findByRole("button", { name: "编辑存储配置" }));
  await screen.findByDisplayValue("https://objects.example.test");

  await user.click(screen.getByRole("button", { name: "测试连接" }));
  expect(await screen.findByText("连接可用，Bucket 尚不存在")).toBeInTheDocument();
  expect(screen.getByText(/保存配置时将按当前“自动创建 Bucket”策略创建它/)).toBeInTheDocument();
});

it("hides S3-only fields when the local development backend is selected", async () => {
  setup({ ...settings, backend: "local", endpoint: "", bucket: "", credentialMode: "bootstrap" });
  render(<ArtifactStoragePage canManage />);
  await userEvent.click(await screen.findByRole("button", { name: "编辑存储配置" }));

  expect(await screen.findByText("本地文件")).toBeInTheDocument();
  expect(screen.queryByPlaceholderText("https://objects.example.com")).not.toBeInTheDocument();
  expect(screen.queryByPlaceholderText("packaging-artifacts")).not.toBeInTheDocument();
});

it("keeps Astrum read-only and never exposes a token input", async () => {
  setup({ backend: "astrum", endpoint: "https://astrum.example.test", repository: "components", authMode: "bearer", secretRef: "secret:astrum/token" });
  render(<ArtifactStoragePage />);
  expect(await screen.findByText("https://astrum.example.test")).toBeInTheDocument();
  expect(screen.getByText("Astrum 制品仓不支持防篡改锁定（Object Lock）")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "保存并应用" })).not.toBeInTheDocument();
  expect(screen.queryByLabelText(/token value|password/i)).not.toBeInTheDocument();
});

it("rejects Astrum with retained WORM settings without silently discarding them", async () => {
  const calls = setup({ ...settings, backend: "astrum", repository: "outputs", authMode: "bearer", secretRef: "secret:astrum/token" });
  render(<ArtifactStoragePage canManage />);
  await userEvent.click(await screen.findByRole("button", { name: "编辑存储配置" }));
  await screen.findByDisplayValue("https://objects.example.test");
  expect(screen.getByRole("button", { name: "测试连接" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "保存并应用" })).toBeDisabled();
  expect(calls.some((call) => call.method === "PUT")).toBe(false);
});

it("saves independent Astrum input credentials without output or S3 fields", async () => {
  const calls = setup({ backend: "astrum", endpoint: "https://astrum.example.test", repository: "components", authMode: "basic", username: "reader", secretRef: "secret:astrum/input", allowedPrefix: "trusted" });
  const user = userEvent.setup();
  render(<ArtifactStoragePage canManage input />);
  await user.click(await screen.findByRole("button", { name: "编辑存储配置" }));
  await screen.findByDisplayValue("https://astrum.example.test");
  await user.click(screen.getByRole("button", { name: "保存并应用" }));
  expect(await screen.findByText("制品存储已热切换，无需重启")).toBeInTheDocument();
  const saved = JSON.parse(String(calls.find((call) => call.method === "PUT")?.body || "{}")) as Record<string, unknown>;
  expect(saved).toMatchObject({ backend: "astrum", repository: "components", secretRef: "secret:astrum/input", credentialMode: "", bucket: "", accessKeySecretRef: "", secretKeySecretRef: "", autoCreateBucket: false, archiveRetentionMode: "", archiveRetentionDays: 0 });
});
