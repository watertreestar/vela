import { afterEach, describe, expect, it, vi } from "vitest";
import {
  AUTH_REQUIRED_EVENT,
  DEFAULT_API_URL,
  LogAccessError,
  PASSWORD_CHANGE_REQUIRED_EVENT,
  resolveApiUrl,
  shouldAttachAuth,
  changeOwnPassword,
  clearAuthState,
  followBuildLogs,
  buildOIDCAuthorizationURL,
  completeOIDCRedirect,
  discoverAuthSettings,
  deleteGitLabProjectWebhook,
  ensureGitLabProjectWebhook,
  exportAuditArchive,
  exportBuildReleaseEvidenceArchive,
  getArtifactStorageSettings,
  getAuthState,
  getBuildExecutionGraph,
  getGitLabProviderSettings,
  getGitLabProjectWebhookStatus,
  listAuditEvents,
  listGitLabIntegrationEvents,
  listProducts,
  listSourceProviderRegistryRepositories,
  listSourceProviderRegistryTags,
  logoutAuth,
  mergeRuntimeOIDCConfig,
  oidcCallbackParams,
  oidcLoginConfigured,
  roleFromJWT,
  setAuthState,
  testArtifactStorageSettings,
  testGitLabProviderSettings,
  triggerGitLabPipeline,
  updateArtifactStorageSettings,
  updateGitLabProviderSettings,
  uploadArtifact,
} from "./api";

type MockFetchFn = ReturnType<typeof vi.fn<typeof fetch>>;

interface MockJsonResponse {
  ok: boolean;
  status?: number;
  json: () => Promise<unknown>;
}

function mockFetchResolved(response: MockJsonResponse): MockFetchFn {
  const fn = vi.fn<typeof fetch>().mockResolvedValue(response as unknown as Response);
  globalThis.fetch = fn;
  return fn;
}

function mockFetchRejected(error: Error): MockFetchFn {
  const fn = vi.fn<typeof fetch>().mockRejectedValue(error);
  globalThis.fetch = fn;
  return fn;
}

