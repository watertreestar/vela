import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { GitLabProviderSettingsPanel } from "./GitLabProviderSettingsPanel";
import {
  getGitLabProviderSettings,
  listSecretReferences,
  testGitLabProviderSettings,
  updateGitLabProviderSettings,
} from "../lib/api";
import type { GitLabProviderSettings } from "../types/vela";

vi.mock("../lib/api", () => ({
  getGitLabProviderSettings: vi.fn(),
  listSecretReferences: vi.fn(),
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

const settings: GitLabProviderSettings = {
  enabled: true,
  id: "corp-gitlab",
  name: "公司 GitLab",
  baseUrl: "https://gitlab.test",
  credentialType: "service-account-pat",
  secretRef: "secret:gitlab/org-reader",
  allowedProjects: [],
  registryUsername: "vela-bot",
  origin: "managed",
  webhookUrl: "https://vela.test/api/integrations/gitlab/events/corp-gitlab",
  webhookSecretRef: "secret:gitlab/webhook",
  webhookManagementSecretRef: "secret:gitlab/webhook-manager",
};

beforeEach(() => {
  vi.clearAllMocks();
  window.matchMedia = vi.fn(mockMatchMedia);
  vi.mocked(getGitLabProviderSettings).mockResolvedValue(settings);
  vi.mocked(listSecretReferences).mockResolvedValue([
    { id: "org", name: "GitLab org reader", secretRef: "secret:gitlab/org-reader", status: "enabled" },
    { id: "webhook", name: "GitLab webhook", secretRef: "secret:gitlab/webhook", status: "enabled" },
    { id: "manager", name: "GitLab webhook manager", secretRef: "secret:gitlab/webhook-manager", status: "enabled" },
  ]);
  vi.mocked(testGitLabProviderSettings).mockResolvedValue({ status: "ready", authenticated: true, latencyMillis: 8 });
  vi.mocked(updateGitLabProviderSettings).mockResolvedValue(settings);
});

it("manages one provider credential without exposing a raw token field", async () => {
  const user = userEvent.setup();
  render(<GitLabProviderSettingsPanel canManage />);

  expect(await screen.findByDisplayValue("https://gitlab.test")).toBeInTheDocument();
  expect(screen.queryByLabelText(/^Token$/)).not.toBeInTheDocument();
  expect(screen.getByText("凭据可见的全部项目")).toBeInTheDocument();
  expect(screen.getByDisplayValue("https://vela.test/api/integrations/gitlab/events/corp-gitlab")).toBeInTheDocument();
  expect(screen.getByText("已配置")).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "测试目录访问" }));
  await waitFor(() =>
    expect(testGitLabProviderSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        id: "corp-gitlab",
        secretRef: "secret:gitlab/org-reader",
        allowedProjects: [],
        webhookSecretRef: "secret:gitlab/webhook",
        webhookManagementSecretRef: "secret:gitlab/webhook-manager",
      }),
    ),
  );
  expect(await screen.findByText("代码源可用")).toBeInTheDocument();
  expect(screen.getByRole("status")).toHaveTextContent("代码源可用");
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "保存并应用" }));
  await waitFor(() => expect(updateGitLabProviderSettings).toHaveBeenCalled());
});

it("keeps a degraded connection status visible without treating it as a transient success", async () => {
  vi.mocked(testGitLabProviderSettings).mockResolvedValue({ status: "degraded", message: "旧令牌需要迁移" });
  render(<GitLabProviderSettingsPanel canManage />);
  fireEvent.click(await screen.findByRole("button", { name: "测试目录访问" }));
  expect(await screen.findByRole("status")).toHaveTextContent("可用，待迁移");
  expect(screen.getByRole("status")).toHaveTextContent("旧令牌需要迁移");
});

it("keeps provider mutation controls read-only for non-admin users", async () => {
  render(<GitLabProviderSettingsPanel canManage={false} />);
  expect(await screen.findByText("当前为只读视图")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "保存并应用" })).toBeDisabled();
});
