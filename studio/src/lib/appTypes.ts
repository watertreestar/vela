import type { Dispatch, SetStateAction } from "react";
import type { ErrorLike } from "./i18n";
import type { ReleaseChannel } from "./releaseApi";
import type {
  AuditEvent,
  AuthState,
  BuildAutomationRuns,
  BuildLock,
  BuildLogEntry,
  BuildRecord,
  ExecutionGraph,
  JSONObject,
  ManifestDryRunResult,
  ManifestRevision,
  NotificationDelivery,
  OverlayRecord,
  Product,
  ReleaseCheckResult,
  RunnerStatus,
  UploadRecord,
} from "../types/vela";

export type PageKey =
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

export type BuildFilterKey = "all" | "attention" | "active" | "preview" | "validated" | "releaseReady" | "blocked";
export type DetailTabKey =
  | "logs"
  | "graph"
  | "automation"
  | "release"
  | "components"
  | "workloads"
  | "config"
  | "lock"
  | "repro"
  | "evidence";
export type OverlayKind = "profiles" | "customers";
export type ErrorValue = ErrorLike | string | null | undefined;

export interface AuditFilterState {
  action: string;
  resourceType: string;
  resourceId: string;
  buildId: string;
  productId: string;
  uploadId: string;
}

export interface BrowserRouteState {
  page: PageKey;
  search: string;
  buildFilter: BuildFilterKey;
  buildId: string;
  detailTab: DetailTabKey;
  productId: string;
  logBuildId: string;
  auditFilter: AuditFilterState;
}

export interface BuildFormState {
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

export type LogsData = BuildLogEntry[] | { items?: Array<BuildLogEntry | string> };

export interface BuildDetailData {
  automationRuns: BuildAutomationRuns | null;
  deliveries: NotificationDelivery[];
  graph: ExecutionGraph | null;
  logs: LogsData;
  lock: BuildLock | null;
  release: ReleaseCheckResult | null;
  reproducibility: JSONObject | null;
}

export interface HealthState {
  state: "checking" | "reachable" | "unreachable";
  data?: { status: string };
  error?: unknown;
  checkedAt: string;
}

export interface AgentMessagePart {
  type: "text" | "reasoning-summary" | "tool" | "source";
  text?: string;
}

export interface AgentMessage {
  id: number;
  role: "user" | "assistant" | "system";
  parts: AgentMessagePart[];
}

export interface AgentDraftSeed {
  id: number;
  text: string;
}

export interface UploadOptions {
  downloadPolicy?: string;
  retentionDays?: number | string;
  purpose?: string;
}

export interface RouteSyncOptions {
  sync?: boolean;
  replace?: boolean;
}

export interface SelectProductOptions {
  syncRoute?: boolean;
  confirmDirty?: boolean;
  preset?: { target: string; version: string; signing?: boolean };
}

export interface InspectOptions {
  channel?: ReleaseChannel;
  syncRoute?: boolean;
  resetTab?: boolean;
}

export type BuildActionFn = (id: string) => Promise<BuildRecord>;
export type RunActionFn = (
  build: BuildRecord,
  label: string,
  fn: BuildActionFn,
  permission: string,
  dangerous?: boolean,
) => Promise<void>;

export interface BuildActionItem {
  key: string;
  label: string;
  permission: string;
  danger: boolean;
  disabled: boolean;
  onClick: () => void;
}

export interface BuildActionContextInfo {
  tone: string;
  label: string;
  title: string;
  description: string;
}

export interface OverlaySectionProps {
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

export interface AuditSectionProps {
  audit: AuditEvent[];
  auditFilter: AuditFilterState;
  setAuditFilter: (updater: AuditFilterState | ((current: AuditFilterState) => AuditFilterState)) => void;
  loadAudit: () => Promise<void>;
}

export interface PageProps {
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
