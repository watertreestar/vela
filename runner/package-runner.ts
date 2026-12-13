import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { constants, createReadStream, createWriteStream } from "node:fs";
import {
  cp,
  chmod,
  copyFile,
  lstat,
  mkdir,
  open,
  readFile,
  readdir,
  rm,
  stat,
  writeFile,
  type FileHandle,
} from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { Readable } from "node:stream";
import { pipeline } from "node:stream/promises";
import type { ReadableStream as NodeWebReadableStream } from "node:stream/web";
import { fileURLToPath } from "node:url";
import {
  canonicalBuildLockHash, releaseDocsSHA256, releaseDocumentFiles, renderTemplate,
  safeTemplatePath, verifyLinuxReleaseArchive, verifyWindowsExecutable, writeReleaseDocuments,
  type ReleaseDocsSnapshot,
} from "./repackage.ts";
import { extractArchiveSafely, validateSafePackagePath } from "./archive-extract.ts";
import { renderWorkloadFiles, type PipelinePlan } from "./dagger/linux-package.ts";
import { buildWindowsInstaller, type LockedWindowsInstaller } from "./windows-installer.ts";

export interface ComponentSourceIdentity {
  providerId?: string;
  imageRepository?: string;
  imageDigest?: string;
  deliveryMode?: string;
  platform?: string;
  mediaType?: string;
  imageSize?: number;
  s3ProviderId?: string;
  storageLocation?: { providerId: string; backend: string; objectKey: string; versionId?: string };
}


export interface ComponentSource {
  kind?: string;
  uploadId?: string;
}

export interface RunnerComponent {
  id: string;
  type?: string;
  uri?: string;
  sha256?: string;
  targetPath?: string;
  extract?: boolean;
  source?: ComponentSource;
  sourceIdentity?: ComponentSourceIdentity;
  [key: string]: unknown;
}

export interface RunnerConfigFile {
  path: string;
  content: string;
  sha256?: string;
  sourceScope?: string;
  sourceScopeName?: string;
  renderTemplate?: boolean;
}

export interface RunnerBuildLock {
  components?: RunnerComponent[];
  productId?: string;
  target?: string;
  profile?: string;
  customer?: string;
  version?: string;
  windowsSigningRequested?: boolean;
  windowsSigningStatus?: string;
  config?: Record<string, unknown>;
  templates?: Record<string, string>;
  configFiles?: RunnerConfigFile[];
  linuxRuntime?: { preservePaths?: string[] };
  windowsInstaller?: LockedWindowsInstaller;
  workloads?: unknown[];
}

export interface RunnerBuild {
  id: string;
  kind?: "candidate" | "release_repackage";
  parentBuildId?: string;
  productReleaseId?: string;
  buildLockHash?: string;
  releaseDocsSha256?: string;
  releaseDocs?: ReleaseDocsSnapshot;
  productId?: string;
  target?: string;
  profile?: string;
  customer?: string;
  version?: string;
  windowsSigningRequested?: boolean;
  windowsSigningStatus?: string;
  releaseChannel?: string;
  finalConfig?: Record<string, unknown>;
  variables?: Record<string, unknown>;
  components?: RunnerComponent[];
  workloads?: unknown[];
  buildLock?: RunnerBuildLock;
}

export interface UploadResponse {
  uri: string;
  [key: string]: unknown;
}

export interface RunnerTaskRequestOptions {
  operation: "claim" | "heartbeat" | "complete" | string;
  buildID?: string;
  runnerID?: string;
  target?: string;
  message?: string;
  completion?: Record<string, unknown>;
  authRequired?: boolean;
}

export interface RunnerTaskRequestPayload {
  pathname: string;
  body: Record<string, unknown> | undefined;
}

interface SecretLoadOptions {
  secretsDir?: string;
  tokenFile?: string;
  required?: boolean;
}

interface BuildSecretsLoadOptions {
  secretsDir?: string;
  secretsFile?: string;
}

interface CommandResult {
  ok: boolean;
  output: string;
}

interface PathStatsResult {
  path: string;
  exists: boolean;
  files: number;
  directories: number;
  bytes: number;
  truncated: boolean;
  error: string;
}

interface CacheSnapshot {
  runnerId: string;
  target: string;
  capturedAt: string;
  scanFileLimit: number;
  stage?: string;
  entries: Array<PathStatsResult & { name: string }>;
}

interface OCIArchiveIndex {
  manifests?: Array<{ digest?: string }>;
}

interface APIErrorPayload {
  error?: string | { message?: string; code?: string };
}

const API_URL = process.env.PACKAGING_API_URL || "http://localhost:8080";
const RUNNER_ID = process.env.RUNNER_ID || `runner-${process.pid}`;
const TARGET = process.env.TARGET || "";
const RUNNER_DIR = path.dirname(fileURLToPath(import.meta.url));
let runnerBearer: string | undefined;
let executionCapability: string | undefined;

function errorMessageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function resolveSafeSecretFilePath(secretsDir: string, fileName: string, envVarName: string): string {
  const name = String(fileName || "").trim();
  if (!name || path.isAbsolute(name) || name === "." || name === ".." || name.includes("/") || name.includes("\\")) {
    throw new Error(`${envVarName} must be a safe relative file name`);
  }
  return path.resolve(secretsDir, name);
}

export function resolveRunnerTokenPath(secretsDir: string, tokenFile: string): string {
  return resolveSafeSecretFilePath(secretsDir, tokenFile, "PACKAGING_API_TOKEN_FILE");
}

