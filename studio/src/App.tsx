import { FlowSteps } from "./components/FlowSteps";
import { useDiscardDialog } from "./components/useDiscardDialog";
import { DeliveryTrend } from "./components/DeliveryTrend";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useLayoutEffect,
  useState,
  type CSSProperties,
  type Dispatch,
  type KeyboardEvent,
  type ReactNode,
  type SetStateAction,
  type UIEvent,
} from "react";
import {
  Badge,
  Breadcrumb,
  Button,
  Card,
  Collapse,
  Descriptions,
  Drawer,
  Dropdown,
  Empty,
  Form,
  Grid,
  Input,
  InputNumber,
  Layout,
  List,
  Menu,
  Modal,
  Popconfirm,
  Radio,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  Upload,
  Steps,
  message,
  notification,
  type BadgeProps,
  type ButtonProps,
  type MenuProps,
} from "antd";
import type { ColumnsType } from "antd/es/table";
import {
  ArrowLeftOutlined,
  RightOutlined,
  AuditOutlined,
  BellOutlined,
  BuildOutlined,
  CheckCircleOutlined,
  CloudServerOutlined,
  CloudUploadOutlined,
  CodeOutlined,
  DatabaseOutlined,
  DashboardOutlined,
  DownloadOutlined,
  FileTextOutlined,
  HistoryOutlined,
  InboxOutlined,
  LinkOutlined,
  CopyOutlined,
  QuestionCircleOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  PlusOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
  UploadOutlined,
  UserOutlined,
} from "@ant-design/icons";
import {
  API_URL,
  AUTH_REQUIRED_EVENT,
  PASSWORD_CHANGE_REQUIRED_EVENT,
  approveBuild,
  buildDownloadUrl,
  followBuildLogs,
  getBuild,
  getCurrentAuthMe,
  LogAccessError,
  cancelBuild,
  changeOwnPassword,
  completeOIDCRedirect,
  createBuild,
  createProduct,
  downloadFile,
  dryRunProductManifest,
  exportAuditArchive,
  exportBuildReleaseEvidenceArchive,
  getAuthState,
  getAuthGeneration,
  getBuildLock,
  getHealth,
  getServerCapabilities,
  getPublicAuthConfig,
  loginLocalUser,
  OIDC_CONFIG,
  oidcLoginConfigured,
  mergeRuntimeOIDCConfig,
  startOIDCLogin,
  logoutAuth,
  clearAuthState,
  setAuthState,
  executeAutomationNode,
  getBuildAutomationRuns,
  getBuildExecutionGraph,
  listNotificationDeliveries,
  getBuildLogs,
  getBuildReleaseCheck,
  getBuildReproducibilityReport,
  getProductManifest,
  getProductOverlay,
  listAuditEvents,
  listBuilds,
  listProductConfigFiles,
  listProductManifestRevisions,
  listProductOverlays,
  listProducts,
  listRunners,
  listUploads,
  rejectBuild,
  restoreProductManifestRevision,
  retryBuild,
  updateProductManifest,
  updateProductOverlay,
  uploadArtifact,
} from "./lib/api";
import { translateError, translateErrorDetail, translateUserAction, type ErrorLike } from "./lib/i18n";
import type {
  AuditEvent,
  AuthState,
  AutomationNodeRun,
  BuildAutomationRuns,
  BuildLock,
  BuildLogEntry,
  BuildRecord,
  ComponentSource,
  ExecutionGraph,
  JSONObject,
  ManifestDryRunResult,
  ManifestRevision,
  NotificationDelivery,
  NotificationItem,
  OIDCConfig,
  OverlayRecord,
  Product,
  ProductComponent,
  ReleaseCheckResult,
  ResolvedComponent,
  ResolvedConfigFile,
  RunnerStatus,
  TargetConfig,
  UploadRecord,
} from "./types/vela";
import { AgentCopilotPanel } from "./features/agent/AgentCopilot";
import { GitLabPackageSourceEditor } from "./components/GitLabPackageSourceEditor";
import { GitLabJobArtifactSourceEditor } from "./components/GitLabJobArtifactSourceEditor";
import { GitLabContainerImageSourceEditor } from "./components/GitLabContainerImageSourceEditor";
import { GitLabIntegrationPage } from "./components/GitLabIntegrationPage";
import { SecretReferencePage } from "./components/SecretReferencePage";
import { ComponentDeliveryPage, isRepositoryTab } from "./components/ComponentDeliveryPage";
import { SecuritySettingsPage } from "./components/SecuritySettingsPage";
import { ScrollArea } from "./components/ScrollArea";
import { NotificationRoutingPage } from "./components/NotificationRoutingPage";
import { AutomationWorkflowPage } from "./components/AutomationWorkflowPage";
import { AdvancedWorkloadEditor } from "./components/AdvancedWorkloadEditor";
import { ManifestTargetAndDefaultsEditor } from "./components/ManifestTargetAndDefaultsEditor";
import { BuildExecutionGraph } from "./components/BuildExecutionGraph";
import { ProductReleasePage } from "./components/ProductReleasePage";
import { BuildQAQualification } from "./components/BuildQAQualification";
import { GitLabProjectHubPage } from "./components/GitLabProjectHubPage";
import { OCIRegistryPage } from "./components/OCIRegistryPage";
import { OCIImageSourceEditor } from "./components/OCIImageSourceEditor";
import { gateReason } from "./lib/buildGate";
import { canReleaseAction } from "./lib/releasePermissions";
import type { ReleaseChannel } from "./lib/releaseApi";
import { BuildChannelGate } from "./components/BuildChannelGate";
import { ManifestComponentSources } from "./components/ManifestComponentSources";
import { UserManagementPage } from "./components/UserManagementPage";
import { InlineNotice, StudioNotificationProvider } from "./components/InlineNotice";
import { InboxBell } from "./components/InboxBell";
import { resolveInboxTarget } from "./lib/inboxTarget";
import { LoginPage } from "./components/LoginPage";
import { ProductConfigFilesPanel } from "./components/ProductConfigFilesPanel";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard } from "./components/TablePrimitives";
import {
  ROLE_OPTIONS,
  formatProfileLabel,
  formatRuntimeLabel,
  formatTargetLabel,
  getPipelineStatusMeta,
} from "./lib/statusLabels";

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

type PageKey =
  | "overview"
  | "create"
  | "builds"
  | "releases"
  | "registries"
  | "runners"
  | "uploads"
  | "products"
  | "overlays"
  | "audit"
  | "integrations"
  | "storage"
  | "repositories"
  | "secrets"
  | "security"
  | "users"
  | "notifications"
  | "automation"
  | "logs";

type BuildFilterKey = "all" | "attention" | "active" | "preview" | "validated" | "releaseReady" | "blocked";
type DetailTabKey = "logs" | "graph" | "automation" | "release" | "components" | "workloads" | "config" | "lock" | "repro" | "evidence";
type OverlayKind = "profiles" | "customers";
type ErrorValue = ErrorLike | string | null | undefined;

interface AuditFilterState {
  action: string;
  resourceType: string;
  resourceId: string;
  buildId: string;
  productId: string;
  uploadId: string;
}

interface BrowserRouteState {
  page: PageKey;
  search: string;
  buildFilter: BuildFilterKey;
  buildId: string;
  detailTab: DetailTabKey;
  productId: string;
  logBuildId: string;
  auditFilter: AuditFilterState;
}

interface BuildFormState {
  productId: string;
  target: string;
  profile: string;
  customer: string;
  version: string;
  releaseChannel: string;
  windowsSigning?: boolean;
  installDir: string;
  webPort: string;
  serviceVersion: string;
  customerName: string;
  license: string;
  passwordPolicy: string;
  modules: Record<string, boolean>;
  variablesText: string;
  componentOverridesText: string;
  componentVersionsText: string;
  configFileOverrides: Record<string, string>;
}

type LogsData = BuildLogEntry[] | { items?: Array<BuildLogEntry | string> };

interface BuildDetailData {
  automationRuns: BuildAutomationRuns | null;
  deliveries: NotificationDelivery[];
  graph: ExecutionGraph | null;
  logs: LogsData;
  lock: BuildLock | null;
  release: ReleaseCheckResult | null;
  reproducibility: JSONObject | null;
}

interface HealthState {
  state: "checking" | "reachable" | "unreachable";
  data?: { status: string };
  error?: unknown;
  checkedAt: string;
}

interface AgentMessagePart {
  type: "text" | "reasoning-summary" | "tool" | "source";
  text?: string;
}

interface AgentMessage {
  id: number;
  role: "user" | "assistant" | "system";
  parts: AgentMessagePart[];
}

interface AgentDraftSeed {
  id: number;
  text: string;
}

interface UploadOptions {
  downloadPolicy?: string;
  retentionDays?: number | string;
  purpose?: string;
}

interface RouteSyncOptions {
  sync?: boolean;
  replace?: boolean;
}

interface SelectProductOptions {
  syncRoute?: boolean;
  confirmDirty?: boolean;
  preset?: {target: string; version: string; signing?: boolean};
}

interface InspectOptions {
  channel?: ReleaseChannel;
  syncRoute?: boolean;
  resetTab?: boolean;
}

type BuildActionFn = (id: string) => Promise<BuildRecord>;
type RunActionFn = (
  build: BuildRecord,
  label: string,
  fn: BuildActionFn,
  permission: string,
  dangerous?: boolean,
) => Promise<void>;

interface BuildActionItem {
  key: string;
  label: string;
  permission: string;
  danger: boolean;
  disabled: boolean;
  onClick: () => void;
}

interface BuildActionContextInfo {
  tone: string;
  label: string;
  title: string;
  description: string;
}

const { Header, Sider, Content } = Layout;
const { Title, Text } = Typography;

const pages: ReadonlyArray<readonly [PageKey, string, ReactNode]> = [
  ["overview", "总览", <DashboardOutlined />],
  ["create", "发起构建", <PlusOutlined />],
  ["builds", "安装包构建", <HistoryOutlined />],
  ["releases", "产品发布", <SafetyCertificateOutlined />],
  ["registries", "镜像仓库", <DatabaseOutlined />],
  ["runners", "执行与自动化", <BuildOutlined />],
  ["uploads", "手动上传", <CloudUploadOutlined />],
  ["products", "产品配置", <FileTextOutlined />],
  ["overlays", "覆盖配置", <SettingOutlined />],
  ["audit", "审计日志", <AuditOutlined />],
  ["integrations", "GitLab 联动", <LinkOutlined />],
  ["storage", "制品管理", <DatabaseOutlined />],
  ["repositories", "仓库设置", <CloudServerOutlined />],
  ["secrets", "密钥引用", <SafetyCertificateOutlined />],
  ["security", "账号与安全", <SettingOutlined />],
  ["users", "用户管理", <UserOutlined />],
  ["notifications", "通知路由", <BellOutlined />],
  ["automation", "交付工作流", <BuildOutlined />],
  ["logs", "日志与锁定", <CodeOutlined />],
];

const pageGroups: ReadonlyArray<readonly [string, ReadonlyArray<PageKey>]> = [
  ["交付中心", ["overview", "builds", "releases"]],
  ["制品与配置", ["storage", "products", "integrations"]],
  ["平台治理", ["runners", "security", "audit"]],
  ["系统设置", ["repositories"]],
];

function navMenuKey(page: PageKey): PageKey {
  if (page === "create" || page === "logs") return "builds";
  if (page === "uploads") return "storage";
  if (page === "registries") return "repositories";
  if (page === "overlays") return "products";
  if (page === "automation" || page === "notifications") return "runners";
  if (page === "users" || page === "secrets") return "security";
  return page;
}

const pageKeys = new Set<string>(pages.map(([key]) => key));
const buildFilterKeys = new Set<string>(["all", "attention", "active", "preview", "validated", "releaseReady", "blocked"]);
const detailTabKeys = new Set<string>(["logs", "graph", "automation", "release", "components", "workloads", "config", "lock", "repro", "evidence"]);

function toPageKey(value: string): PageKey {
  return pageKeys.has(value) ? (value as PageKey) : "overview";
}

function toBuildFilterKey(value: string): BuildFilterKey {
  return buildFilterKeys.has(value) ? (value as BuildFilterKey) : "all";
}

function toDetailTabKey(value: string): DetailTabKey {
  return detailTabKeys.has(value) ? (value as DetailTabKey) : "logs";
}

function readBrowserRoute(): BrowserRouteState {
  if (typeof window === "undefined") {
    return {
      page: "overview",
      search: "",
      buildFilter: "all",
      buildId: "",
      detailTab: "logs",
      productId: "",
      logBuildId: "",
      auditFilter: { action: "", resourceType: "", resourceId: "", buildId: "", productId: "", uploadId: "" },
    };
  }
  const segment = window.location.pathname.split("/").filter(Boolean).pop() || "overview";
  const params = new URLSearchParams(window.location.search);
  const filter = params.get("filter") || "all";
  const tab = params.get("tab") || "logs";
  return {
    page: segment === "storage" && isRepositoryTab(params.get("asset")) ? "repositories" : toPageKey(segment),
    search: params.get("q") || "",
    buildFilter: toBuildFilterKey(filter),
    buildId: params.get("build") || "",
    detailTab: toDetailTabKey(tab),
    productId: params.get("product") || "",
    logBuildId: params.get("logBuild") || "",
    auditFilter: {
      action: params.get("action") || "",
      resourceType: params.get("resourceType") || "",
      resourceId: params.get("resourceId") || "",
      buildId: params.get("buildId") || "",
      productId: params.get("productId") || "",
      uploadId: params.get("uploadId") || "",
    },
  };
}

function routePath(page: string): string {
  return `/${pageKeys.has(page) ? page : "overview"}`;
}

const agentPrompts: Record<PageKey, string[]> = {
  overview: ["检查当前工作台的首要风险", "解释下一步为什么优先", "给出今天的构建处理顺序"],
  create: ["检查当前构建输入", "找出构建输入中的风险", "解释这些 Workload 会如何运行"],
  builds: ["分析当前构建队列", "找出最值得先处理的失败", "总结发布门禁状态"],
  releases: ["检查发布单的文档与产物就绪状态", "解释 Stable 职责分离要求", "检查通道回滚历史"],
  registries: ["检查镜像仓库可用性", "解释镜像摘要锁定", "检查仓库凭据引用边界"],
  runners: ["检查 Runner 容量与异常", "解释当前调度状态", "给出扩容前检查清单"],
  uploads: ["检查制品保留与下载风险", "找出即将过期的制品", "解释上传策略"],
  products: ["检查产品配置的结构风险", "解释当前产品定义", "给出发布前配置检查项"],
  overlays: ["检查覆盖配置冲突", "解释配置合并优先级", "找出可能覆盖错误的字段"],
  audit: ["总结最近的高风险操作", "按关联 ID 串联审计事件", "生成审计检查清单"],
  integrations: ["检查 GitLab 流水线联动失败", "解释组件核验目录与原始浏览的区别", "追踪提交到 Vela 构建"],
  storage: ["查看已核验组件", "解释组件构建记录", "检查手动上传流程"],
  repositories: ["检查当前制品存储配置", "解释对象存储凭据边界", "给出切换存储前检查项"],
  secrets: ["检查密钥引用健康状态", "找出未验证或即将到期的引用", "解释密钥引用与密钥值的边界"],
  security: ["检查密钥后端配置", "解释启动信任根边界", "给出切换密钥后端前检查项"],
  users: ["检查当前内置账号与角色分布", "解释最小权限与管理员保护策略", "梳理账号启用与密码重置清单"],
  notifications: ["检查当前通知路由配置", "找出失败的通知投递", "解释路由与密钥引用边界"],
  automation: ["检查交付工作流结构", "解释节点执行边界", "找出可能阻塞交付的连接"],
  logs: ["定位当前日志中的失败线索", "解释构建快照与最终配置差异", "总结发布证据"],
};

const statusMeta: Record<string, [string, string]> = {
  pending_approval: ["待审批", "orange"],
  queued: ["排队中", "blue"],
  running: ["构建中", "processing"],
  succeeded: ["候选完成", "cyan"],
  rejected: ["已拒绝", "default"],
  failed: ["失败", "error"],
  canceled: ["已取消", "warning"],
};

const statusDescriptions: Record<string, string> = {
  pending_approval: "构建输入已解析并生成构建快照，等待运维审批。",
  queued: "后端已接受审批并提交调度，正在等待 Runner 领取任务。",
  running: "Runner 已领取任务并持续回传日志与心跳。",
  succeeded: "候选制品已生成，下一步由 QA 进行回归验收并标记发布资格。",
  rejected: "审批已拒绝；服务端允许重新审批后再次进入队列。",
  failed: "构建、调度或 Runner 执行失败；查看日志后可重试。",
  canceled: "构建已取消；服务端允许重新排队。",
};

const permissions: Record<string, string[]> = {
  admin: ["*"],
  operator: [
    "build.create",
    "build.approve",
    "build.reject",
    "build.cancel",
    "build.retry",
    "manifest.write",
    "overlay.write",
    "upload.write",
    "download.platform",
    "download.restricted",
    "audit.read",
    "pipeline.trigger",
    "secret.verify",
  ],
  qa: ["build.create", "build.approve", "build.reject", "build.cancel", "build.retry", "upload.write", "download.platform", "download.restricted", "audit.read", "pipeline.trigger"],
  product: ["download.platform", "audit.read"],
  viewer: ["download.platform", "audit.read"],
};

function toErrorValue(cause: unknown): ErrorLike | string {
  if (typeof cause === "string") return cause;
  if (cause && typeof cause === "object") return cause as ErrorLike;
  return String(cause ?? "操作失败");
}

export function apiEnvironmentLabel(url: string): string {
  try {
    if (String(url).startsWith("/")) return "同源环境";
    const host = new URL(url).hostname;
    return ["localhost", "127.0.0.1"].includes(host) ? "本地环境" : "远程环境";
  } catch {
    return "自定义环境";
  }
}

const PERMISSION_ROLE_ORDER: ReadonlyArray<string> = ["viewer", "product", "qa", "operator", "admin"];

const PERMISSION_ROLE_LABELS: Record<string, string> = {
  admin: "管理员",
  operator: "操作员",
  qa: "测试",
  product: "产品",
  viewer: "只读",
};

export function permissionDeniedTip(permission: string): string {
  const orderedRoles = [
    ...PERMISSION_ROLE_ORDER.filter((role) => Object.prototype.hasOwnProperty.call(permissions, role)),
    ...Object.keys(permissions).filter((role) => !PERMISSION_ROLE_ORDER.includes(role)),
  ];
  const labels = orderedRoles
    .filter((role) => permissions[role]?.includes("*") || permissions[role]?.includes(permission))
    .map((role) => PERMISSION_ROLE_LABELS[role] || role);
  if (labels.length === 0) return "需要具备相应权限才能执行此操作";
  if (labels.length === 1) return `需要${labels[0]}才能执行此操作`;
  return `需要${labels.slice(0, -1).join("、")}或${labels[labels.length - 1]}才能执行此操作`;
}

function can(auth: AuthState | null | undefined, permission: string): boolean {
  if (!auth?.token) return true;
  return Boolean(permissions[auth.role]?.includes("*") || permissions[auth.role]?.includes(permission));
}

function errorText(error: ErrorLike | null | undefined): string {
  return translateError(error) || error?.message || "操作失败";
}

function Hint({ title, label = "查看说明" }: { title: string; label?: string }) {
  return (
    <Tooltip title={title}>
      <span className="vela-hint" role="img" tabIndex={0} aria-label={label}>
        <QuestionCircleOutlined />
      </span>
    </Tooltip>
  );
}

function FieldLabel({ children, tip }: { children: ReactNode; tip?: string }) {
  return (
    <span className="vela-field-label">
      {children}
      {tip && <Hint title={tip} label="查看字段说明" />}
    </span>
  );
}

function ContextNote(_props: { title?: string; tone?: string; children?: ReactNode }) {
  return null;
}

function ErrorBanner({ error, onClose }: { error: ErrorValue; onClose: () => void; onLogin?: () => void }) {
  const [showDiagnostics, setShowDiagnostics] = useState(false);
  useEffect(() => {
    setShowDiagnostics(false);
  }, [error]);
  if (!error) return null;
  const isStructured = typeof error === "object";
  const structuredError = isStructured ? error : null;
  const isAuthRequired = structuredError?.code === "AUTH_REQUIRED" || structuredError?.status === 401;
  if (isAuthRequired) {
    return null;
  }
  const messageText = structuredError ? errorText(structuredError) : String(error);
  const action = structuredError ? translateUserAction(structuredError) : "";
  const details = structuredError && Array.isArray(structuredError.details) ? structuredError.details.map(translateErrorDetail) : [];
  const metadata = structuredError
    ? [
        structuredError.code,
        structuredError.retryable ? "可重试" : "不可自动重试",
        structuredError.requestId && `Request ${structuredError.requestId}`,
        structuredError.correlationId && `Correlation ${structuredError.correlationId}`,
      ].filter((item): item is string => Boolean(item))
    : [];
  const detailNode =
    action || details.length > 0 || (showDiagnostics && metadata.length > 0) ? (
      <span className="vela-error-inline-detail">
        {action && <span>{action}</span>}
        {details.map((detail, index) => (
          <span key={`${detail.code || detail.field || index}`}>
            {" · "}
            {detail.title || detail.field || "检查项"}
            {detail.message ? `：${detail.message}` : ""}
          </span>
        ))}
        {showDiagnostics &&
          metadata.map((item) => (
            <code key={item} className="vela-inline-notice-code" style={{ marginLeft: 6 }}>
              {item}
            </code>
          ))}
      </span>
    ) : undefined;
  return (
    <InlineNotice
      className="vela-alert vela-error-banner"
      tone={structuredError?.severity === "warning" ? "warning" : "error"}
      title={messageText}
      detail={detailNode}
      action={
        metadata.length > 0 ? (
          <Button
            type="link"
            size="small"
            style={{ paddingInline: 4, height: "auto" }}
            onClick={() => setShowDiagnostics((open) => !open)}
          >
            {showDiagnostics ? "收起详情" : "查看详情"}
          </Button>
        ) : undefined
      }
      onClose={onClose}
    />
  );
}

