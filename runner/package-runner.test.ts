import { afterEach, describe, expect, test } from "bun:test";
import { access, chmod, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { createHash } from "node:crypto";
import { gzipSync } from "node:zlib";
import {
  canonicalValueSHA256, canonicalBuildLockHash, releaseDocsSHA256, releaseDocumentFiles,
  safeTemplatePath, renderTemplate, verifyLinuxReleaseArchive, verifyWindowsExecutable,
  type ReleaseDocsSnapshot,
} from "./repackage.ts";
import { renderCompose, renderWorkloadFiles, yamlQuote } from "./dagger/linux-package.ts";
import {
  loadBuildSecretsFromFile,
  loadRunnerBearer,
  loadExecutionCapability,
  removeWorkspaceSafely,
  renderConfigs,
  request,
  resolveInlineSecretRefs,
  resolveSecretRefs,
  runnerTaskRequest,
  resolveRunnerTokenPath,
  downloadToFile,
  downloadComponents,
  setExecutionCapabilityForTest,
  setRunnerBearerForTest,
  upload,
  verifyOCIArchive,
  runPackaging,
  signWindowsArtifact,
  type RunnerBuild,
} from "./package-runner.ts";

const originalFetch = globalThis.fetch;
const originalAPIURL = process.env.PACKAGING_API_URL;
const originalS3PublicURL = process.env.S3_PUBLIC_URL;
const originalMinIOPublicURL = process.env.MINIO_PUBLIC_URL;

function setMockFetch(handler: (url: string | URL | Request, options?: RequestInit) => Promise<Response>): void {
  globalThis.fetch = handler as unknown as typeof fetch;
}

function tarEntry(name: string, payload: string | Uint8Array, executable = false): Buffer {
  const body = Buffer.from(payload);
  const header = Buffer.alloc(512);
  header.write(name, 0, 100, "utf8");
  header.write(executable ? "0000755\0" : "0000644\0", 100, 8, "ascii");
  header.write("0000000\0", 108, 8, "ascii");
  header.write("0000000\0", 116, 8, "ascii");
  header.write(`${body.length.toString(8).padStart(11, "0")}\0`, 124, 12, "ascii");
  header.write("00000000000\0", 136, 12, "ascii");
  header.fill(0x20, 148, 156);
  header.write("0", 156, 1, "ascii");
  header.write("ustar\0", 257, 6, "ascii");
  const checksum = [...header].reduce((sum, value) => sum + value, 0);
  header.write(`${checksum.toString(8).padStart(6, "0")}\0 `, 148, 8, "ascii");
  return Buffer.concat([header, body, Buffer.alloc((512 - (body.length % 512)) % 512)]);
}

function ociArchive(): { digest: string; payload: Buffer } {
  const manifest = Buffer.from(JSON.stringify({ schemaVersion: 2, mediaType: "application/vnd.oci.image.manifest.v1+json" }));
  const digest = `sha256:${new Bun.CryptoHasher("sha256").update(manifest).digest("hex")}`;
  const index = Buffer.from(JSON.stringify({ schemaVersion: 2, manifests: [{ digest }] }));
  return {
    digest,
    payload: Buffer.concat([
      tarEntry("index.json", index),
      tarEntry(`blobs/sha256/${digest.slice(7)}`, manifest),
      Buffer.alloc(1024),
    ]),
  };
}

afterEach(() => {
  globalThis.fetch = originalFetch;
  process.env.PACKAGING_API_URL = originalAPIURL;
  if (originalS3PublicURL === undefined) delete process.env.S3_PUBLIC_URL;
  else process.env.S3_PUBLIC_URL = originalS3PublicURL;
  if (originalMinIOPublicURL === undefined) delete process.env.MINIO_PUBLIC_URL;
  else process.env.MINIO_PUBLIC_URL = originalMinIOPublicURL;
  setRunnerBearerForTest(null);
  setExecutionCapabilityForTest(null);
});

describe("component integrity", () => {
  test("verifies the BuildLock sha256 for HTTP and GitLab components", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-components-"));
    const payload = "gitlab component";
    const digest = new Bun.CryptoHasher("sha256").update(payload).digest("hex");
    setMockFetch(async () => new Response(payload, { status: 200 }));
    try {
      await mkdir(path.join(directory, "context", "components"), { recursive: true });
      await mkdir(path.join(directory, "context", "rendered"), { recursive: true });
      const component = {
        id: "engine",
        uri: "https://gitlab.example.test/api/v4/projects/42/packages/generic/engine/1.2.3/engine.tar.gz",
      };
      await downloadComponents({
        id: "build-1",
        components: [component],
        buildLock: { components: [{ ...component, sha256: digest }] },
      }, directory);
      expect(await readFile(path.join(directory, "context", "components", "engine-engine.tar.gz"), "utf8")).toBe(payload);

      await expect(downloadComponents({
        id: "build-2",
        components: [component],
        buildLock: { components: [{ ...component, sha256: "0".repeat(64) }] },
      }, directory)).rejects.toThrow("component sha256 mismatch: engine");
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  });

  test("downloads provider components through the build-scoped Conductor proxy", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-provider-component-"));
    const payload = "proxied component";
    const digest = new Bun.CryptoHasher("sha256").update(payload).digest("hex");
    const calls: Array<{ url: string; headers: Headers }> = [];
    setRunnerBearerForTest("runner-test-token");
    setExecutionCapabilityForTest("execution-test-token");
    setMockFetch(async (url, options = {}) => {
      calls.push({ url: String(url), headers: new Headers(options.headers) });
      return new Response(payload, { status: 200 });
    });
    try {
      await mkdir(path.join(directory, "context", "components"), { recursive: true });
      await mkdir(path.join(directory, "context", "rendered"), { recursive: true });
      const component = {
        id: "engine",
        uri: "https://gitlab.example.test/api/v4/projects/42/packages/generic/engine/1.2.3/engine.tar.gz",
      };
      await downloadComponents({
        id: "build-provider",
        components: [component],
        buildLock: { components: [{ ...component, sha256: digest, sourceIdentity: { providerId: "corp-gitlab" } }] },
      }, directory);
      const componentCall = calls.find((call) => call.url.includes("/components/engine/download"));
      expect(componentCall).toBeDefined();
      expect(componentCall?.url).toBe("http://localhost:8080/api/runner/tasks/build-provider/components/engine/download");
      expect(componentCall?.headers.get("Authorization")).toBe("Bearer runner-test-token");
      expect(componentCall?.headers.get("X-Runner-Execution")).toBe("execution-test-token");
      expect(componentCall?.headers.get("PRIVATE-TOKEN")).toBeNull();
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  });

  test("downloads locked S3 components through Conductor without storage credentials", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-s3-component-"));
    const payload = "private s3 component";
    const digest = new Bun.CryptoHasher("sha256").update(payload).digest("hex");
    const calls: Array<{ url: string; headers: Headers }> = [];
    process.env.S3_PUBLIC_URL = "https://public-objects.example.test";
    setRunnerBearerForTest("runner-test-token");
    setExecutionCapabilityForTest("execution-test-token");
    setMockFetch(async (url, options = {}) => {
      calls.push({ url: String(url), headers: new Headers(options.headers) });
      return new Response(payload, { status: 200 });
    });
    try {
      await mkdir(path.join(directory, "context", "components"), { recursive: true });
      await mkdir(path.join(directory, "context", "rendered"), { recursive: true });
      const component = { id: "engine", uri: "s3://private-bucket/releases/engine.tar.gz" };
      await downloadComponents({
        id: "build-s3",
        components: [component],
        buildLock: { components: [{ ...component, sha256: digest }] },
      }, directory);
      const componentCall = calls.find((call) => call.url.includes("/components/engine/download"));
      expect(componentCall?.url).toBe("http://localhost:8080/api/runner/tasks/build-s3/components/engine/download");
      expect(componentCall?.headers.get("Authorization")).toBe("Bearer runner-test-token");
      expect(calls.some((call) => call.url.startsWith("https://public-objects.example.test"))).toBe(false);
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  });

  test("keeps legacy minio URI and public URL compatibility for unlocked inputs", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-minio-compat-"));
    const calls: string[] = [];
    process.env.MINIO_PUBLIC_URL = "http://legacy-objects.example.test";
    setMockFetch(async (url) => {
      calls.push(String(url));
      return new Response("legacy component", { status: 200 });
    });
    try {
      await mkdir(path.join(directory, "context", "components"), { recursive: true });
      await mkdir(path.join(directory, "context", "rendered"), { recursive: true });
      await downloadComponents({
        id: "build-legacy",
        components: [{ id: "engine", uri: "minio://legacy-bucket/engine.tar.gz" }],
        buildLock: { components: [] },
      }, directory);
      expect(calls).toContain("http://legacy-objects.example.test/legacy-bucket/engine.tar.gz");
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  });

  test("keeps online images digest-pinned and verifies offline OCI archives", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-oci-image-"));
    const archive = ociArchive();
    const calls: string[] = [];
    setMockFetch(async (url) => {
      calls.push(String(url));
      return new Response(new Uint8Array(archive.payload), { status: 200 });
    });
    try {
      await mkdir(path.join(directory, "context", "components"), { recursive: true });
      await mkdir(path.join(directory, "context", "rendered"), { recursive: true });
      const base = {
        id: "api-image",
        uri: `docker://registry.example.test/platform/api@${archive.digest}`,
        source: { kind: "gitlab-container-image" },
        sourceIdentity: {
          providerId: "corp-gitlab",
          imageRepository: "registry.example.test/platform/api",
          imageDigest: archive.digest,
        },
      };
      await downloadComponents({
        id: "build-online",
        components: [base],
        buildLock: { components: [{ ...base, sourceIdentity: { ...base.sourceIdentity, deliveryMode: "online" } }] },
      }, directory);
      expect(calls.filter((url) => url.includes("/components/"))).toHaveLength(0);

      await downloadComponents({
        id: "build-offline",
        components: [base],
        buildLock: { components: [{ ...base, sourceIdentity: { ...base.sourceIdentity, deliveryMode: "offline" } }] },
      }, directory);
      const output = path.join(directory, "context", "components", "api-image.oci.tar");
      expect(await verifyOCIArchive(output, archive.digest)).toBe(true);
      expect(calls.find((url) => url.includes("/components/api-image/download"))).toContain("/api/runner/tasks/build-offline/components/api-image/download");
      await expect(verifyOCIArchive(output, `sha256:${"0".repeat(64)}`)).rejects.toThrow("does not reference");
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  });
});

describe("runner task request routing", () => {
  test("uses legacy claim and heartbeat payloads when runner authentication is disabled", () => {
    expect(runnerTaskRequest({ operation: "claim", runnerID: "local-runner", target: "linux", authRequired: false })).toEqual({
      pathname: "/api/runner/tasks/claim",
      body: { runnerId: "local-runner", target: "linux" },
    });
    expect(runnerTaskRequest({ operation: "heartbeat", buildID: "build-1", runnerID: "local-runner", target: "linux", message: "active", authRequired: false })).toEqual({
      pathname: "/api/runner/heartbeat",
      body: { runnerId: "local-runner", buildId: "build-1", target: "linux", message: "active" },
    });
  });

  test("uses build-scoped requests only when runner authentication is required", () => {
    expect(runnerTaskRequest({ operation: "claim", buildID: "build-1", authRequired: true })).toEqual({
      pathname: "/api/runner/tasks/build-1/claim",
      body: {},
    });
    expect(runnerTaskRequest({ operation: "heartbeat", buildID: "build-1", message: "active", authRequired: true })).toEqual({
      pathname: "/api/runner/tasks/build-1/heartbeat",
      body: { message: "active" },
    });
    expect(() => runnerTaskRequest({ operation: "claim", authRequired: true })).toThrow("BUILD_ID is required");
  });
});

describe("runner bearer delivery", () => {
  test("accepts only safe relative token paths", () => {
    expect(resolveRunnerTokenPath("/alloc/secrets", "vela-runner-auth")).toBe(
      path.resolve("/alloc/secrets", "vela-runner-auth"),
    );
    expect(() => resolveRunnerTokenPath("/alloc/secrets", "../token")).toThrow("safe relative");
    expect(() => resolveRunnerTokenPath("/alloc/secrets", "/token")).toThrow("safe relative");
  });

  test("reads a non-empty bearer without exposing it", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-token-"));
    try {
      await writeFile(path.join(directory, "vela-runner-auth"), "runner-test-token\n");
      expect(await loadRunnerBearer({ secretsDir: directory, tokenFile: "vela-runner-auth" })).toBe(
        "runner-test-token",
      );
      await writeFile(path.join(directory, "vela-runner-auth"), "\n");
      await expect(
        loadRunnerBearer({ secretsDir: directory, tokenFile: "vela-runner-auth", required: true }),
      ).rejects.toThrow("empty");
      await expect(
        loadRunnerBearer({ secretsDir: directory, tokenFile: "missing", required: true }),
      ).rejects.toThrow("unavailable");
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  });

  test("reads execution capability from an allocation secret without exposing it", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-execution-"));
    try {
      await writeFile(path.join(directory, "vela-runner-execution"), "execution-test-token\n");
      expect(await loadExecutionCapability({ secretsDir: directory, required: true })).toBe("execution-test-token");
      await expect(loadExecutionCapability({ secretsDir: directory, tokenFile: "missing", required: true })).rejects.toThrow("unavailable");
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  });

  test("attaches bearer and execution capability to JSON and multipart API requests", async () => {
    const calls: Array<{ url: string; options: RequestInit }> = [];
    setMockFetch(async (url, options = {}) => {
      calls.push({ url: String(url), options });
      return new Response(JSON.stringify({ uri: "local-upload://output" }), { status: 200 });
    });
    setRunnerBearerForTest("runner-test-token");
    setExecutionCapabilityForTest("execution-test-token");
    await request("/api/runner/tasks/claim", { method: "POST", body: "{}" });

    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-upload-"));
    try {
      const file = path.join(directory, "output.bin");
      await writeFile(file, "output");
      await upload(file);
      await downloadToFile(
        "http://localhost:8080/api/uploads/input/download",
        path.join(directory, "input.bin"),
      );
    } finally {
      await rm(directory, { recursive: true, force: true });
    }

    expect(calls).toHaveLength(3);
    for (const call of calls) {
      const headers = new Headers(call.options.headers);
      expect(headers.get("Authorization")).toBe("Bearer runner-test-token");
      expect(headers.get("X-Runner-Execution")).toBe("execution-test-token");
    }
  });

  test("reports structured API error messages instead of object coercions", async () => {
    setMockFetch(async () => new Response(JSON.stringify({
      error: { code: "BUILD_STATE_CONFLICT", message: "execution no longer accepts output" },
    }), { status: 409 }));
    await expect(request("/api/runner/tasks/build-1/artifacts/final", { method: "POST", body: "{}" })).rejects.toThrow(
      "execution no longer accepts output",
    );
  });

  test("does not add Authorization without a bearer", async () => {
    let headers: Headers | undefined;
    setMockFetch(async (_url, options = {}) => {
      headers = new Headers(options.headers);
      return new Response(JSON.stringify({}), { status: 200 });
    });
    await request("/api/runner/tasks/claim", { method: "POST", body: "{}" });
    expect(headers?.get("Authorization")).toBeNull();
    expect(headers?.get("X-Runner-Execution")).toBeNull();
  });
});

describe("controlled repackage", () => {
  const docs: ReleaseDocsSnapshot = {
    productReleaseId: "release-1", version: "2.0", targetChannel: "beta", releaseTitle: "Release 2.0",
    releaseNotesMarkdown: "**Changes**", noMigrationRequired: true, noBreakingChanges: true,
    generatedAt: "2026-12-04T00:00:00Z",
  };

  test("canonical stream matches Go numeric and UTF8 contract", () => {
    const stream = "o2:s1:aa5:ztfn3ff8000000000000n0000000000000000s2:és6:<>&\u2028";
    expect(canonicalValueSHA256({ "é": "<>&\u2028", a: [null, true, false, 1.5, -0] }))
      .toBe(createHash("sha256").update(stream).digest("hex"));
    expect(() => canonicalValueSHA256(Number.MAX_SAFE_INTEGER + 1)).toThrow("interoperable range");
    expect(() => canonicalValueSHA256(Infinity)).toThrow("interoperable range");
  });

  test("lock hash normalizes ordering but includes template contents", () => {
    const lock = { productId: "p", components: [{ id: "b" }, { id: "a", sourceIdentity: { resolvedAt: "today" } }], templates: { "setup.iss": "v1" } };
    const digest = canonicalBuildLockHash(lock);
    expect(canonicalBuildLockHash({ ...lock, components: [{ id: "a", sourceIdentity: { resolvedAt: "tomorrow" } }, { id: "b" }] })).toBe(digest);
    expect(canonicalBuildLockHash({ ...lock, templates: { "setup.iss": "v2" } }) === digest).toBe(false);
  });

  test("documents preserve source QA lineage and reject tampering", () => {
    const digest = releaseDocsSHA256(docs);
    expect(releaseDocsSHA256({ ...docs, generatedAt: "2026-12-05T00:00:00Z" })).toBe(digest);
    const files = releaseDocumentFiles(docs, "qa-build", "a".repeat(64), digest);
    expect(Object.keys(files)).toHaveLength(5);
    expect(files["RELEASE_NOTES.txt"].startsWith("\uFEFF")).toBe(true);
    expect(JSON.parse(files["release-info.json"]).sourceQaBuildId).toBe("qa-build");
    expect(() => releaseDocumentFiles({ ...docs, releaseNotesMarkdown: "tampered" }, "qa-build", "a".repeat(64), digest)).toThrow("sha256 mismatch");
  });

  test("templates reject unsafe paths, unknown values and secrets", () => {
    expect(renderTemplate("{{version}} {{customer.name}} {{ports.web}}", { version: "2.0", customer: { name: "Acme" }, ports: { web: 8080 } })).toBe("2.0 Acme 8080");
    for (const name of ["../escape", "C:\\escape", "/escape", "release-docs/info", "config/../escape", "config/%2e%2e", "nul.txt"]) {
      expect(() => safeTemplatePath(name)).toThrow();
    }
    expect(() => renderTemplate("{{missing}}", {})).toThrow("unknown template variable");
    expect(() => renderTemplate("{{password}}", { password: "secret" })).toThrow("not permitted");
    expect(() => renderTemplate("{{public}}", { public: "secret://credential" })).toThrow("public scalar");
  });

  test("archive smoke verifies actual five documents, metadata and compose", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-release-smoke-"));
    const file = path.join(directory, "release.tar.gz");
    const files = releaseDocumentFiles(docs, "qa-build", "a".repeat(64), releaseDocsSHA256(docs));
    const digest = createHash("sha256").update("installer").digest("hex");
    const entries = Object.entries(files).map(([name, content]) => tarEntry(`./release-docs/${name}`, content));
    try {
      await writeFile(file, gzipSync(Buffer.concat([...entries, tarEntry("./docker-compose.yml", "services: {}\n"), Buffer.alloc(1024)])));
      await expect(verifyLinuxReleaseArchive(file, files, digest)).rejects.toThrow("missing velactl");
      for (const [content, executable, reason] of [["installer", false, "non-executable"], ["changed", true, "digest mismatch"]] as const) {
        await writeFile(file, gzipSync(Buffer.concat([...entries, tarEntry("./velactl", content, executable), Buffer.alloc(1024)])));
        await expect(verifyLinuxReleaseArchive(file, files, digest)).rejects.toThrow(reason);
      }
      await writeFile(file, gzipSync(Buffer.concat([...entries, tarEntry("./velactl", "installer", true), tarEntry("./docker-compose.yml", "services: {}"), Buffer.alloc(1024)])));
      await verifyLinuxReleaseArchive(file, files, digest);
      await writeFile(file, gzipSync(Buffer.concat([...entries.slice(1), tarEntry("./docker-compose.yml", "services: {}\n"), Buffer.alloc(1024)])));
      await expect(verifyLinuxReleaseArchive(file, files, digest)).rejects.toThrow("missing compose or release documents");
      await writeFile(file, gzipSync(Buffer.concat([...entries.filter((_entry, index) => index !== 4), tarEntry("./release-docs/release-info.json", "{}"), tarEntry("./docker-compose.yml", "services: {}\n"), Buffer.alloc(1024)])));
      await expect(verifyLinuxReleaseArchive(file, files, digest)).rejects.toThrow("document mismatch");
      await writeFile(file, "not an archive");
      await expect(verifyLinuxReleaseArchive(file, files, digest)).rejects.toThrow();
    } finally { await rm(directory, { recursive: true, force: true }); }
  });

  test("repackage rejects forged hashes before fetching or packaging", async () => {
    const build: RunnerBuild = { id: "repackage", kind: "release_repackage", productId: "p", target: "linux", version: "2.0",
      parentBuildId: "qa", productReleaseId: docs.productReleaseId, buildLock: { productId: "p", target: "linux", version: "2.0" },
      buildLockHash: "f".repeat(64), releaseDocs: docs, releaseDocsSha256: releaseDocsSHA256(docs) };
    setMockFetch(async () => { throw new Error("must not fetch"); });
    await expect(runPackaging(build)).rejects.toThrow("integrity mismatch");
  });

  test("OCI reference proxy cannot substitute image identity or platform", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-oci-reference-"));
    const digest = `sha256:${"a".repeat(64)}`;
    const component = { id: "api", uri: `docker://registry.test/team/api@${digest}`, sha256: "a".repeat(64),
      source: { kind: "oci-image" }, sourceIdentity: { providerId: "registry", imageRepository: "team/api",
        imageDigest: digest, deliveryMode: "reference", platform: "linux/amd64", mediaType: "application/vnd.oci.image.manifest.v1+json", imageSize: 100 } };
    const response = { image: component.uri, digest, platform: "linux/amd64", mediaType: component.sourceIdentity.mediaType, manifestSize: 100 };
    try {
      await mkdir(path.join(directory, "context", "components"), { recursive: true });
      await mkdir(path.join(directory, "context", "rendered"), { recursive: true });
      setMockFetch(async () => Response.json(response));
      await downloadComponents({ id: "r", kind: "release_repackage", buildLock: { components: [component] } }, directory);
      const manifest = await readFile(path.join(directory, "context", "rendered", "components.json"), "utf8");
      expect(manifest.includes(`registry.test/team/api@${digest}`)).toBe(true);
      setMockFetch(async () => Response.json({ ...response, platform: "linux/arm64" }));
      await expect(downloadComponents({ id: "r", kind: "release_repackage", buildLock: { components: [component] } }, directory)).rejects.toThrow("does not match lock");
    } finally { await rm(directory, { recursive: true, force: true }); }
  });

  test("Linux runtime keeps locked compose template at archive root", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-compose-template-"));
    const compose = "services:\n  api:\n    image: registry.test/api@sha256:locked\n";
    try {
      await writeFile(path.join(directory, "docker-compose.yml"), compose);
      await renderWorkloadFiles({ schemaVersion: "packaging.dagger/v1", kind: "release_repackage", buildId: "b", productId: "p", target: "linux", version: "2" }, directory);
      expect(await readFile(path.join(directory, "docker-compose.yml"), "utf8")).toBe(compose);
      expect(await readFile(path.join(directory, "rendered", "docker-compose.yml"), "utf8")).toBe(compose);
    } finally { await rm(directory, { recursive: true, force: true }); }
  });

  test("Linux repackage returns evidence only after real tar smoke and scoped uploads", async () => {
    const previousDagger = process.env.USE_DAGGER_FOR_LINUX;
    const previousPackager = process.env.LINUX_PACKAGER_CMD;
    const previousDaggerPackager = process.env.DAGGER_LINUX_PACKAGE_CMD;
    process.env.USE_DAGGER_FOR_LINUX = "false";
    delete process.env.LINUX_PACKAGER_CMD;
    delete process.env.DAGGER_LINUX_PACKAGE_CMD;
    const previousBinary = process.env.VELACTL_BINARY_PATH;
    process.env.VELACTL_BINARY_PATH = path.resolve("package-runner.test.ts");
    const id = `runner-release-${Date.now()}`;
    const lock = { productId: "p", target: "linux", version: "2.0", config: {}, components: [], workloads: [], templates: {} };
    const uploads: string[] = [];
    const scopedBuild: RunnerBuild = { id, kind: "release_repackage", productId: "p", target: "linux", version: "2.0",
      productReleaseId: docs.productReleaseId, parentBuildId: "qa-build", buildLock: lock,
      buildLockHash: canonicalBuildLockHash(lock), releaseDocs: docs, releaseDocsSha256: releaseDocsSHA256(docs) };
    setMockFetch(async (url, options) => {
      const address = String(url);
      if (address.includes("/artifacts/")) {
        expect(options?.body instanceof FormData).toBe(true);
        uploads.push(address);
        return Response.json({ uri: `local-upload://artifact/${uploads.length}` });
      }
      return Response.json({});
    });
    try {
      if (process.platform === "win32") {
        // Windows bsdtar drops the POSIX execute bit. The Linux archive must fail closed.
        await expect(runPackaging(scopedBuild)).rejects.toThrow("non-executable velactl");
        expect(uploads).toHaveLength(0);
        await expect(access(path.join(os.tmpdir(), `packaging-${id}`))).rejects.toThrow();
        return;
      }
      const result = await runPackaging(scopedBuild);
      expect(result).toEqual({ status: "succeeded", buildLockHash: scopedBuild.buildLockHash,
        releaseDocsSha256: scopedBuild.releaseDocsSha256, smokeVerified: true });
      expect(uploads).toHaveLength(2);
      expect(uploads.every((url) => url.includes(`/api/runner/tasks/${id}/artifacts/`))).toBe(true);
      await expect(access(path.join(os.tmpdir(), `packaging-${id}`))).rejects.toThrow();
    } finally {
      const directory = path.join(os.tmpdir(), `packaging-${id}`);
      if (previousBinary === undefined) delete process.env.VELACTL_BINARY_PATH;
      else process.env.VELACTL_BINARY_PATH = previousBinary;
      await removeWorkspaceSafely(directory);
      if (previousDagger === undefined) delete process.env.USE_DAGGER_FOR_LINUX;
      else process.env.USE_DAGGER_FOR_LINUX = previousDagger;
      if (previousPackager === undefined) delete process.env.LINUX_PACKAGER_CMD;
      else process.env.LINUX_PACKAGER_CMD = previousPackager;
      if (previousDaggerPackager === undefined) delete process.env.DAGGER_LINUX_PACKAGE_CMD;
      else process.env.DAGGER_LINUX_PACKAGE_CMD = previousDaggerPackager;
    }
  });

  test("repackage never substitutes unlocked component list or wildcard sources", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-locked-only-"));
    const payload = "locked";
    const digest = createHash("sha256").update(payload).digest("hex");
    const urls: string[] = [];
    setMockFetch(async (url) => { urls.push(String(url)); return new Response(payload); });
    try {
      await mkdir(path.join(directory, "context", "components"), { recursive: true });
      await mkdir(path.join(directory, "context", "rendered"), { recursive: true });
      const locked = { id: "engine", uri: "https://example.test/locked", sha256: digest };
      await downloadComponents({ id: "repackage", kind: "release_repackage", components: [{ id: "forged", uri: "https://example.test/forged" }], buildLock: { components: [locked] } }, directory);
      expect(urls.some((url) => url.includes("forged"))).toBe(false);
      expect(urls.some((url) => url === locked.uri)).toBe(true);
      await expect(downloadComponents({ id: "r", kind: "release_repackage", buildLock: { components: [{ ...locked, uri: "s3://bucket/*" }] } }, directory)).rejects.toThrow("not exactly locked");
      await expect(downloadComponents({ id: "r", kind: "release_repackage", buildLock: { components: [{ ...locked, sha256: "" }] } }, directory)).rejects.toThrow("not exactly locked");
      const executable = path.join(directory, "fake.exe");
      await writeFile(executable, "Vela Windows setup placeholder");
      await expect(verifyWindowsExecutable(executable)).rejects.toThrow("PE executable");
    } finally { await rm(directory, { recursive: true, force: true }); }
  });

  test("optional windows signing skips when disabled and fails closed when requested without command", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-win-sign-"));
    const output = path.join(directory, "setup.exe");
    const prevCmd = process.env.WINDOWS_SIGNING_CMD;
    const prevEnabled = process.env.VELA_WINDOWS_SIGNING_ENABLED;
    setMockFetch(async () => new Response(JSON.stringify({ ok: true }), { status: 200 }));
    try {
      await writeFile(output, "MZstub");
      process.env.WINDOWS_SIGNING_CMD = "echo should-not-run";
      process.env.VELA_WINDOWS_SIGNING_ENABLED = "false";
      const skipped = await signWindowsArtifact(
        { id: "win-skip", target: "windows", windowsSigningRequested: false, windowsSigningStatus: "skipped" },
        directory,
        output,
      );
      expect(skipped).toBe(false);

      delete process.env.WINDOWS_SIGNING_CMD;
      process.env.VELA_WINDOWS_SIGNING_ENABLED = "true";
      await expect(
        signWindowsArtifact(
          { id: "win-req", target: "windows", windowsSigningRequested: true, windowsSigningStatus: "pending" },
          directory,
          output,
        ),
      ).rejects.toThrow("WINDOWS_SIGNING_CMD is not configured");
    } finally {
      if (prevCmd === undefined) delete process.env.WINDOWS_SIGNING_CMD;
      else process.env.WINDOWS_SIGNING_CMD = prevCmd;
      if (prevEnabled === undefined) delete process.env.VELA_WINDOWS_SIGNING_ENABLED;
      else process.env.VELA_WINDOWS_SIGNING_ENABLED = prevEnabled;
      await rm(directory, { recursive: true, force: true });
    }
  });

  test("verifies real signtool sign on candidate builds when signing is requested and skips verify for fixture scripts", async () => {
    const directory = await mkdtemp(path.join(os.tmpdir(), "runner-win-sign-verify-"));
    const output = path.join(directory, "setup.exe");
    const prevCmd = process.env.WINDOWS_SIGNING_CMD;
    const prevEnabled = process.env.VELA_WINDOWS_SIGNING_ENABLED;
    const prevSigntool = process.env.WINDOWS_SIGNTOOL;
    setMockFetch(async () => new Response(JSON.stringify({ ok: true }), { status: 200 }));
    try {
      await writeFile(output, "MZstub");
      process.env.VELA_WINDOWS_SIGNING_ENABLED = "true";
      process.env.WINDOWS_SIGNING_CMD = "echo signtool.exe sign /fd SHA256 %OUTPUT%";
      process.env.WINDOWS_SIGNTOOL = "custom-signtool.exe";

      const verifyCalls: Array<{ cmd: string; args: string[] }> = [];
      const signed = await signWindowsArtifact(
        { id: "win-cand-ok", kind: "candidate", target: "windows", windowsSigningRequested: true },
        directory,
        output,
        (cmd, args) => {
          verifyCalls.push({ cmd, args });
          return { ok: true, output: "verified" };
        },
      );
      expect(signed).toBe(true);
      expect(verifyCalls).toEqual([{ cmd: "custom-signtool.exe", args: ["verify", "/pa", output] }]);

      await expect(
        signWindowsArtifact(
          { id: "win-cand-fail", kind: "candidate", target: "windows", windowsSigningRequested: true },
          directory,
          output,
          () => ({ ok: false, output: "SignTool Error: No signature found" }),
        ),
      ).rejects.toThrow("No signature found");

      // Fixture signing command on candidate build must not invoke signtool verify
      process.env.WINDOWS_SIGNING_CMD = "echo windows_signing_fixture.py";
      const fixtureVerifyCalls: Array<{ cmd: string; args: string[] }> = [];
      const fixtureSigned = await signWindowsArtifact(
        { id: "win-cand-fixture", kind: "candidate", target: "windows", windowsSigningRequested: true },
        directory,
        output,
        (cmd, args) => {
          fixtureVerifyCalls.push({ cmd, args });
          return { ok: true, output: "" };
        },
      );
      expect(fixtureSigned).toBe(true);
      expect(fixtureVerifyCalls).toHaveLength(0);
    } finally {
      if (prevCmd === undefined) delete process.env.WINDOWS_SIGNING_CMD;
      else process.env.WINDOWS_SIGNING_CMD = prevCmd;
      if (prevEnabled === undefined) delete process.env.VELA_WINDOWS_SIGNING_ENABLED;
      else process.env.VELA_WINDOWS_SIGNING_ENABLED = prevEnabled;
      if (prevSigntool === undefined) delete process.env.WINDOWS_SIGNTOOL;
      else process.env.WINDOWS_SIGNTOOL = prevSigntool;
      await rm(directory, { recursive: true, force: true });
    }
  });
});

