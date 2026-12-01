import { useState } from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { GitLabPackageSourceEditor } from "./GitLabPackageSourceEditor";
import {
  listSourceProviderPackageFiles,
  listSourceProviderPackages,
  listSourceProviderProjects,
  listSourceProviders,
  resolveComponentSource,
} from "../lib/api";
import type { ComponentSource, GitLabProject, SourceCatalogPage } from "../types/vela";

vi.mock("../lib/api", () => ({
  listSourceProviders: vi.fn(),
  listSourceProviderProjects: vi.fn(),
  listSourceProviderPackages: vi.fn(),
  listSourceProviderPackageFiles: vi.fn(),
  resolveComponentSource: vi.fn(),
}));

function mockMatchMedia(query: string): MediaQueryList {
  return {
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  };
}

function Harness() {
  const [source, setSource] = useState<ComponentSource>({ kind: "gitlab-package" });
  return <GitLabPackageSourceEditor value={source} version="2026.10.0" onChange={setSource} />;
}

describe("GitLab Package source editor", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.matchMedia = vi.fn(mockMatchMedia);
    vi.mocked(listSourceProviders).mockResolvedValue([
      { id: "corp-gitlab", name: "公司 GitLab", kind: "gitlab", enabled: true },
    ]);
    vi.mocked(listSourceProviderProjects).mockResolvedValue({
      items: [{ id: 42, name: "engine", pathWithNamespace: "platform/engine" }],
      page: 1,
      perPage: 50,
    });
    vi.mocked(listSourceProviderPackages).mockResolvedValue({
      items: [{ id: 7, name: "engine", version: "2.3.1", packageType: "generic" }],
      page: 1,
      perPage: 100,
    });
    vi.mocked(listSourceProviderPackageFiles).mockResolvedValue({
      items: [{ id: 11, packageId: 7, fileName: "engine-linux.tar.gz", size: 123 }],
      page: 1,
      perPage: 100,
    });
    vi.mocked(resolveComponentSource).mockResolvedValue({
      uri: "https://gitlab.test/api/v4/projects/42/packages/generic/engine/2.3.1/engine-linux.tar.gz",
      sha256: "abc123",
      sourceIdentity: {
        providerId: "corp-gitlab",
        projectId: "42",
        packageName: "engine",
        packageVersion: "2.3.1",
        file: "engine-linux.tar.gz",
      },
    });
  });

  it("selects provider, project, package, version and exact file before resolving", async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await waitFor(() => expect(listSourceProviderProjects).toHaveBeenCalledWith("corp-gitlab", { search: "", perPage: 50 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Project" }));
    await user.click(await screen.findByText("platform/engine"));
    await waitFor(() =>
      expect(listSourceProviderPackages).toHaveBeenCalledWith("corp-gitlab", "42", { search: "", perPage: 100 }),
    );

    await user.click(screen.getByRole("combobox", { name: "GitLab Package" }));
    await user.click(await screen.findByText("engine", { selector: ".ant-select-item-option-content" }));
    await user.click(screen.getByRole("combobox", { name: "GitLab Package Version" }));
    await user.click(await screen.findByText("2.3.1", { selector: ".ant-select-item-option-content" }));
    await waitFor(() => expect(listSourceProviderPackageFiles).toHaveBeenCalledWith("corp-gitlab", "42", 7, { perPage: 100 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Package File" }));
    await user.click(await screen.findByText("engine-linux.tar.gz", { selector: ".ant-select-item-option-content" }));
    await user.click(screen.getByRole("button", { name: "解析并校验" }));

    await waitFor(() =>
      expect(resolveComponentSource).toHaveBeenCalledWith(
        {
          kind: "gitlab-package",
          providerId: "corp-gitlab",
          project: "42",
          packageName: "engine",
          packageVersion: "2.3.1",
          file: "engine-linux.tar.gz",
        },
        "2026.10.0",
      ),
    );
    expect(await screen.findByLabelText("GitLab 来源解析结果")).toHaveTextContent("abc123");
    expect(screen.getByText(/浏览器不会接触 GitLab token/)).toBeInTheDocument();
  });

  it("keeps the latest provider project results when an older request finishes later", async () => {
    let finishOldRequest: ((page: SourceCatalogPage<GitLabProject>) => void) | undefined;
    vi.mocked(listSourceProviders).mockResolvedValue([
      { id: "old-gitlab", name: "旧 Provider", kind: "gitlab", enabled: true },
      { id: "new-gitlab", name: "新 Provider", kind: "gitlab", enabled: true },
    ]);
    vi.mocked(listSourceProviderProjects).mockImplementation((providerId) => {
      if (providerId === "old-gitlab") {
        return new Promise<SourceCatalogPage<GitLabProject>>((resolve) => {
          finishOldRequest = resolve;
        });
      }
      return Promise.resolve({
        items: [{ id: 84, name: "current", pathWithNamespace: "platform/current" }],
        page: 1,
        perPage: 50,
      });
    });

    const user = userEvent.setup();
    render(<Harness />);
    await waitFor(() => expect(listSourceProviderProjects).toHaveBeenCalledWith("old-gitlab", { search: "", perPage: 50 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Provider" }));
    await user.click(await screen.findByText("新 Provider"));
    await waitFor(() => expect(listSourceProviderProjects).toHaveBeenCalledWith("new-gitlab", { search: "", perPage: 50 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Project" }));
    expect(await screen.findByText("platform/current")).toBeInTheDocument();
    await act(async () => {
      finishOldRequest?.({
        items: [{ id: 21, name: "stale", pathWithNamespace: "platform/stale" }],
        page: 1,
        perPage: 50,
      });
    });
    expect(screen.queryByText("platform/stale")).not.toBeInTheDocument();
  });

  it("shows a useful empty state when no enabled GitLab Provider exists", async () => {
    vi.mocked(listSourceProviders).mockResolvedValue([]);
    const user = userEvent.setup();
    render(<Harness />);

    await user.click(screen.getByRole("combobox", { name: "GitLab Provider" }));
    expect(await screen.findByText("没有可用 Provider")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "GitLab Project" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "解析并校验" })).toBeDisabled();
  });
});