function asJson(value: unknown): string {
  return JSON.stringify(value ?? {}, null, 2);
}

type JsonInspectionResult =
  | { valid: true; value: unknown }
  | { valid: false; message: string; line: number; column: number };

function inspectJson(text: string, requireObject = true): JsonInspectionResult {
  try {
    const value: unknown = JSON.parse(text || "");
    if (requireObject && (!value || Array.isArray(value) || typeof value !== "object")) {
      return { valid: false, message: "顶层必须是 JSON 对象", line: 1, column: 1 };
    }
    return { valid: true, value };
  } catch (error) {
    const source = String(text || "");
    const messageText = error instanceof Error ? error.message : String(error);
    const lineMatch = messageText.match(/line\s+(\d+)/i);
    const columnMatch = messageText.match(/column\s+(\d+)/i);
    const positionMatch = messageText.match(/position\s+(\d+)/i);
    const position = positionMatch ? Number(positionMatch[1]) : source.length;
    const before = source.slice(0, Math.max(0, position));
    const line = lineMatch ? Number(lineMatch[1]) : before.split("\n").length;
    const column = columnMatch ? Number(columnMatch[1]) : before.length - before.lastIndexOf("\n");
    return { valid: false, message: `第 ${line} 行，第 ${column} 列附近无法解析`, line, column };
  }
}

function highlightJson(text: string): ReactNode[] {
  const source = String(text || "");
  const tokenPattern = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g;
  const nodes: ReactNode[] = [];
  let cursor = 0;
  let match: RegExpExecArray | null;
  while ((match = tokenPattern.exec(source))) {
    if (match.index > cursor) nodes.push(source.slice(cursor, match.index));
    const token = match[0];
    const className = match[1]
      ? match[2]
        ? "token-key"
        : "token-string"
      : /^(true|false)$/.test(token)
        ? "token-boolean"
        : token === "null"
          ? "token-null"
          : "token-number";
    nodes.push(
      <span className={className} key={`${match.index}-${token}`}>
        {token}
      </span>,
    );
    cursor = match.index + token.length;
  }
  if (cursor < source.length) nodes.push(source.slice(cursor));
  return nodes;
}

function JsonEditor({
  label,
  value,
  onChange,
  rows = 16,
  requireObject = true,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  rows?: number;
  requireObject?: boolean;
}) {
  const inspection = useMemo(() => inspectJson(value, requireObject), [value, requireObject]);
  const highlightRef = useRef<HTMLPreElement | null>(null);
  const gutterRef = useRef<HTMLDivElement | null>(null);
  const lineCount = Math.max(1, String(value || "").split("\n").length);
  const height = Math.max(150, Math.min(560, rows * 21 + 30));
  const syncScroll = (event: UIEvent<HTMLTextAreaElement>) => {
    if (highlightRef.current) {
      highlightRef.current.style.transform = `translate(${-event.currentTarget.scrollLeft}px, ${-event.currentTarget.scrollTop}px)`;
    }
    if (gutterRef.current) {
      gutterRef.current.style.transform = `translateY(${-event.currentTarget.scrollTop}px)`;
    }
  };
  const insertIndent = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key !== "Tab") return;
    event.preventDefault();
    const input = event.currentTarget;
    const next = `${value.slice(0, input.selectionStart)}  ${value.slice(input.selectionEnd)}`;
    const cursor = input.selectionStart + 2;
    onChange(next);
    window.requestAnimationFrame(() => {
      input.selectionStart = cursor;
      input.selectionEnd = cursor;
    });
  };
  const format = () => {
    if (inspection.valid) onChange(JSON.stringify(inspection.value, null, 2));
  };
  return (
    <div
      className={`vela-json-workbench ${inspection.valid ? "is-valid" : "is-invalid"}`}
      style={{ "--editor-height": `${height}px` } as CSSProperties}
    >
      <div className="vela-json-toolbar">
        <div className="vela-json-status" role={inspection.valid ? "status" : "alert"}>
          <span aria-hidden="true" /> <strong>{inspection.valid ? "JSON 语法有效" : "JSON 语法错误"}</strong>
          <small>{inspection.valid ? `${lineCount} 行 · 本地即时检查` : inspection.message}</small>
        </div>
        <Button size="small" disabled={!inspection.valid} onClick={format}>
          格式化
        </Button>
      </div>
      <div className="vela-json-editor-shell">
        <div className="vela-json-gutter" aria-hidden="true">
          <div ref={gutterRef}>
            {Array.from({ length: lineCount }, (_, index) => (
              <span key={index}>{index + 1}</span>
            ))}
          </div>
        </div>
        <div className="vela-json-input">
          <pre ref={highlightRef} aria-hidden="true">
            <code>
              {highlightJson(value)}
              {"\n"}
            </code>
          </pre>
          <Input.TextArea
            aria-label={label}
            aria-invalid={!inspection.valid}
            spellCheck={false}
            variant="borderless"
            value={value}
            onChange={(event) => onChange(event.target.value)}
            onScroll={syncScroll}
            onKeyDown={insertIndent}
          />
        </div>
      </div>
    </div>
  );
}

function JsonCodeBlock({ value, label }: { value: unknown; label: string }) {
  const [copied, setCopied] = useState(false);
  const text = asJson(value);
  const copy = async () => {
    try {
      if (!navigator.clipboard?.writeText) throw new Error("Clipboard API unavailable");
      await navigator.clipboard.writeText(text);
    } catch {
      const input = document.createElement("textarea");
      input.value = text;
      input.style.position = "fixed";
      input.style.opacity = "0";
      document.body.appendChild(input);
      input.select();
      document.execCommand?.("copy");
      input.remove();
    }
    setCopied(true);
    window.setTimeout(() => setCopied(false), 5000);
  };
  return (
    <div className="vela-code-block">
      <div className="vela-code-toolbar">
        <span>只读 JSON</span>
        <Button type="text" size="small" icon={<CopyOutlined />} className={copied ? "is-copied" : ""} onClick={copy}>
          {copied ? "已复制" : "复制"}
        </Button>
      </div>
      <pre className="vela-code vela-json-code" aria-label={label}>
        <code>{highlightJson(text)}</code>
      </pre>
    </div>
  );
}

function parseObject(text: string, label: string): JSONObject {
  let value: unknown;
  try {
    value = JSON.parse(text || "{}");
  } catch {
    throw new Error(`${label} JSON 解析错误`);
  }
  if (!value || Array.isArray(value) || typeof value !== "object") throw new Error(`${label} 必须是 JSON 对象`);
  return value as JSONObject;
}

function buildStatus(build: BuildRecord | null | undefined) {
  const status = build?.status || "";
  const [label, color] = statusMeta[status] || [status || "未知", "default"];
  return <StatusDot label={label} color={color} tip={statusDescriptions[status] || "服务端返回的当前构建状态。"} />;
}

function BuildLifecycle({ build }: { build: BuildRecord }) {
  const stages: ReadonlyArray<readonly [string, string, string]> = [
    ["pending_approval", "待审批", "构建快照已生成"],
    ["queued", "排队", "等待 Runner 领取"],
    ["running", "执行", "持续回传状态与日志"],
    ["succeeded", "候选完成", "制品已生成，QA 验收独立进行"],
  ];
  const indexByStatus = Object.fromEntries(stages.map((stage, index) => [stage[0], index]));
  const exceptional = ["failed", "rejected", "canceled"].includes(build.status);
  let current = indexByStatus[build.status] ?? 0;
  if (exceptional) {
    if (build.status === "rejected") current = 0;
    else if (build.runnerId || build.status === "failed") current = 2;
    else current = 1;
  }
  return (
    <ol className="vela-build-lifecycle" aria-label="构建生命周期">
      {stages.map(([key, label, detail], index) => {
        const state = exceptional && index === current ? "error" : index < current ? "done" : index === current ? "current" : "future";
        return (
          <li className={`is-${state}`} key={key}>
            <span>{state === "done" ? <CheckCircleOutlined /> : index + 1}</span>
            <div>
              <strong>{label}</strong>
              <small>{state === "error" ? statusMeta[build.status]?.[0] || build.status : detail}</small>
            </div>
          </li>
        );
      })}
    </ol>
  );
}

function summaryReason(build?: BuildRecord | null) {
  const summary = build?.releaseCheckSummary;
  return gateReason({
    id: summary?.firstBlockedId, reason: summary?.firstBlockedReason, title: summary?.firstBlockedTitle,
  }, build?.qaQualification);
}

function releaseGateStatus(build: BuildRecord | null | undefined) {
  const summary = build?.releaseCheckSummary || {};
  if (summary.releaseReady || build?.releaseReady) {
    return (
      <StatusDot
        label="可发布"
        tone="success"
        tip="候选具备所检查通道的 QA 资格；正式发布还需发布单文案、封包与通道审批。"
      />
    );
  }
  if (build?.status !== "succeeded") return <StatusDot label="待完成构建" tone="default" />;
  const reason = summaryReason(build) || "打开详情查看服务端返回的阻塞项。";
  return <StatusDot label={`${summary.blockingCount || 1} 项阻塞`} tone="warning" tip={reason} />;
}

function buildActionItems(
  build: BuildRecord | null | undefined,
  runAction: RunActionFn,
  busy: boolean,
): BuildActionItem[] {
  if (!build) return [];
  if (build.kind === "release_repackage") return [];
  const running = Boolean(busy);
  const action = (
    key: string,
    label: string,
    fn: BuildActionFn,
    permission: string,
    danger = false,
    disabled = false,
  ): BuildActionItem => ({
    key,
    label,
    permission,
    danger,
    disabled: running || disabled,
    onClick: () => {
      void runAction(build, label, fn, permission, danger);
    },
  });
  switch (build.status) {
    case "pending_approval":
      return [
        action("approve", "审批通过", approveBuild, "build.approve"),
        action("reject", "拒绝", rejectBuild, "build.reject", true),
        action("cancel", "取消", cancelBuild, "build.cancel", true),
      ];
    case "queued":
    case "running":
      return [action("cancel", "取消", cancelBuild, "build.cancel", true)];
    case "succeeded":
      return [];
    case "failed":
    case "canceled":
      return [action("retry", "重试", retryBuild, "build.retry")];
    default:
      return [];
  }
}

function buildActionContext(
  build: BuildRecord | null | undefined,
  release: Partial<ReleaseCheckResult> = {},
  releaseReady = false,
  loading = false,
): BuildActionContextInfo {
  const blocked = release.checks?.find((item) => item.status === "blocked");
  switch (build?.status) {
    case "pending_approval":
      return {
        tone: "attention",
        label: "下一步：审批",
        title: "核对锁定输入并决定是否进入队列",
        description: "审批通过后，构建会提交给调度器；拒绝与取消会保留当前构建快照和审计记录。",
      };
    case "queued":
      return {
        tone: "active",
        label: "正在等待 Runner",
        title: "构建已进入执行队列",
        description: "当前无需人工推进。可以继续查看锁定输入，必要时取消本次构建。",
      };
    case "running":
      return {
        tone: "active",
        label: "正在执行",
        title: "Runner 正在执行构建",
        description: "日志与状态由 Runner 持续回传。只有确认无需继续时才取消构建。",
      };
    case "succeeded": {
      if (build.kind === "release_repackage") {
        return { tone: "ready", label: "封包完成", title: "查看产品发布单", description: "请核对平台封包和冒烟测试结果。" };
      }
      if (loading) {
        return { tone: "active", label: "构建成功", title: "正在检查 Stable 发布门禁", description: "" };
      }
      if (releaseReady) {
        return { tone: "ready", label: "门禁通过", title: "可绑定到 Stable 发布单", description: "在产品发布单中选择目标平台，绑定此构建。" };
      }
      const qa = build.qaQualification;
      const reason = blocked ? gateReason(blocked, qa) : summaryReason(build);
      const qaBlocked = (blocked?.id ?? build.releaseCheckSummary?.firstBlockedId) === "release.qa-eligible";
      if (qaBlocked) {
        const rejected = qa?.status === "rejected";
        return {
          tone: rejected ? "blocked" : "attention",
          label: "构建成功",
          title: reason || "Stable 通道待验收",
          description: rejected ? "请先查看验收意见，处理问题后再申请复验。" : "请由测试验收人员或管理员核对测试结果，选择允许发布的通道。",
        };
      }
      return {
        tone: "attention", label: "构建成功", title: reason ? "Stable 发布门禁未通过" : "待确认 Stable 发布门禁",
        description: reason || "请查看发布门禁的检查结果。",
      };
    }
    case "failed":
      return {
        tone: "blocked",
        label: "下一步：恢复",
        title: "查看失败日志后重试",
        description: "重试会创建新的执行尝试，并继续沿用当前构建的锁定输入。",
      };
    case "canceled":
      return {
        tone: "attention",
        label: "下一步：恢复",
        title: "确认取消原因后重新排队",
        description: "重试会保留当前构建快照，并开始新的执行尝试。",
      };
    case "rejected":
      return {
        tone: "blocked",
        label: "审批已结束",
        title: "构建未进入执行队列",
        description: "查看锁定输入与审计记录；如需调整配置，请创建新的构建请求。",
      };
    default:
      return {
        tone: "neutral",
        label: "构建上下文",
        title: "查看构建状态与锁定证据",
        description: "操作可用性以服务端状态和当前角色权限为准。",
      };
  }
}

async function loadBuildDetail(id: string): Promise<BuildDetailData> {
  const [automationRuns, deliveries, graph, logs, lock, release, reproducibility] = await Promise.all([
    getBuildAutomationRuns(id),
    listNotificationDeliveries({ buildId: id, limit: 50 }),
    getBuildExecutionGraph(id),
    getBuildLogs(id),
    getBuildLock(id),
    getBuildReleaseCheck(id),
    getBuildReproducibilityReport(id),
  ]);
  return { automationRuns, deliveries, graph, logs, lock, release, reproducibility };
}

function emptyBuildDetail(): BuildDetailData {
  return {
    automationRuns: null,
    deliveries: [],
    graph: null,
    logs: [],
    lock: null,
    release: null,
    reproducibility: null,
  };
}

function when(value?: string): string {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
}

function formatBytes(value: number | string | undefined): string {
  const bytes = Number(value);
  if (!Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let size = bytes / 1024;
  let index = 0;
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index += 1;
  }
  return `${size.toFixed(size >= 10 ? 1 : 2)} ${units[index]}`;
}

