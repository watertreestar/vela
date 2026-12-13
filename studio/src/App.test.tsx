import { StrictMode } from "react";
import { render, screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App, { GuardedButton, apiEnvironmentLabel, permissionDeniedTip } from "./App";
import type { BuildRecord, Product, RunnerStatus } from "./types/vela";

type UserEventInstance = ReturnType<typeof userEvent.setup>;

interface MockBuild extends BuildRecord {
  buildLock: NonNullable<BuildRecord["buildLock"]> & {
    components: Array<{ id: string; version: string; uri: string; sha256?: string }>;
  };
}

interface MockCall {
  path: string;
  method: string;
  body: BodyInit | null | undefined;
}

interface MockApiState {
  builds: MockBuild[];
  product: Product;
  calls: MockCall[];
  detailDelays: Record<string, Promise<void> | undefined>;
  dryRunResult: { valid: boolean; errors: string[]; buildLock?: MockBuild["buildLock"] };
  auditError: Record<string, unknown> | null;
  runners: RunnerStatus[];
  notifications: Array<{ id: string; title: string; buildId: string }>;
  overlays: {
    profiles: Array<{ name: string; kind: string; data: Record<string, unknown> }>;
    customers: Array<{ name: string; kind: string; data: Record<string, unknown> }>;
  };
  fetchMock: ReturnType<typeof vi.fn<typeof fetch>>;
}

const product: Product = {
  id: "lsap",
  name: "智能定位平台",
  targets: ["linux", "windows"],
  targetConfig: {
    linux: { installDir: "/opt/lsap", packageName: "lsap-linux-x86_64" },
    windows: { installDir: "C:\\Program Files\\LSAP", packageName: "lsap-windows-x64-setup" },
  },
  profiles: ["qa", "prod"],
  versions: ["latest", "1.0.0"],
  components: [{ id: "guard", required: true, source: { kind: "artifact-repository", repository: "s3", path: "guard/{{version}}/guard.tar.gz" } }],
  workloads: [{ id: "location-guard", component: "guard", module: "map", runtime: "docker", docker: { image: "registry.local/guard:{{version}}", ports: ["{{ports.web}}:8080"] } }],
  config: { ports: { web: 48000 }, customer: { name: "默认客户", license: "community" }, database: { passwordPolicy: "strong" }, modules: { map: true } },
};

const lock: MockBuild["buildLock"] = {
  buildId: "build-pending",
  productId: "lsap",
  target: "linux",
  profile: "qa",
  version: "latest",
  config: product.config,
  components: [{ id: "guard", version: "1.0.0", uri: "s3://guard/1.0.0.tar.gz", sha256: "abc" }],
  workloads: product.workloads,
};

const initialBuilds: MockBuild[] = [
  { ...lock, kind: "candidate", qaQualification: { status: "unverified" }, id: "build-pending", productId: "lsap", target: "linux", profile: "qa", version: "latest", status: "pending_approval", finalConfig: product.config, buildLock: lock, updatedAt: "2026-05-28T06:00:00Z", logs: [] },
  { ...lock, kind: "candidate", qaQualification: { status: "unverified" }, id: "build-success", productId: "lsap", target: "windows", profile: "prod", version: "1.0.0", status: "succeeded", artifactUri: "s3://artifacts/setup.exe", finalConfig: product.config, buildLock: { ...lock, buildId: "build-success", version: "1.0.0" }, updatedAt: "2026-05-28T06:10:00Z", logs: [] },
  { ...lock, kind: "candidate", qaQualification: { status: "release_eligible", eligibleChannels: ["stable"], summary: "QA 通过" }, id: "build-gated", productId: "lsap", target: "linux", profile: "qa", version: "latest", status: "succeeded", artifactUri: "s3://artifacts/latest.tar.gz", finalConfig: product.config, buildLock: { ...lock, buildId: "build-gated", version: "latest", components: [{ id: "guard", version: "latest", uri: "s3://guard/latest/*.tar.gz" }] }, updatedAt: "2026-05-28T06:20:00Z", logs: [] },
];

const response = (body: unknown, status = 200): Promise<Response> =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));

function release(build: MockBuild) {
  const ready =
    build.status === "succeeded" && build.qaQualification?.status === "release_eligible" &&
    build.version !== "latest" &&
    !build.buildLock.components.some((c) => c.version === "latest" || Boolean(c.uri?.includes("*")));
  return {
    ...build,
    releaseCheckSummary: {
      releaseReady: ready,
      blockingCount: ready ? 0 : 1,
      firstBlockedTitle: ready ? "" : "版本必须固定",
      firstBlockedReason: ready
        ? ""
        : build.qaQualification?.status === "release_eligible"
          ? "版本仍为 latest，不能发布 Release。"
          : "尚未进入 Release 阶段。",
    },
  };
}