describe("api error contract", () => {
  afterEach(() => {
    clearAuthState();
    vi.restoreAllMocks();
  });

  it("keeps structured i18n and correlation fields from conductor errors", async () => {
    mockFetchResolved({
      ok: false,
      status: 422,
      json: async () => ({
        error: {
          code: "BUILD_RELEASE_GATE_BLOCKED",
          status: 422,
          messageKey: "errors.build.releaseGateBlocked",
          message: "release gate blocked",
          severity: "warning",
          category: "business",
          retryable: false,
          userActionKey: "actions.fixReleaseGate",
          userAction: "fix release gate blockers before publishing",
          requestId: "req-test",
          correlationId: "corr-test",
          details: [{ code: "release.fixed-version", message: "release requires fixed version" }],
        },
      }),
    });

    await expect(listProducts()).rejects.toMatchObject({
      name: "ApiError",
      status: 422,
      code: "BUILD_RELEASE_GATE_BLOCKED",
      messageKey: "errors.build.releaseGateBlocked",
      userActionKey: "actions.fixReleaseGate",
      requestId: "req-test",
      correlationId: "corr-test",
      details: [{ code: "release.fixed-version" }],
    });
  });

  it("supports legacy error arrays", async () => {
    mockFetchResolved({
      ok: false,
      status: 400,
      json: async () => ({ error: "bad request", errors: ["field is required"] }),
    });

    await expect(listProducts()).rejects.toMatchObject({
      name: "ApiError",
      status: 400,
      code: "REQUEST_FAILED",
      message: "bad request：field is required",
      details: [{ message: "field is required" }],
    });
  });

  it("falls back when the response is not JSON", async () => {
    mockFetchResolved({
      ok: false,
      status: 500,
      json: async () => {
        throw new Error("not json");
      },
    });

    await expect(listProducts()).rejects.toMatchObject({
      name: "ApiError",
      status: 500,
      code: "REQUEST_FAILED",
      message: "Request failed: 500",
      severity: "critical",
      category: "system",
    });
  });

  it("maps network failures to a retryable API unavailable error", async () => {
    mockFetchRejected(new TypeError("Failed to fetch"));

    await expect(listProducts()).rejects.toMatchObject({
      name: "ApiError",
      status: 0,
      code: "API_UNAVAILABLE",
      messageKey: "errors.api.unavailable",
      message: "API unavailable",
      severity: "critical",
      category: "network",
      retryable: true,
      userActionKey: "actions.checkApiService",
      details: [{ code: "api.baseUrl", title: "API 地址", message: "http://localhost:8080" }],
    });
  });

  it("adds bearer authorization to API requests when a token is configured", async () => {
    setAuthState({ role: "operator", token: "operator-token" });
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => [],
    });

    await listProducts();

    expect(fetchMock).toHaveBeenCalledWith(
      "http://localhost:8080/api/products",
      expect.objectContaining({
        headers: expect.objectContaining({
          Authorization: "Bearer operator-token",
        }),
      }),
    );
  });

  it("loads the server-derived execution graph for a build", async () => {
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => ({ buildId: "build-1", nodes: [], edges: [] }),
    });

    await getBuildExecutionGraph("build 1");

    expect(fetchMock).toHaveBeenCalledWith(
      "http://localhost:8080/api/builds/build 1/execution-graph",
      expect.any(Object),
    );
  });

  it("lists GitLab deliveries and triggers pipelines asynchronously", async () => {
    const fetchMock = mockFetchResolved({ ok: true, status: 202, json: async () => [] });

    await listGitLabIntegrationEvents({ limit: 25 });
    await triggerGitLabPipeline("corp gitlab", { project: "42", ref: "main", variables: { VELA_PRODUCT: "lsap" } });

    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      "http://localhost:8080/api/integrations/gitlab/events?limit=25",
      expect.any(Object),
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      "http://localhost:8080/api/source-providers/corp%20gitlab/pipeline-triggers",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ project: "42", ref: "main", variables: { VELA_PRODUCT: "lsap" } }),
      }),
    );
  });

  it("manages GitLab project webhooks through Conductor", async () => {
    const fetchMock = mockFetchResolved({ ok: true, status: 200, json: async () => ({ configured: true }) });

    await getGitLabProjectWebhookStatus("corp/gitlab", "42");
    await ensureGitLabProjectWebhook("corp/gitlab", "42");
    await deleteGitLabProjectWebhook("corp/gitlab", "42", 9);

    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      "http://localhost:8080/api/source-providers/corp%2Fgitlab/project-webhooks?project=42",
    );
    expect(fetchMock.mock.calls[1]?.[0]).toBe(
      "http://localhost:8080/api/source-providers/corp%2Fgitlab/project-webhooks",
    );
    expect(fetchMock.mock.calls[1]?.[1]).toEqual(
      expect.objectContaining({ method: "PUT", body: JSON.stringify({ project: "42" }) }),
    );
    expect(fetchMock.mock.calls[2]?.[0]).toBe(
      "http://localhost:8080/api/source-providers/corp%2Fgitlab/project-webhooks/9?project=42",
    );
    expect(fetchMock.mock.calls[2]?.[1]).toEqual(expect.objectContaining({ method: "DELETE" }));
  });

  it("builds GitLab Registry catalog requests with project ownership parameters", async () => {
    const fetchMock = mockFetchResolved({ ok: true, status: 200, json: async () => ({ items: [] }) });

    await listSourceProviderRegistryRepositories("corp/gitlab", "platform/api", { page: 2, perPage: 25 });
    await listSourceProviderRegistryTags("corp/gitlab", "platform/api", 17, { perPage: 50 });

    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      "http://localhost:8080/api/source-providers/corp%2Fgitlab/registry-repositories?project=platform%2Fapi&page=2&perPage=25",
    );
    expect(fetchMock.mock.calls[1]?.[0]).toBe(
      "http://localhost:8080/api/source-providers/corp%2Fgitlab/registry-tags?project=platform%2Fapi&registryRepositoryId=17&page=1&perPage=50",
    );
  });

  it("reads, tests, and updates managed artifact storage settings", async () => {
    const fetchMock = mockFetchResolved({ ok: true, status: 200, json: async () => ({ status: "ready" }) });
    const input = { backend: "s3", endpoint: "https://objects.example.test", bucket: "artifacts", credentialMode: "iam" };

    await getArtifactStorageSettings();
    await testArtifactStorageSettings(input);
    await updateArtifactStorageSettings(input);

    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      "http://localhost:8080/api/settings/artifact-storage",
      expect.any(Object),
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      "http://localhost:8080/api/settings/artifact-storage/test",
      expect.objectContaining({ method: "POST", body: JSON.stringify(input) }),
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      3,
      "http://localhost:8080/api/settings/artifact-storage",
      expect.objectContaining({ method: "PUT", body: JSON.stringify(input) }),
    );
  });

  it("discovers managed OIDC endpoints from an issuer", async () => {
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => ({ issuer: "https://idp.example.test" }),
    });

    await discoverAuthSettings("https://idp.example.test");

    expect(fetchMock).toHaveBeenCalledWith(
      "http://localhost:8080/api/settings/auth/discover",
      expect.objectContaining({ method: "POST", body: JSON.stringify({ issuer: "https://idp.example.test" }) }),
    );
  });

  it("reads, tests, and updates managed GitLab provider settings", async () => {
    const fetchMock = mockFetchResolved({ ok: true, json: async () => ({ status: "ready" }) });
    const input = {
      enabled: true,
      id: "corp",
      baseUrl: "https://gitlab.test",
      credentialType: "service-account-pat",
      secretRef: "secret:gitlab/org",
    };

    await getGitLabProviderSettings();
    await testGitLabProviderSettings(input);
    await updateGitLabProviderSettings(input);

    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      "http://localhost:8080/api/settings/gitlab-provider",
      expect.any(Object),
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      "http://localhost:8080/api/settings/gitlab-provider/test",
      expect.objectContaining({ method: "POST", body: JSON.stringify(input) }),
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      3,
      "http://localhost:8080/api/settings/gitlab-provider",
      expect.objectContaining({ method: "PUT", body: JSON.stringify(input) }),
    );
  });

  it("posts logout with the current bearer token", async () => {
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => ({ status: "ok", revoked: true }),
    });

    await logoutAuth("session-token");

    expect(fetchMock).toHaveBeenCalledWith(
      "http://localhost:8080/api/auth/logout",
      expect.objectContaining({
        method: "POST",
        headers: expect.objectContaining({
          Authorization: "Bearer session-token",
        }),
      }),
    );
  });

  it("adds bearer authorization to upload requests without forcing JSON content type", async () => {
    setAuthState({ role: "operator", token: "operator-token" });
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => ({ id: "upload-1" }),
    });

    await uploadArtifact(new File(["payload"], "payload.bin"));

    expect(fetchMock).toHaveBeenCalledWith(
      "http://localhost:8080/api/uploads",
      expect.objectContaining({
        method: "POST",
        headers: { Authorization: "Bearer operator-token" },
      }),
    );
  });

  it("builds audit event and archive query parameters", async () => {
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => [],
    });

    await listAuditEvents({ action: "build.download", buildId: "build-1", limit: "25" });
    await exportAuditArchive({ productId: "lsap", uploadId: "upload-1" });

    const eventsUrl = new URL(String(fetchMock.mock.calls[0]?.[0]));
    expect(eventsUrl.pathname).toBe("/api/audit-events");
    expect(eventsUrl.searchParams.get("action")).toBe("build.download");
    expect(eventsUrl.searchParams.get("buildId")).toBe("build-1");
    expect(eventsUrl.searchParams.get("limit")).toBe("25");

    const archiveUrl = new URL(String(fetchMock.mock.calls[1]?.[0]));
    expect(archiveUrl.pathname).toBe("/api/audit-events/archive");
    expect(archiveUrl.searchParams.get("productId")).toBe("lsap");
    expect(archiveUrl.searchParams.get("uploadId")).toBe("upload-1");
  });

  it("exports signed release evidence archive for a build", async () => {
    setAuthState({ role: "viewer", token: "viewer-token" });
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => ({ schemaVersion: "packaging.release.evidence/v1" }),
    });

    await exportBuildReleaseEvidenceArchive("build-1");

    expect(fetchMock).toHaveBeenCalledWith(
      "http://localhost:8080/api/builds/build-1/release-evidence/archive",
      expect.objectContaining({
        headers: expect.objectContaining({
          Authorization: "Bearer viewer-token",
        }),
      }),
    );
  });

  it("does not clear auth or emit AUTH_REQUIRED_EVENT on 401 from /api/auth/change-password", async () => {
    setAuthState({ role: "operator", token: "local-session-token", source: "local", authType: "local", username: "alice" });
    mockFetchResolved({
      ok: false,
      status: 401,
      json: async () => ({
        error: {
          code: "AUTH_INVALID_CREDENTIALS",
          message: "current password is incorrect",
        },
      }),
    });
    const onAuthRequired = vi.fn();
    window.addEventListener(AUTH_REQUIRED_EVENT, onAuthRequired);
    try {
      await expect(changeOwnPassword("wrong-old-pass", "NewStrongPass123!")).rejects.toMatchObject({
        status: 401,
        code: "AUTH_INVALID_CREDENTIALS",
      });
      expect(getAuthState().token).toBe("local-session-token");
      expect(onAuthRequired).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener(AUTH_REQUIRED_EVENT, onAuthRequired);
    }
  });

  it("emits PASSWORD_CHANGE_REQUIRED_EVENT and marks mustChangePassword on 403 AUTH_PASSWORD_CHANGE_REQUIRED", async () => {
    setAuthState({ role: "operator", token: "local-session-token", source: "local", authType: "local", username: "alice" });
    mockFetchResolved({
      ok: false,
      status: 403,
      json: async () => ({
        error: {
          code: "AUTH_PASSWORD_CHANGE_REQUIRED",
          message: "password change is required before accessing this resource",
        },
      }),
    });
    const onPasswordRequired = vi.fn();
    window.addEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, onPasswordRequired);
    try {
      await expect(listProducts()).rejects.toMatchObject({
        status: 403,
        code: "AUTH_PASSWORD_CHANGE_REQUIRED",
      });
      expect(getAuthState().token).toBe("local-session-token");
      expect(getAuthState().mustChangePassword).toBe(true);
      expect(onPasswordRequired).toHaveBeenCalledTimes(1);
    } finally {
      window.removeEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, onPasswordRequired);
    }
  });
});

