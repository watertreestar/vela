import type {
  ApiErrorDetail,
  ArtifactStorageSettings,
  ComponentBuildPolicy,
  ComponentBuildRequest,
  ComponentExpectedOutput,
  ComponentStorageObject,
  ComponentVersion,
  AuditEvent,
  AuthMeResponse,
  AuthSettings,
  AuthState,
  AutomationWorkflow,
  LocalLoginResponse,
  LocalUser,
  BuildAutomationRuns,
  BuildLogEntry,
  BuildLock,
  BuildRecord,
  ComponentResolutionResult,
  ComponentSource,
  ExecutionGraph,
  GitLabIntegrationEvent,
  GitLabJob,
  GitLabJobArtifactFile,
  GitLabPackage,
  GitLabPackageFile,
  GitLabPipeline,
  GitLabProject,
  GitLabProjectWebhookResult,
  GitLabProjectWebhookStatus,
  GitLabProviderReadiness,
  GitLabProviderSettings,
  GitLabRegistryRepository,
  GitLabRegistryTag,
  JSONObject,
  ManifestDryRunResult,
  ManifestRevision,
  NotificationDelivery,
  NotificationItem,
  NotificationRoutingSettings,
  OIDCConfig,
  OverlayRecord,
  Product,
  ProductConfigFile,
  ProductConfigFilesResponse,
  ConfigFileScope,
  ReleaseCheckResult,
  RunnerStatus,
  SecretBackendSettings,
  SecretReference,
  SecretReferenceReadiness,
  SourceCatalogPage,
  SourceProvider,
  UploadRecord,
} from "../types/vela";

export const DEFAULT_API_URL = "http://localhost:8080";

export function resolveApiUrl(
  configured: string | null | undefined = import.meta.env.VITE_API_URL,
  origin?: string | null,
): string {
  const trimmed = String(configured ?? "").trim();
  if (!trimmed) {
    return DEFAULT_API_URL;
  }
  if (trimmed.toLowerCase() === "same-origin") {
    const candidateOrigin =
      origin !== undefined
        ? origin
        : typeof window !== "undefined"
          ? window.location?.origin
          : undefined;
    const normalizedOrigin = String(candidateOrigin ?? "").trim().replace(/\/+$/, "");
    if (normalizedOrigin && normalizedOrigin !== "null") {
      return normalizedOrigin;
    }
    return DEFAULT_API_URL;
  }
  return trimmed.replace(/\/+$/, "");
}

export const API_URL: string = resolveApiUrl();
const AUTH_STORAGE_KEY = "packaging.auth";
const OIDC_STATE_KEY = "packaging.oidc.state";
const OIDC_CODE_VERIFIER_KEY = "packaging.oidc.codeVerifier";
let authGeneration = 0;
export const getAuthGeneration = () => authGeneration;

export const OIDC_CONFIG: OIDCConfig = {
  authorizationUrl: import.meta.env.VITE_OIDC_AUTHORIZATION_URL || "",
  tokenUrl: import.meta.env.VITE_OIDC_TOKEN_URL || "",
  brokerUrl: import.meta.env.VITE_OIDC_BROKER_URL || "",
  clientId: import.meta.env.VITE_OIDC_CLIENT_ID || "",
  scope: import.meta.env.VITE_OIDC_SCOPE || "openid profile email",
  responseType: import.meta.env.VITE_OIDC_RESPONSE_TYPE || "token",
  redirectUri: import.meta.env.VITE_OIDC_REDIRECT_URI || "",
  roleClaim: import.meta.env.VITE_OIDC_ROLE_CLAIM || "roles",
  adminRole: import.meta.env.VITE_OIDC_ADMIN_ROLE || "admin",
  operatorRole: import.meta.env.VITE_OIDC_OPERATOR_ROLE || "operator",
  qaRole: import.meta.env.VITE_OIDC_QA_ROLE || "qa",
  productRole: import.meta.env.VITE_OIDC_PRODUCT_ROLE || "product",
  viewerRole: import.meta.env.VITE_OIDC_VIEWER_ROLE || "viewer",
};

export interface ApiErrorOptions {
  status: number;
  code?: string;
  messageKey?: string;
  message: string;
  severity?: string;
  category?: string;
  retryable?: boolean;
  userActionKey?: string;
  userAction?: string;
  requestId?: string;
  correlationId?: string;
  details?: ApiErrorDetail[];
}

export class ApiError extends Error {
  status: number;
  code: string;
  messageKey: string;
  severity: string;
  category: string;
  retryable: boolean;
  userActionKey: string;
  userAction: string;
  requestId: string;
  correlationId: string;
  details: ApiErrorDetail[];

  constructor({
    status,
    code,
    messageKey,
    message,
    severity,
    category,
    retryable,
    userActionKey,
    userAction,
    requestId,
    correlationId,
    details,
  }: ApiErrorOptions) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code || "REQUEST_FAILED";
    this.messageKey = messageKey || "";
    this.severity = severity || (status >= 500 ? "critical" : "error");
    this.category = category || "system";
    this.retryable = Boolean(retryable);
    this.userActionKey = userActionKey || "";
    this.userAction = userAction || "";
    this.requestId = requestId || "";
    this.correlationId = correlationId || "";
    this.details = details || [];
  }
}

interface RawErrorPayload {
  error?: string | Partial<ApiErrorOptions>;
  errors?: string[];
}

function toApiError(payload: RawErrorPayload | null, status: number, fallback: string): ApiError {
  const error = payload?.error;
  if (error && typeof error === "object") {
    return new ApiError({
      status,
      code: error.code,
      messageKey: error.messageKey,
      message: error.message || fallback,
      severity: error.severity,
      category: error.category,
      retryable: error.retryable,
      userActionKey: error.userActionKey,
      userAction: error.userAction,
      requestId: error.requestId,
      correlationId: error.correlationId,
      details: error.details || [],
    });
  }
  const details: ApiErrorDetail[] = Array.isArray(payload?.errors)
    ? payload.errors.map((message) => ({ message }))
    : [];
  const message =
    typeof error === "string"
      ? `${error}${details.length ? `：${details.map((item) => item.message).join("；")}` : ""}`
      : fallback;
  return new ApiError({ status, message, details });
}

function toNetworkError(): ApiError {
  return new ApiError({
    status: 0,
    code: "API_UNAVAILABLE",
    messageKey: "errors.api.unavailable",
    message: "API unavailable",
    severity: "critical",
    category: "network",
    retryable: true,
    userActionKey: "actions.checkApiService",
    details: [{ code: "api.baseUrl", title: "API 地址", message: API_URL }],
  });
}

async function fetchWithNetworkError(url: string, options?: RequestInit): Promise<Response> {
  try {
    return await fetch(url, options);
  } catch {
    throw toNetworkError();
  }
}