function setupApi(): MockApiState {
  const fetchMock = vi.fn<typeof fetch>(async (url, options = {}) => {
    const parsed = new URL(String(url), "http://localhost:8080");
    const path = parsed.pathname;
    const method = options.method || "GET";
    state.calls.push({ path, method, body: options.body });
    if (method === "GET" && path === "/api/health") return response({ status: "ok" });
    if (method === "GET" && path === "/api/products") return response([state.product]);
    if (method === "GET" && path === "/api/builds") return response(state.builds.map(release));
    if (method === "GET" && path === "/api/uploads") return response([{ id: "expired", fileName: "expired.tar.gz", retentionStatus: "expired", downloadPolicy: "platform" }]);
    if (method === "GET" && path === "/api/runners") return response(state.runners);
    if (method === "GET" && path === "/api/notifications") return response(state.notifications);
    if (method === "GET" && path === "/api/products/lsap/manifest") return response(state.product);
    if (method === "POST" && path === "/api/products") {
      const payload = JSON.parse(String(options.body || "{}")) as { id: string; name: string; description?: string; targets?: string[]; profiles?: string[]; versions?: string[] };
      const createdProduct: Product = {
        ...product,
        id: payload.id,
        name: payload.name,
        description: payload.description || "",
        targets: payload.targets || product.targets,
        profiles: payload.profiles || product.profiles,
        versions: payload.versions || product.versions,
      };
      return response(createdProduct, 201);
    }
    if (method === "GET" && path === "/api/products/edge-gw/manifest") {
      return response({ ...product, id: "edge-gw", name: "边缘网关" });
    }
    if (method === "GET" && path.endsWith("/manifest/revisions")) return response([]);
    if (method === "GET" && path.endsWith("/overlays/profiles")) return response(state.overlays.profiles);
    if (method === "GET" && path.endsWith("/overlays/customers")) return response([]);
    if (method === "GET" && /\/overlays\/profiles\/qa$/.test(path)) return response(state.overlays.profiles[0]);
    if (method === "PUT" && path === "/api/products/lsap/manifest") return response(product);
    if (method === "POST" && path.endsWith("/manifest/dry-run")) return response(state.dryRunResult);
    if (method === "PUT" && path.includes("/overlays/")) return response({});
    if (method === "POST" && path === "/api/builds") {
      const payload = JSON.parse(String(options.body || "{}")) as { customer?: string; configOverrides?: Record<string, unknown> };
      const created: MockBuild = {
        ...initialBuilds[0],
        id: "build-created",
        status: state.product.candidateApprovalRequired ? "pending_approval" : "queued",
        customer: payload.customer,
        finalConfig: payload.configOverrides,
        buildLock: { ...lock, buildId: "build-created", config: payload.configOverrides },
      };
      state.builds.unshift(created);
      return response(release(created), 202);
    }
    const qualificationMatch = path.match(/^\/api\/builds\/([^/]+)\/qa-qualification$/);
    if (method === "PUT" && qualificationMatch) {
      const build = state.builds.find((entry) => entry.id === qualificationMatch[1]);
      if (!build) return response({ error: "Unknown build" }, 404);
      build.qaQualification = JSON.parse(String(options.body || "{}")) as NonNullable<BuildRecord["qaQualification"]>;
      return response(release(build));
    }
    const match = path.match(/^\/api\/builds\/([^/]+)\/(approve|reject|cancel|logs|lock|execution-graph|release-check|reproducibility-report)$/);
    if (match) {
      const [, id, action] = match;
      const build = state.builds.find((b) => b.id === id);
      if (!build) return response({ error: `Unknown build ${id}` }, 404);
      if (["logs", "lock", "execution-graph", "release-check", "reproducibility-report"].includes(action) && state.detailDelays[id]) {
        await state.detailDelays[id];
      }
      if (action === "logs") return response([{ message: `log ${id}` }]);
      if (action === "lock") return response(build.buildLock);
      if (action === "execution-graph") {
        return response({
          schemaVersion: "vela.execution-graph/v1",
          buildId: id,
          nodes: [{ id: "request", title: "发起构建", status: "succeeded", summary: "BuildLock 已生成。" }],
          edges: [],
        });
      }
      if (action === "reproducibility-report") return response({ reproducible: true });
      if (action === "release-check") {
        const ready = release(build).releaseCheckSummary.releaseReady;
        return response({
          releaseReady: ready,
          checks: ready
            ? []
            : [
                {
                  id: build.qaQualification?.status === "release_eligible" ? "release.fixed-version" : "release.qa-eligible",
                  stage: "release",
                  status: "blocked",
                  title: "版本必须固定",
                  reason: build.qaQualification?.status === "release_eligible" ? "版本仍为 latest，不能发布 Release。" : "尚未进入 Release 阶段。",
                },
              ],
        });
      }
      const statusMap: Record<string, string> = {
        approve: "queued",
        reject: "rejected",
        cancel: "canceled",
      };
      Object.assign(build, { status: statusMap[action] });
      return response(release(build));
    }
    if (method === "POST" && path.includes("/notifications/") && path.endsWith("/read")) return response({});
    if (method === "POST" && path.endsWith("/notifications/read-all")) return response([]);
    if (method === "GET" && path === "/api/audit-events") {
      return state.auditError
        ? response({ error: state.auditError }, 503)
        : response([
            {
              id: "audit-1",
              time: "2026-05-28T06:00:00Z",
              action: "build.create",
              actorId: "operator-7",
              actorRole: "operator",
              resourceType: "build",
              resourceId: "build-pending",
              status: "success",
              summary: "创建 Preview 构建",
              requestId: "req-1",
              correlationId: "corr-1",
            },
          ]);
    }
    if (method === "GET" && path === "/api/settings/artifact-storage") {
      return response({
        backend: "s3",
        endpoint: "https://objects.example.test",
        bucket: "packaging-artifacts",
        region: "",
        useSSL: true,
        forcePathStyle: false,
        autoCreateBucket: false,
        credentialMode: "iam",
        origin: "managed",
      });
    }
    if (method === "GET" && path === "/api/settings/notification-routing") return response({ enabled: false, routes: [], origin: "bootstrap" });
    if (method === "GET" && /\/api\/builds\/[^/]+\/automation-runs$/.test(path)) return response({ buildId: "build-test", workflowVersion: 0, nodes: [] });
    if (method === "POST" && /\/api\/builds\/[^/]+\/automation-runs\/[^/]+\/execute$/.test(path)) return response({ id: "delivery-test", status: "queued" }, 202);
    if (method === "GET" && path === "/api/automation-workflow") return response({ version: 1, nodes: [], edges: [], origin: "bootstrap" });
    if (method === "PUT" && path === "/api/automation-workflow") return response({ ...JSON.parse(String(options.body || "{}")), version: 1, origin: "managed" });
    if (method === "PUT" && path === "/api/settings/notification-routing") return response(JSON.parse(String(options.body || "{}")));
    if (method === "GET" && path === "/api/notification-deliveries") return response([]);
    if (method === "POST" && /\/api\/notification-deliveries\/[^/]+\/retry$/.test(path)) return response({ id: "delivery-test", status: "retrying" }, 202);
    if (method === "GET" && path === "/api/secret-references") return response([]);
    if (method === "GET" && path.endsWith("/archive")) return response({ events: [] });
    return response({ error: `Unhandled ${method} ${path}` }, 500);
  });

  const state: MockApiState = {
    builds: initialBuilds.map((b) => structuredClone(b)),
    product: structuredClone(product),
    calls: [],
    detailDelays: {},
    dryRunResult: { valid: true, errors: [], buildLock: lock },
    auditError: null,
    runners: [],
    notifications: [{ id: "notice-1", title: "Preview 已生成", buildId: "build-success" }],
    overlays: { profiles: [{ name: "qa", kind: "profiles", data: { enabled: true } }], customers: [] },
    fetchMock,
  };
  globalThis.fetch = fetchMock;
  return state;
}

