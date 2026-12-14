import type { Client, Container } from "@dagger.io/dagger";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

interface DockerWorkloadConfig {
  image?: string;
  containerName?: string;
  restart?: string;
  ports?: string[];
  volumes?: string[];
  dependsOn?: string[];
  command?: string;
  environment?: Record<string, unknown>;
  platform?: string;
}

interface SystemdWorkloadConfig {
  unitName?: string;
  description?: string;
  after?: string[];
  user?: string;
  group?: string;
  workingDirectory?: string;
  environmentFile?: string;
  environment?: Record<string, unknown>;
  execStart?: string;
  execStop?: string;
  restart?: string;
  wantedBy?: string;
}

interface PipelineWorkload {
  id: string;
  runtime: string;
  component?: string;
  module?: string;
  enabled?: boolean;
  docker?: DockerWorkloadConfig;
  systemd?: SystemdWorkloadConfig;
}

export interface PipelinePlan {
  schemaVersion: string;
  kind?: string;
  buildId: string;
  productId: string;
  target: string;
  version: string;
  profile?: string;
  customer?: string;
  releaseChannel?: string;
  packageName?: string;
  baseImageSource?: string;
  baseImage?: string;
  baseImageTar?: string;
  baseImageTarTag?: string;
  installToolsCommand?: string;
  velactlBuildCommand?: string;
  velactlSourceDir?: string;
  packageCommand?: string;
  components?: Array<{
    id?: string;
    type?: string;
    version?: string;
    targetPath?: string;
    file?: string | null;
    extract?: boolean;
    extracted?: boolean;
    extractedDir?: string;
    sha256?: string;
    [key: string]: unknown;
  }>;
  preservePaths?: string[];
  configFiles?: Array<{
    path: string;
    sha256?: string;
    sourceScope?: string;
    sourceScopeName?: string;
  }>;
  contextFiles?: string[];
  workloads?: PipelineWorkload[];
  config?: Record<string, unknown>;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
const args = parseArgs(process.argv.slice(2));
const contextPath = required(args.context, "--context");
const outputDir = required(args.outputDir || args["output-dir"], "--output-dir");
const planPath = required(args.plan, "--plan");

const plan = JSON.parse(await readFile(planPath, "utf8")) as PipelinePlan;
validatePlan(plan);
const packageName = plan.packageName || `${plan.productId}-${plan.target}-${plan.version}-${plan.buildId}.tar.gz`;
const baseImage = plan.baseImage || "alpine:3.20";

await mkdir(outputDir, { recursive: true });
await renderWorkloadFiles(plan, contextPath);

const { connect } = await import("@dagger.io/dagger");
await connect(async (client: Client) => {
  const contextDir = client.host().directory(contextPath);
  const script = renderLinuxScript(plan, packageName);
  const baseContainer = resolveBaseContainer(client, plan, baseImage);

  let container = baseContainer
    .withMountedDirectory("/workspace/context", contextDir)
    .withWorkdir("/workspace");

  if (shouldRunInstallTools(plan.installToolsCommand)) {
    container = container.withExec(["sh", "-lc", plan.installToolsCommand as string]);
  }

  container = container.withExec(["sh", "-lc", script]);

  await container.file(`/workspace/output/${packageName}`).export(path.join(outputDir, packageName));
});
}

function resolveBaseContainer(client: Client, currentPlan: PipelinePlan, fallbackImage: string): Container {
  if (currentPlan.baseImageTar) {
    const opts = currentPlan.baseImageTarTag ? { tag: currentPlan.baseImageTarTag } : undefined;
    return client.container().import_(client.host().file(currentPlan.baseImageTar), opts);
  }
  if (currentPlan.baseImageSource === "host") {
    return client.host().containerImage(fallbackImage);
  }
  if (currentPlan.baseImageSource && currentPlan.baseImageSource !== "registry") {
    throw new Error(`unsupported base image source: ${currentPlan.baseImageSource}`);
  }
  return client.container().from(fallbackImage);
}

function shouldRunInstallTools(command?: string): boolean {
  if (!command) return false;
  return !["false", "no", "none", "skip"].includes(String(command).trim().toLowerCase());
}

