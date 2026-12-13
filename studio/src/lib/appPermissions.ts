import { translateError, type ErrorLike } from "./i18n";
import type { AuthState } from "../types/vela";

export const statusMeta: Record<string, [string, string]> = {
  pending_approval: ["待审批", "orange"],
  queued: ["排队中", "blue"],
  running: ["构建中", "processing"],
  succeeded: ["候选完成", "cyan"],
  rejected: ["已拒绝", "default"],
  failed: ["失败", "error"],
  canceled: ["已取消", "warning"],
};

export const statusDescriptions: Record<string, string> = {
  pending_approval: "构建输入已解析并生成构建快照，等待运维审批。",
  queued: "后端已接受审批并提交调度，正在等待 Runner 领取任务。",
  running: "Runner 已领取任务并持续回传日志与心跳。",
  succeeded: "候选制品已生成，下一步由 QA 进行回归验收并标记发布资格。",
  rejected: "审批已拒绝；服务端允许重新审批后再次进入队列。",
  failed: "构建、调度或 Runner 执行失败；查看日志后可重试。",
  canceled: "构建已取消；服务端允许重新排队。",
};

export const permissions: Record<string, string[]> = {
  admin: ["*"],
  operator: [
    "build.create",
    "build.approve",
    "build.reject",
    "build.cancel",
    "build.retry",
    "manifest.write",
    "overlay.write",
    "upload.write",
    "download.platform",
    "download.restricted",
    "audit.read",
    "pipeline.trigger",
    "secret.verify",
  ],
  qa: [
    "build.create",
    "build.approve",
    "build.reject",
    "build.cancel",
    "build.retry",
    "upload.write",
    "download.platform",
    "download.restricted",
    "audit.read",
    "pipeline.trigger",
  ],
  product: ["download.platform", "audit.read"],
  viewer: ["download.platform", "audit.read"],
};

export const PERMISSION_ROLE_ORDER: ReadonlyArray<string> = ["viewer", "product", "qa", "operator", "admin"];

export const PERMISSION_ROLE_LABELS: Record<string, string> = {
  admin: "管理员",
  operator: "操作员",
  qa: "测试",
  product: "产品",
  viewer: "只读",
};

export function toErrorValue(cause: unknown): ErrorLike | string {
  if (typeof cause === "string") return cause;
  if (cause && typeof cause === "object") return cause as ErrorLike;
  return String(cause ?? "操作失败");
}

export function apiEnvironmentLabel(url: string): string {
  try {
    if (String(url).startsWith("/")) return "同源环境";
    const host = new URL(url).hostname;
    return ["localhost", "127.0.0.1"].includes(host) ? "本地环境" : "远程环境";
  } catch {
    return "自定义环境";
  }
}

export function permissionDeniedTip(permission: string): string {
  const orderedRoles = [
    ...PERMISSION_ROLE_ORDER.filter((role) => Object.prototype.hasOwnProperty.call(permissions, role)),
    ...Object.keys(permissions).filter((role) => !PERMISSION_ROLE_ORDER.includes(role)),
  ];
  const labels = orderedRoles
    .filter((role) => permissions[role]?.includes("*") || permissions[role]?.includes(permission))
    .map((role) => PERMISSION_ROLE_LABELS[role] || role);
  if (labels.length === 0) return "需要具备相应权限才能执行此操作";
  if (labels.length === 1) return `需要${labels[0]}才能执行此操作`;
  return `需要${labels.slice(0, -1).join("、")}或${labels[labels.length - 1]}才能执行此操作`;
}

export function can(auth: AuthState | null | undefined, permission: string): boolean {
  if (!auth?.token) return true;
  return Boolean(permissions[auth.role]?.includes("*") || permissions[auth.role]?.includes(permission));
}

export function errorText(error: ErrorLike | null | undefined): string {
  return translateError(error) || error?.message || "操作失败";
}

export function when(value?: string): string {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
}

export function formatBytes(value: number | string | undefined): string {
  const bytes = Number(value);
  if (!Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let size = bytes / 1024;
  let index = 0;
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index += 1;
  }
  return `${size.toFixed(size >= 10 ? 1 : 2)} ${units[index]}`;
}

export function stripAnsi(value: unknown): string {
  return String(value ?? "").replace(/\x1B\[[0-?]*[ -/]*[@-~]/g, "");
}

export function downloadJson(value: unknown, filename: string): void {
  const url = URL.createObjectURL(new Blob([JSON.stringify(value ?? {}, null, 2)], { type: "application/json" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}
