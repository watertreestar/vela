import { expect, test, type Page } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";

const SCREENSHOT_DIR = path.resolve(process.cwd(), ".tmp", "ui-audit");

const sampleProduct = {
  id: "demo-product",
  name: "Demo Product",
  targets: ["linux", "windows"],
  components: [{ id: "engine", type: "docker-image", required: true, source: { kind: "managed", sourceRef: "demo.engine" } }],
};

const sampleRelease = {
  id: "rel-1",
  productId: "demo-product",
  version: "2.4.0",
  targetChannel: "beta",
  targetPlatforms: ["linux", "windows"],
  createdBy: "admin",
  docsStatus: "draft",
  artifactsStatus: "pending",
  repackageStatus: "pending",
  releaseStatus: "open",
  revision: 1,
  productNotesRevision: 1,
  engineeringNotesRevision: 1,
  productNotes: { releaseTitle: "2.4.0 Beta", releaseNotesMarkdown: "Notes", changeItems: [], confirmed: false },
  engineeringNotes: { migrationGuide: "", noMigrationRequired: true, breakingChanges: [], noBreakingChanges: true, baselineComponentCommits: {}, confirmed: false },
  boundBuilds: [],
};

const sampleGitLabProject = {
  id: "managed-1",
  providerId: "corp",
  projectId: 42,
  projectPath: "platform/worker",
  name: "Worker Service",
  stack: "go",
  allowedTriggerRefs: ["main"],
  defaultVariables: {},
  notificationRouteIds: [],
  notifyOn: ["failed"],
  webhookManaged: true,
  enabled: true,
};

const sampleSecretRef = {
  id: "gitlab-reader",
  name: "GitLab 制品读取",
  secretRef: "secret:gitlab/reader",
  purpose: "读取制品",
  owner: "platform",
  status: "enabled",
  version: "v1",
  lastCheckAt: new Date().toISOString(),
  lastSuccessAt: new Date().toISOString(),
};

const sampleUser = {
  id: "usr_admin",
  username: "admin",
  displayName: "系统管理员",
  role: "admin",
  enabled: true,
  updatedAt: "2026-12-06T12:00:00Z",
};

async function installMockAPI(page: Page, options: { oidcEnabled?: boolean } = {}) {
  await page.route("**/api/**", async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const pathname = url.pathname;
    const method = req.method();

    if (pathname === "/api/health") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: "ok" }) });
    }
    if (pathname === "/api/capabilities") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ windowsSigningConfigured: false }) });
    }
    if (pathname === "/api/auth/config") {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          enabled: true,
          localLoginEnabled: true,
          oidcEnabled: Boolean(options.oidcEnabled),
          staticTokenLoginEnabled: true,
          authorizationUrl: options.oidcEnabled ? "https://idp.example.com/authorize" : "",
          tokenUrl: options.oidcEnabled ? "https://idp.example.com/token" : "",
          clientId: options.oidcEnabled ? "vela-studio" : "",
          responseType: "code",
          scope: "openid profile email",
        }),
      });
    }
    if (pathname === "/api/auth/login" && method === "POST") {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          token: "pps_e2e_local_session",
          expiresAt: "2026-12-07T00:00:00Z",
          user: sampleUser,
        }),
      });
    }
    if (pathname === "/api/users" && method === "GET") {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ items: [sampleUser] }),
      });
    }
    if (pathname === "/api/products") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([sampleProduct]) });
    }
    if (pathname.endsWith("/manifest")) {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(sampleProduct) });
    }
    if (pathname.endsWith("/config-files")) {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ items: [], resolved: [] }) });
    }
    if (pathname === "/api/product-releases") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([sampleRelease]) });
    }
    if (pathname.endsWith("/channels")) {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ pointers: [], policies: [] }) });
    }
    if (pathname === "/api/gitlab-projects") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([sampleGitLabProject]) });
    }
    if (pathname.includes("/api/gitlab-projects/") && pathname.endsWith("/refs")) {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ branches: [{ name: "main", commitSha: "abc123456789" }], tags: [] }) });
    }
    if (pathname.includes("/api/gitlab-projects/") && pathname.endsWith("/pipelines")) {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([]) });
    }
    if (pathname === "/api/oci-registries") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ items: [], total: 0 }) });
    }
    if (pathname === "/api/secret-references") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([sampleSecretRef]) });
    }
    if (pathname === "/api/secret-references/readiness") {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ status: "ready", total: 1, enabled: 1, healthy: 1, inUse: 1, backendEnabled: true, inventoryComplete: true }),
      });
    }
    if (pathname === "/api/settings/notification-routing") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ enabled: true, routes: [] }) });
    }
    if (pathname === "/api/notification-deliveries") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([]) });
    }
    if (pathname === "/api/settings/secret-backend") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ backend: "env", envPrefix: "VELA_", origin: "managed" }) });
    }
    if (pathname === "/api/settings/auth") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ enabled: true, bootstrapRecovery: false, origin: "managed" }) });
    }
    if (pathname === "/api/settings/artifact-storage" || pathname === "/api/settings/component-storage") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ backend: "local", origin: "bootstrap" }) });
    }
    return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([]) });
  });
}