async function open(user: UserEventInstance, name: string): Promise<void> {
  const routes: Record<string, { menu: string; tab?: string; button?: string }> = {
    构建记录: { menu: "安装包构建" },
    发起构建: { menu: "安装包构建", button: "发起构建" },
    日志与锁定: { menu: "安装包构建", tab: "日志与锁定" },
    组件与存储: { menu: "制品管理" },
    制品上传: { menu: "制品管理", tab: "手动上传" },
    镜像仓库: { menu: "仓库设置", tab: "镜像仓库" },
    覆盖配置: { menu: "产品配置", tab: "覆盖配置" },
    Runner: { menu: "执行与自动化" },
    交付工作流: { menu: "执行与自动化", tab: "交付工作流" },
    通知路由: { menu: "执行与自动化", tab: "通知路由" },
    用户管理: { menu: "账号与安全", tab: "用户管理" },
    密钥引用: { menu: "账号与安全", tab: "密钥引用" },
    安全设置: { menu: "账号与安全", tab: "认证与密钥后端" },
    审计: { menu: "审计日志" },
  };
  const target = routes[name];
  if (!target) {
    await user.click(await screen.findByRole("menuitem", { name: `导航：${name}` }));
    return;
  }
  await user.click(await screen.findByRole("menuitem", { name: `导航：${target.menu}` }));
  if (target.tab) {
    await user.click(await screen.findByRole("tab", { name: target.tab }));
  }
  if (target.button) {
    await user.click(await screen.findByRole("button", { name: new RegExp(target.button) }));
  }
}

async function action(user: UserEventInstance, buildId: string, label: string): Promise<void> {
  const row = screen.getByRole("row", { name: new RegExp(buildId) });
  await user.click(within(row).getByRole("button", { name: /操\s*作/ }));
  await user.click(await screen.findByRole("menuitem", { name: label }));
}

async function continueBuild(user: UserEventInstance, count = 1): Promise<void> {
  for (let index = 0; index < count; index += 1) {
    await user.click(await screen.findByRole("button", { name: "下一步" }));
  }
}

beforeEach(() => {
  window.history.replaceState({}, "", "/overview");
  localStorage.clear();
  sessionStorage.clear();
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    media: "",
    onchange: null,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent: () => false,
  }) as unknown as typeof window.matchMedia;
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  setupApi();
});

afterEach(() => vi.restoreAllMocks());

