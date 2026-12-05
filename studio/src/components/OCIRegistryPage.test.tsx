import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { OCIRegistryPage } from "./OCIRegistryPage";
import * as api from "../lib/ociApi";
import { translateError } from "../lib/i18n";
import type { ErrorLike } from "../lib/i18n";
vi.mock("../lib/ociApi", () => ({ listOCIRegistries: vi.fn(), testOCIRegistry: vi.fn(), getOCIRegistry: vi.fn(), createOCIRegistry: vi.fn(), updateOCIRegistry: vi.fn(), deleteOCIRegistry: vi.fn(), ociErrorText: (error: ErrorLike) => translateError(error) }));
vi.mock("../lib/api", () => ({ request: vi.fn(), listSecretReferences: vi.fn().mockResolvedValue([]) }));
const registry: api.OCIRegistry = { id: "harbor", name: "内部镜像", driver: "harbor", endpoint: "https://registry.internal", insecure: false, authMode: "anonymous", allowedRepositories: ["apps/*"], enabled: true };
beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation((media: string) => ({ matches: false, media, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
  vi.mocked(api.listOCIRegistries).mockResolvedValue({ items: [registry] });
});
afterEach(() => vi.clearAllMocks());
it("allows readers to browse without mutation or test controls", async () => {
  render(<OCIRegistryPage canManage={false} />);
  expect(await screen.findByText("内部镜像")).toBeInTheDocument();
  for (const name of ["新增仓库", "编辑", "测试连接", "删除"]) expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
  expect(api.testOCIRegistry).not.toHaveBeenCalled();
});
it("shows test failure without claiming readiness", async () => {
  vi.mocked(api.testOCIRegistry).mockRejectedValue({ code: "OCI_REGISTRY_AUTH_FAILED", message: "registry rejected credentials" });
  render(<OCIRegistryPage canManage />);
  await userEvent.setup().click(await screen.findByRole("button", { name: "测试连接" }));
  expect(await screen.findByText("仓库操作未完成")).toBeInTheDocument();
  expect(screen.queryByText(/：ready/)).not.toBeInTheDocument();
});
it("renders list failures with a retry action", async () => {
  vi.mocked(api.listOCIRegistries).mockRejectedValue({ code: "API_UNAVAILABLE" });
  render(<OCIRegistryPage canManage={false} />);
  expect(await screen.findByText("仓库操作未完成")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "刷新仓库" })).toBeEnabled();
});