describe("runtime OIDC configuration", () => {
  it("treats a reachable runtime response as authoritative, including omitted and cleared fields", () => {
    expect(
      mergeRuntimeOIDCConfig(
        { enabled: true, authorizationUrl: "", clientId: "" },
        {
          authorizationUrl: "https://stale.example.test/authorize",
          tokenUrl: "https://stale.example.test/token",
          brokerUrl: "/stale-broker",
          clientId: "stale-client",
          redirectUri: "/callback",
        },
      ),
    ).toEqual({
      enabled: true,
      authorizationUrl: "",
      tokenUrl: "",
      brokerUrl: "",
      clientId: "",
      redirectUri: "/callback",
      scope: "openid profile email",
      responseType: "token",
      roleClaim: "roles",
      adminRole: "admin",
      operatorRole: "operator",
      qaRole: "qa",
      productRole: "product",
      viewerRole: "viewer",
    });
  });

  it("does not show OIDC login when runtime authentication is disabled", () => {
    expect(
      oidcLoginConfigured({
        enabled: false,
        authorizationUrl: "https://idp.example.test/authorize",
        clientId: "vela",
      }),
    ).toBe(false);
  });
});

function jwtWithClaims(claims: Record<string, unknown>): string {
  const encode = (payload: Record<string, unknown>): string =>
    window.btoa(JSON.stringify(payload)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  return `${encode({ alg: "RS256" })}.${encode(claims)}.signature`;
}

describe("OIDC browser auth helpers", () => {
  afterEach(() => {
    clearAuthState();
    window.sessionStorage.clear();
    vi.restoreAllMocks();
  });

  it("builds an OIDC authorization redirect URL", () => {
    const url = new URL(
      buildOIDCAuthorizationURL(
        {
          authorizationUrl: "https://idp.example.test/auth",
          clientId: "packaging-ui",
          responseType: "token",
          scope: "openid profile",
          redirectUri: "https://packaging.example.test/callback",
        },
        "state-1",
      ),
    );

    expect(url.origin + url.pathname).toBe("https://idp.example.test/auth");
    expect(url.searchParams.get("client_id")).toBe("packaging-ui");
    expect(url.searchParams.get("response_type")).toBe("token");
    expect(url.searchParams.get("redirect_uri")).toBe("https://packaging.example.test/callback");
    expect(url.searchParams.get("state")).toBe("state-1");
    expect(url.searchParams.get("nonce")).toBe("state-1");
  });

  it("builds an OIDC authorization code URL with PKCE challenge", () => {
    const url = new URL(
      buildOIDCAuthorizationURL(
        {
          authorizationUrl: "https://idp.example.test/auth",
          clientId: "packaging-ui",
          responseType: "code",
          scope: "openid profile",
          redirectUri: "https://packaging.example.test/callback",
        },
        "state-1",
        { challenge: "challenge-1" },
      ),
    );

    expect(url.searchParams.get("response_type")).toBe("code");
    expect(url.searchParams.get("code_challenge")).toBe("challenge-1");
    expect(url.searchParams.get("code_challenge_method")).toBe("S256");
  });

  it("parses callback tokens and stores studio role from JWT claims", async () => {
    const token = jwtWithClaims({ roles: ["packaging-operator"], sub: "alice" });
    window.sessionStorage.setItem("packaging.oidc.state", "state-1");
    window.history.pushState({}, "", `/#access_token=${token}&state=state-1`);

    const result = await completeOIDCRedirect({
      roleClaim: "roles",
      operatorRole: "packaging-operator",
      adminRole: "packaging-admin",
      viewerRole: "packaging-viewer",
    });

    expect(result).toMatchObject({ ok: true, role: "operator" });
    expect(JSON.parse(window.localStorage.getItem("packaging.auth") || "{}")).toMatchObject({
      token,
      role: "operator",
      source: "oidc",
    });
  });

  it("exchanges an authorization code with the PKCE verifier and stores the returned token", async () => {
    const token = jwtWithClaims({ roles: ["packaging-admin"], sub: "alice" });
    window.sessionStorage.setItem("packaging.oidc.state", "state-1");
    window.sessionStorage.setItem("packaging.oidc.codeVerifier", "verifier-1");
    window.history.pushState({}, "", "/?code=code-1&state=state-1");
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => ({ access_token: token, token_type: "Bearer" }),
    });

    const result = await completeOIDCRedirect({
      tokenUrl: "https://idp.example.test/token",
      clientId: "packaging-ui",
      responseType: "code",
      redirectUri: "https://packaging.example.test/callback",
      roleClaim: "roles",
      adminRole: "packaging-admin",
      operatorRole: "packaging-operator",
      viewerRole: "packaging-viewer",
    });

    expect(result).toMatchObject({ ok: true, role: "admin" });
    expect(fetchMock).toHaveBeenCalledWith(
      "https://idp.example.test/token",
      expect.objectContaining({
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
      }),
    );
    const body = fetchMock.mock.calls[0]?.[1]?.body as URLSearchParams;
    expect(body.get("grant_type")).toBe("authorization_code");
    expect(body.get("client_id")).toBe("packaging-ui");
    expect(body.get("code")).toBe("code-1");
    expect(body.get("code_verifier")).toBe("verifier-1");
    expect(JSON.parse(window.localStorage.getItem("packaging.auth") || "{}")).toMatchObject({
      token,
      role: "admin",
      source: "oidc",
    });
    expect(window.sessionStorage.getItem("packaging.oidc.codeVerifier")).toBeNull();
  });

  it("can exchange an authorization code through the conductor OIDC broker", async () => {
    const sessionToken = jwtWithClaims({ roles: ["packaging-operator"], sub: "alice" });
    window.sessionStorage.setItem("packaging.oidc.state", "state-1");
    window.sessionStorage.setItem("packaging.oidc.codeVerifier", "verifier-1");
    window.history.pushState({}, "", "/?code=code-1&state=state-1");
    const fetchMock = mockFetchResolved({
      ok: true,
      status: 200,
      json: async () => ({ token: sessionToken, tokenType: "Bearer", role: "operator" }),
    });

    const result = await completeOIDCRedirect({
      brokerUrl: "/api/auth/oidc/token",
      clientId: "packaging-ui",
      responseType: "code",
      redirectUri: "https://packaging.example.test/callback",
      roleClaim: "roles",
      adminRole: "packaging-admin",
      operatorRole: "packaging-operator",
      viewerRole: "packaging-viewer",
    });

    expect(result).toMatchObject({ ok: true, role: "operator" });
    expect(fetchMock).toHaveBeenCalledWith(
      "http://localhost:8080/api/auth/oidc/token",
      expect.objectContaining({
        method: "POST",
        headers: { "Content-Type": "application/json" },
      }),
    );
    expect(JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body || "{}"))).toMatchObject({
      code: "code-1",
      codeVerifier: "verifier-1",
      redirectUri: "https://packaging.example.test/callback",
    });
    expect(JSON.parse(window.localStorage.getItem("packaging.auth") || "{}")).toMatchObject({
      token: sessionToken,
      role: "operator",
      source: "oidc",
    });
  });

  it("shares an in-flight callback exchange and permits a later independent login", async () => {
    const config = { brokerUrl: "/api/auth/oidc/token", responseType: "code", clientId: "packaging-ui" };
    window.sessionStorage.setItem("packaging.oidc.state", "state-1");
    window.sessionStorage.setItem("packaging.oidc.codeVerifier", "verifier-1");
    window.history.replaceState({}, "", "/overview?code=code-1&state=state-1");
    const fetchMock = vi.fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify({ token: "session-1", role: "qa" }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ token: "session-2", role: "product" }), { status: 200 }));
    globalThis.fetch = fetchMock;

    const results = await Promise.all([completeOIDCRedirect(config), completeOIDCRedirect(config)]);

    expect(results).toEqual([
      { ok: true, token: "session-1", role: "qa" },
      { ok: true, token: "session-1", role: "qa" },
    ]);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(window.location.search).toBe("");
    expect(await completeOIDCRedirect(config)).toBeNull();

    window.sessionStorage.setItem("packaging.oidc.state", "state-2");
    window.sessionStorage.setItem("packaging.oidc.codeVerifier", "verifier-2");
    window.history.replaceState({}, "", "/overview?code=code-2&state=state-2");
    expect(await completeOIDCRedirect(config)).toEqual({ ok: true, token: "session-2", role: "product" });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(JSON.parse(window.localStorage.getItem("packaging.auth") || "{}")).toMatchObject({
      token: "session-2", role: "product", source: "oidc",
    });
  });

  it("rejects mismatched OIDC callback state before token exchange", async () => {
    window.sessionStorage.setItem("packaging.oidc.state", "expected");
    window.sessionStorage.setItem("packaging.oidc.codeVerifier", "verifier-1");
    window.history.pushState({}, "", "/?code=code-1&state=actual");
    const fetchMock = vi.fn<typeof fetch>();
    globalThis.fetch = fetchMock;

    const result = await completeOIDCRedirect({
      tokenUrl: "https://idp.example.test/token",
      clientId: "packaging-ui",
      responseType: "code",
    });

    expect(result).toMatchObject({ ok: false, error: "OIDC state mismatch" });
    expect(fetchMock).not.toHaveBeenCalled();
    expect(window.localStorage.getItem("packaging.auth")).toBeNull();
  });

  it("maps JWT role claim values to studio roles", () => {
    expect(
      roleFromJWT(jwtWithClaims({ groups: "packaging-admin packaging-user" }), {
        roleClaim: "groups",
        adminRole: "packaging-admin",
        operatorRole: "packaging-operator",
        viewerRole: "packaging-viewer",
      }),
    ).toBe("admin");
  });

  it("merges OIDC callback params from hash and search", () => {
    const params = oidcCallbackParams("#access_token=a&state=hash", "?state=query&expires_in=3600");

    expect(params.get("access_token")).toBe("a");
    expect(params.get("state")).toBe("query");
    expect(params.get("expires_in")).toBe("3600");
  });
});