async function assertLayoutAndTokens(page: Page, routeName: string, projectName: string) {
  const metrics = await page.evaluate(() => {
    const html = document.documentElement;
    const rootStyle = getComputedStyle(html);
    const bodyStyle = getComputedStyle(document.body);
    const h1 = document.querySelector("h1");
    const h1Size = h1 ? Number.parseFloat(getComputedStyle(h1).fontSize) : null;
    const primaryBtn = document.querySelector(".ant-btn-primary:not(:disabled)") as HTMLElement | null;
    const tableTh = document.querySelector(".vela-table-surface .ant-table-thead th") as HTMLElement | null;
    const bodySize = Number.parseFloat(bodyStyle.fontSize);
    const dividers = document.querySelectorAll("hr, .ant-divider").length;
    const infoAlerts = document.querySelectorAll(".ant-alert-info").length;
    const errorAlerts = document.querySelectorAll(".ant-alert-error").length;
    return {
      overflowX: html.scrollWidth - window.innerWidth,
      bodyBg: bodyStyle.backgroundColor,
      bodyColor: bodyStyle.color,
      bodySize,
      h1Size,
      dividers,
      infoAlerts,
      errorAlerts,
      tokens: {
        bgCanvas: rootStyle.getPropertyValue("--vela-bg-canvas").trim(),
        bgSubtle: rootStyle.getPropertyValue("--vela-bg-subtle").trim(),
        textPrimary: rootStyle.getPropertyValue("--vela-text-primary").trim(),
        borderDefault: rootStyle.getPropertyValue("--vela-border-default").trim(),
        brandPrimary: rootStyle.getPropertyValue("--vela-brand-primary").trim(),
        radiusMd: rootStyle.getPropertyValue("--vela-radius-md").trim(),
      },
      primaryBtnBg: primaryBtn ? getComputedStyle(primaryBtn).backgroundColor : null,
      tableThBg: tableTh ? getComputedStyle(tableTh).backgroundColor : null,
    };
  });

  expect(metrics.overflowX, `${projectName} ${routeName} horizontal overflow`).toBeLessThanOrEqual(1);
  expect(metrics.tokens, `${projectName} ${routeName} semantic CSS tokens exposed on :root`).toEqual({
    bgCanvas: "#ffffff",
    bgSubtle: "#f8faff",
    textPrimary: "#19243a",
    borderDefault: "#dae2f0",
    brandPrimary: "#2458d5",
    radiusMd: "5px",
  });
  expect(metrics.bodyBg, `${projectName} ${routeName} body bg matches --vela-bg-canvas`).toBe("rgb(255, 255, 255)");
  expect(metrics.bodyColor, `${projectName} ${routeName} body color matches --vela-text-primary`).toBe("rgb(25, 36, 58)");
  if (metrics.primaryBtnBg !== null) {
    expect(metrics.primaryBtnBg, `${projectName} ${routeName} primary button matches --vela-brand-primary`).toBe("rgb(36, 88, 213)");
  }
  if (metrics.tableThBg !== null) {
    expect(metrics.tableThBg, `${projectName} ${routeName} table header matches --vela-bg-subtle`).toBe("rgb(248, 250, 255)");
  }
  expect(metrics.bodySize, `${projectName} ${routeName} body font size`).toBeGreaterThanOrEqual(12);
  expect(metrics.bodySize, `${projectName} ${routeName} body font size`).toBeLessThanOrEqual(14);
  if (metrics.h1Size !== null) {
    expect(metrics.h1Size, `${projectName} ${routeName} header-integrated h1 size`).toBeGreaterThanOrEqual(14);
    expect(metrics.h1Size, `${projectName} ${routeName} header-integrated h1 size`).toBeLessThanOrEqual(16);
  }
  expect(metrics.dividers, `${projectName} ${routeName} zero Divider/hr`).toBe(0);
  expect(metrics.infoAlerts, `${projectName} ${routeName} zero info Alert walls`).toBe(0);
  expect(metrics.errorAlerts, `${projectName} ${routeName} zero loud error Alert banners`).toBe(0);
  const cleanHeadingMetrics = await page.evaluate(() => {
    const main = document.querySelector("main.vela-content");
    let pageWrappingCards = 0;
    if (main) {
      for (const el of main.querySelectorAll("div, section, article, main, .ant-card")) {
        if (el.closest(".vela-table-surface, .ant-table-wrapper, .ant-upload-drag, .vela-json-workbench, .vela-code-block, .ant-select, .ant-input-affix-wrapper, .ant-radio-group")) continue;
        const cs = getComputedStyle(el);
        const rect = el.getBoundingClientRect();
        const hasFullBorder =
          parseFloat(cs.borderTopWidth) > 0 &&
          parseFloat(cs.borderRightWidth) > 0 &&
          parseFloat(cs.borderBottomWidth) > 0 &&
          parseFloat(cs.borderLeftWidth) > 0;
        if (hasFullBorder && rect.width >= 320 && rect.height >= 44) {
          pageWrappingCards += 1;
        }
      }
    }
      const headerBtnHeights = Array.from(document.querySelectorAll("header button.ant-btn"))
        .map((b) => Math.round(b.getBoundingClientRect().height))
        .filter((h) => h > 0);
      const spacedTwoCharButtons = Array.from(document.querySelectorAll("button.ant-btn"))
        .map((b) => (b.textContent || "").trim())
        .filter((t) => /^[\u4e00-\u9fff]\s+[\u4e00-\u9fff]$/.test(t));
      return {
      trailKickers: document.querySelectorAll(".vela-page-trail, .advanced-workload-kicker").length,
      contentPageHeadings: document.querySelectorAll("main .vela-page-heading, main h1").length,
      checkPageButtons: Array.from(document.querySelectorAll("button")).filter((b) => b.textContent?.trim() === "检查本页").length,
      pageWrappingCards,
      bodyFont: getComputedStyle(document.body).fontFamily,
      headerBtnHeights: Array.from(new Set(headerBtnHeights)),
      spacedTwoCharButtons,
    };
  });
  expect(cleanHeadingMetrics.trailKickers, `${projectName} ${routeName} zero AI kicker labels`).toBe(0);
  expect(cleanHeadingMetrics.contentPageHeadings, `${projectName} ${routeName} zero standalone page headings inside main content`).toBe(0);
  expect(cleanHeadingMetrics.checkPageButtons, `${projectName} ${routeName} zero repetitive 检查本页 buttons`).toBe(0);
  expect(cleanHeadingMetrics.pageWrappingCards, `${projectName} ${routeName} zero page-wrapping bordered cards (unified flat canvas)`).toBe(0);
  expect(cleanHeadingMetrics.bodyFont, `${projectName} ${routeName} unified Inter + Noto Sans SC variable stack`).toContain("Inter Variable");
  expect(cleanHeadingMetrics.bodyFont, `${projectName} ${routeName} unified Inter + Noto Sans SC variable stack`).toContain("Noto Sans SC Variable");
  expect(cleanHeadingMetrics.headerBtnHeights.length, `${projectName} ${routeName} uniform header button height`).toBeLessThanOrEqual(1);
  expect(cleanHeadingMetrics.spacedTwoCharButtons, `${projectName} ${routeName} zero 2-char Chinese auto-spaced buttons`).toEqual([]);
}

