import { expect, test, type Page } from "@playwright/test";
import type { NotificationItem } from "../../src/types/vela";

const item = (id: string, extra: Partial<NotificationItem> = {}): NotificationItem => ({ id, type: "build.failed", title: `构建通知 ${id}`, message: "构建失败，请查看详情。", severity: "warning", createdAt: "2026-12-08T01:00:00Z", ...extra });
const product = { id: "p", name: "测试产品", targets: ["linux"], components: [], workloads: [], profiles: ["qa"], versions: ["1.0.0"] };
const build = { id: "b", productId: "p", target: "linux", profile: "qa", version: "1.0.0", status: "failed", updatedAt: "2026-12-08T01:00:00Z" };
const release = { id: "r", productId: "p", version: "1.0.0", targetChannel: "beta", targetPlatforms: ["linux"], createdBy: "admin", docsStatus: "draft", artifactsStatus: "pending", repackageStatus: "pending", releaseStatus: "draft", revision: 1, productNotesRevision: 1, engineeringNotesRevision: 1, boundBuilds: [] };
const project = { id: "managed", providerId: "corp", projectId: 42, projectPath: "platform/test", name: "站内信项目", stack: "go", allowedTriggerRefs: ["main"], defaultVariables: {}, notificationRouteIds: [], notifyOn: ["failed"], webhookManaged: true, enabled: true };
const releaseB = { ...release, id: "r-b", version: "2.0.0" };
const projectB = { ...project, id: "managed-b", projectId: 43, projectPath: "platform/second", name: "第二个站内信项目" };
const projectDetailName = (page: Page) => page.locator(".gitlab-project-hub .ant-breadcrumb li").last();

async function setup(page: Page, role = "admin") {
  await page.clock.install();
  await page.addInitScript((value) => localStorage.setItem("packaging.auth", JSON.stringify({ token: `fixture-${value}`, role: value, source: "manual" })), role);
  const state = { items: [item("old")], calls: 0, mutations: [] as string[], fail: false, cursorCalls: [] as string[], delay: false, releaseDelay: undefined as (() => void) | undefined };
  await page.route("**/api/**", async (route) => {
    const req = route.request(); const url = new URL(req.url()); const path = url.pathname;
    const json = (body: unknown, status = 200, headers: Record<string, string> = {}) => route.fulfill({ status, contentType: "application/json", headers: { "Access-Control-Expose-Headers": "X-Vela-Unread-Count,X-Vela-Next-Cursor", ...headers }, body: JSON.stringify(body) });
    if (path === "/api/notifications" && req.method() === "GET") {
      state.calls++;
      if (state.delay) { const snapshot = structuredClone(state.items); await new Promise<void>((done) => { state.releaseDelay = done; }); return json(snapshot); }
      if (state.fail) return json({ error: "fixture offline" }, 503);
      const offset = Number(url.searchParams.get("cursor") || "0"); state.cursorCalls.push(String(offset));
      // Deliberately use 50-record pages to exercise the contract across old UI limits.
      const batch = state.items.slice(offset, offset + 50);
      return json(batch, 200, { "X-Vela-Unread-Count": String(state.items.filter((n) => !n.readAt).length), ...(offset + 50 < state.items.length ? { "X-Vela-Next-Cursor": String(offset + 50) } : {}) });
    }
    if (req.method() === "POST" && path.startsWith("/api/notifications/")) {
      state.mutations.push(path);
      for (const n of state.items) if (path.endsWith("read-all") || path === `/api/notifications/${n.id}/read`) n.readAt = "2026-12-08T02:00:00Z";
      return json({});
    }
    if (path === "/api/auth/config") return json({ enabled: true });
    if (path === "/api/auth/me") return json({ role, permissions: [] });
    if (path === "/api/auth/logout") return json({ status: "ok", revoked: true });
    if (path === "/api/health") return json({ status: "ok" });
    if (path === "/api/capabilities") return json({ windowsSigningConfigured: false });
    if (path === "/api/products") return json([product]);
    if (path === "/api/products/p/manifest") return json(product);
    if (path === "/api/builds") return json([build]);
    if (path === "/api/builds/older") return json({ ...build, id: "older" });
    if (path === "/api/product-releases") return json([release, releaseB]);
    if (path === "/api/product-releases/r") return json(release);
    if (path === "/api/product-releases/r-b") return json(releaseB);
    if (path.startsWith("/api/product-releases/")) return json({}, 404);
    if (path.endsWith("/channels")) return json({ pointers: [], policies: [] });
    if (path === "/api/gitlab-projects") return json([project, projectB]);
    if (path === "/api/gitlab-projects/managed") return json(project);
    if (path === "/api/gitlab-projects/managed-b") return json(projectB);
    if (path.endsWith("/refs")) return json({ branches: [{ name: "main" }], tags: [] });
    if (path === "/api/settings/notification-routing") return json({ enabled: false, routes: [] });
    if (path === "/api/component-versions") return json({ items: [], total: 0 });
    if (path.endsWith("/execution-graph")) return json({ buildId: "b", nodes: [], edges: [] });
    if (path.endsWith("/automation-runs")) return json({ buildId: "b", workflowVersion: 1, nodes: [] });
    if (path.endsWith("/release-check")) return json({ releaseReady: false, checks: [] });
    if (path.endsWith("/reproducibility-report")) return json({ reproducible: false });
    if (path.endsWith("/lock")) return json({ ...build, components: [], workloads: [] });
    return json([]);
  });
  await page.goto("/overview");
  await expect(page.getByRole("button", { name: "通知，1 条未读" })).toBeVisible();
  return state;
}