function renderLinuxScript(currentPlan: PipelinePlan, targetPackageName: string): string {
  const commands = [
    "set -eu",
    "mkdir -p /workspace/output",
    `export BUILD_ID=${shellQuote(currentPlan.buildId)}`,
    `export PRODUCT_ID=${shellQuote(currentPlan.productId)}`,
    `export TARGET=${shellQuote(currentPlan.target)}`,
    `export VERSION=${shellQuote(currentPlan.version)}`,
    `export PROFILE=${shellQuote(currentPlan.profile || "")}`,
    `export CUSTOMER=${shellQuote(currentPlan.customer || "")}`,
    `export RELEASE_CHANNEL=${shellQuote(currentPlan.releaseChannel || "")}`,
    "export CONTEXT_DIR=/workspace/context",
    "export OUTPUT_DIR=/workspace/context",
    `export OUTPUT=/workspace/output/${shellQuote(targetPackageName)}`,
  ];

  if (currentPlan.velactlBuildCommand) {
    commands.push(`cd /workspace && ${currentPlan.velactlBuildCommand}`);
  }

  if (currentPlan.packageCommand) {
    commands.push(`cd /workspace && ${currentPlan.packageCommand}`);
  } else {
    commands.push(`tar -czf /workspace/output/${shellQuote(targetPackageName)} -C /workspace/context .`);
  }

  return commands.join("\n");
}

export async function renderWorkloadFiles(currentPlan: PipelinePlan, rootContextPath: string): Promise<void> {
  const renderedDir = path.join(rootContextPath, "rendered");
  const systemdDir = path.join(rootContextPath, "systemd");
  await mkdir(renderedDir, { recursive: true });
  await mkdir(systemdDir, { recursive: true });

  const workloads = (currentPlan.workloads || []).filter((workload) => workload.enabled !== false);
  const dockerWorkloads = workloads.filter((workload) => workload.runtime === "docker");
  const systemdWorkloads = workloads.filter((workload) => workload.runtime === "systemd");

  const composeFile = path.join(rootContextPath, "docker-compose.yml");
  const suppliedCompose = await readFile(composeFile, "utf8").catch((error: NodeJS.ErrnoException) => {
    if (error.code !== "ENOENT") throw error;
    return "";
  });
  if (!suppliedCompose && (dockerWorkloads.length > 0 || currentPlan.kind === "release_repackage")) {
    await writeFile(composeFile, dockerWorkloads.length ? renderCompose(currentPlan, dockerWorkloads) : "services: {}\n");
  }
  if (suppliedCompose || dockerWorkloads.length > 0 || currentPlan.kind === "release_repackage") {
    await writeFile(path.join(renderedDir, "docker-compose.yml"), await readFile(composeFile));
  }
  for (const workload of systemdWorkloads) {
    const unitName = workload.systemd?.unitName || `${workload.id}.service`;
    if (!/^[A-Za-z0-9][A-Za-z0-9._@-]*\.service$/.test(unitName)) throw new Error("systemd unit name must be a safe service file name");
    await writeFile(path.join(systemdDir, unitName), renderSystemdUnit(currentPlan, workload));
  }

  await writeFile(
    path.join(renderedDir, "velactl-runtime.json"),
    JSON.stringify(renderVelactlRuntime(currentPlan, dockerWorkloads, systemdWorkloads), null, 2),
  );
}

const SAFE_PLAIN_YAML_SCALAR = /^[A-Za-z0-9][A-Za-z0-9._/@+-]*$/;
const YAML_RESERVED_SCALAR = /^(?:true|false|yes|no|on|off|null|~|\.nan|[+-]?\.inf)$/i;
const YAML_NUMERIC_SCALAR = /^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$/;
const SAFE_YAML_KEY = /^[A-Za-z0-9_][A-Za-z0-9_.-]*$/;

export function yamlQuote(value: string): string {
  if (!value) return '""';
  if (
    SAFE_PLAIN_YAML_SCALAR.test(value) &&
    !YAML_RESERVED_SCALAR.test(value) &&
    !YAML_NUMERIC_SCALAR.test(value)
  ) {
    return value;
  }
  return JSON.stringify(value);
}

function yamlKey(key: string): string {
  const text = String(key);
  if (SAFE_YAML_KEY.test(text) && !YAML_RESERVED_SCALAR.test(text) && !YAML_NUMERIC_SCALAR.test(text)) {
    return text;
  }
  return JSON.stringify(text);
}