function stripAnsi(value: unknown): string {
  return String(value ?? "").replace(/\x1B\[[0-?]*[ -/]*[@-~]/g, "");
}

function downloadJson(value: unknown, filename: string): void {
  const url = URL.createObjectURL(new Blob([asJson(value)], { type: "application/json" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}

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
    kind: "profiles", name: "", text: "{}",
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
    setDetailData(current => ({ ...current, release }));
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
  const dirtySubject = page === "releases" && notesDirty ? "发布说明"
    : page === "products" && manifest !== savedManifest ? "产品配置"
    : page === "overlays" && overlayDirty ? "覆盖配置" : "";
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
      if (page === "releases" && value === page) setInboxNavigation(n => n + 1);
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
        const preset = page === "create" && target && version && selectedProduct.targets?.includes(target)
          ? { target, version } : undefined;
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
    return () => { active = false; };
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
        setInboxNavigation(n => n + 1);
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
      ...(form.target === "windows"
        ? { windowsSigning: form.windowsSigning ?? windowsSigningConfigured }
        : {}),
      variables: parseObject(form.variablesText, "构建变量"),
      componentOverrides: parseObject(form.componentOverridesText, "组件覆盖"),
      componentVersions: parseObject(form.componentVersionsText, "组件版本"),
      ...(Object.keys(form.configFileOverrides || {}).length > 0
        ? { configFileOverrides: form.configFileOverrides }
        : {}),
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
      setProducts(items => items.map(item => item.id === form.productId ? { ...item, ...parsed } : item));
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
  const currentPageGroup = pageGroups.find(([, keys]) => keys.includes(navMenuKey(page)))?.[0];

  const watchingGraph = detailOpen && detailTab === "graph";
  const watched = detailOpen
    ? (detailTab === "logs" || watchingGraph ? detail : null)
    : page === "logs" ? builds.find(item => item.id === logBuildId) || builds[0] : null;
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
          setDetailData(current => ({ ...current, graph }));
        }
        if (latest.status !== watched?.status) {
          setBuilds(items => items.map(item => item.id === watchedId ? latest : item));
          setDetail(current => current?.id === watchedId ? latest : current);
          if (detailOpen && !isStreamingBuild(latest)) {
            const request = ++detailRequest.current;
            setDetailData(current => ({ ...current, release: null, logs: latest.logs ?? current.logs }));
            void loadBuildDetail(watchedId).then(data => {
              if (request === detailRequest.current) setDetailData(data);
            }).catch(error => {
              if (request === detailRequest.current) setDetailError(toErrorValue(error));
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
            <InboxBell auth={auth} enabled={authChecked && (!authEnabled || Boolean(auth.token)) && auth.role !== "runner" && !forcePasswordChange} onNavigate={openInboxTarget} />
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
                  setProducts(nextList.some(item => item.id === created.id) ? nextList : [...nextList, created]);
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
          else void changePage("releases", { product: detail.productId, q: null }).then(changed => {
            if (changed) closeDetail({ syncRoute: false });
          });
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
          setBuilds((items) => items.map((item) => item.id === updated.id ? updated : item));
          if (detailOpen && detail?.id === updated.id) await inspect(updated, { syncRoute: false, resetTab: false });
        }}
      />
      <Modal
        title={forcePasswordChange ? "强制修改密码" : "登录与认证"}
        open={authOpen || forcePasswordChange}
        closable={!forcePasswordChange}
        maskClosable={!forcePasswordChange}
        keyboard={!forcePasswordChange}
        onCancel={
          forcePasswordChange
            ? undefined
            : () => {
                setAuthModalError("");
                setAuthOpen(false);
              }
        }
        footer={null}
        destroyOnHidden
      >
        {authModalError && (
          <div style={{ marginBottom: 12 }}>
            <InlineNotice inline title={authModalError} onClose={() => setAuthModalError("")} />
          </div>
        )}
        {forcePasswordChange ? (
          <Form layout="vertical" onFinish={(values) => void submitChangePassword(values)}>
            <div style={{ marginBottom: 12 }}>
              <Text type="secondary">请先修改初始或重置密码后再继续操作。</Text>
            </div>
            <Form.Item name="currentPassword" label="当前密码" rules={[{ required: true, message: "请输入当前密码" }]}>
              <Input.Password autoComplete="current-password" />
            </Form.Item>
            <Form.Item
              name="newPassword"
              label="新密码"
              rules={[
                { required: true, message: "请输入新密码" },
                { min: 8, message: "密码长度至少 8 位" },
                { max: 72, message: "密码长度不超过 72 位" },
              ]}
            >
              <Input.Password autoComplete="new-password" />
            </Form.Item>
            <Form.Item name="confirmPassword" label="确认新密码" rules={[{ required: true, message: "请再次输入新密码" }]}>
              <Input.Password autoComplete="new-password" />
            </Form.Item>
            <Space wrap>
              <Button type="primary" htmlType="submit" loading={authSubmitting}>
                确认修改密码
              </Button>
              <Button danger disabled={authSubmitting} onClick={() => void clearAuth()}>
                退出登录
              </Button>
            </Space>
          </Form>
        ) : (
        <Tabs
          defaultActiveKey="local"
          items={[
            {
              key: "local",
              label: "内置账号登录",
              children: (
                <Form layout="vertical" onFinish={(values) => void submitLocalLogin(values)}>
                  <Form.Item name="username" label="用户名" rules={[{ required: true, message: "请输入用户名" }]}>
                    <Input autoComplete="username" placeholder="admin" />
                  </Form.Item>
                  <Form.Item name="password" label="密码" rules={[{ required: true, message: "请输入密码" }]}>
                    <Input.Password autoComplete="current-password" placeholder="请输入密码" />
                  </Form.Item>
                  <Space wrap>
                    <Button type="primary" htmlType="submit" loading={authSubmitting}>
                      登录
                    </Button>
                    {oidcLoginConfigured(oidcConfig) && (
                      <Button onClick={() => void startOIDCLogin(oidcConfig).catch((e) => setAuthModalError(errorText(toErrorValue(e) as ErrorLike)))}>
                        使用 OIDC 单点登录
                      </Button>
                    )}
                    {auth.token && (
                      <Button danger onClick={() => void clearAuth()}>
                        退出登录
                      </Button>
                    )}
                  </Space>
                </Form>
              ),
            },
            {
              key: "token",
              label: "访问令牌",
              children: (
                <Form layout="vertical" initialValues={{ role: auth.role || "operator" }} onFinish={saveAuth}>
                  <Form.Item
                    name="role"
                    label={<FieldLabel tip="界面角色仅预判按钮，服务端执行最终授权。">界面角色</FieldLabel>}
                    rules={[{ required: true }]}
                  >
                    <Select options={[...ROLE_OPTIONS]} />
                  </Form.Item>
                  <Form.Item name="token" label="访问令牌（Bearer Token）" rules={[{ required: true, message: "请输入访问令牌" }]}>
                    <Input.Password autoComplete="off" aria-label="访问令牌（Bearer Token）" placeholder="请输入 API 访问令牌" />
                  </Form.Item>
                  <Space wrap>
                    <Button type="primary" htmlType="submit">
                      保存令牌
                    </Button>
                    <Button danger disabled={!auth.token} onClick={() => void clearAuth()}>
                      清除认证
                    </Button>
                    {oidcLoginConfigured(oidcConfig) && (
                      <Button onClick={() => void startOIDCLogin(oidcConfig).catch((e) => setAuthModalError(errorText(toErrorValue(e) as ErrorLike)))}>
                        使用 OIDC 登录
                      </Button>
                    )}
                  </Space>
                </Form>
              ),
            },
            ...(auth.token && (auth.source === "local" || auth.authType === "local")
              ? [
                  {
                    key: "password",
                    label: "修改密码",
                    children: (
                      <Form layout="vertical" onFinish={(values) => void submitChangePassword(values)}>
                        <Form.Item name="currentPassword" label="当前密码" rules={[{ required: true, message: "请输入当前密码" }]}>
                          <Input.Password autoComplete="current-password" />
                        </Form.Item>
                        <Form.Item
                          name="newPassword"
                          label="新密码"
                          rules={[
                            { required: true, message: "请输入新密码" },
                            { min: 8, message: "密码长度至少 8 位" },
                            { max: 72, message: "密码长度不超过 72 位" },
                          ]}
                        >
                          <Input.Password autoComplete="new-password" />
                        </Form.Item>
                        <Form.Item name="confirmPassword" label="确认新密码" rules={[{ required: true, message: "请再次输入新密码" }]}>
                          <Input.Password autoComplete="new-password" />
                        </Form.Item>
                        <Button type="primary" htmlType="submit" loading={authSubmitting}>
                          更新密码
                        </Button>
                      </Form>
                    ),
                  },
                ]
              : []),
          ]}
        />
        )}
      </Modal>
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

export interface GuardedButtonProps extends ButtonProps {
  auth: AuthState;
  permission: string;
}

export function GuardedButton({ auth, permission, title, children, ...props }: GuardedButtonProps) {
  const allowed = can(auth, permission);
  const tip = allowed ? title : permissionDeniedTip(permission);
  return (
    <Button {...props} disabled={!allowed || props.disabled} title={tip}>
      {children}
    </Button>
  );
}

interface OverlaySectionProps {
  overlayKind: OverlayKind;
  setOverlayKind: Dispatch<SetStateAction<OverlayKind>>;
  overlayName: string;
  setOverlayName: Dispatch<SetStateAction<string>>;
  overlayText: string;
  setOverlayText: Dispatch<SetStateAction<string>>;
  overlayDirty: boolean;
  resetOverlay: (draft?: { kind: OverlayKind; name: string; text: string }) => void;
  overlays: Record<OverlayKind, OverlayRecord[]>;
  loadOverlay: (kind: OverlayKind, name: string) => Promise<boolean>;
  saveOverlay: () => Promise<boolean>;
}

interface AuditSectionProps {
  audit: AuditEvent[];
  auditFilter: AuditFilterState;
  setAuditFilter: (updater: AuditFilterState | ((current: AuditFilterState) => AuditFilterState)) => void;
  loadAudit: () => Promise<void>;
}

interface PageProps {
  page: PageKey;
  resourceRoute: URLSearchParams;
  onNotesDirty: (dirty: boolean) => void;
  inboxNavigation: number;
  products: Product[];
  product: Product | undefined;
  builds: BuildRecord[];
  allBuilds: BuildRecord[];
  buildFilter: BuildFilterKey;
  setBuildFilter: (next: string, options?: RouteSyncOptions) => void;
  runners: RunnerStatus[];
  uploads: UploadRecord[];
  form: BuildFormState;
  setForm: Dispatch<SetStateAction<BuildFormState>>;
  selectProduct: (next: Product | undefined, load?: boolean, options?: SelectProductOptions) => Promise<void>;
  onProductCreated: (created: Product) => Promise<void>;
  create: () => Promise<void>;
  inspect: (build: BuildRecord, options?: InspectOptions) => Promise<void>;
  runAction: RunActionFn;
  busy: string;
  upload: (file: File, componentId?: string, options?: UploadOptions) => Promise<boolean>;
  manifest: string;
  setManifest: Dispatch<SetStateAction<string>>;
  savedManifest: string;
  revisions: ManifestRevision[];
  saveManifest: () => Promise<boolean | undefined>;
  manifestDryRun: () => Promise<void>;
  dryRun: ManifestDryRunResult | null;
  overlay: OverlaySectionProps;
  audit: AuditSectionProps;
  auth: AuthState;
  download: (build: BuildRecord) => Promise<void>;
  changePage: (next: string, routeUpdates?: Record<string, string | number | null | undefined>) => Promise<boolean>;
  askAgent: (prompt?: string) => void;
  logBuildId: string;
  setLogBuildId: (id: string, options?: RouteSyncOptions) => void;
  windowsSigningConfigured: boolean;
}

function Page(props: PageProps) {
  const { page } = props;
  const [integrationTab, setIntegrationTab] = useState("projects");
  const releaseId = props.resourceRoute.get("release") || "";
  const productId = props.resourceRoute.get("product") || "";
  const managedProjectId = props.resourceRoute.get("managedProject") || "";
  useEffect(() => {
    if (managedProjectId) setIntegrationTab("projects");
  }, [props.resourceRoute, managedProjectId]);
  if (page === "overview") return <Overview {...props} />;
  if (page === "create") {
    return (
      <Space direction="vertical" size={12} style={{ width: "100%" }}>
        <Breadcrumb
          items={[
            {
              title: (
                <Button
                  type="link"
                  size="small"
                  icon={<ArrowLeftOutlined />}
                  style={{ padding: 0 }}
                  onClick={() => props.changePage("builds")}
                >
                  安装包构建
                </Button>
              ),
            },
            { title: "发起构建" },
          ]}
        />
        {props.resourceRoute.get("fromRelease") && <Button type="link" onClick={() => props.changePage("releases", {product:productId, release:props.resourceRoute.get("fromRelease")})}>返回发布单</Button>}
        <CreateForm {...props} />
      </Space>
    );
  }
  if (page === "builds" || page === "logs") {
    return (
      <Tabs
        destroyOnHidden
        tabBarExtraContent={<StartBuild auth={props.auth} changePage={props.changePage} />}
        activeKey={page === "logs" ? "logs" : "builds"}
        onChange={(key) => props.changePage(key)}
        items={[
          { key: "builds", label: "构建记录", children: <BuildTable {...props} /> },
          {
            key: "logs",
            label: "日志与锁定",
            children: (
              <LogsWorkspace
                builds={props.allBuilds || props.builds}
                selectedBuildId={props.logBuildId}
                onSelectBuild={props.setLogBuildId}
              />
            ),
          },
        ]}
      />
    );
  }
  if (page === "releases") return <ProductReleasePage
    onDirtyChange={props.onNotesDirty}
    onBuild={can(props.auth,"build.create") ? (release, target) => {
      const product = props.products.find(p => p.id === release.productId);
      if (!product) return;
      void props.selectProduct(product,true,{syncRoute:false,preset:{target,version:release.version,signing:release.windowsSigning}});
      props.changePage("create",{product:release.productId,target,version:release.version,fromRelease:release.id});
    } : undefined}
    onInspect={(id, channel) => {
      const build = (props.allBuilds || props.builds).find(item => item.id === id);
      if (build) void props.inspect(build, {syncRoute:false,resetTab:true,channel});
      else props.changePage("builds",{build:id});
    }}
    onDownload={can(props.auth,"download.platform") ? props.download : undefined}
    key={`${productId}:${releaseId}:${props.inboxNavigation}`} products={props.products} builds={props.allBuilds || props.builds} auth={props.auth} initialReleaseId={releaseId} initialProductId={productId} windowsSigningConfigured={props.windowsSigningConfigured} />;
  if (page === "storage" || page === "uploads" || page === "registries" || page === "repositories") {
    const asset = props.resourceRoute.get("asset");
    const settings = navMenuKey(page) === "repositories";
    const activeTab = page === "uploads" || page === "registries" ? page
      : settings ? (asset && isRepositoryTab(asset) ? asset : "input")
      : asset === "requests" || asset === "packages" ? asset : "catalog";
    return (
      <ComponentDeliveryPage
        key={navMenuKey(page)}
        canManage={can(props.auth, "storage.manage")}
        canOperate={can(props.auth, "pipeline.trigger")}
        initialTab={activeTab}
        onTabSelect={(key) => {
          if (key === "uploads" || key === "registries") {
            props.changePage(key);
          } else if (isRepositoryTab(key)) {
            props.changePage("repositories", { asset: key === "input" ? null : key });
          } else {
            props.changePage("storage", { asset: key === "catalog" ? null : key });
          }
        }}
        uploadsTab={<Uploads {...props} uploads={props.uploads.filter(u => !["final","checksum"].includes(u.kind || ""))} />}
        packagesTab={<TableCard toolbar={<Text type="secondary">候选包用于 QA 验收。正式封包来自发布单，发布状态请到产品发布查看。</Text>}>
          <Table<BuildRecord> size="small" rowKey="id" scroll={{x:700}}
            dataSource={(props.allBuilds || props.builds).filter(b => b.status === "succeeded" && (b.artifactUri || b.downloadUrl))}
            locale={{emptyText:"构建成功后的安装包会出现在这里"}}
            columns={[
              {title:"产品 / 版本", render:(_,b) => <PrimaryCell title={props.products.find(p=>p.id===b.productId)?.name || b.productId} subtitle={b.version} />},
              {title:"平台", render:(_,b) => formatTargetLabel(b.target)},
              {title:"类型", render:(_,b) => b.kind === "release_repackage" ? "正式封包" : "候选包"},
              {title:"构建时间",render:(_,b)=>when(b.createdAt)},
              {title:"操作",align:"right",render:(_,b)=><span className="vela-table-actions">
                <Button type="text" size="small" onClick={() => void props.inspect(b,{syncRoute:false,resetTab:true})}>详情</Button>
                <Button type="text" size="small" disabled={!can(props.auth,b.downloadPolicy === "restricted" ? "download.restricted" : "download.platform")} onClick={() => void props.download(b)}>下载</Button>
              </span>},
            ]} />
        </TableCard>}
        registriesTab={<OCIRegistryPage canManage={can(props.auth, "storage.manage")} />}
      />
    );
  }
  if (page === "products" || page === "overlays") {
    return <ProductsWorkbench {...props} initialSection={page === "overlays" ? "overlays" : "basics"} />;
  }
  if (page === "audit") return <Audit {...props.audit} />;
  if (page === "integrations") {
    return (
      <Tabs activeKey={integrationTab} onChange={setIntegrationTab} items={[{ key: "projects", label: "项目中心", children: <GitLabProjectHubPage key={`${managedProjectId || "list"}:${props.inboxNavigation}`} initialProjectId={managedProjectId} canManage={can(props.auth, "integration.manage")} canTrigger={can(props.auth, "pipeline.trigger")} /> }, { key: "legacy", label: "历史联动", children: <GitLabIntegrationPage
        builds={props.allBuilds || props.builds}
        canTrigger={can(props.auth, "pipeline.trigger")}
        canManage={can(props.auth, "integration.manage")}
        onOpenBuild={(build: BuildRecord | undefined, buildId: string) => {
          props.changePage("builds", { build: buildId });
          if (build) void props.inspect(build, { syncRoute: false, resetTab: true });
        }}
      /> }]} />
    );
  }
  if (page === "runners" || page === "automation" || page === "notifications") {
    return (
      <Tabs
        destroyOnHidden
        activeKey={page}
        onChange={(key) => props.changePage(key)}
        items={[
          { key: "runners", label: "Runner 节点", children: <RunnerTable runners={props.runners} builds={props.allBuilds || props.builds} inspect={props.inspect} /> },
          { key: "automation", label: "交付工作流", children: <AutomationWorkflowPage canManage={can(props.auth, "security.manage")} /> },
          { key: "notifications", label: "通知路由", children: <NotificationRoutingPage canManage={can(props.auth, "security.manage")} /> },
        ]}
      />
    );
  }
  return (
    <Tabs
      destroyOnHidden
      activeKey={page === "users" || page === "secrets" ? page : "security"}
      onChange={(key) => props.changePage(key)}
      items={[
        { key: "users", label: "用户管理", children: <UserManagementPage canManage={can(props.auth, "security.manage")} currentUsername={props.auth.username} /> },
        { key: "secrets", label: "密钥引用", children: <SecretReferencePage canManage={can(props.auth, "secret.manage")} canVerify={can(props.auth, "secret.verify")} /> },
        { key: "security", label: "认证与密钥后端", children: <SecuritySettingsPage canManage={can(props.auth, "security.manage")} /> },
      ]}
    />
  );
}

function StartBuild({ auth, changePage }: Pick<PageProps, "auth" | "changePage">) {
  return <GuardedButton auth={auth} permission="build.create" type="primary" icon={<PlusOutlined aria-hidden="true" />}
    onClick={() => changePage("create")}>发起构建</GuardedButton>;
}

function Overview({
  auth,
  products,
  builds,
  runners,
  uploads,
  inspect,
  setBuildFilter,
  allBuilds,
  changePage,
}: Pick<PageProps, "auth" | "products" | "builds" | "runners" | "uploads" | "inspect" | "setBuildFilter" | "allBuilds" | "changePage">) {
  const records = allBuilds || builds;
  const pending = records.filter((b) => b.status === "pending_approval");
  const failed = records.filter((b) => ["failed", "canceled"].includes(b.status));
  const attention = [...pending, ...failed];
  const active = records.filter((b) => ["queued", "running"].includes(b.status));
  const awaitingQA = records.filter((b) => b.status === "succeeded" && b.qaQualification?.status !== "release_eligible");
  const releaseReady = records.filter((b) => b.releaseCheckSummary?.releaseReady || b.releaseReady);
  const blocked = records.filter((b) => b.status === "succeeded" && !(b.releaseCheckSummary?.releaseReady || b.releaseReady));
  const metrics: ReadonlyArray<readonly [string, number, BuildFilterKey]> = [
    ["需要处理", attention.length, "attention"],
    ["执行中", active.length, "active"],
    ["待 QA 验收", awaitingQA.length, "preview"],
    ["具备发布资格", releaseReady.length, "releaseReady"],
    ["发布阻塞", blocked.length, "blocked"],
  ];
  const recent = [...records].sort((a, b) => (Date.parse(b.updatedAt || "") || 0) - (Date.parse(a.updatedAt || "") || 0)).slice(0, 8);
  const queue = (filter: BuildFilterKey) => {
    setBuildFilter(filter, { sync: false });
    void changePage("builds", { filter, q: null });
  };
  const columns: ColumnsType<BuildRecord> = [
    {
      title: "构建 / 产品",
      ellipsis: true,
      render: (_value, build) => {
        const productName = products.find((item) => item.id === build.productId)?.name || build.productId;
        return (
          <PrimaryCell
            title={
              <Button type="link" size="small" onClick={() => void inspect(build)} aria-label={`查看构建 ${build.id}`}>
                {build.id}
              </Button>
            }
            subtitle={`${productName} · ${build.version || "—"}`}
          />
        );
      },
    },
    { title: "状态", width: "max(104px, 15%)", render: (_value, build) => buildStatus(build) },
    {
      title: "目标 / 环境",
      responsive: ["md"],
      width: "max(150px, 18%)",
      render: (_value, build) => (
        <Space size={4}>
          <SubtleChip>{formatTargetLabel(build.target)}</SubtleChip>
          <SubtleChip tone={build.profile === "prod" ? "accent" : "default"}>{formatProfileLabel(build.profile)}</SubtleChip>
        </Space>
      ),
    },
    { title: "发布门禁", responsive: ["sm"], width: "max(126px, 16%)", render: (_value, build) => releaseGateStatus(build) },
    {
      title: "更新时间",
      dataIndex: "updatedAt",
      responsive: ["lg"],
      align: "right",
      width: "max(150px, 18%)",
      render: (value?: string) => (
        <time className="vela-num-cell" dateTime={value || undefined}>
          {when(value)}
        </time>
      ),
    },
  ];
  return (
    <div className="vela-overview">
      <DeliveryTrend records={records} products={products}>
        <section className="vela-queue-summary" aria-label="发布流水线概览">
          <header><strong>当前队列</strong><small>全部产品 · 状态可重叠</small></header>
          {metrics.map(([title, value, filter]) => (
            <Button type="text" className="vela-metric-btn" key={filter}
              data-alert={value > 0 && (filter === "attention" || filter === "blocked")}
              aria-label={`${title}：${value}，查看队列`} onClick={() => queue(filter)}>
              <span className="queue-name">{title}</span>
              <span className="queue-track" aria-hidden="true">
                <span style={{ width: (records.length ? value / records.length * 100 : 0) + "%" }} />
              </span>
              <strong>{value}</strong>
              <RightOutlined aria-hidden="true" />
            </Button>
          ))}
        </section>
      </DeliveryTrend>
      <section className="vela-recent" aria-labelledby="recent-title">
        <TableCard
          toolbar={
            <>
              <div className="vela-table-card-toolbar-meta">
                <Title level={2} id="recent-title" style={{ margin: 0, fontSize: "var(--vela-text-section)", lineHeight: "22px" }}>
                  最近构建
                </Title>
                <Text type="secondary">最近更新的 {recent.length} 条</Text>
              </div>
              <div className="vela-table-card-toolbar-actions">
                <Button type="link" size="small" onClick={() => queue("all")}>
                  全部构建
                </Button>
                <StartBuild auth={auth} changePage={changePage} />
              </div>
            </>
          }
        >
          <Table<BuildRecord>
            size="small"
            rowKey="id"
            tableLayout="fixed"
            dataSource={recent}
            columns={columns}
            pagination={false}
            locale={{
              emptyText: (
                <Empty description="还没有构建记录，选择产品后发起第一次候选构建。" image={Empty.PRESENTED_IMAGE_SIMPLE} />
              ),
            }}
          />
        </TableCard>
      </section>
      <nav className="vela-resource-links" aria-label="平台资源">
        <span>平台资源</span>
        <Button type="text" size="small" onClick={() => changePage("products")}>
          产品定义 <strong>{products.length}</strong>
        </Button>
        <Button type="text" size="small" onClick={() => changePage("runners")}>
          Runner <strong>{runners.length}</strong>
        </Button>
        <Button type="text" size="small" onClick={() => changePage("uploads")}>
          上传制品 <strong>{uploads.length}</strong>
        </Button>
        <Button type="text" size="small" onClick={() => queue("all")}>
          构建记录 <strong>{records.length}</strong>
        </Button>
      </nav>
    </div>
  );
}

function parseDraftObject<T = Record<string, unknown>>(text: string): T {
  try {
    const value: unknown = JSON.parse(text || "{}");
    return (value && !Array.isArray(value) && typeof value === "object" ? value : {}) as T;
  } catch {
    return {} as T;
  }
}

function resolveWorkloadText(value: string | undefined, form: BuildFormState): string {
  return String(value || "")
    .replaceAll("{{installDir}}", form.installDir || "{installDir}")
    .replaceAll("{{version}}", form.version || "{version}")
    .replaceAll("{{profile}}", form.profile || "{profile}")
    .replaceAll("{{customer.name}}", form.customerName || form.customer || "{customer}")
    .replaceAll("{{ports.web}}", form.webPort || "{port}");
}

function componentSourceLabel(source?: ComponentSource): string {
  const labels: Record<string, string> = {
    managed: "平台托管来源",
    "artifact-repository": "制品仓库",
    "gitlab-package": "GitLab Package",
    "gitlab-job-artifact": "GitLab Job Artifact",
    "gitlab-container-image": "GitLab Container Image",
    "oci-image": "OCI 镜像",
    "manual-upload": "上传文件",
    "fixed-url": "固定链接",
    "previous-build": "历史构建",
  };
  return (source?.kind && labels[source.kind]) || "产品默认";
}

function CreateForm({
  uploads,
  form,
  setForm,
  products,
  product,
  selectProduct,
  upload,
  create,
  auth,
  busy,
  windowsSigningConfigured,
}: Pick<PageProps, "uploads" | "form" | "setForm" | "products" | "product" | "selectProduct" | "upload" | "create" | "auth" | "busy" | "windowsSigningConfigured">) {
  const [step, setStep] = useState(0);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [stepError, setStepError] = useState("");
  const [resolvedConfigFiles, setResolvedConfigFiles] = useState<ResolvedConfigFile[]>([]);
  const [configOverrideDrawer, setConfigOverrideDrawer] = useState<{ open: boolean; isNew: boolean; path: string; content: string }>({
    open: false,
    isNew: false,
    path: "",
    content: "",
  });

  useEffect(() => {
    if (step !== 1 || !form.productId) return;
    let active = true;
    void listProductConfigFiles(form.productId, {
      resolve: true,
      target: form.target,
      profile: form.profile,
      customer: form.customer || undefined,
    })
      .then((resp) => {
        if (active) setResolvedConfigFiles(resp.resolved || []);
      })
      .catch(() => {
        if (active) setResolvedConfigFiles([]);
      });
    return () => {
      active = false;
    };
  }, [step, form.productId, form.target, form.profile, form.customer]);
  const patch = <K extends keyof BuildFormState>(key: K, value: BuildFormState[K]) =>
    setForm((current) => ({ ...current, [key]: value }));
  const components = (product?.components || []).filter((item) => !item.targets?.length || item.targets.includes(form.target));
  const workloads = (product?.workloads || []).filter(item =>
    !(form.target === "windows" && item.runtime === "systemd") &&
    (!item.component || !product?.components?.some(c => c.id === item.component) || components.some(c => c.id === item.component)));
  const [expanded, setExpanded] = useState<string[]>([]);
  const [runtimeOpen, setRuntimeOpen] = useState(false);
  const [servicesOpen, setServicesOpen] = useState(false);
  useEffect(() => {
    setExpanded([]);
    setStepError("");
  }, [form.productId, form.target]);
  const overrides = useMemo(() => parseDraftObject<Record<string, ComponentSource>>(form.componentOverridesText), [form.componentOverridesText]);
  const componentVersions = useMemo(() => parseDraftObject<Record<string, string>>(form.componentVersionsText), [form.componentVersionsText]);
  const variablesInspection = useMemo(() => inspectJson(form.variablesText), [form.variablesText]);
  const overridesInspection = useMemo(() => inspectJson(form.componentOverridesText), [form.componentOverridesText]);
  const componentVersionsInspection = useMemo(() => inspectJson(form.componentVersionsText), [form.componentVersionsText]);
  const advancedReady = variablesInspection.valid && overridesInspection.valid && componentVersionsInspection.valid;
  const enabledWorkloads = workloads.filter(
    (workload) => workload.enabled !== false && (!workload.module || form.modules?.[workload.module] !== false),
  );
  const overrideCount = Object.keys(overrides).length;
  const targetReady = Boolean(form.productId && form.target && form.profile && form.version);
  const sourceReady = (component: ProductComponent) => {
    const source: ComponentSource = overrides[component.id] || component.source || {};
    if (!component.required) return true;
    if (source.kind === "manual-upload") return Boolean(source.uploadId || source.uri);
    if (source.kind === "fixed-url") return Boolean(source.url || source.uri);
    if (source.kind === "previous-build") return Boolean(source.uri);
    if (source.kind === "managed") return Boolean(source.sourceRef);
    if (source.kind === "component-version") return Boolean(source.sourceRef && (componentVersions[component.id] || component.version));
    if (source.kind === "artifact-repository") return Boolean(source.path || source.uri);
    if (source.kind === "gitlab-package") {
      return Boolean(source.providerId && source.project && source.packageName && source.packageVersion && source.file);
    }
    if (source.kind === "gitlab-job-artifact") {
      return Boolean(source.providerId && source.project && source.commitSha && source.pipelineId && source.jobId && source.artifactPath);
    }
    if (source.kind === "oci-image") return Boolean(source.providerId && source.imageRepository && (source.tag || source.digest) && source.platform && source.deliveryMode);
    if (source.kind === "gitlab-container-image") {
      return Boolean(
        source.providerId &&
          source.project &&
          source.registryRepositoryId &&
          source.imageRepository &&
          (source.tag || source.digest) &&
          source.platform &&
          source.deliveryMode,
      );
    }
    return false;
  };
  const componentsReady = components.every(sourceReady);
  const workloadsReady = workloads.length === 0 || enabledWorkloads.length > 0;
  const port = Number(form.webPort);
  const runtimeReady = Boolean(form.installDir && Number.isInteger(port) && port > 0 && port <= 65535);
  const stepReady = [targetReady, componentsReady && workloadsReady && runtimeReady, targetReady && componentsReady && workloadsReady && runtimeReady && advancedReady][step];
  const sourceModes = [
    { label: "组件目录版本", value: "component-version" },
    { label: "产品默认", value: "manifest" },
    { label: "上传文件", value: "manual-upload" },
    { label: "固定链接", value: "fixed-url" },
    { label: "GitLab Package", value: "gitlab-package" },
    { label: "GitLab Job Artifact", value: "gitlab-job-artifact" },
    { label: "OCI 镜像", value: "oci-image" },
    { label: "GitLab Image", value: "gitlab-container-image" },
    { label: "仓库路径", value: "artifact-repository" },
    { label: "历史构建", value: "previous-build" },
  ];
  const updateOverride = (id: string, next: ComponentSource | null) => {
    const value = { ...overrides };
    if (!next) delete value[id];
    else value[id] = next;
    patch("componentOverridesText", asJson(value));
  };
  const updateComponentVersion = (id: string, version: string) => {
    const value = { ...componentVersions };
    if (!version) delete value[id];
    else value[id] = version;
    patch("componentVersionsText", asJson(value));
  };
  const changeSourceMode = (component: ProductComponent, kind: string) => {
    if (kind === "manifest") {
      updateOverride(component.id, null);
      return;
    }
    const previous = overrides[component.id];
    if (previous?.kind === kind) return;
    const base = component.source?.kind === kind ? component.source : {};
    updateOverride(component.id, { ...base, kind });
  };
  const changeTarget = (target: string) => {
    const targetConfig = product?.targetConfig?.[target] || {};
    setForm((current) => ({ ...current, target, installDir: targetConfig.installDir || current.installDir }));
  };
  const toggleModule = (module: string, enabled: boolean) => patch("modules", { ...form.modules, [module]: enabled });
  const nextStep = () => {
    if (!stepReady) {
      if (!runtimeReady) setRuntimeOpen(true);
      if (!workloadsReady) setServicesOpen(true);
      setStepError(!targetReady ? "请选择完整的产品、目标平台、目标环境和版本。"
        : !componentsReady ? "必需组件还没有可解析的来源。"
        : !workloadsReady ? "至少需要启用一个可执行工作负载。"
        : "请填写安装目录，并使用 1–65535 范围内的 Web 端口。");
      return;
    }
    setStepError("");
    setStep((current) => Math.min(current + 1, 2));
  };
  const sourceEditor = (component: ProductComponent) => {
    const override = overrides[component.id];
    const source: ComponentSource = override || component.source || {};
    const mode = override ? override.kind : "manifest";
    const setSource = (next: ComponentSource) => updateOverride(component.id, { ...source, ...next });
    let editor: ReactNode = (
      <div className="vela-source-default">
        <CheckCircleOutlined />
        <div>
          <Text strong>{componentSourceLabel(component.source)}</Text>
          <Text type="secondary">
            {component.source?.sourceRef ||
              component.source?.path ||
              component.source?.url ||
              component.source?.uri ||
              "由产品配置在服务端解析"}
          </Text>
        </div>
      </div>
    );
    if (mode === "manual-upload" || (mode === "manifest" && source.kind === "manual-upload" && !source.uploadId && !source.uri)) {
      const available = uploads.filter(record =>
        record.id && record.uri && !record.buildId && !["final", "checksum"].includes(record.kind || "") &&
        record.retentionStatus !== "expired" && (!record.expiresAt || Date.parse(record.expiresAt) > Date.now()) &&
        (!record.metadata?.productId || record.metadata.productId === form.productId) &&
        can(auth, record.downloadPolicy === "restricted" ? "download.restricted" : "download.platform")
      );
      editor = (
        <>
          <Form.Item label="已上传制品" htmlFor={`existing-upload-${component.id}`}>
            <Select
              id={`existing-upload-${component.id}`}
              showSearch allowClear optionFilterProp="label"
              placeholder="按文件名或上传 ID 搜索"
              notFoundContent="暂无可用制品"
              value={source.uploadId || undefined}
              options={available.map(record => ({ value: record.id, label: `${record.fileName || record.name || "文件"} · ${record.id}` }))}
              onChange={id => {
                const record = available.find(item => item.id === id);
                updateOverride(component.id, record
                  ? { kind: "manual-upload", uploadId: record.id, uri: record.uri }
                  : { kind: "manual-upload" });
              }}
            />
          </Form.Item>
          <Upload.Dragger
            className="vela-component-upload"
            accept={(source.accept || component.source?.accept || []).join(",")}
            showUploadList={false}
            beforeUpload={async file => { await upload(file, component.id); return false; }}
          >
            <InboxOutlined />
            <p>拖入文件或点击上传</p>
            <Text type="secondary">{source.uploadId ? `已关联 ${source.uploadId}` : "上传后自动选为当前组件的构建输入"}</Text>
          </Upload.Dragger>
        </>
      );
    }
    if (mode === "fixed-url") {
      editor = (
        <Form.Item label={<FieldLabel tip="后端会下载该链接、计算 SHA-256 并写入构建快照。不要把带凭据的临时签名放入长期配置。">下载链接</FieldLabel>}>
          <Input
            prefix={<LinkOutlined />}
            placeholder="https://downloads.example.com/component.tar.gz"
            value={source.url || ""}
            onChange={(event) => setSource({ kind: "fixed-url", url: event.target.value })}
          />
        </Form.Item>
      );
    }
    if (mode === "artifact-repository") {
      editor = (
        <div className="vela-source-grid">
          <Form.Item label="仓库">
            <Input
              prefix={<DatabaseOutlined />}
              placeholder="s3、具体 bucket 或兼容的 gitlab 路径"
              value={source.repository || ""}
              onChange={(event) => setSource({ kind: "artifact-repository", repository: event.target.value })}
            />
          </Form.Item>
          <Form.Item label="精确包路径">
            <Input
              placeholder="artifact/Publish/app/main/{{version}}/app.tar.gz"
              value={source.path || ""}
              onChange={(event) => setSource({ kind: "artifact-repository", path: event.target.value })}
            />
          </Form.Item>
        </div>
      );
    }
    if (mode === "component-version") {
      editor = <Form.Item required label="组件目录版本 ID"><Input aria-label={`${component.id} 目录版本 ID`} value={source.sourceRef || ""} placeholder="组件目录中已验证版本的 ID" onChange={(event) => setSource({ kind: "component-version", sourceRef: event.target.value })} /></Form.Item>;
    }
    if (mode === "gitlab-package") {
      editor = (
        <GitLabPackageSourceEditor
          value={source}
          version={componentVersions[component.id] || component.version || form.version}
          onChange={setSource}
        />
      );
    }
    if (mode === "gitlab-job-artifact") {
      editor = (
        <GitLabJobArtifactSourceEditor
          value={source}
          version={componentVersions[component.id] || component.version || form.version}
          onChange={setSource}
        />
      );
    }
    if (mode === "gitlab-container-image") {
      editor = (
        <GitLabContainerImageSourceEditor
          value={source}
          version={componentVersions[component.id] || component.version || form.version}
          onChange={setSource}
        />
      );
    }
    if (mode === "oci-image") {
      editor = <OCIImageSourceEditor value={source} version={componentVersions[component.id] || component.version || form.version} onChange={(next) => updateOverride(component.id, next)} />;
    }
    if (mode === "previous-build") {
      editor = (
        <Form.Item label={<FieldLabel tip="填写已批准的历史构建制品地址；服务端仍会重新解析和校验。">历史制品地址</FieldLabel>}>
          <Input
            prefix={<HistoryOutlined />}
            placeholder="artifact://builds/build-123/output"
            value={source.uri || ""}
            onChange={(event) => setSource({ kind: "previous-build", uri: event.target.value })}
          />
        </Form.Item>
      );
    }
    return (
      <>
        <div className="component-source-header">
          <Form.Item label="来源" htmlFor={`source-${component.id}`}>
            <Select
              id={`source-${component.id}`}
              aria-label={`${component.id} 来源`}
              value={mode}
              onChange={(value) => changeSourceMode(component, value)}
              options={sourceModes}
            />
          </Form.Item>
          <Form.Item label={<FieldLabel tip="组件版本独立于产品版本；留空时按产品配置默认值和产品版本回退。">组件版本</FieldLabel>}>
            <Input
              aria-label={`${component.id} 组件版本`}
              placeholder={component.version || form.version || "例如 1.8.0"}
              value={componentVersions[component.id] || ""}
              onChange={(event) => updateComponentVersion(component.id, event.target.value)}
            />
          </Form.Item>
        </div>
        {editor}
      </>
    );
  };

  const targetPanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>选择交付目标</Title>
          <Text type="secondary">产品定义决定目标平台、目标环境、组件目录与打包模板。</Text>
        </div>
        <Tag className="candidate-label">候选构建</Tag>
      </div>
      <Form.Item htmlFor="vela-product-select" label={<FieldLabel tip="切换产品会重新加载产品配置默认值，并清理不兼容的组件覆盖。">产品</FieldLabel>}>
        <Select
          id="vela-product-select"
          size="large"
          value={form.productId || undefined}
          placeholder="选择产品定义"
          options={products.map((item) => ({ value: item.id, label: item.name || item.id, title: item.description }))}
          onChange={(id) => void selectProduct(products.find((item) => item.id === id))}
        />
      </Form.Item>
      <div className="vela-form-grid">
        <Form.Item className="is-wide" label={<FieldLabel tip="目标平台会改变安装目录、模板和 Runner 调度约束。">目标平台</FieldLabel>}>
          <Radio.Group
            className="vela-target-choice"
            optionType="button"
            buttonStyle="solid"
            value={form.target}
            onChange={(event) => changeTarget(String(event.target.value))}
            options={(product?.targets || []).map((value) => ({
              value,
              label: value === "windows" ? "Windows 安装包" : value === "linux" ? "Linux 安装包" : formatTargetLabel(value),
            }))}
          />
        </Form.Item>
        <Form.Item htmlFor="vela-profile-select" label={<FieldLabel tip="环境配置在目标平台之后合并，本次请求参数仍拥有更高优先级。">目标环境</FieldLabel>}>
          <Select
            id="vela-profile-select"
            value={form.profile}
            options={(product?.profiles || []).map((value) => ({ value, label: formatProfileLabel(value, true) }))}
            onChange={(value) => patch("profile", value)}
          />
        </Form.Item>
        <Form.Item label={<FieldLabel tip="填写后会合并同名客户覆盖配置；留空表示不应用客户覆盖。">客户标识</FieldLabel>}>
          <Input placeholder="可选，例如 city-bank" value={form.customer} onChange={(event) => patch("customer", event.target.value)} />
        </Form.Item>
        <Form.Item className="is-wide" label={<FieldLabel tip="latest 仅可用于临时调试构建；绑定产品发布单要求固定版本。">构建版本</FieldLabel>}>
          <Input
            list="vela-version-options"
            value={form.version}
            onChange={(event) => patch("version", event.target.value)}
            placeholder="例如 1.4.2 或 latest"
          />
          <datalist id="vela-version-options">
            {(product?.versions || []).map((value) => (
              <option key={value} value={value} />
            ))}
          </datalist>
        </Form.Item>
        {form.target === "windows" && (
          <Form.Item
            className="is-wide"
            label={<FieldLabel tip="可选开关：开启后将调用服务端 WINDOWS_SIGNING_CMD 执行代码签名；未配置签名命令时开启会被服务端拦截，跳过签名仍可正常构建。">Windows 代码签名</FieldLabel>}
          >
            <Space wrap align="center">
              <Switch
                aria-label="Windows 代码签名"
                checked={form.windowsSigning ?? windowsSigningConfigured}
                onChange={(checked) => patch("windowsSigning", checked)}
              />
              <Text type="secondary">
                {(form.windowsSigning ?? windowsSigningConfigured)
                  ? windowsSigningConfigured
                    ? "本次构建将执行代码签名（服务端已配置签名命令）"
                    : "当前服务端尚未配置签名命令（WINDOWS_SIGNING_CMD），提交时将被拦截"
                  : "本次构建将跳过代码签名，并在制品证据中标记为未签名"}
              </Text>
            </Space>
          </Form.Item>
        )}
      </div>
    </section>
  );

  const componentsPanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>组件与配置</Title>
          <Text type="secondary">沿用产品配置。更换来源、版本或文件仅影响本次构建。</Text>
        </div>
        <Tag>{overrideCount} 个覆盖</Tag>
      </div>
      {components.length ? (
        <div className="vela-component-studio">
          {components.map((component) => {
            const source = overrides[component.id] || component.source || {};
            const mode = overrides[component.id] ? source.kind || "manifest" : "manifest";
            const requiredInput = !sourceReady(component);
            const open = expanded.includes(component.id) || requiredInput;
            return (
              <article
                className={`vela-component-editor ${sourceReady(component) ? "is-ready" : "has-error"} ${mode === "manifest" ? "is-default-source" : "has-override"}`}
                key={component.id}
              >
                <div className="vela-component-heading">
                  <div className="vela-component-identity">
                    <div>
                      <div className="vela-component-title">
                        <Text strong>{component.id}</Text>
                        <span className={component.required ? "is-required" : "is-optional"}>{component.required ? "必需" : "可选"}</span>
                      </div>
                      <Text type="secondary">{component.type || "artifact"}</Text>
                    </div>
                  </div>
                  <span className="component-version">{componentVersions[component.id] || component.version || form.version}</span>
                  <span>{componentSourceLabel(source)}</span>
                  <span className={requiredInput ? "source-missing" : ""}>{requiredInput ? "缺少输入" : mode !== "manifest" ? "已更换" : "沿用默认"}</span>
                  <Button size="small" type="link" aria-expanded={open} disabled={requiredInput}
                    onClick={() => setExpanded(list => open ? list.filter(id => id !== component.id) : [...list, component.id])}>
                    {requiredInput ? "待补充" : open ? "收起" : "更换"}
                  </Button>
                </div>
                {open && <div className="component-edit-fields">
                  <div className="vela-component-source">{sourceEditor(component)}</div>
                </div>}
              </article>
            );
          })}
        </div>
      ) : (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="该产品没有外部组件；可直接进入工作负载配置" />
      )}
    </section>
  );

  const workloadsPanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>编排工作负载</Title>
          <Text type="secondary">工作负载结构来自产品配置；模块开关决定哪些服务进入最终构建快照。</Text>
        </div>
        <Tag color={workloadsReady ? "success" : "warning"}>
          {enabledWorkloads.length} / {workloads.length} 启用
        </Tag>
      </div>
      <ContextNote title="这里配置的是解析结果">
        页面通过模块、变量和运行配置预览服务端将解析出的 Docker / systemd 工作负载。
      </ContextNote>
      {workloads.length ? (
        <div className="vela-workload-map">
          {workloads.map((workload) => {
            const moduleName = workload.module || "";
            const enabled = workload.enabled !== false && (!moduleName || form.modules?.[moduleName] !== false);
            const isSystemd = workload.runtime === "systemd";
            const primary = isSystemd
              ? resolveWorkloadText(workload.systemd?.execStart, form)
              : resolveWorkloadText(workload.docker?.image, form);
            const secondary = isSystemd
              ? workload.systemd?.unitName
              : (workload.docker?.ports || []).map((value) => resolveWorkloadText(value, form)).join(", ");
            return (
              <article className={`vela-workload-node ${enabled ? "is-enabled" : "is-disabled"}`} key={workload.id}>
                <div className="vela-workload-copy">
                  <div>
                    <Space size={7}>
                      <Text strong>{workload.id}</Text>
                      <Tag>{formatRuntimeLabel(workload.runtime)}</Tag>
                    </Space>
                    <Text type="secondary">
                      组件 {workload.component} / 模块 {workload.module}
                    </Text>
                  </div>
                  <code>{primary || "运行入口由服务端模板生成"}</code>
                  {secondary && <Text type="secondary">{secondary}</Text>}
                </div>
                <div className="vela-workload-switch">
                  <Switch
                    checked={enabled}
                    onChange={(checked) => moduleName && toggleModule(moduleName, checked)}
                    aria-label={`${enabled ? "停用" : "启用"} ${workload.id}`}
                  />
                  <Text type="secondary">{enabled ? "纳入构建快照" : "本次不部署"}</Text>
                </div>
              </article>
            );
          })}
        </div>
      ) : (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="产品配置没有工作负载；构建只生成安装制品" />
      )}
    </section>
  );

  const runtimePanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>运行与安装参数</Title>
          <Text type="secondary">这些参数将作为本次构建覆盖配置，并参与工作负载模板渲染。</Text>
        </div>

      </div>
      <div className="vela-form-grid">
        <Form.Item label={<FieldLabel tip="随目标平台自动切换，可在本次构建覆盖。">安装目录</FieldLabel>}>
          <Input value={form.installDir} onChange={(event) => patch("installDir", event.target.value)} />
        </Form.Item>
        <Form.Item label={<FieldLabel tip="进入 ports.web，并替换 Workload 中的 {{ports.web}}。">Web 端口</FieldLabel>}>
          <Input type="number" min={1} max={65535} value={form.webPort} onChange={(event) => patch("webPort", event.target.value)} />
        </Form.Item>
        <Form.Item label="服务版本">
          <Input value={form.serviceVersion} onChange={(event) => patch("serviceVersion", event.target.value)} />
        </Form.Item>
        <Form.Item label="客户显示名称">
          <Input value={form.customerName} onChange={(event) => patch("customerName", event.target.value)} />
        </Form.Item>
        <Form.Item label="许可类型">
          <Select
            value={form.license}
            onChange={(value) => patch("license", value)}
            options={[
              { value: "community", label: "社区版（Community）" },
              { value: "enterprise", label: "企业版（Enterprise）" },
              { value: "trial", label: "试用版（Trial）" },
            ]}
          />
        </Form.Item>
        <Form.Item label={<FieldLabel tip="这里只提交策略名称，密码和密钥明文不得进入构建请求。">密码策略</FieldLabel>}>
          <Select
            value={form.passwordPolicy}
            onChange={(value) => patch("passwordPolicy", value)}
            options={[
              { value: "strong", label: "高强度（Strong）" },
              { value: "generated", label: "自动生成（Generated）" },
              { value: "external-secret", label: "外部密钥（External Secret）" },
            ]}
          />
        </Form.Item>
      </div>
      <div style={{ marginTop: 18 }}>
        <TableCard
          toolbar={
            <>
              <div className="vela-table-card-toolbar-meta">
                <Text strong>配置文件（本次构建可临时覆盖）</Text>
                <Text type="secondary">
                  {Object.keys(form.configFileOverrides || {}).length > 0
                    ? `已覆盖 ${Object.keys(form.configFileOverrides || {}).length} 份（仅对本次构建生效）`
                    : "默认继承产品/环境/客户配置"}
                </Text>
              </div>
              <div className="vela-table-card-toolbar-actions">
                <Button
                  size="small"
                  icon={<PlusOutlined aria-hidden="true" />}
                  onClick={() => setConfigOverrideDrawer({ open: true, isNew: true, path: "", content: "" })}
                >
                  新增临时配置文件
                </Button>
              </div>
            </>
          }
        >
          <Table<{ path: string; base?: ResolvedConfigFile; overridden: boolean }>
            size="small"
            rowKey="path"
            pagination={false}
            locale={{ emptyText: "当前无继承配置文件；可点击右上角新增本次构建临时配置文件。" }}
            dataSource={Array.from(
              new Set([
                ...resolvedConfigFiles.map((item) => item.path),
                ...Object.keys(form.configFileOverrides || {}),
              ]),
            )
              .sort()
              .map((filePath) => ({
                path: filePath,
                base: resolvedConfigFiles.find((item) => item.path === filePath),
                overridden: Object.prototype.hasOwnProperty.call(form.configFileOverrides || {}, filePath),
              }))}
            columns={[
              {
                title: "文件路径",
                dataIndex: "path",
                render: (filePath: string, row) => (
                  <PrimaryCell
                    title={<MonoText>{filePath}</MonoText>}
                    subtitle={row.overridden ? "本次构建临时覆盖" : row.base ? `继承自 ${row.base.sourceScope}` : "默认"}
                  />
                ),
              },
              {
                title: "状态",
                width: 132,
                render: (_, row) =>
                  row.overridden ? (
                    <StatusDot label="本次构建覆盖" tone="info" />
                  ) : (
                    <StatusDot label="继承配置" tone="default" />
                  ),
              },
              {
                title: "操作",
                align: "right",
                width: 148,
                render: (_, row) => (
                  <span className="vela-table-actions">
                    <Button
                      type="text"
                      size="small"
                      onClick={() =>
                        setConfigOverrideDrawer({
                          open: true,
                          isNew: false,
                          path: row.path,
                          content: row.overridden ? form.configFileOverrides[row.path] : row.base?.content || "",
                        })
                      }
                    >
                      {row.overridden ? "编辑覆盖" : "临时覆盖"}
                    </Button>
                    {row.overridden && (
                      <Button
                        type="text"
                        size="small"
                        danger
                        onClick={() => {
                          const next = { ...(form.configFileOverrides || {}) };
                          delete next[row.path];
                          patch("configFileOverrides", next);
                        }}
                      >
                        撤销
                      </Button>
                    )}
                  </span>
                ),
              },
            ]}
          />
        </TableCard>
      </div>
      <Drawer
        title={configOverrideDrawer.isNew ? "新增本次构建临时配置文件" : `本次构建临时覆盖 · ${configOverrideDrawer.path}`}
        open={configOverrideDrawer.open}
        onClose={() => setConfigOverrideDrawer((prev) => ({ ...prev, open: false }))}
        width={620}
        destroyOnHidden
        extra={
          <Space>
            <Button onClick={() => setConfigOverrideDrawer((prev) => ({ ...prev, open: false }))}>取消</Button>
            <Button
              type="primary"
              disabled={!configOverrideDrawer.path.trim()}
              onClick={() => {
                const targetPath = configOverrideDrawer.path.trim();
                patch("configFileOverrides", {
                  ...(form.configFileOverrides || {}),
                  [targetPath]: configOverrideDrawer.content,
                });
                setConfigOverrideDrawer((prev) => ({ ...prev, open: false }));
              }}
            >
              应用到本次构建
            </Button>
          </Space>
        }
      >
        <Form component="div" layout="vertical">
          <Form.Item label="包内相对路径" required extra="例如 conf/app.yaml；仅影响本次构建快照，不会改写产品/客户持久配置。">
            <Input
              aria-label="临时配置文件路径"
              disabled={!configOverrideDrawer.isNew}
              placeholder="例如 conf/db.conf"
              value={configOverrideDrawer.path}
              onChange={(event) => setConfigOverrideDrawer((prev) => ({ ...prev, path: event.target.value }))}
            />
          </Form.Item>
          <Form.Item label="配置文件正文（支持 {{变量}} 与 secret:<name> 引用）">
            <Input.TextArea
              aria-label="临时配置文件正文"
              rows={14}
              style={{ fontFamily: "var(--vela-font-mono)" }}
              value={configOverrideDrawer.content}
              onChange={(event) => setConfigOverrideDrawer((prev) => ({ ...prev, content: event.target.value }))}
            />
          </Form.Item>
        </Form>
      </Drawer>
    </section>
  );

  const preflightChecks: ReadonlyArray<readonly [boolean, string]> = [
    [targetReady, "目标与版本完整"],
    [componentsReady, "必需组件来源可解析"],
    [workloadsReady, "工作负载编排有效"],
    [runtimeReady, "运行参数有效"],
    [advancedReady, "高级 JSON 语法有效"],
  ];

  const selectedUpload = (source?: ComponentSource) => {
    if (!source?.uploadId) return "";
    const file = uploads.find(item => item.id === source.uploadId);
    return [file?.fileName || file?.name, source.uploadId].filter(Boolean).join(" · ");
  };
  const confirmPanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>检查并发起构建</Title>
          <Text type="secondary">提交后将锁定组件和配置，生成用于 QA 验收的候选包。</Text>
        </div>

      </div>
      <div className="vela-review-grid">
        <div>
          <Text type="secondary">交付目标</Text>
          <strong>{product?.name || form.productId}</strong>
          <span>
            {formatTargetLabel(form.target)} / {formatProfileLabel(form.profile)} / {form.version}
          </span>
        </div>
        <div>
          <Text type="secondary">组件来源</Text>
          <strong>{components.length} 个组件</strong>
          <span>{overrideCount ? `${overrideCount} 个使用本次覆盖` : "全部使用产品配置默认来源"}</span>
        </div>
        <div>
          <Text type="secondary">工作负载</Text>
          <strong>{enabledWorkloads.length} 个启用</strong>
          <span>{enabledWorkloads.map((item) => item.id).join("、") || "无运行服务"}</span>
        </div>
        <div>
          <Text type="secondary">运行参数</Text>
          <strong>{form.installDir}</strong>
          <span>
            Web {form.webPort} / {form.license}
          </span>
        </div>
      </div>
      <div className="delivery-diff">
        <strong>本次调整</strong>
        {components.filter(c => overrides[c.id] || componentVersions[c.id]).map(c =>
          <div key={c.id}>
            {c.id} · {componentSourceLabel(overrides[c.id] || c.source)} · {componentVersions[c.id] || c.version || form.version}
            {overrides[c.id]?.uploadId && <div><Text type="secondary">{selectedUpload(overrides[c.id])}</Text></div>}
          </div>)}
        {Object.keys(form.configFileOverrides || {}).map(path => <div key={path}>配置文件 · {path}</div>)}
        {!overrideCount && !Object.keys(componentVersions).length && !Object.keys(form.configFileOverrides || {}).length &&
          <span> 组件和配置文件沿用默认值</span>}
      </div>
      {preflightChecks.every(([ok]) => ok)
        ? <StatusDot tone="success" label="构建输入检查通过" />
        : preflightChecks.filter(([ok]) => !ok).map(([, label]) => <div key={label}><StatusDot tone="warning" label={"请检查：" + label} /></div>)}
      <Space wrap style={{ marginTop: 12 }}>
        <Tag color={product?.candidateApprovalRequired ? "warning" : "processing"}>
          {product?.candidateApprovalRequired ? "提交后等待候选审批" : "提交后自动排队"}
        </Tag>
        <Text type="secondary">
          {product?.candidateApprovalRequired ? "构建快照生成后等待审批" : "构建快照生成后自动入队，正式发布在产品发布单完成"}
        </Text>
      </Space>
    </section>
  );

  const configuration = <>
    {componentsPanel}
    {workloads.length > 0 && <div className="delivery-disclosure">
      <Button type="text" aria-expanded={servicesOpen} onClick={() => setServicesOpen(!servicesOpen)}>
        {servicesOpen ? "收起" : "调整"}工作负载 · 已启用 {enabledWorkloads.length} / {workloads.length}
      </Button>
      {servicesOpen && workloadsPanel}
    </div>}
    <div className="delivery-disclosure">
      <Button type="text" aria-expanded={runtimeOpen} onClick={() => setRuntimeOpen(!runtimeOpen)}>
        {runtimeOpen ? "收起" : "调整"}安装参数与配置文件 · {form.installDir || "请填写安装目录"}
      </Button>
      {runtimeOpen && runtimePanel}
    </div>
  </>;
  const panels = [targetPanel, configuration, confirmPanel];
  const stepItems = ["构建目标", "组件与配置", "确认构建"].map((title, index) => ({ title, disabled: index > step }));

  return (
    <div className="vela-create-workspace">
      <Form layout="vertical" className="vela-create-form">
        <Steps
          className="vela-create-steps"
          size="small"
          responsive={false}
          current={step}
          items={stepItems}
          onChange={(next) => {
            if (next < step) {
              setStepError("");
              setStep(next);
            }
          }}
        />
        <div key={step} className="vela-form-step flow-panel">{panels[step]}</div>
        {stepError && <InlineNotice inline tone="warning" title={stepError} />}
        <div className="vela-step-tools">
          <Space wrap>
            <Button
              disabled={step === 0}
              onClick={() => {
                setStepError("");
                setStep(step - 1);
              }}
            >
              上一步
            </Button>
            <Button onClick={() => setAdvancedOpen(true)}>查看高级 JSON</Button>
          </Space>
          <Space wrap>
            {step < 2 && (
              <Button type="primary" onClick={nextStep}>
                下一步
              </Button>
            )}
            {step === 2 && (
              <GuardedButton
                auth={auth}
                permission="build.create"
                title="发起候选构建"
                type="primary"
                loading={busy === "create"}
                disabled={!stepReady}
                onClick={() => void create()}
              >
                发起候选构建
              </GuardedButton>
            )}
          </Space>
        </div>
        <Drawer title="高级构建输入" open={advancedOpen} onClose={() => setAdvancedOpen(false)} width="min(680px, 100vw)">
          <InlineNotice inline tone="warning" title="高级输入会参与服务端合并，请勿填写凭据" />
          <Form.Item label={<FieldLabel tip="必须是 JSON 对象。">构建变量 JSON</FieldLabel>}>
            <JsonEditor label="构建变量 JSON" rows={9} value={form.variablesText} onChange={(value) => patch("variablesText", value)} />
          </Form.Item>
          <Form.Item label={<FieldLabel tip="键为组件 ID，值须符合 ComponentSource。">组件覆盖 JSON</FieldLabel>}>
            <JsonEditor
              label="组件覆盖 JSON"
              rows={13}
              value={form.componentOverridesText}
              onChange={(value) => patch("componentOverridesText", value)}
            />
          </Form.Item>
          <Form.Item label={<FieldLabel tip="键为组件 ID，值为独立组件版本。">组件版本 JSON</FieldLabel>}>
            <JsonEditor
              label="组件版本 JSON"
              rows={8}
              value={form.componentVersionsText}
              onChange={(value) => patch("componentVersionsText", value)}
            />
          </Form.Item>
        </Drawer>
      </Form>
    </div>
  );
}

