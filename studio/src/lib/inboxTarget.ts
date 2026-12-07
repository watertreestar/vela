import { getNotificationRoutingSettings, listBuilds } from "./api";
import { gitlabHubApi } from "./gitlabHubApi";
import { getProductRelease } from "./releaseApi";
import type { BuildRecord, NotificationItem } from "../types/vela";

export interface InboxTarget {
  page: "overview" | "builds" | "releases" | "integrations" | "storage" | "notifications";
  params?: Record<string, string>;
  build?: BuildRecord;
  fallback?: boolean;
}

// actionUrl is deliberately never interpreted. Only known resource fields map
// to internal pages; resource reads still go through the server's authorization.
export async function resolveInboxTarget(item: NotificationItem, role: string): Promise<InboxTarget> {
  const fallback: InboxTarget = { page: "overview", fallback: true };
  if (!["viewer", "product", "qa", "operator", "admin"].includes(role)) return fallback;
  if (item.type === "storage.unavailable") {
    return ["operator", "admin"].includes(role) ? { page: "storage" } : fallback;
  }
  try {
    if (item.resourceType === "notification_route" || item.type === "product_release.notification_delivery_failed") {
      if (role !== "admin") return fallback;
      await getNotificationRoutingSettings();
      return { page: "notifications" };
    }
    if (item.buildId || item.resourceType === "build") {
      const id = item.buildId || item.resourceId;
      const build = (await listBuilds()).find((value) => value.id === id);
      return build ? { page: "builds", params: { build: build.id }, build } : { page: "builds", fallback: true };
    }
    if (item.resourceType === "product_release" && item.resourceId) {
      const release = await getProductRelease(item.resourceId);
      return { page: "releases", params: { product: release.productId, release: release.id } };
    }
    if (item.resourceType === "gitlab_pipeline" && item.metadata?.managedProjectId) {
      const project = await gitlabHubApi.get(item.metadata.managedProjectId);
      return { page: "integrations", params: { managedProject: project.id } };
    }
  } catch {
    return fallback;
  }
  return fallback;
}