export function renderCompose(currentPlan: PipelinePlan, workloads: PipelineWorkload[]): string {
  const lines = ["services:"];
  for (const workload of workloads) {
    const docker = workload.docker || {};
    lines.push(`  ${yamlKey(workload.id)}:`);
    const imageVal = templateValue(currentPlan, docker.image || workload.component || workload.id);
    lines.push(`    image: ${yamlQuote(imageVal === undefined || imageVal === null ? "" : String(imageVal))}`);
    if (docker.platform !== undefined && docker.platform !== null && docker.platform !== "") {
      const rendered = templateValue(currentPlan, docker.platform);
      if (rendered !== undefined && rendered !== null) {
        lines.push(`    platform: ${yamlQuote(String(rendered))}`);
      }
    }
    if (docker.containerName !== undefined && docker.containerName !== null && docker.containerName !== "") {
      const rendered = templateValue(currentPlan, docker.containerName);
      if (rendered !== undefined && rendered !== null) {
        lines.push(`    container_name: ${yamlQuote(String(rendered))}`);
      }
    }
    if (docker.restart !== undefined && docker.restart !== null && docker.restart !== "") {
      const rendered = templateValue(currentPlan, docker.restart);
      if (rendered !== undefined && rendered !== null) {
        lines.push(`    restart: ${yamlQuote(String(rendered))}`);
      }
    }
    appendList(lines, "ports", docker.ports, 4, currentPlan);
    appendList(lines, "volumes", docker.volumes, 4, currentPlan);
    appendList(lines, "depends_on", docker.dependsOn, 4, currentPlan);
    if (docker.command !== undefined && docker.command !== null && docker.command !== "") {
      const rendered = templateValue(currentPlan, docker.command);
      if (rendered !== undefined && rendered !== null) {
        lines.push(`    command: ${yamlQuote(String(rendered))}`);
      }
    }
    if (docker.environment && Object.keys(docker.environment).length > 0) {
      const envLines: string[] = [];
      for (const [key, value] of Object.entries(docker.environment)) {
        if (value === undefined) continue;
        const rendered = templateValue(currentPlan, value);
        if (rendered === undefined) continue;
        const scalar = rendered === null ? "" : String(rendered);
        envLines.push(`      ${yamlKey(key)}: ${yamlQuote(scalar)}`);
      }
      if (envLines.length > 0) {
        lines.push("    environment:", ...envLines);
      }
    }
  }
  return lines.join("\n") + "\n";
}

function renderSystemdUnit(currentPlan: PipelinePlan, workload: PipelineWorkload): string {
  const systemd = workload.systemd || {};
  const lines = [
    "[Unit]",
    `Description=${templateValue(currentPlan, systemd.description || workload.id)}`,
  ];
  if (systemd.after?.length) lines.push(`After=${systemd.after.join(" ")}`);
  lines.push("", "[Service]");
  if (systemd.user) lines.push(`User=${templateValue(currentPlan, systemd.user)}`);
  if (systemd.group) lines.push(`Group=${templateValue(currentPlan, systemd.group)}`);
  if (systemd.workingDirectory) lines.push(`WorkingDirectory=${templateValue(currentPlan, systemd.workingDirectory)}`);
  if (systemd.environmentFile) lines.push(`EnvironmentFile=-${templateValue(currentPlan, systemd.environmentFile)}`);
  for (const [key, value] of Object.entries(systemd.environment || {})) {
    lines.push(`Environment="${key}=${templateValue(currentPlan, value)}"`);
  }
  lines.push(`ExecStart=${templateValue(currentPlan, required(systemd.execStart, `systemd.execStart for ${workload.id}`))}`);
  if (systemd.execStop) lines.push(`ExecStop=${templateValue(currentPlan, systemd.execStop)}`);
  lines.push(`Restart=${systemd.restart || "always"}`);
  lines.push("", "[Install]", `WantedBy=${systemd.wantedBy || "multi-user.target"}`);
  return lines.join("\n") + "\n";
}

