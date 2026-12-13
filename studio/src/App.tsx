import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  Badge,
  Button,
  Drawer,
  Input,
  Layout,
  Menu,
  Modal,
  Space,
  Spin,
  Tooltip,
  Typography,
  message,
  notification,
  type BadgeProps,
  type MenuProps,
} from "antd";
import { MenuFoldOutlined, MenuUnfoldOutlined, UserOutlined } from "@ant-design/icons";
import {
  API_URL,
  AUTH_REQUIRED_EVENT,
  PASSWORD_CHANGE_REQUIRED_EVENT,
  buildDownloadUrl,
  changeOwnPassword,
  clearAuthState,
  completeOIDCRedirect,
  createBuild,
  downloadFile,
  dryRunProductManifest,
  executeAutomationNode,
  getAuthGeneration,
  getAuthState,
  getBuild,
  getBuildExecutionGraph,
  getCurrentAuthMe,
  getHealth,
  getProductManifest,
  getProductOverlay,
  getPublicAuthConfig,
  getServerCapabilities,
  listAuditEvents,
  listBuilds,
  listProductManifestRevisions,
  listProductOverlays,
  listProducts,
  listRunners,
  listUploads,
  loginLocalUser,
  logoutAuth,
  mergeRuntimeOIDCConfig,
  OIDC_CONFIG,
  setAuthState,
  updateProductManifest,
  updateProductOverlay,
  uploadArtifact,
} from "./lib/api";
import type { ErrorLike } from "./lib/i18n";
import type { ReleaseChannel } from "./lib/releaseApi";
import { resolveInboxTarget } from "./lib/inboxTarget";
import { formatProfileLabel, formatTargetLabel } from "./lib/statusLabels";
import { apiEnvironmentLabel, can, errorText, toErrorValue } from "./lib/appPermissions";
import {
  agentPrompts,
  navMenuKey,
  pageGroups,
  pages,
  readBrowserRoute,
  routePath,
  toBuildFilterKey,
  toDetailTabKey,
  toPageKey,
} from "./lib/appRoutes";
import type {
  AgentDraftSeed,
  AgentMessage,
  AuditFilterState,
  BrowserRouteState,
  BuildActionFn,
  BuildDetailData,
  BuildFilterKey,
  BuildFormState,
  DetailTabKey,
  ErrorValue,
  HealthState,
  InspectOptions,
  OverlayKind,
  PageKey,
  RouteSyncOptions,
  SelectProductOptions,
  UploadOptions,
} from "./lib/appTypes";
import type {
  AuditEvent,
  AuthState,
  AutomationNodeRun,
  BuildRecord,
  JSONObject,
  ManifestDryRunResult,
  ManifestRevision,
  NotificationItem,
  OIDCConfig,
  OverlayRecord,
  Product,
  ReleaseCheckResult,
  RunnerStatus,
  UploadRecord,
} from "./types/vela";
import { Page } from "./components/AppPageRouter";
import { AuthModal } from "./components/AuthModal";
import { emptyBuildDetail, ErrorBanner, loadBuildDetail } from "./components/BuildCommon";
import { BuildDrawer } from "./components/BuildDrawer";
import { InboxBell } from "./components/InboxBell";
import { StudioNotificationProvider } from "./components/InlineNotice";
import { asJson, parseObject } from "./components/JsonEditor";
import { LoginPage } from "./components/LoginPage";
import { isStreamingBuild } from "./components/OperationsViews";
import { validateManifest } from "./components/ProductsWorkbenchPage";
import { useDiscardDialog } from "./components/useDiscardDialog";
import { AgentCopilotPanel } from "./features/agent/AgentCopilot";

export { GuardedButton, type GuardedButtonProps } from "./components/BuildCommon";
export { apiEnvironmentLabel, permissionDeniedTip } from "./lib/appPermissions";

// JSDOM and older embedded webviews do not provide this browser API required by AntD.
if (typeof window !== "undefined" && !window.matchMedia) {
  window.matchMedia = (query: string) => ({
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
  });
}

const { Header, Sider, Content } = Layout;
const { Title, Text } = Typography;