function readStoredAuth(): AuthState {
  if (typeof window === "undefined") return { token: "", role: "" };
  try {
    const parsed = JSON.parse(window.localStorage?.getItem(AUTH_STORAGE_KEY) || "{}") as Record<string, unknown>;
    return {
      token: typeof parsed.token === "string" ? parsed.token : "",
      role: typeof parsed.role === "string" ? parsed.role : "",
      source: typeof parsed.source === "string" ? parsed.source : "",
      username: typeof parsed.username === "string" ? parsed.username : "",
      displayName: typeof parsed.displayName === "string" ? parsed.displayName : "",
      authType: typeof parsed.authType === "string" ? parsed.authType : "",
      mustChangePassword: parsed.mustChangePassword === true,
    };
  } catch {
    return { token: "", role: "", source: "", username: "", displayName: "", authType: "", mustChangePassword: false };
  }
}

export function shouldAttachAuth(url: string, apiBaseUrl: string = API_URL): boolean {
  const token = readStoredAuth().token;
  if (!token) return false;
  const raw = String(url || "");
  if (raw.startsWith("/api/")) return true;
  try {
    const requestUrl = new URL(raw, apiBaseUrl);
    const apiUrl = new URL(apiBaseUrl);
    return requestUrl.origin === apiUrl.origin;
  } catch {
    return false;
  }
}

function authHeaders(url: string): Record<string, string> {
  const auth = readStoredAuth();
  if (!auth.token || !shouldAttachAuth(url)) return {};
  return { Authorization: `Bearer ${auth.token}` };
}

export function getAuthState(): AuthState {
  return readStoredAuth();
}

export function setAuthState(auth: Partial<AuthState> | null | undefined): void {
  authGeneration += 1;
  if (typeof window === "undefined") return;
  const next: AuthState = {
    token: String(auth?.token || "").trim(),
    role: String(auth?.role || "").trim(),
    source: String(auth?.source || "").trim(),
    username: String(auth?.username || "").trim() || undefined,
    displayName: String(auth?.displayName || "").trim() || undefined,
    authType: String(auth?.authType || "").trim() || undefined,
    mustChangePassword: auth?.mustChangePassword ? true : undefined,
  };
  if (!next.token) {
    window.localStorage?.removeItem(AUTH_STORAGE_KEY);
    return;
  }
  window.localStorage?.setItem(AUTH_STORAGE_KEY, JSON.stringify(next));
}

export function clearAuthState(): void {
  authGeneration += 1;
  if (typeof window !== "undefined") {
    window.localStorage?.removeItem(AUTH_STORAGE_KEY);
  }
}

export function logoutAuth(token: string = readStoredAuth().token): Promise<{ status: string; revoked: boolean }> {
  const currentToken = String(token || "").trim();
  if (!currentToken) {
    return Promise.resolve({ status: "ok", revoked: false });
  }
  return request<{ status: string; revoked: boolean }>("/api/auth/logout", {
    method: "POST",
    headers: { Authorization: `Bearer ${currentToken}` },
  });
}

export function oidcLoginConfigured(config: Partial<OIDCConfig> = OIDC_CONFIG): boolean {
  if (config.enabled === false) return false;
  if (!config.authorizationUrl || !config.clientId) return false;
  return !isOIDCCodeFlow(config) || Boolean(config.tokenUrl || config.brokerUrl);
}

export function mergeRuntimeOIDCConfig(
  dynamic: Partial<OIDCConfig> | null | undefined,
  fallback: Partial<OIDCConfig> = OIDC_CONFIG,
): OIDCConfig {
  const base: OIDCConfig = { ...OIDC_CONFIG, ...fallback };
  if (!dynamic || typeof dynamic !== "object") return base;
  return {
    ...base,
    enabled: false,
    authorizationUrl: "",
    tokenUrl: "",
    brokerUrl: "",
    clientId: "",
    scope: "openid profile email",
    responseType: "token",
    roleClaim: "roles",
    adminRole: "admin",
    operatorRole: "operator",
    qaRole: "qa",
    productRole: "product",
    viewerRole: "viewer",
    ...dynamic,
  };
}

export function oidcRedirectUri(config: Partial<OIDCConfig> = OIDC_CONFIG): string {
  if (config.redirectUri) return config.redirectUri;
  if (typeof window === "undefined") return "";
  return `${window.location.origin}${window.location.pathname}`;
}

export async function startOIDCLogin(config: OIDCConfig = OIDC_CONFIG): Promise<boolean> {
  if (typeof window === "undefined" || !oidcLoginConfigured(config)) return false;
  const state = randomState();
  window.sessionStorage?.setItem(OIDC_STATE_KEY, state);
  try {
    const pkce = isOIDCCodeFlow(config) ? await createPKCEPair() : null;
    if (pkce?.verifier) {
      window.sessionStorage?.setItem(OIDC_CODE_VERIFIER_KEY, pkce.verifier);
    }
    window.location.assign(buildOIDCAuthorizationURL(config, state, pkce));
  } catch (error) {
    window.sessionStorage?.removeItem(OIDC_STATE_KEY);
    window.sessionStorage?.removeItem(OIDC_CODE_VERIFIER_KEY);
    throw error;
  }
  return true;
}

export interface PKCEPair {
  verifier: string;
  challenge: string;
}

export function buildOIDCAuthorizationURL(
  config: Partial<OIDCConfig> = OIDC_CONFIG,
  state = "",
  pkce: Partial<PKCEPair> | null = null,
): string {
  const authorizationUrl = new URL(config.authorizationUrl || "");
  authorizationUrl.searchParams.set("client_id", config.clientId || "");
  authorizationUrl.searchParams.set("response_type", config.responseType || "token");
  authorizationUrl.searchParams.set("scope", config.scope || "openid profile email");
  authorizationUrl.searchParams.set("redirect_uri", oidcRedirectUri(config));
  authorizationUrl.searchParams.set("state", state);
  authorizationUrl.searchParams.set("nonce", state);
  if (isOIDCCodeFlow(config) && pkce?.challenge) {
    authorizationUrl.searchParams.set("code_challenge", pkce.challenge);
    authorizationUrl.searchParams.set("code_challenge_method", "S256");
  }
  return authorizationUrl.toString();
}

export type OIDCRedirectResult =
  | { ok: true; token: string; role: string }
  | { ok: false; error: string }
  | null;

let oidcRedirectInFlight: Promise<OIDCRedirectResult> | null = null;

export async function completeOIDCRedirect(config: Partial<OIDCConfig> = OIDC_CONFIG): Promise<OIDCRedirectResult> {
  if (typeof window === "undefined") return null;
  if (oidcRedirectInFlight) return oidcRedirectInFlight;
  const params = oidcCallbackParams(window.location.hash, window.location.search);
  if (!params.has("access_token") && !params.has("id_token") && !params.has("code") && !params.has("error")) return null;
  const completion = finishOIDCRedirect(config, params);
  oidcRedirectInFlight = completion;
  try {
    return await completion;
  } finally {
    oidcRedirectInFlight = null;
  }
}

