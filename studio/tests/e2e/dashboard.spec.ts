import { expect, test, type Locator, type Page } from "@playwright/test";

interface MockBuild {
  attempt?: number;
  id: string;
  productId: string;
  target: string;
  profile: string;
  version: string;
  customer: string;
  status: string;
  kind?: string;
  qaQualification?: { status: "release_eligible" | "rejected"; eligibleChannels: string[]; summary: string; testReportUrl?: string; knownIssues?: string };
  artifactUri?: string;
  finalConfig: Record<string, unknown>;
  buildLock: Record<string, unknown>;
  createdAt?: string;
  publishedAt?: string;
  updatedAt: string;
}

interface MockApiState {
  builds: MockBuild[];
  creates: Record<string, unknown>[];
  requests: Array<{ path: string; method: string }>;
}

const product = {
  id: "lsap",
  name: "智能定位平台",
  targets: ["linux", "windows"],
  targetConfig: { linux: { installDir: "/opt/lsap" }, windows: { installDir: "C:\\Program Files\\LSAP" } },
  profiles: ["qa", "prod"],
  versions: ["latest", "1.0.0"],
  components: [{ id: "guard", required: true, source: { kind: "artifact-repository", repository: "s3", path: "guard/{{version}}/guard.tar.gz" } }],
  workloads: [{ id: "location-guard", component: "guard", module: "map", runtime: "docker", docker: { image: "registry.local/guard:{{version}}", ports: ["{{ports.web}}:8080"] } }],
  config: { ports: { web: 48000 }, customer: { name: "默认客户", license: "community" }, database: { passwordPolicy: "strong" }, modules: { map: true } },
};
const singleTargetProduct = { ...product, id: "single-target", name: "单目标产品", targets: ["linux"], targetConfig: { linux: { installDir: "/opt/single-target" } } };
const lock = { productId: "lsap", config: product.config, components: [{ id: "guard", version: "1.0.0", uri: "s3://guard/1.0.0.tar.gz", sha256: "abc" }], workloads: product.workloads };
const builds: MockBuild[] = [
  { id: "build-pending", productId: "lsap", target: "linux", profile: "qa", version: "latest", customer: "acme", status: "pending_approval", finalConfig: product.config, buildLock: { ...lock, buildId: "build-pending" }, updatedAt: "2026-05-28T06:00:00Z" },
  { id: "build-success", productId: "lsap", kind: "candidate", target: "windows", profile: "prod", version: "1.0.0", customer: "bank", status: "succeeded", qaQualification: { status: "release_eligible", eligibleChannels: ["stable"], summary: "固定版本回归测试通过" }, artifactUri: "s3://artifacts/setup.exe", finalConfig: product.config, buildLock: { ...lock, buildId: "build-success" }, updatedAt: "2026-05-28T06:10:00Z" },
  { id: "build-gated", productId: "lsap", kind: "candidate", target: "linux", profile: "qa", version: "latest", customer: "trial", status: "succeeded", qaQualification: { status: "rejected", eligibleChannels: [], summary: "等待固定版本并重新验收" }, artifactUri: "s3://artifacts/latest.tar.gz", finalConfig: product.config, buildLock: { ...lock, buildId: "build-gated", components: [{ id: "guard", version: "latest", uri: "s3://guard/latest/*.tar.gz" }] }, updatedAt: "2026-05-28T06:20:00Z" },
];

function withRelease(build: MockBuild) {
  const ready = build.status === "succeeded" && build.qaQualification?.status === "release_eligible";
  return {
    ...build,
    releaseCheckSummary: {
      releaseReady: ready,
      blockingCount: ready ? 0 : 1,
      firstBlockedId: ready ? "" : "release.qa-eligible",
      firstBlockedTitle: ready ? "" : "QA 资格未通过",
      firstBlockedReason: ready ? "" : "QA qualification must include the requested release channel",
    },
  };
}

async function requireBoundingBox(locator: Locator) {
  const box = await locator.boundingBox();
  expect(box).not.toBeNull();
  if (!box) throw new Error("Expected element to have a bounding box");
  return box;
}

async function mockApi(page: Page): Promise<MockApiState> {
  const state: MockApiState = { builds: structuredClone(builds), creates: [], requests: [] };
  await page.route("http://localhost:8080/api/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const { pathname: path } = url;
    const method = request.method();
    state.requests.push({ path, method });
    const json = (body: unknown, status = 200) =>
      route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (method === "GET" && path === "/api/health") return json({ status: "ok" });
    if (method === "GET" && path === "/api/capabilities") return json({ windowsSigningConfigured: false });
    if (method === "GET" && path === "/api/products") return json([product, singleTargetProduct]);
    if (method === "GET" && path === "/api/builds") return json(state.builds.map(withRelease));
    if (method === "GET" && path === "/api/product-releases") return json([]);
    if (method === "GET" && /^\/api\/products\/[^/]+\/channels$/.test(path)) return json({ pointers: [], policies: [] });
    if (method === "GET" && path === "/api/oci-registries") return json({ items: [] });
    if (method === "GET" && path === "/api/gitlab-projects") return json([]);
    if (method === "GET" && path === "/api/uploads")
      return json(
        Array.from({ length: 16 }, (_, i) => ({
          id: `upload-${i}`,
          uri: `artifact://uploads/upload-${i}`,
          kind: i === 14 ? "final" : undefined,
          metadata: i === 15 ? { productId: "other" } : undefined,
          fileName: `artifact-${i}.tar.gz`,
          retentionStatus: i === 0 ? "expired" : "active",
          downloadPolicy: "platform",
        })),
      );
    if (method === "POST" && path === "/api/uploads") return json({ id: "upload-component-1", uri: "artifact://uploads/upload-component-1" }, 201);
    if (method === "GET" && path === "/api/runners") return json([]);
    if (method === "GET" && path === "/api/notifications") return json([]);
    if (method === "GET" && path === "/api/settings/notification-routing")
      return json({
        enabled: true,
        routes: [{ id: "ops", name: "Ops DingTalk", kind: "dingtalk", enabled: true, endpointSecretRef: "secret://ops/webhook", eventTypes: [], severities: [] }],
      });
    if (method === "GET" && path === "/api/notification-deliveries") return json([]);
    if (method === "GET" && path === "/api/automation-workflow")
      return json({
        version: 1,
        origin: "managed",
        nodes: [
          { id: "start", kind: "build_trigger", name: "Build Trigger", config: {} },
          { id: "approval", kind: "approval", name: "Approval Gate", config: {} },
          { id: "notify", kind: "dingtalk_notify", name: "Notify Ops", config: { routeId: "ops", executionMode: "manual" } },
        ],
        edges: [
          { id: "start-approval", source: "start", target: "approval" },
          { id: "approval-notify", source: "approval", target: "notify" },
        ],
      });
    if (method === "GET" && path === "/api/secret-references") return json([{ id: "secret-ops", name: "Ops webhook", secretRef: "secret://ops/webhook", status: "enabled" }]);
    if (method === "GET" && path === "/api/audit-events")
      return json([
        { id: "audit-1", time: "2026-05-28T06:00:00Z", action: "build.create", resourceType: "build", resourceId: "build-pending", actorId: "operator", status: "success", summary: "创建 Preview 构建", requestId: "req-1" },
      ]);
    if (method === "GET" && path === "/api/products/lsap/manifest") return json(product);
    if (method === "GET" && path === "/api/products/single-target/manifest") return json(singleTargetProduct);
    if (method === "GET" && /\/(manifest\/revisions|overlays\/profiles|overlays\/customers)$/.test(path)) return json([]);
    if (method === "GET" && /\/products\/[^/]+\/config-files$/.test(path)) return json({ items: [], resolved: [] });
    if (method === "POST" && path === "/api/builds") {
      const payload = JSON.parse(request.postData() || "{}") as Record<string, unknown>;
      state.creates.push(payload);
      const base = state.builds[0] || builds[0];
      const created: MockBuild = {
        ...base,
        id: "build-created",
        kind: "candidate",
        status: "queued",
        qaQualification: undefined,
        customer: String(payload.customer || ""),
        finalConfig: (payload.configOverrides as Record<string, unknown>) || product.config,
        buildLock: { ...lock, buildId: "build-created", config: payload.configOverrides },
      };
      state.builds.unshift(created);
      return json(withRelease(created), 202);
    }
    const match = path.match(/^\/api\/builds\/([^/]+)\/(logs|lock|execution-graph|automation-runs|release-check|reproducibility-report)$/);
    if (match) {
      const [, id, part] = match;
      const build = state.builds.find((b) => b.id === id);
      if (!build) return json({ error: `Unknown build ${id}` }, 404);
      if (part === "logs") return json([{ message: `logs for ${id}` }]);
      if (part === "lock") return json(build.buildLock);
      if (part === "execution-graph") return json({ buildId: id, nodes: [], edges: [] });
      if (part === "automation-runs") return json({ buildId: id, workflowVersion: 1, nodes: [] });
      if (part === "release-check") {
        const ready = withRelease(build).releaseCheckSummary.releaseReady;
        return json({
          releaseReady: ready,
          checks: ready
            ? []
            : [
                {
                  id: "release.qa-eligible",
                  stage: "release",
                  status: "blocked",
                  title: "QA 资格未通过",
                  reason: "QA qualification must include the requested release channel",
                },
              ],
        });
      }
      return json({ reproducible: true });
    }
    const qualificationMatch = path.match(/^\/api\/builds\/([^/]+)\/qa-qualification$/);
    if (method === "PUT" && qualificationMatch) {
      const build = state.builds.find((item) => item.id === qualificationMatch[1]);
      if (!build) return json({ error: `Unknown build ${qualificationMatch[1]}` }, 404);
      build.qaQualification = JSON.parse(request.postData() || "{}") as NonNullable<MockBuild["qaQualification"]>;
      return json(withRelease(build));
    }
    const actionMatch = path.match(/^\/api\/builds\/([^/]+)\/(approve|reject|cancel)$/);
    if (method === "POST" && actionMatch) {
      const [, id, action] = actionMatch;
      const build = state.builds.find((b) => b.id === id);
      if (!build) return json({ error: `Unknown build ${id}` }, 404);
      const statusMap: Record<string, string> = {
        approve: "queued",
        reject: "rejected",
        cancel: "canceled",
      };
      build.status = statusMap[action] || build.status;
      return json(withRelease(build));
    }
    return json({ error: `Unhandled ${method} ${path}` }, 500);
  });
  return state;
}