it("reads split UTF-8 log frames and reports server errors without exposing the payload", async () => {
  const bytes = new TextEncoder().encode(
    'event: log\r\ndata: {"sequence":2,"message":"开始"}\r\n\r\nevent: error\ndata: {"message":"internal"}\n\n',
  );
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const byte of bytes) controller.enqueue(Uint8Array.of(byte));
      controller.close();
    },
  });
  const original = globalThis.fetch;
  globalThis.fetch = vi.fn<typeof fetch>().mockResolvedValue(new Response(body, {
    headers: {"Content-Type":"text/event-stream; charset=utf-8"},
  }));
  const receive = vi.fn();
  try {
    await expect(followBuildLogs("sample", new AbortController().signal, vi.fn(), receive)).rejects.toThrow("服务端无法继续读取");
    expect(receive).toHaveBeenCalledWith([{sequence:2, message:"开始"}]);
  } finally {
    globalThis.fetch = original;
  }
});

describe("followBuildLogs auth propagation", () => {
  afterEach(() => {
    clearAuthState();
    vi.restoreAllMocks();
  });

  it("clears auth and emits AUTH_REQUIRED_EVENT before throwing LogAccessError on 401", async () => {
    setAuthState({ role: "operator", token: "expired-token", source: "local", username: "alice" });
    const original = globalThis.fetch;
    globalThis.fetch = vi.fn<typeof fetch>().mockResolvedValue(new Response(null, { status: 401 }));
    const receivedEvents: Array<CustomEvent<{ expired?: boolean }>> = [];
    const onAuthRequired = (event: Event) => {
      receivedEvents.push(event as CustomEvent<{ expired?: boolean }>);
    };
    window.addEventListener(AUTH_REQUIRED_EVENT, onAuthRequired);
    try {
      await expect(
        followBuildLogs("build-401", new AbortController().signal, vi.fn(), vi.fn()),
      ).rejects.toThrow(LogAccessError);
      expect(getAuthState().token).toBe("");
      expect(receivedEvents).toHaveLength(1);
      expect(receivedEvents[0]?.detail).toEqual({ expired: true });
    } finally {
      window.removeEventListener(AUTH_REQUIRED_EVENT, onAuthRequired);
      globalThis.fetch = original;
    }
  });

  it("emits PASSWORD_CHANGE_REQUIRED_EVENT and marks mustChangePassword on 403 AUTH_PASSWORD_CHANGE_REQUIRED", async () => {
    setAuthState({ role: "operator", token: "session-token", source: "local", username: "alice" });
    const original = globalThis.fetch;
    globalThis.fetch = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(
        JSON.stringify({
          error: {
            code: "AUTH_PASSWORD_CHANGE_REQUIRED",
            message: "password change required",
          },
        }),
        { status: 403, headers: { "Content-Type": "application/json" } },
      ),
    );
    const onPasswordRequired = vi.fn();
    window.addEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, onPasswordRequired);
    try {
      await expect(
        followBuildLogs("build-403-pwd", new AbortController().signal, vi.fn(), vi.fn()),
      ).rejects.toThrow(LogAccessError);
      expect(getAuthState().token).toBe("session-token");
      expect(getAuthState().mustChangePassword).toBe(true);
      expect(onPasswordRequired).toHaveBeenCalledTimes(1);
    } finally {
      window.removeEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, onPasswordRequired);
      globalThis.fetch = original;
    }
  });

  it("throws LogAccessError without emitting password change event on regular 403", async () => {
    setAuthState({ role: "viewer", token: "viewer-token", source: "local", username: "bob" });
    const original = globalThis.fetch;
    globalThis.fetch = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(
        JSON.stringify({
          error: {
            code: "FORBIDDEN",
            message: "forbidden",
          },
        }),
        { status: 403, headers: { "Content-Type": "application/json" } },
      ),
    );
    const onPasswordRequired = vi.fn();
    window.addEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, onPasswordRequired);
    try {
      await expect(
        followBuildLogs("build-403-rbac", new AbortController().signal, vi.fn(), vi.fn()),
      ).rejects.toThrow(LogAccessError);
      expect(getAuthState().token).toBe("viewer-token");
      expect(getAuthState().mustChangePassword).toBe(false);
      expect(onPasswordRequired).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, onPasswordRequired);
      globalThis.fetch = original;
    }
  });
});

