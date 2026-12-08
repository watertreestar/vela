import { getBuild, getNotificationRoutingSettings, listBuilds } from "./api";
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
  // Only exact, known internal paths are accepted; never navigate to actionUrl itself.
  const action = item.actionUrl || "";
  const buildPath = /^\/builds\/([A-Za-z0-9_-]+)$/.exec(action);
  const releasePath = /^\/product-releases\/([A-Za-z0-9_-]+)$/.exec(action);
  const storage = item.type === "storage.unavailable" || item.resourceType === "artifact_store" || action === "/uploads";
  if (storage) return ["operator", "admin"].includes(role) ? { page: "storage" } : fallback;
  try {
    if (item.resourceType === "notification_route" || item.resourceType === "notification_delivery" || item.type === "product_release.notification_delivery_failed") {
      if (role !== "admin") return fallback;
      await getNotificationRoutingSettings();
      return { page: "notifications" };
    }
    if (item.buildId || (item.resourceType === "build" && item.resourceId) || buildPath) {
      const id = item.buildId || (item.resourceType === "build" ? item.resourceId : "") || buildPath?.[1] || "";
      const build = (await listBuilds()).find((value) => value.id === id) || await getBuild(id);
      return build ? { page: "builds", params: { build: build.id }, build } : { page: "builds", fallback: true };
    }
    if ((item.resourceType === "product_release" && item.resourceId) || releasePath) {
      const release = await getProductRelease(item.resourceType === "product_release" ? item.resourceId || releasePath?.[1] || "" : releasePath?.[1] || "");
      return { page: "releases", params: { product: release.productId, release: release.id } };
    }
    if (item.resourceType === "gitlab_pipeline" || action === "/gitlab-projects") {
      if (item.metadata?.managedProjectId) {
        const project = await gitlabHubApi.get(item.metadata.managedProjectId);
        return { page: "integrations", params: { managedProject: project.id } };
      }
      return { page: "integrations" };
    }
  } catch {
    return fallback;
  }
  return fallback;
}