describe("AntD 控制台业务合约", () => {
  it("使用 mock API 渲染初始总览和核心指标", async () => {
    render(<App />);
    expect(await screen.findByRole("heading", { name: "总览" })).toBeInTheDocument();
    expect(screen.getByText("产品定义")).toBeInTheDocument();
    expect(screen.getByText("待 QA 验收")).toBeInTheDocument();
    expect(screen.getAllByText(/发布阻塞/).length).toBeGreaterThan(0);
  });

  it("completes OIDC once under StrictMode and loads protected data after login", async () => {
    const state = setupApi();
    window.sessionStorage.setItem("packaging.oidc.state", "login-state");
    window.sessionStorage.setItem("packaging.oidc.codeVerifier", "login-verifier");
    window.history.replaceState({}, "", "/overview?code=login-code&state=login-state");
    const exchanges: RequestInit[] = [];
    globalThis.fetch = vi.fn<typeof fetch>(async (url, options = {}) => {
      const path = new URL(String(url), "http://localhost:8080").pathname;
      if (path === "/api/auth/config") {
        return response({ enabled: true, brokerUrl: "/api/auth/oidc/token", clientId: "studio", responseType: "code" });
      }
      if (path === "/api/auth/oidc/token") {
        exchanges.push(options);
        return exchanges.length === 1
          ? response({ token: "oidc-session", role: "qa" })
          : response({ error: { message: "OIDC code already used" } }, 502);
      }
      if (path !== "/api/health" && new Headers(options.headers).get("Authorization") !== "Bearer oidc-session") {
        return response({ error: { message: "Authentication required" } }, 401);
      }
      return state.fetchMock(url, options);
    });

    render(<StrictMode><App /></StrictMode>);

    expect(await screen.findByText("OIDC 登录成功")).toBeInTheDocument();
    expect(exchanges).toHaveLength(1);
    expect(screen.getByRole("button", { name: "认证与角色" })).toHaveTextContent("qa 角色");
    expect(await screen.findByRole("row", { name: /build-pending/ })).toBeInTheDocument();
    expect(window.location.search).toBe("");
    expect(screen.queryByText("OIDC code already used")).not.toBeInTheDocument();
    expect(screen.queryByText("Authentication required")).not.toBeInTheDocument();
  });

  it("折叠侧栏仍通过状态提示说明 API 可达范围", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    const footer = document.querySelector(".vela-sider-footer");
    expect(footer).not.toBeNull();
    if (footer) await user.hover(footer);
    expect(await screen.findByText(/仅表示服务健康检查接口可达/)).toBeInTheDocument();
  });

  it("桌面侧栏默认使用窄轨道并记住展开选择", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    const expand = screen.getByRole("button", { name: "展开导航" });
    expect(expand).toHaveAttribute("aria-expanded", "false");
    await user.click(expand);
    expect(screen.getByRole("button", { name: "折叠导航" })).toHaveAttribute("aria-expanded", "true");
    expect(localStorage.getItem("packaging.sidebarCollapsed")).toBe("false");
  });

  it("通过 AntD menuitem 导航到构建记录", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "构建记录");
    expect(screen.getByRole("heading", { name: "安装包构建" })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /build-pending/ })).toBeInTheDocument();
    expect(window.location.pathname).toBe("/builds");
  });

  it("从 URL 恢复搜索、构建筛选、详情 ID 和标签页", async () => {
    window.history.replaceState({}, "", "/builds?q=gated&filter=blocked&build=build-gated&tab=release");
    render(<App />);
    expect(await screen.findByRole("heading", { name: "安装包构建" })).toBeInTheDocument();
    expect(screen.getByLabelText("搜索构建 ID、产品、状态")).toHaveValue("gated");
    expect(screen.getByRole("button", { name: /发布阻塞 2/ })).toHaveAttribute("aria-pressed", "true");
    const drawer = await screen.findByRole("dialog", { name: "构建详情" });
    expect(within(drawer).getByRole("tab", { name: "发布门禁" })).toHaveAttribute("aria-selected", "true");
  });

  it.each([false, true])("发起构建提交完整 configOverrides payload，candidateApprovalRequired=%s", async (candidateApprovalRequired) => {
    const state = setupApi();
    state.product.candidateApprovalRequired = candidateApprovalRequired;
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "发起构建");
    await user.type(screen.getByPlaceholderText("可选，例如 city-bank"), "city-bank");
    await continueBuild(user);
    await user.click(screen.getByRole("button", { name: /调整安装参数/ }));
    const port = screen.getByRole("spinbutton");
    await user.clear(port);
    await user.type(port, "49100");
    await continueBuild(user);
    await user.click(screen.getByRole("button", { name: "发起候选构建" }));
    await waitFor(() => expect(state.calls.find((c) => c.path === "/api/builds" && c.method === "POST")).toBeTruthy());
    const call = state.calls.find((c) => c.path === "/api/builds" && c.method === "POST");
    const body = JSON.parse(String(call?.body || "{}")) as Record<string, unknown>;
    expect(body).toMatchObject({
      customer: "city-bank",
      componentOverrides: {},
      configOverrides: { ports: { web: 49100 }, installDir: "/opt/lsap", modules: { map: true } },
    });
    expect(state.builds.find((build) => build.id === "build-created")).toMatchObject({ kind: "candidate", status: candidateApprovalRequired ? "pending_approval" : "queued", qaQualification: { status: "unverified" } });
  }, 15000);

  it("拒绝非法端口且不发起构建", async () => {
    const state = setupApi();
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "发起构建");
    await continueBuild(user);
    await user.click(screen.getByRole("button", { name: /调整安装参数/ }));
    const port = screen.getByRole("spinbutton");
    await user.clear(port);
    await user.type(port, "70000");
    await user.click(screen.getByRole("button", { name: "下一步" }));
    expect(await screen.findByText(/1–65535 范围内的 Web 端口/)).toBeInTheDocument();
    expect(state.calls.filter((c) => c.path === "/api/builds" && c.method === "POST")).toHaveLength(0);
  });

  it("固定链接组件覆盖与 Windows 目标保持在主表单中", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "发起构建");
    expect(screen.queryByLabelText("BuildLock 实时蓝图")).not.toBeInTheDocument();
    const windowsLabel = screen.getByText("Windows 安装包").closest("label");
    expect(windowsLabel).not.toBeNull();
    if (windowsLabel) await user.click(windowsLabel);
    await continueBuild(user);
    await user.click(screen.getAllByRole("button", { name: /更\s*换/ })[0]!);
    await user.click(screen.getByRole("combobox", { name: "guard 来源" }));
    await user.click(await screen.findByText("固定链接", { selector: ".ant-select-item-option-content" }));
    const url = screen.getByPlaceholderText("https://downloads.example.com/component.tar.gz");
    await user.type(url, "https://downloads.example.com/guard.zip");
    expect(url).toHaveValue("https://downloads.example.com/guard.zip");
    await user.click(screen.getByRole("button", { name: /调整安装参数/ }));
    expect(screen.getByDisplayValue("C:\\Program Files\\LSAP")).toBeInTheDocument();
  });

  it.each(["qa", "admin"])("%s 可通过 QA 表单验收成功候选，审批仍独立", async (role) => {
    const state = setupApi();
    // rc-util reuses "test-id" in tests; collapsed menu tooltip IDs then shadow the drawer title.
    localStorage.setItem("packaging.sidebarCollapsed", "false");
    localStorage.setItem("packaging.auth", JSON.stringify({ token: `${role}-test`, role }));
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "构建记录");
    if (role === "admin") {
      await action(user, "build-pending", "审批通过");
      expect(await screen.findByText("排队中")).toBeInTheDocument();
    }
    await user.click(screen.getByRole("button", { name: "build-success" }));
    const drawer = await screen.findByRole("dialog", { name: "构建详情" });
    await user.click(within(drawer).getByRole("tab", { name: "发布门禁" }));
    expect(within(drawer).queryByRole("button", { name: "确认提交" })).not.toBeInTheDocument();
    await user.click(await within(drawer).findByRole("button", { name: "填写验收" }));
    await user.click(within(within(drawer).getByRole("region", { name: "QA 验收" })).getByText("通过"));
    expect(within(drawer).getByRole("checkbox", { name: "Stable" })).toBeChecked();
    await user.click(within(drawer).getByText("补充测试报告和已知问题"));
    await user.type(within(drawer).getByLabelText("测试摘要"), "Windows 安装与回归通过");
    await user.type(within(drawer).getByLabelText("测试报告 URL"), "https://qa.example.test/report");
    await user.type(within(drawer).getByLabelText("已知问题"), "无");
    await user.click(within(drawer).getByRole("button", { name: "下一步" }));
    await user.click(await within(drawer).findByRole("button", { name: "确认提交" }));
    await waitFor(() => expect(state.calls.some((call) => call.path === "/api/builds/build-success/qa-qualification" && call.method === "PUT")).toBe(true));
    const call = state.calls.find((entry) => entry.path === "/api/builds/build-success/qa-qualification" && entry.method === "PUT");
    expect(JSON.parse(String(call?.body))).toEqual({ status: "release_eligible", eligibleChannels: ["stable"], summary: "Windows 安装与回归通过", testReportUrl: "https://qa.example.test/report", knownIssues: "无" });
    expect(state.builds.find((build) => build.id === "build-success")).toMatchObject({ status: "succeeded", qaQualification: { status: "release_eligible" } });
    expect(state.calls.some((entry) => /\/(validate-preview|publish)$/.test(entry.path))).toBe(false);
    expect(within(drawer).queryByRole("button", { name: "验证 Preview" })).not.toBeInTheDocument();
    expect(within(drawer).queryByRole("button", { name: "发布 Release" })).not.toBeInTheDocument();
  });

  it("在构建详情内完成主操作并保持当前上下文", async () => {
    localStorage.setItem("packaging.sidebarCollapsed", "false");
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "构建记录");
    const row = await screen.findByRole("row", { name: /build-pending/ });
    await user.click(within(row).getByRole("button", { name: "build-pending" }));
    const drawer = await screen.findByRole("dialog", { name: "构建详情" });
    expect(await within(drawer).findByText("核对锁定输入并决定是否进入队列")).toBeInTheDocument();
    await user.click(within(drawer).getByRole("button", { name: "审批通过" }));
    expect(await within(drawer).findByText("构建已进入执行队列")).toBeInTheDocument();
    expect(within(drawer).getByText("排队中")).toBeInTheDocument();
  });

  it("详情中就地解释 Release 阻塞且不提供旧发布操作", async () => {
    localStorage.setItem("packaging.sidebarCollapsed", "false");
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "构建记录");
    const row = await screen.findByRole("row", { name: /build-gated/ });
    await user.click(within(row).getByRole("button", { name: "build-gated" }));
    const drawer = await screen.findByRole("dialog", { name: "构建详情" });
    expect(await within(drawer).findByText("Release 需要固定版本，不能使用 latest")).toBeInTheDocument();
    expect(within(drawer).queryByRole("button", { name: "发布 Release" })).not.toBeInTheDocument();
  });

  it("切换详情时清空上一构建数据并展示加载状态", async () => {
    const state = setupApi();
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "构建记录");
    await user.click(screen.getByRole("button", { name: "build-success" }));
    expect(await screen.findByText("log build-success")).toBeInTheDocument();
    let releaseDelay: (() => void) | undefined;
    state.detailDelays["build-pending"] = new Promise<void>((resolve) => {
      releaseDelay = resolve;
    });
    await user.click(screen.getByRole("button", { name: "build-pending" }));
    expect(screen.getByRole("status", { name: "加载构建上下文" })).toBeInTheDocument();
    expect(screen.queryByText("log build-success")).not.toBeInTheDocument();
    releaseDelay?.();
    expect(await screen.findByText("log build-pending")).toBeInTheDocument();
  });

  it("取消操作要求确认且会调用取消端点", async () => {
    const state = setupApi();
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "构建记录");
    await action(user, "build-pending", "取消");
    const dialog = await screen.findByRole("dialog");
    const confirmButton = within(dialog).getAllByRole("button").at(-1);
    expect(confirmButton).toBeDefined();
    if (confirmButton) await user.click(confirmButton);
    await waitFor(() => expect(state.calls.some((c) => c.path.endsWith("/build-pending/cancel"))).toBe(true));
  });

  it("operator 不能验收候选且门禁阻塞不提供旧发布操作", async () => {
    const state = setupApi();
    localStorage.setItem("packaging.sidebarCollapsed", "false");
    localStorage.setItem("packaging.auth", JSON.stringify({ token: "operator-test", role: "operator" }));
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "构建记录");
    await user.click(screen.getByRole("button", { name: "build-gated" }));
    const drawer = await screen.findByRole("dialog", { name: "构建详情" });
    await user.click(within(drawer).getByRole("tab", { name: "发布门禁" }));
    expect(within(drawer).queryByRole("button", { name: /填写验收|修改验收|确认提交/ })).not.toBeInTheDocument();
    expect(within(drawer).getByText("仅测试验收人员和管理员可修改验收结论。")).toBeInTheDocument();
    expect(within(drawer).queryByRole("button", { name: "发布 Release" })).not.toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "发布 Release" })).not.toBeInTheDocument();
    expect(state.calls.some((entry) => /\/(qa-qualification|validate-preview|publish)$/.test(entry.path))).toBe(false);
  });

  it("viewer 令牌禁用受保护的创建和审批操作", async () => {
    localStorage.setItem("packaging.auth", JSON.stringify({ token: "viewer-test", role: "viewer" }));
    window.history.replaceState({}, "", "/create");
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "发起构建" });
    await continueBuild(user, 2);
    expect(screen.getByRole("button", { name: "发起候选构建" })).toBeDisabled();
    await open(user, "构建记录");
    expect(screen.getByRole("button", { name: /发起构建/ })).toBeDisabled();
    const row = screen.getByRole("row", { name: /build-pending/ });
    await user.click(within(row).getByRole("button", { name: /操\s*作/ }));
    expect(await screen.findByRole("menuitem", { name: "审批通过" })).toHaveAttribute("aria-disabled", "true");
  });

  it("通知可标为已读并打开关联构建详情", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await user.click(await screen.findByRole("button", { name: /通知，1 条未读/ }));
    await user.click(await screen.findByRole("button", { name: "查 看" }));
    expect(await screen.findByText("构建 ID")).toBeInTheDocument();
    expect(screen.getAllByText("build-success").length).toBeGreaterThan(0);
  });

  it("产品配置支持通过新建产品 Drawer 创建产品并切换上下文", async () => {
    const state = setupApi();
    localStorage.setItem("packaging.sidebarCollapsed", "false");
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "产品配置");
    expect(screen.queryByLabelText("产品名称")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "新建产品" }));
    expect(await screen.findByLabelText("新产品标识")).toBeInTheDocument();
    await user.type(screen.getByLabelText("新产品标识"), "edge-gw");
    await user.type(screen.getByLabelText("新产品名称"), "边缘网关");
    await user.click(screen.getByRole("button", { name: "创建产品" }));
    await waitFor(() => expect(state.calls.some((c) => c.path === "/api/products" && c.method === "POST")).toBe(true));
    await screen.findByText("边缘网关 (edge-gw)");
    await user.click(await screen.findByRole("button", { name: "编辑产品" }));
    expect(await screen.findByLabelText("产品名称")).toHaveValue("边缘网关");
  });

  it("Manifest 可保存和试运行", async () => {
    const state = setupApi();
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "产品配置");
    expect(screen.queryByLabelText("产品名称")).not.toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "编辑产品" }));
    expect(screen.queryByLabelText("产品配置 JSON")).not.toBeInTheDocument();
    expect(await screen.findByLabelText("产品名称")).toHaveValue("智能定位平台");
    await user.click(screen.getByRole("button", { name: /查看 JSON 源码/ }));
    const editor = await screen.findByLabelText("产品配置 JSON");
    await user.clear(editor);
    await user.paste(JSON.stringify(product));
    await user.click(screen.getAllByRole("button", { name: "配置预检" })[0]);
    expect(await screen.findByText("配置预检通过")).toBeInTheDocument();
    await user.click(screen.getAllByRole("button", { name: "保存产品配置" })[0]);
    await waitFor(() => expect(state.calls.some((c) => c.path.endsWith("/manifest") && c.method === "PUT")).toBe(true));
  });

  it("Manifest valid false 作为校验结果展示 errors", async () => {
    const state = setupApi();
    state.dryRunResult = { valid: false, errors: ["targetConfig.linux 缺少 installDir"] };
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "产品配置");
    expect(screen.queryByLabelText("产品名称")).not.toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "编辑产品" }));
    await user.click(screen.getByRole("button", { name: "配置预检" }));
    expect(await screen.findByText(/配置预检未通过（1 项）/)).toBeInTheDocument();
    expect(screen.getByText("targetConfig.linux 缺少 installDir")).toBeInTheDocument();
  });

  it("覆盖名称校验阻止无效保存", async () => {
    const state = setupApi();
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "覆盖配置");
    await user.click(screen.getByRole("button", { name: /新建覆盖/ }));
    await user.type(screen.getByLabelText("覆盖名称"), "bad name");
    await user.click(screen.getByRole("button", { name: "保存覆盖" }));
    expect(await screen.findByText("覆盖名称只能包含字母、数字、点、下划线或连字符")).toBeInTheDocument();
    expect(state.calls.some((c) => c.method === "PUT" && c.path.includes("/overlays/"))).toBe(false);
  });

  it("Manifest 编辑器即时标记 JSON 语法错误并阻止保存", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "产品配置");
    expect(screen.queryByLabelText("产品名称")).not.toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "编辑产品" }));
    await user.click(screen.getByRole("button", { name: /查看 JSON 源码/ }));
    const editor = await screen.findByLabelText("产品配置 JSON");
    await user.clear(editor);
    await user.paste('{"id":}');
    expect(await screen.findByText("JSON 语法错误")).toBeInTheDocument();
    expect(editor).toHaveAttribute("aria-invalid", "true");
    expect(screen.getAllByRole("button", { name: "配置预检" })[0]).toBeDisabled();
    expect(screen.getAllByRole("button", { name: "保存产品配置" })[0]).toBeDisabled();
  });

  it("JSON 编辑器支持格式化并恢复有效状态", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "覆盖配置");
    await user.click(screen.getByRole("button", { name: /新建覆盖/ }));
    await user.click(await screen.findByText("高级覆盖 JSON"));
    const editor = await screen.findByLabelText("覆盖配置 JSON");
    await user.clear(editor);
    await user.paste('{"enabled":true,"retries":2}');
    await user.click(screen.getByRole("button", { name: "格式化" }));
    expect(editor).toHaveValue('{\n  "enabled": true,\n  "retries": 2\n}');
    expect(screen.getByText("JSON 语法有效")).toBeInTheDocument();
  });

  it("上传页暴露策略与过期下载禁用", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "制品上传");
    expect(screen.queryByLabelText("保留天数")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /下\s*载/ })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: /上传制品/ }));
    expect(await screen.findByRole("list", { name: "上传流程" })).toBeInTheDocument();
    expect(screen.queryByLabelText("保留天数")).not.toBeInTheDocument();
    const input = document.querySelector<HTMLInputElement>(".vela-upload-drop input[type=file]");
    if (!input) throw new Error("missing upload control");
    await user.upload(input, new File(["example"], "demo.tar.gz"));
    expect(await screen.findByLabelText("保留天数")).toBeInTheDocument();
    expect(screen.getByLabelText("用途")).toBeInTheDocument();
  });

  it("从系统设置的仓库设置进入独立输出配置", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "组件与存储");
    expect(screen.queryByRole("button", { name: "仓库设置" })).not.toBeInTheDocument();
    await open(user, "仓库设置");
    await user.click(await screen.findByRole("tab", { name: "输出存储" }));
    expect(await screen.findByText("https://objects.example.test")).toBeInTheDocument();
    expect(screen.queryByDisplayValue("https://objects.example.test")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", {name:"编辑存储配置"}));
    expect(await screen.findByDisplayValue("https://objects.example.test")).toBeInTheDocument();
    expect(window.location.pathname + window.location.search).toBe("/repositories?asset=output");
  });

  it("审计页加载事件并支持组合筛选", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "审计");
    expect(await screen.findByRole("heading", { name: "审计日志" })).toBeInTheDocument();
    expect(await screen.findByText("build.create")).toBeInTheDocument();
    await user.type(screen.getByPlaceholderText("例如 build.download"), "build.download");
    await user.click(screen.getByRole("button", { name: "查询事件" }));
    expect(await screen.findByText("build-pending")).toBeInTheDocument();
  });

  it("审计页使用 OpenAPI actorId、status 和追踪字段", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "审计");
    expect(await screen.findByText("operator-7")).toBeInTheDocument();
    expect(screen.getByText("创建 Preview 构建")).toBeInTheDocument();
    expect(screen.getByText("req-1")).toBeInTheDocument();
    expect(screen.getByText("corr-1")).toBeInTheDocument();
  });

  it("结构化错误默认隐藏技术诊断标签，按需展开查看详情", async () => {
    const state = setupApi();
    state.auditError = { code: "UPSTREAM_UNAVAILABLE", message: "audit store unavailable", retryable: true, userAction: "稍后重试", requestId: "req-error" };
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "审计");
    expect(await screen.findByText("上游依赖不可用")).toBeInTheDocument();
    expect(screen.queryByText("UPSTREAM_UNAVAILABLE")).not.toBeInTheDocument();
    expect(screen.queryByText("Request req-error")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "查看详情" }));
    expect(screen.getByText("UPSTREAM_UNAVAILABLE")).toBeInTheDocument();
    expect(screen.getByText("可重试")).toBeInTheDocument();
    expect(screen.getByText("Request req-error")).toBeInTheDocument();
  });

  it("启用认证且未登录时跳转至独立登录页而非弹出遮罩或展示 AUTH_REQUIRED 技术噪声", async () => {
    setupApi();
    const originalFetch = globalThis.fetch;
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith("/api/auth/config")) {
        return new Response(JSON.stringify({ enabled: true, localLoginEnabled: true, oidcEnabled: false }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
      return originalFetch(input, init);
    }) as typeof fetch;
    render(<App />);
    expect(await screen.findByRole("heading", { name: "登录工作台" })).toBeInTheDocument();
    expect(window.location.pathname).toBe("/login");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.queryByText("AUTH_REQUIRED")).not.toBeInTheDocument();
    expect(screen.queryByText("不可自动重试")).not.toBeInTheDocument();
    expect(screen.queryByText("本地开发访问")).not.toBeInTheDocument();
  });

  it("Runner 页展示 OpenAPI 派生状态和当前构建", async () => {
    const state = setupApi();
    state.runners = [
      {
        runnerId: "runner-linux-1",
        target: "linux",
        status: "busy",
        currentBuildId: "build-pending",
        runningBuilds: 1,
        completedBuilds: 8,
        failedBuilds: 1,
        lastHeartbeatAt: "2026-05-28T06:30:00Z",
      },
    ];
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "Runner");
    expect(await screen.findByText("runner-linux-1")).toBeInTheDocument();
    expect(screen.getAllByText("忙碌")).toHaveLength(2);
    const summary = screen.getByRole("region", { name: "Runner 概览" });
    await user.click(within(summary).getByRole("button", { name: /需关注/ }));
    expect(screen.getByText("此状态下暂无节点")).toBeVisible();
    expect(screen.queryByText("runner-linux-1")).not.toBeInTheDocument();
    await user.click(within(summary).getByRole("button", { name: /忙碌/ }));
    expect(screen.getByText("runner-linux-1")).toBeVisible();
    await user.click(within(summary).getByRole("button", { name: /已发现/ }));
    expect(screen.getByRole("button", { name: "build-pending" })).toBeInTheDocument();
  });

  it("日志页选择构建并加载日志、构建锁与门禁", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "日志与锁定");
    expect(await screen.findByRole("heading", { name: "build-pending" })).toBeInTheDocument();
    expect(await screen.findByText("log build-pending")).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "构建快照" }));
    expect(screen.getByLabelText("构建快照 JSON")).toHaveTextContent("build-pending");
  });

  it("Agent 未配置时只显示本地说明且不发 fetch", async () => {
    const state = setupApi();
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    const count = state.fetchMock.mock.calls.length;
    await user.click(screen.getByRole("button", { name: "打开构建助手" }));
    expect(await screen.findByText("未接入智能助手服务时", { exact: false })).toBeInTheDocument();
    expect(state.fetchMock.mock.calls).toHaveLength(count);
  });

  it("顶栏 Agent 入口携带当前页面上下文和建议问题", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    expect(screen.queryByRole("button", { name: "检查本页" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "打开构建助手" }));
    expect(await screen.findByLabelText("当前 Agent 上下文")).toHaveTextContent("总览工作区");
    expect(screen.getByText("1 项需要处理")).toBeInTheDocument();
  });

  it("创建页不展示 BuildLock 蓝图或主动诊断", async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "发起构建");
    expect(screen.queryByText("Agent 配置诊断")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("BuildLock 实时蓝图")).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "选择交付目标" })).toBeInTheDocument();
  });

  it("区分 API 环境标签", () => {
    expect(apiEnvironmentLabel("/api")).toBe("同源环境");
    expect(apiEnvironmentLabel("http://localhost:8080/api")).toBe("本地环境");
    expect(apiEnvironmentLabel("https://api.example.com")).toBe("远程环境");
  });

  it("支持内置账号登录并更新头部身份与修改密码入口", async () => {
    const state = setupApi();
    const baseFetch = state.fetchMock;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, options?: RequestInit) => {
        const url = new URL(typeof input === "string" ? input : input.toString(), "http://localhost:8080");
        if (url.pathname === "/api/auth/login" && options?.method === "POST") {
          return new Response(
            JSON.stringify({
              token: "pps_local_demo_token",
              expiresAt: "2026-12-07T00:00:00Z",
              user: { id: "usr_admin", username: "admin", displayName: "系统管理员", role: "admin", enabled: true },
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          );
        }
        return baseFetch(input, options);
      }),
    );
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await user.click(screen.getByRole("button", { name: "认证与角色" }));
    expect(await screen.findByText("内置账号登录")).toBeInTheDocument();
    await user.type(screen.getByLabelText("用户名"), "admin");
    await user.type(screen.getByLabelText("密码"), "AdminPass123!");
    await user.click(screen.getByRole("button", { name: /^登\s*录$/ }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "认证与角色" })).toHaveTextContent("系统管理员 (admin)"),
    );
    await user.click(screen.getByRole("button", { name: "认证与角色" }));
    expect(await screen.findByRole("tab", { name: "修改密码" })).toBeInTheDocument();
  });

  it("账号密码错误时在登录框显示具体原因而非请求失败", async () => {
    const state = setupApi();
    const baseFetch = state.fetchMock;
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, options?: RequestInit) => {
      const url = new URL(typeof input === "string" ? input : input.toString(), "http://localhost:8080");
      if (url.pathname === "/api/auth/login" && options?.method === "POST") {
        return new Response(JSON.stringify({ error: {
          code: "AUTH_INVALID_CREDENTIALS",
          messageKey: "errors.request.failed",
          message: "invalid username or password",
        } }), { status: 401, headers: { "Content-Type": "application/json" } });
      }
      return baseFetch(input, options);
    }));
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await user.click(screen.getByRole("button", { name: "认证与角色" }));
    await user.type(screen.getByLabelText("用户名"), "admin");
    await user.type(screen.getByLabelText("密码"), "wrong-password");
    await user.click(screen.getByRole("button", { name: /^登\s*录$/ }));
    expect(await screen.findByRole("alert")).toHaveTextContent("用户名或密码不正确，或账号已停用");
    expect(screen.getByRole("alert")).not.toHaveTextContent("请求失败");
  });

  it("修改密码输错当前密码时不清空会话、不跳转登录页且保留页面未保存草稿", async () => {
    const state = setupApi();
    const baseFetch = state.fetchMock;
    localStorage.setItem(
      "packaging.auth",
      JSON.stringify({
        token: "pps_local_active_token",
        role: "admin",
        source: "local",
        username: "admin",
        displayName: "系统管理员",
        authType: "local",
      }),
    );
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, options?: RequestInit) => {
        const url = new URL(typeof input === "string" ? input : input.toString(), "http://localhost:8080");
        if (url.pathname === "/api/auth/config") {
          return response({ enabled: true, localLoginEnabled: true, oidcEnabled: false });
        }
        if (url.pathname === "/api/auth/me") {
          return response({
            id: "usr_admin",
            role: "admin",
            authType: "local",
            username: "admin",
            displayName: "系统管理员",
            mustChangePassword: false,
          });
        }
        if (url.pathname === "/api/auth/change-password" && options?.method === "POST") {
          return response(
            {
              error: {
                code: "AUTH_INVALID_CREDENTIALS",
                message: "current password is incorrect",
              },
            },
            401,
          );
        }
        return baseFetch(input, options);
      }),
    );
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "总览" });
    await open(user, "发起构建");
    const customerInput = screen.getByPlaceholderText("可选，例如 city-bank");
    await user.type(customerInput, "unsaved-bank-draft");
    expect(customerInput).toHaveValue("unsaved-bank-draft");

    await user.click(screen.getByRole("button", { name: "认证与角色" }));
    await user.click(await screen.findByRole("tab", { name: "修改密码" }));
    await user.type(screen.getByLabelText("当前密码"), "wrong-old-pass");
    await user.type(screen.getByLabelText("新密码"), "NewStrongPass123!");
    await user.type(screen.getByLabelText("确认新密码"), "NewStrongPass123!");
    await user.click(screen.getByRole("button", { name: "更新密码" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("用户名或密码不正确，或账号已停用");
    expect(window.location.pathname).not.toBe("/login");
    expect(JSON.parse(localStorage.getItem("packaging.auth") || "{}")).toMatchObject({
      token: "pps_local_active_token",
    });
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.getByPlaceholderText("可选，例如 city-bank")).toHaveValue("unsaved-bank-draft");
  });

  it("首次登录需强制改密时弹出不可关闭弹窗且改密成功后刷新工作台", async () => {
    const state = setupApi();
    const baseFetch = state.fetchMock;
    let passwordChanged = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, options?: RequestInit) => {
        const url = new URL(typeof input === "string" ? input : input.toString(), "http://localhost:8080");
        if (url.pathname === "/api/auth/config") {
          return response({ enabled: true, localLoginEnabled: true, oidcEnabled: false });
        }
        if (url.pathname === "/api/auth/login" && options?.method === "POST") {
          return response({
            token: "pps_local_temp_token",
            expiresAt: "2026-12-07T00:00:00Z",
            user: {
              id: "usr_ops",
              username: "ops.bob",
              displayName: "Bob Ops",
              role: "operator",
              enabled: true,
              mustChangePassword: true,
            },
          });
        }
        if (url.pathname === "/api/auth/change-password" && options?.method === "POST") {
          passwordChanged = true;
          return response({
            token: "pps_local_fresh_token",
            expiresAt: "2026-12-07T01:00:00Z",
            user: {
              id: "usr_ops",
              username: "ops.bob",
              displayName: "Bob Ops",
              role: "operator",
              enabled: true,
              mustChangePassword: false,
            },
          });
        }
        if (!passwordChanged && (url.pathname === "/api/products" || url.pathname === "/api/builds")) {
          return response(
            {
              error: {
                code: "AUTH_PASSWORD_CHANGE_REQUIRED",
                message: "password change is required before accessing this resource",
              },
            },
            403,
          );
        }
        return baseFetch(input, options);
      }),
    );

    const user = userEvent.setup();
    render(<App />);
    expect(await screen.findByRole("heading", { name: "登录工作台" })).toBeInTheDocument();
    await user.type(screen.getByLabelText("用户名"), "ops.bob");
    await user.type(screen.getByLabelText("密码"), "TempPass123!");
    await user.click(screen.getByRole("button", { name: /^登\s*录$/ }));

    const dialog = await screen.findByRole("dialog", { name: "强制修改密码" });
    expect(within(dialog).queryByRole("button", { name: "Close" })).not.toBeInTheDocument();
    expect(within(dialog).queryByRole("button", { name: /取\s*消/ })).not.toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "确认修改密码" })).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "退出登录" })).toBeInTheDocument();
    expect(state.calls.some((call) => call.path === "/api/products")).toBe(false);

    await user.keyboard("{Escape}");
    expect(screen.getByRole("dialog", { name: "强制修改密码" })).toBeInTheDocument();

    await user.type(within(dialog).getByLabelText("当前密码"), "TempPass123!");
    await user.type(within(dialog).getByLabelText("新密码"), "NewSecurePass123!");
    await user.type(within(dialog).getByLabelText("确认新密码"), "NewSecurePass123!");
    await user.click(within(dialog).getByRole("button", { name: "确认修改密码" }));

    await waitFor(() => expect(screen.queryByRole("dialog", { name: "强制修改密码" })).not.toBeInTheDocument());
    expect(JSON.parse(localStorage.getItem("packaging.auth") || "{}")).toMatchObject({
      token: "pps_local_fresh_token",
    });
    expect(JSON.parse(localStorage.getItem("packaging.auth") || "{}").mustChangePassword).toBeUndefined();
    expect(await screen.findByRole("heading", { name: "总览" })).toBeInTheDocument();
    expect(state.calls.some((call) => call.path === "/api/products")).toBe(true);
  });

  it("刷新恢复本地会话时通过 /api/auth/me 校验强制改密状态", async () => {
    const state = setupApi();
    const baseFetch = state.fetchMock;
    localStorage.setItem(
      "packaging.auth",
      JSON.stringify({
        token: "pps_local_restored_token",
        role: "operator",
        source: "local",
        username: "ops.bob",
        displayName: "Bob Ops",
        authType: "local",
      }),
    );
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, options?: RequestInit) => {
        const url = new URL(typeof input === "string" ? input : input.toString(), "http://localhost:8080");
        if (url.pathname === "/api/auth/config") {
          return response({ enabled: true, localLoginEnabled: true, oidcEnabled: false });
        }
        if (url.pathname === "/api/auth/me") {
          return response({
            id: "usr_ops",
            role: "operator",
            authType: "local",
            username: "ops.bob",
            displayName: "Bob Ops",
            mustChangePassword: true,
          });
        }
        return baseFetch(input, options);
      }),
    );

    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "强制修改密码" });
    expect(within(dialog).queryByRole("button", { name: "Close" })).not.toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "确认修改密码" })).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "退出登录" })).toBeInTheDocument();
    expect(state.calls.some((call) => call.path === "/api/products")).toBe(false);
  });
});

