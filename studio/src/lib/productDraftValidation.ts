import { formatTargetLabel } from "./statusLabels";
import type { Product, TargetConfig } from "../types/vela";

export type ProductEditStep = 0 | 1 | 2 | 3;

export interface ProductDraftIssue {
  id: string;
  step: ProductEditStep;
  target?: string;
  message: string;
}

export const SUPPORTED_TARGETS = ["linux", "windows"] as const;

export function createDefaultTargetConfig(productId: string, target: string): TargetConfig {
  const safeId = productId.trim() || "product";
  if (target === "windows") {
    return {
      installDir: `C:\\Program Files\\${safeId}`,
      packageName: `${safeId}-windows-x64-setup`,
      templates: {},
      config: { installer: "inno" },
    };
  }
  return {
    installDir: `/opt/${safeId}`,
    packageName: `${safeId}-linux-x86_64`,
    templates: {},
    config: { runtime: "docker" },
  };
}

export function orderTargets(targets: string[]): string[] {
  const unique = Array.from(new Set(targets.map((item) => item.trim()).filter(Boolean)));
  const known = SUPPORTED_TARGETS.filter((item) => unique.includes(item));
  const extra = unique.filter((item) => !SUPPORTED_TARGETS.includes(item as (typeof SUPPORTED_TARGETS)[number]));
  return [...known, ...extra];
}

export function getActiveTargets(manifest: Product | null): string[] {
  if (!manifest) return [];
  if (Array.isArray(manifest.targets) && manifest.targets.length > 0) {
    return manifest.targets;
  }
  return Object.keys(manifest.targetConfig || {});
}

export function toggleProductTarget(
  manifest: Product,
  target: string,
  enabled: boolean,
  stashed: Record<string, TargetConfig>,
  currentActiveTarget: string,
): {
  changed: boolean;
  nextManifest: Product;
  nextStashed: Record<string, TargetConfig>;
  nextActiveTarget: string;
} {
  const currentTargets = getActiveTargets(manifest);
  const currentTargetConfig = { ...(manifest.targetConfig || {}) };
  const nextStashed = { ...stashed };

  if (enabled) {
    if (currentTargets.includes(target)) {
      return { changed: false, nextManifest: manifest, nextStashed, nextActiveTarget: target };
    }
    const nextTargets = orderTargets([...currentTargets, target]);
    const restored = nextStashed[target] || currentTargetConfig[target] || createDefaultTargetConfig(manifest.id || "", target);
    delete nextStashed[target];
    currentTargetConfig[target] = restored;
    return {
      changed: true,
      nextManifest: {
        ...manifest,
        targets: nextTargets,
        targetConfig: currentTargetConfig,
      },
      nextStashed,
      nextActiveTarget: target,
    };
  }

  // Must keep at least one target platform enabled
  if (!currentTargets.includes(target) || currentTargets.length <= 1) {
    return {
      changed: false,
      nextManifest: manifest,
      nextStashed,
      nextActiveTarget: currentActiveTarget,
    };
  }

  const nextTargets = currentTargets.filter((item) => item !== target);
  if (currentTargetConfig[target]) {
    nextStashed[target] = structuredClone(currentTargetConfig[target]);
    delete currentTargetConfig[target];
  }
  const nextActiveTarget = currentActiveTarget === target ? nextTargets[0] || "" : currentActiveTarget;
  return {
    changed: true,
    nextManifest: {
      ...manifest,
      targets: nextTargets,
      targetConfig: currentTargetConfig,
    },
    nextStashed,
    nextActiveTarget,
  };
}

export function validateProductDraft(manifest: Product | null): ProductDraftIssue[] {
  if (!manifest) return [];
  const issues: ProductDraftIssue[] = [];

  if (!manifest.name?.trim()) {
    issues.push({
      id: "missing-name",
      step: 0,
      message: "请填写产品名称",
    });
  }

  const profiles = (manifest.profiles || []).map((item) => item.trim()).filter(Boolean);
  if (profiles.length === 0) {
    issues.push({
      id: "missing-profiles",
      step: 0,
      message: "请至少保留一个可用环境（如 qa、prod）",
    });
  }

  const versions = (manifest.versions || []).map((item) => item.trim()).filter(Boolean);
  if (versions.length === 0) {
    issues.push({
      id: "missing-versions",
      step: 0,
      message: "请至少保留一个预设版本（如 1.0.0）",
    });
  }

  const targets = getActiveTargets(manifest);
  if (targets.length === 0) {
    issues.push({
      id: "missing-targets",
      step: 1,
      message: "请至少启用一个目标平台（Linux 或 Windows）",
    });
  } else {
    for (const target of targets) {
      const cfg = manifest.targetConfig?.[target];
      const label = formatTargetLabel(target);
      if (!cfg?.installDir?.trim()) {
        issues.push({
          id: `missing-install-dir-${target}`,
          step: 1,
          target,
          message: `${label} 缺少默认安装目录`,
        });
      }
      if (!cfg?.packageName?.trim()) {
        issues.push({
          id: `missing-package-name-${target}`,
          step: 1,
          target,
          message: `${label} 缺少安装包前缀`,
        });
      }
    }
  }

  const components = Array.isArray(manifest.components) ? manifest.components : [];
  const artifactsCount = manifest.artifacts && typeof manifest.artifacts === "object" ? Object.keys(manifest.artifacts).length : 0;
  if (components.length === 0 && artifactsCount === 0) {
    issues.push({
      id: "missing-components",
      step: 2,
      message: "请至少定义一个组件来源",
    });
  }

  const enabledTargetSet = new Set(targets);
  for (const component of components) {
    const invalidTargets = (component.targets || []).filter((t) => !enabledTargetSet.has(t));
    if (invalidTargets.length > 0) {
      issues.push({
        id: `component-target-mismatch-${component.id}`,
        step: 2,
        message: `组件「${component.id}」绑定了未启用的平台（${invalidTargets.map((t) => formatTargetLabel(t)).join("、")}），请调整其适用平台`,
      });
    }
  }

  return issues;
}