async function finishOIDCRedirect(config: Partial<OIDCConfig>, params: URLSearchParams): Promise<OIDCRedirectResult> {
  if (params.has("error")) {
    return { ok: false, error: params.get("error_description") || params.get("error") || "OIDC login failed" };
  }
  const expectedState = window.sessionStorage?.getItem(OIDC_STATE_KEY) || "";
  const actualState = params.get("state") || "";
  if (expectedState && expectedState !== actualState) {
    return { ok: false, error: "OIDC state mismatch" };
  }
  let token = params.get("access_token") || params.get("id_token") || "";
  let brokerRole = "";
  if (!token && params.has("code")) {
    try {
      const tokenPayload = await exchangeOIDCCode(config, params.get("code") || "");
      token = tokenPayload.access_token || tokenPayload.id_token || "";
      brokerRole = tokenPayload.role || "";
    } catch (error) {
      return { ok: false, error: error instanceof Error ? error.message : "OIDC token exchange failed" };
    }
  }
  if (!token) {
    return { ok: false, error: "OIDC token missing" };
  }
  const role = brokerRole || roleFromJWT(token, config) || "viewer";
  setAuthState({ token, role, source: "oidc" });
  window.sessionStorage?.removeItem(OIDC_STATE_KEY);
  window.sessionStorage?.removeItem(OIDC_CODE_VERIFIER_KEY);
  cleanOIDCCallbackURL();
  return { ok: true, token, role };
}

export function oidcCallbackParams(hash: string, search: string): URLSearchParams {
  const params = new URLSearchParams();
  for (const raw of [hash, search]) {
    const value = String(raw || "").replace(/^[#?]/, "");
    if (!value) continue;
    const current = new URLSearchParams(value);
    for (const [key, item] of current.entries()) {
      params.set(key, item);
    }
  }
  return params;
}

export function roleFromJWT(token: string, config: Partial<OIDCConfig> = OIDC_CONFIG): string {
  const claims = decodeJWTClaims(token);
  const values = claimValues(claims?.[config.roleClaim || "roles"]);
  if (values.includes(config.adminRole || "admin")) return "admin";
  if (values.includes(config.operatorRole || "operator")) return "operator";
  if (values.includes(config.qaRole || "qa")) return "qa";
  if (values.includes(config.productRole || "product")) return "product";
  if (values.includes(config.viewerRole || "viewer")) return "viewer";
  return "";
}

function decodeJWTClaims(token: string): Record<string, unknown> | null {
  const payload = String(token || "").split(".")[1];
  if (!payload) return null;
  try {
    const padded = payload.padEnd(payload.length + ((4 - (payload.length % 4)) % 4), "=");
    return JSON.parse(window.atob(padded.replace(/-/g, "+").replace(/_/g, "/"))) as Record<string, unknown>;
  } catch {
    return null;
  }
}

function claimValues(value: unknown): string[] {
  if (typeof value === "string") return value.split(/[,\s]+/).filter(Boolean);
  if (Array.isArray(value)) {
    return value
      .filter((item): item is string => typeof item === "string" && item.trim().length > 0)
      .map((item) => item.trim());
  }
  return [];
}

function randomState(): string {
  const bytes = new Uint8Array(16);
  window.crypto?.getRandomValues?.(bytes);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("") || String(Date.now());
}

function isOIDCCodeFlow(config: Partial<OIDCConfig> = OIDC_CONFIG): boolean {
  return String(config.responseType || "").toLowerCase() === "code";
}

async function createPKCEPair(): Promise<PKCEPair> {
  const verifier = base64URLRandom(32);
  const subtle = window.crypto?.subtle || globalThis.crypto?.subtle;
  if (!subtle?.digest || typeof TextEncoder === "undefined") {
    throw new Error("OIDC PKCE requires Web Crypto");
  }
  const digest = await subtle.digest("SHA-256", new TextEncoder().encode(verifier));
  return { verifier, challenge: base64URLFromBytes(new Uint8Array(digest)) };
}

function base64URLRandom(size: number): string {
  const bytes = new Uint8Array(size);
  window.crypto?.getRandomValues?.(bytes);
  return base64URLFromBytes(bytes);
}

function base64URLFromBytes(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return window.btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

interface TokenExchangePayload {
  access_token?: string;
  id_token?: string;
  token?: string;
  role?: string;
  error?: string | { message?: string };
  error_description?: string;
}

async function exchangeOIDCCode(config: Partial<OIDCConfig>, code: string): Promise<TokenExchangePayload> {
  if (config.brokerUrl) {
    return exchangeOIDCCodeWithBroker(config, code);
  }
  if (!config.tokenUrl) {
    throw new Error("OIDC token endpoint is not configured");
  }
  const codeVerifier = window.sessionStorage?.getItem(OIDC_CODE_VERIFIER_KEY) || "";
  if (!codeVerifier) {
    throw new Error("OIDC PKCE verifier missing");
  }
  const body = new URLSearchParams({
    grant_type: "authorization_code",
    client_id: config.clientId || "",
    code,
    redirect_uri: oidcRedirectUri(config),
    code_verifier: codeVerifier,
  });
  const response = await fetch(config.tokenUrl, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body,
  });
  const payload = (await response.json().catch(() => ({}))) as TokenExchangePayload;
  if (!response.ok) {
    const errText = typeof payload.error === "string" ? payload.error : payload.error?.message;
    throw new Error(payload.error_description || errText || `OIDC token exchange failed: ${response.status}`);
  }
  return payload;
}

async function exchangeOIDCCodeWithBroker(config: Partial<OIDCConfig>, code: string): Promise<TokenExchangePayload> {
  const codeVerifier = window.sessionStorage?.getItem(OIDC_CODE_VERIFIER_KEY) || "";
  if (!codeVerifier) {
    throw new Error("OIDC PKCE verifier missing");
  }
  const response = await fetch(new URL(config.brokerUrl || "", API_URL).toString(), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      code,
      codeVerifier,
      redirectUri: oidcRedirectUri(config),
    }),
  });
  const payload = (await response.json().catch(() => ({}))) as TokenExchangePayload;
  if (!response.ok) {
    const errText = typeof payload.error === "string" ? payload.error : payload.error?.message;
    throw new Error(errText || payload.error_description || `OIDC broker failed: ${response.status}`);
  }
  return {
    access_token: payload.token || payload.access_token || payload.id_token || "",
    id_token: payload.id_token || "",
    role: payload.role || "",
  };
}

function cleanOIDCCallbackURL(): void {
  const params = new URLSearchParams(window.location.search);
  for (const key of ["code", "access_token", "id_token", "token_type", "expires_in", "state", "session_state"]) {
    params.delete(key);
  }
  const search = params.toString();
  window.history.replaceState({}, document.title, `${window.location.pathname}${search ? `?${search}` : ""}`);
}

export const AUTH_REQUIRED_EVENT = "vela:auth-required";
export const PASSWORD_CHANGE_REQUIRED_EVENT = "vela:password-change-required";

