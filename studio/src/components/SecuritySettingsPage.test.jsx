import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { SecuritySettingsPage } from "./SecuritySettingsPage";

vi.mock("../lib/api", () => ({
  getSecretBackendSettings: vi.fn(), listSecretReferences: vi.fn(), testSecretBackendSettings: vi.fn(), updateSecretBackendSettings: vi.fn(),
  getAuthSettings: vi.fn(), testAuthSettings: vi.fn(), updateAuthSettings: vi.fn(),
  discoverAuthSettings: vi.fn(),
}));

import { discoverAuthSettings, getAuthSettings, getSecretBackendSettings, listSecretReferences, testAuthSettings, testSecretBackendSettings, updateAuthSettings, updateSecretBackendSettings } from "../lib/api";

describe("SecuritySettingsPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.matchMedia = vi.fn().mockReturnValue({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} });
    getSecretBackendSettings.mockResolvedValue({ backend: "env", envPrefix: "PACKAGING_SECRET_", origin: "bootstrap" });
    listSecretReferences.mockResolvedValue([{ id: "demo", name: "Demo", secretRef: "secret:demo", status: "enabled" }]);
    testSecretBackendSettings.mockResolvedValue({ status: "ready", referenceVerified: false });
    updateSecretBackendSettings.mockResolvedValue({ backend: "env", envPrefix: "VELA_", origin: "managed" });
    getAuthSettings.mockResolvedValue({ enabled: false, bootstrapRecovery: true, origin: "bootstrap" });
    testAuthSettings.mockResolvedValue({ status: "ready", oidcVerified: false });
    updateAuthSettings.mockResolvedValue({ enabled: false, bootstrapRecovery: true, origin: "managed" });
    discoverAuthSettings.mockResolvedValue({ issuer: "https://idp.example.test", authorizationUrl: "https://idp.example.test/authorize", tokenUrl: "https://idp.example.test/token", jwksUrl: "https://idp.example.test/jwks" });
  });

  it("loads, tests, and applies operator-safe settings", async () => {
    render(<SecuritySettingsPage canManage />);
    expect(await screen.findByDisplayValue("PACKAGING_SECRET_")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("环境变量前缀"), { target: { value: "VELA_" } });
    fireEvent.click(screen.getByRole("button", { name: "测试 Secret Backend" }));
    await waitFor(() => expect(testSecretBackendSettings).toHaveBeenCalledWith(expect.objectContaining({ backend: "env", envPrefix: "VELA_" })));
    fireEvent.click(screen.getByRole("button", { name: "保存并应用 Secret Backend" }));
    await waitFor(() => expect(updateSecretBackendSettings).toHaveBeenCalledWith(expect.objectContaining({ backend: "env", envPrefix: "VELA_" })));
  });

  it("is read-only without management permission", async () => {
    render(<SecuritySettingsPage canManage={false} />);
    expect((await screen.findAllByText("当前为只读视图")).length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: "保存并应用 Secret Backend" })).toBeDisabled();
  });

  it("tests and applies authentication settings without raw secrets", async () => {
    render(<SecuritySettingsPage canManage />);
    await screen.findByText("OIDC Provider");
    fireEvent.click(screen.getByRole("button", { name: "测试认证配置" }));
    await waitFor(() => expect(testAuthSettings).toHaveBeenCalledWith(expect.not.objectContaining({ clientSecret: expect.anything(), sessionHmacKey: expect.anything() })));
    fireEvent.click(screen.getByRole("button", { name: "保存并应用认证配置" }));
    await waitFor(() => expect(updateAuthSettings).toHaveBeenCalledWith(expect.objectContaining({ enabled: false })));
  });

  it("discovers OIDC endpoints from the issuer", async () => {
    getAuthSettings.mockResolvedValue({ enabled: false, issuer: "https://idp.example.test", bootstrapRecovery: true, origin: "managed" });
    render(<SecuritySettingsPage canManage />);
    fireEvent.click(await screen.findByRole("button", { name: "发现 OIDC 配置" }));
    await waitFor(() => expect(discoverAuthSettings).toHaveBeenCalledWith("https://idp.example.test"));
    expect(await screen.findByDisplayValue("https://idp.example.test/jwks")).toBeInTheDocument();
  });
});