interface BuildTableProps
  extends Pick<PageProps, "builds" | "inspect" | "runAction" | "download" | "auth" | "allBuilds" | "buildFilter" | "setBuildFilter" | "busy"> {
  compact?: boolean;
}

function BuildTable({
  builds,
  inspect,
  runAction,
  download,
  auth,
  allBuilds,
  buildFilter,
  setBuildFilter,
  busy,
  compact = false,
}: BuildTableProps) {
  const tableRoot = useRef<HTMLDivElement | null>(null);
  const [pageSize, setPageSize] = useState(8);
  useEffect(() => {
    const resize = () => {
      const table = tableRoot.current?.querySelector(".ant-table");
      if (!table) return;
      const rowHeight = Math.max(56, ...Array.from(table.querySelectorAll("tbody tr.ant-table-row"), (row) => row.getBoundingClientRect().height));
      const available = window.innerHeight - table.getBoundingClientRect().top - 144;
      setPageSize(Math.max(1, Math.min(12, Math.floor(available / rowHeight))));
    };
    resize();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(resize);
    if (tableRoot.current) observer?.observe(tableRoot.current);
    window.addEventListener("resize", resize);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", resize);
    };
  }, [builds, compact]);

  const filterOptions: ReadonlyArray<readonly [BuildFilterKey, string]> = [
    ["all", "全部"],
    ["attention", "待处理"],
    ["active", "执行中"],
    ["preview", "待 QA 验收"],
    ["validated", "已验证"],
    ["releaseReady", "可发布"],
    ["blocked", "发布阻塞"],
  ];

  const count = (key: BuildFilterKey) =>
    (allBuilds || builds).filter((b) => {
      const ready = Boolean(b.releaseCheckSummary?.releaseReady || b.releaseReady);
      return (
        key === "all" ||
        (key === "attention" && ["pending_approval", "failed", "canceled"].includes(b.status)) ||
        (key === "active" && ["queued", "running"].includes(b.status)) ||
        (key === "preview" && b.status === "succeeded" && b.qaQualification?.status !== "release_eligible") ||
        (key === "validated" && b.qaQualification?.status === "release_eligible") ||
        (key === "releaseReady" && ready) ||
        (key === "blocked" && b.status === "succeeded" && !ready)
      );
    }).length;

  const columns: ColumnsType<BuildRecord> = [
    {
      title: "构建 / 产品",
      dataIndex: "id",
      render: (v: string, r) => (
        <PrimaryCell
          title={
            <Button className="vela-build-id" type="link" size="small" title={v} onClick={() => void inspect(r)}>
              {v}
            </Button>
          }
          subtitle={[r.productId, r.version || "—", r.customer, r.runnerId].filter(Boolean).join(" · ")}
        />
      ),
    },
    {
      title: "目标 / 环境",
      width: 136,
      responsive: ["md"],
      render: (_value, r) => (
        <Space size={4}>
          <SubtleChip>{formatTargetLabel(r.target)}</SubtleChip>
          <SubtleChip tone={r.profile === "prod" ? "accent" : "default"}>{formatProfileLabel(r.profile)}</SubtleChip>
        </Space>
      ),
    },
    { title: "状态", width: 104, render: (_value, r) => buildStatus(r) },
    {
      title: <FieldLabel tip="列表展示服务端计算的门禁摘要；打开详情查看具体检查项。">发布门禁</FieldLabel>,
      width: 118,
      responsive: ["md"],
      render: (_value, r) => releaseGateStatus(r),
    },
    {
      title: "Runner",
      dataIndex: "runnerId",
      width: 124,
      ellipsis: true,
      responsive: ["xxl"],
      render: (v?: string) => <MonoText>{v || "—"}</MonoText>,
    },
    {
      title: "更新时间",
      dataIndex: "updatedAt",
      align: "right",
      width: 146,
      responsive: ["lg"],
      render: (v?: string) => <span className="vela-num-cell">{when(v)}</span>,
    },
    {
      title: "操作",
      align: "right",
      width: "var(--build-actions-width, 140px)",
      render: (_value, r) => {
        const items: MenuProps["items"] = buildActionItems(
          r,
          runAction,
          Boolean(busy),
        ).map((item) => ({
          key: item.key,
          label: item.label,
          danger: item.danger,
          disabled: item.disabled || !can(auth, item.permission),
          onClick: item.onClick,
        }));
        return (
          <span className="vela-table-actions">
            <Button className="build-detail-action" type="text" size="small" onClick={() => void inspect(r)}>
              详情
            </Button>
            {items.length > 0 && (
              <Dropdown menu={{ items }}>
                <Button type="text" size="small">
                  操作
                </Button>
              </Dropdown>
            )}
            {(r.downloadUrl || r.artifactUri) && (
              <Button type="text" size="small"
                  disabled={!can(auth, r.downloadPolicy === "restricted" ? "download.restricted" : "download.platform")}
                  onClick={() => void download(r)}>
                下载
              </Button>
            )}
          </span>
        );
      },
    },
  ];

  const activeLabel = filterOptions.find(([key]) => key === buildFilter)?.[1] || "全部";
  return (
    <div ref={tableRoot} className="vela-build-table">
      <TableCard
        toolbar={
          setBuildFilter ? (
            <>
              <div className="vela-table-card-toolbar-meta">
                <Text strong>构建队列</Text>
                <Text type="secondary">
                  当前显示 {builds.length} 个构建 · 筛选：{activeLabel}
                </Text>
              </div>
              <Space wrap className="vela-build-filters" role="group" aria-label="构建状态筛选">
                {filterOptions.map(([key, label]) => (
                  <Button
                    key={key}
                    aria-pressed={buildFilter === key}
                    type="text"
                    size="small"
                    onClick={() => setBuildFilter(key)}
                  >
                    {label} <span>{count(key)}</span>
                  </Button>
                ))}
              </Space>
            </>
          ) : undefined
        }
      >
        <Table<BuildRecord>
          size="small"
          rowKey="id"
          tableLayout="fixed"
          dataSource={builds}
          columns={columns}
          locale={{
            emptyText: (
              <Empty description="当前筛选下没有构建；可切换状态或清除搜索条件" image={Empty.PRESENTED_IMAGE_SIMPLE} />
            ),
          }}
          pagination={compact ? false : { pageSize, showSizeChanger: false, showTotal: (total) => `共 ${total} 个构建` }}
        />
      </TableCard>
    </div>
  );
}