test("UI 样式、布局与低噪点验收闭环覆盖全部核心路由", async ({ page }, testInfo) => {
  test.slow();
  const errors: string[] = [];
  page.on("pageerror", (err) => errors.push(`pageerror: ${err.message}`));
  page.on("console", (msg) => {
    if (msg.type() === "error") errors.push(`console.error: ${msg.text()}`);
  });

  await installMockAPI(page, { oidcEnabled: true });
  fs.mkdirSync(SCREENSHOT_DIR, { recursive: true });

  await page.goto("/overview");
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole("heading", { name: "登录工作台" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  const login = page.locator(".vela-login-shell");
  const width = await login.evaluate(async node => {
    const background = getComputedStyle(node, "::before").backgroundImage;
    const image = new Image();
    image.src = background.slice(5, -2);
    await image.decode();
    return image.naturalWidth;
  });
  expect(width).toBeGreaterThan(1200);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await expect(page.locator(".vela-login-stage")).toHaveCSS("animation-name", "none");
  await page.screenshot({
    path: path.join(SCREENSHOT_DIR, `${testInfo.project.name}-login.png`),
    fullPage: false,
  });
  await page.getByLabel("用户名").fill("admin");
  await page.getByLabel("密码").fill("AdminPass123!");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page).toHaveURL(/\/overview/);
  if (testInfo.project.name === "chromium") {
    await expect(page.locator("#admin-sidebar .ant-menu-item")).toHaveCount(10);
    await expect(page.locator(".ant-menu-item-group").filter({ hasText: "系统设置" }).getByRole("menuitem", { name: "导航：仓库设置" })).toHaveCount(1);
  }

  const routes = ["/overview", "/builds", "/releases", "/storage", "/repositories", "/products", "/integrations", "/runners", "/security", "/audit"];
  for (const route of routes) {
    await page.goto(route);
    await expect(page.locator("h1").first()).toBeVisible();
    await assertLayoutAndTokens(page, route, testInfo.project.name);
    await expect(page.locator("main.vela-content")).toHaveCSS("background-color", "rgb(244, 247, 253)");
    if (["/builds", "/releases", "/storage", "/integrations", "/runners", "/audit"].includes(route)) {
      const surface = page.locator(".vela-table-surface:visible").first();
      await expect(surface).toHaveCSS("background-color", "rgb(255, 255, 255)");
      await expect(surface).not.toHaveCSS("box-shadow", "none");
    }
    if (route === "/products") {
      await expect(page.locator(".product-actions > .ant-select")).toBeInViewport({ratio:1});
      await expect(page.getByRole("button", {name:"发起构建"})).toBeInViewport({ratio:1});
    }
    if (testInfo.project.name === "chromium" || route === "/releases" || route === "/users") {
      const slug = route.replace(/\//g, "") || "root";
      await page.screenshot({
        path: path.join(SCREENSHOT_DIR, `${testInfo.project.name}-${slug}.png`),
        fullPage: false,
      });
    }
  }

  expect(errors, `Unexpected console/page errors: ${errors.join("\n")}`).toEqual([]);
});

test("递进交互闭环：列表页不同屏展开编辑器，通过 Modal/Drawer/Breadcrumb 递进", async ({ page }) => {
  await installMockAPI(page, { oidcEnabled: true });

  // 1. Unauthenticated access redirects cleanly to full-screen /login -> returns to intended /releases after login
  await page.goto("/releases");
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole("heading", { name: "登录工作台" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByText("AUTH_REQUIRED")).toHaveCount(0);
  await expect(page.getByText("不可自动重试")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "使用 OIDC 单点登录" })).toBeVisible();
  await page.getByLabel("用户名").fill("admin");
  await page.getByLabel("密码").fill("AdminPass123!");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page).toHaveURL(/\/releases/);

  // 2. Product Releases: Level-1 Table -> Modal create -> Level-2 Detail with Breadcrumb return
  await expect(page.getByRole("button", { name: "2.4.0 / Beta" })).toBeVisible();
  await expect(page.getByLabel("发布版本")).toHaveCount(0);
  await page.getByRole("button", { name: /新建发布单/ }).click();
  await expect(page.getByRole("dialog", { name: "新建发布单" })).toBeVisible();
  await page.getByRole("dialog", { name: "新建发布单" }).getByRole("button", { name: /^取\s*消$/ }).click();
  await page.getByRole("button", { name: "2.4.0 / Beta" }).click();
  await expect(page.getByRole("button", { name: "发布说明", exact: true })).toBeVisible();
  await page.getByRole("button", { name: /产品发布单/ }).click();
  await expect(page.getByRole("button", { name: "2.4.0 / Beta" })).toBeVisible();

  // 2. GitLab Project Hub: Level-1 Table -> Level-2 Pipelines with Breadcrumb return
  await page.goto("/integrations");
  await expect(page.getByRole("button", { name: "Worker Service" })).toBeVisible();
  await expect(page.getByRole("button", { name: "触发流水线" })).toHaveCount(0);
  await page.getByRole("button", { name: "Worker Service" }).click();
  await expect(page.getByRole("button", { name: "触发流水线" })).toBeVisible();
  await page.getByRole("button", { name: /GitLab 项目中心/ }).click();
  await expect(page.getByRole("button", { name: "Worker Service" })).toBeVisible();

  // 3. Secret References: Pure Table -> Detail Drawer (no split-pane)
  await page.goto("/secrets");
  await expect(page.getByText("GitLab 制品读取")).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.getByRole("button", { name: /详\s*情/ }).click();
  await expect(page.getByRole("dialog", { name: "GitLab 制品读取" })).toBeVisible();

  // 4. Users: Pure Table -> Create User Drawer
  await page.goto("/users");
  await expect(page.getByText("系统管理员")).toBeVisible();
  await expect(page.getByLabel("初始密码")).toHaveCount(0);
  await page.getByRole("button", { name: /新建用户/ }).click();
  await expect(page.getByRole("dialog", { name: "新建内置用户" })).toBeVisible();

  // 5. Product Config: Structured UI-first workbench (no raw JSON on first screen; Drawer on demand)
  await page.goto("/products");
  await page.getByRole("button", { name: "编辑产品" }).click();

  await expect(page.getByLabel("产品名称")).toBeVisible();
  await expect(page.getByLabel("产品配置 JSON")).toHaveCount(0);
  await page.getByRole("button", { name: /查看 JSON 源码/ }).click();
  await expect(page.getByRole("dialog", { name: "产品配置源码（JSON）" })).toBeVisible();
  await page.keyboard.press("Escape");
  await page.locator(".ant-steps-item").filter({ hasText: /组件来源/ }).click();
  await expect(page.getByRole("button", { name: "配置" }).first()).toBeVisible();

  // 6. Manual Uploads & Audit: List-first with on-demand Drawer / More Filters
  await page.goto("/uploads");
  await expect(page.getByLabel("保留天数")).toHaveCount(0);
  await page.getByRole("button", { name: /上传制品/ }).click();
  await expect(page.getByRole("dialog", { name: "上传制品" })).toBeVisible();
  await page.keyboard.press("Escape");

  await page.goto("/audit");
  await expect(page.getByLabel("构建 ID", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "更多筛选" }).click();
  await expect(page.getByLabel("构建 ID", { exact: true })).toBeVisible();
});


