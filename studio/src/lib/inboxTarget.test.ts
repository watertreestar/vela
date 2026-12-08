import { beforeEach, describe, expect, it, vi } from "vitest";
import { getBuild, getNotificationRoutingSettings, listBuilds } from "./api";
import { gitlabHubApi } from "./gitlabHubApi";
import { getProductRelease } from "./releaseApi";
import { resolveInboxTarget } from "./inboxTarget";
import type { NotificationItem } from "../types/vela";

vi.mock("./api", () => ({ listBuilds: vi.fn(), getBuild: vi.fn(), getNotificationRoutingSettings: vi.fn() }));
vi.mock("./gitlabHubApi", () => ({ gitlabHubApi: { get: vi.fn() } }));
vi.mock("./releaseApi", () => ({ getProductRelease: vi.fn() }));
const base: NotificationItem = { id: "n", title: "通知", message: "中文", type: "build.failed", severity: "warning", createdAt: "2026-12-08T00:00:00Z", actionUrl: "https://evil.invalid/?token=never" };
beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(getNotificationRoutingSettings).mockResolvedValue({ enabled: false, routes: [] });
  vi.mocked(getBuild).mockRejectedValue(new Error("404"));
});

describe("trusted inbox navigation", () => {
  it("maps builds after checking resource existence", async () => {
    vi.mocked(listBuilds).mockResolvedValue([{ id: "b", productId: "p", target: "linux", profile: "qa", version: "1", status: "failed" }]);
    expect(await resolveInboxTarget({ ...base, buildId: "b" }, "viewer")).toMatchObject({ page: "builds", params: { build: "b" } });
    expect(await resolveInboxTarget({ ...base, buildId: "deleted" }, "viewer")).toEqual({ page: "overview", fallback: true });
    vi.mocked(getBuild).mockResolvedValue({ id: "older", productId: "p", target: "linux", profile: "qa", version: "1", status: "succeeded" });
    expect(await resolveInboxTarget({ ...base, actionUrl: "/builds/older" }, "viewer")).toMatchObject({ page: "builds", params: { build: "older" } });
    expect(getBuild).toHaveBeenCalledWith("older");
  });
  it("maps release IDs to the actual product and GitLab metadata to a managed project", async () => {
    vi.mocked(getProductRelease).mockResolvedValue({ id: "r", productId: "p", version: "1", targetChannel: "beta", targetPlatforms: ["linux"], createdBy: "admin", docsStatus: "draft", artifactsStatus: "pending", repackageStatus: "pending", releaseStatus: "draft", productNotesRevision: 1, engineeringNotesRevision: 1, revision: 1 });
    expect(await resolveInboxTarget({ ...base, resourceType: "product_release", resourceId: "r" }, "product")).toEqual({ page: "releases", params: { product: "p", release: "r" } });
    expect(await resolveInboxTarget({ ...base, actionUrl: "/product-releases/r" }, "product")).toMatchObject({ page: "releases" });
    vi.mocked(gitlabHubApi.get).mockResolvedValue({ id: "managed", providerId: "corp", projectId: 42, projectPath: "platform/test", name: "项目", stack: "go", allowedTriggerRefs: ["main"], defaultVariables: {}, notificationRouteIds: [], notifyOn: [], webhookManaged: true, enabled: true });
    expect(await resolveInboxTarget({ ...base, resourceType: "gitlab_pipeline", metadata: { managedProjectId: "managed" } }, "qa")).toEqual({ page: "integrations", params: { managedProject: "managed" } });
  });
  it.each(["viewer", "product", "qa", "operator", "admin"])("guards privileged pages for %s", async (role) => {
    const storage = await resolveInboxTarget({ ...base, resourceType: "artifact_store" }, role);
    expect(storage.page).toBe(["operator", "admin"].includes(role) ? "storage" : "overview");
    for (const item of [{ ...base, resourceType: "notification_route" }, { ...base, resourceType: "notification_delivery" }, { ...base, type: "product_release.notification_delivery_failed", buildId: "b" }]) {
      expect((await resolveInboxTarget(item, role)).page).toBe(role === "admin" ? "notifications" : "overview");
    }
  });
  it("safely falls back on 403/404 and ignores external, javascript and relative action URLs", async () => {
    vi.mocked(getProductRelease).mockRejectedValue(new Error("403"));
    expect(await resolveInboxTarget({ ...base, resourceType: "product_release", resourceId: "r" }, "viewer")).toEqual({ page: "overview", fallback: true });
    for (const actionUrl of ["https://evil.invalid", "javascript:alert(1)", "//evil.invalid", "/security"]) {
      expect(await resolveInboxTarget({ ...base, actionUrl }, "viewer")).toEqual({ page: "overview", fallback: true });
    }
    expect(await resolveInboxTarget({ ...base, buildId: "b" }, "runner")).toEqual({ page: "overview", fallback: true });
    expect(listBuilds).not.toHaveBeenCalled();
    vi.mocked(getNotificationRoutingSettings).mockRejectedValue(new Error("403"));
    expect(await resolveInboxTarget({ ...base, resourceType: "notification_route" }, "admin")).toEqual({ page: "overview", fallback: true });
  });
});