describe("GuardedButton dynamic role tooltips", () => {
  it("formats role-accurate disabled tooltips from permissions", () => {
    expect(permissionDeniedTip("build.create")).toBe("需要测试、操作员或管理员才能执行此操作");
    expect(permissionDeniedTip("manifest.write")).toBe("需要操作员或管理员才能执行此操作");
    expect(permissionDeniedTip("users.manage")).toBe("需要管理员才能执行此操作");
    expect(permissionDeniedTip("audit.read")).toBe("需要只读、产品、测试、操作员或管理员才能执行此操作");
  });

  it("applies dynamic tooltip when disabled and preserves title when allowed", () => {
    const { rerender } = render(
      <GuardedButton auth={{ token: "viewer-token", role: "viewer" }} permission="build.create" title="发起候选构建">
        发起构建
      </GuardedButton>,
    );

    const buildButton = screen.getByRole("button", { name: "发起构建" });
    expect(buildButton).toBeDisabled();
    expect(buildButton).toHaveAttribute("title", "需要测试、操作员或管理员才能执行此操作");

    rerender(
      <GuardedButton auth={{ token: "qa-token", role: "qa" }} permission="build.create" title="发起候选构建">
        发起构建
      </GuardedButton>,
    );
    expect(screen.getByRole("button", { name: "发起构建" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "发起构建" })).toHaveAttribute("title", "发起候选构建");

    rerender(
      <GuardedButton auth={{ token: "qa-token", role: "qa" }} permission="manifest.write" title="保存产品配置">
        保存产品配置
      </GuardedButton>,
    );
    const manifestButton = screen.getByRole("button", { name: "保存产品配置" });
    expect(manifestButton).toBeDisabled();
    expect(manifestButton).toHaveAttribute("title", "需要操作员或管理员才能执行此操作");

    rerender(
      <GuardedButton auth={{ token: "op-token", role: "operator" }} permission="users.manage" title="管理用户">
        管理用户
      </GuardedButton>,
    );
    const adminButton = screen.getByRole("button", { name: "管理用户" });
    expect(adminButton).toBeDisabled();
    expect(adminButton).toHaveAttribute("title", "需要管理员才能执行此操作");
  });
});
