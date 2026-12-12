import { expect, test } from "@playwright/test";

test("组件交付切换标签只显示活动面板并保留安全空态", async ({ page }, testInfo) => {
  async function navigate(label: string) {
    if (testInfo.project.name === "mobile-chrome") {
      await page.locator("button[aria-label*='导航']").first().click();
    }
    await page.getByRole("menuitem", { name: "导航：" + label }).click();
    await expect(page.getByRole("heading", { name: label, exact: true })).toBeVisible();
  }
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    const body = path === "/api/component-versions" ? { items: [], total: 0 }
      : path === "/api/settings/artifact-storage" ? { backend: "local", origin: "bootstrap" }
      : path === "/api/settings/component-storage" ? { backend: "", origin: "bootstrap" }
      : path === "/api/health" ? { status: "ok" } : [];
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
  });
  await page.goto("/storage");
  await expect(page.getByRole("tabpanel", { name: "组件库" })).toBeVisible();
  await expect(page.getByRole("button", { name: "仓库设置" })).toHaveCount(0);
  await navigate("仓库设置");
  await expect(page).toHaveURL(/\/repositories$/);
  await expect(page.getByRole("tab", { name: "输入存储", selected: true })).toBeVisible();
  await expect(page.getByRole("tab", { name: "组件库" })).toHaveCount(0);
  await page.getByRole("tab", { name: "原始存储", exact: true }).click();
  await expect(page).toHaveURL(/repositories\?asset=raw/);
  await page.reload();
  await expect(page.getByText("原始对象未核验")).toBeVisible();
  await page.getByRole("button", { name: "使用说明" }).click();
  await expect(page.getByText(/原始对象不能直接用于产品组装/)).toBeVisible();
  await page.getByRole("button", { name: "使用说明" }).click();
  await expect(page.getByText("输入仓库中暂无可浏览的原始对象。")).toBeVisible();
  await expect(page.locator('[role="tabpanel"][aria-hidden="true"]')).toBeHidden();
  await navigate("制品管理");
  await page.getByRole("tab", { name: "组件构建记录", exact: true }).click();
  await expect(page.getByRole("button", { name: "创建构建请求", exact: true })).toBeDisabled();
  await expect(page.getByText("尚未配置组件构建策略，创建请求已禁用。请联系管理员配置允许的项目、分支/标签、组件和平台。")).toBeVisible();
  for (const panel of await page.locator('[role="tabpanel"][aria-hidden="true"]').all()) await expect(panel).toBeHidden();
  await navigate("仓库设置");
  await page.goto("/storage?asset=output");
  await expect(page.getByRole("heading", { name: "仓库设置", exact: true })).toBeVisible();
  await expect(page.getByRole("tab", { name: "输出存储", selected: true })).toBeVisible();
  await expect(page.getByRole("region", { name: "当前制品存储状态" })).toContainText("本地文件");
  for (const panel of await page.locator('[role="tabpanel"][aria-hidden="true"]').all()) await expect(panel).toBeHidden();
  await page.getByRole("tab", { name: "输入存储", exact: true }).click();
  await expect(page.getByRole("region", { name: "当前制品存储状态" })).toContainText("未启用");
  for (const panel of await page.locator('[role="tabpanel"][aria-hidden="true"]').all()) await expect(panel).toBeHidden();
  await navigate("制品管理");
  await page.getByRole("tab", { name: "组件库", exact: true }).click();
  await expect(page.getByRole("searchbox", { name: "搜索组件目录" })).toBeVisible();
  await expect(page.getByText("尚无已核验组件。可在「组件构建记录」请求 GitLab 构建，已有文件请使用「手动上传」。")).toBeVisible();
  for (const panel of await page.locator('[role="tabpanel"][aria-hidden="true"]').all()) await expect(panel).toBeHidden();
});

