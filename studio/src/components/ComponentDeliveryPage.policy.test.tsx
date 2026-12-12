import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ComponentDeliveryPage } from "./ComponentDeliveryPage";

vi.mock("../lib/api", () => ({
  getComponentBuildPolicy: vi.fn(),
  updateComponentBuildPolicy: vi.fn(),
  listComponentBuildRequests: vi.fn(),
  createComponentBuildRequest: vi.fn(),
  componentBuildAction: vi.fn(),
  listComponentVersions: vi.fn(),
  downloadComponentVersion: vi.fn(),
  listComponentStorageObjects: vi.fn(),
  downloadComponentStorageObject: vi.fn(),
  listSourceProviders: vi.fn(),
  listSourceProviderProjects: vi.fn(),
}));

import {
  getComponentBuildPolicy,
  listComponentBuildRequests,
  listComponentVersions,
  listSourceProviderProjects,
  listSourceProviders,
  updateComponentBuildPolicy,
} from "../lib/api";

beforeEach(() => {
  vi.clearAllMocks();
  window.matchMedia = vi.fn().mockImplementation((media: string) => ({
    matches: false,
    media,
    onchange: null,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() {
      return false;
    },
  }));
  vi.mocked(getComponentBuildPolicy).mockResolvedValue([]);
  vi.mocked(listComponentBuildRequests).mockResolvedValue([]);
  vi.mocked(listComponentVersions).mockResolvedValue({ items: [], total: 0 });
  vi.mocked(listSourceProviders).mockResolvedValue([
    { id: "ubuntu-a-gitlab", name: "Ubuntu GitLab", kind: "gitlab", enabled: true },
  ]);
  vi.mocked(listSourceProviderProjects).mockResolvedValue({
    items: [{ id: 1, name: "demo", pathWithNamespace: "root/demo" }],
    page: 1,
    perPage: 50,
  });
});

afterEach(() => {
  cleanup();
});

describe("ComponentDeliveryPage managed build policy drawer", () => {
  it("hides policy management for non-admin operators and enables create button after admin saves a managed policy", async () => {
    const user = userEvent.setup();
    const { rerender } = render(<ComponentDeliveryPage canManage={false} canOperate initialTab="requests" />);
    expect(await screen.findByRole("button", { name: "创建构建请求" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "管理构建策略" })).not.toBeInTheDocument();

    vi.mocked(updateComponentBuildPolicy).mockResolvedValue([
      {
        providerId: "ubuntu-a-gitlab",
        project: "root/demo",
        refs: ["main"],
        componentIds: ["core"],
        platforms: ["linux"],
        variableKeys: [],
      },
    ]);

    rerender(<ComponentDeliveryPage canManage canOperate initialTab="requests" />);
    await user.click(await screen.findByRole("button", { name: "管理构建策略" }));
    expect(await screen.findByRole("dialog", { name: "管理组件构建策略" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "添加策略" }));
    const projectInput = await screen.findByRole("combobox", { name: "策略 1 项目" });
    await user.type(projectInput, "root/demo");
    const compInput = screen.getByRole("combobox", { name: "策略 1 组件列表" });
    await user.type(compInput, "core{Enter}");
    await user.click(screen.getByRole("button", { name: /收\s*起/ }));
    expect(screen.queryByRole("combobox", { name: "策略 1 项目" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /编\s*辑/ }));
    expect(screen.getByRole("combobox", { name: "策略 1 项目" })).toHaveValue("root/demo");
    await user.click(screen.getByRole("button", { name: "保存策略" }));

    await waitFor(() =>
      expect(updateComponentBuildPolicy).toHaveBeenCalledWith([
        {
          providerId: "ubuntu-a-gitlab",
          project: "root/demo",
          refs: ["main"],
          componentIds: ["core"],
          platforms: ["linux"],
          variableKeys: [],
        },
      ]),
    );
    await waitFor(() => expect(screen.getByRole("button", { name: "创建构建请求" })).toBeEnabled());
  });
});