async function nav(page: Page, name: string, projectName: string): Promise<void> {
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
  const target = routes[name] || { menu: name };
  if (projectName === "mobile-chrome") {
    await page.locator("button[aria-label*='导航']").first().click();
    await page.getByRole("dialog").getByRole("menuitem", { name: `导航：${target.menu}` }).click();
    await expect(page.getByRole("dialog")).toBeHidden();
  } else {
    await page.getByRole("menuitem", { name: `导航：${target.menu}` }).click();
  }
  if (target.tab) {
    await page.getByRole("tab", { name: target.tab }).click();
  }
  if (target.button) {
    await page.getByRole("button", { name: target.button }).first().click();
  }
}

test("总览和 AntD 菜单可进入构建记录并过滤、打开详情 Drawer", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name === "mobile-chrome", "mobile drawer flow has dedicated coverage");
  const state = await mockApi(page);
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "总览" })).toBeVisible();
  await nav(page, "构建记录", testInfo.project.name);
  await expect(page.getByRole("button", { name: /发布阻塞 1/ })).toBeVisible();
  await page.waitForTimeout(250);
  await page.getByRole("button", { name: /发布阻塞 1/ }).click();
  await expect(page.getByRole("row", { name: /build-gated/ })).toBeVisible();
  await page.getByRole("button", { name: "build-gated" }).click();
  await expect(page.getByText("构建详情")).toBeVisible();
  await expect(page.getByText("构建 ID")).toBeVisible();
  const drawer = page.getByRole("dialog", { name: "构建详情" });
  const next = drawer.getByRole("region", { name: "构建下一步" });
  await expect(next).toContainText("QA 已拒绝或撤销验收，当前无法用于 Stable 发布。");
  await next.getByRole("button", { name: "前往 QA 验收" }).click();
  const gate = drawer.getByRole("region", { name: "发布门禁检查" });
  await gate.getByText("Beta", { exact: true }).click();
  await gate.getByRole("button", { name: "填写验收" }).click();
  await expect(drawer.getByLabel("测试摘要")).toHaveCount(0);
  await drawer.locator(".gate-editor").getByText("通过", { exact: true }).click();
  await expect(drawer.getByRole("checkbox", { name: "Beta" })).toBeChecked();
  await drawer.getByLabel("测试摘要").fill("候选构建回归测试通过");
  await drawer.getByRole("button", { name: "下一步" }).click();
  await expect(drawer.getByRole("button", { name: "确认提交" })).toBeVisible();
  expect(state.requests.filter(r => r.method === "PUT" && r.path.endsWith("/qa-qualification"))).toHaveLength(0);
  await drawer.getByRole("button", { name: "确认提交" }).click();
  await expect.poll(() => state.builds.find((build) => build.id === "build-gated")?.qaQualification).toMatchObject({ status: "release_eligible", eligibleChannels: ["beta"], summary: "候选构建回归测试通过" });
  expect(state.builds.find((build) => build.id === "build-gated")?.status).toBe("succeeded");
  await expect(drawer.getByRole("button", { name: "发布 Release" })).toHaveCount(0);
  await expect(drawer.getByRole("button", { name: /验证 Preview|确认 Preview/ })).toHaveCount(0);
  expect(state.requests.filter(({ path }) => /\/(validate-preview|publish)$/.test(path))).toEqual([]);
  expect(state.requests).toContainEqual({ path: "/api/builds/build-gated/qa-qualification", method: "PUT" });
});

