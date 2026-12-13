export type JSONObject = Record<string, unknown>;

export interface ApiErrorDetail {
  code?: string;
  field?: string;
  stage?: string;
  title?: string;
  titleKey?: string;
  messageKey?: string;
  message: string;
  params?: Record<string, string>;
}

export interface AuthState {
  token: string;
  role: string;
  source?: string;
  username?: string;
  displayName?: string;
  authType?: string;
  mustChangePassword?: boolean;
}

export interface LocalUser {
  id: string;
  username: string;
  displayName: string;
  role: string;
  enabled: boolean;
  mustChangePassword?: boolean;
  createdAt?: string;
  updatedAt?: string;
  lastLoginAt?: string;
  passwordUpdatedAt?: string;
}

export interface LocalLoginResponse {
  status?: string;
  token: string;
  expiresAt?: string;
  user: LocalUser;
}

export interface AuthMeResponse {
  id: string;
  role: string;
  authType: "local" | "oidc" | "token" | "open" | string;
  userId?: string;
  username?: string;
  displayName?: string;
  mustChangePassword?: boolean;
}

export interface OIDCConfig {
  enabled?: boolean;
  localLoginEnabled?: boolean;
  oidcEnabled?: boolean;
  staticTokenLoginEnabled?: boolean;
  authorizationUrl: string;
  tokenUrl: string;
  brokerUrl: string;
  clientId: string;
  scope: string;
  responseType: string;
  redirectUri: string;
  roleClaim: string;
  adminRole: string;
  operatorRole: string;
  qaRole?: string;
  productRole?: string;
  viewerRole: string;
  [key: string]: unknown;
}

export interface SourceProvider {
  id: string;
  name?: string;
  kind: string;
  baseUrl?: string;
  enabled?: boolean;
  authConfigured?: boolean;
  authMode?: string;
  legacyCredential?: boolean;
  allowedProjects?: string[];
}

export interface GitLabProviderSettings {
  enabled: boolean;
  id: string;
  name: string;
  baseUrl: string;
  credentialType: string;
  username?: string;
  secretRef?: string;
  allowedProjects?: string[];
  readinessProject?: string;
  registryUsername?: string;
  registryScheme?: string;
  webhookUrl?: string;
  webhookSecretRef?: string;
  webhookManagementSecretRef?: string;
  origin?: string;
  updatedAt?: string;
}

export interface GitLabProviderReadiness {
  providerId: string;
  status: string;
  configured?: boolean;
  reachable: boolean;
  authenticated: boolean;
  authConfigured?: boolean;
  authMode?: string;
  legacyCredential?: boolean;
  readinessProject?: string;
  latencyMillis: number;
  checkedAt?: string;
  errorCode?: string;
  message?: string;
  circuitState?: string;
  circuitOpenUntil?: string;
  inFlightRequests?: number;
  requestsTotal?: number;
  failuresTotal?: number;
  retriesTotal?: number;
  rejectedTotal?: number;
  catalogCacheHits?: number;
  catalogCacheMisses?: number;
}

export interface SourceCatalogPage<T> {
  items: T[];
  page: number;
  perPage: number;
  nextPage?: number;
}

export interface GitLabProject {
  id: number;
  name: string;
  path?: string;
  pathWithNamespace?: string;
  webUrl?: string;
  archived?: boolean;
}

export interface GitLabPackage {
  id: number;
  name: string;
  version: string;
  packageType?: string;
  status?: string;
  createdAt?: string;
}

export interface GitLabPackageFile {
  id: number;
  packageId?: number;
  fileName: string;
  size?: number;
  fileSha256?: string;
  createdAt?: string;
}