test("双平台发布单的五步导航和缺包构建回程", async ({ page }) => {
  await page.setViewportSize({width: 390, height: 844});
  await installMockAPI(page, { oidcEnabled: true });
  await page.goto("/releases");
  await page.getByLabel("用户名").fill("admin");
  await page.getByLabel("密码").fill("AdminPass123!");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page).toHaveURL(/\/releases/);

  await expect(page.getByRole("button", {name:"新建发布单"})).toBeInViewport({ratio:1});
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.getByRole("button", {name: "2.4.0 / Beta"}).click();
  for (const name of ["发布计划", "发布说明", "正式封包与验证", "审批与发布", "选择发布包"]) {
    const step = page.getByRole("button", {name, exact: true});
    await step.click();
    await expect(step).toHaveAttribute("aria-current", "step");
    if (name === "审批与发布" || name === "正式封包与验证") {
      await expect(page.getByRole("button",{name:"补齐各平台发布包"})).toBeVisible();
      await expect(page.getByLabel("终审意见")).toHaveCount(0);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  }
  await page.locator(".release-platform").nth(1).getByRole("button", {name:"发起构建"}).click();
  await expect(page).toHaveURL(/target=windows/);
  await expect(page.locator('input[value="2.4.0"]')).toBeVisible();
  await page.getByRole("button", {name:"返回发布单"}).click();
  await expect(page.locator(".release-platform")).toHaveCount(2);
});