test("构建记录适配可用宽高且详情使用可操作的细滚动条", async ({ page }, testInfo) => {
  const state = await mockApi(page);
  state.builds = Array.from({ length: 24 }, (_, index) => ({
    ...structuredClone(builds[0]),
    id: `build-${index}-a-long-identifier-for-layout-check`,
  }));
  if (testInfo.project.name === "chromium") await page.setViewportSize({ width: 1280, height: 720 });
  await page.goto("/");
  await nav(page, "构建记录", testInfo.project.name);
  const table = page.locator(".vela-build-table .ant-table-content");
  await expect.poll(() => table.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  if (testInfo.project.name === "chromium") {
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollHeight <= window.innerHeight)).toBe(true);
    await page.getByRole("button", { name: "展开导航" }).click();
    for (const size of [{ width: 1024, height: 768 }, { width: 1440, height: 900 }, { width: 1280, height: 720 }]) {
      await page.setViewportSize(size);
      await expect.poll(() => table.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollHeight <= window.innerHeight)).toBe(true);
    }
  }
  await page.screenshot({ path: testInfo.outputPath("build-records-fit.png"), fullPage: true });
  await page.getByRole("button", { name: state.builds[0].id, exact: true }).click();
  const viewport = page.getByRole("region", { name: "构建详情内容" });
  await expect(viewport.getByText(`logs for ${state.builds[0].id}`)).toBeVisible();
  await expect(page.locator(".vela-scroll-thumb, .vela-scroll-track")).toHaveCount(0);
  expect(await viewport.evaluate((element) => getComputedStyle(element).overflowY)).toBe("auto");
  expect(await viewport.evaluate((element) => element.scrollHeight > element.clientHeight)).toBe(true);
  expect(await page.locator(".ant-drawer-body").last().evaluate((element) => getComputedStyle(element).overflow)).toBe("hidden");
  const command = page.locator(".vela-drawer-command");
  expect((await requireBoundingBox(command)).height).toBeLessThan(testInfo.project.name === "chromium" ? 120 : 180);
  await viewport.focus();
  await page.keyboard.press("End");
  await expect.poll(() => viewport.evaluate((element) => element.scrollTop)).toBeGreaterThan(0);
  await viewport.evaluate((element) => {
    element.scrollTop = 0;
  });
  if (testInfo.project.name === "chromium") {
    const box = await requireBoundingBox(viewport);
    await page.mouse.move(box.x + box.width - 24, box.y + box.height / 2);
    await page.mouse.wheel(0, 240);
    await expect.poll(() => viewport.evaluate((element) => element.scrollTop)).toBeGreaterThan(0);
  }
  await viewport.evaluate((element) => {
    element.scrollTop = 0;
  });
  await page.screenshot({ path: testInfo.outputPath("compact-build-detail.png"), fullPage: true });
});

test("桌面侧栏默认是 64px 窄轨道并使用浅灰面域与留白分组", async ({ page }) => {
  test.skip(test.info().project.name === "mobile-chrome", "desktop sidebar coverage");
  await mockApi(page);
  await page.goto("/");
  const sider = page.locator(".vela-sider");
  await expect(sider).toHaveClass(/ant-layout-sider-collapsed/);
  expect(Math.round((await requireBoundingBox(sider)).width)).toBe(64);
  const siderStyle = await sider.evaluate((element) => {
    const cs = getComputedStyle(element);
    return { bg: cs.backgroundColor, borderRight: cs.borderRightWidth };
  });
  expect(siderStyle.bg).toBe("rgb(248, 250, 255)");
  expect(siderStyle.borderRight).toBe("0px");
  await page.getByRole("button", { name: "展开导航" }).click();
  await expect(sider).not.toHaveClass(/ant-layout-sider-collapsed/);
  await expect.poll(async () => Math.round((await requireBoundingBox(sider)).width)).toBe(236);
});

test("构建详情内审批后保持打开并切换到执行上下文", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name === "mobile-chrome", "desktop command strip coverage");
  await mockApi(page);
  await page.goto("/");
  await nav(page, "构建记录", testInfo.project.name);
  await page.getByRole("button", { name: "build-pending" }).click();
  const drawer = page.getByRole("dialog", { name: "构建详情" });
  await expect(drawer.getByText("核对锁定输入并决定是否进入队列")).toBeVisible();
  await drawer.getByRole("button", { name: "审批通过" }).click();
  await expect(drawer).toBeVisible();
  await expect(drawer.getByText("构建已进入执行队列")).toBeVisible();
  await expect(drawer.getByText("排队中")).toBeVisible();
});

test("创建向导提交 configOverrides 而非法端口不发请求", async ({ page }, testInfo) => {
  const state = await mockApi(page);
  await page.goto("/");
  await nav(page, "发起构建", testInfo.project.name);
  await page.getByPlaceholder("可选，例如 city-bank").fill("city-bank");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("button", { name: /调整安装参数/ }).click();
  await page.getByRole("spinbutton").fill("49100");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("button", { name: "发起候选构建" }).click();
  await expect(page.getByText("构建请求已创建，已进入调度队列")).toBeVisible();
  expect(state.builds[0]).toMatchObject({ id: "build-created", kind: "candidate", status: "queued" });
  expect(state.creates[0]).toMatchObject({ customer: "city-bank", configOverrides: { ports: { web: 49100 } } });
});

test("组件可切换固定链接和上传来源且不显示 BuildLock 侧栏", async ({ page }, testInfo) => {
  const mobile = testInfo.project.name === "mobile-chrome";
  await mockApi(page);
  await page.goto("/");
  await nav(page, "发起构建", testInfo.project.name);
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("button", { name: /更\s*换/ }).first().click();
  const sourceSelect = page.locator(".ant-select").filter({ has: page.getByLabel("guard 来源") });
  const source = await requireBoundingBox(sourceSelect);
  const version = await requireBoundingBox(page.getByLabel("guard 组件版本"));
  expect(source.height).toBe(32);
  expect(version.height).toBe(source.height);
  expect(version.width).toBeCloseTo(source.width, 0);
  if (mobile) expect(version.x).toBe(source.x);
  else expect(version.y).toBe(source.y);
  for (const name of ["仓库路径", "GitLab Package", "GitLab Job Artifact", "GitLab Image", "OCI 镜像", "产品默认"]) {
    await sourceSelect.click();
    await page.locator(".ant-select-dropdown:visible .ant-select-item-option").filter({ hasText: name }).click();
    const editor = page.locator(".vela-component-source");
    await expect(editor).toBeVisible();
    expect(await editor.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
    const first = editor.locator(":is(.vela-source-grid,.vela-gitlab-source-grid,.oci-form-grid) .ant-form-item").first();
    if (name !== "产品默认") expect((await requireBoundingBox(first)).width).toBeCloseTo(version.width, 0);
  }
  await expect(page.locator(".vela-component-heading .ant-radio-group")).toHaveCount(0);
  expect(await page.locator(".vela-component-editor").evaluate((element) => getComputedStyle(element).borderTopWidth)).toBe("0px");
  await sourceSelect.click();
  await page.locator(".ant-select-dropdown:visible .ant-select-item-option").filter({ hasText: "固定链接" }).click();
  await page.getByPlaceholder("https://downloads.example.com/component.tar.gz").fill("https://downloads.example.com/guard.zip");
  await expect(page.getByLabel("BuildLock 实时蓝图")).toHaveCount(0);
  await sourceSelect.click();
  await page.locator(".ant-select-dropdown:visible .ant-select-item-option").filter({ hasText: "上传文件" }).click();
  const upload = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith("/api/uploads"));
  await page.locator("input[type=file]").setInputFiles({ name: "guard.tar.gz", mimeType: "application/gzip", buffer: Buffer.from("guard") });
  await expect(page.getByText("文件已上传")).toBeVisible();
  await expect(page.getByText("已关联 upload-component-1")).toBeVisible();
  expect((await upload).postDataBuffer()?.toString()).toContain('name="metadata.productId"\r\n\r\nlsap');
});

