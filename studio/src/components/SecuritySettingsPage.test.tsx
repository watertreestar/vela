import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { SecuritySettingsPage } from "./SecuritySettingsPage";

vi.mock("../lib/api", () => ({
  getSecretBackendSettings: vi.fn(),
  listSecretReferences: vi.fn(),
  testSecretBackendSettings: vi.fn(),
  updateSecretBackendSettings: vi.fn(),
  getAuthSettings: vi.fn(),
  testAuthSettings: vi.fn(),
  updateAuthSettings: vi.fn(),
  discoverAuthSettings: vi.fn(),
}));

import {
  discoverAuthSettings,
  getAuthSettings,
  getSecretBackendSettings,
  listSecretReferences,
  testAuthSettings,
  testSecretBackendSettings,
  updateAuthSettings,
  updateSecretBackendSettings,
} from "../lib/api";

describe("SecuritySettingsPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.matchMedia = vi.fn().mockImplementation(
      (query: string): MediaQueryList => ({
        matches: false,
        media: query,
        onchange: null,
        addListener() {},
        removeListener() {},
        addEventListener() {},
        removeEventListener() {},
        dispatchEvent() {
          return false;
        },
      }),
    );
    vi.mocked(getSecretBackendSettings).mockResolvedValue({
      backend: "env",
      envPrefix: "PACKAGING_SECRET_",
      origin: "bootstrap",
    });
    vi.mocked(listSecretReferences).mockResolvedValue([
      { id: "demo", name: "Demo", secretRef: "secret:demo", status: "enabled" },
    ]);
    vi.mocked(testSecretBackendSettings).mockResolvedValue({ status: "ready", referenceVerified: false });
    vi.mocked(updateSecretBackendSettings).mockResolvedValue({ backend: "env", envPrefix: "VELA_", origin: "managed" });
    vi.mocked(getAuthSettings).mockResolvedValue({ enabled: false, bootstrapRecovery: true, origin: "bootstrap" });
    vi.mocked(testAuthSettings).mockResolvedValue({ status: "ready", oidcVerified: false });
    vi.mocked(updateAuthSettings).mockResolvedValue({ enabled: false, bootstrapRecovery: true, origin: "managed" });
    vi.mocked(discoverAuthSettings).mockResolvedValue({
      issuer: "https://idp.example.test",
      authorizationUrl: "https://idp.example.test/authorize",
      tokenUrl: "https://idp.example.test/token",
      jwksUrl: "https://idp.example.test/jwks",
    });
  });

  it("loads, tests, and applies operator-safe settings", async () => {
    render(<SecuritySettingsPage canManage />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑密钥后端" }));
    expect(await screen.findByDisplayValue("PACKAGING_SECRET_")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("环境变量前缀"), { target: { value: "VELA_" } });
    fireEvent.click(screen.getByRole("button", { name: "测试 Secret Backend" }));
    await waitFor(() =>
      expect(testSecretBackendSettings).toHaveBeenCalledWith(expect.objectContaining({ backend: "env", envPrefix: "VELA_" })),
    );
    fireEvent.click(screen.getByRole("button", { name: "保存并应用 Secret Backend" }));
    await waitFor(() =>
      expect(updateSecretBackendSettings).toHaveBeenCalledWith(
        expect.objectContaining({ backend: "env", envPrefix: "VELA_" }),
      ),
    );
  });

  it("is read-only without management permission", async () => {
    render(<SecuritySettingsPage canManage={false} />);
    expect((await screen.findAllByText("当前为只读视图")).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: "保存并应用 Secret Backend" })).not.toBeInTheDocument();
  });

  it("tests and applies authentication settings without raw secrets", async () => {
    render(<SecuritySettingsPage canManage />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑认证配置" }));
    await screen.findByText("单点登录（OIDC）");
    fireEvent.change(screen.getByLabelText("OIDC 测试角色值"), { target: { value: "release-qa" } });
    fireEvent.change(screen.getByLabelText("OIDC 产品角色值"), { target: { value: "release-product" } });
    fireEvent.click(screen.getByRole("button", { name: "测试认证配置" }));
    expect(await screen.findByText(/认证草稿已验证/)).toBeInTheDocument();
    await waitFor(() =>
      expect(testAuthSettings).toHaveBeenCalledWith(
        expect.not.objectContaining({ clientSecret: expect.anything(), sessionHmacKey: expect.anything() }),
      ),
    );
    fireEvent.click(screen.getByRole("button", { name: "保存并应用认证配置" }));
    await waitFor(() => expect(updateAuthSettings).toHaveBeenCalledWith(expect.objectContaining({ enabled: false, qaRole: "release-qa", productRole: "release-product" })));
  });

  it("discovers OIDC endpoints from the issuer", async () => {
    vi.mocked(getAuthSettings).mockResolvedValue({
      enabled: false,
      issuer: "https://idp.example.test",
      bootstrapRecovery: true,
      origin: "managed",
    });
    render(<SecuritySettingsPage canManage />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑认证配置" }));
    fireEvent.click(await screen.findByRole("button", { name: "发现 OIDC 配置" }));
    await waitFor(() => expect(discoverAuthSettings).toHaveBeenCalledWith("https://idp.example.test"));
    expect(await screen.findByDisplayValue("https://idp.example.test/jwks")).toBeInTheDocument();
  });

  it("marks bootstrap-locked secret backend fields read-only while allowing safe metadata test and save", async () => {
    vi.mocked(getSecretBackendSettings).mockResolvedValue({
      backend: "vault",
      secretFile: "/run/secrets/vela.json",
      sopsFile: "/run/secrets/sops.yaml",
      sopsCommand: "sops",
      vaultAddr: "https://vault.internal:8200",
      vaultNamespace: "team-a",
      vaultKVMount: "secret",
      vaultSecretField: "value",
      nomadAddr: "https://nomad.internal:4646",
      nomadNamespace: "default",
      origin: "bootstrap",
    });
    vi.mocked(updateSecretBackendSettings).mockResolvedValue({
      backend: "vault",
      vaultAddr: "https://vault.internal:8200",
      vaultNamespace: "team-b",
      vaultKVMount: "secret",
      vaultSecretField: "value",
      origin: "managed",
    });

    render(<SecuritySettingsPage canManage />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑密钥后端" }));

    const vaultAddrInput = await screen.findByLabelText("Vault 地址");
    expect(vaultAddrInput).toHaveAttribute("readonly");
    expect(vaultAddrInput).toHaveValue("https://vault.internal:8200");
    expect(screen.getByText(/由 Conductor 启动环境变量（VAULT_ADDR）托管/)).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("Vault Namespace"), { target: { value: "team-b" } });
    fireEvent.click(screen.getByRole("button", { name: "测试 Secret Backend" }));
    await waitFor(() =>
      expect(testSecretBackendSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          backend: "vault",
          vaultAddr: "https://vault.internal:8200",
          vaultNamespace: "team-b",
        }),
      ),
    );
    fireEvent.click(screen.getByRole("button", { name: "保存并应用 Secret Backend" }));
    await waitFor(() =>
      expect(updateSecretBackendSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          backend: "vault",
          vaultAddr: "https://vault.internal:8200",
          vaultNamespace: "team-b",
        }),
      ),
    );
  });

  it("shows read-only sopsCommand/nomadAddr and allowed-directory hints for file/sops backends", async () => {
    vi.mocked(getSecretBackendSettings).mockResolvedValue({
      backend: "sops",
      secretFile: "/run/secrets/vela.json",
      sopsFile: "/run/secrets/sops.yaml",
      sopsCommand: "sops",
      nomadAddr: "https://nomad.internal:4646",
      origin: "bootstrap",
    });

    const { unmount } = render(<SecuritySettingsPage canManage />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑密钥后端" }));
    const sopsCmdInput = await screen.findByLabelText("SOPS 命令");
    expect(sopsCmdInput).toHaveAttribute("readonly");
    expect(sopsCmdInput).toHaveValue("sops");
    expect(screen.getByText(/由 Conductor 启动配置托管/)).toBeInTheDocument();
    expect(screen.getByText(/须位于 Conductor 启动配置允许目录内/)).toBeInTheDocument();
    unmount();

    vi.mocked(getSecretBackendSettings).mockResolvedValue({
      backend: "nomad",
      nomadAddr: "https://nomad.internal:4646",
      origin: "bootstrap",
    });
    const { unmount: unmountNomad } = render(<SecuritySettingsPage canManage />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑密钥后端" }));
    const nomadAddrInput = await screen.findByLabelText("Nomad 地址");
    expect(nomadAddrInput).toHaveAttribute("readonly");
    expect(nomadAddrInput).toHaveValue("https://nomad.internal:4646");
    expect(screen.getByText(/由 Conductor 启动环境变量（NOMAD_ADDR）托管/)).toBeInTheDocument();
    unmountNomad();

    vi.mocked(getSecretBackendSettings).mockResolvedValue({
      backend: "file",
      secretFile: "/run/secrets/vela.json",
      origin: "bootstrap",
    });
    render(<SecuritySettingsPage canManage />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑密钥后端" }));
    expect(await screen.findByLabelText("JSON 文件路径")).not.toHaveAttribute("readonly");
    expect(screen.getByText(/须位于 Conductor 启动配置允许目录内/)).toBeInTheDocument();
  });
});