function notifyAuthRequiredIfNeeded(error: ApiError, path: string): void {
  if (error.status === 403 && error.code === "AUTH_PASSWORD_CHANGE_REQUIRED") {
    const current = getAuthState();
    if (current.token && !current.mustChangePassword) {
      setAuthState({ ...current, mustChangePassword: true });
    }
    if (typeof window !== "undefined") {
      window.dispatchEvent(new CustomEvent(PASSWORD_CHANGE_REQUIRED_EVENT));
    }
    return;
  }
  if (error.status !== 401 && error.code !== "AUTH_REQUIRED") return;
  if (path.startsWith("/api/auth/login") || path.startsWith("/api/auth/oidc") || path.startsWith("/api/auth/change-password")) return;
  const hadToken = Boolean(getAuthState().token);
  clearAuthState();
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(AUTH_REQUIRED_EVENT, { detail: { expired: hadToken } }));
  }
}

export async function request<T = unknown>(path: string, options: RequestInit = {}, inspectResponse?: (response: Response) => void): Promise<T> {
  const startedToken = getAuthState().token;
  const startedGeneration = getAuthGeneration();
  const customHeaders = options.headers && !Array.isArray(options.headers) && !(options.headers instanceof Headers)
    ? (options.headers as Record<string, string>)
    : {};
  const response = await fetchWithNetworkError(`${API_URL}${path}`, {
    ...options,
    headers: {
      "Content-Type": "application/json",
      ...authHeaders(`${API_URL}${path}`),
      ...customHeaders,
    },
  });

  const payload = (await response.json().catch(() => null)) as (T & RawErrorPayload) | null;
  if (!response.ok) {
    const apiError = toApiError(payload, response.status, `Request failed: ${response.status}`);
    if (getAuthState().token === startedToken && getAuthGeneration() === startedGeneration && !options.signal?.aborted) notifyAuthRequiredIfNeeded(apiError, path);
    throw apiError;
  }
  inspectResponse?.(response);
  return payload as T;
}

export function listProducts(): Promise<Product[]> {
  return request<Product[]>("/api/products");
}

export function getHealth(): Promise<{ status: string }> {
  return request<{ status: string }>("/api/health");
}

export function getServerCapabilities(): Promise<{ windowsSigningConfigured: boolean }> {
  return request<{ windowsSigningConfigured: boolean }>("/api/capabilities");
}

export function getPublicAuthConfig(): Promise<Partial<OIDCConfig>> {
  return request<Partial<OIDCConfig>>("/api/auth/config");
}

export function listSourceProviders(): Promise<SourceProvider[]> {
  return request<SourceProvider[]>("/api/source-providers");
}

export function getSourceProviderReadiness(providerId: string): Promise<GitLabProviderReadiness> {
  return request<GitLabProviderReadiness>(`/api/source-providers/${encodeURIComponent(providerId)}/readiness`);
}

export function listSecretReferences(): Promise<SecretReference[]> {
  return request<SecretReference[]>("/api/secret-references");
}

export function getSecretReferenceReadiness(): Promise<SecretReferenceReadiness> {
  return request<SecretReferenceReadiness>("/api/secret-references/readiness");
}

export function getAutomationWorkflow(): Promise<AutomationWorkflow> {
  return request<AutomationWorkflow>("/api/automation-workflow");
}

export function updateAutomationWorkflow(payload: AutomationWorkflow): Promise<AutomationWorkflow> {
  return request<AutomationWorkflow>("/api/automation-workflow", { method: "PUT", body: JSON.stringify(payload) });
}

export function getNotificationRoutingSettings(): Promise<NotificationRoutingSettings> {
  return request<NotificationRoutingSettings>("/api/settings/notification-routing");
}

export function updateNotificationRoutingSettings(
  payload: NotificationRoutingSettings,
): Promise<NotificationRoutingSettings> {
  return request<NotificationRoutingSettings>("/api/settings/notification-routing", {
    method: "PUT",
    body: JSON.stringify(payload),
  });
}

export function testNotificationRoute(id: string): Promise<NotificationDelivery> {
  return request<NotificationDelivery>(`/api/settings/notification-routing/${encodeURIComponent(id)}/test`, {
    method: "POST",
  });
}

export function retryNotificationDelivery(id: string): Promise<NotificationDelivery> {
  return request<NotificationDelivery>(`/api/notification-deliveries/${encodeURIComponent(id)}/retry`, {
    method: "POST",
  });
}

export function listNotificationDeliveries(filter: Record<string, string | number | undefined> = {}): Promise<NotificationDelivery[]> {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) {
    if (value !== undefined && value !== null && value !== "") query.set(key, String(value));
  }
  const suffix = query.toString();
  return request<NotificationDelivery[]>(`/api/notification-deliveries${suffix ? `?${suffix}` : ""}`);
}

export function getArtifactStorageSettings(): Promise<ArtifactStorageSettings> {
  return request<ArtifactStorageSettings>("/api/settings/artifact-storage");
}

export function testArtifactStorageSettings(input: Partial<ArtifactStorageSettings>): Promise<JSONObject> {
  return request<JSONObject>("/api/settings/artifact-storage/test", { method: "POST", body: JSON.stringify(input) });
}

export function updateArtifactStorageSettings(
  input: Partial<ArtifactStorageSettings>,
): Promise<ArtifactStorageSettings> {
  return request<ArtifactStorageSettings>("/api/settings/artifact-storage", {
    method: "PUT",
    body: JSON.stringify(input),
  });
}

