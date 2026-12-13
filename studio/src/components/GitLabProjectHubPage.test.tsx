import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { GitLabProjectHubPage } from "./GitLabProjectHubPage";
import { gitlabHubApi, type ManagedGitLabProject, type PipelineRun } from "../lib/gitlabHubApi";
import { ApiError, getNotificationRoutingSettings, listSourceProviderProjects, listSourceProviders } from "../lib/api";
import { translateError } from "../lib/i18n";

vi.mock("../lib/gitlabHubApi", () => ({ gitlabHubApi: { list: vi.fn(), get: vi.fn(), create: vi.fn(), update: vi.fn(), remove: vi.fn(), refs: vi.fn(), pipelines: vi.fn(), trigger: vi.fn(), action: vi.fn(), jobs: vi.fn(), log: vi.fn() } }));
vi.mock("../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../lib/api")>("../lib/api");
  return {
    ...actual,
    getSourceProviderReadiness: async () => ({ authenticated: true, reachable: true }),
    getGitLabProjectWebhookStatus: async () => ({
      configured: true, items: [{ managed: true, pipelineEvents: true, alertStatus: "executable" }],
    }),
    listSourceProviders: vi.fn(),
    listSourceProviderProjects: vi.fn(),
    getNotificationRoutingSettings: vi.fn(),
  };
});

const project: ManagedGitLabProject = { id: "managed-42", providerId: "corp", projectId: 42, projectPath: "platform/worker", name: "Worker", stack: "go", allowedTriggerRefs: ["main"], defaultVariables: {}, notificationRouteIds: [], notifyOn: ["success", "failed"], webhookManaged: true, enabled: true };
const run: PipelineRun = { managedProjectId: project.id, providerId: "corp", projectId: 42, projectPath: project.projectPath, pipelineId: 101, ref: "main", commitSha: "abcdef1234567890", status: "failed", source: "vela_manual", jobsSummary: { failed: 1 }, failedJobs: [{ id: 201, name: "compile-worker", stage: "build", status: "failed" }] };

beforeEach(() => {
  vi.resetAllMocks();
  window.matchMedia = vi.fn((query: string): MediaQueryList => ({ matches: false, media: query, onchange: null, addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false }));
  vi.mocked(gitlabHubApi.list).mockResolvedValue([project]);
  vi.mocked(gitlabHubApi.refs).mockResolvedValue({ branches: [{ name: "main", commitSha: run.commitSha }], tags: [] });
  vi.mocked(gitlabHubApi.pipelines).mockResolvedValue([run]);
  vi.mocked(gitlabHubApi.jobs).mockResolvedValue(run.failedJobs || []);
  vi.mocked(gitlabHubApi.log).mockResolvedValue({ jobId: 201, pipelineId: 101, lines: 200, tail: "line-1 ok\ncompiler exited with status 1", truncated: true });
  vi.mocked(listSourceProviders).mockResolvedValue([{ id: "corp", name: "企业 GitLab", kind: "gitlab", enabled: true }]);
  vi.mocked(listSourceProviderProjects).mockResolvedValue({
    items: [
      { id: 42, name: "Worker", pathWithNamespace: "platform/worker" },
      { id: 88, name: "Location Engine", pathWithNamespace: "lsap/location-engine" },
    ],
    page: 1,
    perPage: 30,
  });
  vi.mocked(getNotificationRoutingSettings).mockResolvedValue({ enabled: true, routes: [{ id: "route-ops", name: "运维通知", kind: "webhook", enabled: true }] });
});

describe("GitLabProjectHubPage", () => {
  it("keeps read-only roles away from CRUD and pipeline mutation while exposing failure logs with filtering via progressive drill-down", async () => {
    render(<GitLabProjectHubPage canManage={false} canTrigger={false} />);
    expect(await screen.findByRole("button", { name: "Worker" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "纳管项目" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "编辑" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Worker" }));
    const failedJob = await screen.findByRole("button", { name: "compile-worker" });
    expect(screen.queryByRole("button", { name: "触发流水线" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^重\s*试$/ })).not.toBeInTheDocument();
    fireEvent.click(failedJob);
    expect(await screen.findByText(/compiler exited with status 1/)).toBeInTheDocument();
    expect(gitlabHubApi.log).toHaveBeenCalledWith(project.id, 201);
    expect(gitlabHubApi.action).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("过滤任务日志"), { target: { value: "status 1" } });
    expect(screen.getByText("compiler exited with status 1")).toBeInTheDocument();
    expect(screen.queryByText(/line-1 ok/)).not.toBeInTheDocument();
  });

  it("shows the checked API and webhook state in project details", async () => {
    render(<GitLabProjectHubPage canManage canTrigger />);
    fireEvent.click(await screen.findByRole("button", { name: "Worker" }));
    expect(await screen.findByText("API 已连接 · Webhook 已配置")).toBeVisible();
  });

  it("lets admins select a GitLab project from the provider catalog instead of typing ID and path manually", async () => {
    const user = userEvent.setup();
    vi.mocked(gitlabHubApi.create).mockResolvedValue({ ...project, id: "managed-88", projectId: 88, projectPath: "lsap/location-engine", name: "Location Engine" });
    render(<GitLabProjectHubPage canManage canTrigger />);
    await screen.findByRole("button", { name: "Worker" });
    await user.click(screen.getByRole("button", { name: "纳管项目" }));
    await waitFor(() => expect(listSourceProviderProjects).toHaveBeenCalledWith("corp", { search: "", perPage: 30 }));
    await user.click(screen.getByRole("combobox", { name: "选择 GitLab 项目" }));
    await user.click(await screen.findByText("lsap/location-engine (#88)", { selector: ".ant-select-item-option-content" }));
    expect(screen.getByLabelText("项目名称")).toHaveValue("Location Engine");
    expect(screen.queryByRole("button", { name: "保存纳管配置" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "下一步" }));
    expect(await screen.findByText("Webhook 托管")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "下一步" }));
    expect(await screen.findByText("保存时创建或更新流水线回调")).toBeVisible();
    expect(gitlabHubApi.create).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "保存纳管配置" }));
    await waitFor(() =>
      expect(gitlabHubApi.create).toHaveBeenCalledWith(
        expect.objectContaining({
          providerId: "corp",
          projectId: 88,
          webhookManaged: true,
          projectPath: "lsap/location-engine",
          name: "Location Engine",
        }),
      ),
    );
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
    let resolveOld!: (value: PipelineRun[]) => void;
    const oldRuns = new Promise<PipelineRun[]>((resolve) => {
      resolveOld = resolve;
    });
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