export default function App() {
  const initialRoute = useRef<BrowserRouteState>(readBrowserRoute()).current;
  const [screens, setScreens] = useState(() => ({
    lg: typeof window === "undefined" || window.innerWidth >= 992,
    xs: typeof window !== "undefined" && window.innerWidth < 576,
  }));
  useEffect(() => {
    const resize = () => setScreens({ lg: window.innerWidth >= 992, xs: window.innerWidth < 576 });
    window.addEventListener("resize", resize);
    return () => window.removeEventListener("resize", resize);
  }, []);
  const [buildFilter, setBuildFilterState] = useState<BuildFilterKey>(initialRoute.buildFilter);
  const [notice, holder] = message.useMessage();
  const [notify, notifyHolder] = notification.useNotification();
  const [page, setPageState] = useState<PageKey>(initialRoute.page);
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem("packaging.sidebarCollapsed") !== "false");
  const [mobileNav, setMobileNav] = useState(false);
  const [products, setProducts] = useState<Product[]>([]);
  const [builds, setBuilds] = useState<BuildRecord[]>([]);
  const [uploads, setUploads] = useState<UploadRecord[]>([]);
  const [runners, setRunners] = useState<RunnerStatus[]>([]);
  const [audit, setAudit] = useState<AuditEvent[]>([]);
  const [auditFilter, setAuditFilterState] = useState<AuditFilterState>(initialRoute.auditFilter);
  const [auth, setAuth] = useState<AuthState>(() => ({ ...getAuthState(), role: getAuthState().role || "operator" }));
  const [authEnabled, setAuthEnabled] = useState(false);
  const [authChecked, setAuthChecked] = useState(false);
  const [oidcConfig, setOIDCConfig] = useState<OIDCConfig>(OIDC_CONFIG);
  const postLoginPathRef = useRef<string>(
    typeof window !== "undefined" && window.location.pathname !== "/login"
      ? `${routePath(initialRoute.page)}${window.location.search}${window.location.hash}`
      : "/overview",
  );
  const [authOpen, setAuthOpen] = useState(false);
  const [authSubmitting, setAuthSubmitting] = useState(false);
  const [authModalError, setAuthModalError] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<ErrorValue>("");
  const [health, setHealth] = useState<HealthState>({ state: "checking", checkedAt: "" });
  const [windowsSigningConfigured, setWindowsSigningConfigured] = useState(false);
  const [form, setForm] = useState<BuildFormState>({
    productId: initialRoute.productId,
    target: "linux",
    profile: "qa",
    customer: "",
    version: "latest",
    releaseChannel: "preview",
    installDir: "",
    webPort: "48000",
    serviceVersion: "latest",
    customerName: "",
    license: "community",
    passwordPolicy: "strong",
    modules: {},
    variablesText: "{}",
    componentOverridesText: "{}",
    componentVersionsText: "{}",
    configFileOverrides: {},
  });
  const [manifest, setManifest] = useState("{}");
  const [savedManifest, setSavedManifest] = useState("{}");
  const [revisions, setRevisions] = useState<ManifestRevision[]>([]);
  const [dryRun, setDryRun] = useState<ManifestDryRunResult | null>(null);
  useEffect(() => setDryRun(null), [manifest]);
  const [overlayKind, setOverlayKind] = useState<OverlayKind>("profiles");
  const [overlayName, setOverlayName] = useState("");
  const [overlayText, setOverlayText] = useState("{}");
  const [savedOverlay, setSavedOverlay] = useState<{ kind: OverlayKind; name: string; text: string }>({
    kind: "profiles",
    name: "",
    text: "{}",
  });
  const overlayDirty = overlayText !== savedOverlay.text || overlayName !== savedOverlay.name || overlayKind !== savedOverlay.kind;
  const resetOverlay = (draft = savedOverlay) => {
    setOverlayKind(draft.kind);
    setOverlayName(draft.name);
    setOverlayText(draft.text);
    setSavedOverlay(draft);
  };
  const [overlays, setOverlays] = useState<Record<OverlayKind, OverlayRecord[]>>({ profiles: [], customers: [] });
  const [detail, setDetail] = useState<BuildRecord | null>(null);
  const [detailData, setDetailData] = useState<BuildDetailData>(emptyBuildDetail);
  const updateStableCheck = useCallback((release: ReleaseCheckResult) => {
    setDetailData((current) => ({ ...current, release }));
  }, []);
  const [detailOpen, setDetailOpen] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<ErrorValue>("");
  const detailRequest = useRef(0);
  const [routeBuildId, setRouteBuildId] = useState(initialRoute.buildId);
  const [gateChannel, setGateChannel] = useState<ReleaseChannel>("stable");
  const [detailTab, setDetailTab] = useState<DetailTabKey>(initialRoute.detailTab);
  const [routeProductId, setRouteProductId] = useState(initialRoute.productId);
  const [resourceRoute, setResourceRoute] = useState(() => new URLSearchParams(typeof window === "undefined" ? "" : window.location.search));
  const [inboxNavigation, setInboxNavigation] = useState(0);
  const [logBuildId, setLogBuildId] = useState(initialRoute.logBuildId);
  const [busy, setBusy] = useState("");
  const [search, setSearch] = useState(initialRoute.search);
  const [agentOpen, setAgentOpen] = useState(false);
  const [agentMessages, setAgentMessages] = useState<AgentMessage[]>([]);
  const [agentDraftSeed, setAgentDraftSeed] = useState<AgentDraftSeed | null>(null);
  const product = products.find((p) => p.id === form.productId);
  const permitted = (permission: string) => can(auth, permission);

  const { confirmDiscard, discardHolder } = useDiscardDialog();
  const [notesDirty, setNotesDirty] = useState(false);
  const dirtySubject =
    page === "releases" && notesDirty
      ? "发布说明"
      : page === "products" && manifest !== savedManifest
        ? "产品配置"
        : page === "overlays" && overlayDirty
          ? "覆盖配置"
          : "";
  const discardDraft = () => {
    if (page === "products") setManifest(savedManifest);
    if (page === "overlays") resetOverlay();
    if (page === "releases") setNotesDirty(false);
  };
  const routeGuard = useRef({ dirtySubject, confirmDiscard, discardDraft });
  routeGuard.current = { dirtySubject, confirmDiscard, discardDraft };
  const routeIndex = useRef<number>(window.history.state?.velaIndex ?? 0);
  useEffect(() => {
    if (!dirtySubject) return;
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = true;
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirtySubject]);

  const updateBrowserRoute = (
    nextPage: PageKey = page,
    updates: Record<string, string | number | null | undefined> = {},
    replace = false,
  ) => {
    if (typeof window === "undefined") return;
    const url = new URL(window.location.href);
    url.pathname = routePath(nextPage);
    Object.entries(updates).forEach(([key, value]) => {
      const empty =
        value === undefined ||
        value === null ||
        value === "" ||
        (key === "filter" && value === "all") ||
        (key === "tab" && value === "logs");
      if (empty) url.searchParams.delete(key);
      else url.searchParams.set(key, String(value));
    });
    const nextUrl = `${url.pathname}${url.search}${url.hash}`;
    const currentUrl = `${window.location.pathname}${window.location.search}${window.location.hash}`;
    if (nextUrl === currentUrl) return;
    if (!replace) routeIndex.current += 1;
    window.history[replace ? "replaceState" : "pushState"]({ velaIndex: routeIndex.current }, "", nextUrl);
  };

  const changeBuildFilter = (next: string, options: RouteSyncOptions = {}) => {
    const value = toBuildFilterKey(next);
    setBuildFilterState(value);
    if (options.sync !== false) updateBrowserRoute(page, { filter: value }, Boolean(options.replace));
  };

  const changeSearch = (value: string) => {
    setSearch(value);
    updateBrowserRoute(page, { q: value }, true);
  };

  const changeAuditFilter = (updater: AuditFilterState | ((current: AuditFilterState) => AuditFilterState)) => {
    const next = typeof updater === "function" ? updater(auditFilter) : updater;
    setAuditFilterState(next);
    updateBrowserRoute(
      page,
      {
        action: next.action,
        resourceType: next.resourceType,
        resourceId: next.resourceId,
        buildId: next.buildId,
        productId: next.productId,
        uploadId: next.uploadId,
      },
      true,
    );
  };

  const changePage = async (next: string, routeUpdates: Record<string, string | number | null | undefined> = {}) => {
    const value = toPageKey(next);
    if (dirtySubject) {
      if (!(await confirmDiscard(dirtySubject))) return false;
      discardDraft();
      if (page === "releases" && value === page) setInboxNavigation((n) => n + 1);
    }
    if (routeUpdates.q === null) setSearch("");
    setPageState(value);
    setMobileNav(false);
    const productScoped = ["create", "products", "overlays"].includes(value);
    updateBrowserRoute(value, {
      build: null,
      tab: null,
      filter: value === "builds" ? buildFilter : null,
      product: productScoped ? form.productId || routeProductId || null : null,
      logBuild: value === "logs" ? logBuildId || null : null,
      release: null,
      managedProject: null,
      asset: null,
      target: null,
      version: null,
      fromRelease: null,
      action: value === "audit" ? auditFilter.action : null,
      resourceType: value === "audit" ? auditFilter.resourceType : null,
      resourceId: value === "audit" ? auditFilter.resourceId : null,
      buildId: value === "audit" ? auditFilter.buildId : null,
      productId: value === "audit" ? auditFilter.productId : null,
      uploadId: value === "audit" ? auditFilter.uploadId : null,
      ...routeUpdates,
    });
    // pushState does not emit popstate. Navigation must update React even for
    // the same page/URL; unrelated query edits must not reset the project tab.
    setResourceRoute(new URLSearchParams(window.location.search));
    return true;
  };

  const changeLogBuild = (id: string, options: RouteSyncOptions = {}) => {
    setLogBuildId(id || "");
    if (options.sync !== false) updateBrowserRoute("logs", { logBuild: id || null }, Boolean(options.replace));
  };

  const changeDetailTab = (tab: string) => {
    const value = toDetailTabKey(tab);
    setDetailTab(value);
    updateBrowserRoute(page, { tab: value });
  };

  const refresh = async (manual = false) => {
    setLoading(!manual);
    setError("");
    try {
      const [p, b, u, r, caps] = await Promise.all([
        listProducts(),
        listBuilds(),
        listUploads(),
        listRunners(),
        getServerCapabilities().catch(() => ({ windowsSigningConfigured: false })),
      ]);
      setProducts(p);
      setBuilds(b);
      setUploads(u);
      setRunners(r);
      setWindowsSigningConfigured(Boolean(caps?.windowsSigningConfigured));
      const selectedProduct = p.find((item) => item.id === routeProductId) || p.find((item) => item.id === form.productId) || p[0];
      if (selectedProduct && selectedProduct.id !== product?.id) {
        const target = resourceRoute.get("target");
        const version = resourceRoute.get("version");
        const preset =
          page === "create" && target && version && selectedProduct.targets?.includes(target) ? { target, version } : undefined;
        await selectProduct(selectedProduct, true, { syncRoute: false, confirmDirty: false, preset });
      }
      if (manual) notice.success("数据已刷新");
    } catch (e) {
      setError(toErrorValue(e));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    let active = true;
    const check = async () => {
      try {
        const value = await getHealth();
        if (active) setHealth({ state: "reachable", data: value, checkedAt: new Date().toISOString() });
      } catch (healthError) {
        if (active) setHealth({ state: "unreachable", error: healthError, checkedAt: new Date().toISOString() });
      }
    };
    void check();
    const timer = window.setInterval(() => void check(), 30000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, []);

  useEffect(() => {
    let active = true;
    const initialize = async () => {
      let effective = OIDC_CONFIG;
      let requiresLogin = false;
      try {
        const dynamic = await getPublicAuthConfig();
        effective = mergeRuntimeOIDCConfig(dynamic, OIDC_CONFIG);
        requiresLogin = Boolean(dynamic?.enabled);
        if (!active) return;
        setAuthEnabled(requiresLogin);
        setOIDCConfig(effective);
      } catch {
        /* build-time configuration remains the disaster-recovery fallback */
      }
      if (!active) return;
      const result = await completeOIDCRedirect(effective);
      if (!active) return;
      if (result) {
        if (!result.ok) throw new Error(result.error || "OIDC 登录失败");
        setAuth({ ...getAuthState(), role: result.role || "viewer" });
        notice.success("OIDC 登录成功");
      }
      const storedAuth = getAuthState();
      if (storedAuth.token && (storedAuth.authType === "local" || storedAuth.source === "local")) {
        try {
          const me = await getCurrentAuthMe();
          if (!active) return;
          const mustChangePassword = Boolean(me.mustChangePassword);
          const synced: AuthState = {
            ...storedAuth,
            role: me.role || storedAuth.role || "operator",
            username: me.username || storedAuth.username,
            displayName: me.displayName || storedAuth.displayName,
            authType: me.authType || storedAuth.authType || "local",
            mustChangePassword,
          };
          setAuthState(synced);
          setAuth(synced);
          if (mustChangePassword) {
            setAuthChecked(true);
            setAuthModalError("");
            setAuthOpen(true);
            if (window.location.pathname === "/login") {
              window.history.replaceState({ velaIndex: routeIndex.current }, "", postLoginPathRef.current || "/overview");
            }
            setLoading(false);
            return;
          }
        } catch {
          if (!active) return;
          if (!getAuthState().token) {
            setAuthChecked(true);
            setLoading(false);
            return;
          }
          if (storedAuth.mustChangePassword) {
            setAuthChecked(true);
            setAuthModalError("");
            setAuthOpen(true);
            setLoading(false);
            return;
          }
        }
      }
      setAuthChecked(true);
      if (requiresLogin && !getAuthState().token) {
        if (window.location.pathname !== "/login") {
          postLoginPathRef.current = `${routePath(readBrowserRoute().page)}${window.location.search}${window.location.hash}`;
          window.history.replaceState({ velaIndex: routeIndex.current }, "", "/login");
        }
        setLoading(false);
        return;
      }
      if (window.location.pathname === "/login") {
        window.history.replaceState({ velaIndex: routeIndex.current }, "", postLoginPathRef.current || "/overview");
      }
      await refresh();
    };
    void initialize().catch((e) => {
      if (!active) return;
      setAuthChecked(true);
      setError(toErrorValue(e));
      setLoading(false);
    });
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    const onAuthRequired = (event: Event) => {
      const detail = (event as CustomEvent<{ expired?: boolean }>).detail;
      setAuthEnabled(true);
      setAuthChecked(true);
      setAuth({ token: "", role: "operator", source: "", username: "", displayName: "", authType: "", mustChangePassword: false });
      setError("");
      setAuthModalError("");
      setAuthOpen(false);
      setLoading(false);
      setProducts([]);
      setBuilds([]);
      setUploads([]);
      setRunners([]);
      setAudit([]);
      if (window.location.pathname !== "/login") {
        postLoginPathRef.current = `${routePath(readBrowserRoute().page)}${window.location.search}${window.location.hash}`;
        window.history.replaceState({ velaIndex: routeIndex.current }, "", "/login");
      }
      if (detail?.expired) {
        notify.warning({
          key: "vela-auth-expired",
          message: "登录状态已失效",
          description: "请重新登录以继续操作",
          placement: "topRight",
          duration: 5,
        });
      }
    };
    window.addEventListener(AUTH_REQUIRED_EVENT, onAuthRequired);
    return () => window.removeEventListener(AUTH_REQUIRED_EVENT, onAuthRequired);
  }, [notify]);

  useEffect(() => {
    const onPasswordChangeRequired = () => {
      setAuth((current) => {
        if (!current.token) return current;
        const next: AuthState = { ...current, mustChangePassword: true };
        setAuthState(next);
        return next;
      });
      setError("");
      setAuthModalError("");
      setAuthOpen(true);
      setLoading(false);
    };
    window.addEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, onPasswordChangeRequired);
    return () => window.removeEventListener(PASSWORD_CHANGE_REQUIRED_EVENT, onPasswordChangeRequired);
  }, []);

  const detailAuth = useRef(auth);
  useEffect(() => {
    if (detailAuth.current === auth) return;
    detailAuth.current = auth;
    detailRequest.current += 1;
    setDetailOpen(false);
    setDetail(null);
    setDetailData(emptyBuildDetail());
    setDetailError("");
    setDetailLoading(false);
  }, [auth]);

  useEffect(() => {
    let restoring = false;
    const applyRoute = async () => {
      if (restoring) {
        restoring = false;
        return;
      }
      const nextIndex = window.history.state?.velaIndex ?? 0;
      const guard = routeGuard.current;
      if (guard.dirtySubject) {
        if (!(await guard.confirmDiscard(guard.dirtySubject))) {
          const delta = routeIndex.current - nextIndex;
          if (delta) {
            restoring = true;
            window.history.go(delta);
          }
          return;
        }
        guard.discardDraft();
        setInboxNavigation((n) => n + 1);
      }
      routeIndex.current = nextIndex;
      const route = readBrowserRoute();
      setResourceRoute(new URLSearchParams(window.location.search));
      setPageState(route.page);
      setSearch(route.search);
      setBuildFilterState(route.buildFilter);
      setAuditFilterState(route.auditFilter);
      setRouteBuildId(route.buildId);
      setDetailTab(route.detailTab);
      setRouteProductId(route.productId);
      setLogBuildId(route.logBuildId);
      if (!route.buildId) {
        detailRequest.current += 1;
        setDetailOpen(false);
        setDetailLoading(false);
      }
    };
    const canonicalPath = routePath(initialRoute.page);
    if (window.location.pathname !== "/login" && window.location.pathname !== canonicalPath) {
      window.history.replaceState({ velaIndex: routeIndex.current }, "", `${canonicalPath}${window.location.search}${window.location.hash}`);
    }
    window.addEventListener("popstate", applyRoute);
    return () => window.removeEventListener("popstate", applyRoute);
  }, []);

  useEffect(() => {
    if (!routeBuildId) return;
    const build = builds.find((item) => item.id === routeBuildId);
    if (build && detail?.id !== routeBuildId) void inspect(build, { syncRoute: false });
  }, [builds, routeBuildId]);

  useEffect(() => {
    if (!products.length || !routeProductId || form.productId === routeProductId) return;
    const next = products.find((item) => item.id === routeProductId);
    if (next) void selectProduct(next, true, { syncRoute: false, confirmDirty: false });
  }, [products, routeProductId]);

  useEffect(() => {
    if (page === "audit") void loadAudit();
  }, [page]);

  useEffect(() => {
    const key = (e: globalThis.KeyboardEvent) => {
      if (e.ctrlKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        document.getElementById("global-build-search")?.focus();
      }
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, []);

  async function selectProduct(next: Product | undefined, load = true, options: SelectProductOptions = {}) {
    if (!next) return;
    if (load && options.confirmDirty !== false && manifest !== savedManifest && !(await confirmDiscard("产品配置"))) {
      return;
    }
    const preset = options.preset;
    const target = preset?.target || next.targets?.[0] || "linux";
    const config = next.targetConfig?.[target] || {};
    setRouteProductId(next.id);
    if (options.syncRoute !== false) updateBrowserRoute(page, { product: next.id });
    setForm((old) => ({
      ...old,
      productId: next.id,
      target,
      profile: next.profiles?.[0] || "qa",
      version: preset?.version || next.versions?.[0] || "latest",
      windowsSigning: preset?.signing,
      installDir: config.installDir || "",
      webPort: String(next.config?.ports?.web || 48000),
      serviceVersion: preset?.version || next.versions?.[0] || "latest",
      customerName: next.config?.customer?.name || "",
      license: next.config?.customer?.license || "community",
      passwordPolicy: next.config?.database?.passwordPolicy || "strong",
      modules: next.config?.modules || {},
      componentOverridesText: "{}",
      componentVersionsText: "{}",
      configFileOverrides: {},
    }));
    if (!load) return;
    try {
      const [m, h, profiles, customers] = await Promise.all([
        getProductManifest(next.id),
        listProductManifestRevisions(next.id),
        listProductOverlays(next.id, "profiles"),
        listProductOverlays(next.id, "customers"),
      ]);
      const text = asJson(m);
      setManifest(text);
      setSavedManifest(text);
      setRevisions(h);
      setOverlays({ profiles, customers });
      if (!overlayName && profiles[0]) {
        const firstOverlay = await getProductOverlay(next.id, "profiles", profiles[0].name);
        const overlayValue = asJson(firstOverlay.data);
        resetOverlay({ kind: "profiles", name: profiles[0].name, text: overlayValue });
      }
    } catch (e) {
      setError(toErrorValue(e));
    }
  }

  async function downloadBuild(build: BuildRecord) {
    const permission = build.downloadPolicy === "restricted" ? "download.restricted" : "download.platform";
    if (!permitted(permission)) return;
    try {
      const url = build.downloadUrl || buildDownloadUrl(build.id);
      const filename = String(build.artifactUri || build.downloadUrl || `${build.id}.zip`).split(/[/?#]/).pop() || `${build.id}.zip`;
      await downloadFile(url, filename);
      notice.success("下载已开始");
    } catch (e) {
      setError(toErrorValue(e));
    }
  }

  function payload(): JSONObject {
    const port = Number(form.webPort);
    if (!form.productId) throw new Error("请选择产品");
    if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error("Web 端口必须在 1 到 65535 之间");
    const basePayload: JSONObject = {
      productId: form.productId,
      kind: "candidate",
      target: form.target,
      profile: form.profile,
      customer: form.customer,
      version: form.version,
      releaseChannel: form.releaseChannel,
      ...(form.target === "windows" ? { windowsSigning: form.windowsSigning ?? windowsSigningConfigured } : {}),
      variables: parseObject(form.variablesText, "构建变量"),
      componentOverrides: parseObject(form.componentOverridesText, "组件覆盖"),
      componentVersions: parseObject(form.componentVersionsText, "组件版本"),
      ...(Object.keys(form.configFileOverrides || {}).length > 0 ? { configFileOverrides: form.configFileOverrides } : {}),
      configOverrides: {
        installDir: form.installDir,
        serviceVersion: form.serviceVersion,
        ports: { web: port },
        customer: { name: form.customerName, license: form.license },
        database: { passwordPolicy: form.passwordPolicy },
        modules: form.modules,
      },
    };
    return basePayload;
  }

  async function create() {
    if (!permitted("build.create")) return;
    setBusy("create");
    try {
      const created = await createBuild(payload());
      await refresh();
      changePage("builds", { build: created.id });
      await inspect(created, { syncRoute: false, resetTab: true });
      notice.success(created.status === "pending_approval" ? "构建请求已创建，等待审批" : "构建请求已创建，已进入调度队列");
    } catch (e) {
      setError(toErrorValue(e));
    } finally {
      setBusy("");
    }
  }

  async function inspect(build: BuildRecord, options: InspectOptions = {}) {
    if (!build?.id) return;
    const requestId = ++detailRequest.current;
    const generation = getAuthGeneration();
    const current = () => requestId === detailRequest.current && generation === getAuthGeneration();
    setRouteBuildId(build.id);
    if (options.syncRoute !== false) updateBrowserRoute(page, { build: build.id, tab: null });
    if (options.resetTab !== false) setGateChannel(options.channel ?? "stable");
    if (options.resetTab ?? options.syncRoute !== false) setDetailTab(options.channel ? "release" : "logs");
    setDetail(build);
    setDetailData(emptyBuildDetail());
    setDetailError("");
    setDetailLoading(true);
    setDetailOpen(true);
    try {
      const data = await loadBuildDetail(build.id);
      if (current()) setDetailData(data);
    } catch (e) {
      if (current()) setDetailError(toErrorValue(e));
    } finally {
      if (current()) setDetailLoading(false);
    }
  }

  function closeDetail(options: { syncRoute?: boolean } = {}) {
    detailRequest.current += 1;
    setRouteBuildId("");
    setDetailOpen(false);
    setDetailLoading(false);
    if (options.syncRoute !== false) updateBrowserRoute(page, { build: null, tab: null });
  }

  async function executeAutomation(build: BuildRecord, node: AutomationNodeRun) {
    if (!permitted("build.approve") || busy) return;
    setBusy(`automation-${build.id}-${node.nodeId}`);
    try {
      const delivery = await executeAutomationNode(build.id, node.nodeId);
      await refresh();
      if (detail?.id === build.id) await inspect(build, { syncRoute: false, resetTab: false });
      notice.success(`通知节点已进入投递队列：${delivery.id}`);
    } catch (cause) {
      setError(toErrorValue(cause));
    } finally {
      setBusy("");
    }
  }

  async function runAction(
    build: BuildRecord,
    label: string,
    fn: BuildActionFn,
    permission: string,
    dangerous = false,
  ) {
    if (!permitted(permission) || busy) return;
    const execute = async () => {
      const activeDetailRequest = detail?.id === build.id ? detailRequest.current : null;
      setBusy(`${label}-${build.id}`);
      try {
        const current = await fn(build.id);
        await refresh();
        if (activeDetailRequest !== null && activeDetailRequest === detailRequest.current) {
          await inspect(current || build, { syncRoute: false, resetTab: false });
        }
        notice.success(`已${label}`);
      } catch (e) {
        setError(toErrorValue(e));
      } finally {
        setBusy("");
      }
    };
    if (dangerous) {
      const consequences: Record<string, string> = {
        拒绝: "构建不会进入 Runner 队列；构建快照与审计记录会保留。",
        取消: "当前排队或执行会停止；之后可基于同一构建快照重试。",
      };
      Modal.confirm({
        title: `确认${label} ${build.id}`,
        content: consequences[label] || `此操作将影响构建 ${build.id}。`,
        okText: label,
        cancelText: "返回检查",
        okType: "danger",
        onOk: execute,
      });
      return;
    }
    await execute();
  }

  async function saveManifest() {
    if (!permitted("manifest.write")) return;
    setBusy("manifest");
    try {
      const parsed = validateManifest(parseObject(manifest, "Manifest"));
      await updateProductManifest(form.productId, parsed);
      const text = asJson(parsed);
      setManifest(text);
      setSavedManifest(text);
      setProducts((items) => items.map((item) => (item.id === form.productId ? { ...item, ...parsed } : item)));
      setRevisions(await listProductManifestRevisions(form.productId));
      notice.success("产品配置已保存");
      return true;
    } catch (e) {
      setError(toErrorValue(e));
    } finally {
      setBusy("");
    }
  }

  async function manifestDryRun() {
    setBusy("dryrun");
    try {
      const output = await dryRunProductManifest(form.productId, {
        manifest: validateManifest(parseObject(manifest, "Manifest")),
        ...payload(),
      });
      setDryRun(output);
    } catch (e) {
      setError(toErrorValue(e));
    } finally {
      setBusy("");
    }
  }

  async function loadOverlay(kind: OverlayKind, name: string) {
    if (!name) return false;
    if (overlayDirty && !(await confirmDiscard("覆盖配置"))) return false;
    try {
      const value = await getProductOverlay(form.productId, kind, name);
      const text = asJson(value.data);
      resetOverlay({ kind, name, text });
      return true;
    } catch (e) {
      setError(toErrorValue(e));
      return false;
    }
  }

  async function saveOverlay() {
    if (!permitted("overlay.write")) return false;
    if (!/^[A-Za-z0-9._-]+$/.test(overlayName)) {
      setError("覆盖名称只能包含字母、数字、点、下划线或连字符");
      return false;
    }
    const same = (overlays[overlayKind]?.filter((x) => x.name === overlayName).length || 0) > 1;
    if (same) {
      setError("覆盖名称重复");
      return false;
    }
    try {
      const data = parseObject(overlayText, "覆盖配置");
      await updateProductOverlay(form.productId, overlayKind, overlayName, data);
      const text = asJson(data);
      resetOverlay({ kind: overlayKind, name: overlayName, text });
      const records = await listProductOverlays(form.productId, overlayKind);
      setOverlays((old) => ({ ...old, [overlayKind]: records }));
      notice.success("覆盖配置已保存");
      return true;
    } catch (e) {
      setError(toErrorValue(e));
      return false;
    }
  }

  async function upload(file: File, componentId = "", options: UploadOptions = {}): Promise<boolean> {
    if (!file || !permitted("upload.write")) return false;
    try {
      const result = await uploadArtifact(file, {
        downloadPolicy: options.downloadPolicy || "platform",
        retentionDays: Number(options.retentionDays ?? 30),
        metadata: {
          ...(componentId ? { productId: form.productId } : {}),
          purpose: options.purpose || (componentId ? "component-override" : "manual-upload"),
        },
      });
      if (componentId) {
        const current = parseObject(form.componentOverridesText, "组件覆盖");
        current[componentId] = { kind: "manual-upload", uploadId: result.id, uri: result.uri };
        setForm((x) => ({ ...x, componentOverridesText: asJson(current) }));
      }
      setUploads((current) => [
        { ...result, fileName: result.fileName || file.name },
        ...current.filter((item) => item.id !== result.id),
      ]);
      notice.success("文件已上传");
      return true;
    } catch (e) {
      setError(toErrorValue(e));
    }
    return false;
  }

  async function loadAudit() {
    if (!permitted("audit.read")) return;
    try {
      setAudit(await listAuditEvents({ ...auditFilter, limit: 100 }));
    } catch (e) {
      setError(toErrorValue(e));
    }
  }

  async function openInboxTarget(item: NotificationItem, isCurrent: () => boolean) {
    const target = await resolveInboxTarget(item, auth.token ? auth.role : "admin");
    if (!isCurrent()) return;
    if (!(await changePage(target.page, target.params)) || !isCurrent()) return;
    // A notification click is a new navigation even if its URL is unchanged.
    setInboxNavigation((value) => value + 1);
    if (target.fallback) notice.info("资源已不可用或无权访问，已返回可访问页面");
    if (target.build) await inspect(target.build, { syncRoute: false, resetTab: true });
  }

  const shownBuilds = useMemo(
    () =>
      builds.filter((b) => {
        const matchesSearch =
          !search ||
          [b.id, b.productId, b.status, b.version, b.target, b.profile, b.customer, b.runnerId]
            .join(" ")
            .toLowerCase()
            .includes(search.toLowerCase());
        const ready = Boolean(b.releaseCheckSummary?.releaseReady || b.releaseReady);
        const matchesFilter =
          buildFilter === "all" ||
          (buildFilter === "attention" && ["pending_approval", "failed", "canceled"].includes(b.status)) ||
          (buildFilter === "active" && ["queued", "running"].includes(b.status)) ||
          (buildFilter === "preview" && b.status === "succeeded" && b.qaQualification?.status !== "release_eligible") ||
          (buildFilter === "validated" && b.qaQualification?.status === "release_eligible") ||
          (buildFilter === "releaseReady" && ready) ||
          (buildFilter === "blocked" && b.status === "succeeded" && !ready);
        return matchesSearch && matchesFilter;
      }),
    [builds, search, buildFilter],
  );

  const pageItem = (key: PageKey) => {
    const found = pages.find((item) => item[0] === key);
    const label = found ? found[1] : key;
    const icon = found ? found[2] : null;
    return { key, label, icon, "aria-label": `导航：${label}` };
  };

  const menuItems: MenuProps["items"] = pageGroups.map(([label, keys]) => ({
    type: "group",
    label,
    children: keys.map(pageItem),
  }));

  const menu = (
    <Menu
      className="vela-nav"
      id="admin-sidebar"
      mode="inline"
      selectedKeys={[navMenuKey(page)]}
      items={menuItems}
      onClick={({ key }) => changePage(key)}
    />
  );

  const submitLocalLogin = async (values: { username?: string; password?: string }) => {
    const username = String(values.username || "").trim();
    const password = String(values.password || "");
    if (!username || !password) {
      setAuthModalError("请输入用户名和密码");
      return;
    }
    setAuthSubmitting(true);
    setAuthModalError("");
    try {
      const result = await loginLocalUser(username, password);
      const mustChangePassword = Boolean(result.user.mustChangePassword);
      const next: AuthState = {
        token: result.token,
        role: result.user.role,
        source: "local",
        username: result.user.username,
        displayName: result.user.displayName,
        authType: "local",
        mustChangePassword,
      };
      setAuthState(next);
      setAuth(next);
      setError("");
      setAuthModalError("");
      if (window.location.pathname === "/login") {
        window.history.replaceState({ velaIndex: routeIndex.current }, "", postLoginPathRef.current || routePath(page));
      }
      if (mustChangePassword) {
        setAuthOpen(true);
        setLoading(false);
        return;
      }
      setAuthOpen(false);
      notice.success(`已登录：${result.user.displayName || result.user.username}`);
      void refresh();
    } catch (cause) {
      setAuthModalError(errorText(toErrorValue(cause) as ErrorLike));
    } finally {
      setAuthSubmitting(false);
    }
  };

  const submitChangePassword = async (values: { currentPassword?: string; newPassword?: string; confirmPassword?: string }) => {
    const currentPassword = String(values.currentPassword || "");
    const newPassword = String(values.newPassword || "");
    const confirmPassword = String(values.confirmPassword || "");
    if (newPassword !== confirmPassword) {
      setAuthModalError("两次输入的新密码不一致");
      return;
    }
    setAuthSubmitting(true);
    setAuthModalError("");
    try {
      const result = await changeOwnPassword(currentPassword, newPassword);
      const mustChangePassword = Boolean(result.user.mustChangePassword);
      const next: AuthState = {
        token: result.token,
        role: result.user.role,
        source: "local",
        username: result.user.username,
        displayName: result.user.displayName,
        authType: "local",
        mustChangePassword,
      };
      setAuthState(next);
      setAuth(next);
      setError("");
      setAuthModalError("");
      setAuthOpen(mustChangePassword);
      notice.success("密码已更新，旧会话已自动吊销");
      if (!mustChangePassword) {
        void refresh();
      }
    } catch (cause) {
      setAuthModalError(errorText(toErrorValue(cause) as ErrorLike));
    } finally {
      setAuthSubmitting(false);
    }
  };

  const saveAuth = (values: { token?: string; role: string }) => {
    const token = String(values.token || "").trim();
    if (!token) {
      setAuthModalError("请输入访问令牌");
      return;
    }
    setAuthState({ token, role: values.role, source: "manual" });
    setAuth({ token, role: values.role, source: "manual" });
    setError("");
    setAuthModalError("");
    setAuthOpen(false);
    if (window.location.pathname === "/login") {
      window.history.replaceState({ velaIndex: routeIndex.current }, "", postLoginPathRef.current || routePath(page));
    }
    notice.success("访问令牌已保存");
    void refresh();
  };

  const clearAuth = async () => {
    if (dirtySubject) {
      if (!(await confirmDiscard(dirtySubject))) return;
      discardDraft();
    }
    try {
      await logoutAuth(auth.token);
    } catch {
      /* local credentials must still be cleared */
    }
    clearAuthState();
    setAuth({ token: "", role: "operator", source: "", username: "", displayName: "", authType: "", mustChangePassword: false });
    setError("");
    setAuthModalError("");
    setAuthOpen(false);
    if (authEnabled) {
      postLoginPathRef.current = `${routePath(page)}${window.location.search}${window.location.hash}`;
      window.history.replaceState({ velaIndex: routeIndex.current }, "", "/login");
      setProducts([]);
      setBuilds([]);
      setUploads([]);
      setRunners([]);
      setAudit([]);
    }
    notice.success("已退出登录");
  };

  const openAgent = (prompt = "") => {
    if (prompt) setAgentDraftSeed({ id: Date.now(), text: prompt });
    setAgentOpen(true);
  };

  const agentContext = {
    label: detail ? `构建 ${detail.id}` : `${pages.find((item) => item[0] === page)?.[1] || ""}工作区`,
    details: [
      `${builds.filter((build) => ["pending_approval", "failed", "canceled"].includes(build.status)).length} 项需要处理`,
      `${builds.filter((build) => ["queued", "running"].includes(build.status)).length} 项正在执行`,
      detail ? `${formatTargetLabel(detail.target)} / ${formatProfileLabel(detail.profile)} / ${detail.version || "—"}` : `${products.length} 个产品定义`,
    ],
  };

  const healthStatus: BadgeProps["status"] =
    health.state === "reachable" ? "success" : health.state === "unreachable" ? "error" : "processing";
  const healthLabel = health.state === "reachable" ? "API 可达" : health.state === "unreachable" ? "API 不可达" : "检查 API";
  const healthTip =
    health.state === "reachable"
      ? "仅表示服务健康检查接口可达，不代表数据库、调度器、对象存储或单点登录正常。"
      : health.state === "unreachable"
        ? "无法访问服务健康检查接口；业务请求可能失败。"
        : "正在检查服务端健康状态。";
  const currentPageLabel = pages.find((item) => item[0] === page)?.[1];

  const watchingGraph = detailOpen && detailTab === "graph";
  const watched = detailOpen
    ? detailTab === "logs" || watchingGraph
      ? detail
      : null
    : page === "logs"
      ? builds.find((item) => item.id === logBuildId) || builds[0]
      : null;
  const watchedId = watched && (isStreamingBuild(watched) || (watchingGraph && watched.status === "pending_approval")) ? watched.id : "";
  useEffect(() => {
    if (!watchedId) return;
    let disposed = false;
    let timer: number;
    // The SSE feed carries log events only. Check status independently, including while paused.
    const check = async () => {
      try {
        const generation = detailRequest.current;
        const latest = await getBuild(watchedId);
        if (disposed || latest.id !== watchedId || (detailOpen && generation !== detailRequest.current)) return;
        if (watchingGraph && (isStreamingBuild(latest) || latest.status === "pending_approval")) {
          const graph = await getBuildExecutionGraph(watchedId);
          if (disposed || generation !== detailRequest.current) return;
          setDetailData((current) => ({ ...current, graph }));
        }
        if (latest.status !== watched?.status) {
          setBuilds((items) => items.map((item) => (item.id === watchedId ? latest : item)));
          setDetail((current) => (current?.id === watchedId ? latest : current));
          if (detailOpen && !isStreamingBuild(latest)) {
            const request = ++detailRequest.current;
            setDetailData((current) => ({ ...current, release: null, logs: latest.logs ?? current.logs }));
            void loadBuildDetail(watchedId)
              .then((data) => {
                if (request === detailRequest.current) setDetailData(data);
              })
              .catch((cause) => {
                if (request === detailRequest.current) setDetailError(toErrorValue(cause));
              });
          }
        }
      } catch {
        // A transient status failure must not close a working stream.
      }
      if (!disposed) timer = window.setTimeout(check, 5000);
    };
    timer = window.setTimeout(check, 5000);
    return () => {
      disposed = true;
      window.clearTimeout(timer);
    };
  }, [watchedId, watched?.status, detailOpen, watchingGraph]);

  const workspace = useRef<HTMLDivElement>(null);
  const forcePasswordChange = Boolean(auth.token && auth.mustChangePassword);
  const showWorkspace = Boolean(auth.token) || (authChecked && !authEnabled);
  useLayoutEffect(() => {
    const container = workspace.current;
    if (!container?.animate || !showWorkspace) return;
    const preference = window.matchMedia("(prefers-reduced-motion: reduce)");
    if (preference.matches) return;
    // Animate the persistent workspace without remounting forms or moving their hit targets.
    const entrance = container.animate([{ opacity: 0.55 }, { opacity: 1 }], {
      id: "vela-workspace",
      duration: 240,
      easing: "cubic-bezier(.22,.7,.25,1)",
    });
    const cancel = () => entrance.cancel();
    preference.addEventListener("change", cancel);
    return () => {
      preference.removeEventListener("change", cancel);
      cancel();
    };
  }, [page, showWorkspace]);

  const shellView = !authChecked && !auth.token ? (
    <div className="vela-login-shell" role="status" aria-label="正在检查登录状态">
      <Spin />
    </div>
  ) : authEnabled && !auth.token ? (
    <LoginPage
      oidcConfig={oidcConfig}
      submitting={authSubmitting}
      error={authModalError}
      onClearError={() => setAuthModalError("")}
      onLocalLogin={submitLocalLogin}
      onTokenLogin={saveAuth}
      onError={setAuthModalError}
    />
  ) : (
    <Layout className={`vela-shell admin-shell ${collapsed ? "is-sidebar-collapsed" : ""}`}>
      {screens.lg && (
        <Sider width={236} collapsedWidth={64} collapsed={collapsed} className="vela-sider">
          <div className="vela-brand">
            <span className="vela-brand-mark" aria-hidden="true">
              V
            </span>
            <div className="vela-brand-copy">
              <span>Vela</span>
              <small>打包控制台</small>
            </div>
          </div>
          {menu}
          <Tooltip title={healthTip} placement="right">
            <div className="vela-sider-footer">
              <Badge status={healthStatus} />
              <Text type="secondary">{collapsed ? "" : `${apiEnvironmentLabel(API_URL)} · ${healthLabel}`}</Text>
              {!collapsed && <div className="vela-footer-caption">打包与发布控制平面</div>}
            </div>
          </Tooltip>
        </Sider>
      )}
      <Drawer
        className="vela-nav-drawer"
        title="Vela Studio"
        placement="left"
        width={screens.xs ? "88vw" : 280}
        open={mobileNav}
        onClose={() => setMobileNav(false)}
      >
        {!screens.lg && menu}
      </Drawer>
      <Layout className="vela-main">
        <Header className="vela-header">
          <Space className="vela-header-search" size={12}>
            <Button
              aria-label={!screens.lg ? "展开导航" : collapsed ? "展开导航" : "折叠导航"}
              aria-expanded={screens.lg ? !collapsed : mobileNav}
              type="text"
              icon={screens.lg && !collapsed ? <MenuFoldOutlined /> : <MenuUnfoldOutlined />}
              onClick={() => {
                if (!screens.lg) {
                  setMobileNav(true);
                  return;
                }
                const next = !collapsed;
                setCollapsed(next);
                localStorage.setItem("packaging.sidebarCollapsed", String(next));
              }}
            />
            <Title key={page} level={1} className="vela-header-title">
              {currentPageLabel}
            </Title>
            <Input
              id="global-build-search"
              aria-label="搜索构建 ID、产品、状态"
              placeholder="搜索构建 ID、产品、状态"
              value={search}
              onChange={(e) => changeSearch(e.target.value)}
              onPressEnter={() => changePage("builds")}
              suffix={
                <span className="vela-search-suffix">
                  {search ? (
                    <Button type="link" size="small" aria-label="清空全局搜索" onClick={() => changeSearch("")}>
                      清空
                    </Button>
                  ) : (
                    !screens.xs && <kbd>Ctrl K</kbd>
                  )}
                </span>
              }
            />
          </Space>
          <Space className="vela-header-tools">
            <Tooltip title="界面角色用于提前禁用操作，服务端仍会再次鉴权。">
              <Button
                aria-label="认证与角色"
                icon={<UserOutlined />}
                onClick={() => {
                  setAuthModalError("");
                  setAuthOpen(true);
                }}
              >
                {!screens.xs &&
                  (auth.username
                    ? `${auth.displayName || auth.username} (${auth.role || "viewer"})`
                    : auth.token
                      ? `${auth.role || "viewer"} 角色`
                      : authEnabled
                        ? "登录"
                        : "本地开发访问")}
              </Button>
            </Tooltip>
            <Tooltip title="助手会携带当前页面与构建状态；生产操作仍需明确确认和服务端授权。">
              <Button className="vela-agent-trigger" type="text" aria-label="打开构建助手" onClick={() => openAgent()}>
                助手
              </Button>
            </Tooltip>
            <InboxBell
              auth={auth}
              enabled={authChecked && (!authEnabled || Boolean(auth.token)) && auth.role !== "runner" && !forcePasswordChange}
              onNavigate={openInboxTarget}
            />
          </Space>
        </Header>
        <Content className="vela-content">
          <div ref={workspace} className="vela-content-inner">
            <ErrorBanner
              error={error}
              onClose={() => setError("")}
              onLogin={() => {
                setAuthModalError("");
                setAuthOpen(true);
              }}
            />
            {forcePasswordChange ? (
              <div className="vela-loading" role="status" aria-label="等待修改密码">
                <Text type="secondary">请先修改初始或重置密码后再继续操作</Text>
              </div>
            ) : loading ? (
              <div className="vela-loading" role="status" aria-label="正在加载工作台">
                <Space direction="vertical" align="center">
                  <Spin />
                  <Text type="secondary">加载工作台</Text>
                </Space>
              </div>
            ) : (
              <Page
                key={auth.token || "anon"}
                page={page}
                resourceRoute={resourceRoute}
                onNotesDirty={setNotesDirty}
                inboxNavigation={inboxNavigation}
                products={products}
                product={product}
                builds={shownBuilds}
                allBuilds={builds}
                buildFilter={buildFilter}
                setBuildFilter={changeBuildFilter}
                runners={runners}
                uploads={uploads}
                form={form}
                setForm={setForm}
                selectProduct={selectProduct}
                onProductCreated={async (created: Product) => {
                  const nextList = await listProducts().catch(() => [...products.filter((item) => item.id !== created.id), created]);
                  setProducts(nextList.some((item) => item.id === created.id) ? nextList : [...nextList, created]);
                  const chosen = nextList.find((item) => item.id === created.id) || created;
                  await selectProduct(chosen, true, { confirmDirty: false });
                  notice.success(`产品「${chosen.name || chosen.id}」已创建`);
                }}
                create={create}
                inspect={inspect}
                runAction={runAction}
                busy={busy}
                upload={upload}
                manifest={manifest}
                setManifest={setManifest}
                savedManifest={savedManifest}
                revisions={revisions}
                saveManifest={saveManifest}
                manifestDryRun={manifestDryRun}
                dryRun={dryRun}
                overlay={{
                  overlayKind,
                  setOverlayKind,
                  overlayName,
                  setOverlayName,
                  overlayText,
                  setOverlayText,
                  overlayDirty,
                  resetOverlay,
                  overlays,
                  loadOverlay,
                  saveOverlay,
                }}
                audit={{ audit, auditFilter, setAuditFilter: changeAuditFilter, loadAudit }}
                auth={auth}
                download={downloadBuild}
                changePage={changePage}
                askAgent={openAgent}
                logBuildId={logBuildId}
                setLogBuildId={changeLogBuild}
                windowsSigningConfigured={windowsSigningConfigured}
              />
            )}
          </div>
        </Content>
      </Layout>
      <BuildDrawer
        build={detail}
        data={detailData}
        onStableCheck={updateStableCheck}
        onRelease={() => {
          if (!detail) return;
          if (page === "releases") closeDetail();
          else {
            void changePage("releases", { product: detail.productId, q: null }).then((changed) => {
              if (changed) closeDetail({ syncRoute: false });
            });
          }
        }}
        open={detailOpen}
        gateChannel={gateChannel}
        setGateChannel={setGateChannel}
        activeTab={detailTab}
        onTabChange={changeDetailTab}
        onClose={closeDetail}
        onDownload={downloadBuild}
        runAction={runAction}
        auth={auth}
        busy={busy}
        loading={detailLoading}
        error={detailError}
        onRetry={() => detail && void inspect(detail, { syncRoute: false, resetTab: false })}
        onDismissError={() => setDetailError("")}
        onExecuteAutomationNode={executeAutomation}
        onQASaved={async (updated) => {
          notice.success(updated.qaQualification?.status === "rejected" ? "已记录未通过原因" : "验收已保存，正在复查门禁");
          setBuilds((items) => items.map((item) => (item.id === updated.id ? updated : item)));
          if (detailOpen && detail?.id === updated.id) await inspect(updated, { syncRoute: false, resetTab: false });
        }}
      />
      <AuthModal
        open={authOpen}
        forcePasswordChange={forcePasswordChange}
        auth={auth}
        oidcConfig={oidcConfig}
        authSubmitting={authSubmitting}
        authModalError={authModalError}
        onClearError={() => setAuthModalError("")}
        onError={setAuthModalError}
        onClose={() => {
          setAuthModalError("");
          setAuthOpen(false);
        }}
        onLocalLogin={submitLocalLogin}
        onChangePassword={submitChangePassword}
        onSaveToken={saveAuth}
        onLogout={clearAuth}
      />
      <AgentCopilotPanel
        open={agentOpen}
        onClose={() => setAgentOpen(false)}
        context={agentContext}
        messages={agentMessages}
        draftSeed={agentDraftSeed}
        starterPrompts={agentPrompts[page]}
        onSend={(text: string) => {
          const userMessage: AgentMessage = { id: Date.now(), role: "user", parts: [{ type: "text", text }] };
          if (!import.meta.env.VITE_AGENT_API_URL) {
            setAgentMessages((x) => [
              ...x,
              userMessage,
              {
                id: Date.now() + 1,
                role: "system",
                parts: [{ type: "text", text: "Agent 服务未配置；已保留问题和当前页面上下文，但不会发起 API 请求或执行操作。" }],
              },
            ]);
            return;
          }
          setAgentMessages((x) => [
            ...x,
            userMessage,
            {
              id: Date.now() + 1,
              role: "system",
              parts: [{ type: "text", text: "Agent BFF 集成等待服务端实现；不会模拟或执行特权操作。" }],
            },
          ]);
        }}
        status="ready"
        unavailableReason={
          import.meta.env.VITE_AGENT_API_URL
            ? "Agent 连接尚未接入，暂不能发送消息。"
            : "尚未配置 Agent 服务，暂不能发送消息。"
        }
      />
    </Layout>
  );

  return (
    <StudioNotificationProvider api={notify}>
      {holder}
      {notifyHolder}
      {discardHolder}
      {shellView}
    </StudioNotificationProvider>
  );
}
