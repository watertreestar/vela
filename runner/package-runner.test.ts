import { afterEach, describe, expect, test } from "bun:test";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import {
  loadRunnerBearer,
  loadExecutionCapability,
  request,
  runnerTaskRequest,
  resolveRunnerTokenPath,
  downloadToFile,
  downloadComponents,
  setExecutionCapabilityForTest,
  setRunnerBearerForTest,
  upload,
  verifyOCIArchive,
} from "./package-runner.ts";

const originalFetch = globalThis.fetch;
const originalAPIURL = process.env.PACKAGING_API_URL;
const originalS3PublicURL = process.env.S3_PUBLIC_URL;
const originalMinIOPublicURL = process.env.MINIO_PUBLIC_URL;

function setMockFetch(handler: (url: string | URL | Request, options?: RequestInit) => Promise<Response>): void {
  globalThis.fetch = handler as unknown as typeof fetch;
}

function tarEntry(name: string, payload: string | Uint8Array): Buffer {
  const body = Buffer.from(payload);
  const header = Buffer.alloc(512);
  header.write(name, 0, 100, "utf8");
  header.write("0000644\0", 100, 8, "ascii");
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