function RunnerTable({
  runners,
  builds,
  inspect,
}: {
  runners: RunnerStatus[];
  builds: BuildRecord[];
  inspect: (build: BuildRecord, options?: InspectOptions) => Promise<void>;
}) {
  const runnerMeta: Record<string, [BadgeProps["status"], string, string]> = {
    busy: ["processing", "忙碌", "Runner 正在执行构建。"],
    online: ["success", "在线", "Runner 最近有活动，但未明确声明为空闲。"],
    idle: ["success", "空闲", "Runner 在线且当前没有运行构建。"],
    stale: ["warning", "心跳过期", "Runner 最近有记录，但心跳已超过服务端新鲜度阈值。"],
    offline: ["error", "离线", "Runner 已被服务端判定为离线。"],
    unknown: ["default", "未知", "服务端尚不能确认 Runner 当前状态。"],
  };
  const idOf = (runner: RunnerStatus) => runner.runnerId || runner.id || "unknown-runner";
  const [filter, setFilter] = useState("all");
  const metrics = [
    { key: "all", label: "已发现", matches: () => true },
    { key: "available", label: "可用", matches: (r: RunnerStatus) => ["online", "idle"].includes(r.status) },
    { key: "busy", label: "忙碌", matches: (r: RunnerStatus) => r.status === "busy" || Number(r.runningBuilds) > 0 },
    { key: "attention", label: "需关注", matches: (r: RunnerStatus) => ["stale", "offline", "unknown"].includes(r.status) },
  ];
  const selected = metrics.find(item => item.key === filter);
  const visible = selected ? runners.filter(selected.matches) : runners;
  const columns: ColumnsType<RunnerStatus> = [
    {
      title: "Runner",
      render: (_value, runner) => (
        <PrimaryCell
          title={idOf(runner)}
          subtitle={runner.target || runner.name || runner.hostname || "未声明目标"}
          monoSubtitle
        />
      ),
    },
    {
      title: <FieldLabel tip="状态由后端根据 Build、日志和心跳派生；浏览器不会直接调用内部 Runner 协议。">状态</FieldLabel>,
      dataIndex: "status",
      width: 120,
      render: (value = "unknown") => {
        const [status, label, tip] = runnerMeta[value] || runnerMeta.unknown;
        return <StatusDot label={label} color={status} tip={tip} />;
      },
    },
    {
      title: "当前构建",
      render: (_value, runner) => {
        const runnerId = idOf(runner);
        const buildId =
          runner.currentBuildId || builds.find((item) => item.runnerId === runnerId && ["queued", "running"].includes(item.status))?.id;
        const build = builds.find((item) => item.id === buildId);
        return buildId ? (
          <Button type="link" size="small" style={{ paddingInline: 0 }} onClick={() => build && void inspect(build)}>
            <MonoText>{buildId}</MonoText>
          </Button>
        ) : (
          <Text type="secondary">无运行任务</Text>
        );
      },
    },
    {
      title: "运行统计",
      render: (_value, runner) => (
        <Space size={12} className="vela-num-cell">
          <Tooltip title="当前运行构建">
            <span>运行 {runner.runningBuilds ?? (runner.status === "busy" ? 1 : 0)}</span>
          </Tooltip>
          <Tooltip title="历史完成构建">
            <span>完成 {runner.completedBuilds ?? "—"}</span>
          </Tooltip>
          <Tooltip title="历史失败构建">
            <span>失败 {runner.failedBuilds ?? "—"}</span>
          </Tooltip>
        </Space>
      ),
    },
    {
      title: <FieldLabel tip="心跳只反映 Runner 上报时间；平台依赖健康需要结合调度与构建结果判断。">最后心跳</FieldLabel>,
      dataIndex: "lastHeartbeatAt",
      align: "right",
      render: (value: string | undefined, runner) => (
        <Tooltip title={runner.recentMessages?.at?.(-1)?.message || "没有最近消息摘要"}>
          <span className="vela-num-cell">{when(value)}</span>
        </Tooltip>
      ),
    },
  ];
  return (
    <div className="vela-resource-page">
      <ContextNote title="Runner 是只读运行态">此页面展示服务端派生状态；浏览器不会领取任务、发送心跳或直接控制 Nomad。</ContextNote>
      <section className="runner-summary" aria-label="Runner 概览">
        {metrics.map(({ key, label, matches }) => {
          const count = runners.filter(matches).length;
          return (
            <Button type="text" key={key} aria-pressed={filter === key} aria-controls="runner-records"
              data-alert={key === "attention" && count > 0} onClick={() => setFilter(key)}>
              <span>{label}</span>
              <strong>{count}</strong>
              <span className="runner-share" aria-hidden="true">
                <span style={{ width: (runners.length ? count / runners.length * 100 : 0) + "%" }} />
              </span>
            </Button>
          );
        })}
      </section>
      <div className="vela-table-surface" id="runner-records">
        <Table<RunnerStatus>
          size="small"
          rowKey={idOf}
          dataSource={visible}
          columns={columns}
          locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={runners.length ? "此状态下暂无节点" : "还没有 Runner 状态；Runner 开始上报后会在这里出现"} /> }}
          pagination={false}
        />
      </div>
    </div>
  );
}