test("高密度制品表保留过期下载禁用", async ({ page }, testInfo) => {
  await mockApi(page);
  await page.goto("/");
  await nav(page, "制品上传", testInfo.project.name);
  await expect(page.getByRole("row", { name: /artifact-0.tar.gz/ })).toBeVisible();
  await expect(page.getByRole("row", { name: /artifact-0.tar.gz/ }).getByRole("button", { name: /下\s*载/ })).toBeDisabled();
});

test("移动端通过导航 Drawer 使用 menuitem，详情 Drawer 适配视口", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "mobile-chrome", "mobile-specific navigation");
  await mockApi(page);
  await page.goto("/");
  await page.locator("button[aria-label*='导航']").first().click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.getByRole("dialog").getByRole("menuitem", { name: "导航：安装包构建" }).click();
  await page.getByRole("button", { name: "build-success" }).click();
  await expect(page.getByText("构建详情")).toBeVisible();
});

test("构建助手未配置时展示安全本地状态而不请求 Agent", async ({ page }) => {
  const state = await mockApi(page);
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "总览" })).toBeVisible();
  await page.waitForLoadState("networkidle");
  const count = state.requests.length;
  await page.getByRole("button", { name: "打开构建助手" }).click();
  await expect(page.getByText("尚未配置 Agent 服务，暂不能发送消息。")).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Agent 消息输入" })).toBeDisabled();
  expect(state.requests).toHaveLength(count);
});

test("总览不展示主动生成的 Agent 建议区", async ({ page }) => {
  await mockApi(page);
  await page.goto("/");
  await expect(page.getByText("Vela Agent 建议")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "打开构建助手" })).toBeVisible();
});

test("发起构建页不展示蓝图诊断侧栏", async ({ page }, testInfo) => {
  await mockApi(page);
  await page.goto("/");
  await nav(page, "发起构建", testInfo.project.name);
  await expect(page.getByText("Agent 配置诊断")).toHaveCount(0);
  await expect(page.getByLabel("BuildLock 实时蓝图")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "选择交付目标" })).toBeVisible();
});

test("减少动画模式下产品下拉可点击且目标选择宽度稳定", async ({ page }, testInfo) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await mockApi(page);
  await page.goto("/");
  await nav(page, "发起构建", testInfo.project.name);
  await expect(page.locator(".vela-form-step")).toHaveCSS("animation-name", "none");
  const select = page.locator("#vela-product-select");
  const selectControl = select.locator("xpath=ancestor::div[contains(concat(' ', normalize-space(@class), ' '), ' ant-select ')][1]");
  const targets = page.locator(".vela-target-choice");
  const initialTargetBox = await requireBoundingBox(targets);
  await selectControl.click();
  const dropdown = page.locator(".ant-select-dropdown:visible");
  const option = dropdown.locator(".ant-select-item-option").filter({ hasText: "单目标产品" });
  await expect(option).toBeVisible();
  const dropdownBox = await requireBoundingBox(dropdown);
  expect(dropdownBox.x).toBeGreaterThanOrEqual(0);
  expect(dropdownBox.y).toBeGreaterThanOrEqual(0);
  await option.click();
  await expect(selectControl).toContainText("单目标产品");
  await expect(page).toHaveURL(/\/create\?product=single-target/);
  await expect(page.getByText("Windows 安装包", { exact: true })).toHaveCount(0);
  const singleTargetBox = await requireBoundingBox(targets);
  expect(Math.abs(singleTargetBox.width - initialTargetBox.width)).toBeLessThanOrEqual(1);
});

test("菜单切换时内容区位置和宽度保持稳定", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name === "mobile-chrome", "desktop layout stability coverage");
  await mockApi(page);
  await page.goto("/");
  const content = page.locator(".vela-content-inner");
  const initial = await requireBoundingBox(content);
  for (const name of ["发起构建", "构建记录", "总览"]) {
    await nav(page, name, testInfo.project.name);
    const current = await requireBoundingBox(content);
    expect(Math.abs(current.x - initial.x)).toBeLessThanOrEqual(1);
    expect(Math.abs(current.width - initial.width)).toBeLessThanOrEqual(1);
  }
});

test("创建向导使用平面内容区和受控表单宽度", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name === "mobile-chrome", "desktop form density coverage");
  await mockApi(page);
  await page.goto("/");
  await nav(page, "发起构建", testInfo.project.name);
  const panel = page.locator(".vela-create-panel");
  const panelStyle = await panel.evaluate((element) => {
    const style = getComputedStyle(element);
    return { borderTopWidth: style.borderTopWidth, backgroundColor: style.backgroundColor };
  });
  expect(panelStyle).toEqual({ borderTopWidth: "0px", backgroundColor: "rgba(0, 0, 0, 0)" });
  expect((await requireBoundingBox(page.locator(".vela-create-workspace"))).width).toBeLessThanOrEqual(1081);
  const productSelect = page.locator(".ant-select").filter({ has: page.locator("#vela-product-select") });
  expect((await requireBoundingBox(productSelect)).width).toBeLessThanOrEqual(561);
  expect((await requireBoundingBox(page.locator(".vela-form-grid"))).width).toBeLessThanOrEqual(761);
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("button", { name: /调整安装参数/ }).click();
  await expect(page.getByRole("heading", { name: "运行与安装参数" })).toBeVisible();
  const fieldWidths = await page
    .locator(".vela-form-grid .ant-form-item")
    .evaluateAll((elements) => elements.map((element) => element.getBoundingClientRect().width));
  expect(Math.max(...fieldWidths)).toBeLessThanOrEqual(380);
  await expect(page.locator(".vela-runtime-preview")).toHaveCount(0);
});

test("审计和日志工作区可定位证据上下文", async ({ page }, testInfo) => {
  await mockApi(page);
  await page.goto("/");
  await nav(page, "审计", testInfo.project.name);
  await expect(page.getByRole("heading", { name: "审计日志" })).toBeVisible();
  await expect(page.getByText("build.create")).toBeVisible();
  await nav(page, "日志与锁定", testInfo.project.name);
  await expect(page.getByRole("heading", { name: "build-pending" })).toBeVisible();
  await expect(page.getByText("logs for build-pending")).toBeVisible();
  await page.getByRole("tab", { name: "构建快照" }).click();
  await expect(page.getByLabel("构建快照 JSON")).toContainText("lsap");
});

test("JSON 编辑器即时校验、格式化并高亮只读 BuildLock", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name === "mobile-chrome", "desktop editor interaction coverage");
  await mockApi(page);
  await page.goto("/");
  await nav(page, "产品配置", testInfo.project.name);
  await expect(page.getByLabel("产品名称")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "编辑产品" })).toBeVisible();
  await expect(page.getByLabel("产品配置 JSON")).toHaveCount(0);
  await page.getByRole("button", { name: "编辑产品" }).click();
  await page.getByRole("button", { name: /查看 JSON 源码/ }).click();
  const editor = page.getByLabel("产品配置 JSON");
  await editor.fill('{"id":}');
  await expect(page.getByText("JSON 语法错误")).toBeVisible();
  await expect(editor).toHaveAttribute("aria-invalid", "true");
  await expect(page.getByRole("dialog", { name: "产品配置源码（JSON）" }).getByRole("button", { name: "保存产品配置" })).toBeDisabled();
  await editor.fill(JSON.stringify(product));
  await page.getByRole("button", { name: "格式化" }).click();
  await expect(page.getByText("JSON 语法有效")).toBeVisible();
  await expect(editor).toHaveValue(/\n  "name": "智能定位平台"/);
  await page.keyboard.press("Escape");
  await nav(page, "日志与锁定", testInfo.project.name);
  await page.getByRole("tab", { name: "构建快照" }).click();
  await expect(page.locator(".vela-json-code .token-key").first()).toBeVisible();
  await page.getByRole("button", { name: "复制" }).click();
  await expect(page.getByRole("button", { name: "已复制" })).toBeVisible();
});

