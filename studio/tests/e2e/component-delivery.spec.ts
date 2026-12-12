import { expect, test } from "@playwright/test";

test("组件交付切换标签只显示活动面板并保留安全空态", async ({ page }) => {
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
  await page.getByRole("button", { name: "仓库设置" }).click();
  await page.getByRole("tab", { name: "原始存储", exact: true }).click();
  await expect(page.getByText("原始对象未核验")).toBeVisible();
  await page.getByRole("button", { name: "使用说明" }).click();
  await expect(page.getByText(/原始对象不能直接用于产品组装/)).toBeVisible();
  await page.getByRole("button", { name: "使用说明" }).click();
  await expect(page.getByText("输入仓库中暂无可浏览的原始对象。")).toBeVisible();
  await expect(page.locator('[role="tabpanel"][aria-hidden="true"]')).toBeHidden();
  await page.getByRole("button", { name: "返回制品管理" }).click();
  await page.getByRole("tab", { name: "组件构建记录", exact: true }).click();
  await expect(page.getByRole("button", { name: "创建构建请求", exact: true })).toBeDisabled();
  await expect(page.getByText("尚未配置组件构建策略，创建请求已禁用。请联系管理员配置允许的项目、分支/标签、组件和平台。")).toBeVisible();
  for (const panel of await page.locator('[role="tabpanel"][aria-hidden="true"]').all()) await expect(panel).toBeHidden();
  await page.getByRole("button", { name: "仓库设置" }).click();
  await page.getByRole("tab", { name: "输出存储", exact: true }).click();
  await expect(page.getByRole("region", { name: "当前制品存储状态" })).toContainText("本地文件");
  for (const panel of await page.locator('[role="tabpanel"][aria-hidden="true"]').all()) await expect(panel).toBeHidden();
  await page.getByRole("tab", { name: "输入存储", exact: true }).click();
  await expect(page.getByRole("region", { name: "当前制品存储状态" })).toContainText("未启用");
  for (const panel of await page.locator('[role="tabpanel"][aria-hidden="true"]').all()) await expect(panel).toBeHidden();
  await page.getByRole("button", { name: "返回制品管理" }).click();
  await page.getByRole("tab", { name: "组件库", exact: true }).click();
  await expect(page.getByRole("searchbox", { name: "搜索组件目录" })).toBeVisible();
  await expect(page.getByText("尚无已核验组件。可在「组件构建记录」请求 GitLab 构建，已有文件请使用「手动上传」。")).toBeVisible();
  for (const panel of await page.locator('[role="tabpanel"][aria-hidden="true"]').all()) await expect(panel).toBeHidden();
});