function Uploads({ uploads, upload, auth }: Pick<PageProps, "uploads" | "upload" | "auth">) {
  const compact = Grid.useBreakpoint().xs;
  const [policy, setPolicy] = useState("platform");
  const [retention, setRetention] = useState<number | string>(30);
  const [purpose, setPurpose] = useState("manual-upload");
  const [uploadOpen, setUploadOpen] = useState(false);
  const [file, setFile] = useState<File>();
  const [sending, setSending] = useState(false);
  const [uploadFailed, setUploadFailed] = useState(false);
  const validRetention = retention !== "" && Number.isInteger(Number(retention)) && Number(retention) >= 0 && Number(retention) <= 3650;
  function closeUpload() {
    setUploadOpen(false);
    setFile(undefined);
    setUploadFailed(false);
    setPolicy("platform");
    setRetention(30);
    setPurpose("manual-upload");
  }
  async function doUpload() {
    if (!file || sending || !validRetention || !can(auth, "upload.write")) return;
    setSending(true);
    try {
      const saved = await upload(file, "", { downloadPolicy: policy, retentionDays: retention, purpose });
      if (saved) closeUpload();
      else setUploadFailed(true);
    } finally {
      setSending(false);
    }
  }
  const policyMeta: Record<string, [string, string]> = {
    public: ["公开", "允许匿名下载；仅在明确需要公开分发时使用。"],
    platform: ["平台内", "需要 viewer 或更高角色。"],
    restricted: ["受限", "需要 operator 或管理员角色。"],
  };
  const renderRetention = (record: UploadRecord) => {
    if (record.retentionStatus === "expired") {
      return <StatusDot label="已过期" tone="error" tip="下载接口会返回 410 ARTIFACT_EXPIRED。" />;
    }
    if (record.retentionStatus === "held") {
      return <StatusDot label="保留保护中" tone="info" tip="该制品仍被引用，当前不会按到期时间清理。" />;
    }
    if (record.retentionStatus === "permanent") {
      return <StatusDot label="永久" tone="info" tip="该记录没有到期时间；实际持久性仍取决于存储后端配置。" />;
    }
    const expires = record.expiresAt || record.retentionUntil;
    return (
      <StatusDot
        label={record.retentionDays ? `${record.retentionDays} 天` : expires ? when(expires) : "活动"}
        tone="success"
        tip={expires ? `预计到期：${when(expires)}` : "服务端会根据 retentionDays 计算保留状态。"}
      />
    );
  };
  const columns: ColumnsType<UploadRecord> = [
    {
      title: "制品",
      render: (_value, record) => (
        <PrimaryCell
          title={record.fileName || record.name || record.id}
          subtitle={`${record.contentType || record.id} · ${formatBytes(record.size)}`}
          monoSubtitle
        />
      ),
    },
    {
      title: <FieldLabel tip="上传完成后由服务端计算；可用于核对来源制品和证据归档。">SHA256</FieldLabel>,
      dataIndex: "sha256",
      render: (value?: string) => (
        <Tooltip title={value || "没有摘要"}>
          <MonoText className="vela-digest">{value || "—"}</MonoText>
        </Tooltip>
      ),
    },
    { title: "保留状态", width: 120, render: (_value, record) => renderRetention(record) },
    {
      title: <FieldLabel tip="public 可匿名下载；platform 需要 viewer+；restricted 需要 operator+。">下载策略</FieldLabel>,
      dataIndex: "downloadPolicy",
      width: 110,
      render: (value?: string) => {
        const [label, tip] = (value && policyMeta[value]) || [value || "—", "服务端返回的下载策略。"];
        return (
          <Tooltip title={tip}>
            <span>
              <SubtleChip>{label}</SubtleChip>
            </span>
          </Tooltip>
        );
      },
    },
    {
      title: "创建时间",
      dataIndex: "createdAt",
      align: "right",
      width: 150,
      render: (value?: string) => <span className="vela-num-cell">{when(value)}</span>,
    },
    {
      title: "操作",
      align: "right",
      width: 96,
      render: (_value, record) => (
        <span className="vela-table-actions">
          <Tooltip title={record.retentionStatus === "expired" ? "制品已过期，无法下载。" : "下载权限与保留期会由服务端再次校验。"}>
            <Button
              type="text"
              size="small"
              disabled={record.retentionStatus === "expired" || !can(auth, record.downloadPolicy === "restricted" ? "download.restricted" : "download.platform")}
              onClick={() =>
                void downloadFile(record.downloadUrl || `${API_URL}/api/uploads/${record.id}/download`, record.fileName || record.name || record.id)
              }
            >
              下载
            </Button>
          </Tooltip>
        </span>
      ),
    },
  ];
  return (
    <div className="vela-resource-page">
      <TableCard
        toolbar={
          <>
            <div className="vela-table-card-toolbar-meta">
              <Text strong>上传记录</Text>
              <Text type="secondary">共 {uploads.length} 个文件 · 上传后可用于构建，不会自动进入已核验组件库</Text>
            </div>
            <div className="vela-table-card-toolbar-actions">
              <Button type="primary" icon={<UploadOutlined />} disabled={!can(auth, "upload.write")} onClick={() => setUploadOpen(true)}>
                上传制品
              </Button>
            </div>
          </>
        }
      >
        <Table<UploadRecord>
          size="small"
          rowKey="id"
          scroll={compact ? undefined : { x: 920 }}
          tableLayout={compact ? "fixed" : undefined}
          dataSource={uploads}
          columns={compact ? [columns[0], columns[columns.length - 1]] : columns}
          expandable={compact ? {
            expandedRowRender: row => (
              <Descriptions size="small" column={1}>
                <Descriptions.Item label="保留状态">{renderRetention(row)}</Descriptions.Item>
                <Descriptions.Item label="下载策略">{policyMeta[row.downloadPolicy || ""]?.[0] || "—"}</Descriptions.Item>
                <Descriptions.Item label="创建时间">{when(row.createdAt)}</Descriptions.Item>
                <Descriptions.Item label="SHA256"><MonoText>{row.sha256 || "—"}</MonoText></Descriptions.Item>
              </Descriptions>
            ),
          } : undefined}
          locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有上传制品" /> }}
        />
      </TableCard>
      <Drawer
        title="上传制品"
        open={uploadOpen}
        onClose={() => { if (!sending) closeUpload(); }}
        closable={!sending}
        width={480}
        destroyOnHidden
      >
        <div className="vela-upload-drawer">
          <FlowSteps name="上传流程" current={file ? 1 : 0} labels={["选择文件", "确认上传"]} />
          {!file ? (
          <Upload.Dragger className="vela-upload-drop" maxCount={1} beforeUpload={selected => { setFile(selected); setUploadFailed(false); return false; }} showUploadList={false} disabled={!can(auth, "upload.write")}>
            <UploadOutlined />
            <p>拖入安装包或组件制品</p>
            <Text type="secondary">上传后可在发起构建时选择此文件。</Text>
            <div>
              <Button icon={<UploadOutlined />} disabled={!can(auth, "upload.write")}>
                选择文件
              </Button>
            </div>
          </Upload.Dragger>
          ) : <div className="flow-panel">
            <p className="flow-summary"><strong>{file.name}</strong> · {formatBytes(file.size)}</p>
          <Form layout="vertical" disabled={sending}>
            <div className="vela-form-grid">
              <Form.Item label={<FieldLabel tip="策略决定下载端点的最低角色要求。">下载策略</FieldLabel>}>
                <Select
                  value={policy}
                  onChange={setPolicy}
                  options={[
                    { value: "platform", label: "平台内下载（viewer+）" },
                    { value: "restricted", label: "受限下载（operator+）" },
                    { value: "public", label: "公开下载（匿名）" },
                  ]}
                />
              </Form.Item>
              <Form.Item label={<FieldLabel tip="允许范围为 0–3650 天；最终值可能由服务端默认或限制。">保留天数</FieldLabel>}>
                <Input type="number" min={0} max={3650} status={validRetention ? undefined : "error"} aria-label="保留天数" value={retention} onChange={(e) => setRetention(e.target.value)} />
              </Form.Item>
              <Form.Item className="is-wide" label={<FieldLabel tip="用途会写入 metadata.purpose，便于审计与后续检索。">用途</FieldLabel>}>
                <Input aria-label="用途" value={purpose} onChange={(e) => setPurpose(e.target.value)} />
              </Form.Item>
            </div>
          </Form>
            {!validRetention && <InlineNotice title="保留天数须为 0 到 3650 的整数" />}
            {policy === "public" && <InlineNotice tone="warning" title="公开上传后，持有链接的用户可以匿名下载。" />}
            {uploadFailed && <InlineNotice title="上传失败，已保留文件和设置，可重试。" />}
            <div className="flow-actions">
              <Button disabled={sending} onClick={() => setFile(undefined)}>重新选择</Button>
              <Button type="primary" loading={sending} disabled={!validRetention || !can(auth, "upload.write")} onClick={() => void doUpload()}>确认上传</Button>
            </div>
          </div>}
        </div>
      </Drawer>
    </div>
  );
}

function validateManifest(data: JSONObject): JSONObject {
  const targets = data.targets;
  const targetConfig = data.targetConfig as Record<string, unknown> | undefined;
  if (!data.id || !Array.isArray(targets) || !targetConfig || typeof targetConfig !== "object") {
    throw new Error("Manifest 缺少 id、targets 或 targetConfig");
  }
  for (const target of targets) {
    if (typeof target !== "string" || !targetConfig[target]) {
      throw new Error(`Manifest 缺少 targetConfig.${String(target)}`);
    }
  }
  return data;
}