async function chooseFilter(page: Page, name: string, label: string) {
  await page.locator(".vela-inbox-filters .ant-select").filter({ has: page.getByRole("combobox", { name }) }).click();
  await page.locator(".ant-select-dropdown:visible").getByText(label, { exact: true }).click();
}

async function openNotice(page: Page, id: string) {
  await page.getByRole("button", { name: /^通知，/ }).click();
  const row = page.locator(".vela-notification-card .ant-list-item").filter({ hasText: `构建通知 ${id}` });
  await expect(row).toHaveCount(1);
  await row.getByRole("button", { name: "查看", exact: true }).click();
}

test("同页发布单通知 A→B 立即更新资源，后退恢复 A", async ({ page }) => {
  const state = await setup(page);
  state.items = [item("release-a", { resourceType: "product_release", resourceId: release.id }), item("release-b", { resourceType: "product_release", resourceId: releaseB.id })];
  await page.clock.fastForward(12_000);
  await openNotice(page, "release-a");
  await expect(page).toHaveURL(/release=r(?:&|$)/);
  await expect(page.locator(".vela-content code").getByText(release.id, { exact: true })).toBeVisible();
  // No clock advance or health refresh between clicks: the route must drive rendering.
  await openNotice(page, "release-b");
  await expect(page).toHaveURL(/release=r-b(?:&|$)/);
  await expect(page.locator(".vela-content code").getByText(releaseB.id, { exact: true })).toBeVisible();
  await expect(page.locator(".vela-content code").getByText(release.id, { exact: true })).toHaveCount(0);
  await page.goBack();
  await expect(page.locator(".vela-content code").getByText(release.id, { exact: true })).toBeVisible();
  await openNotice(page, "release-a");
  await expect(page.locator(".vela-content code").getByText(release.id, { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "产品发布单" }).click();
  await openNotice(page, "release-a");
  await expect(page.locator(".vela-content code").getByText(release.id, { exact: true })).toBeVisible();
});

test("同页项目通知 A→B 与历史联动→项目中心", async ({ page }) => {
  const state = await setup(page);
  state.items = [item("project-a", { resourceType: "gitlab_pipeline", metadata: { managedProjectId: project.id } }), item("project-b", { resourceType: "gitlab_pipeline", metadata: { managedProjectId: projectB.id } })];
  await page.clock.fastForward(12_000);
  await openNotice(page, "project-a");
  await expect(page.getByRole("tab", { name: "项目中心", exact: true })).toHaveAttribute("aria-selected", "true");
  await expect(projectDetailName(page)).toHaveText(project.name);
  await page.getByRole("button", { name: "GitLab 项目中心" }).click();
  await expect(page.locator(".gitlab-project-hub .ant-breadcrumb")).toHaveCount(0);
  await openNotice(page, "project-a");
  await expect(projectDetailName(page)).toHaveText(project.name);
  await openNotice(page, "project-b");
  await expect(page).toHaveURL(/managedProject=managed-b(?:&|$)/);
  await expect(projectDetailName(page)).toHaveText(projectB.name);
  await page.getByRole("button", { name: "GitLab 项目中心" }).click();
  await page.locator(".gitlab-project-hub .ant-table").getByRole("button", { name: project.name, exact: true }).click();
  await expect(projectDetailName(page)).toHaveText(project.name);
  await openNotice(page, "project-b");
  await expect(projectDetailName(page)).toHaveText(projectB.name);
  await page.getByRole("tab", { name: "历史联动", exact: true }).click();
  await expect(page.getByRole("tab", { name: "历史联动", exact: true })).toHaveAttribute("aria-selected", "true");
  const search = page.getByRole("textbox", { name: "搜索构建 ID、产品、状态" });
  if (await search.isVisible()) {
    await search.fill("unrelated search");
    await expect(page.getByRole("tab", { name: "历史联动", exact: true })).toHaveAttribute("aria-selected", "true");
  }
  // Reopening the same project must activate its tab even when the URL is unchanged.
  await openNotice(page, "project-b");
  await expect(page.getByRole("tab", { name: "项目中心", exact: true })).toHaveAttribute("aria-selected", "true");
  await expect(projectDetailName(page)).toHaveText(projectB.name);
  await page.getByRole("tab", { name: "历史联动", exact: true }).click();
  await openNotice(page, "project-a");
  await expect(page.getByRole("tab", { name: "项目中心", exact: true })).toHaveAttribute("aria-selected", "true");
  await expect(projectDetailName(page)).toHaveText(project.name);
});

test("历史联动当前项目通知激活项目中心", async ({ page }) => {
  const state = await setup(page);
  state.items = [item("project-current", { resourceType: "gitlab_pipeline", metadata: { managedProjectId: project.id } })];
  await page.clock.fastForward(12_000);
  await openNotice(page, "project-current");
  await expect(page.locator(".vela-content").getByText(project.projectPath, { exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "历史联动", exact: true }).click();
  await expect(page.getByRole("tab", { name: "历史联动", exact: true })).toHaveAttribute("aria-selected", "true");
  await openNotice(page, "project-current");
  await expect(page.getByRole("tab", { name: "项目中心", exact: true })).toHaveAttribute("aria-selected", "true");
  await expect(page.locator(".vela-content").getByText(project.projectPath, { exact: true })).toBeVisible();
});

test("通知查看与单条弹窗可直达资源并标记已读", async ({ page }) => {
  const state = await setup(page);
  state.items = [item("old", { buildId: "b" })];
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await expect.poll(() => state.calls).toBeGreaterThan(1);
  await openNotice(page, "old");
  await expect(page).toHaveURL(/\/builds\?.*build=b/);
  await expect.poll(() => state.mutations).toContain("/api/notifications/old/read");
  state.items.unshift(item("new", { buildId: "older", type: "build.preview_ready", severity: "info" }));
  await page.clock.fastForward(12_000);
  await expect(page.locator(".vela-inbox-toast")).toContainText("构建通知 new");
  await page.locator(".vela-inbox-toast").getByRole("button", { name: "查看详情" }).click();
  await expect(page).toHaveURL(/\/builds\?.*build=older/);
  await expect.poll(() => state.mutations).toContain("/api/notifications/new/read");
});

test("首次基线静默、跨页积压合并、关闭不已读、筛选及个人已读", async ({ page }) => {
  const state = await setup(page);
  await expect(page.locator(".vela-inbox-toast")).toHaveCount(0);
  state.items.unshift(...Array.from({ length: 61 }, (_, i) => item(`new-${i}`, { type: "gitlab.pipeline.failed", severity: "error" })));
  await page.clock.fastForward(12_000);
  await expect(page.locator(".vela-inbox-toast")).toContainText("收到 61 条新通知");
  expect(state.cursorCalls).toContain("50"); expect(state.mutations).toHaveLength(0);
  const box = await page.locator(".vela-inbox-toast").boundingBox(); const viewport = page.viewportSize();
  expect(box && viewport && box.x >= 0 && box.x + box.width <= viewport.width + 1).toBeTruthy();
  if (test.info().project.name === "mobile-chrome") expect(box && viewport && box.y + box.height <= viewport.height - 48).toBeTruthy();
  await page.locator(".vela-inbox-toast .ant-notification-notice-close").click();
  await page.getByRole("button", { name: "通知，62 条未读" }).click();
  const center = page.locator(".vela-notification-card");
  await chooseFilter(page, "通知类型", "build.failed");
  await expect(center.locator(".ant-list-item")).toHaveCount(1); await expect(center).toContainText("62 条未读");
  await center.getByRole("button", { name: "已读", exact: true }).click();
  await expect(page.getByRole("button", { name: "通知，61 条未读" })).toBeVisible();
  await chooseFilter(page, "通知已读状态", "未读");
  await expect(center).toContainText("暂无符合条件的通知");
  await chooseFilter(page, "通知已读状态", "已读");
  await expect(center.locator(".ant-list-item")).toHaveCount(1);
  await chooseFilter(page, "通知严重级别", "错误");
  await expect(center).toContainText("暂无符合条件的通知");
  await center.getByRole("button", { name: "全部已读" }).click();
  await expect(page.getByRole("button", { name: "通知，0 条未读" })).toBeVisible();
  await page.clock.fastForward(12_000); await expect(page.locator(".vela-inbox-toast")).toHaveCount(0);
});

test("隐藏暂停、恢复补拉、失败保留基线并恢复去重", async ({ page }) => {
  const state = await setup(page);
  await page.evaluate(() => { Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" }); document.dispatchEvent(new Event("visibilitychange")); });
  const calls = state.calls; state.items.unshift(item("new")); await page.clock.fastForward(36_000); expect(state.calls).toBe(calls);
  state.fail = true;
  await page.evaluate(() => { Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" }); document.dispatchEvent(new Event("visibilitychange")); });
  await expect.poll(() => state.calls).toBeGreaterThan(calls);
  await expect(page.getByRole("button", { name: "通知，1 条未读" })).toBeVisible();
  state.fail = false; await page.clock.fastForward(12_000);
  await expect(page.locator(".vela-inbox-toast")).toContainText("构建通知 new");
  await page.clock.fastForward(12_000); await expect(page.locator(".vela-inbox-toast")).toHaveCount(0);
});

test("短时多次补拉累计合并到同一个提醒", async ({ page }) => {
  const state = await setup(page);
  state.items.unshift(item("first-new"));
  await page.clock.fastForward(12_000);
  await expect(page.locator(".vela-inbox-toast")).toContainText("构建通知 first-new");
  state.items.unshift(item("second-new"), item("third-new"));
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await expect(page.locator(".vela-inbox-toast")).toContainText("收到 3 条新通知");
  await expect(page.locator(".vela-inbox-toast")).toHaveCount(1);
  expect(state.mutations).toHaveLength(0);
});

test("切号清空通知与弹窗并忽略旧会话延迟响应", async ({ page }) => {
  const state = await setup(page); state.delay = true;
  await page.clock.fastForward(12_000); await expect.poll(() => Boolean(state.releaseDelay)).toBe(true);
  await page.getByRole("button", { name: "认证与角色" }).click();
  await page.getByRole("button", { name: "退出登录" }).click();
  await expect(page).toHaveURL(/\/login$/);
  state.releaseDelay?.();
  await expect(page.locator(".vela-inbox-toast")).toHaveCount(0);
  await page.getByRole("button", { name: "改用访问令牌登录" }).click();
  await page.getByLabel("访问令牌", { exact: true }).fill("fixture-viewer");
  state.delay = false; state.items = [item("other-history")];
  await page.getByRole("button", { name: "进入工作台" }).click();
  await expect(page.getByRole("button", { name: "通知，1 条未读" })).toBeVisible();
  await page.getByRole("button", { name: "通知，1 条未读" }).click();
  await expect(page.locator(".vela-notification-card")).toContainText("other-history");
  await expect(page.locator(".vela-notification-card")).not.toContainText("构建通知 old");
  await expect(page.locator(".vela-inbox-toast")).toHaveCount(0);
});

test("五类安全深链、删除资源与不可信链接回退", async ({ page }) => {
  const state = await setup(page);
  const cases: Array<{ extra: Partial<NotificationItem>; url: RegExp; text: string }> = [
    { extra: { buildId: "b" }, url: /\/builds\?.*build=b/, text: "构建 ID" },
    { extra: { resourceType: "product_release", resourceId: "r" }, url: /\/releases\?.*release=r/, text: "产品说明" },
    { extra: { resourceType: "gitlab_pipeline", metadata: { managedProjectId: "managed" } }, url: /\/integrations\?.*managedProject=managed/, text: "站内信项目" },
    { extra: { type: "storage.unavailable" }, url: /\/storage$/, text: "组件目录" },
    { extra: { resourceType: "notification_route", resourceId: "ops" }, url: /\/notifications$/, text: "通知路由" },
    { extra: { resourceType: "product_release", resourceId: "deleted" }, url: /\/overview$/, text: "资源已不可用或无权访问" },
    { extra: { actionUrl: "https://evil.invalid/" }, url: /\/overview$/, text: "资源已不可用或无权访问" },
  ];
  for (const [i, scenario] of cases.entries()) {
    state.items = [item(`route-${i}`, scenario.extra)]; await page.clock.fastForward(12_000);
    await page.getByRole("button", { name: "通知，1 条未读" }).click();
    await expect(page.locator(".vela-notification-card")).toContainText(`route-${i}`);
    await page.locator(".vela-notification-card").getByRole("button", { name: "查看" }).click();
    await expect(page).toHaveURL(scenario.url); await expect(page.getByText(scenario.text, { exact: false }).first()).toBeVisible();
    const drawer = page.locator(".vela-build-drawer:visible");
    if (await drawer.count()) await drawer.locator(".ant-drawer-close").click();
  }
});