export async function loadBuildSecretsFromFile({
  secretsDir = process.env.NOMAD_SECRETS_DIR || "",
  secretsFile = process.env.PACKAGING_BUILD_SECRETS_FILE || "vela-build-secrets.json",
}: BuildSecretsLoadOptions = {}): Promise<Record<string, string>> {
  if (!secretsDir) {
    return {};
  }
  const secretsPath = resolveSafeSecretFilePath(secretsDir, secretsFile, "PACKAGING_BUILD_SECRETS_FILE");
  let raw: string;
  try {
    raw = await readFile(secretsPath, "utf8");
  } catch (err) {
    const code = (err as NodeJS.ErrnoException | null)?.code;
    if (code === "ENOENT") {
      return {};
    }
    throw new Error(`failed to read build secrets file: ${errorMessageOf(err)}`);
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch (err) {
    throw new Error(`invalid build secrets JSON: ${errorMessageOf(err)}`);
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new Error("build secrets file must contain a JSON object");
  }
  const secrets: Record<string, string> = {};
  for (const [key, value] of Object.entries(parsed as Record<string, unknown>)) {
    if (typeof value !== "string") {
      throw new Error(`build secret value for ${key} must be a string`);
    }
    secrets[key] = value;
  }
  return secrets;
}

export async function loadRunnerBearer({
  secretsDir = process.env.NOMAD_SECRETS_DIR || "",
  tokenFile = process.env.PACKAGING_API_TOKEN_FILE || "vela-runner-auth",
  required = process.env.RUNNER_AUTH_REQUIRED === "true",
}: SecretLoadOptions = {}): Promise<string> {
  if (!secretsDir) {
    if (required) throw new Error("runner bearer is required but NOMAD_SECRETS_DIR is unavailable");
    return "";
  }
  const tokenPath = resolveRunnerTokenPath(secretsDir, tokenFile);
  try {
    const token = (await readFile(tokenPath, "utf8")).trim();
    if (!token) throw new Error("runner bearer file is empty");
    return token;
  } catch (err) {
    if (required) throw new Error(`runner bearer is unavailable: ${errorMessageOf(err)}`);
    return "";
  }
}

export function setRunnerBearerForTest(value: string | null | undefined): void {
  runnerBearer = value || "";
}

export async function loadExecutionCapability({
  secretsDir = process.env.NOMAD_SECRETS_DIR || "",
  tokenFile = process.env.RUNNER_EXECUTION_FILE || "vela-runner-execution",
  required = process.env.RUNNER_AUTH_REQUIRED === "true",
}: SecretLoadOptions = {}): Promise<string> {
  if (!secretsDir) {
    if (required) throw new Error("runner execution capability is required but NOMAD_SECRETS_DIR is unavailable");
    return "";
  }
  const tokenPath = resolveRunnerTokenPath(secretsDir, tokenFile);
  try {
    const token = (await readFile(tokenPath, "utf8")).trim();
    if (!token) throw new Error("runner execution capability file is empty");
    return token;
  } catch (err) {
    if (required) throw new Error(`runner execution capability is unavailable: ${errorMessageOf(err)}`);
    return "";
  }
}

export function setExecutionCapabilityForTest(value: string | null | undefined): void {
  executionCapability = value || "";
}

function runnerHeaders(headers: HeadersInit = {}): Record<string, string> {
  const result: Record<string, string> = {};
  const normalized = new Headers(headers);
  if (runnerBearer) normalized.set("Authorization", `Bearer ${runnerBearer}`);
  if (executionCapability) normalized.set("X-Runner-Execution", executionCapability);
  normalized.forEach((value, key) => {
    result[key] = value;
  });
  return result;
}

function apiErrorMessage(payload: APIErrorPayload | null, fallback: string): string {
  const error = payload?.error;
  if (typeof error === "string" && error.trim()) return error;
  if (error && typeof error === "object") {
    if (typeof error.message === "string" && error.message.trim()) return error.message;
    if (typeof error.code === "string" && error.code.trim()) return error.code;
    return JSON.stringify(error);
  }
  return fallback;
}

export async function request<T = unknown>(pathname: string, options: RequestInit = {}): Promise<T | null> {
  const merged = new Headers(options.headers);
  if (!merged.has("Content-Type")) {
    merged.set("Content-Type", "application/json");
  }
  const response = await fetch(`${API_URL}${pathname}`, {
    ...options,
    headers: runnerHeaders(merged),
    redirect: "error",
  });
  if (response.status === 204) return null;
  const payload = (await response.json().catch(() => null)) as (T & APIErrorPayload) | null;
  if (!response.ok) {
    throw new Error(apiErrorMessage(payload, `request failed: ${response.status}`));
  }
  return payload;
}

export async function upload(filePath: string, buildID = "", kind = ""): Promise<UploadResponse> {
  const authRequired = process.env.RUNNER_AUTH_REQUIRED === "true";
  if (authRequired && (!buildID || !["final", "checksum"].includes(kind))) {
    throw new Error("auth-required runner output must be a build-scoped final or checksum artifact");
  }
  const form = new FormData();
  const data = await readFile(filePath);
  form.append("file", new Blob([data]), path.basename(filePath));
  const endpoint = buildID && kind ? `/api/runner/tasks/${buildID}/artifacts/${kind}` : "/api/uploads";
  const response = await fetch(`${API_URL}${endpoint}`, {
    method: "POST",
    body: form,
    headers: runnerHeaders(),
    redirect: "error",
  });
  const payload = (await response.json().catch(() => null)) as (UploadResponse & APIErrorPayload) | null;
  if (!response.ok || !payload) {
    throw new Error(apiErrorMessage(payload, `upload failed: ${response.status}`));
  }
  return payload;
}

function run(command: string, args: string[], cwd: string): CommandResult {
  const result = spawnSync(command, args, {
    cwd,
    encoding: "utf8",
    shell: false,
    stdio: "pipe",
  });
  return {
    ok: result.status === 0,
    output: [result.stdout, result.stderr].filter(Boolean).join("\n").trim(),
  };
}

function runShell(command: string, cwd: string, env: Record<string, string> = {}): CommandResult {
  const result = spawnSync(command, {
    cwd,
    encoding: "utf8",
    shell: true,
    stdio: "pipe",
    env: {
      ...process.env,
      ...env,
    },
  });
  return {
    ok: result.status === 0,
    output: [result.stdout, result.stderr].filter(Boolean).join("\n").trim(),
  };
}

async function log(build: RunnerBuild, message: string): Promise<void> {
  console.log(message);
  await request(`/api/builds/${build.id}/logs`, {
    method: "POST",
    body: JSON.stringify({ source: RUNNER_ID, message }),
  });
}

export function runnerTaskRequest({
  operation,
  buildID,
  runnerID = RUNNER_ID,
  target = TARGET,
  message,
  completion,
  authRequired = process.env.RUNNER_AUTH_REQUIRED === "true",
}: RunnerTaskRequestOptions): RunnerTaskRequestPayload {
  if (authRequired && !buildID) throw new Error("BUILD_ID is required");
  if (operation === "claim") {
    return authRequired
      ? { pathname: `/api/runner/tasks/${buildID}/claim`, body: {} }
      : { pathname: "/api/runner/tasks/claim", body: { runnerId: runnerID, target } };
  }
  if (operation === "heartbeat") {
    return authRequired
      ? { pathname: `/api/runner/tasks/${buildID}/heartbeat`, body: { message } }
      : { pathname: "/api/runner/heartbeat", body: { runnerId: runnerID, buildId: buildID, target, message } };
  }
  if (operation === "complete") {
    return { pathname: `/api/runner/tasks/${buildID}/complete`, body: completion };
  }
  throw new Error(`unsupported runner task operation: ${operation}`);
}

async function heartbeat(build: RunnerBuild, message: string): Promise<void> {
  const taskRequest = runnerTaskRequest({ operation: "heartbeat", buildID: build.id, message });
  await request(taskRequest.pathname, {
    method: "POST",
    body: JSON.stringify(taskRequest.body),
  });
}

async function writeJSON(file: string, value: unknown): Promise<void> {
  await writeFile(file, JSON.stringify(value, null, 2));
}

function secretEnvName(name: string): string {
  const prefix = process.env.SECRET_ENV_PREFIX || "PACKAGING_SECRET_";
  return `${prefix}${String(name || "")
    .trim()
    .toUpperCase()
    .replace(/[^A-Z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")}`;
}

function parseSecretRef(value: string): string {
  const trimmed = String(value || "").trim();
  if (trimmed.startsWith("secret://")) return trimmed.slice("secret://".length).trim();
  if (trimmed.startsWith("secret:")) return trimmed.slice("secret:".length).trim();
  return "";
}

function lookupSecretValue(envName: string, fileSecrets: Record<string, string>): string {
  if (Object.hasOwn(fileSecrets, envName)) {
    return fileSecrets[envName];
  }
  if (envName in process.env) {
    return process.env[envName] || "";
  }
  throw new Error(`missing secret environment ${envName}`);
}

export function resolveSecretRefs(
  value: unknown,
  stats: { count: number } = { count: 0 },
  fileSecrets: Record<string, string> = {},
): unknown {
  if (typeof value === "string") {
    const name = parseSecretRef(value);
    if (!name) return value;
    const envName = secretEnvName(name);
    const secretValue = lookupSecretValue(envName, fileSecrets);
    stats.count += 1;
    return secretValue;
  }
  if (Array.isArray(value)) {
    return value.map((item) => resolveSecretRefs(item, stats, fileSecrets));
  }
  if (value && typeof value === "object") {
    return Object.fromEntries(
      Object.entries(value as Record<string, unknown>).map(([key, child]) => [key, resolveSecretRefs(child, stats, fileSecrets)]),
    );
  }
  return value;
}

export function resolveInlineSecretRefs(
  text: string,
  stats: { count: number } = { count: 0 },
  fileSecrets: Record<string, string> = {},
): string {
  if (!text.includes("secret:")) return text;
  return text.replace(/secret:(?:\/\/)?([A-Za-z0-9._/-]+)/g, (_match, rawName: string) => {
    const name = String(rawName || "").trim();
    if (!name) return _match;
    const envName = secretEnvName(name);
    const secretValue = lookupSecretValue(envName, fileSecrets);
    stats.count += 1;
    return secretValue;
  });
}

async function resolveBuildSecrets(
  build: RunnerBuild,
  fileSecrets?: Record<string, string>,
): Promise<RunnerBuild> {
  const loadedSecrets = fileSecrets ?? (await loadBuildSecretsFromFile());
  const stats = { count: 0 };
  const resolved: RunnerBuild = {
    ...build,
    finalConfig: resolveSecretRefs(build.finalConfig || {}, stats, loadedSecrets) as Record<string, unknown>,
    variables: resolveSecretRefs(build.variables || {}, stats, loadedSecrets) as Record<string, unknown>,
    workloads: resolveSecretRefs(build.workloads || build.buildLock?.workloads || [], stats, loadedSecrets) as unknown[],
  };
  await log(build, `secrets resolved: ${stats.count} reference(s)`);
  return resolved;
}

async function pathStats(root: string, limit: number): Promise<PathStatsResult> {
  const result: PathStatsResult = {
    path: root,
    exists: false,
    files: 0,
    directories: 0,
    bytes: 0,
    truncated: false,
    error: "",
  };
  if (!root) return result;
  try {
    const rootStat = await stat(root);
    result.exists = true;
    if (rootStat.isFile()) {
      result.files = 1;
      result.bytes = rootStat.size;
      return result;
    }
    if (!rootStat.isDirectory()) return result;
    const queue = [root];
    while (queue.length > 0) {
      const current = queue.shift() as string;
      let entries;
      try {
        entries = await readdir(current, { withFileTypes: true });
      } catch (err) {
        result.error = errorMessageOf(err);
        continue;
      }
      for (const entry of entries) {
        const entryPath = path.join(current, entry.name);
        if (entry.isDirectory()) {
          result.directories += 1;
          queue.push(entryPath);
          continue;
        }
        if (!entry.isFile()) continue;
        const entryStat = await stat(entryPath).catch(() => null);
        result.files += 1;
        result.bytes += entryStat?.size || 0;
        if (result.files >= limit) {
          result.truncated = true;
          return result;
        }
      }
    }
    return result;
  } catch (err) {
    result.error = errorMessageOf(err);
    return result;
  }
}

async function collectCacheSnapshot(workspace: string): Promise<CacheSnapshot> {
  const configuredLimit = Number(process.env.RUNNER_CACHE_SCAN_FILE_LIMIT || 5000);
  const limit = Number.isFinite(configuredLimit) && configuredLimit > 0 ? configuredLimit : 5000;
  const paths: Array<[string, string | undefined]> = [
    ["bun", process.env.BUN_INSTALL_CACHE_DIR],
    ["xdg", process.env.XDG_CACHE_HOME],
    ["dagger", process.env.DAGGER_CACHE_DIR],
    ["artifacts", process.env.ARTIFACT_ROOT],
    ["components", workspace ? path.join(workspace, "context", "components") : ""],
  ];
  const entries: Array<PathStatsResult & { name: string }> = [];
  for (const [name, root] of paths) {
    entries.push({ name, ...(await pathStats(root || "", limit)) });
  }
  return {
    runnerId: RUNNER_ID,
    target: TARGET,
    capturedAt: new Date().toISOString(),
    scanFileLimit: limit,
    entries,
  };
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes}B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)}KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)}MB`;
}

function cacheSummary(snapshot: CacheSnapshot): string {
  return snapshot.entries
    .map((entry) => {
      if (!entry.path) return `${entry.name}=unconfigured`;
      if (!entry.exists) return `${entry.name}=missing`;
      const truncated = entry.truncated ? "+" : "";
      const error = entry.error ? ` error=${entry.error}` : "";
      return `${entry.name}=${formatBytes(entry.bytes)}/${entry.files}${truncated} files${error}`;
    })
    .join("; ");
}

async function reportCacheSnapshot(build: RunnerBuild, workspace: string, stage: string): Promise<CacheSnapshot> {
  const snapshot = await collectCacheSnapshot(workspace);
  snapshot.stage = stage;
  await writeJSON(path.join(workspace, "context", "rendered", `runner-cache-${stage}.json`), snapshot);
  const summary = cacheSummary(snapshot);
  await log(build, `cache ${stage}: ${summary}`);
  await heartbeat(build, `cache ${stage}: ${summary}`);
  return snapshot;
}

async function sha256(file: string): Promise<string> {
  const hash = createHash("sha256");
  for await (const chunk of createReadStream(file)) hash.update(chunk);
  return hash.digest("hex");
}

async function restoreWritablePermissions(targetPath: string): Promise<void> {
  const info = await lstat(targetPath).catch((err: NodeJS.ErrnoException) => {
    if (err.code === "ENOENT") return null;
    throw err;
  });
  if (!info || info.isSymbolicLink()) return;
  if (info.isDirectory()) {
    await chmod(targetPath, 0o700).catch(() => {});
    const entries = await readdir(targetPath);
    for (const entry of entries) {
      await restoreWritablePermissions(path.join(targetPath, entry));
    }
    return;
  }
  if (info.isFile()) {
    await chmod(targetPath, 0o600).catch(() => {});
  }
}

export async function removeWorkspaceSafely(dir: string): Promise<void> {
  const info = await lstat(dir).catch((err: NodeJS.ErrnoException) => {
    if (err.code === "ENOENT") return null;
    throw err;
  });
  if (!info) return;
  await restoreWritablePermissions(dir);
  await rm(dir, { recursive: true, force: true });
}

async function prepareWorkspace(build: RunnerBuild): Promise<string> {
  const dir = path.join(os.tmpdir(), `packaging-${build.id}`);
  await removeWorkspaceSafely(dir);
  await mkdir(path.join(dir, "context"), { recursive: true });
  await mkdir(path.join(dir, "context", "components"), { recursive: true });
  await mkdir(path.join(dir, "context", "rendered"), { recursive: true });
  await mkdir(path.join(dir, "output"), { recursive: true });
  if (build.kind !== "release_repackage") {
    await copyFile(
      path.join(RUNNER_DIR, "fixtures", "linux_package_packager.py"),
      path.join(dir, "context", "rendered", "linux_package_packager.py"),
    );
  }
  await writeJSON(path.join(dir, "context", "build-lock.json"), build.buildLock);
  await writeJSON(path.join(dir, "context", "final-config.json"), build.finalConfig);
  await writeJSON(path.join(dir, "context", "build-info.json"), {
    buildId: build.id,
    productId: build.productId,
    target: build.target,
    profile: build.profile,
    customer: build.customer,
    version: build.version,
    releaseChannel: build.releaseChannel || "preview",
    components: build.components,
    workloads: build.workloads || build.buildLock?.workloads || [],
    runnerId: RUNNER_ID,
    createdAt: new Date().toISOString(),
  });
  if (build.kind !== "release_repackage" && process.env.LSAPCTL_SOURCE_DIR) {
    await cp(process.env.LSAPCTL_SOURCE_DIR, path.join(dir, "context", "lsapctl-src"), {
      recursive: true,
      force: true,
      filter: (source) => !source.includes(`${path.sep}.git${path.sep}`),
    });
  }
  return dir;
}

function fileNameForComponent(component: RunnerComponent): string {
  const uriName = decodeURIComponent((component.uri || "").split(/[/?#]/).pop() || "");
  if (uriName && !uriName.includes(":")) {
    return sanitizeFileName(`${component.id}-${uriName}`);
  }
  return `${component.id}.artifact`;
}

function sanitizeFileName(value: string): string {
  return value.replace(/[<>:"/\\|?*]+/g, "_");
}

function s3DownloadURL(uri: string): string {
  const publicURL = process.env.S3_PUBLIC_URL || process.env.MINIO_PUBLIC_URL || "";
  if (!publicURL) return "";
  return `${publicURL.replace(/\/$/, "")}/${uri.replace(/^(?:s3|minio):\/\//, "")}`;
}

function downloadHeaders(url: string): Record<string, string> {
  return new URL(url).origin === new URL(API_URL).origin ? runnerHeaders({}) : {};
}

export async function downloadToFile(url: string, target: string): Promise<void> {
  const response = await fetch(url, { headers: downloadHeaders(url), redirect: "error" });
  if (!response.ok) {
    throw new Error(`download failed ${response.status}: ${url}`);
  }
  if (!response.body) throw new Error(`download returned no body: ${url}`);
  await pipeline(Readable.fromWeb(response.body as unknown as NodeWebReadableStream), createWriteStream(target, { flags: "w" }));
}

function tarString(buffer: Buffer, start: number, length: number): string {
  return buffer.subarray(start, start + length).toString("utf8").replace(/\0.*$/, "").trim();
}

function tarSize(buffer: Buffer): number {
  const raw = buffer.subarray(124, 136);
  if ((raw[0] & 0x80) !== 0) {
    let value = BigInt(raw[0] & 0x7f);
    for (const byte of raw.subarray(1)) value = (value << 8n) | BigInt(byte);
    if (value > BigInt(Number.MAX_SAFE_INTEGER)) throw new Error("OCI archive tar size is too large");
    return Number(value);
  }
  const value = tarString(buffer, 124, 12).replace(/\s/g, "");
  if (!/^[0-7]+$/.test(value || "0")) throw new Error("OCI archive contains an invalid tar size");
  return Number.parseInt(value || "0", 8);
}

async function hashFileRange(handle: FileHandle, offset: number, size: number): Promise<string> {
  const hash = createHash("sha256");
  const chunk = Buffer.alloc(Math.min(1024 * 1024, Math.max(1, size)));
  let position = offset;
  let remaining = size;
  while (remaining > 0) {
    const length = Math.min(chunk.length, remaining);
    const { bytesRead } = await handle.read(chunk, 0, length, position);
    if (bytesRead <= 0) throw new Error("OCI archive entry ended unexpectedly");
    hash.update(chunk.subarray(0, bytesRead));
    position += bytesRead;
    remaining -= bytesRead;
  }
  return hash.digest("hex");
}

export async function verifyOCIArchive(file: string, expectedDigest: string | undefined): Promise<boolean> {
  const normalizedDigest = String(expectedDigest || "").toLowerCase();
  if (!/^sha256:[a-f0-9]{64}$/.test(normalizedDigest)) throw new Error("locked image digest is invalid");
  const handle = await open(file, "r");
  try {
    const info = await handle.stat();
    let offset = 0;
    let index: OCIArchiveIndex | undefined;
    let manifestVerified = false;
    while (offset + 512 <= info.size) {
      const header = Buffer.alloc(512);
      const { bytesRead } = await handle.read(header, 0, 512, offset);
      if (bytesRead !== 512) throw new Error("OCI archive has a truncated tar header");
      if (header.every((value) => value === 0)) break;
      const baseName = tarString(header, 0, 100);
      const prefix = tarString(header, 345, 155);
      const name = prefix ? `${prefix}/${baseName}` : baseName;
      const normalized = path.posix.normalize(name);
      if (!name || name.startsWith("/") || normalized !== name || normalized.startsWith("../")) {
        throw new Error("OCI archive contains an unsafe path");
      }
      const size = tarSize(header);
      const bodyOffset = offset + 512;
      if (!Number.isSafeInteger(size) || size < 0 || bodyOffset + size > info.size) {
        throw new Error("OCI archive entry exceeds the archive boundary");
      }
      if (name === "index.json") {
        if (size > 1024 * 1024) throw new Error("OCI archive index is too large");
        const payload = Buffer.alloc(size);
        const result = await handle.read(payload, 0, size, bodyOffset);
        if (result.bytesRead !== size) throw new Error("OCI archive index is truncated");
        index = JSON.parse(payload.toString("utf8")) as OCIArchiveIndex;
      }
      if (name === `blobs/sha256/${normalizedDigest.slice(7)}`) {
        const digest = await hashFileRange(handle, bodyOffset, size);
        if (`sha256:${digest}` !== normalizedDigest) throw new Error("OCI archive manifest digest mismatch");
        manifestVerified = true;
      }
      offset = bodyOffset + Math.ceil(size / 512) * 512;
    }
    if (!index?.manifests?.some((item) => String(item?.digest || "").toLowerCase() === normalizedDigest)) {
      throw new Error("OCI archive index does not reference the locked image digest");
    }
    if (!manifestVerified) throw new Error("OCI archive does not contain the locked image manifest");
    return true;
  } finally {
    await handle.close();
  }
}

async function resolveLocalArtifact(uri: string, target: string): Promise<boolean> {
  const root = process.env.ARTIFACT_ROOT;
  if (!root) return false;
  const relative = uri.replace(/^[a-z0-9-]+:\/\//i, "");
  const source = path.join(root, relative);
  if (relative.includes("*")) {
    const directory = path.dirname(source);
    const pattern = new RegExp(
      `^${path.basename(source).split("*").map(escapeRegExp).join(".*")}$`,
    );
    const entries = await readdir(directory);
    const match = entries.find((entry) => pattern.test(entry));
    if (!match) {
      throw new Error(`artifact wildcard did not match: ${uri}`);
    }
    await copyFile(path.join(directory, match), target);
    return true;
  }
  await copyFile(source, target);
  return true;
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export async function downloadComponents(build: RunnerBuild, workspace: string): Promise<void> {
  const componentsDir = path.join(workspace, "context", "components");
  const lockedComponents = new Map((build.buildLock?.components || []).map((component) => [component.id, component]));
  const repackage = build.kind === "release_repackage";
  const manifest: Array<Record<string, unknown>> = [];
  const inputs = repackage ? build.buildLock?.components || [] : build.components || [];
  for (const component of inputs) {
    if (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(component.id) || component.id === "." || component.id === "..") {
      throw new Error("component id is not a safe file name");
    }
    if (repackage && (!component.uri || /[?*]/.test(component.uri) || !/^[a-f0-9]{64}$/i.test(component.sha256 || ""))) {
      throw new Error(`repackage component is not exactly locked: ${component.id}`);
    }
    if (!component.uri) {
      await log(build, `component skipped: ${component.id} has no uri`);
      continue;
    }
    const locked = lockedComponents.get(component.id);
    const imageSource = ["gitlab-container-image", "oci-image"].includes(locked?.source?.kind || "");
    if (imageSource && locked?.sourceIdentity?.deliveryMode === "reference") {
      const reference = await request<Record<string, unknown>>(`/api/runner/tasks/${build.id}/components/${encodeURIComponent(component.id)}/download`);
      if (!reference || reference.image !== locked.uri || reference.digest !== locked.sourceIdentity.imageDigest ||
          reference.platform !== locked.sourceIdentity.platform || reference.mediaType !== locked.sourceIdentity.mediaType ||
          reference.manifestSize !== locked.sourceIdentity.imageSize) {
        throw new Error(`OCI reference does not match lock: ${component.id}`);
      }
      manifest.push({ ...component, image: String(locked.uri).replace(/^docker:\/\//, ""), file: null });
      continue;
    }
    if (imageSource && locked?.sourceIdentity?.deliveryMode === "online") {
      if (!/^sha256:[a-f0-9]{64}$/i.test(locked.sourceIdentity.imageDigest || "")) throw new Error("online image is not digest pinned");
      manifest.push({ ...component, image: `${locked.sourceIdentity.imageRepository}@${locked.sourceIdentity.imageDigest}`, file: null });
      await log(build, `container image locked for online delivery: ${component.id}@${locked.sourceIdentity.imageDigest}`);
      continue;
    }
    const target = path.join(componentsDir, imageSource ? `${component.id}.oci.tar` : fileNameForComponent(component));
    const s3Component = component.uri.startsWith("s3://") || component.uri.startsWith("minio://");
    if (locked?.source?.kind === "manual-upload" && locked.source.uploadId && locked.sha256 && locked.uri === component.uri) {
      await downloadToFile(
        `${API_URL}/api/runner/tasks/${build.id}/inputs/${encodeURIComponent(locked.source.uploadId)}/download`,
        target,
      );
    } else if (locked?.sourceIdentity?.providerId || locked?.sourceIdentity?.s3ProviderId || locked?.sourceIdentity?.storageLocation || (s3Component && locked?.sha256)) {
      await downloadToFile(
        `${API_URL}/api/runner/tasks/${build.id}/components/${encodeURIComponent(component.id)}/download`,
        target,
      );
    } else if (component.uri.startsWith("http://") || component.uri.startsWith("https://")) {
      await downloadToFile(component.uri, target);
    } else if (component.uri.startsWith("local-upload://")) {
      if (!locked || locked.uri !== component.uri || !locked.sha256) {
        throw new Error(`component ${component.id} is not a locked local upload`);
      }
      await downloadToFile(
        `${API_URL}/api/runner/tasks/${build.id}/inputs/${locked.source?.uploadId || component.uri.split("//")[1].split("/")[0]}/download`,
        target,
      );
    } else if (s3Component && (process.env.S3_PUBLIC_URL || process.env.MINIO_PUBLIC_URL)) {
      await downloadToFile(s3DownloadURL(component.uri), target);
    } else {
      const copied = await resolveLocalArtifact(component.uri, target);
      if (!copied) {
        throw new Error(
          `cannot download ${component.id} from ${component.uri}; set S3_PUBLIC_URL or ARTIFACT_ROOT`,
        );
      }
    }
    if (imageSource) {
      if (locked?.extract) {
        throw new Error(`container image component does not support extract: ${component.id}`);
      }
      await verifyOCIArchive(target, locked?.sourceIdentity?.imageDigest);
    } else if (locked?.sha256 && (await sha256(target)).toLowerCase() !== locked.sha256.toLowerCase()) {
      throw new Error(`component sha256 mismatch: ${component.id}`);
    }
    const targetPath = String(locked?.targetPath || component.targetPath || "").trim();
    const shouldExtract = Boolean(locked?.extract ?? component.extract);
    if (!imageSource && shouldExtract) {
      const destRel = targetPath
        ? validateSafePackagePath(targetPath, true).replace(/\/+$/, "")
        : `components/${component.id}`;
      const destAbs = path.join(workspace, "context", ...destRel.split("/"));
      const extracted = await extractArchiveSafely(target, destAbs);
      await rm(target, { force: true });
      manifest.push({
        ...component,
        file: null,
        targetPath: targetPath || destRel,
        extracted: true,
        extractedDir: destRel,
        entryCount: extracted.entryCount,
        extractedBytes: extracted.totalBytes,
      });
      await log(build, `component extracted: ${component.id} -> ${destRel} (${extracted.entryCount} entries)`);
    } else if (!imageSource && targetPath) {
      const safeTarget = validateSafePackagePath(targetPath, true);
      const destRel = safeTarget.endsWith("/")
        ? path.posix.join(safeTarget, path.basename(target))
        : safeTarget;
      const destAbs = path.join(workspace, "context", ...destRel.split("/"));
      await mkdir(path.dirname(destAbs), { recursive: true });
      await copyFile(target, destAbs);
      if (path.resolve(destAbs) !== path.resolve(target)) {
        await rm(target, { force: true });
      }
      manifest.push({
        ...component,
        file: destRel,
        targetPath: safeTarget,
        extracted: false,
      });
      await log(build, `component placed: ${component.id} -> ${destRel}`);
    } else {
      manifest.push({ ...component, file: path.relative(path.join(workspace, "context"), target) });
      await log(build, `component downloaded: ${component.id}`);
    }
  }
  await writeJSON(path.join(workspace, "context", "rendered", "components.json"), manifest);
}

export async function renderConfigs(
  build: RunnerBuild,
  workspace: string,
  fileSecrets?: Record<string, string>,
): Promise<void> {
  const loadedSecrets = fileSecrets ?? (await loadBuildSecretsFromFile());
  const renderedDir = path.join(workspace, "context", "rendered");
  await writeJSON(path.join(renderedDir, "install-config.json"), build.finalConfig || {});
  await writeJSON(path.join(renderedDir, "build-lock.json"), build.buildLock || {});
  await writeJSON(path.join(renderedDir, "workloads.json"), build.workloads || build.buildLock?.workloads || []);
  await writeFile(
    path.join(renderedDir, "release.env"),
    [
      `BUILD_ID=${build.id}`,
      `PRODUCT_ID=${build.productId || ""}`,
      `TARGET=${build.target || ""}`,
      `VERSION=${build.version || ""}`,
      `PROFILE=${build.profile || ""}`,
      `CUSTOMER=${build.customer || ""}`,
      `RELEASE_CHANNEL=${build.releaseChannel || build.profile || ""}`,
    ].join("\n") + "\n",
  );
  const writtenConfigPaths = new Set<string>();
  const configFilesIndex: Array<{ path: string; sha256: string; sourceScope: string; sourceScopeName?: string }> = [];
  const secretStats = { count: 0 };
  for (const item of build.buildLock?.configFiles || []) {
    const safePath = validateSafePackagePath(safeTemplatePath(item.path), false);
    const resolvedContent = resolveInlineSecretRefs(item.content || "", secretStats, loadedSecrets);
    const destination = path.join(workspace, "context", ...safePath.split("/"));
    await mkdir(path.dirname(destination), { recursive: true });
    await writeFile(destination, resolvedContent, "utf8");
    const actualHash = createHash("sha256").update(resolvedContent, "utf8").digest("hex");
    writtenConfigPaths.add(safePath);
    configFilesIndex.push({
      path: safePath,
      sha256: actualHash,
      sourceScope: item.sourceScope || "default",
      sourceScopeName: item.sourceScopeName || undefined,
    });
  }
  if (configFilesIndex.length > 0) {
    await writeJSON(path.join(renderedDir, "config-files.json"), configFilesIndex);
  }
  const values = { ...(build.buildLock?.config || build.finalConfig || {}), version: build.version || "", profile: build.profile || "" };
  for (const [name, template] of Object.entries(build.buildLock?.templates || {})) {
    const safeName = safeTemplatePath(name);
    if (writtenConfigPaths.has(safeName)) continue;
    const destination = path.join(workspace, "context", safeName);
    await mkdir(path.dirname(destination), { recursive: true });
    await writeFile(destination, renderTemplate(template, values), { flag: "wx" });
  }
}

async function writeDaggerPlan(build: RunnerBuild, workspace: string): Promise<{ plan: PipelinePlan; planPath: string }> {
  let landedById = new Map<string, Record<string, unknown>>();
  try {
    const raw = await readFile(path.join(workspace, "context", "rendered", "components.json"), "utf8");
    const parsed = JSON.parse(raw) as Array<Record<string, unknown>>;
    for (const entry of parsed) {
      if (typeof entry.id === "string") landedById.set(entry.id, entry);
    }
  } catch {
    // Fallback to lock metadata when components.json has not been emitted
  }
  const plan: PipelinePlan = {
    schemaVersion: "packaging.dagger/v1",
    kind: build.kind || "candidate",
    buildId: build.id,
    productId: build.productId || "",
    target: build.target || "",
    version: build.version || "",
    profile: build.profile || "",
    customer: build.customer || "",
    releaseChannel: build.releaseChannel || build.profile || "",
    packageName: `${build.productId}-${build.target}-${build.version}-${build.id}.tar.gz`,
    baseImageSource: process.env.DAGGER_LINUX_BASE_IMAGE_SOURCE || "registry",
    baseImage: process.env.DAGGER_LINUX_BASE_IMAGE || "alpine:3.20",
    baseImageTar: process.env.DAGGER_LINUX_BASE_IMAGE_TAR || "",
    baseImageTarTag: process.env.DAGGER_LINUX_BASE_IMAGE_TAR_TAG || "",
    installToolsCommand:
      process.env.DAGGER_LINUX_INSTALL_TOOLS ||
      "apk add --no-cache tar gzip coreutils bash",
    lsapctlBuildCommand: build.kind === "release_repackage" ? "" : process.env.LSAPCTL_BUILD_CMD || "",
    lsapctlSourceDir: build.kind !== "release_repackage" && process.env.LSAPCTL_SOURCE_DIR ? "lsapctl-src" : "",
    packageCommand: process.env.DAGGER_LINUX_PACKAGE_CMD || process.env.LINUX_PACKAGER_CMD || "",
    preservePaths: build.buildLock?.linuxRuntime?.preservePaths,
    components: (build.buildLock?.components || build.components || []).map((item) => {
      const landed = landedById.get(item.id);
      const rawFile = typeof landed?.file === "string" ? landed.file.replaceAll("\\", "/") : null;
      return {
        id: item.id,
        type: item.type,
        version: typeof item.version === "string" ? item.version : undefined,
        targetPath: item.targetPath,
        file: rawFile,
        extract: item.extract,
        extracted: Boolean(landed?.extracted),
        extractedDir: typeof landed?.extractedDir === "string" ? landed.extractedDir : undefined,
        sha256: item.sha256,
      };
    }),
    configFiles: (build.buildLock?.configFiles || []).map((item) => ({
      path: item.path,
      sha256: item.sha256,
      sourceScope: item.sourceScope,
      sourceScopeName: item.sourceScopeName,
    })),
    contextFiles: [
      "build-lock.json",
      "final-config.json",
      "build-info.json",
      "components/",
      "rendered/",
      ...(build.kind === "release_repackage" ? ["release-docs/", "docker-compose.yml"] : []),
      ...(build.kind === "release_repackage" && build.target === "linux" ? ["lsapctl"] : []),
    ],
    workloads: build.workloads as PipelinePlan["workloads"] || build.buildLock?.workloads as PipelinePlan["workloads"] || [],
    config: build.finalConfig || {},
  };
  const planPath = path.join(workspace, "context", "rendered", "pipeline-plan.json");
  await writeJSON(planPath, plan);
  return { plan, planPath };
}

async function compileLsapctl(build: RunnerBuild, workspace: string): Promise<void> {
  const command = process.env.LSAPCTL_BUILD_CMD;
  if (!command) {
    await log(build, "lsapctl compile skipped: LSAPCTL_BUILD_CMD is not set");
    return;
  }
  const result = runShell(command, workspace, {
    BUILD_ID: build.id,
    TARGET: build.target || "",
    VERSION: build.version || "",
    OUTPUT_DIR: path.join(workspace, "context"),
  });
  if (!result.ok) {
    throw new Error(result.output || "lsapctl compile failed");
  }
  await log(build, "lsapctl compiled");
}

function daggerPipelinePath(): string {
  return process.env.DAGGER_LINUX_PIPELINE || path.join(RUNNER_DIR, "dagger", "linux-package.ts");
}

async function packageLinuxWithDagger(build: RunnerBuild, workspace: string, planPath: string): Promise<string> {
  const outputDir = path.join(workspace, "output");
  const result = run("dagger", [
    "run", "--", "bun", daggerPipelinePath(),
    "--context", path.join(workspace, "context"),
    "--output-dir", outputDir, "--plan", planPath,
  ], workspace);
  if (!result.ok) {
    throw new Error(result.output || "dagger linux packaging failed");
  }
  return path.join(outputDir, `${build.productId}-${build.target}-${build.version}-${build.id}.tar.gz`);
}

async function packageLinux(build: RunnerBuild, workspace: string): Promise<string> {
  const name = `${build.productId}-${build.target}-${build.version}-${build.id}.tar.gz`;
  const output = path.join(workspace, "output", name);
  const custom = process.env.LINUX_PACKAGER_CMD;
  const result = custom
    ? runShell(custom, workspace, { OUTPUT: output })
    : run("tar", ["-czf", path.join("output", name), "-C", "context", "."], workspace);
  if (!result.ok) {
    throw new Error(result.output || "linux packaging failed");
  }
  return output;
}

export async function packageWindows(build: RunnerBuild, workspace: string): Promise<string> {
  const name = `${build.productId}-${build.target}-${build.version}-${build.id}-setup.exe`;
  const output = path.join(workspace, "output", name);
  const custom = process.env.WINDOWS_PACKAGER_CMD;
  if (build.kind !== "release_repackage" && custom) {
    const result = runShell(custom, workspace, { OUTPUT: output });
    if (!result.ok) throw new Error(result.output || "windows packaging failed");
    return output;
  }
  const built = await buildWindowsInstaller({
    build,
    workspace,
    outputPath: output,
    runCommand: run,
    verifyExecutable: verifyWindowsExecutable,
    downloadLockedIcon: async (uploadId, targetPath, expectedSha256) => {
      await downloadToFile(
        `${API_URL}/api/runner/tasks/${build.id}/inputs/${encodeURIComponent(uploadId)}/download`,
        targetPath,
      );
      if (expectedSha256 && (await sha256(targetPath)).toLowerCase() !== expectedSha256.toLowerCase()) {
        throw new Error(`windows installer icon sha256 mismatch: ${uploadId}`);
      }
    },
  });
  await log(build, `windows installer compiled with ${built.engine}`);
  return built.outputPath;
}

export async function signWindowsArtifact(
  build: RunnerBuild,
  workspace: string,
  output: string,
  runCommand: (command: string, args: string[], cwd: string) => CommandResult = run,
): Promise<boolean> {
  const explicitlyDisabled =
    (build.windowsSigningRequested === false && build.windowsSigningStatus === "skipped") ||
    process.env.VELA_WINDOWS_SIGNING_ENABLED === "false";
  const explicitlyEnabled =
    build.windowsSigningRequested === true ||
    process.env.VELA_WINDOWS_SIGNING_ENABLED === "true";
  if (explicitlyDisabled) {
    await log(build, "windows signing skipped: disabled for this build");
    return false;
  }
  const command = process.env.WINDOWS_SIGNING_CMD;
  const isRealSigntool = Boolean(
    command && /\bsigntool(?:\.exe)?(?:["']|\s)+sign\b/i.test(command) && !/fixture/i.test(command),
  );
  if (build.kind === "release_repackage" && command && !isRealSigntool) {
    throw new Error("release repackage signing must execute signtool sign");
  }
  if (!command?.trim()) {
    if (explicitlyEnabled) {
      throw new Error("windows signing was requested but WINDOWS_SIGNING_CMD is not configured");
    }
    await log(build, "windows signing skipped: WINDOWS_SIGNING_CMD is not set");
    return false;
  }
  const result = runShell(command, workspace, {
    OUTPUT: output,
    ARTIFACT: output,
    BUILD_ID: build.id,
    PRODUCT_ID: build.productId || "",
    TARGET: build.target || "",
    VERSION: build.version || "",
  });
  if (!result.ok) {
    throw new Error(result.output || "windows signing failed");
  }
  if (build.kind === "release_repackage" || (build.windowsSigningRequested === true && isRealSigntool)) {
    const verified = runCommand(process.env.WINDOWS_SIGNTOOL || "signtool.exe", ["verify", "/pa", output], workspace);
    if (!verified.ok) throw new Error(verified.output || "signtool verify failed");
  }
  await log(build, "windows artifact signed");
  return true;
}

export async function runPackaging(build: RunnerBuild): Promise<Record<string, unknown>> {
  const repackage = build.kind === "release_repackage";
  if (build.kind && !["candidate", "release_repackage"].includes(build.kind)) throw new Error("unsupported build kind");
  if (repackage && /fixture|linux_package_packager\.py/i.test(process.env.DAGGER_LINUX_PACKAGE_CMD || process.env.LINUX_PACKAGER_CMD || "")) {
    throw new Error("release repackage cannot use fixture packaging");
  }
  let docsFiles: Record<string, string> | undefined;
  let buildLockHash = "";
  if (repackage) {
    if (!build.buildLock || !build.releaseDocs || !build.releaseDocsSha256 || !build.parentBuildId ||
        build.releaseDocs.productReleaseId !== build.productReleaseId || build.releaseDocs.version !== build.version ||
        build.buildLock.productId !== build.productId || build.buildLock.target !== build.target || build.buildLock.version !== build.version) {
      throw new Error("repackage lineage or release docs are incomplete");
    }
    buildLockHash = canonicalBuildLockHash(build.buildLock);
    if (buildLockHash !== build.buildLockHash || releaseDocsSHA256(build.releaseDocs) !== build.releaseDocsSha256) throw new Error("repackage integrity mismatch");
    docsFiles = releaseDocumentFiles(build.releaseDocs, build.parentBuildId, buildLockHash, build.releaseDocsSha256);
  }
  const pinnedBuild = repackage ? { ...build, finalConfig: build.buildLock?.config, components: build.buildLock?.components, workloads: build.buildLock?.workloads } : build;
  const fileSecrets = await loadBuildSecretsFromFile();
  const runtimeBuild = await resolveBuildSecrets(pinnedBuild, fileSecrets);
  const workspace = await prepareWorkspace(runtimeBuild);
  try {
    await heartbeat(runtimeBuild, "workspace prepared");
    await log(runtimeBuild, `workspace prepared at ${workspace}`);
    await reportCacheSnapshot(runtimeBuild, workspace, "before");
    await downloadComponents(runtimeBuild, workspace);
    await reportCacheSnapshot(runtimeBuild, workspace, "components");
    await renderConfigs(runtimeBuild, workspace, fileSecrets);
    let installerDigest = "";
    if (repackage && runtimeBuild.target === "linux") {
      // Formal packaging must not execute a source build or a user-provided template.
      const source = process.env.LSAPCTL_BINARY_PATH || "/opt/vela/bin/lsapctl";
      const installer = path.join(workspace, "context", "lsapctl");
      await copyFile(source, installer, constants.COPYFILE_EXCL);
      await chmod(installer, 0o755);
      installerDigest = await sha256(installer);
    }
    if (docsFiles) await writeReleaseDocuments(path.join(workspace, "context"), docsFiles);

    const { plan, planPath } = await writeDaggerPlan(runtimeBuild, workspace);
    if (runtimeBuild.target === "linux") await renderWorkloadFiles(plan, path.join(workspace, "context"));
    const useDagger = process.env.USE_DAGGER_FOR_LINUX !== "false";
    let output: string;
    let windowsSigned = false;
    if (runtimeBuild.target === "windows") {
      if (!repackage) await compileLsapctl(runtimeBuild, workspace);
      output = await packageWindows(runtimeBuild, workspace);
      windowsSigned = await signWindowsArtifact(runtimeBuild, workspace, output);
    } else {
      output = useDagger
        ? await packageLinuxWithDagger(runtimeBuild, workspace, planPath)
        : await packageLinuxWithoutDagger(runtimeBuild, workspace);
    }
    if (docsFiles) {
      if (runtimeBuild.target === "linux") await verifyLinuxReleaseArchive(output, docsFiles, installerDigest);
      else await verifyWindowsExecutable(output);
    }
    const digest = await sha256(output);
    const checksumFile = `${output}.sha256`;
    await writeFile(checksumFile, `${digest}  ${path.basename(output)}\n`);
    await log(runtimeBuild, `package created: ${output}`);
    await reportCacheSnapshot(runtimeBuild, workspace, "after");

    const uploaded = await upload(output, runtimeBuild.id, "final");
    const checksum = await upload(checksumFile, runtimeBuild.id, "checksum");
    await log(runtimeBuild, `uploaded checksum: ${checksum.uri}`);
    await log(runtimeBuild, `uploaded artifact: ${uploaded.uri}`);
    return {
      status: "succeeded",
      ...(runtimeBuild.target === "windows" ? { windowsSigned } : {}),
      ...(repackage ? { buildLockHash, releaseDocsSha256: build.releaseDocsSha256, smokeVerified: true } : {}),
    };
  } finally {
    if (process.env.RUNNER_KEEP_WORKSPACE !== "true") {
      await removeWorkspaceSafely(workspace);
    }
  }
}

async function packageLinuxWithoutDagger(build: RunnerBuild, workspace: string): Promise<string> {
  if (build.kind !== "release_repackage") await compileLsapctl(build, workspace);
  return packageLinux(build, workspace);
}


export async function main(): Promise<void> {
  const authRequired = process.env.RUNNER_AUTH_REQUIRED === "true";
  const buildID = process.env.BUILD_ID || "";
  if (authRequired && !buildID) throw new Error("BUILD_ID is required");
  runnerBearer = authRequired ? await loadRunnerBearer() : "";
  executionCapability = authRequired ? await loadExecutionCapability() : "";
  if (authRequired && !executionCapability) throw new Error("runner execution capability is required");
  const claim = runnerTaskRequest({ operation: "claim", buildID, authRequired });
  const build = await request<RunnerBuild>(claim.pathname, {
    method: "POST",
    body: JSON.stringify(claim.body),
  });
  if (authRequired && (!build || build.id !== buildID || build.target !== TARGET)) {
    throw new Error("claim response does not match assigned build and target");
  }

  if (!build) {
    console.log("no queued build");
    return;
  }

  let heartbeatTimer: ReturnType<typeof setInterval> | undefined;
  try {
    await log(build, `claimed ${build.productId}/${build.target}/${build.version}`);
    heartbeatTimer = setInterval(() => {
      heartbeat(build, "runner active").catch((err) => {
        console.warn(`heartbeat failed: ${errorMessageOf(err)}`);
      });
    }, Number(process.env.HEARTBEAT_INTERVAL_MS || 30000));
    const result = await runPackaging(build);
    clearInterval(heartbeatTimer);
    const completion = runnerTaskRequest({ operation: "complete", buildID: build.id, completion: result });
    await request(completion.pathname, {
      method: "POST",
      body: JSON.stringify(completion.body),
    });
  } catch (err) {
    if (heartbeatTimer) {
      clearInterval(heartbeatTimer);
    }
    const errMsg = errorMessageOf(err);
    await log(build, `failed: ${errMsg}`);
    const completion = runnerTaskRequest({
      operation: "complete",
      buildID: build.id,
      completion: { status: "failed", error: errMsg },
    });
    await request(completion.pathname, {
      method: "POST",
      body: JSON.stringify(completion.body),
    });
    process.exit(1);
  }
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((err) => {
    console.error(errorMessageOf(err));
    process.exit(1);
  });
}
