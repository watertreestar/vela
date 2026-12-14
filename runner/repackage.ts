import { createHash } from "node:crypto";
import { createReadStream, createWriteStream } from "node:fs";
import { chmod, mkdir, open, rm, writeFile } from "node:fs/promises";
import path from "node:path";
import { pipeline } from "node:stream/promises";
import { createGunzip } from "node:zlib";

export interface ReleaseDocsSnapshot {
  productReleaseId: string;
  version: string;
  targetChannel: string;
  releaseTitle: string;
  releaseNotesMarkdown: string;
  releaseNotesPlain?: string;
  changeItems?: Array<{ type: string; text: string }>;
  migrationGuide?: string;
  noMigrationRequired: boolean;
  breakingChanges?: string[];
  noBreakingChanges: boolean;
  rollbackGuide?: string;
  upgradeNotice?: string;
  generatedAt: string;
}

// This tagged byte stream is shared with domain.CanonicalValueSHA256. Numbers
// use their IEEE754 representation, never language-specific JSON formatting.
export function canonicalValueSHA256(value: unknown): string {
  const hash = createHash("sha256");
  function visit(current: unknown): void {
    if (current === null) { hash.update("z"); return; }
    if (typeof current === "boolean") { hash.update(current ? "t" : "f"); return; }
    if (typeof current === "string") {
      hash.update(`s${Buffer.byteLength(current, "utf8")}:`);
      hash.update(current);
      return;
    }
    if (typeof current === "number") {
      if (!Number.isFinite(current) || (Number.isInteger(current) && !Number.isSafeInteger(current))) {
        throw new Error("canonical number is outside the interoperable range");
      }
      const bytes = Buffer.alloc(8);
      bytes.writeDoubleBE(current === 0 ? 0 : current);
      hash.update(`n${bytes.toString("hex")}`);
      return;
    }
    if (Array.isArray(current)) {
      hash.update(`a${current.length}:`);
      for (const item of current) visit(item);
      return;
    }
    if (current && typeof current === "object") {
      const object = current as Record<string, unknown>;
      const keys = Object.keys(object).sort((a, b) => Buffer.compare(Buffer.from(a), Buffer.from(b)));
      hash.update(`o${keys.length}:`);
      for (const key of keys) { visit(key); visit(object[key]); }
      return;
    }
    throw new Error("canonical value is not JSON");
  }
  visit(value);
  return hash.digest("hex");
}

export interface CanonicalLock {
  productId?: string;
  target?: string;
  profile?: string;
  customer?: string;
  version?: string;
  config?: Record<string, unknown> | null;
  templates?: Record<string, string>;
  components?: Array<{ id: string; sourceIdentity?: object; [key: string]: unknown }>;
  workloads?: unknown[];
}

export function canonicalBuildLockHash(lock: CanonicalLock): string {
  const components = (lock.components || []).map((component) => {
    if (!component.sourceIdentity) return { ...component };
    const identity = { ...component.sourceIdentity } as Record<string, unknown>;
    delete identity.resolvedAt;
    return { ...component, sourceIdentity: identity };
  }).sort((a, b) => Buffer.compare(Buffer.from(a.id), Buffer.from(b.id)));
  const workloads = [...(lock.workloads || [])].sort((a, b) => {
    if (!a || typeof a !== "object" || !("id" in a) || typeof a.id !== "string" ||
        !b || typeof b !== "object" || !("id" in b) || typeof b.id !== "string") {
      throw new Error("locked workloads require string ids");
    }
    const left = a.id;
    const right = b.id;
    return Buffer.compare(Buffer.from(left), Buffer.from(right));
  });
  return canonicalValueSHA256({
    productId: lock.productId || "", target: lock.target || "", profile: lock.profile || "",
    customer: lock.customer || "", version: lock.version || "", config: lock.config ?? null,
    components: components.length ? components : null,
    workloads: workloads.length ? workloads : null,
    templates: Object.keys(lock.templates || {}).length ? lock.templates : null,
  });
}

export function releaseDocsSHA256(docs: ReleaseDocsSnapshot): string {
  const value = { ...docs } as Record<string, unknown>;
  delete value.generatedAt;
  return canonicalValueSHA256(value);
}

