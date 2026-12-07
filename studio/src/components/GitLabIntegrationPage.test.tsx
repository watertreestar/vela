import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { GitLabIntegrationPage } from "./GitLabIntegrationPage";
import {
  deleteGitLabProjectWebhook,
  ensureGitLabProjectWebhook,
  getGitLabProjectWebhookStatus,
  getGitLabProviderSettings,
  getSourceProviderReadiness,
  listGitLabIntegrationEvents,
  listSecretReferences,
  listSourceProviderProjects,
  listSourceProviders,
  triggerGitLabPipeline,
} from "../lib/api";

vi.mock("../lib/api", () => ({
  deleteGitLabProjectWebhook: vi.fn(),
  ensureGitLabProjectWebhook: vi.fn(),
  getGitLabProjectWebhookStatus: vi.fn(),
  getGitLabProviderSettings: vi.fn(),
  getSourceProviderReadiness: vi.fn(),
  listSecretReferences: vi.fn(),
  listGitLabIntegrationEvents: vi.fn(),
  listSourceProviderProjects: vi.fn(),
  listSourceProviders: vi.fn(),
  triggerGitLabPipeline: vi.fn(),
  testGitLabProviderSettings: vi.fn(),
  updateGitLabProviderSettings: vi.fn(),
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

describe("GitLabIntegrationPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.matchMedia = vi.fn(mockMatchMedia);
    vi.mocked(listSourceProviders).mockResolvedValue([
      { id: "corp", name: "公司 GitLab", kind: "gitlab", enabled: true },
    ]);
    vi.mocked(getGitLabProviderSettings).mockResolvedValue({
      enabled: true,
      id: "corp",
      name: "公司 GitLab",
      baseUrl: "https://gitlab.test",
      credentialType: "service-account-pat",
      secretRef: "secret:gitlab/org",
      allowedProjects: [],
      origin: "managed",
    });
    vi.mocked(listSecretReferences).mockResolvedValue([
      { id: "org", name: "GitLab org token", secretRef: "secret:gitlab/org", status: "enabled" },
    ]);
    vi.mocked(getSourceProviderReadiness).mockResolvedValue({
      providerId: "corp",
      status: "ready",
      reachable: true,
      authenticated: true,
      authMode: "deploy-token",
      legacyCredential: false,
      latencyMillis: 12,
      circuitState: "closed",
      requestsTotal: 18,
      retriesTotal: 2,
      catalogCacheHits: 7,
    });
    vi.mocked(listSourceProviderProjects).mockResolvedValue({
      items: [{ id: 42, name: "workloads", pathWithNamespace: "platform/workloads" }],
      page: 1,
      perPage: 100,
    });
    vi.mocked(listGitLabIntegrationEvents).mockResolvedValue([
      {
        id: "gld_1",
        deliveryId: "delivery-1",
        providerId: "corp",
        projectId: 42,
        projectPath: "platform/workloads",
        ref: "main",
        commitSha: "abcdef123456",
        pipelineId: 101,
        pipelineStatus: "success",
        pipelineUrl: "https://gitlab.test/pipelines/101",
        state: "preview_pending_approval",
        buildId: "gitlab-build-1",
        productId: "lsap",
        compatibilityId: "compat-1",
        receivedAt: "2026-10-20T10:00:00Z",
      },
    ]);
    vi.mocked(getGitLabProjectWebhookStatus).mockResolvedValue({
      project: { id: 42, name: "workloads", pathWithNamespace: "platform/workloads" },
      callbackUrl: "https://vela.test/api/integrations/gitlab/events/corp",
      configured: false,
      duplicateCount: 0,
      items: [],
    });
    vi.mocked(ensureGitLabProjectWebhook).mockResolvedValue({
      created: true,
      duplicateCount: 0,
      webhook: { id: 9, url: "https://vela.test/api/integrations/gitlab/events/corp" },
    });
    vi.mocked(deleteGitLabProjectWebhook).mockResolvedValue({});
  });

  it("shows traceable pipeline events and opens the linked build", async () => {
    const user = userEvent.setup();
    const onOpenBuild = vi.fn();
    render(<GitLabIntegrationPage builds={[{ id: "gitlab-build-1" }]} onOpenBuild={onOpenBuild} />);

    expect(await screen.findByText("platform/workloads")).toBeInTheDocument();
    expect(await screen.findByText("GitLab Provider 在线")).toBeInTheDocument();
    expect(screen.getByText("deploy-token")).toBeInTheDocument();
    expect(screen.getByText("熔断器正常")).toBeInTheDocument();
    expect(screen.getByText("请求 18 · 重试 2 · 缓存命中 7")).toBeInTheDocument();
    expect(screen.getByText("Preview 待审批")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "gitlab-build-1" }));
    expect(onOpenBuild).toHaveBeenCalledWith({ id: "gitlab-build-1" }, "gitlab-build-1");
  });

  it("creates a pipeline with explicit variables and does not render their values", async () => {
    const user = userEvent.setup();
    vi.mocked(triggerGitLabPipeline).mockResolvedValue({ id: 700, status: "created" });
    render(<GitLabIntegrationPage />);

    await screen.findByText("platform/workloads");
    await user.click(screen.getByRole("button", { name: "发起组件流水线" }));
    await user.click(screen.getByRole("combobox", { name: "GitLab 项目" }));
    await user.click(await screen.findByText("platform/workloads", { selector: ".ant-select-item-option-content" }));
    const variables = screen.getByRole("textbox", { name: "Pipeline 变量 JSON" });
    fireEvent.change(variables, { target: { value: `{"TOKEN_VALUE":"secret-that-must-not-render"}` } });
    await user.click(screen.getByRole("button", { name: "创建 Pipeline" }));

    await waitFor(() =>
      expect(triggerGitLabPipeline).toHaveBeenCalledWith("corp", {
        project: "42",
        ref: "main",
        variables: { TOKEN_VALUE: "secret-that-must-not-render" },
      }),
    );
    const table = screen.getByRole("table");
    expect(within(table).queryByText("secret-that-must-not-render")).not.toBeInTheDocument();
  });

  it("keeps trigger unavailable for viewers", async () => {
    render(<GitLabIntegrationPage canTrigger={false} />);
    expect(await screen.findByRole("button", { name: "当前角色不可创建 Pipeline" })).toBeDisabled();
  });

  it("lets an admin create the selected project webhook from Vela", async () => {
    const user = userEvent.setup();
    render(<GitLabIntegrationPage canManage />);
    await user.click(await screen.findByRole("button", { name: "项目 Webhook" }));
    await user.click(screen.getByRole("combobox", { name: "Webhook 项目" }));
    await user.click(await screen.findByText("platform/workloads", { selector: ".ant-select-item-option-content" }));
    await waitFor(() => expect(getGitLabProjectWebhookStatus).toHaveBeenCalledWith("corp", "42"));
    await user.click(screen.getByRole("button", { name: "由 Vela 创建 Webhook" }));
    await waitFor(() => expect(ensureGitLabProjectWebhook).toHaveBeenCalledWith("corp", "42"));
  });
});
