import { describe, expect, test } from "bun:test";
import { createHash } from "node:crypto";
import { mkdtemp, mkdir, readFile, rm, stat, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { deflateRawSync, gzipSync } from "node:zlib";
import { extractArchiveSafely, validateSafePackagePath } from "./archive-extract.ts";
import { downloadComponents, renderConfigs, type RunnerBuild } from "./package-runner.ts";

function buildTarHeader(name: string, size: number, typeFlag = "0"): Buffer {
  const header = Buffer.alloc(512, 0);
  header.write(name, 0, Math.min(100, Buffer.byteLength(name)), "utf8");
  header.write("0000644\0", 100, 8, "ascii");
  header.write("0000000\0", 108, 8, "ascii");
  header.write("0000000\0", 116, 8, "ascii");
  header.write(size.toString(8).padStart(11, "0") + "\0", 124, 12, "ascii");
  header.write("00000000000\0", 136, 12, "ascii");
  header.fill(0x20, 148, 156);
  header.write(typeFlag, 156, 1, "ascii");
  header.write("ustar\0", 257, 6, "ascii");
  header.write("00", 263, 2, "ascii");
  let checksum = 0;
  for (let i = 0; i < 512; i += 1) checksum += header[i];
  header.write(checksum.toString(8).padStart(6, "0") + "\0 ", 148, 8, "ascii");
  return header;
}

function makeTarGz(entries: Array<{ name: string; content?: string; typeFlag?: string }>): Buffer {
  const chunks: Buffer[] = [];
  for (const entry of entries) {
    const body = Buffer.from(entry.content || "", "utf8");
    const typeFlag = entry.typeFlag || "0";
    chunks.push(buildTarHeader(entry.name, typeFlag === "0" ? body.length : 0, typeFlag));
    if (typeFlag === "0" && body.length > 0) {
      chunks.push(body);
      const pad = (512 - (body.length % 512)) % 512;
      if (pad > 0) chunks.push(Buffer.alloc(pad, 0));
    }
  }
  chunks.push(Buffer.alloc(1024, 0));
  return gzipSync(Buffer.concat(chunks));
}

function makeZip(entries: Array<{ name: string; content: string; deflate?: boolean; symlink?: boolean }>): Buffer {
  const localParts: Buffer[] = [];
  const cdParts: Buffer[] = [];
  let offset = 0;

  for (const entry of entries) {
    const nameBuf = Buffer.from(entry.name, "utf8");
    const rawBuf = Buffer.from(entry.content, "utf8");
    const compBuf = entry.deflate ? deflateRawSync(rawBuf) : rawBuf;
    const method = entry.deflate ? 8 : 0;

    const local = Buffer.alloc(30 + nameBuf.length);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(method, 8);
    local.writeUInt32LE(compBuf.length, 18);
    local.writeUInt32LE(rawBuf.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    nameBuf.copy(local, 30);
    localParts.push(local, compBuf);

    const cd = Buffer.alloc(46 + nameBuf.length);
    cd.writeUInt32LE(0x02014b50, 0);
    cd.writeUInt16LE(0x0314, 4);
    cd.writeUInt16LE(20, 6);
    cd.writeUInt16LE(method, 10);
    cd.writeUInt32LE(compBuf.length, 20);
    cd.writeUInt32LE(rawBuf.length, 24);
    cd.writeUInt16LE(nameBuf.length, 28);
    cd.writeUInt32LE(entry.symlink ? (0o120777 << 16) >>> 0 : (0o100644 << 16) >>> 0, 38);
    cd.writeUInt32LE(offset, 42);
    nameBuf.copy(cd, 46);
    cdParts.push(cd);

    offset += local.length + compBuf.length;
  }

  const cdBuf = Buffer.concat(cdParts);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(entries.length, 8);
  eocd.writeUInt16LE(entries.length, 10);
  eocd.writeUInt32LE(cdBuf.length, 12);
  eocd.writeUInt32LE(offset, 16);

  return Buffer.concat([...localParts, cdBuf, eocd]);
}

describe("archive-extract & Runner config/component materialization", () => {
  test("extractArchiveSafely extracts valid tar.gz and zip archives", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "vela-extract-ok-"));
    try {
      const tarPath = path.join(dir, "db.tar.gz");
      await writeFile(tarPath, makeTarGz([{ name: "bin/postgres", content: "pg18-binary" }, { name: "README.txt", content: "ok" }]));
      const tarDest = path.join(dir, "out-tar");
      const tarRes = await extractArchiveSafely(tarPath, tarDest);
      expect(tarRes.format).toBe("tar.gz");
      expect(tarRes.entryCount).toBe(2);
      expect(await readFile(path.join(tarDest, "bin", "postgres"), "utf8")).toBe("pg18-binary");

      const zipPath = path.join(dir, "db.zip");
      await writeFile(zipPath, makeZip([{ name: "conf/db.ini", content: "max_conn=200", deflate: true }]));
      const zipDest = path.join(dir, "out-zip");
      const zipRes = await extractArchiveSafely(zipPath, zipDest);
      expect(zipRes.format).toBe("zip");
      expect(zipRes.entryCount).toBe(1);
      expect(await readFile(path.join(zipDest, "conf", "db.ini"), "utf8")).toBe("max_conn=200");
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });

  test("extractArchiveSafely blocks TarSlip, ZipSlip, symlink/hardlink, size bombs and unsupported formats", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "vela-extract-bad-"));
    try {
      const tarSlip = path.join(dir, "slip.tar.gz");
      await writeFile(tarSlip, makeTarGz([{ name: "../escape.txt", content: "evil" }]));
      await expect(extractArchiveSafely(tarSlip, path.join(dir, "d1"))).rejects.toThrow(/escapes/i);

      const tarSymlink = path.join(dir, "sym.tar.gz");
      await writeFile(tarSymlink, makeTarGz([{ name: "link", typeFlag: "2" }]));
      await expect(extractArchiveSafely(tarSymlink, path.join(dir, "d2"))).rejects.toThrow(/link entry/i);

      const zipSlip = path.join(dir, "slip.zip");
      await writeFile(zipSlip, makeZip([{ name: "../../pwn.txt", content: "evil" }]));
      await expect(extractArchiveSafely(zipSlip, path.join(dir, "d3"))).rejects.toThrow(/escapes/i);

      const zipSym = path.join(dir, "sym.zip");
      await writeFile(zipSym, makeZip([{ name: "evil-link", content: "/etc/passwd", symlink: true }]));
      await expect(extractArchiveSafely(zipSym, path.join(dir, "d4"))).rejects.toThrow(/symlink/i);

      const bombZip = path.join(dir, "bomb.zip");
      await writeFile(bombZip, makeZip([{ name: "big.txt", content: "x".repeat(2048), deflate: true }]));
      await expect(extractArchiveSafely(bombZip, path.join(dir, "d5"), { maxBytes: 512 })).rejects.toThrow(/exceeds limit/i);

      const plain = path.join(dir, "plain.bin");
      await writeFile(plain, Buffer.from("not an archive"));
      await expect(extractArchiveSafely(plain, path.join(dir, "d6"))).rejects.toThrow(/unsupported archive format/i);

      expect(() => validateSafePackagePath("build-lock.json")).toThrow(/reserved/i);
      expect(() => validateSafePackagePath("rendered/install-config.json")).toThrow(/reserved/i);
      expect(() => validateSafePackagePath("../escape")).toThrow(/unsafe/i);
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });

  test("renderConfigs writes locked configFiles, injects inline secrets, fails closed on missing secret, and skips shadowed templates", async () => {
    const workspace = await mkdtemp(path.join(os.tmpdir(), "vela-render-cfg-"));
    const prevSecret = process.env.PACKAGING_SECRET_DB_PASS;
    try {
      await mkdir(path.join(workspace, "context", "rendered"), { recursive: true });
      process.env.PACKAGING_SECRET_DB_PASS = "s3cr3t-pg";
      const build: RunnerBuild = {
        id: "build-cfg-1",
        productId: "lsap",
        target: "linux",
        version: "2.0.0",
        profile: "prod",
        finalConfig: { ports: { web: 48000 } },
        buildLock: {
          config: { ports: { web: 48000 } },
          templates: {
            "lsap-version.txt": "OLD-DISK={{version}}",
            "only-disk.txt": "DISK={{version}}",
          },
          configFiles: [
            { path: "conf/db.conf", content: "password=secret:db_pass\nversion=2.0.0\n", sourceScope: "customer", sourceScopeName: "acme" },
            { path: "lsap-version.txt", content: "MANAGED=2.0.0", sourceScope: "default" },
          ],
        },
      };
      await renderConfigs(build, workspace);
      expect(await readFile(path.join(workspace, "context", "conf", "db.conf"), "utf8")).toBe("password=s3cr3t-pg\nversion=2.0.0\n");
      expect(await readFile(path.join(workspace, "context", "lsap-version.txt"), "utf8")).toBe("MANAGED=2.0.0");
      expect(await readFile(path.join(workspace, "context", "only-disk.txt"), "utf8")).toBe("DISK=2.0.0");
      const index = JSON.parse(await readFile(path.join(workspace, "context", "rendered", "config-files.json"), "utf8")) as Array<{ path: string; sourceScope: string }>;
      expect(index.map((i) => i.path)).toEqual(["conf/db.conf", "lsap-version.txt"]);

      delete process.env.PACKAGING_SECRET_DB_PASS;
      await expect(renderConfigs(build, workspace)).rejects.toThrow(/missing secret environment PACKAGING_SECRET_DB_PASS/);
    } finally {
      if (prevSecret === undefined) delete process.env.PACKAGING_SECRET_DB_PASS;
      else process.env.PACKAGING_SECRET_DB_PASS = prevSecret;
      await rm(workspace, { recursive: true, force: true });
    }
  });

  test("downloadComponents places exact files and extracts archives while removing temporary archive", async () => {
    const root = await mkdtemp(path.join(os.tmpdir(), "vela-place-comp-"));
    const dbTar = makeTarGz([{ name: "bin/pg_ctl", content: "pg18" }]);
    const dbSha = createHash("sha256").update(dbTar).digest("hex");
    const licBytes = Buffer.from("LICENSE-DATA");
    const licSha = createHash("sha256").update(licBytes).digest("hex");
    const server = Bun.serve({
      port: 0,
      fetch(req) {
        const pathname = new URL(req.url).pathname;
        if (pathname === "/pg18.tar.gz") return new Response(dbTar);
        if (pathname === "/app.lic") return new Response(licBytes);
        return new Response("not found", { status: 404 });
      },
    });
    const origFetch = globalThis.fetch;
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes("/api/builds/") && url.endsWith("/logs")) {
        return new Response(JSON.stringify({ ok: true }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      return origFetch(input, init);
    }) as typeof fetch;
    try {
      const workspace = path.join(root, "ws");
      await mkdir(path.join(workspace, "context", "components"), { recursive: true });
      await mkdir(path.join(workspace, "context", "rendered"), { recursive: true });

      const dbUrl = `http://127.0.0.1:${server.port}/pg18.tar.gz`;
      const licUrl = `http://127.0.0.1:${server.port}/app.lic`;
      const build: RunnerBuild = {
        id: "build-place-1",
        components: [
          { id: "db", type: "database", uri: dbUrl, sha256: dbSha, targetPath: "components/db/", extract: true },
          { id: "license", type: "license", uri: licUrl, sha256: licSha, targetPath: "conf/license.lic", extract: false },
        ],
        buildLock: {
          components: [
            { id: "db", type: "database", uri: dbUrl, sha256: dbSha, targetPath: "components/db/", extract: true },
            { id: "license", type: "license", uri: licUrl, sha256: licSha, targetPath: "conf/license.lic", extract: false },
          ],
        },
      };

      await downloadComponents(build, workspace);
      expect(await readFile(path.join(workspace, "context", "components", "db", "bin", "pg_ctl"), "utf8")).toBe("pg18");
      expect(await readFile(path.join(workspace, "context", "conf", "license.lic"), "utf8")).toBe("LICENSE-DATA");
      // Temporary downloaded archive & duplicate component file must be removed
      await expect(stat(path.join(workspace, "context", "components", "db-pg18.tar.gz"))).rejects.toThrow();
      await expect(stat(path.join(workspace, "context", "components", "license-app.lic"))).rejects.toThrow();

      const manifest = JSON.parse(await readFile(path.join(workspace, "context", "rendered", "components.json"), "utf8")) as Array<Record<string, unknown>>;
      expect(manifest[0]).toMatchObject({ id: "db", extracted: true, extractedDir: "components/db", entryCount: 1 });
      expect(manifest[1]).toMatchObject({ id: "license", file: "conf/license.lic", extracted: false });
    } finally {
      globalThis.fetch = origFetch;
      server.stop(true);
      await rm(root, { recursive: true, force: true });
    }
  });
});