export function getComponentStorageSettings(): Promise<ArtifactStorageSettings> {
  return request<ArtifactStorageSettings>("/api/settings/component-storage");
}
export function testComponentStorageSettings(input: Partial<ArtifactStorageSettings>): Promise<JSONObject> {
  return request<JSONObject>("/api/settings/component-storage/test", { method: "POST", body: JSON.stringify(input) });
}
export function updateComponentStorageSettings(input: Partial<ArtifactStorageSettings>): Promise<ArtifactStorageSettings> {
  return request<ArtifactStorageSettings>("/api/settings/component-storage", { method: "PUT", body: JSON.stringify(input) });
}
export function getComponentBuildPolicy(): Promise<ComponentBuildPolicy[]> {
  return request<ComponentBuildPolicy[]>("/api/component-build-policy");
}
export function updateComponentBuildPolicy(policies: ComponentBuildPolicy[]): Promise<ComponentBuildPolicy[]> {
  return request<ComponentBuildPolicy[]>("/api/component-build-policy", {
    method: "PUT",
    body: JSON.stringify(policies),
  });
}
export interface CreateProductInput {
  id: string;
  name: string;
  description?: string;
  targets?: string[];
  profiles?: string[];
  versions?: string[];
  installDirs?: Record<string, string>;
  candidateApprovalRequired?: boolean;
  cloneFromProductId?: string;
}
export function createProduct(input: CreateProductInput): Promise<Product> {
  return request<Product>("/api/products", {
    method: "POST",
    body: JSON.stringify(input),
  });
}
export function listComponentBuildRequests(): Promise<ComponentBuildRequest[]> {
  return request<ComponentBuildRequest[]>("/api/component-build-requests");
}
export function createComponentBuildRequest(input: { providerId: string; project: string; ref: string; expected: ComponentExpectedOutput[]; variables: Record<string, string> }, idempotencyKey: string): Promise<ComponentBuildRequest> {
  return request<ComponentBuildRequest>("/api/component-build-requests", { method: "POST", headers: { "Idempotency-Key": idempotencyKey }, body: JSON.stringify(input) });
}
export function componentBuildAction(id: string, action: "cancel" | "retry" | "bind-pipeline" | "fail", input?: { pipelineId: number } | { reason: string }): Promise<ComponentBuildRequest> {
  return request<ComponentBuildRequest>(`/api/component-build-requests/${encodeURIComponent(id)}/${action}`, { method: "POST", body: input ? JSON.stringify(input) : undefined });
}
export function listComponentVersions(search: string, offset: number): Promise<{ items: ComponentVersion[]; total: number }> {
  return request<{ items: ComponentVersion[]; total: number }>(`/api/component-versions?${new URLSearchParams({ search, offset: String(offset), limit: "50" })}`);
}
export function downloadComponentVersion(id: string, filename: string): Promise<void> {
  return downloadFile(`${API_URL}/api/component-versions/${encodeURIComponent(id)}/download`, filename);
}
export function listComponentStorageObjects(prefix = ""): Promise<ComponentStorageObject[]> {
  const query = prefix.trim() ? `?${new URLSearchParams({ prefix: prefix.trim() })}` : "";
  return request<ComponentStorageObject[]>(`/api/component-storage/objects${query}`);
}
export function downloadComponentStorageObject(key: string, filename: string): Promise<void> {
  return downloadFile(`${API_URL}/api/component-storage/download?${new URLSearchParams({ key })}`, filename);
}

export function getSecretBackendSettings(): Promise<SecretBackendSettings> {
  return request<SecretBackendSettings>("/api/settings/secret-backend");
}

export function testSecretBackendSettings(input: Partial<SecretBackendSettings>): Promise<JSONObject> {
  return request<JSONObject>("/api/settings/secret-backend/test", { method: "POST", body: JSON.stringify(input) });
}

export function updateSecretBackendSettings(input: Partial<SecretBackendSettings>): Promise<SecretBackendSettings> {
  return request<SecretBackendSettings>("/api/settings/secret-backend", {
    method: "PUT",
    body: JSON.stringify(input),
  });
}

export function getAuthSettings(): Promise<AuthSettings> {
  return request<AuthSettings>("/api/settings/auth");
}

export function discoverAuthSettings(issuer: string): Promise<JSONObject> {
  return request<JSONObject>("/api/settings/auth/discover", { method: "POST", body: JSON.stringify({ issuer }) });
}

export function testAuthSettings(input: Partial<AuthSettings>): Promise<JSONObject> {
  return request<JSONObject>("/api/settings/auth/test", { method: "POST", body: JSON.stringify(input) });
}

export function updateAuthSettings(input: Partial<AuthSettings>): Promise<AuthSettings> {
  return request<AuthSettings>("/api/settings/auth", { method: "PUT", body: JSON.stringify(input) });
}

export function getGitLabProviderSettings(): Promise<GitLabProviderSettings> {
  return request<GitLabProviderSettings>("/api/settings/gitlab-provider");
}

export function testGitLabProviderSettings(input: Partial<GitLabProviderSettings>): Promise<JSONObject> {
  return request<JSONObject>("/api/settings/gitlab-provider/test", { method: "POST", body: JSON.stringify(input) });
}

export function updateGitLabProviderSettings(input: Partial<GitLabProviderSettings>): Promise<GitLabProviderSettings> {
  return request<GitLabProviderSettings>("/api/settings/gitlab-provider", {
    method: "PUT",
    body: JSON.stringify(input),
  });
}

export function createSecretReference(input: Partial<SecretReference>): Promise<SecretReference> {
  return request<SecretReference>("/api/secret-references", { method: "POST", body: JSON.stringify(input) });
}

export function updateSecretReference(id: string, input: Partial<SecretReference>): Promise<SecretReference> {
  return request<SecretReference>(`/api/secret-references/${encodeURIComponent(id)}`, {
    method: "PUT",
    body: JSON.stringify(input),
  });
}

export function deleteSecretReference(id: string): Promise<JSONObject> {
  return request<JSONObject>(`/api/secret-references/${encodeURIComponent(id)}`, { method: "DELETE" });
}

export function verifySecretReference(id: string): Promise<JSONObject> {
  return request<JSONObject>(`/api/secret-references/${encodeURIComponent(id)}/verify`, { method: "POST" });
}

export interface CatalogListOptions {
  search?: string;
  page?: number;
  perPage?: number;
  ref?: string;
  sha?: string;
}

export function listSourceProviderProjects(
  providerId: string,
  options: CatalogListOptions = {},
): Promise<SourceCatalogPage<GitLabProject>> {
  const params = new URLSearchParams();
  if (options.search) params.set("search", options.search);
  params.set("page", String(options.page || 1));
  params.set("perPage", String(options.perPage || 50));
  return request<SourceCatalogPage<GitLabProject>>(
    `/api/source-providers/${encodeURIComponent(providerId)}/projects?${params}`,
  );
}

export function listSourceProviderPackages(
  providerId: string,
  project: string | number,
  options: CatalogListOptions = {},
): Promise<SourceCatalogPage<GitLabPackage>> {
  const params = new URLSearchParams({
    project: String(project),
    page: String(options.page || 1),
    perPage: String(options.perPage || 100),
  });
  if (options.search) params.set("search", options.search);
  return request<SourceCatalogPage<GitLabPackage>>(
    `/api/source-providers/${encodeURIComponent(providerId)}/packages?${params}`,
  );
}

export function listSourceProviderPackageFiles(
  providerId: string,
  project: string | number,
  packageId: string | number,
  options: CatalogListOptions = {},
): Promise<SourceCatalogPage<GitLabPackageFile>> {
  const params = new URLSearchParams({
    project: String(project),
    packageId: String(packageId),
    page: String(options.page || 1),
    perPage: String(options.perPage || 100),
  });
  return request<SourceCatalogPage<GitLabPackageFile>>(
    `/api/source-providers/${encodeURIComponent(providerId)}/package-files?${params}`,
  );
}

export function listSourceProviderPipelines(
  providerId: string,
  project: string | number,
  options: CatalogListOptions = {},
): Promise<SourceCatalogPage<GitLabPipeline>> {
  const params = new URLSearchParams({
    project: String(project),
    page: String(options.page || 1),
    perPage: String(options.perPage || 50),
  });
  if (options.ref) params.set("ref", options.ref);
  if (options.sha) params.set("sha", options.sha);
  return request<SourceCatalogPage<GitLabPipeline>>(
    `/api/source-providers/${encodeURIComponent(providerId)}/pipelines?${params}`,
  );
}