export function safeTemplatePath(name: string): string {
  if (!name || name.includes("\\") || /[\x00-\x1f\x7f:%?*<>|]/.test(name) || name.startsWith("/") ||
      name.split("/").some((part) => !part || part === "." || part === ".." || /[. ]$/.test(part)) ||
      name.split("/").some((part) => /^(con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)/i.test(part))) {
    throw new Error("template path must be a safe relative file path");
  }
  if (/^(release-docs|components|rendered)(\/|$)/i.test(name) ||
      /^(build-lock|build-info|final-config)\.json$/i.test(name)) {
    throw new Error("template path overlaps reserved build context");
  }
  return name;
}

export function renderTemplate(content: string, values: Record<string, unknown>): string {
  const rendered = content.replace(/\{\{\s*([^{}]+?)\s*\}\}/g, (_match, expression: string) => {
    const keys = expression.trim().split(".");
    if (keys.some((key) => !/^[A-Za-z0-9_-]+$/.test(key) ||
        /^(?:__proto__|prototype|constructor)$/i.test(key) || /secret|password|credential|token|private.?key/i.test(key))) {
      throw new Error("template variable is not permitted");
    }
    let value: unknown = values;
    for (const key of keys) {
      if (!value || typeof value !== "object" || !Object.hasOwn(value, key)) {
        throw new Error(`unknown template variable: ${expression}`);
      }
      value = (value as Record<string, unknown>)[key];
    }
    if (!["string", "number", "boolean"].includes(typeof value) ||
        /secret:\/?\/?/i.test(String(value))) throw new Error("template variable is not a public scalar");
    return String(value);
  });
  if (/\{\{|\}\}/.test(rendered)) throw new Error("unresolved template expression");
  return rendered;
}

