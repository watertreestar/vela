import { mkdir, readFile, writeFile } from "node:fs/promises";
import path from "node:path";
import { gunzipSync, inflateRawSync } from "node:zlib";

export interface SafeExtractOptions {
  maxBytes?: number;
  maxEntries?: number;
}

export interface SafeExtractResult {
  format: "tar.gz" | "zip";
  entryCount: number;
  totalBytes: number;
}

const DEFAULT_MAX_EXTRACT_BYTES = 2 * 1024 * 1024 * 1024; // 2 GiB
const DEFAULT_MAX_EXTRACT_ENTRIES = 20_000;

const RESERVED_EXACT = new Set([
  "build-lock.json",
  "build-info.json",
  "final-config.json",
  "lsapctl",
  "lsapctl.exe",
  "lsapctl-src",
  "release-docs",
  "rendered",
]);

export function validateSafePackagePath(rawPath: string, allowTrailingSlash = false): string {
  const value = String(rawPath || "").trim();
  if (!value || value.length > 240) {
    throw new Error(`invalid package path: ${rawPath}`);
  }
  if (!allowTrailingSlash && value.endsWith("/")) {
    throw new Error(`package path must not end with '/': ${rawPath}`);
  }
  const normalizedInput = allowTrailingSlash ? value.replace(/\/+$/, "") : value;
  if (!normalizedInput || normalizedInput.startsWith("/") || /[\\:%?*<>|\x00-\x1f]/.test(normalizedInput)) {
    throw new Error(`unsafe package path: ${rawPath}`);
  }
  const parts = normalizedInput.split("/");
  for (const part of parts) {
    if (!part || part === "." || part === ".." || part.endsWith(".") || part.endsWith(" ")) {
      throw new Error(`unsafe path segment in package path: ${rawPath}`);
    }
    const base = part.split(".")[0].toLowerCase();
    if (["con", "prn", "aux", "nul"].includes(base) || /^(com|lpt)[1-9]$/.test(base)) {
      throw new Error(`reserved Windows device name in package path: ${rawPath}`);
    }
  }
  const lower = normalizedInput.toLowerCase();
  if (
    RESERVED_EXACT.has(lower) ||
    lower.startsWith("lsapctl-src/") ||
    lower.startsWith("release-docs/") ||
    lower.startsWith("rendered/")
  ) {
    throw new Error(`reserved package path cannot be overwritten: ${rawPath}`);
  }
  return value;
}