describe("API base URL resolution and auth attachment", () => {
  afterEach(() => {
    clearAuthState();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("defaults to http://localhost:8080 when VITE_API_URL is unset or blank", () => {
    expect(resolveApiUrl(undefined)).toBe(DEFAULT_API_URL);
    expect(resolveApiUrl("")).toBe(DEFAULT_API_URL);
    expect(resolveApiUrl("   ")).toBe(DEFAULT_API_URL);
  });

  it("resolves same-origin (trimmed, case-insensitive) to browser origin or explicit origin", () => {
    expect(resolveApiUrl("same-origin", "https://vela.example.test")).toBe("https://vela.example.test");
    expect(resolveApiUrl("  SAME-ORIGIN  ", "https://vela.example.test/")).toBe("https://vela.example.test");
    expect(resolveApiUrl("Same-Origin")).toBe(window.location.origin);
  });

  it("falls back to http://localhost:8080 for same-origin when window or origin is unavailable", () => {
    expect(resolveApiUrl("same-origin", "")).toBe(DEFAULT_API_URL);
    expect(resolveApiUrl("same-origin", null)).toBe(DEFAULT_API_URL);
    expect(resolveApiUrl("same-origin", "null")).toBe(DEFAULT_API_URL);

    vi.stubGlobal("window", undefined);
    expect(resolveApiUrl("same-origin")).toBe(DEFAULT_API_URL);
  });

  it("trims explicit API URLs and strips trailing slashes", () => {
    expect(resolveApiUrl("  https://conductor.example.test///  ")).toBe("https://conductor.example.test");
    expect(resolveApiUrl("http://127.0.0.1:9090")).toBe("http://127.0.0.1:9090");
  });

  it("attaches bearer auth only to same-origin or relative /api/ URLs when a token exists", () => {
    expect(shouldAttachAuth("/api/products")).toBe(false);

    setAuthState({ role: "operator", token: "operator-token" });
    const sameOriginBase = resolveApiUrl("same-origin", "https://vela.example.test");

    expect(shouldAttachAuth("/api/products", sameOriginBase)).toBe(true);
    expect(shouldAttachAuth("https://vela.example.test/api/builds", sameOriginBase)).toBe(true);
    expect(shouldAttachAuth("https://other.example.test/api/builds", sameOriginBase)).toBe(false);
    expect(shouldAttachAuth("//evil.example.test/api/builds", sameOriginBase)).toBe(false);
    expect(shouldAttachAuth("http://localhost:8080/api/products")).toBe(true);
    expect(shouldAttachAuth("http://localhost:9999/api/products")).toBe(false);
  });
});