export interface GitLabPipeline {
  id: number;
  iid?: number;
  projectId?: number;
  sha?: string;
  ref?: string;
  status?: string;
  source?: string;
  webUrl?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface GitLabJob {
  id: number;
  pipelineId?: number;
  name: string;
  stage?: string;
  status?: string;
  ref?: string;
  commitSha?: string;
  artifactFileName?: string;
  artifactSize?: number;
  artifactsExpireAt?: string;
  finishedAt?: string;
  webUrl?: string;
}

export interface GitLabJobArtifactFile {
  path: string;
  size?: number;
}

export interface GitLabRegistryRepository {
  id: number;
  name?: string;
  path: string;
  location?: string;
  status?: string;
  tagsCount?: number;
}

export interface GitLabRegistryTag {
  name: string;
  path?: string;
  location?: string;
  digest?: string;
  mediaType?: string;
  totalSize?: number;
  createdAt?: string;
  publishedAt?: string;
}

export interface GitLabProjectWebhook {
  id: number;
  projectId?: number;
  url: string;
  pipelineEvents?: boolean;
  pushEvents?: boolean;
  enableSslVerification?: boolean;
  alertStatus?: string;
  disabledUntil?: string;
  createdAt?: string;
  managed?: boolean;
}

export interface GitLabProjectWebhookStatus {
  unconfigured?: boolean;
  project?: GitLabProject;
  callbackUrl?: string;
  configured?: boolean;
  duplicateCount?: number;
  items?: GitLabProjectWebhook[];
}

export interface GitLabProjectWebhookResult {
  webhook: GitLabProjectWebhook;
  created: boolean;
  duplicateCount?: number;
}

export interface GitLabIntegrationEvent {
  id: string;
  deliveryId?: string;
  providerId?: string;
  eventType?: string;
  projectId?: number;
  projectPath?: string;
  ref?: string;
  commitSha?: string;
  pipelineId?: number;
  pipelineStatus?: string;
  pipelineUrl?: string;
  state: string;
  buildId?: string;
  productId?: string;
  compatibilityId?: string;
  failureReason?: string;
  duplicate?: boolean;
  receivedAt?: string;
}

export interface ComponentSource {
  kind?: string;
  sourceRef?: string;
  repository?: string;
  path?: string;
  url?: string;
  uploadId?: string;
  uri?: string;
  accept?: string[];
  providerId?: string;
  project?: string;
  packageName?: string;
  packageVersion?: string;
  file?: string;
  ref?: string;
  commitSha?: string;
  pipelineId?: number;
  jobId?: number;
  artifactPath?: string;
  registryRepositoryId?: number;
  imageRepository?: string;
  tag?: string;
  digest?: string;
  platform?: string;
  deliveryMode?: string;
  sbomUri?: string;
  provenanceUri?: string;
}

export interface ComponentSourceIdentity {
  s3ProviderId?: string;
  componentVersionId?: string;
  componentId?: string;
  componentSize?: number;
  storageLocation?: { providerId: string; backend: string; objectKey: string; versionId?: string };
  s3VersionId?: string;
  providerId?: string;
  projectId?: string;
  projectPath?: string;
  packageName?: string;
  packageVersion?: string;
  file?: string;
  commitSha?: string;
  pipelineId?: number;
  jobId?: number;
  artifactPath?: string;
  expiresAt?: string;
  registryRepositoryId?: number;
  imageRepository?: string;
  ociRegistryEndpoint?: string;
  imageTag?: string;
  imageDigest?: string;
  platform?: string;
  mediaType?: string;
  imageSize?: number;
  deliveryMode?: string;
  sbomUri?: string;
  provenanceUri?: string;
  signatureStatus?: string;
  vulnerabilityStatus?: string;
  policyStatus?: string;
  resolvedAt?: string;
}

export interface ComponentResolutionResult {
  uri?: string;
  sha256?: string;
  source?: ComponentSource;
  sourceIdentity?: ComponentSourceIdentity;
}

export interface SystemdWorkload {
  unitName?: string;
  description?: string;
  user?: string;
  group?: string;
  workingDirectory?: string;
  execStart?: string;
  execStop?: string;
  restart?: string;
  after?: string[];
  wantedBy?: string;
  environment?: Record<string, string>;
  environmentFile?: string;
}

export interface DockerWorkload {
  image?: string;
  ports?: string[];
  [key: string]: unknown;
}

export interface Workload {
  id?: string;
  runtime?: string;
  component?: string;
  module?: string;
  enabled?: boolean;
  docker?: DockerWorkload;
  systemd?: SystemdWorkload;
}

export interface ProductComponent {
  id: string;
  type?: string;
  version?: string;
  required?: boolean;
  targets?: string[];
  targetPath?: string;
  extract?: boolean;
  source?: ComponentSource;
}

export type ConfigFileScope = "default" | "profile" | "customer";

export interface ProductConfigFile {
  productId: string;
  scope: ConfigFileScope;
  scopeName?: string;
  path: string;
  content: string;
  renderTemplate: boolean;
  sha256: string;
  origin?: "managed" | "disk";
  updatedBy?: string;
  updatedAt?: string;
}

export interface ResolvedConfigFile {
  path: string;
  content: string;
  sha256: string;
  sourceScope: "disk" | "default" | "profile" | "customer" | "build";
  sourceScopeName?: string;
  renderTemplate: boolean;
}

export interface ProductConfigFilesResponse {
  items: ProductConfigFile[];
  resolved?: ResolvedConfigFile[];
}

export interface WindowsInstallerMetadata {
  appName?: string;
  appId?: string;
  publisher?: string;
  publisherUrl?: string;
  supportUrl?: string;
  description?: string;
  copyright?: string;
  iconPath?: string;
  iconUploadId?: string;
  licenseFile?: string;
  language?: string;
}

export interface TargetConfig {
  installDir?: string;
  packageName?: string;
  templates?: Record<string, string>;
  config?: JSONObject;
  preservePaths?: string[];
  installerMetadata?: WindowsInstallerMetadata;
}

export interface ProductConfig extends JSONObject {
  ports?: {
    web?: number;
    [key: string]: unknown;
  };
  customer?: {
    name?: string;
    license?: string;
    [key: string]: unknown;
  };
  database?: {
    passwordPolicy?: string;
    [key: string]: unknown;
  };
  modules?: Record<string, boolean>;
}

export interface Product {
  id: string;
  name: string;
  description?: string;
  candidateApprovalRequired?: boolean;
  targets?: string[];
  targetConfig?: Record<string, TargetConfig>;
  profiles?: string[];
  versions?: string[];
  artifacts?: Record<string, string>;
  components?: ProductComponent[];
  workloads?: Workload[];
  config?: ProductConfig;
}

export interface SecretReference {
  id: string;
  name: string;
  secretRef: string;
  purpose?: string;
  owner?: string;
  status: string;
  version?: string;
  rotatedAt?: string;
  expiresAt?: string;
  lastCheckAt?: string;
  lastSuccessAt?: string;
  lastFailureAt?: string;
  lastError?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface SecretReferenceReadiness {
  status: string;
  total: number;
  enabled: number;
  healthy: number;
  failing: number;
  unchecked: number;
  expiring: number;
  expired: number;
  stale: number;
  inUse: number;
  unmanaged: number;
  disabledInUse: number;
  backendEnabled: boolean;
  inventoryComplete: boolean;
}

export interface ArtifactStorageSettings {
  backend: string;
  endpoint?: string;
  bucket?: string;
  repository?: string;
  authMode?: string;
  username?: string;
  secretRef?: string;
  allowedPrefix?: string;
  publicUrl?: string;
  region?: string;
  useSSL?: boolean;
  forcePathStyle?: boolean;
  autoCreateBucket?: boolean;
  credentialMode?: string;
  accessKeySecretRef?: string;
  secretKeySecretRef?: string;
  sessionTokenSecretRef?: string;
  archiveRetentionMode?: string;
  archiveRetentionDays?: number;
  archiveLegalHold?: boolean;
  origin?: string;
  updatedAt?: string;
}


export interface ComponentBuildPolicy {
  providerId: string;
  project: string;
  refs: string[];
  componentIds: string[];
  platforms: string[];
  variableKeys: string[];
}

export interface ComponentExpectedOutput { componentId: string; version: string; platform: string }
export interface ComponentBuildRequest {
  id: string;
  status: string;
  providerId: string;
  projectPath: string;
  ref: string;
  commitSha: string;
  expected: ComponentExpectedOutput[];
  pipelineId?: number;
  jobId?: number;
  errorCode?: string;
  message?: string;
  cancellationError?: string;
  createdAt: string;
  updatedAt: string;
  deadline?: string;
}

export interface ComponentVersion {
  id?: string;
  output: { componentId: string; version: string; platform: string; sha256: string; size: number; objectKey: string; versionId?: string };
  providerId: string;
  location?: { providerId: string; backend: string; objectKey: string; versionId?: string };
  gitlab?: { projectId: number; commit: string; pipelineId: number; jobId: number };
  verification?: { status: string; verifiedAt: string; manifestKey: string };
}
export interface ComponentStorageObject {
  key: string;
  size: number;
  versionId?: string;
  verified: boolean;
}
export interface SecretBackendSettings {
  backend: string;
  secretFile?: string;
  envPrefix?: string;
  sopsFile?: string;
  sopsCommand?: string;
  sopsSecretField?: string;
  vaultAddr?: string;
  vaultNamespace?: string;
  vaultKVMount?: string;
  vaultSecretField?: string;
  vaultAuthMode?: string;
  nomadAddr?: string;
  nomadNamespace?: string;
  nomadRegion?: string;
  nomadVariablePathPrefix?: string;
  nomadVariableItemKey?: string;
  nomadAuthMode?: string;
  origin?: string;
  updatedAt?: string;
}

export interface AuthSettings {
  enabled: boolean;
  authorizationUrl?: string;
  issuer?: string;
  audience?: string;
  jwksUrl?: string;
  tokenUrl?: string;
  clientId?: string;
  clientSecretRef?: string;
  scope?: string;
  responseType?: string;
  roleClaim?: string;
  subjectClaim?: string;
  adminRole?: string;
  operatorRole?: string;
  qaRole?: string;
  productRole?: string;
  viewerRole?: string;
  sessionHmacSecretRef?: string;
  sessionTtlSeconds?: number;
  sessionStore?: boolean;
  bootstrapRecovery?: boolean;
  origin?: string;
  updatedAt?: string;
}

export interface NotificationRoute {
  id: string;
  name: string;
  kind: string;
  enabled: boolean;
  endpointSecretRef?: string;
  signingSecretRef?: string;
  eventTypes?: string[];
  severities?: string[];
  updatedAt?: string;
}

export interface NotificationRoutingSettings {
  enabled: boolean;
  routes: NotificationRoute[];
  origin?: string;
  updatedAt?: string;
}

export interface NotificationDelivery {
  id: string;
  notificationId?: string;
  buildId?: string;
  automationNodeId?: string;
  routeId: string;
  routeName?: string;
  kind?: string;
  status: string;
  attempt?: number;
  httpStatus?: number;
  error?: string;
  createdAt?: string;
  updatedAt?: string;
  lastAttemptAt?: string;
  deliveredAt?: string;
}

export interface AutomationWorkflowNode {
  id: string;
  kind: string;
  name: string;
  config?: JSONObject;
}

export interface AutomationWorkflowEdge {
  id: string;
  source: string;
  target: string;
}

export interface AutomationWorkflow {
  version: number;
  nodes: AutomationWorkflowNode[];
  edges: AutomationWorkflowEdge[];
  origin?: string;
  updatedAt?: string;
}

export interface AutomationNodeRun {
  nodeId: string;
  kind: string;
  name: string;
  status: string;
  startedAt?: string;
  completedAt?: string;
  error?: string;
  metadata?: Record<string, string>;
}

export interface BuildAutomationRuns {
  buildId?: string;
  workflowVersion?: number;
  nodes: AutomationNodeRun[];
}

export interface ManifestDryRunResult {
  valid: boolean;
  errors?: string[];
  buildLock?: BuildLock;
  configFiles?: ResolvedConfigFile[];
}

export interface ExecutionGraphNode {
  id: string;
  kind: string;
  title: string;
  status: string;
  summary?: string;
  startedAt?: string;
  completedAt?: string;
  error?: string;
  metadata?: Record<string, string>;
}

export interface ExecutionGraphEdge {
  id: string;
  source: string;
  target: string;
}

export interface ExecutionGraph {
  schemaVersion?: string;
  buildId?: string;
  updatedAt?: string;
  nodes: ExecutionGraphNode[];
  edges: ExecutionGraphEdge[];
}

export interface ReleaseCheckItem {
  id: string;
  stage: string;
  title: string;
  status: string;
  reason?: string;
}

export interface ReleaseCheckSummary {
  buildId?: string;
  stage?: string;
  previewReady?: boolean;
  releaseReady?: boolean;
  blockingCount?: number;
  firstBlockedId?: string;
  firstBlockedStage?: string;
  firstBlockedTitle?: string;
  firstBlockedReason?: string;
}

export interface ReleaseCheckResult {
  buildId?: string;
  stage?: string;
  previewReady: boolean;
  releaseReady: boolean;
  blockingCount: number;
  checks: ReleaseCheckItem[];
}

export interface BuildLogEntry {
  time?: string;
  source?: string;
  message: string;
  sequence?: number;
  requestId?: string;
  correlationId?: string;
}

export interface ResolvedComponent {
  id: string;
  type?: string;
  version?: string;
  source?: ComponentSource;
  uri?: string;
  sha256?: string;
  required?: boolean;
  targetPath?: string;
  extract?: boolean;
  sourceIdentity?: ComponentSourceIdentity;
}

export interface BuildLock {
  buildId?: string;
  productId?: string;
  target?: string;
  profile?: string;
  customer?: string;
  version?: string;
  releaseChannel?: string;
  config?: JSONObject;
  components?: ResolvedComponent[];
  workloads?: Workload[];
  templates?: Record<string, string>;
  configFiles?: ResolvedConfigFile[];
  linuxRuntime?: {
    preservePaths?: string[];
  };
  windowsInstaller?: {
    engine?: string;
    metadata?: WindowsInstallerMetadata;
    iconUri?: string;
    iconSha256?: string;
  };
  gitlabPipeline?: {
    providerId?: string;
    projectId?: number;
    projectPath?: string;
    ref?: string;
    commitSha?: string;
    pipelineId?: number;
    pipelineUrl?: string;
    compatibilityId?: string;
  };
}

export interface BuildRecord {
  id: string;
  productId: string;
  target: string;
  profile?: string;
  customer?: string;
  version: string;
  releaseChannel?: string;
  status: string;
  kind?: "candidate" | "release_repackage";
  qaQualification?: BuildQAQualification;
  productReleaseId?: string;
  parentBuildId?: string;
  buildLockHash?: string;
  releaseDocsSha256?: string;
  smokeVerified?: boolean;
  attempt?: number;
  runnerId?: string;
  nomadJobId?: string;
  artifactUri?: string;
  downloadUrl?: string;
  downloadPolicy?: string;
  artifactUploadId?: string;
  artifactSha256?: string;
  artifactSize?: number;
  checksumUploadId?: string;
  artifactVerifiedAt?: string;
  artifactVerificationStatus?: string;
  windowsSigningRequested?: boolean;
  windowsSigningApplied?: boolean;
  windowsSigningStatus?: string;
  releaseReady?: boolean;
  error?: string;
  variables?: JSONObject;
  componentVersions?: Record<string, string>;
  finalConfig?: JSONObject;
  components?: ResolvedComponent[];
  workloads?: Workload[];
  buildLock?: BuildLock;
  createdAt?: string;
  updatedAt?: string;
  approvedAt?: string;
  validatedAt?: string;
  publishedAt?: string;
  canceledAt?: string;
  schedulerLog?: string;
  logs?: BuildLogEntry[];
  releaseCheckSummary?: ReleaseCheckSummary;
  automationWorkflowVersion?: number;
  automationWorkflowSnapshot?: AutomationWorkflow;
  automationNodeRuns?: AutomationNodeRun[];
}

export interface ServerCapabilities {
  windowsSigningConfigured: boolean;
}

export interface UploadRecord {
  kind?: string;
  buildId?: string;
  id: string;
  fileName: string;
  name?: string;
  uri: string;
  downloadUrl?: string;
  sha256?: string;
  size?: number;
  contentType?: string;
  downloadPolicy?: string;
  retentionDays?: number;
  expiresAt?: string;
  retentionUntil?: string;
  retentionStatus?: string;
  requestId?: string;
  correlationId?: string;
  metadata?: Record<string, string>;
  createdAt?: string;
}

export interface RunnerStatus {
  id?: string;
  runnerId: string;
  name?: string;
  hostname?: string;
  target?: string;
  status: string;
  currentBuildId?: string;
  currentBuildState?: string;
  lastHeartbeatAt?: string;
  lastClaimAt?: string;
  lastLogAt?: string;
  runningBuilds?: number;
  completedBuilds?: number;
  failedBuilds?: number;
  recentMessages?: BuildLogEntry[];
}

export interface AuditEvent {
  id: string;
  time: string;
  createdAt?: string;
  action: string;
  actorId: string;
  actor?: string;
  actorRole?: string;
  resourceType: string;
  resourceId: string;
  productId?: string;
  buildId?: string;
  uploadId?: string;
  requestId?: string;
  correlationId?: string;
  status: string;
  summary: string;
  metadata?: Record<string, string>;
}

export interface NotificationItem {
  id: string;
  createdAt: string;
  readAt?: string | null;
  type: string;
  severity: string;
  title: string;
  message: string;
  resourceType?: string;
  resourceId?: string;
  productId?: string;
  buildId?: string;
  uploadId?: string;
  runnerId?: string;
  actionUrl?: string;
  metadata?: Record<string, string>;
}

export interface ManifestRevision {
  id: string;
  revisionId?: string;
  revision?: string;
  actorId?: string;
  productId: string;
  hash: string;
  summary: string;
  manifest?: JSONObject;
  createdAt: string;
}

export interface OverlayRecord {
  name: string;
  kind?: string;
  file?: string;
  data?: JSONObject;
}

export interface BuildQAQualification {
  status: "unverified" | "release_eligible" | "rejected";
  eligibleChannels?: string[];
  summary?: string;
  testReportUrl?: string;
  knownIssues?: string;
  verifiedBy?: string;
  verifiedAt?: string;
}
