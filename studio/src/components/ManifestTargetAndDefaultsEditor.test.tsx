import { beforeAll, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ManifestTargetAndDefaultsEditor } from "./ManifestTargetAndDefaultsEditor";
import type { Product, TargetConfig } from "../types/vela";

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
    targets: ["linux", "windows"],
    targetConfig: {
      linux: {
        installDir: "/opt/dual-app",
        packageName: "dual-app-linux",
        config: { runtime: "docker-compose" },
        preservePaths: ["data", "logs"],
      },
      windows: {
        installDir: "C:\\Program Files\\DualApp",
        packageName: "dual-app-win",
        config: { installer: "inno" },
        installerMetadata: {
          appName: "Dual App",
          publisher: "Vela Labs",
        },
      },
    },
    profiles: ["qa"],
    versions: ["1.0.0"],
    components: [],
    workloads: [],
    config: {},
  };
}

describe("ManifestTargetAndDefaultsEditor", () => {
  it("switches between single Linux and Windows panes without side-by-side layout and handles .ico upload", async () => {
    const patched: Array<{ target: string; patch: Partial<TargetConfig> }> = [];
    const onUploadIcon = vi.fn().mockResolvedValue({ id: "ico-upload-99", fileName: "brand.ico" });

    render(
      <ManifestTargetAndDefaultsEditor
        targets={["linux", "windows"]}
        parsedManifest={makeProduct()}
        onPatchManifest={() => {}}
        onPatchTarget={(target, patch) => patched.push({ target, patch })}
        onUploadIcon={onUploadIcon}
      />,
    );

    // Initially renders only Linux pane (never side-by-side with Windows)
    expect(screen.getByLabelText("目标平台 linux")).toBeTruthy();
    expect(screen.queryByLabelText("目标平台 windows")).toBeNull();
    expect(screen.getByText("受保护目录（安装不覆盖、默认跳过备份）")).toBeTruthy();
    // Legacy runtime & template mapping are collapsed inside 高级与兼容设置
    expect(screen.queryByRole("combobox", { name: "linux 运行方式" })).toBeNull();
    fireEvent.click(screen.getByText("高级与兼容设置"));
    expect(await screen.findByRole("combobox", { name: "linux 运行方式" })).toBeTruthy();

    // Switch to Windows pane via Segmented control
    fireEvent.click(screen.getByText("Windows 安装包 (.exe)"));
    expect(screen.getByLabelText("目标平台 windows")).toBeTruthy();
    expect(screen.queryByLabelText("目标平台 linux")).toBeNull();
    expect(screen.getByText("Inno Setup（默认）")).toBeTruthy();

    // Expand Windows metadata panel
    fireEvent.click(screen.getByText("安装包元数据与图标"));
    const publisherInput = await screen.findByLabelText("windows 发布者");
    fireEvent.change(publisherInput, { target: { value: "New Publisher" } });
    expect(patched.some((p) => p.target === "windows" && p.patch.installerMetadata?.publisher === "New Publisher")).toBe(true);

    // Reject non-.ico upload
    const fileInput = screen.getByLabelText("上传 windows 图标文件") as HTMLInputElement;
    fireEvent.change(fileInput, {
      target: { files: [new File(["png"], "bad.png", { type: "image/png" })] },
    });
    expect(await screen.findByText("仅支持上传 Windows .ico 图标文件")).toBeTruthy();
    expect(onUploadIcon).not.toHaveBeenCalled();

    // Accept .ico upload and bind iconUploadId
    fireEvent.change(fileInput, {
      target: { files: [new File([new Uint8Array([0, 0, 1, 0])], "brand.ico", { type: "image/x-icon" })] },
    });
    await waitFor(() => {
      expect(onUploadIcon).toHaveBeenCalledTimes(1);
    });
    expect(
      patched.some((p) => p.target === "windows" && p.patch.installerMetadata?.iconUploadId === "ico-upload-99"),
    ).toBe(true);
  });
});