function ProductsWorkbench({
  products,
  product,
  selectProduct,
  onProductCreated,
  manifest,
  setManifest,
  savedManifest,
  revisions,
  saveManifest,
  manifestDryRun,
  dryRun,
  busy,
  auth,
  overlay,
  changePage,
  initialSection = "basics",
}: Pick<
  PageProps,
  | "products"
  | "product"
  | "selectProduct"
  | "onProductCreated"
  | "manifest"
  | "setManifest"
  | "savedManifest"
  | "revisions"
  | "saveManifest"
  | "manifestDryRun"
  | "dryRun"
  | "busy"
  | "auth"
  | "overlay"
  | "changePage"
> & { initialSection?: "basics" | "overlays" }) {
  const [section, setSection] = useState<string>(initialSection);
  const [editing, setEditing] = useState(false);
  useEffect(() => {
    setEditing(false);
    setSourceOpen(false);
  }, [product?.id]);
  const [sourceOpen, setSourceOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [createMode, setCreateMode] = useState<"blank" | "clone">("blank");
  const [creatingProduct, setCreatingProduct] = useState(false);
  const [createProductError, setCreateProductError] = useState("");
  const [createProductForm] = Form.useForm<{
    id: string;
    name: string;
    description?: string;
    cloneFromProductId?: string;
    targets: string[];
    profiles: string[];
    defaultVersion: string;
    linuxInstallDir?: string;
    windowsInstallDir?: string;
    candidateApprovalRequired: boolean;
  }>();
  const watchedCreateTargets = Form.useWatch("targets", createProductForm) || ["linux"];
  useEffect(() => {
    setSection(initialSection);
  }, [initialSection]);

  const openCreateProductDrawer = () => {
    setCreateProductError("");
    setCreateMode("blank");
    createProductForm.resetFields();
    createProductForm.setFieldsValue({
      id: "",
      name: "",
      description: "",
      cloneFromProductId: product?.id || products[0]?.id,
      targets: ["linux"],
      profiles: ["qa", "prod"],
      defaultVersion: "1.0.0",
      linuxInstallDir: "",
      windowsInstallDir: "",
      candidateApprovalRequired: false,
    });
    setCreateOpen(true);
  };

  const submitCreateProduct = async () => {
    try {
      const values = await createProductForm.validateFields();
      setCreatingProduct(true);
      setCreateProductError("");
      const installDirs: Record<string, string> = {};
      if (values.linuxInstallDir?.trim()) installDirs.linux = values.linuxInstallDir.trim();
      if (values.windowsInstallDir?.trim()) installDirs.windows = values.windowsInstallDir.trim();
      const created = await createProduct(
        createMode === "clone"
          ? {
              id: values.id.trim(),
              name: values.name.trim(),
              description: values.description?.trim() || undefined,
              cloneFromProductId: values.cloneFromProductId,
              candidateApprovalRequired: values.candidateApprovalRequired,
            }
          : {
              id: values.id.trim(),
              name: values.name.trim(),
              description: values.description?.trim() || undefined,
              targets: values.targets,
              profiles: values.profiles,
              versions: [values.defaultVersion?.trim() || "1.0.0"],
              installDirs,
              candidateApprovalRequired: values.candidateApprovalRequired,
            },
      );
      setCreateOpen(false);
      await onProductCreated(created);
      setSection("basics");
    } catch (cause) {
      if (cause && typeof cause === "object" && "errorFields" in cause) return;
      setCreateProductError(errorText(toErrorValue(cause) as ErrorLike));
    } finally {
      setCreatingProduct(false);
    }
  };

  const dirty = manifest !== savedManifest;
  const { confirmDiscard, discardHolder } = useDiscardDialog();
  const cancelEdit = async () => {
    if (dirty && !(await confirmDiscard("产品配置"))) return;
    setManifest(savedManifest);
    setEditing(false);
    setSourceOpen(false);
  };
  const commitEdit = async () => {
    if (await saveManifest()) {
      setEditing(false);
      setSourceOpen(false);
    }
  };
  const syntax = useMemo(() => inspectJson(manifest), [manifest]);
  const parsedManifest = useMemo<Product | null>(() => {
    if (!syntax.valid) return null;
    try {
      const value = JSON.parse(manifest) as unknown;
      return value && typeof value === "object" && !Array.isArray(value) ? (value as Product) : null;
    } catch {
      return null;
    }
  }, [manifest, syntax.valid]);
  const canWrite = can(auth, "manifest.write");
  const dryRunErrors = Array.isArray(dryRun?.errors) ? dryRun.errors : [];

  const patchManifest = (updater: (current: Product) => Product) => {
    if (!parsedManifest || !canWrite) return;
    setManifest(asJson(updater(parsedManifest) as unknown as JSONObject));
  };

  const patchTarget = (target: string, patch: Partial<TargetConfig>) => {
    patchManifest((current) => ({
      ...current,
      targetConfig: {
        ...(current.targetConfig || {}),
        [target]: {
          ...((current.targetConfig || {})[target] || {}),
          ...patch,
        },
      },
    }));
  };

  const targets = parsedManifest?.targets?.length ? parsedManifest.targets : Object.keys(parsedManifest?.targetConfig || {});

  const basicsContent = !parsedManifest ? (
    <InlineNotice
      title="产品配置 JSON 语法待修正"
      detail={!syntax.valid && syntax.message ? syntax.message : "请点击右上角「查看 JSON 源码」修正 JSON 语法后继续结构化编辑。"}
    />
  ) : (
    <div className="vela-product-basics">
      {dryRun && (dryRun.valid ? (
        <div className="vela-source-guidance" role="status">
          <Tag color="success">配置预检通过</Tag>
          <Text type="secondary">当前产品配置可以解析为不可变构建快照。</Text>
          {dryRun.buildLock && <code>{dryRun.buildLock.buildId || "预览快照"}</code>}
        </div>
      ) : (
        <InlineNotice inline tone="warning" title={`配置预检未通过${dryRunErrors.length ? `（${dryRunErrors.length} 项）` : ""}`} detail={dryRunErrors.length ? (
          <ul className="vela-validation-list">
            {dryRunErrors.map((item, index) => <li key={`${item}-${index}`}>{item}</li>)}
          </ul>
        ) : "服务端未返回具体错误；请检查产品配置结构和所选目标平台。"} />
      ))}
      <Form layout="vertical" disabled={!canWrite}>
        <div className="vela-form-grid">
          <Form.Item label="产品名称">
            <Input
              aria-label="产品名称"
              value={parsedManifest.name || ""}
              onChange={(event) => patchManifest((current) => ({ ...current, name: event.target.value }))}
            />
          </Form.Item>
          <Form.Item label="预设版本">
            <Select
              aria-label="预设版本"
              mode="tags"
              tokenSeparators={[","]}
              placeholder="输入版本号后回车"
              value={parsedManifest.versions || []}
              onChange={(versions: string[]) => patchManifest((current) => ({ ...current, versions }))}
            />
          </Form.Item>
          <Form.Item className="is-wide" label="产品描述">
            <Input
              aria-label="产品描述"
              value={parsedManifest.description || ""}
              onChange={(event) => patchManifest((current) => ({ ...current, description: event.target.value }))}
            />
          </Form.Item>
        </div>
        <div className="vela-switch-row">
          <div>
            <strong>候选构建需要审批</strong>
            <Text type="secondary">关闭时，候选构建创建并锁定输入后直接排队，仅影响新构建。</Text>
          </div>
          <Switch
            aria-label="候选构建需要审批"
            disabled={!canWrite}
            checked={Boolean(parsedManifest.candidateApprovalRequired)}
            onChange={(checked) => patchManifest((current) => ({ ...current, candidateApprovalRequired: checked }))}
          />
        </div>
        <ManifestTargetAndDefaultsEditor
          targets={targets}
          parsedManifest={parsedManifest}
          disabled={!canWrite}
          onPatchManifest={patchManifest}
          onPatchTarget={patchTarget}
          onUploadIcon={(file) =>
            uploadArtifact(file, {
              metadata: {
                productId: parsedManifest.id || "",
                purpose: "windows-installer-icon",
              },
            })
          }
        />
      </Form>
    </div>
  );

  const revisionsContent = (
    <TableCard>
      <Table<ManifestRevision>
        size="small"
        rowKey={(rev) => rev.id || rev.revisionId || String(rev.revision || "")}
        dataSource={revisions}
        pagination={{ pageSize: 10, hideOnSinglePage: true }}
        locale={{ emptyText: "还没有历史修订" }}
        columns={[
          {
            title: "修订版本",
            render: (_, rev) => (
              <PrimaryCell
                title={String(rev.id || rev.revision || "—")}
                subtitle={rev.actorId ? `操作者：${rev.actorId}` : "操作者未记录"}
                monoSubtitle
              />
            ),
          },
          {
            title: "创建时间",
            dataIndex: "createdAt",
            align: "right",
            width: 170,
            render: (value?: string) => <span className="vela-num-cell">{when(value)}</span>,
          },
          {
            title: "操作",
            key: "actions",
            align: "right",
            width: 136,
            render: (_, rev) => (
              <span className="vela-table-actions">
                <Popconfirm
                  title="确认恢复此历史版本？"
                  description="恢复会创建新的当前修订，不会改写既有构建快照。"
                  onConfirm={() => {
                    if (!product) return;
                    void restoreProductManifestRevision(product.id, rev.id || rev.revisionId || "").then(() => selectProduct(product));
                  }}
                >
                  <Button type="text" size="small" disabled={!canWrite}>
                    恢复为新版本
                  </Button>
                </Popconfirm>
              </span>
            ),
          },
        ]}
      />
    </TableCard>
  );

  return (
    <div className="vela-product-workbench">
      {discardHolder}
      <div className="product-actions">
        <Select showSearch optionFilterProp="label" aria-label="选择产品配置" value={product?.id}
          options={products.map(item => ({ value: item.id, label: (item.name || item.id) + " (" + item.id + ")" }))}
          onChange={id => void selectProduct(products.find(item => item.id === id))} />
        {dirty && <Tag color="warning">未保存</Tag>}
        <Space wrap size={6}>
          {editing ? <>
            <Button disabled={busy === "manifest"} onClick={cancelEdit}>取消编辑</Button>
            <Button icon={<CodeOutlined />} onClick={() => setSourceOpen(true)}>查看 JSON 源码</Button>
            <Button disabled={!syntax.valid} loading={busy === "dryrun"} onClick={() => void manifestDryRun()}>配置预检</Button>
            <Button type="primary" disabled={!syntax.valid} loading={busy === "manifest"} onClick={() => void commitEdit()}>保存产品配置</Button>
          </> : <>
            {product && <Button type="text" onClick={() => setSourceOpen(true)}>查看完整配置</Button>}
            {canWrite && <Button icon={<PlusOutlined aria-hidden="true" />} onClick={openCreateProductDrawer}>新建产品</Button>}
            {canWrite && product && <Button onClick={() => {
              if (!["basics", "components", "workloads"].includes(section)) setSection("basics");
              setEditing(true);
            }}>编辑产品</Button>}
            {product && can(auth, "build.create") && <Button type="primary" onClick={() => changePage("create")}>发起构建</Button>}
          </>}
        </Space>
      </div>
      <Tabs
        destroyOnHidden
        activeKey={section}
        onChange={async (key) => {
          if (key === "overlays" && !(await changePage("overlays"))) return;
          if (initialSection === "overlays" && key !== "overlays" && !(await changePage("products"))) return;
          setSection(key);
        }}
        items={[
          { key: "basics", label: "基础与目标平台", children: editing ? basicsContent : product ? (
            <div className="product-summary">
              <Descriptions size="small" column={{ xs:1, sm:2, lg:3 }}>
                <Descriptions.Item label="产品标识">{product.id}</Descriptions.Item>
                <Descriptions.Item label="预设版本">{product.versions?.join("、") || "—"}</Descriptions.Item>
                <Descriptions.Item label="候选审批">{product.candidateApprovalRequired ? "需要审批" : "自动排队"}</Descriptions.Item>
                <Descriptions.Item label="可用环境">{product.profiles?.join("、") || "—"}</Descriptions.Item>
                <Descriptions.Item label="产品描述">{product.description || "—"}</Descriptions.Item>
              </Descriptions>
              <Table size="small" pagination={false} rowKey={target => target} dataSource={product.targets || []}
                columns={[
                  {title:"平台", render:(_,target) => formatTargetLabel(target)},
                  {title:"安装目录", render:(_,target) => product.targetConfig?.[target]?.installDir || "—"},
                  {title:"打包方式", render:(_,target) => String(product.targetConfig?.[target]?.config?.installer || product.targetConfig?.[target]?.config?.runtime || (target === "windows" ? "inno" : "—"))},
                  {title:"包名", render:(_,target) => product.targetConfig?.[target]?.packageName || "—"},
                ]} />
            </div>
          ) : <Empty description="暂无产品" /> },
          {
            key: "components",
            label: `组件来源 (${parsedManifest?.components?.length || 0})`,
            children: !editing ? (
              <Table size="small" rowKey="id" dataSource={product?.components || []} pagination={false}
                columns={[{title:"组件",dataIndex:"id"},{title:"类型",dataIndex:"type"},
                  {title:"来源",render:(_,item) => componentSourceLabel(item.source)},
                  {title:"要求",render:(_,item) => item.required ? "必需" : "可选"},
                  {title:"目标路径",render:(_,item) => item.targetPath || "默认"}]} />
            ) : <ManifestComponentSources manifestText={manifest} onChange={setManifest} disabled={!canWrite} />,
          },
          {
            key: "workloads",
            label: `工作负载 (${parsedManifest?.workloads?.length || 0})`,
            children: !editing ? (
              <Table size="small" rowKey="id" dataSource={product?.workloads || []} pagination={false}
                columns={[{title:"工作负载",dataIndex:"id"},{title:"运行方式",dataIndex:"runtime"},{title:"组件",dataIndex:"component"},{title:"模块",dataIndex:"module"}]} />
            ) : <AdvancedWorkloadEditor manifestText={manifest} onChange={setManifest} disabled={!canWrite} />,
          },
          {
            key: "overlays", disabled: editing,
            label: "覆盖配置",
            children: <Overlays product={product} overlay={overlay} auth={auth} />,
          },
          {
            key: "configFiles", disabled: editing,
            label: "配置文件",
            children: <ProductConfigFilesPanel product={product || null} canWrite={canWrite} />,
          },
          {
            key: "revisions", disabled: editing,
            label: `修订历史 (${revisions.length})`,
            children: revisionsContent,
          },
        ]}
      />
      <Drawer
        title="产品配置源码（JSON）"
        open={sourceOpen}
        onClose={() => setSourceOpen(false)}
        width={720}
        extra={editing &&
          <Space size="small">
            <Button size="small" disabled={!syntax.valid} loading={busy === "dryrun"} onClick={() => void manifestDryRun()}>
              配置预检
            </Button>
            <GuardedButton
              auth={auth}
              permission="manifest.write"
              size="small"
              type="primary"
              disabled={!syntax.valid}
              loading={busy === "manifest"}
              onClick={() => void commitEdit()}
            >
              保存产品配置
            </GuardedButton>
          </Space>
        }
      >
        {editing ? <JsonEditor label="产品配置 JSON" rows={26} value={manifest} onChange={setManifest} />
          : <JsonCodeBlock value={product} label="已保存的产品配置" />}
      </Drawer>
      <Drawer
        title="新建产品定义"
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        width={560}
        destroyOnHidden
        footer={
          <Space>
            <Button type="primary" loading={creatingProduct} onClick={() => void submitCreateProduct()}>
              创建产品
            </Button>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
          </Space>
        }
      >
        <Space direction="vertical" size={12} style={{ width: "100%" }}>
          {createProductError && (
            <InlineNotice title="创建产品失败" detail={createProductError} onClose={() => setCreateProductError("")} />
          )}
          <Form form={createProductForm} layout="vertical" disabled={creatingProduct}>
            <Form.Item label="创建方式">
              <Radio.Group
                aria-label="创建产品方式"
                optionType="button"
                buttonStyle="solid"
                value={createMode}
                onChange={(event) => setCreateMode(event.target.value as "blank" | "clone")}
                options={[
                  { value: "blank", label: "空白配置" },
                  { value: "clone", label: "克隆已有产品", disabled: products.length === 0 },
                ]}
              />
            </Form.Item>
            {createMode === "clone" && (
              <Form.Item name="cloneFromProductId" label="源产品" rules={[{ required: true, message: "请选择源产品" }]}>
                <Select
                  aria-label="克隆源产品"
                  options={products.map((item) => ({ value: item.id, label: `${item.name || item.id} (${item.id})` }))}
                />
              </Form.Item>
            )}
            <div className="vela-form-grid">
              <Form.Item
                name="id"
                label="产品标识（ID）"
                rules={[
                  { required: true, message: "请输入产品标识" },
                  { pattern: /^[a-z0-9][a-z0-9._-]{1,63}$/, message: "仅支持 2~64 位小写字母、数字、点、下划线或短横线" },
                ]}
              >
                <Input aria-label="新产品标识" placeholder="例如 edge-gateway" />
              </Form.Item>
              <Form.Item name="name" label="产品名称" rules={[{ required: true, whitespace: true, message: "请输入产品名称" }]}>
                <Input aria-label="新产品名称" placeholder="例如 边缘网关平台" />
              </Form.Item>
              <Form.Item className="is-wide" name="description" label="产品描述（可选）">
                <Input aria-label="新产品描述" placeholder="简要说明产品用途" />
              </Form.Item>
            </div>
            {createMode === "blank" && (
              <div className="vela-form-grid">
                <Form.Item name="targets" label="目标平台" rules={[{ required: true, type: "array", min: 1, message: "至少选择一个目标平台" }]}>
                  <Select
                    aria-label="新产品目标平台"
                    mode="multiple"
                    options={["linux", "windows"].map((value) => ({ value, label: formatTargetLabel(value) }))}
                  />
                </Form.Item>
                <Form.Item name="profiles" label="目标环境" rules={[{ required: true, type: "array", min: 1, message: "至少保留一个目标环境" }]}>
                  <Select
                    aria-label="新产品目标环境"
                    mode="tags"
                    options={["qa", "prod", "staging"].map((value) => ({ value, label: formatProfileLabel(value, true) }))}
                  />
                </Form.Item>
                <Form.Item name="defaultVersion" label="初始版本" rules={[{ required: true, whitespace: true, message: "请输入初始版本" }]}>
                  <Input aria-label="新产品初始版本" placeholder="1.0.0" />
                </Form.Item>
                {watchedCreateTargets.includes("linux") && (
                  <Form.Item name="linuxInstallDir" label="Linux 默认安装目录（可选）">
                    <Input aria-label="Linux 默认安装目录" placeholder="留空默认 /opt/<产品标识>" />
                  </Form.Item>
                )}
                {watchedCreateTargets.includes("windows") && (
                  <Form.Item name="windowsInstallDir" label="Windows 默认安装目录（可选）">
                    <Input aria-label="Windows 默认安装目录" placeholder="留空默认 C:\Program Files\<产品标识>" />
                  </Form.Item>
                )}
              </div>
            )}
            <Form.Item name="candidateApprovalRequired" label="候选构建需要审批" valuePropName="checked">
              <Switch aria-label="新产品候选构建需要审批" />
            </Form.Item>
          </Form>
        </Space>
      </Drawer>
    </div>
  );
}

function Overlays({ overlay, auth }: Pick<PageProps, "product" | "overlay" | "auth">) {
  const [kindFilter, setKindFilter] = useState<"all" | OverlayKind>("all");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const canWrite = can(auth, "overlay.write");
  const dirty = overlay.overlayDirty;
  const [saving, setSaving] = useState(false);
  const { confirmDiscard, discardHolder } = useDiscardDialog();
  const closeEditor = async () => {
    if (saving || (dirty && !(await confirmDiscard("覆盖配置")))) return;
    overlay.resetOverlay();
    setDrawerOpen(false);
  };
  const syntax = useMemo(() => inspectJson(overlay.overlayText), [overlay.overlayText]);

  const parsedOverlay = useMemo<JSONObject | null>(() => {
    if (!syntax.valid) return null;
    try {
      const value = JSON.parse(overlay.overlayText) as unknown;
      return value && typeof value === "object" && !Array.isArray(value) ? (value as JSONObject) : null;
    } catch {
      return null;
    }
  }, [overlay.overlayText, syntax.valid]);

  const rows = useMemo(() => {
    const profiles = (overlay.overlays.profiles || []).map((item) => ({ ...item, kind: "profiles" as OverlayKind }));
    const customers = (overlay.overlays.customers || []).map((item) => ({ ...item, kind: "customers" as OverlayKind }));
    const all = [...profiles, ...customers];
    return kindFilter === "all" ? all : all.filter((item) => item.kind === kindFilter);
  }, [overlay.overlays, kindFilter]);

  const patchOverlay = (updater: (current: JSONObject) => JSONObject) => {
    if (!canWrite) return;
    const base = parsedOverlay || {};
    overlay.setOverlayText(asJson(updater(base)));
  };

  const patchSection = (sectionKey: string, key: string, value: unknown) => {
    patchOverlay((current) => {
      const prevSection =
        current[sectionKey] && typeof current[sectionKey] === "object" && !Array.isArray(current[sectionKey])
          ? { ...(current[sectionKey] as JSONObject) }
          : {};
      if (value === "" || value === undefined || value === null) delete prevSection[key];
      else prevSection[key] = value;
      const next = { ...current };
      if (Object.keys(prevSection).length === 0) delete next[sectionKey];
      else next[sectionKey] = prevSection;
      return next;
    });
  };

  const openNew = () => {
    overlay.resetOverlay({ kind: kindFilter === "customers" ? "customers" : "profiles", name: "", text: "{}" });
    setDrawerOpen(true);
  };

  const openEdit = async (kind: OverlayKind, name: string) => {
    if (await overlay.loadOverlay(kind, name)) setDrawerOpen(true);
  };

  const customerCfg = (parsedOverlay?.customer as Record<string, unknown> | undefined) || {};
  const portsCfg = (parsedOverlay?.ports as Record<string, unknown> | undefined) || {};
  const dbCfg = (parsedOverlay?.database as Record<string, unknown> | undefined) || {};
  const modulesCfg = (parsedOverlay?.modules as Record<string, unknown> | undefined) || {};

  return (
    <div className="vela-overlays-workbench">
      <TableCard
        toolbar={
          <>
            <Radio.Group
              optionType="button"
              size="small"
              value={kindFilter}
              onChange={(event) => setKindFilter(event.target.value as "all" | OverlayKind)}
              options={[
                { value: "all", label: `全部 (${(overlay.overlays.profiles?.length || 0) + (overlay.overlays.customers?.length || 0)})` },
                { value: "profiles", label: `环境配置 (${overlay.overlays.profiles?.length || 0})` },
                { value: "customers", label: `客户覆盖 (${overlay.overlays.customers?.length || 0})` },
              ]}
            />
            <Button type="primary" icon={<PlusOutlined />} onClick={openNew}>
              新建覆盖
            </Button>
          </>
        }
      >
        <Table<OverlayRecord & { kind: OverlayKind }>
          size="small"
          rowKey={(item) => `${item.kind}:${item.name}`}
          dataSource={rows}
          pagination={false}
          locale={{ emptyText: "尚无覆盖配置，点击「新建覆盖」添加。" }}
          columns={[
            {
              title: "覆盖名称",
              dataIndex: "name",
              render: (name: string, item) => (
                <PrimaryCell
                  title={item.kind === "profiles" ? formatProfileLabel(name, true) : name}
                  subtitle={item.file || "—"}
                  monoSubtitle
                />
              ),
            },
            {
              title: "分类",
              dataIndex: "kind",
              width: 140,
              render: (kind: OverlayKind) => <SubtleChip tone={kind === "customers" ? "info" : "default"}>{kind === "customers" ? "客户覆盖" : "环境配置"}</SubtleChip>,
            },
            {
              title: "操作",
              key: "actions",
              align: "right",
              width: 96,
              render: (_, item) => (
                <span className="vela-table-actions">
                  <Button type="text" size="small" onClick={() => openEdit(item.kind, item.name)}>
                    编辑
                  </Button>
                </span>
              ),
            },
          ]}
        />
      </TableCard>
      {discardHolder}
      <Drawer
        title={overlay.overlayName ? `编辑覆盖 · ${overlay.overlayName}` : "新建覆盖"}
        open={drawerOpen}
        onClose={closeEditor}
        width={560}
        destroyOnHidden
        footer={
          <Space>
            <GuardedButton
              auth={auth}
              permission="overlay.write"
              type="primary"
              disabled={!syntax.valid || !overlay.overlayName.trim()}
              loading={saving}
              onClick={async () => {
                setSaving(true);
                try {
                  if (await overlay.saveOverlay()) setDrawerOpen(false);
                } finally {
                  setSaving(false);
                }
              }}
            >
              保存覆盖
            </GuardedButton>
            <Button disabled={saving} onClick={closeEditor}>取消</Button>
            {dirty && <Tag color="warning">未保存</Tag>}
          </Space>
        }
      >
        <Form layout="vertical" disabled={!canWrite || saving}>
          <div className="vela-form-grid">
            <Form.Item label="覆盖分类" required>
              <Select
                aria-label="覆盖分类"
                value={overlay.overlayKind}
                onChange={(value: OverlayKind) => overlay.setOverlayKind(value)}
                options={[
                  { value: "profiles", label: "环境配置" },
                  { value: "customers", label: "客户覆盖" },
                ]}
              />
            </Form.Item>
            <Form.Item label="名称" required>
              <Input
                aria-label="覆盖名称"
                placeholder="例如 staging 或 city-bank"
                value={overlay.overlayName}
                onChange={(event) => overlay.setOverlayName(event.target.value)}
              />
            </Form.Item>
            <Form.Item label="客户名称（可选）">
              <Input
                aria-label="覆盖客户名称"
                placeholder="例如 城市商业银行"
                value={typeof customerCfg.name === "string" ? customerCfg.name : ""}
                onChange={(event) => patchSection("customer", "name", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="授权类型（可选）">
              <Input
                aria-label="覆盖授权类型"
                placeholder="例如 enterprise"
                value={typeof customerCfg.license === "string" ? customerCfg.license : ""}
                onChange={(event) => patchSection("customer", "license", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="Web 端口覆盖（可选）">
              <InputNumber
                aria-label="覆盖 Web 端口"
                min={1}
                max={65535}
                style={{ width: "100%" }}
                value={typeof portsCfg.web === "number" ? portsCfg.web : undefined}
                onChange={(value) => patchSection("ports", "web", value ?? undefined)}
              />
            </Form.Item>
            <Form.Item label="数据库密码策略（可选）">
              <Select
                aria-label="覆盖密码策略"
                allowClear
                placeholder="继承默认"
                value={typeof dbCfg.passwordPolicy === "string" ? dbCfg.passwordPolicy : undefined}
                onChange={(value: string | undefined) => patchSection("database", "passwordPolicy", value)}
                options={[
                  { value: "standard", label: "标准（Standard）" },
                  { value: "strong", label: "高强度（Strong）" },
                ]}
              />
            </Form.Item>
          </div>
          <div className="vela-overlay-modules">
            <Text type="secondary">功能模块开关</Text>
            <Space wrap size={16}>
              {(["camera", "push", "map"] as const).map((mod) => (
                <Space key={mod} size={6}>
                  <Switch
                    size="small"
                    aria-label={`模块 ${mod}`}
                    checked={Boolean(modulesCfg[mod])}
                    onChange={(checked) => patchSection("modules", mod, checked)}
                  />
                  <Text>{mod}</Text>
                </Space>
              ))}
            </Space>
          </div>
          <Collapse
            ghost
            size="small"
            style={{ marginTop: 12 }}
            items={[
              {
                key: "overlay-json",
                label: "高级覆盖 JSON",
                children: <JsonEditor label="覆盖配置 JSON" rows={12} value={overlay.overlayText} onChange={overlay.setOverlayText} />,
              },
            ]}
          />
        </Form>
      </Drawer>
    </div>
  );
}

function Audit({ audit: events, auditFilter, setAuditFilter, loadAudit }: AuditSectionProps) {
  const [moreFilters, setMoreFilters] = useState(false);
  const set = <K extends keyof AuditFilterState>(key: K, value: AuditFilterState[K]) =>
    setAuditFilter((current) => ({ ...current, [key]: value }));
  const clear = () => setAuditFilter({ action: "", resourceType: "", resourceId: "", buildId: "", productId: "", uploadId: "" });
  const extraFilterCount = [auditFilter.resourceId, auditFilter.buildId, auditFilter.uploadId].filter((v) => v.trim()).length;
  const actors = new Set(events.map((event) => event.actorId || event.actor).filter(Boolean)).size;
  const columns: ColumnsType<AuditEvent> = [
    {
      title: "操作",
      dataIndex: "action",
      render: (value: string | undefined, record) => (
        <PrimaryCell
          title={<MonoText>{value || "—"}</MonoText>}
          subtitle={record.summary || "没有摘要"}
        />
      ),
    },
    {
      title: "资源",
      render: (_value, record) => (
        <PrimaryCell
          title={record.resourceType || "—"}
          subtitle={record.resourceId || "—"}
          monoSubtitle
        />
      ),
    },
    {
      title: "操作者",
      render: (_value, record) => (
        <PrimaryCell
          title={record.actorId || record.actor || "—"}
          subtitle={record.actorRole || "角色未记录"}
        />
      ),
    },
    {
      title: "结果",
      dataIndex: "status",
      width: 112,
      render: (value?: string) => (
        <StatusDot
          label={value || "未声明"}
          tone={value === "success" || value === "succeeded" ? "success" : value === "failed" || value === "denied" ? "error" : "default"}
        />
      ),
    },
    {
      title: <FieldLabel tip="用于跨服务定位同一次请求；单条审计事件不一定包含证据摘要。">追踪标识</FieldLabel>,
      render: (_value, record) => (
        <PrimaryCell
          title={<MonoText className="vela-digest">{record.requestId || "—"}</MonoText>}
          subtitle={record.correlationId || "无链路追踪号"}
          monoSubtitle
        />
      ),
    },
    {
      title: "时间",
      align: "right",
      width: 152,
      render: (_value, record) => <span className="vela-num-cell">{when(record.time || record.createdAt)}</span>,
    },
  ];
  return (
    <div className="vela-audit-page">
      <section className="vela-audit-bar" aria-label="审计筛选">
        <div className="vela-audit-inputs">
          <Input
            aria-label="动作"
            placeholder="例如 build.download"
            value={auditFilter.action}
            onChange={(e) => set("action", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Input
            aria-label="资源类型"
            placeholder="资源类型 (build / upload)"
            value={auditFilter.resourceType}
            onChange={(e) => set("resourceType", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Input
            aria-label="产品 ID"
            placeholder="产品 ID (例如 lsap)"
            value={auditFilter.productId}
            onChange={(e) => set("productId", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Button onClick={() => setMoreFilters((open) => !open)}>
            {moreFilters ? "收起筛选" : extraFilterCount ? `更多筛选 (${extraFilterCount})` : "更多筛选"}
          </Button>
        </div>
        <Space wrap size="small">
          <Button onClick={clear}>清空筛选</Button>
          <Button type="primary" onClick={() => void loadAudit()}>
            查询事件
          </Button>
          <Button
            icon={<DownloadOutlined />}
            onClick={async () => downloadJson(await exportAuditArchive({ ...auditFilter, limit: 100 }), "audit-evidence.json")}
          >
            导出审计归档
          </Button>
        </Space>
      </section>
      {moreFilters && (
        <div className="vela-audit-more-grid">
          <Input
            aria-label="资源 ID"
            placeholder="精确资源 ID"
            value={auditFilter.resourceId}
            onChange={(e) => set("resourceId", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Input
            aria-label="构建 ID"
            placeholder="构建 ID (build...)"
            value={auditFilter.buildId}
            onChange={(e) => set("buildId", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Input
            aria-label="上传 ID"
            placeholder="上传 ID (upload...)"
            value={auditFilter.uploadId}
            onChange={(e) => set("uploadId", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
        </div>
      )}
      <section className="vela-audit-summary">
        <div className="vela-plain-metrics">
          <div>
            <Text type="secondary">当前事件</Text>
            <strong>{events.length}</strong>
          </div>
          <div>
            <Text type="secondary">涉及操作者</Text>
            <strong>{actors}</strong>
          </div>
          <div>
            <Text type="secondary">查询范围</Text>
            <strong>最近 100 条</strong>
          </div>
        </div>
      </section>
      <div className="vela-table-surface">
        <Table<AuditEvent>
          size="small"
          rowKey="id"
          scroll={{ x: 980 }}
          dataSource={events}
          columns={columns}
          locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有匹配的审计事件；调整条件后重新查询" /> }}
        />
      </div>
    </div>
  );
}

interface LogPanelData {
  logs: LogsData;
  lock: BuildLock | null;
  release: ReleaseCheckResult | null;
  reproducibility: JSONObject | null;
}

function isStreamingBuild(build: BuildRecord) {
  return build.status === "queued" || build.status === "running";
}

function LogsWorkspace({
  builds,
  selectedBuildId,
  onSelectBuild,
}: {
  builds: BuildRecord[];
  selectedBuildId: string;
  onSelectBuild: (id: string, options?: RouteSyncOptions) => void;
}) {
  const [selectedId, setSelectedId] = useState(selectedBuildId || builds[0]?.id || "");
  const [data, setData] = useState<LogPanelData>({ logs: [], lock: null, release: null, reproducibility: null });
  const [loading, setLoading] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [updatedAt, setUpdatedAt] = useState("");
  const [loadError, setLoadError] = useState<ErrorValue>("");
  const build = builds.find((item) => item.id === selectedId) || builds[0];
  const chooseBuild = (id: string, options: RouteSyncOptions = {}) => {
    setSelectedId(id);
    onSelectBuild?.(id, options);
  };
  const contextRequest = useRef(0);
  const previousBuild = useRef(build);
  const [contextId, setContextId] = useState("");
  const loadContext = async (buildId: string, background = false) => {
    if (!buildId) return;
    const request = ++contextRequest.current;
    setRefreshing(background);
    if (!background) setLoading(true);
    setLoadError("");
    try {
      const [logs, lock, release, reproducibility] = await Promise.all([
        getBuildLogs(buildId),
        getBuildLock(buildId),
        getBuildReleaseCheck(buildId),
        getBuildReproducibilityReport(buildId),
      ]);
      if (request !== contextRequest.current) return;
      setContextId(buildId);
      setData({ logs, lock, release, reproducibility });
      setUpdatedAt(new Date().toISOString());
    } catch (cause) {
      if (request === contextRequest.current) setLoadError(toErrorValue(cause));
    } finally {
      if (request === contextRequest.current) {
        setRefreshing(false);
        setLoading(false);
      }
    }
  };
  useEffect(() => {
    const next = builds.find((item) => item.id === selectedBuildId)?.id || (!selectedBuildId ? builds[0]?.id : "");
    if (next && next !== selectedId) setSelectedId(next);
  }, [selectedBuildId, builds]);
  useEffect(() => {
    if (!selectedBuildId && build?.id) onSelectBuild?.(build.id, { replace: true });
  }, [build?.id]);
  useEffect(() => {
    if (!build?.id) return;
    const previous = previousBuild.current;
    previousBuild.current = build;
    if (previous?.id === build.id && previous.status !== build.status) {
      if (isStreamingBuild(previous) && !isStreamingBuild(build)) void loadContext(build.id, true);
      return;
    }
    void loadContext(build.id);
  }, [build?.id, build?.status]);
  if (!builds.length || !build) return <Empty description="还没有构建，发起构建后可在这里查看日志与锁定配置" />;
  return (
    <div className="vela-logs-workspace">
      <main className="vela-log-main">
        <div className="vela-log-heading">
          <div>
            <Space wrap align="center">
              {buildStatus(build)}
              <Title level={2}>{build.id}</Title>
              <Select
                aria-label="切换构建记录"
                style={{ minWidth: 220 }}
                value={build.id}
                onChange={(value) => chooseBuild(value)}
                options={builds.map((item) => ({ value: item.id, label: `${item.productId} / ${item.id} (${formatTargetLabel(item.target)})` }))}
              />
            </Space>
            <Text type="secondary">
              {build.productId} / {formatTargetLabel(build.target)} / {formatProfileLabel(build.profile)} / {build.version || "—"}
            </Text>
            <div className="vela-log-freshness" aria-live="polite">
              <Text type="secondary">{updatedAt ? `上下文更新于 ${when(updatedAt)}` : "正在读取构建上下文"}</Text>
            </div>
          </div>
          <Space wrap>
            <Button icon={<ReloadOutlined />} loading={refreshing} onClick={() => void loadContext(build.id, true)}>
              刷新上下文
            </Button>
            <Button
              icon={<DownloadOutlined />}
              onClick={async () => downloadJson(await exportBuildReleaseEvidenceArchive(build.id), `${build.id}-evidence.json`)}
            >
              导出证据
            </Button>
          </Space>
        </div>
        {loadError && <ErrorBanner error={loadError} onClose={() => setLoadError("")} />}
        {loading ? (
          <div className="vela-loading">
            <Spin />
            <Text type="secondary">加载构建上下文</Text>
          </div>
        ) : (
          contextId === build.id && <LogPanel key={build.id} build={build} data={data} />
        )}
      </main>
    </div>
  );
}

function LogPanel({ build, data, logsOnly = false, visible = true }: {
  build: BuildRecord; data: LogPanelData; logsOnly?: boolean; visible?: boolean;
}) {
  const logs: Array<BuildLogEntry | string> = Array.isArray(data.logs) ? data.logs : data.logs?.items || [];
  const [filter, setFilter] = useState("");
  const output = useRef<HTMLPreElement>(null);
  const atEnd = useRef(true);
  const [logsTab, setLogsTab] = useState(true);
  const active = isStreamingBuild(build);
  const [paused, setPaused] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState("连接中");
  const [streamError, setStreamError] = useState("");
  const [received, setReceived] = useState<Map<number, BuildLogEntry>>(new Map());
  const following = visible && logsTab && active && !paused;
  const wasActive = useRef(active);
  useEffect(() => {
    if (wasActive.current && !active) {
      // The last status response contains the final persisted log, even if SSE was paused.
      if (build.logs?.length) setReceived(new Map(build.logs.map((entry, index) => [entry.sequence || index + 1, entry])));
      setStreamError("");
      setPaused(false);
    }
    wasActive.current = active;
  }, [active, build.logs]);
  useEffect(() => {
    if (!following) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number;
    let retries = 0;
    setStreamError("");
    const connect = async () => {
      setState(retries ? "正在重连" : "连接中");
      const started = Date.now();
      try {
        await followBuildLogs(build.id, signal, () => {
          if (!signal.aborted) setState("实时接收中");
        }, entries => {
          if (signal.aborted) return;
          setReceived(previous => {
            const next = new Map(previous);
            for (const entry of entries) {
              if (entry.sequence !== undefined) next.set(entry.sequence, entry);
            }
            return next;
          });
        });
      } catch (error) {
        if (signal.aborted) return;
        if (error instanceof LogAccessError) {
          setStreamError(error.message);
          return;
        }
      }
      if (signal.aborted) return;
      if (Date.now() - started > 30000) retries = 0;
      if (retries >= 3) {
        setStreamError("实时连接已断开，已保留收到的日志");
        return;
      }
      setState("正在重连");
      timer = window.setTimeout(connect, 1000 * 2 ** retries++);
    };
    timer = window.setTimeout(connect, 0);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [build.id, following, attempt]);

  useLayoutEffect(() => {
    const node = output.current;
    if (node && following && atEnd.current) node.scrollTop = node.scrollHeight;
  }, [received, following, filter]);

  const merged = new Map<number, BuildLogEntry | string>();
  logs.forEach((entry, index) => merged.set(typeof entry === "string" ? index + 1 : entry.sequence || index + 1, entry));
  received.forEach((entry, sequence) => merged.set(sequence, entry));
  const uniqueLogs = Array.from(merged.values());
  const lines = uniqueLogs
    .map((item) =>
      typeof item === "string"
        ? item
        : `${item.sequence ? `#${item.sequence} ` : ""}${item.time ? `${when(item.time)} ` : ""}${item.source ? `[${item.source}] ` : ""}${item.message || asJson(item)}`,
    )
    .map(stripAnsi)
    .filter((line) => line.toLowerCase().includes(filter.toLowerCase()));
  const code = (value: unknown, label: string) => <JsonCodeBlock value={value} label={label} />;
  const items = [
    {
      key: "logs",
      label: `日志 ${lines.length}`,
      children: (
        <div className="vela-log-panel">
          <div className="vela-log-tools">
            <Input allowClear placeholder="过滤当前日志" value={filter} onChange={(e) => setFilter(e.target.value)} />
            <Button title="复制当前筛选后的日志" onClick={() => void navigator.clipboard?.writeText(lines.join("\n"))}>
              复制日志
            </Button>
            {active && (streamError ? (
              <Button size="small" onClick={() => setAttempt(value => value + 1)}>重新连接</Button>
            ) : (
              <Space size={8}>
                <span role="status"><Badge status={paused ? "default" : "processing"} text={paused ? "已暂停" : state} /></span>
                <Button size="small" type="text" onClick={() => setPaused(!paused)}>{paused ? "恢复" : "暂停"}</Button>
              </Space>
            ))}
          </div>
          {active && streamError && <div role="alert"><Text type="danger">{streamError}</Text></div>}
          {lines.length ? (
            <pre
              ref={output}
              className="vela-code vela-log-output"
              onScroll={({ currentTarget }) => {
                atEnd.current = currentTarget.scrollHeight - currentTarget.scrollTop - currentTarget.clientHeight < 24;
              }}
            >
              {lines.map((line, index) => (
                <div key={index} title={line}>
                  {line}
                </div>
              ))}
            </pre>
          ) : (
            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={filter ? "没有匹配的日志行" : "当前构建还没有日志"} />
          )}
        </div>
      ),
    },
    {
      key: "lock",
      label: "构建快照",
      children: (
        <div>
          <ContextNote title="构建快照是不可变输入记录" tone="secure">
            产品配置或覆盖配置之后发生变化，不会回写到这个构建。复现和发布证据应以此处锁定的配置、组件与工作负载为准。
          </ContextNote>
          {code(data.lock, "构建快照 JSON")}
        </div>
      ),
    },
    { key: "components", label: "组件", children: code(data.lock?.components || [], "组件锁定 JSON") },
    { key: "workloads", label: "工作负载", children: code(data.lock?.workloads || [], "工作负载 JSON") },
    { key: "release", label: "发布门禁", children: code(data.release, "发布门禁 JSON") },
    { key: "reproducibility", label: "可复现报告", children: code(data.reproducibility, "可复现报告 JSON") },
  ];
  return logsOnly ? items[0].children : <Tabs className="vela-log-tabs" items={items} onChange={key => setLogsTab(key === "logs")} />;
}

interface BuildDrawerProps {
  build: BuildRecord | null;
  data: BuildDetailData;
  open: boolean;
  gateChannel: ReleaseChannel;
  setGateChannel: (channel: ReleaseChannel) => void;
  activeTab: DetailTabKey;
  onTabChange: (tab: string) => void;
  onClose: () => void;
  onDownload: (build: BuildRecord) => Promise<void>;
  runAction: RunActionFn;
  auth: AuthState;
  busy: string;
  loading: boolean;
  error: ErrorValue;
  onRetry: () => void;
  onDismissError: () => void;
  onExecuteAutomationNode: (build: BuildRecord, node: AutomationNodeRun) => Promise<void>;
  onRelease: () => void;
  onStableCheck: (result: ReleaseCheckResult) => void;
  onQASaved: (build: BuildRecord) => Promise<void>;
}

function BuildDrawer({
  build,
  data,
  open,
  gateChannel,
  setGateChannel,
  activeTab,
  onTabChange,
  onClose,
  onDownload,
  runAction,
  auth,
  busy,
  loading,
  error,
  onRetry,
  onDismissError,
  onExecuteAutomationNode,
  onQASaved,
  onStableCheck,
  onRelease,
}: BuildDrawerProps) {
  const release: Partial<ReleaseCheckResult> = data.release || {};
  const releaseReady = Boolean(release.releaseReady ?? build?.releaseCheckSummary?.releaseReady ?? build?.releaseReady);
  const gatePanel = useRef<HTMLDivElement>(null);
  const showGate = build?.status === "succeeded" && build.kind !== "release_repackage" && activeTab !== "release" && !loading && !releaseReady;
  const context = buildActionContext(build, release, releaseReady, loading);
  const actions = buildActionItems(build, runAction, Boolean(busy));
  const primaryKeys: Record<string, true> = { approve: true, retry: true };
  const [editingQA, setEditingQA] = useState(false);
  const [rejectOnly, setRejectOnly] = useState(false);
  useEffect(() => {
    setEditingQA(false);
  }, [build?.id, open]);
  const mayQualify = canReleaseAction(auth, "qualify") && build?.status === "succeeded" && build.kind !== "release_repackage";
  const qaShortcut = mayQualify && release.checks?.find(item => item.status === "blocked")?.id === "release.qa-eligible";

  const automationColumns: ColumnsType<AutomationNodeRun> = [
    {
      title: "节点",
      render: (_value, node) => (
        <div>
          <Text strong>{node.name || node.nodeId}</Text>
          <Text type="secondary">{node.kind}</Text>
        </div>
      ),
    },
    {
      title: "状态",
      render: (_value, node) => (
        <StatusDot
          label={node.status}
          tone={
            node.status === "succeeded"
              ? "success"
              : node.status === "failed"
                ? "error"
                : node.status === "blocked"
                  ? "warning"
                  : node.status === "pending"
                    ? "default"
                    : "processing"
          }
        />
      ),
    },
    { title: "开始", dataIndex: "startedAt", render: (value?: string) => <span className="vela-num-cell">{when(value)}</span> },
    { title: "完成", dataIndex: "completedAt", render: (value?: string) => <span className="vela-num-cell">{when(value)}</span> },
    { title: "说明", dataIndex: "error", render: (value?: string) => value || "—" },
    {
      title: "外部状态",
      render: (_value, node) =>
        node.metadata?.pipelineStatus ? (
          <Space direction="vertical" size={2}>
            <StatusDot meta={getPipelineStatusMeta(node.metadata.pipelineStatus)} />
            {node.metadata.pipelineURL ? (
              <a href={node.metadata.pipelineURL} target="_blank" rel="noreferrer">
                流水线 #{node.metadata.pipelineId || "—"}
              </a>
            ) : (
              <Text type="secondary">流水线 #{node.metadata.pipelineId || "—"}</Text>
            )}
          </Space>
        ) : (
          "—"
        ),
    },
    {
      title: "投递",
      render: (_value, node) => {
        const delivery = (data.deliveries || []).find((item) => item.automationNodeId === node.nodeId);
        return delivery ? (
          <Space direction="vertical" size={2}>
            <StatusDot
              label={delivery.status === "sent" ? "已送达" : delivery.status === "failed" ? "投递失败" : delivery.status === "pending" ? "待投递" : delivery.status}
              tone={delivery.status === "sent" ? "success" : delivery.status === "failed" ? "error" : "processing"}
            />
            <Text type="secondary">
              第 {delivery.attempt || 0} 次
              {delivery.httpStatus ? ` · HTTP ${delivery.httpStatus}` : ""}
            </Text>
          </Space>
        ) : (
          "—"
        );
      },
    },
    {
      title: "操作",
      align: "right",
      render: (_value, node) =>
        build && ["notify", "webhook", "dingtalk_notify", "gitlab_pipeline_trigger"].includes(node.kind) && ["pending", "ready"].includes(node.status) ? (
          <span className="vela-table-actions">
            <Button
              type="text"
              size="small"
              disabled={!can(auth, "build.approve")}
              loading={busy === `automation-${build.id}-${node.nodeId}`}
              onClick={() => void onExecuteAutomationNode(build, node)}
            >
              {node.kind === "gitlab_pipeline_trigger" ? "触发流水线" : "执行通知"}
            </Button>
          </span>
        ) : (
          "—"
        ),
    },
  ];

  const lockedComponentColumns: ColumnsType<ResolvedComponent> = [
    {
      title: "组件 / 版本",
      render: (_value, item) => (
        <PrimaryCell
          title={item.id}
          badge={item.type ? <SubtleChip>{item.type}</SubtleChip> : undefined}
          subtitle={item.version || "—"}
          monoSubtitle
        />
      ),
    },
    {
      title: "包内落盘",
      render: (_value, item) =>
        item.targetPath || item.extract ? (
          <Space size={4} wrap>
            <MonoText>{item.targetPath || `components/${item.id}`}</MonoText>
            {item.extract && <SubtleChip tone="info">自动解压</SubtleChip>}
          </Space>
        ) : (
          <Text type="secondary">默认 components/</Text>
        ),
    },
    { title: "制品地址", dataIndex: "uri", render: (v?: string) => <MonoText>{v || "—"}</MonoText> },
    { title: "SHA-256", dataIndex: "sha256", render: (v?: string) => <MonoText className="vela-digest">{v || "—"}</MonoText> },
  ];

  const lockedConfigFiles = data.lock?.configFiles || [];
  const lockedConfigColumns: ColumnsType<ResolvedConfigFile> = [
    {
      title: "文件路径",
      dataIndex: "path",
      render: (filePath: string, item) => (
        <PrimaryCell
          title={<MonoText>{filePath}</MonoText>}
          subtitle={item.sourceScopeName ? `${item.sourceScope} (${item.sourceScopeName})` : item.sourceScope}
        />
      ),
    },
    {
      title: "模板渲染",
      width: 100,
      render: (_value, item) => <SubtleChip>{item.renderTemplate ? "已渲染" : "原文"}</SubtleChip>,
    },
    {
      title: "SHA-256",
      dataIndex: "sha256",
      render: (value?: string) => <MonoText className="vela-digest">{value || "—"}</MonoText>,
    },
  ];

  const tabs = build
    ? [
        { key: "graph", label: "运行图", children: <BuildExecutionGraph graph={data.graph} build={build} /> },
        {
          key: "automation",
          label: "流程运行",
          children: (
            <TableCard>
              <Table<AutomationNodeRun>
                size="small"
                rowKey="nodeId"
                pagination={false}
                dataSource={data.automationRuns?.nodes || []}
                locale={{ emptyText: "此 Build 创建时没有固定工作流" }}
                columns={automationColumns}
              />
            </TableCard>
          ),
        },
        { key: "logs", label: "日志", children: <LogPanel key={build.id} build={build} data={data} logsOnly visible={open && activeTab === "logs"} /> },
        {
          key: "release",
          label: "发布门禁",
          children: (
            <div ref={gatePanel} tabIndex={-1}>
              <div hidden={editingQA && mayQualify}>
                <BuildChannelGate key={build.id} build={build} initial={data.release} onStableCheck={onStableCheck}
                  channel={gateChannel} onChannel={setGateChannel}
                  onRelease={canReleaseAction(auth, "bind") ? onRelease : undefined}
                  onEdit={mayQualify ? only => { setRejectOnly(only); setEditingQA(true); } : undefined} />
              </div>
              {editingQA && mayQualify && (
                <BuildQAQualification key={build.id} build={build} auth={auth} channel={gateChannel} rejectOnly={rejectOnly}
                  onCancel={() => setEditingQA(false)}
                  onSaved={async updated => {
                    await onQASaved(updated);
                    setEditingQA(false);
                  }} />
              )}
            </div>
          ),
        },
        {
          key: "components",
          label: "组件锁定",
          children: (
            <TableCard>
              <Table<ResolvedComponent>
                size="small"
                rowKey={(item) => item.id}
                dataSource={data.lock?.components || []}
                pagination={false}
                columns={lockedComponentColumns}
              />
            </TableCard>
          ),
        },
        ...(lockedConfigFiles.length > 0
          ? [
              {
                key: "configFiles",
                label: `配置文件 ${lockedConfigFiles.length}`,
                children: (
                  <TableCard>
                    <Table<ResolvedConfigFile>
                      size="small"
                      rowKey="path"
                      dataSource={lockedConfigFiles}
                      pagination={false}
                      columns={lockedConfigColumns}
                      expandable={{
                        expandedRowRender: (item) => <pre className="vela-code">{item.content}</pre>,
                      }}
                    />
                  </TableCard>
                ),
              },
            ]
          : []),
        {
          key: "workloads",
          label: `工作负载 ${data.lock?.workloads?.length || 0}`,
          children: (
            <div className="vela-locked-workloads">
              {(data.lock?.workloads || []).map((workload) => (
                <div key={workload.id}>
                  <Tag>{formatRuntimeLabel(workload.runtime)}</Tag>
                  <div>
                    <Text strong>{workload.id}</Text>
                    <Text type="secondary">
                      {workload.component} / {workload.module} / {workload.enabled === false ? "未启用" : "已锁定"}
                    </Text>
                  </div>
                </div>
              ))}
            </div>
          ),
        },
        {
          key: "config",
          label: "最终配置",
          children: <JsonCodeBlock value={build.finalConfig || data.lock?.config || {}} label="最终配置 JSON" />,
        },
        {
          key: "lock",
          label: "构建快照",
          children: (
            <div>
              <ContextNote title="不可变构建输入" tone="secure">
                下载、复现和发布证据都应关联这份构建快照，而不是读取当前产品配置。
              </ContextNote>
              <JsonCodeBlock value={data.lock} label="构建快照 JSON" />
            </div>
          ),
        },
        { key: "repro", label: "可复现报告", children: <JsonCodeBlock value={data.reproducibility} label="可复现报告 JSON" /> },
        {
          key: "evidence",
          label: "证据",
          children: (
            <div className="vela-evidence-action">
              <Text>导出包含门禁、锁定配置和可复现报告的发布证据。</Text>
              <Button
                type="primary"
                onClick={() =>
                  void exportBuildReleaseEvidenceArchive(build.id).then((value) => downloadJson(value, `${build.id}-evidence.json`))
                }
              >
                导出发布证据
              </Button>
            </div>
          ),
        },
      ]
    : [];

  return (
    <Drawer
      className="vela-build-drawer"
      title="构建详情"
      width="min(920px, 100vw)"
      open={open}
      onClose={() => onClose()}
      extra={
        build && (
          <Button icon={<DownloadOutlined />} disabled={!build.downloadUrl && !build.artifactUri} onClick={() => void onDownload(build)}>
            下载制品
          </Button>
        )
      }
    >
      <ScrollArea resetKey={build?.id} label="构建详情内容">
        {build && (
          <>
            <section className="vela-drawer-summary">
              <div>
                <Space>
                  {buildStatus(build)}
                  <Title level={2}>{build.id}</Title>
                </Space>
                <Text type="secondary">
                  {build.productId} / {build.version || "—"}
                </Text>
              </div>
              {!(activeTab === "release" && build.status === "succeeded") && (
              <section className={`vela-drawer-command is-${context.tone}`} aria-label="构建下一步">
                <div className="vela-drawer-command-copy">
                  <Text className="vela-drawer-command-label">{context.label}</Text>
                  <Title level={3}>{context.title}</Title>
                  <Text type="secondary">{context.description}</Text>
                </div>
                {(showGate || actions.length > 0) && (
                  <div className="vela-drawer-actions" aria-label="构建操作">
                    {showGate && (
                      <Button size="small" type="primary" onClick={() => {
                        onTabChange("release");
                        requestAnimationFrame(() => {
                          gatePanel.current?.focus({ preventScroll: true });
                          gatePanel.current?.scrollIntoView({ block: "nearest" });
                        });
                      }}>
                        {qaShortcut ? "前往 QA 验收" : "查看发布门禁"}
                      </Button>
                    )}
                    {actions.map((item) => {
                      const allowed = can(auth, item.permission);
                      const title = !allowed ? "当前角色没有执行此操作的权限" : undefined;
                      return (
                        <Tooltip key={item.key} title={title}>
                          <span>
                            <Button
                              size="small"
                              type={primaryKeys[item.key] ? "primary" : "default"}
                              danger={item.danger}
                              disabled={item.disabled || !allowed}
                              loading={busy === `${item.label}-${build.id}`}
                              onClick={item.onClick}
                            >
                              {item.label}
                            </Button>
                          </span>
                        </Tooltip>
                      );
                    })}
                  </div>
                )}
              </section>
              )}
              <Descriptions column={2} size="small">
                <Descriptions.Item label="构建 ID">{build.id}</Descriptions.Item>
                <Descriptions.Item label="目标 / 环境">
                  {formatTargetLabel(build.target)} / {formatProfileLabel(build.profile)}
                </Descriptions.Item>
                <Descriptions.Item label="Runner">{build.runnerId || "尚未分配"}</Descriptions.Item>
                <Descriptions.Item label="更新时间">{when(build.updatedAt)}</Descriptions.Item>
                <Descriptions.Item label="执行尝试">第 {build.attempt || 1} 次</Descriptions.Item>
                <Descriptions.Item label="Nomad 任务">{build.nomadJobId || "尚未调度"}</Descriptions.Item>
                {build.target === "windows" && (
                  <Descriptions.Item label="Windows 代码签名">
                    {build.windowsSigningStatus === "signed" || build.windowsSigningApplied ? (
                      <Tag color="success">已签名</Tag>
                    ) : build.windowsSigningStatus === "pending" ? (
                      <Tag color="processing">待签名</Tag>
                    ) : build.windowsSigningStatus === "skipped" ? (
                      <Tag>未签名（已跳过）</Tag>
                    ) : (
                      <Tag color="warning">未签名</Tag>
                    )}
                  </Descriptions.Item>
                )}
              </Descriptions>
              <BuildLifecycle build={build} />
              <ContextNote title="详情以构建快照为准" tone="secure">
                构建创建后，锁定配置不会被之后的产品配置、环境配置或客户覆盖修改。界面中的最终配置用于阅读，构建快照才是复现依据。
              </ContextNote>
            </section>
            {error ? (
              <div className="vela-drawer-load-state">
                <ErrorBanner error={error} onClose={onDismissError} />
                <Button icon={<ReloadOutlined />} onClick={onRetry}>
                  重试加载详情
                </Button>
              </div>
            ) : loading ? (
              <div className="vela-drawer-load-state" role="status" aria-label="加载构建上下文">
                <Spin />
                <Text type="secondary">加载构建上下文</Text>
              </div>
            ) : (
              <Tabs className="vela-detail-tabs" activeKey={activeTab} onChange={onTabChange} items={tabs} />
            )}
          </>
        )}
      </ScrollArea>
    </Drawer>
  );
}