function renderVelactlRuntime(
  currentPlan: PipelinePlan,
  dockerWorkloads: PipelineWorkload[],
  systemdWorkloads: PipelineWorkload[],
): Record<string, unknown> {
  return {
    schemaVersion: "velactl.runtime/v1",
    buildId: currentPlan.buildId,
    productId: currentPlan.productId,
    version: currentPlan.version,
    installDir: typeof currentPlan.config?.installDir === "string" ? currentPlan.config.installDir : "",
    files: {
      compose: dockerWorkloads.length > 0 ? "rendered/docker-compose.yml" : "",
      systemdDir: systemdWorkloads.length > 0 ? "systemd" : "",
      config: "rendered/install-config.json",
      buildLock: "rendered/build-lock.json",
      workloads: "rendered/workloads.json",
      ...(currentPlan.configFiles?.length ? { configFiles: "rendered/config-files.json" } : {}),
    },
    ...(currentPlan.preservePaths?.length ? { preservePaths: currentPlan.preservePaths } : {}),
    ...(currentPlan.components?.length
      ? {
          components: currentPlan.components.map((item) => ({
            id: item.id || "",
            type: item.type || "",
            version: item.version || "",
            targetPath: item.targetPath || "",
            file: typeof item.file === "string" ? item.file : "",
            extract: Boolean(item.extract),
            extracted: Boolean(item.extracted),
            extractedDir: typeof item.extractedDir === "string" ? item.extractedDir : "",
            sha256: item.sha256 || "",
          })),
        }
      : {}),
    ...(currentPlan.configFiles?.length
      ? {
          configFiles: currentPlan.configFiles.map((item) => ({
            path: item.path,
            sha256: item.sha256 || "",
            sourceScope: item.sourceScope || "",
          })),
        }
      : {}),
    workloads: [
      ...dockerWorkloads.map((workload) => ({
        id: workload.id,
        runtime: "docker",
        component: workload.component,
        module: workload.module,
        composeService: workload.id,
      })),
      ...systemdWorkloads.map((workload) => ({
        id: workload.id,
        runtime: "systemd",
        component: workload.component,
        module: workload.module,
        unitName: workload.systemd?.unitName || `${workload.id}.service`,
      })),
    ],
    commands: {
      install: "velactl install",
      start: "velactl start",
      stop: "velactl stop",
      uninstall: "velactl uninstall",
      status: "velactl status",
    },
  };
}

function appendList(lines: string[], key: string, values: unknown[] | undefined, indent: number, currentPlan: PipelinePlan): void {
  if (!Array.isArray(values) || values.length === 0) return;
  const renderedItems: string[] = [];
  for (const value of values) {
    if (value === undefined || value === null) continue;
    const rendered = templateValue(currentPlan, value);
    if (rendered === undefined || rendered === null) continue;
    renderedItems.push(yamlQuote(String(rendered)));
  }
  if (renderedItems.length === 0) return;
  const pad = " ".repeat(indent);
  lines.push(`${pad}${key}:`);
  for (const item of renderedItems) {
    lines.push(`${pad}  - ${item}`);
  }
}

function templateValue(currentPlan: PipelinePlan, value: unknown): unknown {
  if (typeof value !== "string") return value;
  return value.replace(/\{\{([^}]+)\}\}/g, (_, expression: string) => {
    const key = expression.trim();
    if (key === "version") return currentPlan.version || "";
    if (key === "profile") return currentPlan.profile || "";
    if (key === "customer") return currentPlan.customer || "";
    if (key === "installDir") {
      return typeof currentPlan.config?.installDir === "string" ? currentPlan.config.installDir : "";
    }
    const parts = key.split(".");
    let current: unknown = currentPlan.config;
    for (const part of parts) {
      if (current && typeof current === "object" && !Array.isArray(current)) {
        current = (current as Record<string, unknown>)[part];
      } else {
        current = undefined;
      }
    }
    return current === undefined || current === null ? "" : String(current);
  });
}

function parseArgs(values: string[]): Record<string, string> {
  const parsed: Record<string, string> = {};
  for (let index = 0; index < values.length; index += 2) {
    const key = values[index]?.replace(/^--/, "");
    const value = values[index + 1];
    if (!key || value === undefined) {
      throw new Error(`invalid argument list: ${values.join(" ")}`);
    }
    parsed[key] = value;
  }
  return parsed;
}

function required(value: string | undefined, name: string): string {
  if (!value) throw new Error(`${name} is required`);
  return value;
}

function validatePlan(currentPlan: PipelinePlan): void {
  if (currentPlan.schemaVersion !== "packaging.dagger/v1") {
    throw new Error(`unsupported plan schema: ${currentPlan.schemaVersion || "missing"}`);
  }
  const requiredFields: Array<keyof Pick<PipelinePlan, "buildId" | "productId" | "target" | "version">> = [
    "buildId",
    "productId",
    "target",
    "version",
  ];
  for (const field of requiredFields) {
    if (!currentPlan[field]) throw new Error(`plan field ${field} is required`);
  }
  if (currentPlan.target !== "linux") {
    throw new Error(`linux Dagger pipeline cannot build target ${currentPlan.target}`);
  }
}

function shellQuote(value: unknown): string {
  return `'${String(value).replaceAll("'", "'\\''")}'`;
}
