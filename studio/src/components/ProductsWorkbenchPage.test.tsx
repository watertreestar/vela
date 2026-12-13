import { useState } from "react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ProductsWorkbench } from "./ProductsWorkbenchPage";
import type { AuthState, Product } from "../types/vela";

beforeAll(() => {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  });
});

function makeProduct(): Product {
  return {
    id: "dual-app",
    name: "双端示例产品",
    description: "双端交付定义",
    targets: ["linux", "windows"],
    targetConfig: {
      linux: {
        installDir: "/opt/dual-app",
        packageName: "dual-app-linux",
        templates: {},
        config: { runtime: "docker-compose" },
      },
      windows: {
        installDir: "C:\\Program Files\\DualApp",
        packageName: "dual-app-win",
        templates: {},
        config: { installer: "inno" },
        installerMetadata: { publisher: "Vela Labs" },
      },
    },
    profiles: ["qa", "prod"],
    versions: ["1.0.0"],
    components: [
      {
        id: "core-service",
        type: "docker-image",
        required: true,
        source: { kind: "manual-upload" },
      },
    ],
    workloads: [],
    config: { ports: { web: 8080 } },
  };
}

const adminAuth: AuthState = { token: "t", role: "admin" };
const viewerAuth: AuthState = { token: "t", role: "viewer" };

function WorkbenchHarness({
  initialProduct = makeProduct(),
  auth = adminAuth,
  onSave = vi.fn().mockResolvedValue(true),
}: {
  initialProduct?: Product;
  auth?: AuthState;
  onSave?: () => Promise<boolean>;
}) {
  const initialJson = JSON.stringify(initialProduct, null, 2);
  const [manifest, setManifest] = useState(initialJson);
  return (
    <ProductsWorkbench
      products={[initialProduct]}
      product={initialProduct}
      selectProduct={vi.fn()}
      onProductCreated={vi.fn()}
      manifest={manifest}
      setManifest={setManifest}
      savedManifest={initialJson}
      revisions={[]}
      saveManifest={onSave}
      manifestDryRun={vi.fn()}
      dryRun={null}
      busy=""
      auth={auth}
      overlay={{
        overlayKind: "profiles",
        setOverlayKind: vi.fn(),
        overlayName: "qa",
        setOverlayName: vi.fn(),
        overlayText: "{}",
        setOverlayText: vi.fn(),
        overlayDirty: false,
        resetOverlay: vi.fn(),
        overlays: { profiles: [], customers: [] },
        loadOverlay: vi.fn().mockResolvedValue(true),
        saveOverlay: vi.fn().mockResolvedValue(true),
      }}
      changePage={vi.fn().mockResolvedValue(true)}
    />
  );
}

describe("ProductsWorkbench guided 4-step editor", () => {
  it("guides user through 4 steps, switches targets without side-by-side layout, and stashes/restores disabled targets", () => {
    render(<WorkbenchHarness />);

    fireEvent.click(screen.getByRole("button", { name: "编辑产品" }));

    // Step 0: Basics with profiles editor
    expect(screen.getByText("步骤 1 · 基础信息")).toBeTruthy();
    expect(screen.getByLabelText("产品名称")).toBeTruthy();
    expect(screen.getByRole("combobox", { name: "可用环境" })).toBeTruthy();

    // Go to Step 1: Platforms & Packaging
    fireEvent.click(screen.getByRole("button", { name: "下一步" }));
    expect(screen.getByText("步骤 2 · 平台与打包")).toBeTruthy();
    expect(screen.getByLabelText("目标平台 linux")).toBeTruthy();
    expect(screen.queryByLabelText("目标平台 windows")).toBeNull();

    // Disable Windows target -> stashed, last remaining target (Linux) checkbox becomes disabled
    const winCheckbox = screen.getByLabelText("启用平台 Windows") as HTMLInputElement;
    const linuxCheckbox = screen.getByLabelText("启用平台 Linux") as HTMLInputElement;
    expect(winCheckbox.checked).toBe(true);
    fireEvent.click(winCheckbox);
    expect(winCheckbox.checked).toBe(false);
    expect(linuxCheckbox.disabled).toBe(true);
    expect(screen.getByText(/已暂存停用平台：Windows/)).toBeTruthy();

    // Re-enable Windows target -> restores stashed publisher metadata and auto-focuses Windows pane
    fireEvent.click(winCheckbox);
    expect(screen.getByLabelText("目标平台 windows")).toBeTruthy();
    fireEvent.click(screen.getByText("安装包元数据与图标"));
    expect((screen.getByLabelText("windows 发布者") as HTMLInputElement).value).toBe("Vela Labs");

    // Step 2: Components
    fireEvent.click(screen.getByRole("button", { name: "下一步" }));
    expect(screen.getByText("步骤 3 · 组件来源")).toBeTruthy();
    expect(screen.getByRole("button", { name: /新增组件/ })).toBeTruthy();

    // Step 3: Workloads & runtime defaults
    fireEvent.click(screen.getByRole("button", { name: "下一步" }));
    expect(screen.getByText("步骤 4 · 工作负载与默认配置（可选）")).toBeTruthy();
    expect(screen.getByText("默认运行时配置（端口 / 客户 / 密码策略 / 功能模块）")).toBeTruthy();
  });

  it("blocks save on missing required field and jumps directly to the missing target field", () => {
    const onSave = vi.fn().mockResolvedValue(true);
    const missingWinPkg = makeProduct();
    missingWinPkg.targetConfig!.windows.packageName = "";

    render(<WorkbenchHarness initialProduct={missingWinPkg} onSave={onSave} />);
    fireEvent.click(screen.getByRole("button", { name: "编辑产品" }));

    // Issue notice is immediately visible on Step 0
    expect(screen.getByText("保存前还有 1 项必填或冲突待处理")).toBeTruthy();
    expect(screen.getByText("Windows 缺少安装包前缀")).toBeTruthy();

    // Clicking save jumps straight to Step 1 + Windows pane without calling saveManifest
    fireEvent.click(screen.getByRole("button", { name: "保存产品配置" }));
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByText("步骤 2 · 平台与打包")).toBeTruthy();
    expect(screen.getByLabelText("目标平台 windows")).toBeTruthy();

    // Fill the missing field -> issue disappears and save succeeds
    fireEvent.change(screen.getByLabelText("windows 安装包前缀"), { target: { value: "dual-app-win" } });
    expect(screen.queryByText("Windows 缺少安装包前缀")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "保存产品配置" }));
    expect(onSave).toHaveBeenCalledTimes(1);
  });

  it("hides edit button for read-only viewer role", () => {
    render(<WorkbenchHarness auth={viewerAuth} />);
    expect(screen.queryByRole("button", { name: "编辑产品" })).toBeNull();
  });
});