test("高级构建 JSON 语法错误会阻止发起构建", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name === "mobile-chrome", "desktop advanced editor coverage");
  await mockApi(page);
  await page.goto("/");
  await nav(page, "发起构建", testInfo.project.name);
  await page.getByRole("button", { name: "查看高级 JSON" }).click();
  const variables = page.getByLabel("构建变量 JSON");
  await variables.fill('{"region":}');
  await expect(variables).toHaveAttribute("aria-invalid", "true");
  await expect(page.getByText("JSON 语法错误")).toBeVisible();
  await page.keyboard.press("Escape");
  for (let index = 0; index < 2; index += 1) await page.getByRole("button", { name: "下一步" }).click();
  await expect(page.getByText("高级 JSON 语法有效")).toBeVisible();
  await expect(page.getByRole("button", { name: "发起候选构建" })).toBeDisabled();
});

test("总览待办指标直接进入对应构建队列", async ({ page }) => {
  await mockApi(page);
  await page.goto("/");
  await page.getByRole("button", { name: "需要处理：1，查看队列", exact: true }).click();
  await expect(page.getByRole("heading", { name: "安装包构建", exact: true })).toBeVisible();
  await expect(page.getByRole("row", { name: /build-pending/ })).toBeVisible();
  await expect(page.getByRole("row", { name: /build-success/ })).toHaveCount(0);
});

test("URL 保存页面、筛选、构建 ID 和详情标签并支持历史返回", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name === "mobile-chrome", "desktop history coverage");
  await mockApi(page);
  await page.goto("/");
  await nav(page, "构建记录", testInfo.project.name);
  await page.getByLabel("搜索构建 ID、产品、状态").fill("gated");
  await page.getByRole("button", { name: /发布阻塞 1/ }).click();
  await page.getByRole("button", { name: "build-gated" }).click();
  const drawer = page.getByRole("dialog", { name: "构建详情" });
  const detailTabs = drawer.locator(".vela-detail-tabs > .ant-tabs-nav");
  await detailTabs.getByRole("tab", { name: "发布门禁" }).click();
  await expect(page).toHaveURL(/\/builds\?q=gated&filter=blocked&build=build-gated&tab=release/);
  await page.reload();
  await expect(drawer).toBeVisible();
  await expect(detailTabs.getByRole("tab", { name: "发布门禁" })).toHaveAttribute("aria-selected", "true");
  await page.goBack();
  await expect(detailTabs.getByRole("tab", { name: "日志" })).toHaveAttribute("aria-selected", "true");
  await page.goBack();
  await expect(drawer).toBeHidden();
  await expect(page.getByRole("button", { name: /发布阻塞 1/ })).toHaveAttribute("aria-pressed", "true");
});

test("窗口缩小后导航切换为移动抽屉且无页面横向溢出", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "chromium", "desktop resize coverage");
  await mockApi(page);
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "总览", exact: true })).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator("button[aria-label*='导航']").first().click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.getByRole("dialog").getByRole("menuitem", { name: "导航：安装包构建" }).click();
  await page.getByRole("button", { name: "发起构建" }).first().click();
  await expect(page.getByRole("heading", { name: "发起构建", exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await expect(page.getByRole("button", { name: "下一步" })).toBeEnabled();
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("button", { name: /调整安装参数/ }).click();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await expect(page.getByText("Web 端口", { exact: true })).toBeVisible();
});

test("总览按更新时间展示构建，队列支持键盘操作且详情不重复嵌套标签", async ({ page }, testInfo) => {
  await mockApi(page);
  await page.goto("/");
  const recent = page.getByRole("region", { name: "最近构建" });
  await expect(recent.getByRole("button", { name: "查看构建 build-gated" })).toBeVisible();
  expect(await recent.getByRole("button", { name: /^查看构建 / }).allTextContents()).toEqual(["build-gated", "build-success", "build-pending"]);
  await expect(page.getByText("当前优先事项")).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath("overview.png"), fullPage: true });
  const queue = page.getByRole("button", { name: "需要处理：1，查看队列", exact: true });
  await queue.focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/filter=attention/);
  await page.getByRole("button", { name: "build-pending", exact: true }).click();
  const drawer = page.getByRole("dialog", { name: "构建详情" });
  await expect(drawer.getByText("logs for build-pending")).toBeVisible();
  await expect(drawer.getByRole("tablist")).toHaveCount(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: testInfo.outputPath("build-detail.png"), fullPage: true });
});

test("空总览提供创建入口且资源链接保持可用", async ({ page }, testInfo) => {
  const state = await mockApi(page);
  state.builds = [];
  await page.goto("/");
  const recent = page.getByRole("region", { name: "最近构建" });
  await expect(recent.getByText("还没有构建记录，选择产品后发起第一次候选构建。")).toBeVisible();
  await recent.getByRole("button", { name: "发起构建" }).click();
  await expect(page.getByRole("heading", { name: "选择交付目标" })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("create.png"), fullPage: true });
  await nav(page, "总览", testInfo.project.name);
  await page.getByRole("navigation", { name: "平台资源" }).getByRole("button", { name: /产品定义/ }).click();
  await expect(page.getByLabel("产品名称")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "编辑产品" })).toBeVisible();
  await expect(page.getByLabel("产品配置 JSON")).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath("manifest.png"), fullPage: true });
});