test("发布草稿在侧栏、后退与面包屑导航中可继续编辑", async ({page}, testInfo) => {
  test.skip(testInfo.project.name !== "chromium", "desktop sidebar");
  await installMockAPI(page, { oidcEnabled: true });
  await page.goto("/releases");
  await page.getByLabel("用户名").fill("admin");
  await page.getByLabel("密码").fill("AdminPass123!");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page).toHaveURL(/\/releases/);

  const menu = (name: string) => page.getByRole("menuitem", {name: "导航：" + name, exact:true});
  await menu("总览").click();
  await menu("产品发布").click();
  await page.getByRole("button", {name:"2.4.0 / Beta"}).click();
  await page.getByRole("button", {name:"发布说明", exact:true}).click();
  await page.getByRole("button", {name:"编辑产品说明"}).click();
  const title = page.getByLabel("发布标题");
  await title.fill("留在本页的草稿");
  await menu("总览").click();
  await page.getByRole("button", {name:"继续编辑"}).click();
  await expect(title).toHaveValue("留在本页的草稿");
  await page.goBack();
  await page.getByRole("button", {name:"继续编辑"}).click();
  await expect(page).toHaveURL(/\/releases/);
  await expect(title).toHaveValue("留在本页的草稿");
  await page.getByRole("button", {name:"产品发布单"}).click();
  await page.getByRole("button", {name:"继续编辑"}).click();
  await expect(title).toHaveValue("留在本页的草稿");
  await menu("总览").click();
  await page.getByRole("button", {name:"放弃修改"}).click();
  await expect(page).toHaveURL(/\/overview/);
});