function validateArchiveEntryPath(rawName: string): string {
  const cleaned = rawName.replace(/^\.\//, "");
  if (!cleaned || cleaned === ".") return "";
  if (cleaned.startsWith("/") || /[\\:\x00-\x1f]/.test(cleaned)) {
    throw new Error(`archive contains unsafe entry path: ${rawName}`);
  }
  const normalized = path.posix.normalize(cleaned).replace(/\/+$/, "");
  if (!normalized || normalized === "." || normalized === ".." || normalized.startsWith("../") || normalized.includes("/../")) {
    throw new Error(`archive entry escapes target directory: ${rawName}`);
  }
  return normalized;
}

function resolveContainedDestination(destRoot: string, entryRelPath: string): string {
  const resolvedRoot = path.resolve(destRoot);
  const resolvedTarget = path.resolve(resolvedRoot, ...entryRelPath.split("/"));
  if (resolvedTarget !== resolvedRoot && !resolvedTarget.startsWith(resolvedRoot + path.sep)) {
    throw new Error(`archive entry escapes destination root: ${entryRelPath}`);
  }
  return resolvedTarget;
}

function readTarString(buf: Buffer, start: number, length: number): string {
  const slice = buf.subarray(start, start + length);
  const zero = slice.indexOf(0);
  return (zero >= 0 ? slice.subarray(0, zero) : slice).toString("utf8").trim();
}

function readTarNumber(buf: Buffer, start: number, length: number): number {
  const slice = buf.subarray(start, start + length);
  if ((slice[0] & 0x80) !== 0) {
    let val = BigInt(slice[0] & 0x7f);
    for (const byte of slice.subarray(1)) val = (val << 8n) | BigInt(byte);
    if (val > BigInt(Number.MAX_SAFE_INTEGER)) {
      throw new Error("tar entry size exceeds safe integer range");
    }
    return Number(val);
  }
  const text = readTarString(buf, start, length).replace(/\s/g, "");
  if (!text) return 0;
  if (!/^[0-7]+$/.test(text)) {
    throw new Error(`invalid octal tar size: ${text}`);
  }
  return Number.parseInt(text, 8);
}

function parsePaxHeaders(data: Buffer): Record<string, string> {
  const out: Record<string, string> = {};
  let offset = 0;
  while (offset < data.length) {
    const space = data.indexOf(0x20, offset);
    if (space < 0) break;
    const len = Number.parseInt(data.subarray(offset, space).toString("ascii"), 10);
    if (!Number.isSafeInteger(len) || len <= 0 || offset + len > data.length) break;
    const record = data.subarray(space + 1, offset + len).toString("utf8").replace(/\n$/, "");
    const eq = record.indexOf("=");
    if (eq > 0) {
      out[record.slice(0, eq)] = record.slice(eq + 1);
    }
    offset += len;
  }
  return out;
}

async function extractTarGz(
  compressed: Buffer,
  destDir: string,
  maxBytes: number,
  maxEntries: number,
): Promise<SafeExtractResult> {
  const tarBuffer = gunzipSync(compressed, { maxOutputLength: maxBytes + 64 * 1024 * 1024 });
  await mkdir(destDir, { recursive: true });

  let offset = 0;
  let entryCount = 0;
  let totalBytes = 0;
  let nextPaxPath = "";
  let nextGnuLongPath = "";

  while (offset + 512 <= tarBuffer.length) {
    const header = tarBuffer.subarray(offset, offset + 512);
    if (header.every((b) => b === 0)) break;

    const baseName = readTarString(header, 0, 100);
    const prefix = readTarString(header, 345, 155);
    const typeFlag = String.fromCharCode(header[156] || 0x30);
    const size = readTarNumber(header, 124, 12);
    const bodyStart = offset + 512;
    const bodyEnd = bodyStart + size;
    if (bodyEnd > tarBuffer.length) {
      throw new Error("truncated tar archive entry");
    }

    const body = tarBuffer.subarray(bodyStart, bodyEnd);
    offset = bodyStart + Math.ceil(size / 512) * 512;

    if (typeFlag === "x") {
      const pax = parsePaxHeaders(body);
      if (pax.path) nextPaxPath = pax.path;
      continue;
    }
    if (typeFlag === "g") {
      continue;
    }
    if (typeFlag === "L") {
      nextGnuLongPath = body.toString("utf8").replace(/\0+$/, "");
      continue;
    }

    const rawName = nextPaxPath || nextGnuLongPath || (prefix ? `${prefix}/${baseName}` : baseName);
    nextPaxPath = "";
    nextGnuLongPath = "";

    if (typeFlag === "1" || typeFlag === "2") {
      throw new Error(`archive link entry is not permitted: ${rawName}`);
    }

    const relPath = validateArchiveEntryPath(rawName);
    if (!relPath) continue;

    entryCount += 1;
    if (entryCount > maxEntries) {
      throw new Error(`archive entry count exceeds limit (${maxEntries})`);
    }

    const targetPath = resolveContainedDestination(destDir, relPath);
    if (typeFlag === "5" || rawName.endsWith("/")) {
      await mkdir(targetPath, { recursive: true });
      continue;
    }
    if (typeFlag === "0" || typeFlag === "\0") {
      totalBytes += size;
      if (totalBytes > maxBytes) {
        throw new Error(`extracted archive size exceeds limit (${maxBytes} bytes)`);
      }
      await mkdir(path.dirname(targetPath), { recursive: true });
      await writeFile(targetPath, body);
      continue;
    }
    throw new Error(`unsupported tar entry type ${JSON.stringify(typeFlag)} for ${rawName}`);
  }

  return { format: "tar.gz", entryCount, totalBytes };
}

function findZipEndOfCentralDirectory(buf: Buffer): number {
  const minPos = Math.max(0, buf.length - 65557);
  for (let i = buf.length - 22; i >= minPos; i -= 1) {
    if (buf.readUInt32LE(i) === 0x06054b50) {
      return i;
    }
  }
  return -1;
}

async function extractZip(
  zipBuffer: Buffer,
  destDir: string,
  maxBytes: number,
  maxEntries: number,
): Promise<SafeExtractResult> {
  const eocdOffset = findZipEndOfCentralDirectory(zipBuffer);
  if (eocdOffset < 0) {
    throw new Error("invalid zip archive: missing end of central directory");
  }
  const cdEntryCount = zipBuffer.readUInt16LE(eocdOffset + 10);
  const cdSize = zipBuffer.readUInt32LE(eocdOffset + 12);
  const cdOffset = zipBuffer.readUInt32LE(eocdOffset + 16);
  if (cdEntryCount > maxEntries) {
    throw new Error(`archive entry count exceeds limit (${maxEntries})`);
  }
  if (cdOffset + cdSize > zipBuffer.length) {
    throw new Error("invalid zip archive: central directory out of bounds");
  }

  await mkdir(destDir, { recursive: true });

  let pos = cdOffset;
  let entryCount = 0;
  let totalBytes = 0;

  for (let i = 0; i < cdEntryCount; i += 1) {
    if (pos + 46 > zipBuffer.length || zipBuffer.readUInt32LE(pos) !== 0x02014b50) {
      throw new Error("invalid zip central directory header");
    }
    const method = zipBuffer.readUInt16LE(pos + 10);
    const compressedSize = zipBuffer.readUInt32LE(pos + 20);
    const uncompressedSize = zipBuffer.readUInt32LE(pos + 24);
    const nameLen = zipBuffer.readUInt16LE(pos + 28);
    const extraLen = zipBuffer.readUInt16LE(pos + 30);
    const commentLen = zipBuffer.readUInt16LE(pos + 32);
    const externalAttr = zipBuffer.readUInt32LE(pos + 38);
    const localHeaderOffset = zipBuffer.readUInt32LE(pos + 42);

    const rawName = zipBuffer.subarray(pos + 46, pos + 46 + nameLen).toString("utf8");
    pos += 46 + nameLen + extraLen + commentLen;

    const unixMode = (externalAttr >>> 16) & 0o170000;
    if (unixMode === 0o120000) {
      throw new Error(`archive symlink entry is not permitted: ${rawName}`);
    }

    const relPath = validateArchiveEntryPath(rawName);
    if (!relPath) continue;

    entryCount += 1;
    if (entryCount > maxEntries) {
      throw new Error(`archive entry count exceeds limit (${maxEntries})`);
    }

    const targetPath = resolveContainedDestination(destDir, relPath);
    if (rawName.endsWith("/")) {
      await mkdir(targetPath, { recursive: true });
      continue;
    }

    if (localHeaderOffset + 30 > zipBuffer.length || zipBuffer.readUInt32LE(localHeaderOffset) !== 0x04034b50) {
      throw new Error(`invalid zip local file header for ${rawName}`);
    }
    const localNameLen = zipBuffer.readUInt16LE(localHeaderOffset + 26);
    const localExtraLen = zipBuffer.readUInt16LE(localHeaderOffset + 28);
    const dataStart = localHeaderOffset + 30 + localNameLen + localExtraLen;
    const dataEnd = dataStart + compressedSize;
    if (dataEnd > zipBuffer.length) {
      throw new Error(`truncated zip entry data for ${rawName}`);
    }

    const remaining = maxBytes - totalBytes;
    if (uncompressedSize > remaining) {
      throw new Error(`extracted archive size exceeds limit (${maxBytes} bytes)`);
    }

    const compressedData = zipBuffer.subarray(dataStart, dataEnd);
    let content: Buffer;
    if (method === 0) {
      content = compressedData;
    } else if (method === 8) {
      content = inflateRawSync(compressedData, { maxOutputLength: remaining + 1 });
    } else {
      throw new Error(`unsupported zip compression method ${method} for ${rawName}`);
    }

    totalBytes += content.length;
    if (totalBytes > maxBytes) {
      throw new Error(`extracted archive size exceeds limit (${maxBytes} bytes)`);
    }
    await mkdir(path.dirname(targetPath), { recursive: true });
    await writeFile(targetPath, content);
  }

  return { format: "zip", entryCount, totalBytes };
}

export async function extractArchiveSafely(
  archivePath: string,
  destDir: string,
  options: SafeExtractOptions = {},
): Promise<SafeExtractResult> {
  const envMax = Number(process.env.VELA_MAX_EXTRACT_BYTES || "");
  const maxBytes = options.maxBytes ?? (Number.isFinite(envMax) && envMax > 0 ? envMax : DEFAULT_MAX_EXTRACT_BYTES);
  const maxEntries = options.maxEntries ?? DEFAULT_MAX_EXTRACT_ENTRIES;

  const raw = await readFile(archivePath);
  if (raw.length >= 2 && raw[0] === 0x1f && raw[1] === 0x8b) {
    return extractTarGz(raw, destDir, maxBytes, maxEntries);
  }
  if (raw.length >= 4 && raw[0] === 0x50 && raw[1] === 0x4b && (raw[2] === 0x03 || raw[2] === 0x05)) {
    return extractZip(raw, destDir, maxBytes, maxEntries);
  }
  throw new Error(`unsupported archive format for extract: ${path.basename(archivePath)}`);
}
