import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanOCISource, OCIImageSourceEditor } from "./OCIImageSourceEditor";
import { resolveComponentSource } from "../lib/api";
import { listOCIRegistries, listOCIRegistryTags } from "../lib/ociApi";
import { translateError } from "../lib/i18n";
import type { ErrorLike } from "../lib/i18n";
vi.mock("../lib/api", () => ({ resolveComponentSource: vi.fn() }));
vi.mock("../lib/ociApi", () => ({ listOCIRegistries: vi.fn(), listOCIRegistryTags: vi.fn(), ociErrorText: (error: ErrorLike) => translateError(error) }));
const source = { kind: "oci-image", providerId: "harbor", imageRepository: "apps/service", tag: "v1", platform: "linux/amd64", deliveryMode: "reference" };
beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation((media: string) => ({ matches: false, media, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
  vi.mocked(listOCIRegistries).mockResolvedValue({ items: [{ id: "harbor", name: "内部镜像", driver: "harbor", endpoint: "https://registry.internal", insecure: false, authMode: "anonymous", allowedRepositories: ["apps/*"], enabled: true }] });
});
afterEach(() => vi.clearAllMocks());
it("drops legacy and mutually incompatible source fields", () => {
  expect(cleanOCISource({ ...source, digest: "sha256:abc", project: "old", url: "https://legacy", jobId: 42, uploadId: "old" })).toEqual({ kind: "oci-image", providerId: "harbor", imageRepository: "apps/service", digest: "sha256:abc", platform: "linux/amd64", deliveryMode: "reference" });
});
it("never enables resolution when registry loading fails", async () => {
  vi.mocked(listOCIRegistries).mockRejectedValue({ code: "API_UNAVAILABLE" });
  render(<OCIImageSourceEditor value={source} />);
  expect(await screen.findByText("加载 OCI 仓库失败")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "解析 OCI 来源" })).toBeDisabled();
  expect(resolveComponentSource).not.toHaveBeenCalled();
});
it("shows tag failures without fabricated tag choices", async () => {
  vi.mocked(listOCIRegistryTags).mockRejectedValue({ code: "OCI_REPOSITORY_NOT_ALLOWED", message: "denied" });
  render(<OCIImageSourceEditor value={source} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "加载标签" })).toBeEnabled());
  await userEvent.setup().click(screen.getByRole("button", { name: "加载标签" }));
  expect(await screen.findByText("OCI 来源操作未完成")).toBeInTheDocument();
  expect(listOCIRegistryTags).toHaveBeenCalledWith("harbor", "apps/service", undefined);
});
it("renders the backend exact resolution and digest", async () => {
  const digest = `sha256:${"a".repeat(64)}`;
  vi.mocked(resolveComponentSource).mockResolvedValue({ uri: `oci://registry.internal/apps/service@${digest}`, sourceIdentity: { imageDigest: digest, platform: "linux/amd64" } });
  render(<OCIImageSourceEditor value={source} version="1.2" />);
  await waitFor(() => expect(screen.getByRole("button", { name: "解析 OCI 来源" })).toBeEnabled());
  await userEvent.setup().click(screen.getByRole("button", { name: "解析 OCI 来源" }));
  expect(await screen.findByText(`oci://registry.internal/apps/service@${digest}`)).toBeInTheDocument();
  expect(resolveComponentSource).toHaveBeenCalledWith(source, "1.2");
});
it("shows a compact empty-state hint when no OCI registry is enabled", async () => {
  vi.mocked(listOCIRegistries).mockResolvedValue({ items: [] });
  render(<OCIImageSourceEditor value={{ kind: "oci-image", platform: "linux/amd64", deliveryMode: "reference" }} />);
  expect(await screen.findByText("没有已启用的 OCI 仓库，请联系管理员配置。")).toBeInTheDocument();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "解析 OCI 来源" })).toBeDisabled();
});
it("displays resolver failure and disables resolution for unavailable registries", async () => {
  vi.mocked(resolveComponentSource).mockRejectedValue({ code: "OCI_REGISTRY_AUTH_FAILED", message: "denied" });
  const { rerender } = render(<OCIImageSourceEditor value={source} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "解析 OCI 来源" })).toBeEnabled());
  await userEvent.setup().click(screen.getByRole("button", { name: "解析 OCI 来源" }));
  expect(await screen.findByText("OCI 来源操作未完成")).toBeInTheDocument();
  expect(screen.queryByText("精确解析结果")).not.toBeInTheDocument();
  rerender(<OCIImageSourceEditor value={{ ...source, providerId: "disabled-registry" }} />);
  expect(screen.getByRole("button", { name: "解析 OCI 来源" })).toBeDisabled();
  expect(screen.getByRole("alert")).toHaveTextContent("所选 OCI 仓库不存在或已停用");
});