export function listSourceProviderJobs(
  providerId: string,
  project: string | number,
  pipelineId: string | number,
  options: CatalogListOptions = {},
): Promise<SourceCatalogPage<GitLabJob>> {
  const params = new URLSearchParams({
    project: String(project),
    pipelineId: String(pipelineId),
    page: String(options.page || 1),
    perPage: String(options.perPage || 100),
  });
  return request<SourceCatalogPage<GitLabJob>>(
    `/api/source-providers/${encodeURIComponent(providerId)}/jobs?${params}`,
  );
}

export function listSourceProviderJobArtifactFiles(
  providerId: string,
  project: string | number,
  jobId: string | number,
  options: CatalogListOptions = {},
): Promise<SourceCatalogPage<GitLabJobArtifactFile>> {
  const params = new URLSearchParams({
    project: String(project),
    jobId: String(jobId),
    page: String(options.page || 1),
    perPage: String(options.perPage || 100),
  });
  return request<SourceCatalogPage<GitLabJobArtifactFile>>(
    `/api/source-providers/${encodeURIComponent(providerId)}/job-artifact-files?${params}`,
  );
}

export function listSourceProviderRegistryRepositories(
  providerId: string,
  project: string | number,
  options: CatalogListOptions = {},
): Promise<SourceCatalogPage<GitLabRegistryRepository>> {
  const params = new URLSearchParams({
    project: String(project),
    page: String(options.page || 1),
    perPage: String(options.perPage || 100),
  });
  return request<SourceCatalogPage<GitLabRegistryRepository>>(
    `/api/source-providers/${encodeURIComponent(providerId)}/registry-repositories?${params}`,
  );
}

export function listSourceProviderRegistryTags(
  providerId: string,
  project: string | number,
  registryRepositoryId: string | number,
  options: CatalogListOptions = {},
): Promise<SourceCatalogPage<GitLabRegistryTag>> {
  const params = new URLSearchParams({
    project: String(project),
    registryRepositoryId: String(registryRepositoryId),
    page: String(options.page || 1),
    perPage: String(options.perPage || 100),
  });
  return request<SourceCatalogPage<GitLabRegistryTag>>(
    `/api/source-providers/${encodeURIComponent(providerId)}/registry-tags?${params}`,
  );
}

export function resolveComponentSource(source: ComponentSource, version = ""): Promise<ComponentResolutionResult> {
  return request<ComponentResolutionResult>("/api/component-sources/resolve", {
    method: "POST",
    body: JSON.stringify({ source, version }),
  });
}

export function listGitLabIntegrationEvents(options: { limit?: number } = {}): Promise<GitLabIntegrationEvent[]> {
  const params = new URLSearchParams();
  if (options.limit) params.set("limit", String(options.limit));
  const suffix = params.toString() ? `?${params.toString()}` : "";
  return request<GitLabIntegrationEvent[]>(`/api/integrations/gitlab/events${suffix}`);
}

