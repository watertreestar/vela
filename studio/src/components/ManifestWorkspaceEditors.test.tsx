import { useState } from "react";
import { beforeAll, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ManifestTargetAndDefaultsEditor } from "./ManifestTargetAndDefaultsEditor";
import { AdvancedWorkloadEditor } from "./AdvancedWorkloadEditor";
import type { Product, TargetConfig } from "../types/vela";

beforeAll(() => {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => false,
    }),
  });
});

describe("ManifestTargetAndDefaultsEditor", () => {
  it("adds, updates, and removes target template mappings inside advanced settings and default modules without raw JSON", () => {
    function Harness() {
      const [manifest, setManifest] = useState<Product>({
        id: "edge",
        name: "Edge",
        targets: ["linux", "windows"],
        profiles: ["qa"],
        targetConfig: {
          linux: { installDir: "/opt/edge", packageName: "edge-linux", templates: { "docker-compose.yml": "linux/compose.yml" } },
          windows: { installDir: "C:\\Edge", packageName: "edge-win", templates: {} },
        },
        config: { ports: { web: 8080 }, modules: { camera: true } },
      });
      const patchTarget = (target: string, patch: Partial<TargetConfig>) => {
        setManifest((cur) => ({
          ...cur,
          targetConfig: {
            ...(cur.targetConfig || {}),
            [target]: { ...(cur.targetConfig?.[target] || {}), ...patch },
          },
        }));
      };
      return (
        <div>
          <ManifestTargetAndDefaultsEditor
            targets={["linux", "windows"]}
            parsedManifest={manifest}
            onPatchManifest={(updater) => setManifest(updater)}
            onPatchTarget={patchTarget}
          />
          <pre data-testid="manifest-json">{JSON.stringify(manifest)}</pre>
        </div>
      );
    }

    render(<Harness />);
    // Linux is active first: expand advanced settings and remove existing linux template mapping
    fireEvent.click(screen.getByText("高级与兼容设置"));
    fireEvent.click(screen.getByLabelText("删除 linux 模板 docker-compose.yml"));
    const afterDel = JSON.parse(screen.getByTestId("manifest-json").textContent || "{}");
    expect(afterDel.targetConfig.linux.templates["docker-compose.yml"]).toBeUndefined();

    // Switch to Windows pane, expand advanced settings, and add windows template mapping
    fireEvent.click(screen.getByText("Windows 安装包 (.exe)"));
    fireEvent.click(screen.getByText("高级与兼容设置"));
    fireEvent.change(screen.getByLabelText("windows 新增模板输出文件"), { target: { value: "setup.iss" } });
    fireEvent.change(screen.getByLabelText("windows 新增模板源路径"), { target: { value: "windows/setup.iss" } });
    fireEvent.click(screen.getByLabelText("添加 windows 打包模板"));

    const afterAdd = JSON.parse(screen.getByTestId("manifest-json").textContent || "{}");
    expect(afterAdd.targetConfig.windows.templates["setup.iss"]).toBe("windows/setup.iss");

    // Expand default runtime config and add a module
    fireEvent.click(screen.getByText("默认运行时配置（端口 / 客户 / 密码策略 / 功能模块）"));
    fireEvent.change(screen.getByLabelText("新增默认模块名称"), { target: { value: "map" } });
    fireEvent.click(screen.getByRole("button", { name: /新增模块/ }));
    const afterMod = JSON.parse(screen.getByTestId("manifest-json").textContent || "{}");
    expect(afterMod.config.modules.map).toBe(true);
  });
});

describe("AdvancedWorkloadEditor structured UX", () => {
  it("clones a workload and edits structured environment variables without raw JSON", () => {
    const initial = JSON.stringify({
      id: "edge",
      components: [{ id: "api" }, { id: "web" }],
      workloads: [
        {
          id: "api-svc",
          runtime: "docker",
          component: "api",
          docker: { image: "example/api:1.0", environment: { PORT: "8080" } },
        },
      ],
    });

    function Harness() {
      const [text, setText] = useState(initial);
      return (
        <div>
          <AdvancedWorkloadEditor manifestText={text} onChange={setText} />
          <pre data-testid="wl-json">{text}</pre>
        </div>
      );
    }

    render(<Harness />);
    // Clone workload
    fireEvent.click(screen.getByRole("button", { name: /复制/ }));
    const afterClone = JSON.parse(screen.getByTestId("wl-json").textContent || "{}");
    expect(afterClone.workloads).toHaveLength(2);
    expect(afterClone.workloads[1].id).toBe("api-svc-copy");

    // Add structured environment variable in the opened drawer
    fireEvent.change(screen.getByLabelText("新增环境变量名"), { target: { value: "ENV_MODE" } });
    fireEvent.change(screen.getByLabelText("新增环境变量值"), { target: { value: "prod" } });
    fireEvent.click(screen.getByLabelText("添加环境变量"));

    const afterEnv = JSON.parse(screen.getByTestId("wl-json").textContent || "{}");
    expect(afterEnv.workloads[1].docker.environment.ENV_MODE).toBe("prod");
    expect(afterEnv.workloads[1].docker.environment.PORT).toBe("8080");
  });
});