export function releaseDocumentFiles(docs: ReleaseDocsSnapshot, sourceQaBuildId: string, buildLockHash: string, docsHash: string): Record<string, string> {
  if (releaseDocsSHA256(docs) !== docsHash) throw new Error("release docs sha256 mismatch");
  if (!sourceQaBuildId || !docs.productReleaseId || !docs.generatedAt || !docs.releaseTitle || !docs.releaseNotesMarkdown ||
      !/^[a-f0-9]{64}$/.test(buildLockHash) || !Number.isFinite(Date.parse(docs.generatedAt))) {
    throw new Error("release docs metadata is incomplete");
  }
  if ((!docs.noMigrationRequired && !docs.migrationGuide?.trim()) ||
      (!docs.noBreakingChanges && !docs.breakingChanges?.length)) throw new Error("release engineering documents are incomplete");
  const changes = (docs.changeItems || []).map((item) => `- [${item.type}] ${item.text}`).join("\n");
  const markdown = `# ${docs.releaseTitle}\n\n${docs.releaseNotesMarkdown}\n${changes ? `\n## Changes\n\n${changes}\n` : ""}${docs.upgradeNotice ? `\n## Upgrade notice\n\n${docs.upgradeNotice}\n` : ""}`;
  const plain = docs.releaseNotesPlain || markdown.replace(/!?(?:\[([^\]]+)\])\([^)]*\)/g, "$1").replace(/^[#>]+\s*/gm, "").replace(/[*_`]/g, "");
  return {
    "RELEASE_NOTES.md": markdown,
    "RELEASE_NOTES.txt": `\uFEFF${plain}\n`,
    "MIGRATION_GUIDE.md": `${docs.noMigrationRequired ? "No migration required.\n" : docs.migrationGuide || ""}${docs.rollbackGuide ? `\n## Rollback\n\n${docs.rollbackGuide}\n` : ""}`,
    "BREAKING_CHANGES.md": docs.noBreakingChanges ? "No breaking changes.\n" : `${(docs.breakingChanges || []).map((item) => `- ${item}`).join("\n")}\n`,
    "release-info.json": JSON.stringify({ productReleaseId: docs.productReleaseId, version: docs.version,
      targetChannel: docs.targetChannel, sourceQaBuildId, buildLockHash, releaseDocsSha256: docsHash,
      generatedAt: docs.generatedAt }, null, 2) + "\n",
  };
}

export async function writeReleaseDocuments(context: string, files: Record<string, string>): Promise<void> {
  const directory = path.join(context, "release-docs");
  await mkdir(directory, { recursive: true });
  for (const [name, contents] of Object.entries(files)) {
    const file = path.join(directory, name);
    await writeFile(file, contents, { mode: 0o444 });
    await chmod(file, 0o444);
  }
  await chmod(directory, 0o555);
}

export async function verifyLinuxReleaseArchive(file: string, expectedFiles: Record<string, string>, installerDigest: string): Promise<void> {
  const tarPath = `${file}.smoke.tar`;
  try {
    await pipeline(createReadStream(file), createGunzip(), createWriteStream(tarPath, { flags: "wx" }));
    const archive = await open(tarPath, "r");
    try {
      const size = (await archive.stat()).size;
      let offset = 0;
      const seen = new Set<string>();
      const required = new Map(Object.entries(expectedFiles).map(([name, value]) => [`release-docs/${name}`, value]));
      let composeFound = false;
      while (offset + 512 <= size) {
        const header = Buffer.alloc(512);
        if ((await archive.read(header, 0, 512, offset)).bytesRead !== 512) throw new Error("truncated release archive");
        if (header.every((byte) => byte === 0)) break;
        const recordedChecksum = Number.parseInt(header.subarray(148, 156).toString("ascii").replace(/\0.*$/, "").trim(), 8);
        let actualChecksum = 0;
        for (let index = 0; index < 512; index++) actualChecksum += index >= 148 && index < 156 ? 32 : header[index];
        if (recordedChecksum !== actualChecksum) throw new Error("invalid release archive header checksum");
        if ([49, 50].includes(header[156])) throw new Error("release archive must not contain links");
        const text = (start: number, length: number) => header.subarray(start, start + length).toString("utf8").replace(/\0.*$/, "");
        const prefix = text(345, 155);
        const rawName = (prefix ? `${prefix}/` : "") + text(0, 100);
        const name = rawName.replace(/^\.\//, "").replace(/\/$/, "");
        if (name && (name.startsWith("/") || name.includes("\\") || name.split("/").some((part) => part === ".."))) {
          throw new Error("unsafe release archive path");
        }
        const rawSize = text(124, 12).trim();
        if (!/^[0-7]+$/.test(rawSize || "0")) throw new Error("invalid release archive size");
        const entrySize = Number.parseInt(rawSize || "0", 8);
        const bodyOffset = offset + 512;
        if (!Number.isSafeInteger(entrySize) || bodyOffset + entrySize > size) throw new Error("truncated release archive entry");
        if (name === "velactl") {
          const mode = Number.parseInt(text(100, 8), 8);
          if (seen.has(name) || ![0, 48].includes(header[156]) || !(mode & 0o100) || !entrySize) {
            throw new Error("duplicate or non-executable velactl in release archive");
          }
          const hash = createHash("sha256");
          for await (const chunk of createReadStream(tarPath, { start: bodyOffset, end: bodyOffset + entrySize - 1 })) {
            hash.update(chunk);
          }
          if (hash.digest("hex") !== installerDigest) throw new Error("release velactl digest mismatch");
          seen.add(name);
        }
        if (required.has(name) || name === "docker-compose.yml") {
          if (seen.has(name) || ![0, 48].includes(header[156])) throw new Error("duplicate or nonregular release archive document");
          seen.add(name);
          if (entrySize === 0 || entrySize > 1024 * 1024) throw new Error("invalid release archive document size");
          const content = Buffer.alloc(entrySize);
          if ((await archive.read(content, 0, entrySize, bodyOffset)).bytesRead !== entrySize) throw new Error("truncated release document");
          if (name === "docker-compose.yml") composeFound = true;
          else if (content.toString("utf8") !== required.get(name)) throw new Error(`release archive document mismatch: ${name}`);
        }
        offset = bodyOffset + Math.ceil(entrySize / 512) * 512;
      }
      if (!composeFound || [...required.keys()].some((name) => !seen.has(name))) throw new Error("release archive is missing compose or release documents");
      if (!seen.has("velactl")) throw new Error("release archive is missing velactl");
    } finally { await archive.close(); }
  } finally { await rm(tarPath, { force: true }); }
}

export async function verifyWindowsExecutable(file: string): Promise<void> {
  const handle = await open(file, "r");
  try {
    const size = (await handle.stat()).size;
    if (size < 128) throw new Error("Windows output is not a nonempty PE executable");
    const header = Buffer.alloc(64);
    await handle.read(header, 0, 64, 0);
    const offset = header.readUInt32LE(60);
    if (header.toString("ascii", 0, 2) !== "MZ" || offset < 64 || offset + 4 > size) throw new Error("Windows output is not a PE executable");
    const signature = Buffer.alloc(4);
    await handle.read(signature, 0, 4, offset);
    if (!signature.equals(Buffer.from([80, 69, 0, 0]))) throw new Error("Windows output has an invalid PE signature");
  } finally { await handle.close(); }
}
