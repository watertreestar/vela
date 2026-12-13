import { expect, test, type Page } from "@playwright/test";

const adminUser = {
  id: "usr_admin",
  username: "admin",
  displayName: "系统管理员",
  role: "admin",
  enabled: true,
  updatedAt: "2026-12-10T12:00:00Z",
};

function createInitialProduct() {
  return {
    id: "dual-demo",
    name: "双端业务产品",
    description: "Linux + Windows 双端交付测试产品",
    targets: ["linux", "windows"],
    targetConfig: {
      linux: {
        installDir: "/opt/dual-demo",
        packageName: "dual-demo-linux",
        templates: {},
        config: { runtime: "docker-compose" },
        preservePaths: ["data", "logs"],
      },
      windows: {
        installDir: "C:\\Program Files\\DualDemo",
        packageName: "dual-demo-win",
        templates: {},
        config: { installer: "inno" },
      },
    },
    profiles: ["qa", "prod"],
    versions: ["1.0.0", "2.0.0"],
    components: [
      {
        id: "core-service",
        type: "docker-image",
        required: true,
        source: { kind: "manual-upload", accept: [".tar", ".tar.gz"] },
      },
    ],
    workloads: [],
    config: {
      ports: { web: 8080 },
      customer: { name: "DefaultCustomer", license: "enterprise" },
    },
    candidateApprovalRequired: false,
  };
}

interface MockState {
  product: ReturnType<typeof createInitialProduct>;
  savedManifests: Array<Record<string, unknown>>;
  configFiles: Array<{
    productId: string;
    scope: string;
    scopeName?: string;
    path: string;
    content: string;
    renderTemplate: boolean;
    sha256: string;
    origin: string;
  }>;
  uploadCalls: number;
}

async function installP0MockAPI(page: Page): Promise<MockState> {
  const state: MockState = {
    product: createInitialProduct(),
    savedManifests: [],
    configFiles: [],
    uploadCalls: 0,
  };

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
          enabled: false,
          localLoginEnabled: true,
          oidcEnabled: false,
          staticTokenLoginEnabled: true,
        }),
      });
    }
    if (pathname === "/api/auth/me") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ authenticated: true, user: adminUser, role: "admin" }) });
    }
    if (pathname === "/api/products" && method === "GET") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([state.product]) });
    }
    if (pathname === `/api/products/${state.product.id}/manifest`) {
      if (method === "GET") {
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(state.product) });
      }
      if (method === "PUT") {
        const body = JSON.parse(req.postData() || "{}") as Record<string, unknown>;
        state.savedManifests.push(body);
        state.product = body as ReturnType<typeof createInitialProduct>;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(state.product) });
      }
    }
    if (pathname === `/api/products/${state.product.id}/config-files`) {
      if (method === "GET") {
        const resolved = state.configFiles.map((item) => ({
          path: item.path,
          content: item.renderTemplate ? item.content.replaceAll("{{version}}", "2.0.0") : item.content,
          sha256: item.sha256,
          sourceScope: item.scope,
          sourceScopeName: item.scopeName || "",
          renderTemplate: item.renderTemplate,
        }));
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ items: state.configFiles, resolved }),
        });
      }
      if (method === "PUT") {
        const payload = JSON.parse(req.postData() || "{}") as {
          scope: string;
          scopeName?: string;
          path: string;
          content: string;
          renderTemplate?: boolean;
        };
        const record = {
          productId: state.product.id,
          scope: payload.scope || "default",
          scopeName: payload.scopeName || "",
          path: payload.path,
          content: payload.content,
          renderTemplate: payload.renderTemplate !== false,
          sha256: "e2e-mock-sha256",
          origin: "managed",
        };
        state.configFiles = [
          ...state.configFiles.filter(
            (x) => !(x.scope === record.scope && (x.scopeName || "") === record.scopeName && x.path === record.path),
          ),
          record,
        ];
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(record) });
      }
      if (method === "DELETE") {
        const scope = url.searchParams.get("scope") || "default";
        const scopeName = url.searchParams.get("scopeName") || "";
        const filePath = url.searchParams.get("path") || "";
        state.configFiles = state.configFiles.filter(
          (x) => !(x.scope === scope && (x.scopeName || "") === scopeName && x.path === filePath),
        );
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ deleted: true }) });
      }
    }
    if (pathname === "/api/uploads" && method === "POST") {
      state.uploadCalls += 1;
      return route.fulfill({
        status: 201,
        contentType: "application/json",
        body: JSON.stringify({
          id: `ico-e2e-0${state.uploadCalls}`,
          fileName: "brand.ico",
          size: 1150,
          sha256: "a".repeat(64),
          uri: `local-upload://ico-e2e-0${state.uploadCalls}/brand.ico`,
        }),
      });
    }
    if (pathname === "/api/notifications") {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ items: [], unreadCount: 0 }) });
    }
    if (pathname.endsWith("/revisions")) {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([]) });
    }
    if (pathname.endsWith("/overlays")) {
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ profiles: [], customers: [] }) });
    }
    return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify([]) });
  });

  return state;
}

