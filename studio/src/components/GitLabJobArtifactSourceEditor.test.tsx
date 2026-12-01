import { useState } from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { GitLabJobArtifactSourceEditor } from "./GitLabJobArtifactSourceEditor";
import {
  listSourceProviderJobArtifactFiles,
  listSourceProviderJobs,
  listSourceProviderPipelines,
  listSourceProviderProjects,
  listSourceProviders,
  resolveComponentSource,
} from "../lib/api";
import type { ComponentSource } from "../types/vela";

vi.mock("../lib/api", () => ({
  listSourceProviders: vi.fn(),
  listSourceProviderProjects: vi.fn(),
  listSourceProviderPipelines: vi.fn(),
  listSourceProviderJobs: vi.fn(),
  listSourceProviderJobArtifactFiles: vi.fn(),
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
  const [source, setSource] = useState<ComponentSource>({ kind: "gitlab-job-artifact" });
  return <GitLabJobArtifactSourceEditor value={source} version="2026.10.0" onChange={setSource} />;
}

describe("GitLab Job Artifact source editor", () => {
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
    vi.mocked(listSourceProviderPipelines).mockResolvedValue({
      items: [{ id: 101, iid: 12, ref: "main", sha: "abc123def456", status: "success" }],
      page: 1,
      perPage: 50,
    });
    vi.mocked(listSourceProviderJobs).mockResolvedValue({
      items: [
        {
          id: 201,
          pipelineId: 101,
          stage: "package",
          name: "linux",
          status: "success",
          artifactFileName: "artifacts.zip",
          artifactsExpireAt: "2026-11-01T00:00:00Z",
        },
      ],
      page: 1,
      perPage: 100,
    });
    vi.mocked(listSourceProviderJobArtifactFiles).mockResolvedValue({
      items: [{ path: "dist/engine-linux.tar.gz", size: 123 }],
      page: 1,
      perPage: 100,
    });
    vi.mocked(resolveComponentSource).mockResolvedValue({
      uri: "https://gitlab.test/api/v4/projects/42/jobs/201/artifacts/dist/engine-linux.tar.gz",
      sha256: "locked-sha",
      sourceIdentity: {
        providerId: "corp-gitlab",
        projectId: "42",
        commitSha: "abc123def456",
        pipelineId: 101,
        jobId: 201,
        artifactPath: "dist/engine-linux.tar.gz",
        expiresAt: "2026-11-01T00:00:00Z",
      },
    });
  });

  it("locks a successful pipeline, artifact job, and exact archive file for Preview", async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await waitFor(() => expect(listSourceProviderProjects).toHaveBeenCalledWith("corp-gitlab", { search: "", perPage: 50 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Job Project" }));
    await user.click(await screen.findByText("platform/engine"));
    await waitFor(() =>
      expect(listSourceProviderPipelines).toHaveBeenCalledWith("corp-gitlab", "42", { ref: "", sha: "", perPage: 50 }),
    );

    await user.click(screen.getByRole("combobox", { name: "GitLab Pipeline" }));
    await user.click(await screen.findByText("#12 · main · abc123def456"));
    await waitFor(() => expect(listSourceProviderJobs).toHaveBeenCalledWith("corp-gitlab", "42", 101, { perPage: 100 }));

    await user.click(screen.getByRole("combobox", { name: "GitLab Artifact Job" }));
    await user.click(await screen.findByText("package / linux"));
    await waitFor(() =>
      expect(listSourceProviderJobArtifactFiles).toHaveBeenCalledWith("corp-gitlab", "42", 201, { perPage: 100 }),
    );

    await user.click(screen.getByRole("combobox", { name: "GitLab Job Artifact File" }));
    await user.click(await screen.findByText("dist/engine-linux.tar.gz", { selector: ".ant-select-item-option-content" }));
    expect(screen.getByText(/当前 Job Artifact 过期时间/)).toHaveTextContent("2026-11-01T00:00:00Z");
    await user.click(screen.getByRole("button", { name: "解析并校验 Preview 来源" }));

    await waitFor(() =>
      expect(resolveComponentSource).toHaveBeenCalledWith(
        {
          kind: "gitlab-job-artifact",
          providerId: "corp-gitlab",
          project: "42",
          ref: "main",
          commitSha: "abc123def456",
          pipelineId: 101,
          jobId: 201,
          artifactPath: "dist/engine-linux.tar.gz",
        },
        "2026.10.0",
      ),
    );
    expect(await screen.findByLabelText("GitLab Job Artifact 解析结果")).toHaveTextContent("locked-sha");
    expect(screen.getByText("Release 阻止")).toBeInTheDocument();
  });

  it("keeps resolution disabled when no provider is available", async () => {
    vi.mocked(listSourceProviders).mockResolvedValue([]);
    const user = userEvent.setup();
    render(<Harness />);
    await user.click(screen.getByRole("combobox", { name: "GitLab Job Provider" }));
    expect(await screen.findByText("没有可用 Provider")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "解析并校验 Preview 来源" })).toBeDisabled();
    expect(screen.getByText("仅用于 Preview")).toBeInTheDocument();
  });
});