test("发布单待验收包直达目标通道并返回原发布单", async ({page}) => {
  await installMockAPI(page);
  await page.route("**/api/builds**", async route => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/builds") return route.fulfill({json:[{
      id:"candidate-beta", kind:"candidate", productId:sampleProduct.id, version:sampleRelease.version, target:"linux",
      status:"succeeded", profile:"qa", qaQualification:{status:"unverified"},
    }]});
    if (url.pathname.endsWith("/release-check")) return route.fulfill({json:{
      releaseReady:false, checks:[{id:"release.qa-eligible",status:"blocked",title:"QA"}],
    }});
    return route.fulfill({json:[]});
  });
  await page.goto("/releases");
  await page.getByLabel("用户名").fill("admin");
  await page.getByLabel("密码").fill("AdminPass123!");
  await page.getByRole("button", {name:"登录", exact:true}).click();
  await page.getByRole("button", {name:"2.4.0 / Beta"}).click();
  const check = page.waitForRequest(request => request.url().includes("candidate-beta/release-check?channel=beta"));
  await page.getByRole("button",{name:/查看.*Beta.*门禁/}).click();
  await check;
  const drawer = page.getByRole("dialog",{name:"构建详情"});
  await expect(drawer.getByRole("tab",{name:"发布门禁"})).toHaveAttribute("aria-selected","true");
  await drawer.getByRole("button",{name:"填写验收"}).click();
  await drawer.locator(".gate-editor").getByText("通过",{exact:true}).click();
  await expect(drawer.getByRole("checkbox",{name:"Beta"})).toBeChecked();
  await expect(drawer.getByRole("checkbox",{name:"Stable"})).not.toBeChecked();
  await page.keyboard.press("Escape");
  await expect(drawer).toBeHidden();
  await expect(page.locator(".release-platform")).toHaveCount(2);
});