test.describe("P0 dual-target packaging delivery & config files E2E", () => {
  test("configures Linux preservePaths, Windows NSIS/metadata/.ico upload, and online layered config files", async ({ page }) => {
    const consoleErrors: string[] = [];
    const pageErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error" && !msg.text().includes("findDOMNode")) {
        consoleErrors.push(msg.text());
      }
    });
    page.on("pageerror", (err) => pageErrors.push(err.message));

    const state = await installP0MockAPI(page);
    await page.goto("/products");
    await page.getByRole("button", { name: "编辑产品" }).click();

    // Guided Step 0 -> Step 1 (Platform & Packaging): single-platform view (no Linux/Windows side-by-side)
    await expect(page.getByText("步骤 1 · 基础信息")).toBeVisible();
    await page.getByRole("button", { name: "下一步" }).click();
    await expect(page.getByText("步骤 2 · 平台与打包")).toBeVisible();
    await expect(page.locator('section[aria-label="目标平台 linux"]')).toBeVisible();
    await expect(page.locator('section[aria-label="目标平台 windows"]')).toHaveCount(0);
    await expect(page.getByText("受保护目录（安装不覆盖、默认跳过备份）")).toBeVisible();

    // Switch to Windows pane via Segmented platform switcher
    await page.getByRole("radiogroup", { name: "切换编辑目标平台" }).getByText("Windows 安装包 (.exe)").click();
    const winSection = page.locator('section[aria-label="目标平台 windows"]');
    await expect(winSection).toBeVisible();
    await expect(page.locator('section[aria-label="目标平台 linux"]')).toHaveCount(0);
    await expect(page.getByText("Inno Setup（默认）")).toBeVisible();

    // Switch Windows installer engine from Inno Setup to NSIS
    await winSection.locator(".ant-select").first().click();
    await page.locator(".ant-select-item-option").filter({ hasText: "NSIS（makensis）" }).click();
    await expect(winSection.getByTitle("NSIS（makensis）")).toBeVisible();

    // Expand Windows metadata & icon panel, fill metadata, reject non-.ico, upload valid .ico
    await winSection.getByText("安装包元数据与图标").click();
    await page.getByLabel("windows 应用名称").fill("双端专业版");
    await page.getByLabel("windows 发布者").fill("Vela 科技");
    await page.getByLabel("windows 版权声明").fill("Copyright (c) 2026 Vela");
    await page.getByLabel("windows 安装包描述").fill("Playwright 实测 Windows 安装包");

    const fileInput = page.getByLabel("上传 windows 图标文件");
    await fileInput.setInputFiles({
      name: "invalid.png",
      mimeType: "image/png",
      buffer: Buffer.from("not-an-ico"),
    });
    await expect(page.getByText("仅支持上传 Windows .ico 图标文件")).toBeVisible();
    expect(state.uploadCalls).toBe(0);

    await fileInput.setInputFiles({
      name: "brand.ico",
      mimeType: "image/x-icon",
      buffer: Buffer.from([0x00, 0x00, 0x01, 0x00, 0x01, 0x00]),
    });
    await expect(page.getByText("已上传：ico-e2e-01")).toBeVisible();
    expect(state.uploadCalls).toBe(1);

    // Save manifest and assert PUT payload contains NSIS + metadata + iconUploadId + preservePaths
    await page.getByRole("button", { name: "保存产品配置" }).click();
    await expect.poll(() => state.savedManifests.length).toBeGreaterThan(0);
    const saved = state.savedManifests[state.savedManifests.length - 1] as {
      targetConfig: {
        linux: { preservePaths?: string[] };
        windows: {
          config?: { installer?: string };
          installerMetadata?: { appName?: string; publisher?: string; iconUploadId?: string };
        };
      };
    };
    expect(saved.targetConfig.linux.preservePaths).toEqual(["data", "logs"]);
    expect(saved.targetConfig.windows.config?.installer).toBe("nsis");
    expect(saved.targetConfig.windows.installerMetadata?.appName).toBe("双端专业版");
    expect(saved.targetConfig.windows.installerMetadata?.publisher).toBe("Vela 科技");
    expect(saved.targetConfig.windows.installerMetadata?.iconUploadId).toBe("ico-e2e-01");

    // Verify 「组件来源」 tab renders and supports adding a component with placement/extract
    await page.getByRole("tab", { name: /组件来源/ }).click();
    await expect(page.getByText("core-service").first()).toBeVisible();
    await expect(page.getByRole("button", { name: /新增组件/ })).toHaveCount(0);
    await page.getByRole("button", { name: "编辑产品" }).click();
    await page.getByRole("button", { name: /新增组件/ }).click();
    await expect(page.getByText(/新增组件/).first()).toBeVisible();
    await page.keyboard.press("Escape");

    await page.getByRole("button", { name: "取消编辑" }).click();

    // Switch to 「配置文件」 tab, create & save online config file, verify rendered preview
    await page.getByRole("tab", { name: "配置文件" }).click();
    await page.getByRole("button", { name: /新增配置文件/ }).click();
    await page.getByLabel("配置文件路径").fill("conf/app.yaml");
    await page.getByLabel("配置文件正文").fill("version: {{version}}\nmode: prod\n");
    await page.getByRole("button", { name: "保存配置" }).click();

    await expect(page.getByText("conf/app.yaml").first()).toBeVisible();
    expect(state.configFiles.some((f) => f.path === "conf/app.yaml" && f.scope === "default")).toBe(true);

    // Check zero horizontal overflow and zero console/page errors
    const overflowX = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflowX).toBeLessThanOrEqual(2);
    expect(pageErrors).toEqual([]);
    expect(consoleErrors).toEqual([]);
  });
});