test("工作区视觉检查保留可操作布局", async ({ page }, testInfo) => {
  await mockApi(page);
  await page.goto("/");
  for (const [name, heading, file] of [
    ["制品上传", "手动上传", "uploads"],
    ["审计", "审计日志", "audit"],
    ["日志与锁定", "日志与锁定", "logs"],
    ["发起构建", "发起构建", "create"],
  ] as const) {
    await nav(page, name, testInfo.project.name);
    await expect(page.getByRole("heading", { name: heading, exact: true })).toBeVisible();
    if (name === "日志与锁定") await expect(page.getByText("logs for build-pending")).toBeVisible();
    if (name === "发起构建") {
      await page.getByRole("button", { name: "下一步" }).click();
      await page.getByRole("button", { name: /调整工作负载/ }).click();
      await expect(page.getByRole("switch", { name: "停用 location-guard" })).toBeVisible();
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await page.screenshot({ path: testInfo.outputPath(`${file}.png`), fullPage: true });
  }
});

test("移动端所有工作区保持在视口内", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "mobile-chrome", "mobile responsive coverage");
  await mockApi(page);
  await page.goto("/");
  for (const [name, heading] of [
    ["总览", "总览"],
    ["发起构建", "发起构建"],
    ["构建记录", "安装包构建"],
    ["Runner", "执行与自动化"],
    ["制品上传", "手动上传"],
    ["产品配置", "产品配置"],
    ["覆盖配置", "覆盖配置"],
    ["审计", "审计日志"],
    ["日志与锁定", "日志与锁定"],
  ] as const) {
    if (name !== "总览") await nav(page, name, testInfo.project.name);
    await expect(page.getByRole("heading", { name: heading, exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});

test("自动化、通知与高级工作负载页面保持可视回归覆盖", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "chromium", "desktop visual coverage");
  await mockApi(page);
  await page.goto("/");
  await nav(page, "交付工作流", testInfo.project.name);
  await expect(page.locator("h1", { hasText: "交付工作流" })).toBeVisible();
  await page.getByRole("button", { name: "编辑工作流" }).click();
  await expect(page.getByRole("button", { name: /保存工作流/ })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("automation-workflow.png"), fullPage: true });
  await nav(page, "通知路由", testInfo.project.name);
  await expect(page.locator("h1", { hasText: "通知路由" })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("notification-routing.png"), fullPage: true });
  await nav(page, "产品配置", testInfo.project.name);
  await page.getByRole("button", { name: "编辑产品" }).click();
  await page.locator(".ant-steps-item").filter({ hasText: /工作负载/ }).click();
  await expect(page.getByRole("button", { name: /添加工作负载/ })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("advanced-workloads.png"), fullPage: true });
});

test("产品发布与镜像仓库路由直接加载且刷新后保持工作区", async ({ page }) => {
  const state = await mockApi(page);
  await page.goto("/releases");
  await expect(page.getByRole("heading", { name: "产品发布", exact: true })).toBeVisible();
  await expect.poll(() => state.requests.some(({ path, method }) => path === "/api/product-releases" && method === "GET")).toBe(true);
  await expect.poll(() => state.requests.some(({ path, method }) => path === "/api/products/lsap/channels" && method === "GET")).toBe(true);
  await page.reload();
  await expect(page).toHaveURL(/\/releases$/);
  await expect(page.getByRole("heading", { name: "产品发布", exact: true })).toBeVisible();
  await page.goto("/registries");
  await expect(page.getByRole("tab", { name: "镜像仓库", selected: true })).toBeVisible();
  await expect(page.getByText("尚未配置 OCI 镜像仓库，请联系管理员添加。")).toBeVisible();
  expect(state.requests).toContainEqual({ path: "/api/oci-registries", method: "GET" });
  await page.reload();
  await expect(page).toHaveURL(/\/registries$/);
  await expect(page.getByRole("tab", { name: "镜像仓库", selected: true })).toBeVisible();
});

test("产品默认只读，取消编辑恢复已保存内容且不写入", async ({page}) => {
  const state = await mockApi(page);
  await page.goto("/products");
  const edit = page.getByRole("button", {name:"编辑产品"});
  await expect(edit).toBeVisible();
  await expect(page.getByLabel("产品名称")).toHaveCount(0);
  await expect(page.getByRole("button", {name:"保存产品配置"})).toHaveCount(0);
  await page.getByRole("button", {name:"查看完整配置"}).click();
  await expect(page.getByLabel("已保存的产品配置")).toContainText(product.id);
  await expect(page.getByRole("button", {name:"保存产品配置"})).toHaveCount(0);
  await page.keyboard.press("Escape");
  await edit.click();
  await expect(page.getByLabel("产品名称")).toHaveValue(product.name);
  await page.getByLabel("产品名称").fill("临时名称");
  await page.getByRole("button", {name:"取消编辑"}).click();
  await page.getByRole("button", {name:"放弃修改"}).click();
  await expect(edit).toBeVisible();
  await edit.click();
  await expect(page.getByLabel("产品名称")).toHaveValue(product.name);
  expect(state.requests.filter(r => r.method === "PUT")).toEqual([]);
});

test("趋势按创建日切换时间范围，队列保留全部记录", async ({ page }) => {
  const state = await mockApi(page);
  state.builds = state.builds.map((build, i) => ({
    ...build, createdAt: new Date(Date.now() - i * 10 * 86400000).toISOString(),
  }));
  await page.goto("/overview");
  const trend = page.getByRole("region", {name:"构建趋势"});
  await expect(trend.locator(".delivery-totals b").first()).toHaveText("1");
  await trend.getByText("30 天").click();
  await expect(trend.locator(".delivery-totals b").first()).toHaveText("3");
  await expect(page.getByRole("region",{name:"发布流水线概览"}).getByRole("button")).toHaveCount(5);
});


test("覆盖配置校验失败保留输入，关闭抽屉可继续编辑或明确放弃", async ({ page }) => {
  const state = await mockApi(page);
  await page.goto("/overlays");
  await page.getByRole("button", {name:"新建覆盖"}).click();
  const name = page.getByLabel("覆盖名称", {exact:true});
  await name.fill("invalid name");
  await page.getByRole("button", {name:"保存覆盖"}).click();
  await expect(page.getByText("覆盖名称只能包含字母、数字、点、下划线或连字符")).toBeVisible();
  await expect(name).toHaveValue("invalid name");
  const cancel = page.getByRole("button", {name:/^取\s*消$/});
  await cancel.click();
  await page.getByRole("button", {name:"继续编辑"}).click();
  await expect(name).toHaveValue("invalid name");
  await cancel.click();
  await page.getByRole("button", {name:"放弃修改"}).click();
  await expect(name).toHaveCount(0);
  expect(state.requests.filter(r => r.method === "PUT")).toEqual([]);
});

test("总览按指标切换，保持队列独立并清除历史搜索", async ({ page }, testInfo) => {
  const state = await mockApi(page);
  await page.clock.setFixedTime(new Date(2026, 5, 15, 12));
  const base = state.builds[0]!;
  state.builds = Array.from({length: 28}, (_, i) => ({
    ...base, id: "sample-" + i, status: i % 6 === 0 ? "failed" : i % 8 === 0 ? "running" : "succeeded",
    target: i % 2 ? "windows" : "linux",
    createdAt: new Date(2026, 5, 15 - Math.floor(Math.sqrt(i * 1.7)), 9).toISOString(),
    updatedAt: new Date(2026, 5, 15, 11, 59 - i).toISOString(),
    publishedAt: i % 5 === 1 && i % 6 && i % 8 ? new Date(2026, 5, 15, 10).toISOString() : undefined,
  }));
  await page.goto("/overview?q=no-such-build");
  const trend = page.getByRole("region", {name:"构建趋势"});
  await expect(trend.locator(".delivery-totals b")).toHaveText(["28","81%","5","4"]);
  for (const width of testInfo.project.name === "chromium" ? [3440,1440] : [375]) {
    await page.setViewportSize({width, height: 900});
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({path:testInfo.outputPath("board-" + width + ".png"), fullPage:true});
  }
  await trend.getByRole("button", {name:/成功率/}).click();
  await expect(trend.getByRole("group",{name:"每日成功率"})).toBeVisible();
  await trend.getByRole("button", {name:/失败/}).click();
  await trend.getByText("30 天").click();
  await expect(trend.getByRole("group",{name:"每日失败"}).getByRole("img")).toHaveCount(30);
  await page.screenshot({path:testInfo.outputPath("failures.png"), fullPage:true});
  await page.getByRole("button", {name:"需要处理：5，查看队列"}).click();
  await expect(page).toHaveURL(/filter=attention/);
  await expect(page.locator(".vela-build-table tbody tr[data-row-key]")).toHaveCount(5);
});