test("组件构建记录在长字段和人工处理操作下不横向滚动", async ({ page }) => {
  await page.route("**/api/**", async route => {
    const path = new URL(route.request().url()).pathname;
    const body = path === "/api/component-build-requests" ? [{
      id: "req-" + "a".repeat(60), projectPath: "group/" + "service".repeat(16), ref: "main",
      status: "submission_unknown", errorCode: "SUBMISSION_UNKNOWN", message: "timeout".repeat(30),
      expected: [{ componentId: "server".repeat(12), version: "1.0", platform: "linux" }],
      updatedAt: "2026-06-01T00:00:00.123456Z", deadline: "2026-06-02T00:00:00Z",
    }] : path === "/api/component-versions" ? { items: [], total: 0 } : path === "/api/health" ? { status: "ok" } : [];
    await route.fulfill({ json: body });
  });
  await page.goto("/storage?asset=requests");
  const table = page.locator(".component-requests");
  await table.getByRole("button", { name: "处理提交状态" }).click();
  const resolution = page.getByRole("dialog", { name: "处理提交状态" });
  await expect(resolution.getByRole("spinbutton")).toHaveCount(0);
  await resolution.getByText("已生成流水线", {exact:true}).click();
  await expect(resolution.getByRole("spinbutton")).toBeVisible();
  await resolution.getByText("确认提交失败").click();
  await expect(resolution.getByRole("spinbutton")).toHaveCount(0);
  await expect(resolution.getByRole("button", {name:"标记失败"})).toBeDisabled();
  await page.keyboard.press("Escape");
  await expect(resolution).toBeHidden();
  for (const width of [1280, 1024, 768, 390]) {
    await page.setViewportSize({ width, height: 850 });
    await expect.poll(() => table.evaluate(table => {
      const box = table.getBoundingClientRect();
      const nodes = table.querySelectorAll(".ant-table-content, td, button, input, .vela-num-cell, .vela-primary-cell-sub");
      return [...nodes].filter(node => {
        const rect = node.getBoundingClientRect();
        return rect.width && (rect.left < box.left - 1 || rect.right > box.right + 1 || node.scrollWidth > node.clientWidth + 1);
      }).map(node => node.className);
    }), { message: String(width) }).toEqual([]);
  }
});

test("组件请求按项目、输出、确认推进，返回保留内容且仅最终提交触发请求", async ({ page }) => {
  const submissions: unknown[] = [];
  await page.route("**/api/**", async route => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (request.method() === "POST" && path === "/api/component-build-requests") submissions.push(request.postDataJSON());
    const body = path === "/api/component-build-policy" ? [{providerId:"test", project:"org/engine", refs:["main"], componentIds:["engine"], platforms:["linux"], variableKeys:["PROFILE"]}]
      : path === "/api/component-versions" ? {items:[],total:0} : path === "/api/health" ? {status:"ok"} : [];
    await route.fulfill({json:body});
  });
  await page.goto("/storage?asset=requests");
  await page.getByRole("button",{name:"创建构建请求"}).click();
  const editor = page.getByRole("dialog", {name:"创建组件构建请求"});
  const next = editor.getByRole("button",{name:"下一步"});
  await expect(next).toBeDisabled();
  async function select(label: string, option: string) {
    await editor.getByRole("combobox", {name:label, exact:true}).click();
    await page.locator(".ant-select-dropdown:visible .ant-select-item-option").filter({hasText:option}).click();
  }
  await select("允许的项目","org/engine");
  await editor.getByRole("combobox", {name:"分支或标签"}).fill("main");
  await next.click();
  await select("组件 1","engine");
  await editor.getByLabel("版本 1").fill("1.2.3");
  await select("平台 1","linux");
  await next.click();
  await expect(editor.getByText("engine · 1.2.3 · linux")).toBeVisible();
  await editor.getByRole("button",{name:"上一步"}).click();
  await expect(editor.getByLabel("版本 1")).toHaveValue("1.2.3");
  await next.click();
  expect(submissions).toHaveLength(0);
  await editor.getByRole("button",{name:"提交构建请求"}).click();
  await expect(editor).toBeHidden();
  expect(submissions).toEqual([expect.objectContaining({project:"org/engine",ref:"main",expected:[{componentId:"engine",version:"1.2.3",platform:"linux"}]})]);
});

test("组件请求自动入库，查看本次结果并清除筛选，不重复提交", async ({page}) => {
  let ready = false;
  let posts = 0;
  const searches: string[] = [];
  await page.route("**/api/**", async route => {
    const request = route.request();
    if (request.method() === "POST") posts++;
    const url = new URL(request.url());
    if (url.pathname === "/api/component-versions") searches.push(url.searchParams.get("search") || "");
    const body = url.pathname === "/api/component-build-requests"
      ? [{id:"cr-abc", projectPath:"org/api", ref:"main", status:ready ? "succeeded" : "running", expected:[]}]
      : url.pathname === "/api/component-versions" ? {items:[],total:0}
      : url.pathname === "/api/health" ? {status:"ok"} : [];
    await route.fulfill({json:body});
  });
  await page.goto("/storage?asset=requests");
  await expect(page.getByText("自动更新中")).toBeVisible();
  ready = true;
  await page.getByRole("button", {name:"查看已收录组件"}).click({timeout:15000});
  const query = page.getByLabel("搜索组件目录");
  await expect(query).toHaveValue("cr-abc");
  await expect.poll(() => searches.at(-1)).toBe("cr-abc");
  await query.fill("");
  await query.press("Enter");
  await expect.poll(() => searches.at(-1)).toBe("");
  expect(posts).toBe(0);
});
