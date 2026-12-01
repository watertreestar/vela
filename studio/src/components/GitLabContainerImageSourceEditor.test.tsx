import { useState } from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { GitLabContainerImageSourceEditor } from "./GitLabContainerImageSourceEditor";
import {
  listSourceProviderProjects,
  listSourceProviderRegistryRepositories,
  listSourceProviderRegistryTags,
  listSourceProviders,
  resolveComponentSource,
} from "../lib/api";
import type { ComponentSource } from "../types/vela";

vi.mock("../lib/api", () => ({
  listSourceProviders: vi.fn(),
  listSourceProviderProjects: vi.fn(),
  listSourceProviderRegistryRepositories: vi.fn(),
  listSourceProviderRegistryTags: vi.fn(),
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
  const [source, setSource] = useState<ComponentSource>({ kind: "gitlab-container-image" });
  return <GitLabContainerImageSourceEditor value={source} version="2026.10.0" onChange={setSource} />;
}

describe("GitLab Container Image source editor", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.matchMedia = vi.fn(mockMatchMedia);
    vi.mocked(listSourceProviders).mockResolvedValue([
      { id: "corp-gitlab", name: "公司 GitLab", kind: "gitlab", enabled: true },
    ]);
    vi.mocked(listSourceProviderProjects).mockResolvedValue({
      items: [{ id: 42, name: "api", pathWithNamespace: "platform/api" }],
      page: 1,
      perPage: 50,
    });
    vi.mocked(listSourceProviderRegistryRepositories).mockResolvedValue({
      items: [
        { id: 17, name: "api", path: "platform/api", location: "registry.gitlab.test/platform/api", tagsCount: 2 },
      ],
      page: 1,
      perPage: 100,
    });
    vi.mocked(listSourceProviderRegistryTags).mockResolvedValue({
      items: [{ name: "1.8.0", location: "registry.gitlab.test/platform/api:1.8.0" }],
      page: 1,
      perPage: 100,
    });
    vi.mocked(resolveComponentSource).mockResolvedValue({
      uri: "docker://registry.gitlab.test/platform/api@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      sha256: "a".repeat(64),
      sourceIdentity: {
        providerId: "corp-gitlab",
        projectId: "42",
        registryRepositoryId: 17,
        imageRepository: "registry.gitlab.test/platform/api",
        imageTag: "1.8.0",
        imageDigest: `sha256:${"a".repeat(64)}`,
        platform: "linux/arm64",
        imageSize: 734003200,
        deliveryMode: "offline",
        signatureStatus: "not-required",
        vulnerabilityStatus: "not-required",
        policyStatus: "pass",
      },
    });
  });

  it("selects project, repository, tag, platform and offline delivery before locking the digest", async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await waitFor(() => expect(listSourceProviderProjects).toHaveBeenCalledWith("corp-gitlab", { search: "", perPage: 50 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Registry Project" }));
    await user.click(await screen.findByText("platform/api"));
    await waitFor(() => expect(listSourceProviderRegistryRepositories).toHaveBeenCalledWith("corp-gitlab", "42", { perPage: 100 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Registry Repository" }));
    await user.click(await screen.findByText("registry.gitlab.test/platform/api", { selector: ".ant-select-item-option-content" }));
    await waitFor(() => expect(listSourceProviderRegistryTags).toHaveBeenCalledWith("corp-gitlab", "42", 17, { perPage: 100 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Registry Tag" }));
    await user.click(await screen.findByText("1.8.0", { selector: ".ant-select-item-option-content" }));
    await user.click(screen.getByRole("combobox", { name: "GitLab Image Platform" }));
    await user.click(await screen.findByText("Linux arm64", { selector: ".ant-select-item-option-content" }));
    await user.click(screen.getByText("离线归档"));
    expect(screen.getByText("镜像将进入离线安装包")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "解析并锁定 digest" }));

    await waitFor(() =>
      expect(resolveComponentSource).toHaveBeenCalledWith(
        {
          kind: "gitlab-container-image",
          providerId: "corp-gitlab",
          project: "42",
          registryRepositoryId: 17,
          imageRepository: "registry.gitlab.test/platform/api",
          tag: "1.8.0",
          digest: "",
          platform: "linux/arm64",
          deliveryMode: "offline",
        },
        "2026.10.0",
      ),
    );
    const result = await screen.findByLabelText("GitLab Container Image 解析结果");
    expect(result).toHaveTextContent(`sha256:${"a".repeat(64)}`);
    expect(result).toHaveTextContent("700.0 MiB");
    expect(result).toHaveTextContent("平台、体积与供应链策略通过");
  });

  it("explains the next step when no Registry provider exists", async () => {
    vi.mocked(listSourceProviders).mockResolvedValue([]);
    const user = userEvent.setup();
    render(<Harness />);
    await user.click(screen.getByRole("combobox", { name: "GitLab Registry Provider" }));
    expect(await screen.findByText("没有可用 Provider")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "GitLab Registry Project" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "解析并锁定 digest" })).toBeDisabled();
    expect(screen.getByText(/浏览器与 Runner 不会获得 GitLab token/)).toBeInTheDocument();
  });
});