describe("runner security hardening", () => {
  test("loads file-backed build secrets, prioritizes file over env, and fails closed on invalid files", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "runner-build-secrets-"));
    const prevSecretsDir = process.env.NOMAD_SECRETS_DIR;
    const prevSecretsFile = process.env.PACKAGING_BUILD_SECRETS_FILE;
    const prevEnvSecret = process.env.PACKAGING_SECRET_DB_PASS;
    const prevFallbackSecret = process.env.PACKAGING_SECRET_ENV_ONLY;
    try {
      expect(await loadBuildSecretsFromFile({ secretsDir: "" })).toEqual({});
      expect(await loadBuildSecretsFromFile({ secretsDir: dir })).toEqual({});

      await expect(
        loadBuildSecretsFromFile({ secretsDir: dir, secretsFile: "../escape.json" }),
      ).rejects.toThrow("safe relative");
      await expect(
        loadBuildSecretsFromFile({ secretsDir: dir, secretsFile: "sub/secrets.json" }),
      ).rejects.toThrow("safe relative");
      await expect(
        loadBuildSecretsFromFile({ secretsDir: dir, secretsFile: "sub\\secrets.json" }),
      ).rejects.toThrow("safe relative");

      await writeFile(path.join(dir, "bad.json"), "{not-valid-json");
      await expect(
        loadBuildSecretsFromFile({ secretsDir: dir, secretsFile: "bad.json" }),
      ).rejects.toThrow("invalid build secrets JSON");

      await writeFile(path.join(dir, "array.json"), '["a"]');
      await expect(
        loadBuildSecretsFromFile({ secretsDir: dir, secretsFile: "array.json" }),
      ).rejects.toThrow("JSON object");

      await writeFile(path.join(dir, "nonstring.json"), JSON.stringify({ PACKAGING_SECRET_NUM: 123 }));
      await expect(
        loadBuildSecretsFromFile({ secretsDir: dir, secretsFile: "nonstring.json" }),
      ).rejects.toThrow("must be a string");

      await writeFile(
        path.join(dir, "vela-build-secrets.json"),
        JSON.stringify({ PACKAGING_SECRET_DB_PASS: "from-file" }),
      );
      process.env.NOMAD_SECRETS_DIR = dir;
      delete process.env.PACKAGING_BUILD_SECRETS_FILE;
      process.env.PACKAGING_SECRET_DB_PASS = "from-env";
      process.env.PACKAGING_SECRET_ENV_ONLY = "env-fallback";

      const loaded = await loadBuildSecretsFromFile();
      expect(loaded).toEqual({ PACKAGING_SECRET_DB_PASS: "from-file" });

      const stats = { count: 0 };
      const resolved = resolveSecretRefs(
        { db: "secret://db_pass", extra: "secret:env_only", plain: "hello" },
        stats,
        loaded,
      );
      expect(resolved).toEqual({ db: "from-file", extra: "env-fallback", plain: "hello" });
      expect(stats.count).toBe(2);

      const inlineStats = { count: 0 };
      expect(resolveInlineSecretRefs("pw=secret://db_pass&e=secret:env_only", inlineStats, loaded)).toBe(
        "pw=from-file&e=env-fallback",
      );
      expect(inlineStats.count).toBe(2);

      expect(() => resolveSecretRefs("secret://missing_key", { count: 0 }, loaded)).toThrow(
        "missing secret environment PACKAGING_SECRET_MISSING_KEY",
      );
      expect(() => resolveInlineSecretRefs("x=secret://missing_key", { count: 0 }, loaded)).toThrow(
        "missing secret environment PACKAGING_SECRET_MISSING_KEY",
      );

      // Verify renderConfigs reads from file-backed secrets when called standalone
      const ws = await mkdtemp(path.join(os.tmpdir(), "runner-render-secrets-"));
      try {
        await mkdir(path.join(ws, "context", "rendered"), { recursive: true });
        await renderConfigs(
          {
            id: "b-sec",
            buildLock: {
              configFiles: [{ path: "conf/db.ini", content: "password=secret://db_pass\n" }],
            },
          },
          ws,
        );
        expect(await readFile(path.join(ws, "context", "conf", "db.ini"), "utf8")).toBe("password=from-file\n");
      } finally {
        await rm(ws, { recursive: true, force: true });
      }
    } finally {
      if (prevSecretsDir === undefined) delete process.env.NOMAD_SECRETS_DIR;
      else process.env.NOMAD_SECRETS_DIR = prevSecretsDir;
      if (prevSecretsFile === undefined) delete process.env.PACKAGING_BUILD_SECRETS_FILE;
      else process.env.PACKAGING_BUILD_SECRETS_FILE = prevSecretsFile;
      if (prevEnvSecret === undefined) delete process.env.PACKAGING_SECRET_DB_PASS;
      else process.env.PACKAGING_SECRET_DB_PASS = prevEnvSecret;
      if (prevFallbackSecret === undefined) delete process.env.PACKAGING_SECRET_ENV_ONLY;
      else process.env.PACKAGING_SECRET_ENV_ONLY = prevFallbackSecret;
      await rm(dir, { recursive: true, force: true });
    }
  });

  test("upload enforces redirect: error", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "runner-upload-redirect-"));
    let capturedOptions: RequestInit | undefined;
    setMockFetch(async (_url, options) => {
      capturedOptions = options;
      return Response.json({ uri: "local-upload://artifact/1" });
    });
    try {
      const file = path.join(dir, "pkg.tar.gz");
      await writeFile(file, "payload");
      await upload(file, "build-redir", "final");
      expect(capturedOptions?.redirect).toBe("error");
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });

  test("removeWorkspaceSafely cleans read-only files/dirs and RUNNER_KEEP_WORKSPACE preserves workspace", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "runner-ro-cleanup-"));
    const roDir = path.join(dir, "context", "release-docs");
    await mkdir(roDir, { recursive: true });
    const roFile = path.join(roDir, "RELEASE_NOTES.txt");
    await writeFile(roFile, "immutable notes");
    await chmod(roFile, 0o444);
    await chmod(roDir, 0o555);
    await removeWorkspaceSafely(dir);
    await expect(access(dir)).rejects.toThrow();
    // Safe no-op when directory does not exist
    await removeWorkspaceSafely(dir);

    // Verify RUNNER_KEEP_WORKSPACE=true retains workspace on runPackaging
    const prevKeep = process.env.RUNNER_KEEP_WORKSPACE;
    const prevDagger = process.env.USE_DAGGER_FOR_LINUX;
    const prevPackager = process.env.LINUX_PACKAGER_CMD;
    const id = `runner-keep-${Date.now()}`;
    const workspaceDir = path.join(os.tmpdir(), `packaging-${id}`);
    setMockFetch(async () => Response.json({}));
    try {
      process.env.RUNNER_KEEP_WORKSPACE = "true";
      process.env.USE_DAGGER_FOR_LINUX = "false";
      process.env.LINUX_PACKAGER_CMD = "exit 1";
      await expect(
        runPackaging({
          id,
          kind: "candidate",
          productId: "p",
          target: "linux",
          version: "1.0.0",
          components: [],
        }),
      ).rejects.toThrow();
      // Workspace must still exist because RUNNER_KEEP_WORKSPACE=true
      await access(workspaceDir);
    } finally {
      if (prevKeep === undefined) delete process.env.RUNNER_KEEP_WORKSPACE;
      else process.env.RUNNER_KEEP_WORKSPACE = prevKeep;
      if (prevDagger === undefined) delete process.env.USE_DAGGER_FOR_LINUX;
      else process.env.USE_DAGGER_FOR_LINUX = prevDagger;
      if (prevPackager === undefined) delete process.env.LINUX_PACKAGER_CMD;
      else process.env.LINUX_PACKAGER_CMD = prevPackager;
      await removeWorkspaceSafely(workspaceDir);
    }
  });

  test("renderCompose safely quotes YAML scalars/keys and omits undefined values", () => {
    expect(yamlQuote("plain-value")).toBe("plain-value");
    expect(yamlQuote("nginx:1.25")).toBe('"nginx:1.25"');
    expect(yamlQuote("a # comment")).toBe('"a # comment"');
    expect(yamlQuote('say "hi"')).toBe('"say \\"hi\\""');
    expect(yamlQuote("line1\nprivileged: true")).toBe('"line1\\nprivileged: true"');
    expect(yamlQuote("")).toBe('""');
    expect(yamlQuote("true")).toBe('"true"');

    const yaml = renderCompose(
      {
        schemaVersion: "packaging.dagger/v1",
        buildId: "b1",
        productId: "p",
        target: "linux",
        version: "1.0.0",
        config: {
          note: "foo: bar # baz\nprivileged: true",
        },
      },
      [
        {
          id: "api:svc\ninjected",
          runtime: "docker",
          docker: {
            image: "registry.test/app:1.0\nprivileged: true",
            containerName: 'app "main" #1',
            restart: "unless-stopped",
            ports: ["8080:80", undefined as unknown as string],
            command: "sh -c 'echo {{note}}'",
            environment: {
              NORMAL: "hello",
              SPECIAL: "a: b # c\nd",
              EMPTY_NULL: null,
              OMITTED_UNDEF: undefined,
              "BAD:KEY\nINJECT": "val",
            },
          },
        },
      ],
    );

    expect(yaml).toContain('  "api:svc\\ninjected":');
    expect(yaml).toContain('    image: "registry.test/app:1.0\\nprivileged: true"');
    expect(yaml).toContain('    container_name: "app \\"main\\" #1"');
    expect(yaml).toContain('      - "8080:80"');
    expect(yaml).toContain('      SPECIAL: "a: b # c\\nd"');
    expect(yaml).toContain('      EMPTY_NULL: ""');
    expect(yaml).toContain('      "BAD:KEY\\nINJECT": val');
    expect(yaml.includes("OMITTED_UNDEF")).toBe(false);
    expect(yaml.includes("undefined")).toBe(false);
    // No injected top-level or service-level `privileged: true` line
    expect(yaml.split("\n").some((line) => /^\s*privileged:/.test(line))).toBe(false);
  });
});