test("手动上传不带产品，构建按上传 ID 明确引用已有文件", async ({ page }, testInfo) => {
  const state = await mockApi(page);
  await page.goto("/uploads");
  await page.getByRole("button", { name: "上传制品" }).click();
  const upload = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith("/api/uploads"));
  await page.locator("input[type=file]").setInputFiles({ name: "shared.tar.gz", mimeType: "application/gzip", buffer: Buffer.from("shared") });
  const drawer = page.getByRole("dialog", {name: "上传制品"});
  await expect(drawer.getByText("shared.tar.gz")).toBeVisible();
  expect(state.requests.filter(r => r.path === "/api/uploads" && r.method === "POST")).toHaveLength(0);
  await drawer.getByRole("button", {name:"确认上传"}).click();
  const body = (await upload).postDataBuffer()?.toString();
  expect(body).toContain('name="metadata.purpose"');
  expect(body).not.toContain("metadata.productId");
  await expect(page.getByText("文件已上传")).toBeVisible();
  await nav(page, "发起构建", testInfo.project.name);
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("button", { name: /更\s*换/ }).first().click();
  await page.locator(".ant-select").filter({ has: page.getByLabel("guard 来源") }).click();
  await page.locator(".ant-select-dropdown:visible .ant-select-item-option").filter({ hasText: "上传文件" }).click();
  await page.getByLabel("已上传制品").fill("artifact-14.");
  const options = page.locator(".ant-select-dropdown:visible .ant-select-item-option");
  await expect(page.getByText("暂无可用制品")).toBeVisible();
  for (const name of ["artifact-15.", "artifact-0."]) {
    await page.getByLabel("已上传制品").fill(name);
    await expect(options).toHaveCount(0);
  }
  await page.getByLabel("已上传制品").fill("artifact-1.");
  await options.filter({ hasText: "artifact-1.tar.gz" }).click();
  await expect(page.getByText("已关联 upload-1", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("button", { name: "发起候选构建" }).click();
  await expect.poll(() => state.creates[0]).toMatchObject({
    componentOverrides: { guard: { kind: "manual-upload", uploadId: "upload-1", uri: "artifact://uploads/upload-1" } },
  });
  expect(state.requests.filter(r => r.path === "/api/uploads" && r.method === "POST")).toHaveLength(1);
});

test("发布门禁复查和切换通道只展示一份结果，验收可取消", async ({ page }) => {
  await mockApi(page);
  await page.route("**/api/builds/build-gated/release-check**", async route => {
    const channel = new URL(route.request().url()).searchParams.get("channel") || "stable";
    const checks = Array.from({ length: 16 }, (_, index) => ({
      id: "pass-" + index, title: channel + " 检查 " + index, status: "pass",
    }));
    await route.fulfill({ json: { releaseReady: false, checks: [...checks, {
      id: "release.qa-eligible", title: "QA", status: "blocked", reason: "QA qualification must include the requested release channel",
    }] } });
  });
  await page.goto("/builds?build=build-gated&tab=release");
  const drawer = page.getByRole("dialog", { name: "构建详情" });
  const gate = drawer.getByRole("region", { name: "发布门禁检查" });
  const rows = gate.getByRole("list", { name: "门禁明细" }).getByRole("listitem");
  await expect(rows).toHaveCount(1);
  await expect(gate).not.toContainText("QA qualification must include");
  await expect(gate).toContainText("当前无法用于 Stable 发布");
  await expect(drawer.getByLabel("允许通道")).toHaveCount(0);
  await gate.getByRole("button", { name: /查看已通过项/ }).click();
  await expect(rows).toHaveCount(17);
  for (const channel of ["Beta", "RC", "Stable"]) {
    await gate.getByText(channel, { exact: true }).click();
    await expect(rows).toHaveCount(1);
    await expect(rows).toContainText("当前无法用于 " + channel + " 发布");
    await gate.getByRole("button", { name: /复\s*查/ }).click();
    await expect(rows).toHaveCount(1);
    await expect(gate.getByRole("button", { name: /查看已通过项/ })).toBeVisible();
    expect(await gate.evaluate(e => e.getBoundingClientRect().height)).toBeLessThan(350);
  }
  await gate.getByRole("button", { name: "填写验收" }).click();
  await expect(gate).toBeHidden();
  await drawer.locator(".gate-editor").getByText("拒绝", {exact:true}).click();
  await drawer.getByLabel("拒绝或撤销原因").fill("临时草稿");
  await drawer.locator(".gate-editor").getByRole("button", { name: "返回通道检查" }).click();
  await expect(gate).toBeVisible();
  await gate.getByRole("button", { name: "验收详情" }).click();
  await expect(gate).toContainText("等待固定版本并重新验收");
  await expect(gate).not.toContainText("临时草稿");
});

test("发布门禁撤销前展示全部受影响通道，返回修改保留原因", async ({ page }) => {
  const state = await mockApi(page);
  const build = state.builds.find(item => item.id === "build-success");
  if (!build) throw new Error("Missing candidate");
  build.qaQualification = { status: "release_eligible", eligibleChannels: ["stable", "beta"], summary: "原测试摘要" };
  await page.goto("/builds?build=build-success&tab=release");
  const drawer = page.getByRole("dialog", { name: "构建详情" });
  await drawer.getByRole("button", { name: "修改验收" }).click();
  const editor = drawer.locator(".gate-editor");
  await editor.getByText("撤销资格", {exact:true}).click();
  await expect(editor.getByRole("checkbox")).toHaveCount(0);
  await editor.getByRole("button", {name:"下一步"}).click();
  await expect(editor.getByText("请填写拒绝或撤销原因")).toBeVisible();
  await editor.getByLabel("拒绝或撤销原因").fill("复测失败");
  await editor.getByRole("button", {name:"下一步"}).click();
  await expect(editor.getByText("Stable、Beta")).toBeVisible();
  await editor.getByRole("button", {name:"上一步"}).click();
  await expect(editor.getByLabel("拒绝或撤销原因")).toHaveValue("复测失败");
  await editor.getByRole("button", {name:"返回通道检查"}).click();
  await drawer.getByRole("button", { name: "前往产品发布单" }).click();
  await expect(page).toHaveURL(/\/releases\?.*product=lsap/);
  await expect(drawer).toBeHidden();
  expect(state.requests.filter(r => r.method === "PUT" && r.path.endsWith("/qa-qualification"))).toHaveLength(0);
});

test("向导动效遵循系统偏好，组件字段只淡入", async ({page}) => {
  await page.emulateMedia({reducedMotion:"no-preference"});
  await mockApi(page);
  await page.goto("/create");
  await page.getByRole("button", {name:"下一步"}).click();
  await expect(page.locator(".vela-form-step")).toHaveCSS("animation-name", "vela-flow-enter");
  await page.getByRole("button", {name:/更\s*换/}).first().click();
  await expect(page.locator(".component-edit-fields").first()).toHaveCSS("animation-name", "vela-field-enter");
  await page.emulateMedia({reducedMotion:"reduce"});
  await expect(page.locator(".vela-form-step")).toHaveCSS("animation-name", "none");
  await expect(page.locator(".component-edit-fields").first()).toHaveCSS("animation-name", "none");
});

test("公共导航过渡覆盖工作区并遵循减少动态效果设置", async ({page}, testInfo) => {
  await page.emulateMedia({reducedMotion:"no-preference"});
  await mockApi(page);
  await page.goto("/overview");
  const workspace = page.locator(".vela-content-inner");
  await expect(workspace).toBeVisible();
  await workspace.evaluate(node => {
    const animate = node.animate.bind(node);
    node.animate = (frames, options) => {
      const animation = animate(frames, options);
      if (animation.id === "vela-workspace") node.setAttribute("data-animated", "yes");
      return animation;
    };
  });
  await nav(page, "构建记录", testInfo.project.name);
  await expect(workspace).toHaveAttribute("data-animated", "yes");
  await expect(page.locator(".vela-header-title")).toHaveCSS("animation-name", "vela-rise");
  await page.emulateMedia({reducedMotion:"reduce"});
  await workspace.evaluate(node => node.removeAttribute("data-animated"));
  await nav(page, "组件与存储", testInfo.project.name);
  await expect(page.locator(".vela-header-title")).toHaveCSS("animation-name", "none");
  await expect(workspace).not.toHaveAttribute("data-animated", "yes");
});

test("实时日志留在当前页，带认证重连并按序号去重", async ({page}, testInfo) => {
  const state = await mockApi(page);
  state.builds[0].status = "running";
  await page.goto("/overview");
  await page.evaluate(() => localStorage.setItem("packaging.auth", JSON.stringify({token:"stream-test"})));
  let attempts = 0;
  let denied = true;
  let done = false;
  await page.route("**/api/builds/build-pending", route => route.fulfill({json:{
    ...state.builds[0], status:done ? "succeeded" : "running",
    logs:[{sequence:1,message:"logs for build-pending"},{sequence:2,message:"新增日志"},{sequence:3,message:"收尾日志"}],
  }}));
  await page.route("**/logs/stream?follow=true", async route => {
    expect(route.request().headers().authorization).toBe("Bearer stream-test");
    expect(route.request().url()).not.toContain("stream-test");
    if (denied) {
      return route.fulfill({
        status: 403,
        contentType: "application/json",
        body: JSON.stringify({ error: { code: "FORBIDDEN", message: "forbidden" } }),
      });
    }
    attempts++;
    const frame = 'event: log\ndata: {"sequence":2,"message":"新增日志"}\n\n';
    await route.fulfill({contentType:"text/event-stream", body:frame + frame});
  });
  await nav(page, "日志与锁定", testInfo.project.name);
  await expect(page.getByText("当前账号没有查看日志的权限")).toBeVisible();
  await expect(page.getByText("logs for build-pending")).toBeVisible();
  denied = false;
  await page.getByRole("button", {name:"重新连接"}).click();
  await expect(page.getByText("正在重连")).toBeVisible();
  await expect.poll(() => attempts).toBeGreaterThanOrEqual(2);
  await page.getByText("暂停", {exact:true}).click();
  await expect(page.getByText("已暂停")).toBeVisible();
  await page.getByText("恢复", {exact:true}).click();
  await expect.poll(() => attempts).toBeGreaterThanOrEqual(3);
  await expect(page.locator(".vela-log-output > div")).toHaveCount(2);
  await expect(page.getByText("新增日志", {exact:false})).toHaveCount(1);
  expect(page.context().pages()).toHaveLength(1);
  done = true;
  await expect(page.getByText("收尾日志", {exact:false})).toBeVisible({timeout:11000});
  await expect(page.getByText("暂停", {exact:true})).toHaveCount(0);
  await expect(page.getByText("正在重连")).toHaveCount(0);
});

test("实时日志遇到 401 时清理本地凭据并跳转登录工作台", async ({page}, testInfo) => {
  const state = await mockApi(page);
  state.builds[0].status = "running";
  await page.goto("/overview");
  await page.evaluate(() => localStorage.setItem("packaging.auth", JSON.stringify({token:"stream-expired", role:"operator"})));
  await page.route("**/api/builds/build-pending", route => route.fulfill({json:{
    ...state.builds[0], status:"running",
    logs:[{sequence:1,message:"logs for build-pending"}],
  }}));
  await page.route("**/logs/stream?follow=true", async route => {
    expect(route.request().headers().authorization).toBe("Bearer stream-expired");
    expect(route.request().url()).not.toContain("stream-expired");
    await route.fulfill({
      status: 401,
      contentType: "application/json",
      body: JSON.stringify({ error: { code: "AUTH_REQUIRED", message: "auth required" } }),
    });
  });
  await nav(page, "日志与锁定", testInfo.project.name);
  await expect(page.getByRole("heading", { name: "登录工作台" })).toBeVisible();
  await expect(page).toHaveURL(/\/login$/);
  await expect.poll(() => page.evaluate(() => localStorage.getItem("packaging.auth"))).toBeNull();
});

test("历史构建使用快照，重试次数与服务端一致", async ({page}, testInfo) => {
  const state = await mockApi(page);
  state.builds[0].status = "succeeded";
  state.builds[0].attempt = 2;
  await page.goto("/builds?build=build-pending&tab=logs");
  const drawer = page.getByRole("dialog");
  await expect(drawer.getByText("logs for build-pending")).toBeVisible();
  await expect(drawer.getByText("第 2 次", {exact:true})).toBeVisible();
  await expect(drawer.getByText("暂停", {exact:true})).toHaveCount(0);
  await page.goto("/overview");
  await nav(page, "日志与锁定", testInfo.project.name);
  await expect(page.getByText("logs for build-pending")).toBeVisible();
  expect(state.requests.some(request => request.path.endsWith("/logs/stream"))).toBe(false);
});

test("运行图自动折返并跟随构建状态", async ({ page }, testInfo) => {
  const state = await mockApi(page);
  const build = state.builds[0];
  build.status = "running";
  const titles = ["创建构建", "审批", "调度 Runner", "Runner 执行", "生成安装包", "上传最终制品",
    "上传校验和", "服务端读回校验", "QA 验收", "通道准入门禁", "发布单治理"];
  await page.route("**/api/builds/build-pending", route => route.fulfill({ json: build }));
  await page.route("**/builds/build-pending/execution-graph", route => route.fulfill({ json: {
    buildId: build.id, edges: [], nodes: titles.map((title, index) => ({
      id: String(index), title, summary: "说明 " + title,
      status: index < 3 || build.status === "succeeded" ? "succeeded" : index === 3 ? "running" : "pending",
    })),
  }}));
  await page.goto("/builds?build=build-pending&tab=graph");
  const graph = page.locator(".vela-execution-graph");
  await expect(graph.locator(".vela-graph-spinner")).toHaveCount(1);
  await expect(graph.locator(".to-down").first()).toBeVisible();
  if (testInfo.project.name === "chromium") await expect(graph.locator(".to-left").first()).toBeVisible();
  expect(await graph.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await graph.getByRole("button", {name:/Runner 执行/}).click();
  await expect(page.getByText("说明 Runner 执行")).toBeVisible();
  build.status = "succeeded";
  await expect(graph.getByRole("status")).toHaveText("已完成 11 / 11", {timeout: 12000});
  await expect(graph.locator(".vela-graph-spinner")).toHaveCount(0);
});
