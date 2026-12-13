import { describe, expect, it } from "vitest";
import {
  createDefaultTargetConfig,
  toggleProductTarget,
  validateProductDraft,
} from "./productDraftValidation";
import type { Product, TargetConfig } from "../types/vela";

function makeValidProduct(): Product {
  return {
    id: "edge-gw",
    name: "边缘网关",
    targets: ["linux", "windows"],
    targetConfig: {
      linux: {
        installDir: "/opt/edge-gw",
        packageName: "edge-gw-linux-x86_64",
        templates: {},
        config: { runtime: "docker" },
      },
      windows: {
        installDir: "C:\\Program Files\\edge-gw",
        packageName: "edge-gw-windows-x64-setup",
        templates: {},
        config: { installer: "inno" },
      },
    },
    profiles: ["qa", "prod"],
    versions: ["1.0.0"],
    components: [
      {
        id: "app",
        type: "archive",
        required: true,
        source: { kind: "manual-upload" },
      },
    ],
    workloads: [],
    config: {},
  };
}

describe("productDraftValidation", () => {
  it("returns no issues for a complete valid product", () => {
    expect(validateProductDraft(makeValidProduct())).toEqual([]);
  });

  it("reports missing required fields with accurate step and target pointers", () => {
    const draft: Product = {
      id: "broken",
      name: "  ",
      targets: ["linux", "windows"],
      targetConfig: {
        linux: { installDir: "/opt/broken", packageName: "" },
        windows: { installDir: "", packageName: "broken-win" },
      },
      profiles: [],
      versions: [],
      components: [],
      config: {},
    };

    const issues = validateProductDraft(draft);
    expect(issues.map((item) => item.id)).toEqual([
      "missing-name",
      "missing-profiles",
      "missing-versions",
      "missing-package-name-linux",
      "missing-install-dir-windows",
      "missing-components",
    ]);
    expect(issues.find((item) => item.id === "missing-package-name-linux")).toMatchObject({
      step: 1,
      target: "linux",
    });
    expect(issues.find((item) => item.id === "missing-install-dir-windows")).toMatchObject({
      step: 1,
      target: "windows",
    });
  });

  it("detects components bound to disabled targets", () => {
    const product = makeValidProduct();
    product.targets = ["linux"];
    product.components = [
      {
        id: "win-agent",
        type: "binary",
        targets: ["windows"],
        source: { kind: "manual-upload" },
      },
    ];

    const issues = validateProductDraft(product);
    expect(issues).toHaveLength(1);
    expect(issues[0]).toMatchObject({
      id: "component-target-mismatch-win-agent",
      step: 2,
    });
    expect(issues[0].message).toContain("win-agent");
    expect(issues[0].message).toContain("Windows");
  });

  it("stashes removed targetConfig during draft and restores it when re-enabled", () => {
    const product = makeValidProduct();
    product.targetConfig!.windows.installerMetadata = { publisher: "Vela Labs" };

    // Disable windows
    const disabled = toggleProductTarget(product, "windows", false, {}, "windows");
    expect(disabled.changed).toBe(true);
    expect(disabled.nextManifest.targets).toEqual(["linux"]);
    expect(disabled.nextManifest.targetConfig?.windows).toBeUndefined();
    expect(disabled.nextStashed.windows?.installerMetadata?.publisher).toBe("Vela Labs");
    expect(disabled.nextActiveTarget).toBe("linux");

    // Cannot disable last remaining target
    const blocked = toggleProductTarget(disabled.nextManifest, "linux", false, disabled.nextStashed, "linux");
    expect(blocked.changed).toBe(false);
    expect(blocked.nextManifest.targets).toEqual(["linux"]);

    // Re-enable windows restores stashed metadata
    const restored = toggleProductTarget(disabled.nextManifest, "windows", true, disabled.nextStashed, "linux");
    expect(restored.changed).toBe(true);
    expect(restored.nextManifest.targets).toEqual(["linux", "windows"]);
    expect(restored.nextManifest.targetConfig?.windows?.installerMetadata?.publisher).toBe("Vela Labs");
    expect(restored.nextStashed.windows).toBeUndefined();
    expect(restored.nextActiveTarget).toBe("windows");
  });

  it("initializes sensible defaults when enabling a brand new target", () => {
    const product = makeValidProduct();
    product.targets = ["linux"];
    delete product.targetConfig?.windows;

    const enabled = toggleProductTarget(product, "windows", true, {} as Record<string, TargetConfig>, "linux");
    expect(enabled.changed).toBe(true);
    expect(enabled.nextManifest.targets).toEqual(["linux", "windows"]);
    expect(enabled.nextManifest.targetConfig?.windows).toEqual(createDefaultTargetConfig("edge-gw", "windows"));
    expect(enabled.nextActiveTarget).toBe("windows");
  });
});