export function triggerGitLabPipeline(
  providerId: string,
  input: { project: string; ref: string; variables?: Record<string, string> },
): Promise<GitLabPipeline> {
  return request<GitLabPipeline>(`/api/source-providers/${encodeURIComponent(providerId)}/pipeline-triggers`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function getGitLabProjectWebhookStatus(
  providerId: string,
  project: string | number,
): Promise<GitLabProjectWebhookStatus> {
  const params = new URLSearchParams({ project: String(project) });
  return request<GitLabProjectWebhookStatus>(
    `/api/source-providers/${encodeURIComponent(providerId)}/project-webhooks?${params}`,
  );
}

export function ensureGitLabProjectWebhook(
  providerId: string,
  project: string | number,
): Promise<GitLabProjectWebhookResult> {
  return request<GitLabProjectWebhookResult>(
    `/api/source-providers/${encodeURIComponent(providerId)}/project-webhooks`,
    {
      method: "PUT",
      body: JSON.stringify({ project: String(project) }),
    },
  );
}

export function deleteGitLabProjectWebhook(
  providerId: string,
  project: string | number,
  hookId: string | number,
): Promise<JSONObject> {
  const params = new URLSearchParams({ project: String(project) });
  return request<JSONObject>(
    `/api/source-providers/${encodeURIComponent(providerId)}/project-webhooks/${encodeURIComponent(String(hookId))}?${params}`,
    { method: "DELETE" },
  );
}

export function listBuilds(): Promise<BuildRecord[]> {
  return request<BuildRecord[]>("/api/builds");
}

export function getBuild(id: string): Promise<BuildRecord> {
  return request<BuildRecord>(`/api/builds/${encodeURIComponent(id)}`);
}

export function getProductManifest(productId: string): Promise<Product> {
  return request<Product>(`/api/products/${productId}/manifest`);
}

export function updateProductManifest(productId: string, manifest: Product | JSONObject): Promise<Product> {
  return request<Product>(`/api/products/${productId}/manifest`, {
    method: "PUT",
    body: JSON.stringify(manifest),
  });
}

export function dryRunProductManifest(productId: string, input: JSONObject): Promise<ManifestDryRunResult> {
  return request<ManifestDryRunResult>(`/api/products/${productId}/manifest/dry-run`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function listProductManifestRevisions(productId: string): Promise<ManifestRevision[]> {
  return request<ManifestRevision[]>(`/api/products/${productId}/manifest/revisions`);
}

export function restoreProductManifestRevision(productId: string, revisionId: string): Promise<Product> {
  return request<Product>(`/api/products/${productId}/manifest/revisions/${revisionId}/restore`, {
    method: "POST",
  });
}

export function listProductOverlays(productId: string, kind: string): Promise<OverlayRecord[]> {
  return request<OverlayRecord[]>(`/api/products/${productId}/overlays/${kind}`);
}

export function getProductOverlay(productId: string, kind: string, name: string): Promise<OverlayRecord> {
  return request<OverlayRecord>(`/api/products/${productId}/overlays/${kind}/${name}`);
}

export function updateProductOverlay(
  productId: string,
  kind: string,
  name: string,
  data: JSONObject,
): Promise<OverlayRecord> {
  return request<OverlayRecord>(`/api/products/${productId}/overlays/${kind}/${name}`, {
    method: "PUT",
    body: JSON.stringify(data),
  });
}

export function listProductConfigFiles(
  productId: string,
  params: {
    scope?: ConfigFileScope;
    scopeName?: string;
    resolve?: boolean;
    target?: string;
    profile?: string;
    customer?: string;
  } = {},
): Promise<ProductConfigFilesResponse> {
  const qs = new URLSearchParams();
  if (params.scope) qs.set("scope", params.scope);
  if (params.scopeName) qs.set("scopeName", params.scopeName);
  if (params.resolve) qs.set("resolve", "true");
  if (params.target) qs.set("target", params.target);
  if (params.profile) qs.set("profile", params.profile);
  if (params.customer) qs.set("customer", params.customer);
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return request<ProductConfigFilesResponse>(`/api/products/${encodeURIComponent(productId)}/config-files${suffix}`);
}

export function saveProductConfigFile(
  productId: string,
  payload: {
    scope: ConfigFileScope;
    scopeName?: string;
    path: string;
    content: string;
    renderTemplate?: boolean;
  },
): Promise<ProductConfigFile> {
  return request<ProductConfigFile>(`/api/products/${encodeURIComponent(productId)}/config-files`, {
    method: "PUT",
    body: JSON.stringify(payload),
  });
}

export function deleteProductConfigFile(
  productId: string,
  scope: ConfigFileScope,
  scopeName: string,
  filePath: string,
): Promise<{ deleted: boolean; path: string }> {
  const qs = new URLSearchParams({ scope, path: filePath });
  if (scopeName) qs.set("scopeName", scopeName);
  return request<{ deleted: boolean; path: string }>(
    `/api/products/${encodeURIComponent(productId)}/config-files?${qs.toString()}`,
    { method: "DELETE" },
  );
}

export function approveBuild(id: string): Promise<BuildRecord> {
  return request<BuildRecord>(`/api/builds/${id}/approve`, { method: "POST" });
}

export function rejectBuild(id: string): Promise<BuildRecord> {
  return request<BuildRecord>(`/api/builds/${id}/reject`, { method: "POST" });
}


export function retryBuild(id: string): Promise<BuildRecord> {
  return request<BuildRecord>(`/api/builds/${id}/retry`, { method: "POST" });
}

export function cancelBuild(id: string): Promise<BuildRecord> {
  return request<BuildRecord>(`/api/builds/${id}/cancel`, { method: "POST" });
}

export function listUploads(): Promise<UploadRecord[]> {
  return request<UploadRecord[]>("/api/uploads");
}

export function listRunners(): Promise<RunnerStatus[]> {
  return request<RunnerStatus[]>("/api/runners");
}

export interface NotificationListOptions {
  limit?: number;
  read?: string;
  type?: string;
  severity?: string;
  cursor?: string;
}

export interface NotificationPage {
  items: NotificationItem[];
  unreadCount: number | null;
  nextCursor: string;
}

export async function listNotificationPage(options: NotificationListOptions = {}, signal?: AbortSignal): Promise<NotificationPage> {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(options)) {
    if (value !== undefined && value !== "") params.set(key, String(value));
  }
  let unreadCount: number | null = null;
  let nextCursor = "";
  const items = await request<NotificationItem[]>(`/api/notifications?${params}`, { signal }, (response) => {
    const count = response.headers.get("X-Vela-Unread-Count");
    if (count !== null && /^\d+$/.test(count) && Number.isSafeInteger(Number(count))) unreadCount = Number(count);
    nextCursor = response.headers.get("X-Vela-Next-Cursor") || "";
  });
  return { items: items || [], unreadCount, nextCursor };
}

export function listNotifications(options: NotificationListOptions = {}): Promise<NotificationItem[]> {
  const params = new URLSearchParams();
  if (options.limit) params.set("limit", String(options.limit));
  if (options.read) params.set("read", options.read);
  if (options.type) params.set("type", options.type);
  if (options.severity) params.set("severity", options.severity);
  if (options.cursor) params.set("cursor", options.cursor);
  const suffix = params.toString() ? `?${params.toString()}` : "";
  return request<NotificationItem[]>(`/api/notifications${suffix}`);
}

export function markNotificationRead(id: string): Promise<NotificationItem> {
  return request<NotificationItem>(`/api/notifications/${encodeURIComponent(id)}/read`, { method: "POST" });
}

export function markAllNotificationsRead(): Promise<NotificationItem[]> {
  return request<NotificationItem[]>("/api/notifications/read-all", { method: "POST" });
}

export interface AuditListOptions {
  resourceType?: string;
  resourceId?: string;
  buildId?: string;
  productId?: string;
  uploadId?: string;
  action?: string;
  limit?: number | string;
}

const AUDIT_QUERY_KEYS: Array<keyof AuditListOptions> = [
  "resourceType",
  "resourceId",
  "buildId",
  "productId",
  "uploadId",
  "action",
  "limit",
];

export function listAuditEvents(options: AuditListOptions = {}): Promise<AuditEvent[]> {
  const params = new URLSearchParams();
  for (const key of AUDIT_QUERY_KEYS) {
    if (options[key]) {
      params.set(key, String(options[key]));
    }
  }
  const suffix = params.toString() ? `?${params.toString()}` : "";
  return request<AuditEvent[]>(`/api/audit-events${suffix}`);
}

export function exportAuditArchive(options: AuditListOptions = {}): Promise<JSONObject> {
  const params = new URLSearchParams();
  for (const key of AUDIT_QUERY_KEYS) {
    if (options[key]) {
      params.set(key, String(options[key]));
    }
  }
  const suffix = params.toString() ? `?${params.toString()}` : "";
  return request<JSONObject>(`/api/audit-events/archive${suffix}`);
}

export function getBuildLogs(id: string): Promise<BuildLogEntry[]> {
  return request<BuildLogEntry[]>(`/api/builds/${id}/logs`);
}

export function executeAutomationNode(buildId: string, nodeId: string): Promise<NotificationDelivery> {
  return request<NotificationDelivery>(
    `/api/builds/${buildId}/automation-runs/${encodeURIComponent(nodeId)}/execute`,
    {
      method: "POST",
    },
  );
}

export function getBuildAutomationRuns(id: string): Promise<BuildAutomationRuns> {
  return request<BuildAutomationRuns>(`/api/builds/${id}/automation-runs`);
}

export function getBuildExecutionGraph(id: string): Promise<ExecutionGraph> {
  return request<ExecutionGraph>(`/api/builds/${id}/execution-graph`);
}

export function getBuildLock(id: string): Promise<BuildLock> {
  return request<BuildLock>(`/api/builds/${id}/lock`);
}

export function getBuildReleaseCheck(id: string, channel?: "beta" | "rc" | "stable"): Promise<ReleaseCheckResult> {
  return request<ReleaseCheckResult>(`/api/builds/${id}/release-check${channel ? `?channel=${channel}` : ""}`);
}

export function getBuildReproducibilityReport(id: string): Promise<JSONObject> {
  return request<JSONObject>(`/api/builds/${id}/reproducibility-report`);
}

export function exportBuildReleaseEvidenceArchive(id: string): Promise<JSONObject> {
  return request<JSONObject>(`/api/builds/${id}/release-evidence/archive`);
}

export function buildDownloadUrl(id: string): string {
  return `${API_URL}/api/builds/${id}/download`;
}

export class LogAccessError extends Error {}

export async function followBuildLogs(
  id: string,
  signal: AbortSignal,
  onOpen: () => void,
  onLogs: (entries: BuildLogEntry[]) => void,
): Promise<void> {
  const path = `/api/builds/${encodeURIComponent(id)}/logs/stream?follow=true`;
  const url = `${API_URL}${path}`;
  const startedToken = getAuthState().token;
  const startedGeneration = getAuthGeneration();
  const response = await fetchWithNetworkError(url, {
    signal,
    headers: { ...authHeaders(url), Accept: "text/event-stream" },
  });
  if (response.status === 401) {
    if (getAuthState().token === startedToken && getAuthGeneration() === startedGeneration && !signal.aborted) {
      notifyAuthRequiredIfNeeded(
        new ApiError({ status: 401, code: "AUTH_REQUIRED", message: "登录已过期，请重新登录" }),
        path,
      );
    }
    throw new LogAccessError("登录已过期，请重新登录");
  }
  if (response.status === 403) {
    const payload = typeof response.json === "function"
      ? ((await response.json().catch(() => null)) as RawErrorPayload | null)
      : null;
    const apiError = toApiError(payload, 403, "当前账号没有查看日志的权限");
    if (
      apiError.code === "AUTH_PASSWORD_CHANGE_REQUIRED" &&
      getAuthState().token === startedToken &&
      getAuthGeneration() === startedGeneration &&
      !signal.aborted
    ) {
      notifyAuthRequiredIfNeeded(apiError, path);
    }
    throw new LogAccessError("当前账号没有查看日志的权限");
  }
  if (!response.ok || !response.body || !response.headers.get("content-type")?.startsWith("text/event-stream")) {
    throw new Error("无法打开实时日志，请稍后重试");
  }
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  let pending = "";
  onOpen();
  try {
    while (!signal.aborted) {
      const { done, value } = await reader.read();
      if (done) break;
      const events = (pending + value).split(/\r?\n\r?\n/);
      pending = events.pop() || "";
      const entries: BuildLogEntry[] = [];
      for (const event of events) {
        const lines = event.split(/\r?\n/);
        const type = lines.find(line => line.startsWith("event:"))?.slice(6).trim();
        if (type === "error") {
          if (entries.length) onLogs(entries);
          throw new Error("服务端无法继续读取该构建日志");
        }
        if (type !== "log") continue;
        const data = lines.filter(line => line.startsWith("data:")).map(line => line.slice(5)).join("\n");
        const entry: unknown = JSON.parse(data);
        if (!entry || typeof entry !== "object" || !("message" in entry) || typeof entry.message !== "string" ||
            !("sequence" in entry) || typeof entry.sequence !== "number" || !Number.isSafeInteger(entry.sequence)) {
          throw new Error("实时日志格式异常");
        }
        entries.push({
          message: entry.message, sequence: entry.sequence,
          time: "time" in entry && typeof entry.time === "string" ? entry.time : undefined,
          source: "source" in entry && typeof entry.source === "string" ? entry.source : undefined,
        });
      }
      if (entries.length) onLogs(entries);
    }
  } finally {
    await reader.cancel().catch(() => undefined);
  }
}

export interface UploadArtifactOptions {
  downloadPolicy?: string;
  retentionDays?: number | string;
  metadata?: Record<string, string | number | boolean | undefined>;
}

export async function uploadArtifact(file: File | Blob, options: UploadArtifactOptions = {}): Promise<UploadRecord> {
  const form = new FormData();
  form.append("file", file);
  if (options.downloadPolicy) {
    form.append("downloadPolicy", options.downloadPolicy);
  }
  if (options.retentionDays !== undefined && options.retentionDays !== "") {
    form.append("retentionDays", String(options.retentionDays));
  }
  for (const [key, value] of Object.entries(options.metadata || {})) {
    if (value !== undefined && value !== "") {
      form.append(`metadata.${key}`, String(value));
    }
  }
  const response = await fetchWithNetworkError(`${API_URL}/api/uploads`, {
    method: "POST",
    body: form,
    headers: authHeaders(`${API_URL}/api/uploads`),
  });
  const payload = (await response.json().catch(() => null)) as (UploadRecord & RawErrorPayload) | null;
  if (!response.ok) {
    const apiError = toApiError(payload, response.status, `Upload failed: ${response.status}`);
    notifyAuthRequiredIfNeeded(apiError, "/api/uploads");
    throw apiError;
  }
  return payload as UploadRecord;
}

export async function downloadFile(url: string, filename = "download"): Promise<void> {
  const response = await fetchWithNetworkError(url, {
    headers: authHeaders(url),
  });
  const payload = (await response.clone().json().catch(() => null)) as RawErrorPayload | null;
  if (!response.ok) {
    const apiError = toApiError(payload, response.status, `Download failed: ${response.status}`);
    notifyAuthRequiredIfNeeded(apiError, url);
    throw apiError;
  }
  const blob = await response.blob();
  const objectUrl = window.URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = objectUrl;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  window.URL.revokeObjectURL(objectUrl);
}

export function createBuild(input: JSONObject): Promise<BuildRecord> {
  return request<BuildRecord>("/api/builds", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function loginLocalUser(username: string, password: string): Promise<LocalLoginResponse> {
  return request<LocalLoginResponse>("/api/auth/login", {
    method: "POST",
    body: JSON.stringify({ username, password }),
  });
}

export function getCurrentAuthMe(): Promise<AuthMeResponse> {
  return request<AuthMeResponse>("/api/auth/me");
}

export function changeOwnPassword(currentPassword: string, newPassword: string): Promise<LocalLoginResponse> {
  return request<LocalLoginResponse>("/api/auth/change-password", {
    method: "POST",
    body: JSON.stringify({ currentPassword, newPassword }),
  });
}

export async function listLocalUsers(): Promise<LocalUser[]> {
  const payload = await request<{ items?: LocalUser[] }>("/api/users");
  return Array.isArray(payload?.items) ? payload.items : [];
}

export function createLocalUser(input: {
  username: string;
  displayName?: string;
  role: string;
  password: string;
  enabled?: boolean;
  mustChangePassword?: boolean;
}): Promise<LocalUser> {
  return request<LocalUser>("/api/users", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function updateLocalUser(
  id: string,
  input: {
    displayName?: string;
    role?: string;
    enabled?: boolean;
    mustChangePassword?: boolean;
  },
): Promise<LocalUser> {
  return request<LocalUser>(`/api/users/${encodeURIComponent(id)}`, {
    method: "PUT",
    body: JSON.stringify(input),
  });
}

export function resetLocalUserPassword(
  id: string,
  newPassword: string,
  mustChangePassword?: boolean,
): Promise<LocalUser> {
  return request<LocalUser>(`/api/users/${encodeURIComponent(id)}/reset-password`, {
    method: "POST",
    body: JSON.stringify({
      newPassword,
      ...(mustChangePassword === undefined ? {} : { mustChangePassword }),
    }),
  });
}

export function deleteLocalUser(id: string): Promise<{ status: string; id: string }> {
  return request<{ status: string; id: string }>(`/api/users/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
}
