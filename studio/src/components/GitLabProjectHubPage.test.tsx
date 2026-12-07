import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { GitLabProjectHubPage } from "./GitLabProjectHubPage";
import { gitlabHubApi, type ManagedGitLabProject, type PipelineRun } from "../lib/gitlabHubApi";
import { ApiError } from "../lib/api";
import { translateError } from "../lib/i18n";

vi.mock("../lib/gitlabHubApi", () => ({ gitlabHubApi: { list: vi.fn(), get: vi.fn(), create: vi.fn(), update: vi.fn(), remove: vi.fn(), refs: vi.fn(), pipelines: vi.fn(), trigger: vi.fn(), action: vi.fn(), jobs: vi.fn(), log: vi.fn() } }));
const project: ManagedGitLabProject = { id: "managed-42", providerId: "corp", projectId: 42, projectPath: "platform/worker", name: "Worker", stack: "go", allowedTriggerRefs: ["main"], defaultVariables: {}, notificationRouteIds: [], notifyOn: ["success", "failed"], webhookManaged: true, enabled: true };
const run: PipelineRun = { managedProjectId: project.id, providerId: "corp", projectId: 42, projectPath: project.projectPath, pipelineId: 101, ref: "main", commitSha: "abcdef1234567890", status: "failed", source: "vela_manual", jobsSummary: { failed: 1 }, failedJobs: [{ id: 201, name: "compile-worker", stage: "build", status: "failed" }] };

beforeEach(() => {
  vi.resetAllMocks();
  window.matchMedia = vi.fn((query: string): MediaQueryList => ({ matches: false, media: query, onchange: null, addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false }));
  vi.mocked(gitlabHubApi.list).mockResolvedValue([project]);
  vi.mocked(gitlabHubApi.refs).mockResolvedValue({ branches: [{ name: "main", commitSha: run.commitSha }], tags: [] });
  vi.mocked(gitlabHubApi.pipelines).mockResolvedValue([run]);
  vi.mocked(gitlabHubApi.jobs).mockResolvedValue(run.failedJobs || []);
  vi.mocked(gitlabHubApi.log).mockResolvedValue({ jobId: 201, pipelineId: 101, lines: 200, tail: "compiler exited with status 1", truncated: true });
});

describe("GitLabProjectHubPage", () => {
  it("keeps read-only roles away from CRUD and pipeline mutation while exposing failure logs via progressive drill-down", async () => {
    render(<GitLabProjectHubPage canManage={false} canTrigger={false} />);
    expect(await screen.findByRole("button", { name: "Worker" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "纳管项目" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "编辑" })).not.toBeInTheDocument();
    // Level 1 shows project list only; enter Level 2 by clicking project
    fireEvent.click(screen.getByRole("button", { name: "Worker" }));
    const failedJob = await screen.findByRole("button", { name: "compile-worker" });
    expect(screen.queryByRole("button", { name: "触发流水线" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^重\s*试$/ })).not.toBeInTheDocument();
    // Click failed job to open Level 3 Jobs & Logs Drawer
    fireEvent.click(failedJob);
    expect(await screen.findByText("compiler exited with status 1")).toBeInTheDocument();
    expect(gitlabHubApi.log).toHaveBeenCalledWith(project.id, 201);
    expect(gitlabHubApi.action).not.toHaveBeenCalled();
  });

  it("allows QA/operator retry without granting project administration", async () => {
    vi.mocked(gitlabHubApi.action).mockResolvedValue({ ...run, status: "pending" });
    render(<GitLabProjectHubPage canManage={false} canTrigger />);
    fireEvent.click(await screen.findByRole("button", { name: "Worker" }));
    fireEvent.click(await screen.findByRole("button", { name: /^重\s*试$/ }));
    await waitFor(() => expect(gitlabHubApi.action).toHaveBeenCalledWith(project.id, 101, "retry"));
    expect(screen.queryByRole("button", { name: "纳管项目" })).not.toBeInTheDocument();
  });

  it("surfaces translated API errors instead of claiming trigger success", async () => {
    const error = new ApiError({ status: 403, code: "GITLAB_REF_NOT_ALLOWED", message: "ref denied" });
    vi.mocked(gitlabHubApi.trigger).mockRejectedValue(error);
    render(<GitLabProjectHubPage canManage canTrigger />);
    fireEvent.click(await screen.findByRole("button", { name: "Worker" }));
    const openTrigger = await screen.findByRole("button", { name: /触发流水线/ });
    fireEvent.click(openTrigger);
    const dialog = await screen.findByRole("dialog");
    const confirmTrigger = within(dialog).getByRole("button", { name: "触发流水线" });
    await waitFor(() => expect(confirmTrigger).toBeEnabled());
    fireEvent.click(confirmTrigger);
    expect(await screen.findByText(translateError(error))).toBeInTheDocument();
    expect(gitlabHubApi.trigger).toHaveBeenCalledWith(project.id, "main", {});
  });

  it("ignores a late response from an old project selection", async () => {
    const { promise: oldRuns, resolve: resolveOld } = Promise.withResolvers<PipelineRun[]>();
    vi.mocked(gitlabHubApi.list).mockResolvedValue([project, { ...project, id: "second", name: "Second" }]);
    vi.mocked(gitlabHubApi.pipelines).mockImplementation(id => id === project.id ? oldRuns : Promise.resolve([]));
    render(<GitLabProjectHubPage canManage={false} canTrigger={false} />);
    fireEvent.click(await screen.findByRole("button", { name: "Worker" }));
    fireEvent.click(screen.getByRole("button", { name: /GitLab 项目中心/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Second" }));
    await waitFor(() => expect(gitlabHubApi.pipelines).toHaveBeenCalledWith("second"));
    resolveOld([run]);
    await waitFor(() => expect(screen.queryByRole("button", { name: "#101" })).not.toBeInTheDocument());
  });
});
