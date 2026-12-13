import { access, mkdir, readFile, stat, writeFile } from "node:fs/promises";
import { constants as fsConstants, readdirSync } from "node:fs";
import path from "node:path";
import { validateSafePackagePath } from "./archive-extract.ts";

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

export interface LockedWindowsInstaller {
  engine?: string;
  metadata?: WindowsInstallerMetadata;
  iconUri?: string;
  iconSha256?: string;
}

export interface WindowsPackagingComponent {
  id: string;
  type?: string;
  file?: string | null;
  targetPath?: string;
  extract?: boolean;
  extracted?: boolean;
  extractedDir?: string;
}

export interface WindowsPackagingConfigFile {
  path: string;
}

export interface WindowsPackagingBuildInput {
  id: string;
  kind?: "candidate" | "release_repackage";
  productId?: string;
  target?: string;
  version?: string;
  finalConfig?: Record<string, unknown>;
  buildLock?: {
    config?: Record<string, unknown>;
    configFiles?: WindowsPackagingConfigFile[];
    windowsInstaller?: LockedWindowsInstaller;
  };
}

export interface ManagedInstallEntry {
  relPath: string;
  sourceAbs: string;
  destSubdir: string;
  isDir: boolean;
  extracted?: boolean;
}

export interface PreparedWindowsMetadata {
  engine: "inno" | "nsis";
  appName: string;
  appId: string;
  version: string;
  viVersion: string;
  installDir: string;
  publisher: string;
  publisherUrl: string;
  supportUrl: string;
  description: string;
  copyright: string;
  iconAbsPath?: string;
  licenseAbsPath?: string;
  language: string;
}

export type CommandRunner = (
  command: string,
  args: string[],
  cwd: string,
) => { ok: boolean; output: string };

const MAX_ICON_BYTES = 4 * 1024 * 1024;
const SKIPPED_INSTALL_ROOT_FILES = new Set([
  "setup.iss",
  "setup.nsi",
  "setup.controlled.iss",
  "setup.controlled.nsi",
]);

function normalizeRelPosix(value: string): string {
  return value.replaceAll("\\", "/").replace(/^\/+/, "").replace(/\/+$/, "");
}

function sanitizeLineValue(value: string | undefined, field: string): string {
  const trimmed = (value || "").trim();
  if (/[\r\n\0]/.test(trimmed)) {
    throw new Error(`windows installer metadata ${field} contains illegal control characters`);
  }
  return trimmed;
}

export function normalizeVersionInfo(version: string | undefined): string {
  const raw = (version || "").trim();
  const match = raw.match(/\d+(?:\.\d+){0,3}/);
  const parts = (match ? match[0] : "0.0.0.0").split(".").map((segment) => {
    const num = Number.parseInt(segment, 10);
    if (!Number.isFinite(num) || num < 0) return 0;
    return Math.min(num, 65535);
  });
  while (parts.length < 4) parts.push(0);
  return parts.slice(0, 4).join(".");
}

export function resolveWindowsInstallerEngine(build: WindowsPackagingBuildInput): "inno" | "nsis" {
  const raw =
    build.buildLock?.windowsInstaller?.engine ||
    (typeof build.finalConfig?.installer === "string" ? build.finalConfig.installer : "") ||
    (typeof build.buildLock?.config?.installer === "string" ? build.buildLock.config.installer : "") ||
    "inno";
  const normalized = raw.trim().toLowerCase();
  if (normalized === "" || normalized === "inno") return "inno";
  if (normalized === "nsis") return "nsis";
  throw new Error(`unsupported windows installer engine: ${raw}`);
}

export async function validateIconFile(iconAbsPath: string): Promise<void> {
  const info = await stat(iconAbsPath);
  if (!info.isFile()) {
    throw new Error(`windows installer icon is not a file: ${iconAbsPath}`);
  }
  if (info.size < 6 || info.size > MAX_ICON_BYTES) {
    throw new Error(`windows installer icon size out of range (6B..4MiB): ${info.size}`);
  }
  const bytes = await readFile(iconAbsPath);
  if (bytes[0] !== 0x00 || bytes[1] !== 0x00 || bytes[2] !== 0x01 || bytes[3] !== 0x00) {
    throw new Error("windows installer icon must be a valid Windows .ico file (header 00 00 01 00)");
  }
}

async function existsFile(filePath: string): Promise<boolean> {
  try {
    await access(filePath, fsConstants.F_OK);
    return true;
  } catch {
    return false;
  }
}

export async function resolveWindowsMetadata(
  build: WindowsPackagingBuildInput,
  workspace: string,
  downloadLockedIcon?: (uploadId: string, targetPath: string, expectedSha256?: string) => Promise<void>,
): Promise<PreparedWindowsMetadata> {
  const engine = resolveWindowsInstallerEngine(build);
  const locked = build.buildLock?.windowsInstaller;
  const meta = locked?.metadata || {};
  const contextDir = path.join(workspace, "context");
  const fallbackName = build.productId || "VelaApp";
  const appName = sanitizeLineValue(meta.appName || fallbackName, "appName") || fallbackName;
  const appId = sanitizeLineValue(meta.appId || build.productId || appName, "appId") || fallbackName;
  const version = sanitizeLineValue(build.version || "0.0.0", "version") || "0.0.0";
  const cfgInstallDir =
    (typeof build.finalConfig?.installDir === "string" ? build.finalConfig.installDir : "") ||
    (typeof build.buildLock?.config?.installDir === "string" ? build.buildLock.config.installDir : "");
  const installDir =
    sanitizeLineValue(cfgInstallDir, "installDir") || `C:\\Program Files\\${appName}`;

  let iconAbsPath: string | undefined;
  const iconUploadId = sanitizeLineValue(meta.iconUploadId, "iconUploadId");
  const iconPath = sanitizeLineValue(meta.iconPath, "iconPath");
  if (iconUploadId) {
    if (!downloadLockedIcon) {
      throw new Error(`windows installer iconUploadId ${iconUploadId} requires downloadLockedIcon callback`);
    }
    const iconDest = path.join(contextDir, "rendered", "installer-icon.ico");
    await mkdir(path.dirname(iconDest), { recursive: true });
    await downloadLockedIcon(iconUploadId, iconDest, locked?.iconSha256);
    await validateIconFile(iconDest);
    iconAbsPath = iconDest;
  } else if (iconPath) {
    const safeIconRel = validateSafePackagePath(iconPath, false);
    if (!safeIconRel.toLowerCase().endsWith(".ico")) {
      throw new Error(`windows installer iconPath must end with .ico: ${iconPath}`);
    }
    const candidate = path.join(contextDir, ...safeIconRel.split("/"));
    if (!(await existsFile(candidate))) {
      throw new Error(`windows installer iconPath not found in package context: ${safeIconRel}`);
    }
    await validateIconFile(candidate);
    iconAbsPath = candidate;
  }

  let licenseAbsPath: string | undefined;
  const licenseFile = sanitizeLineValue(meta.licenseFile, "licenseFile");
  if (licenseFile) {
    const safeLicenseRel = validateSafePackagePath(licenseFile, false);
    const candidate = path.join(contextDir, ...safeLicenseRel.split("/"));
    if (!(await existsFile(candidate))) {
      throw new Error(`windows installer licenseFile not found in package context: ${safeLicenseRel}`);
    }
    licenseAbsPath = candidate;
  }

  return {
    engine,
    appName,
    appId,
    version,
    viVersion: normalizeVersionInfo(version),
    installDir,
    publisher: sanitizeLineValue(meta.publisher, "publisher"),
    publisherUrl: sanitizeLineValue(meta.publisherUrl, "publisherUrl"),
    supportUrl: sanitizeLineValue(meta.supportUrl, "supportUrl"),
    description: sanitizeLineValue(meta.description, "description"),
    copyright: sanitizeLineValue(meta.copyright, "copyright"),
    iconAbsPath,
    licenseAbsPath,
    language: sanitizeLineValue(meta.language, "language"),
  };
}

export async function collectManagedInstallEntries(
  workspace: string,
  build: WindowsPackagingBuildInput,
): Promise<ManagedInstallEntry[]> {
  const contextDir = path.join(workspace, "context");
  const entries: ManagedInstallEntry[] = [];
  const seen = new Set<string>();

  const addEntry = async (relRaw: string, isDir: boolean, destSubdirOverride?: string, extracted = false) => {
    const rel = normalizeRelPosix(relRaw);
    if (!rel) return;
    if (SKIPPED_INSTALL_ROOT_FILES.has(rel.toLowerCase())) return;
    const key = `${isDir ? "dir" : "file"}:${rel.toLowerCase()}`;
    if (seen.has(key)) return;
    const abs = path.join(contextDir, ...rel.split("/"));
    if (!(await existsFile(abs))) return;
    const st = await stat(abs);
    if (isDir && !st.isDirectory()) return;
    if (!isDir && !st.isFile()) return;
    seen.add(key);
    const destSubdir =
      destSubdirOverride !== undefined
        ? normalizeRelPosix(destSubdirOverride)
        : isDir
          ? rel
          : normalizeRelPosix(path.posix.dirname(rel) === "." ? "" : path.posix.dirname(rel));
    entries.push({
      relPath: rel,
      sourceAbs: abs,
      destSubdir,
      isDir,
      ...(extracted ? { extracted: true } : {}),
    });
  };

  // Core directories
  await addEntry("components", true, "components");
  await addEntry("rendered", true, "rendered");

  // Root metadata files
  for (const rootFile of ["build-lock.json", "build-info.json", "final-config.json"]) {
    await addEntry(rootFile, false, "");
  }

  // Components placed outside components/ (custom targetPath or extractedDir)
  const componentsManifestPath = path.join(contextDir, "rendered", "components.json");
  if (await existsFile(componentsManifestPath)) {
    try {
      const comps = JSON.parse(await readFile(componentsManifestPath, "utf8")) as WindowsPackagingComponent[];
      for (const comp of comps) {
        if (comp.extracted && comp.extractedDir) {
          const relDir = normalizeRelPosix(comp.extractedDir);
          if (relDir && relDir !== "components" && !relDir.startsWith("components/")) {
            await addEntry(relDir, true, relDir, true);
          }
        } else if (comp.file) {
          const relFile = normalizeRelPosix(comp.file);
          if (relFile && !relFile.startsWith("components/") && !relFile.startsWith("rendered/")) {
            await addEntry(relFile, false);
          }
        }
      }
    } catch {
      // Ignore malformed components.json fallback
    }
  }

  // Online / layered configFiles (excluding setup.iss / setup.nsi build scripts)
  for (const cf of build.buildLock?.configFiles || []) {
    const rel = normalizeRelPosix(cf.path || "");
    if (!rel || SKIPPED_INSTALL_ROOT_FILES.has(rel.toLowerCase())) continue;
    if (rel.startsWith("components/") || rel.startsWith("rendered/")) continue;
    await addEntry(rel, false);
  }

  // Release repackage documentation
  if (build.kind === "release_repackage") {
    await addEntry("release-docs", true, "docs");
  }

  return entries;
}

function innoEscapePath(value: string): string {
  return value.replaceAll("/", "\\").replaceAll('"', '""');
}

function innoEscapeValue(value: string): string {
  return value.replaceAll("\r", "").replaceAll("\n", "");
}

export function innoEscapeAppId(value: string): string {
  return innoEscapeValue(value).replace(/\{\{|\{/g, "{{");
}

function isSimplifiedChineseLanguage(language: string | undefined): boolean {
  const normalized = (language || "").trim().toLowerCase();
  return ["zh-cn", "zh_cn", "zh", "chinese", "chinesesimplified", "simpchinese"].includes(normalized);
}

export function innoLanguageLine(language: string | undefined): string {
  if (isSimplifiedChineseLanguage(language)) {
    return 'Name: "chinesesimplified"; MessagesFile: "compiler:Languages\\ChineseSimplified.isl"';
  }
  return 'Name: "english"; MessagesFile: "compiler:Default.isl"';
}

export function nsisLanguageName(language: string | undefined): "SimpChinese" | "English" {
  return isSimplifiedChineseLanguage(language) ? "SimpChinese" : "English";
}

function innoEntryLine(entry: ManagedInstallEntry): string {
  const dest = entry.destSubdir ? `{app}\\${entry.destSubdir.replaceAll("/", "\\")}` : "{app}";
  if (entry.isDir) {
    const src = innoEscapePath(path.join(entry.sourceAbs, "*"));
    const extraExcludes = entry.relPath === "rendered" ? '; Excludes: "installer-icon.ico,vela-files.nsh"' : "";
    return `Source: "${src}"; DestDir: "${dest}"; Flags: ignoreversion recursesubdirs createallsubdirs${extraExcludes}`;
  }
  return `Source: "${innoEscapePath(entry.sourceAbs)}"; DestDir: "${dest}"; Flags: ignoreversion`;
}

export function generateDefaultInnoScript(
  meta: PreparedWindowsMetadata,
  outputDir: string,
  outputBaseName: string,
  entries: ManagedInstallEntry[],
  infoBeforeFile?: string,
): string {
  const setupLines: string[] = [
    "[Setup]",
    `AppId=${innoEscapeAppId(meta.appId)}`,
    `AppName=${innoEscapeValue(meta.appName)}`,
    `AppVersion=${innoEscapeValue(meta.version)}`,
    `DefaultDirName=${innoEscapeValue(meta.installDir)}`,
    `OutputDir=${innoEscapePath(outputDir)}`,
    `OutputBaseFilename=${innoEscapeValue(outputBaseName)}`,
    "PrivilegesRequired=admin",
    "PrivilegesRequiredOverridesAllowed=dialog commandline",
    "ArchitecturesAllowed=x64compatible",
    "ArchitecturesInstallIn64BitMode=x64compatible",
    "Compression=lzma2",
    "SolidCompression=yes",
    "DisableProgramGroupPage=yes",
    `UninstallDisplayName=${innoEscapeValue(`${meta.appName} ${meta.version}`)}`,
    `VersionInfoVersion=${meta.viVersion}`,
    `VersionInfoProductName=${innoEscapeValue(meta.appName)}`,
    `VersionInfoProductVersion=${meta.viVersion}`,
  ];
  if (meta.publisher) {
    setupLines.push(`AppPublisher=${innoEscapeValue(meta.publisher)}`);
    setupLines.push(`VersionInfoCompany=${innoEscapeValue(meta.publisher)}`);
  }
  if (meta.publisherUrl) setupLines.push(`AppPublisherURL=${innoEscapeValue(meta.publisherUrl)}`);
  if (meta.supportUrl) setupLines.push(`AppSupportURL=${innoEscapeValue(meta.supportUrl)}`);
  if (meta.description) setupLines.push(`VersionInfoDescription=${innoEscapeValue(meta.description)}`);
  if (meta.copyright) setupLines.push(`VersionInfoCopyright=${innoEscapeValue(meta.copyright)}`);
  if (meta.iconAbsPath) {
    setupLines.push(`SetupIconFile=${innoEscapePath(meta.iconAbsPath)}`);
  }
  if (meta.licenseAbsPath) {
    setupLines.push(`LicenseFile=${innoEscapePath(meta.licenseAbsPath)}`);
  }
  if (infoBeforeFile) {
    setupLines.push(`InfoBeforeFile=${innoEscapePath(infoBeforeFile)}`);
  }

  const languageLines = ["", "[Languages]", innoLanguageLine(meta.language)];
  const fileLines = ["", "[Files]", ...entries.map(innoEntryLine)];
  return [...setupLines, ...languageLines, ...fileLines, ""].join("\n");
}

export function augmentCustomInnoScript(
  rawSource: string,
  meta: PreparedWindowsMetadata,
  outputDir: string,
  outputBaseName: string,
  entries: ManagedInstallEntry[],
  infoBeforeFile?: string,
): string {
  if (!/^\s*\[Setup\]\s*$/im.test(rawSource)) {
    throw new Error("Inno template requires [Setup]");
  }
  let source = rawSource.replace(/^\s*(InfoBeforeFile|OutputDir|OutputBaseFilename)\s*=.*$/gim, "");
  const injectedSetup: string[] = [
    "[Setup]",
    `OutputDir=${innoEscapePath(outputDir)}`,
    `OutputBaseFilename=${innoEscapeValue(outputBaseName)}`,
  ];
  if (infoBeforeFile) {
    injectedSetup.push(`InfoBeforeFile=${innoEscapePath(infoBeforeFile)}`);
  }
  if (meta.iconAbsPath && !/^\s*SetupIconFile\s*=/im.test(source)) {
    injectedSetup.push(`SetupIconFile=${innoEscapePath(meta.iconAbsPath)}`);
  }
  if (meta.publisher && !/^\s*AppPublisher\s*=/im.test(source)) {
    injectedSetup.push(`AppPublisher=${innoEscapeValue(meta.publisher)}`);
  }
  if (meta.publisherUrl && !/^\s*AppPublisherURL\s*=/im.test(source)) {
    injectedSetup.push(`AppPublisherURL=${innoEscapeValue(meta.publisherUrl)}`);
  }
  if (meta.supportUrl && !/^\s*AppSupportURL\s*=/im.test(source)) {
    injectedSetup.push(`AppSupportURL=${innoEscapeValue(meta.supportUrl)}`);
  }
  if (meta.copyright && !/^\s*VersionInfoCopyright\s*=/im.test(source)) {
    injectedSetup.push(`VersionInfoCopyright=${innoEscapeValue(meta.copyright)}`);
  }
  if (meta.description && !/^\s*VersionInfoDescription\s*=/im.test(source)) {
    injectedSetup.push(`VersionInfoDescription=${innoEscapeValue(meta.description)}`);
  }
  source = source.replace(/^\s*\[Setup\]\s*$/im, injectedSetup.join("\n"));

  const lowerSource = source.toLowerCase();
  const extraFileLines: string[] = [];
  for (const entry of entries) {
    const winRel = entry.relPath.replaceAll("/", "\\").toLowerCase();
    // Skip entries already explicitly referenced by the custom script
    if (entry.relPath === "components" && lowerSource.includes("components\\*")) continue;
    if (entry.relPath === "rendered" && lowerSource.includes("rendered\\*")) continue;
    if (entry.relPath === "release-docs" && lowerSource.includes("release-docs\\*")) continue;
    if (lowerSource.includes(`"${winRel}"`) || lowerSource.includes(`"${winRel}\\*"`)) continue;
    extraFileLines.push(innoEntryLine(entry));
  }
  if (meta.language && !/^\s*\[Languages\]\s*$/im.test(source)) {
    source += `\n[Languages]\n${innoLanguageLine(meta.language)}\n`;
  }
  if (extraFileLines.length > 0) {
    source += `\n[Files]\n${extraFileLines.join("\n")}\n`;
  }
  return source;
}

function nsisEscapeString(value: string): string {
  return value
    .replaceAll("\r", "")
    .replaceAll("\n", "")
    .replaceAll("$", "$$")
    .replaceAll('"', '$\\"');
}

function nsisEscapePath(value: string): string {
  return value.replaceAll("/", "\\").replaceAll('"', '$\\"');
}

export function renderNsisManagedFilesInclude(entries: ManagedInstallEntry[]): string {
  const lines: string[] = ["; Auto-generated by Vela Runner (managed install payload)"];
  for (const entry of entries) {
    const outPath = entry.destSubdir ? `$INSTDIR\\${entry.destSubdir.replaceAll("/", "\\")}` : "$INSTDIR";
    lines.push(`SetOutPath "${outPath}"`);
    if (entry.isDir) {
      if (entry.relPath === "rendered") {
        lines.push(`File /nonfatal /r /x "installer-icon.ico" /x "vela-files.nsh" "${nsisEscapePath(path.join(entry.sourceAbs, "*.*"))}"`);
      } else {
        lines.push(`File /nonfatal /r "${nsisEscapePath(path.join(entry.sourceAbs, "*.*"))}"`);
      }
    } else {
      lines.push(`File "${nsisEscapePath(entry.sourceAbs)}"`);
    }
  }
  return lines.join("\n") + "\n";
}

function nsisEscapeRelPath(relPosix: string): string {
  return relPosix
    .replaceAll("/", "\\")
    .replaceAll("$", "$$")
    .replaceAll('"', '$\\"');
}

function addParentDirs(relDirPosix: string, target: Set<string>): void {
  const parts = normalizeRelPosix(relDirPosix).split("/").filter(Boolean);
  for (let i = 1; i <= parts.length; i += 1) {
    const candidate = parts.slice(0, i).join("/");
    if (candidate && candidate !== "." && candidate !== "..") {
      target.add(candidate);
    }
  }
}

function walkManagedDirectory(
  sourceDir: string,
  destBasePosix: string,
  skipRootFiles: Set<string>,
  deleteFiles: Set<string>,
  dirsToRmdir: Set<string>,
  relPrefix = "",
): void {
  let dirEntries;
  try {
    dirEntries = readdirSync(sourceDir, { withFileTypes: true });
  } catch {
    return;
  }
  for (const item of dirEntries) {
    if (item.isSymbolicLink()) continue;
    if (!relPrefix && skipRootFiles.has(item.name.toLowerCase())) continue;
    const childRel = relPrefix ? `${relPrefix}/${item.name}` : item.name;
    const fullDest = destBasePosix ? `${destBasePosix}/${childRel}` : childRel;
    if (item.isDirectory()) {
      addParentDirs(fullDest, dirsToRmdir);
      walkManagedDirectory(
        path.join(sourceDir, item.name),
        destBasePosix,
        skipRootFiles,
        deleteFiles,
        dirsToRmdir,
        childRel,
      );
    } else if (item.isFile()) {
      deleteFiles.add(fullDest);
      const parentDir = path.posix.dirname(fullDest);
      if (parentDir && parentDir !== ".") {
        addParentDirs(parentDir, dirsToRmdir);
      }
    }
  }
}

export function renderNsisUninstallLines(
  entries: ManagedInstallEntry[],
  infoBeforeFile?: string,
): string[] {
  const deleteFiles = new Set<string>(["uninstall.exe"]);
  const extractedSubdirs = new Set<string>();
  const dirsToRmdir = new Set<string>();
  const hasReleaseDocsDir = entries.some((entry) => entry.isDir && entry.relPath === "release-docs");

  for (const entry of entries) {
    const destSubdir = normalizeRelPosix(entry.destSubdir);
    if (!entry.isDir) {
      const fileName = path.posix.basename(normalizeRelPosix(entry.relPath));
      if (!fileName) continue;
      const targetRel = destSubdir ? `${destSubdir}/${fileName}` : fileName;
      deleteFiles.add(targetRel);
      if (destSubdir) addParentDirs(destSubdir, dirsToRmdir);
      continue;
    }

    if (entry.extracted) {
      if (
        destSubdir &&
        destSubdir !== "." &&
        destSubdir !== ".." &&
        !destSubdir.split("/").includes("..")
      ) {
        extractedSubdirs.add(destSubdir);
        const parent = path.posix.dirname(destSubdir);
        if (parent && parent !== ".") {
          addParentDirs(parent, dirsToRmdir);
        }
      }
      continue;
    }

    if (destSubdir) {
      addParentDirs(destSubdir, dirsToRmdir);
    }
    const skipFiles =
      entry.relPath === "rendered"
        ? new Set(["installer-icon.ico", "vela-files.nsh"])
        : new Set<string>();
    walkManagedDirectory(entry.sourceAbs, destSubdir, skipFiles, deleteFiles, dirsToRmdir);
  }

  if (infoBeforeFile && !hasReleaseDocsDir) {
    const notesName = path.basename(infoBeforeFile);
    if (notesName) {
      deleteFiles.add(`docs/${notesName}`);
      addParentDirs("docs", dirsToRmdir);
    }
  }

  const lines: string[] = [];
  for (const fileRel of [...deleteFiles].sort()) {
    lines.push(`  Delete "$INSTDIR\\${nsisEscapeRelPath(fileRel)}"`);
  }
  for (const extractedRel of [...extractedSubdirs].sort()) {
    lines.push(`  RMDir /r "$INSTDIR\\${nsisEscapeRelPath(extractedRel)}"`);
  }
  const sortedDirs = [...dirsToRmdir]
    .filter((dir) => !extractedSubdirs.has(dir))
    .sort((a, b) => {
      const depthDiff = b.split("/").length - a.split("/").length;
      return depthDiff !== 0 ? depthDiff : a.localeCompare(b);
    });
  for (const dirRel of sortedDirs) {
    lines.push(`  RMDir "$INSTDIR\\${nsisEscapeRelPath(dirRel)}"`);
  }
  lines.push('  RMDir "$INSTDIR"');
  return lines;
}

export function generateDefaultNsisScript(
  meta: PreparedWindowsMetadata,
  outputExePath: string,
  managedIncludePath: string,
  entries: ManagedInstallEntry[] = [],
  infoBeforeFile?: string,
): string {
  const uninstallRegKey = `Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\${meta.appId.replaceAll("\\", "_")}`;
  const nsisLang = nsisLanguageName(meta.language);
  const hasReleaseDocsDir = entries.some((entry) => entry.isDir && entry.relPath === "release-docs");
  const lines: string[] = [
    "Unicode True",
    '!include "MUI2.nsh"',
    `!define VELA_LANGUAGE "${nsisLang}"`,
  ];
  if (infoBeforeFile) {
    lines.push(`!define VELA_RELEASE_NOTES_FILE "${nsisEscapePath(infoBeforeFile)}"`);
  }
  lines.push(
    `Name "${nsisEscapeString(`${meta.appName} ${meta.version}`)}"`,
    `OutFile "${nsisEscapePath(outputExePath)}"`,
    `InstallDir "${nsisEscapePath(meta.installDir)}"`,
    "RequestExecutionLevel admin",
    "SetCompressor /SOLID lzma",
  );
  if (meta.iconAbsPath) {
    lines.push(`Icon "${nsisEscapePath(meta.iconAbsPath)}"`);
    lines.push(`UninstallIcon "${nsisEscapePath(meta.iconAbsPath)}"`);
  }
  lines.push(
    `VIProductVersion "${meta.viVersion}"`,
    `VIAddVersionKey "ProductName" "${nsisEscapeString(meta.appName)}"`,
    `VIAddVersionKey "ProductVersion" "${nsisEscapeString(meta.version)}"`,
    `VIAddVersionKey "FileVersion" "${nsisEscapeString(meta.viVersion)}"`,
  );
  if (meta.publisher) {
    lines.push(`VIAddVersionKey "CompanyName" "${nsisEscapeString(meta.publisher)}"`);
  }
  if (meta.description) {
    lines.push(`VIAddVersionKey "FileDescription" "${nsisEscapeString(meta.description)}"`);
  }
  if (meta.copyright) {
    lines.push(`VIAddVersionKey "LegalCopyright" "${nsisEscapeString(meta.copyright)}"`);
  }
  lines.push("");
  if (meta.licenseAbsPath) {
    lines.push(`!insertmacro MUI_PAGE_LICENSE "${nsisEscapePath(meta.licenseAbsPath)}"`);
  }
  if (infoBeforeFile) {
    lines.push(
      '!define MUI_PAGE_HEADER_TEXT "Release Notes"',
      '!define MUI_PAGE_HEADER_SUBTEXT "Review release notes before installation."',
      '!define MUI_LICENSEPAGE_TEXT_TOP "Release Notes"',
      '!define MUI_LICENSEPAGE_TEXT_BOTTOM "Click Next to continue."',
      '!define MUI_LICENSEPAGE_BUTTON "$(^NextBtn)"',
      `!insertmacro MUI_PAGE_LICENSE "${nsisEscapePath(infoBeforeFile)}"`,
    );
  }
  lines.push(
    "!insertmacro MUI_PAGE_DIRECTORY",
    "!insertmacro MUI_PAGE_INSTFILES",
    "!insertmacro MUI_UNPAGE_CONFIRM",
    "!insertmacro MUI_UNPAGE_INSTFILES",
    `!insertmacro MUI_LANGUAGE "${nsisLang}"`,
    "",
    'Section "Install"',
    `  !include "${nsisEscapePath(managedIncludePath)}"`,
  );
  if (infoBeforeFile && !hasReleaseDocsDir) {
    lines.push(
      '  SetOutPath "$INSTDIR\\docs"',
      `  File "${nsisEscapePath(infoBeforeFile)}"`,
    );
  }
  lines.push(
    '  WriteUninstaller "$INSTDIR\\uninstall.exe"',
    `  WriteRegStr HKLM "${nsisEscapeString(uninstallRegKey)}" "DisplayName" "${nsisEscapeString(meta.appName)}"`,
    `  WriteRegStr HKLM "${nsisEscapeString(uninstallRegKey)}" "DisplayVersion" "${nsisEscapeString(meta.version)}"`,
    `  WriteRegStr HKLM "${nsisEscapeString(uninstallRegKey)}" "UninstallString" "$\\"$INSTDIR\\uninstall.exe$\\""`,
  );
  if (meta.publisher) {
    lines.push(`  WriteRegStr HKLM "${nsisEscapeString(uninstallRegKey)}" "Publisher" "${nsisEscapeString(meta.publisher)}"`);
  }
  if (meta.publisherUrl) {
    lines.push(`  WriteRegStr HKLM "${nsisEscapeString(uninstallRegKey)}" "URLInfoAbout" "${nsisEscapeString(meta.publisherUrl)}"`);
  }
  if (meta.supportUrl) {
    lines.push(`  WriteRegStr HKLM "${nsisEscapeString(uninstallRegKey)}" "HelpLink" "${nsisEscapeString(meta.supportUrl)}"`);
  }
  lines.push(
    "SectionEnd",
    "",
    'Section "Uninstall"',
    ...renderNsisUninstallLines(entries, infoBeforeFile),
    `  DeleteRegKey HKLM "${nsisEscapeString(uninstallRegKey)}"`,
    "SectionEnd",
    "",
  );
  return lines.join("\n");
}

export function augmentCustomNsisScript(
  rawSource: string,
  meta: PreparedWindowsMetadata,
  outputExePath: string,
  managedIncludePath: string,
  infoBeforeFile?: string,
): string {
  let source = rawSource.replace(/^\s*OutFile\s+.*$/gim, "");
  const header: string[] = [`OutFile "${nsisEscapePath(outputExePath)}"`];
  if (!/^\s*!define\s+VELA_LANGUAGE\b/im.test(source)) {
    header.push(`!define VELA_LANGUAGE "${nsisLanguageName(meta.language)}"`);
  }
  if (infoBeforeFile && !/^\s*!define\s+VELA_RELEASE_NOTES_FILE\b/im.test(source)) {
    header.push(`!define VELA_RELEASE_NOTES_FILE "${nsisEscapePath(infoBeforeFile)}"`);
  }
  if (meta.iconAbsPath && !/^\s*Icon\s+/im.test(source)) {
    header.push(`Icon "${nsisEscapePath(meta.iconAbsPath)}"`);
  }
  source = `${header.join("\n")}\n${source}`;
  if (!source.toLowerCase().includes("vela-files.nsh")) {
    source += `\nSection "-VelaManagedFiles"\n  !include "${nsisEscapePath(managedIncludePath)}"\nSectionEnd\n`;
  }
  return source;
}

export async function discoverWindowsCompiler(engine: "inno" | "nsis"): Promise<string> {
  if (engine === "inno") {
    if (process.env.INNO_SETUP_COMPILER?.trim()) return process.env.INNO_SETUP_COMPILER.trim();
    const candidates = [
      "C:\\Program Files\\Inno Setup 7\\ISCC.exe",
      "C:\\Program Files (x86)\\Inno Setup 7\\ISCC.exe",
      "C:\\Program Files (x86)\\Inno Setup 6\\ISCC.exe",
      "C:\\Program Files\\Inno Setup 6\\ISCC.exe",
    ];
    for (const candidate of candidates) {
      if (await existsFile(candidate)) return candidate;
    }
    return "ISCC.exe";
  }
  if (process.env.NSIS_COMPILER?.trim()) return process.env.NSIS_COMPILER.trim();
  const candidates = [
    "C:\\Program Files (x86)\\NSIS\\makensis.exe",
    "C:\\Program Files\\NSIS\\makensis.exe",
  ];
  for (const candidate of candidates) {
    if (await existsFile(candidate)) return candidate;
  }
  return "makensis.exe";
}

export async function buildWindowsInstaller(options: {
  build: WindowsPackagingBuildInput;
  workspace: string;
  outputPath: string;
  runCommand: CommandRunner;
  verifyExecutable: (filePath: string) => Promise<void>;
  downloadLockedIcon?: (uploadId: string, targetPath: string, expectedSha256?: string) => Promise<void>;
  allowNonWindowsPlatform?: boolean;
}): Promise<{ engine: "inno" | "nsis"; scriptPath: string; outputPath: string }> {
  const { build, workspace, outputPath, runCommand, verifyExecutable, downloadLockedIcon, allowNonWindowsPlatform } = options;
  if (!allowNonWindowsPlatform && process.platform !== "win32") {
    throw new Error("real Windows installer packaging requires a Windows runner");
  }
  const contextDir = path.join(workspace, "context");
  const meta = await resolveWindowsMetadata(build, workspace, downloadLockedIcon);
  const entries = await collectManagedInstallEntries(workspace, build);
  await mkdir(path.dirname(outputPath), { recursive: true });

  const infoBeforeFile =
    build.kind === "release_repackage"
      ? path.join(contextDir, "release-docs", "RELEASE_NOTES.txt")
      : undefined;

  if (meta.engine === "inno") {
    const customPath = path.join(contextDir, "setup.iss");
    const outputDir = path.dirname(outputPath);
    const outputBaseName = path.basename(outputPath, ".exe");
    const scriptContent = (await existsFile(customPath))
      ? augmentCustomInnoScript(await readFile(customPath, "utf8"), meta, outputDir, outputBaseName, entries, infoBeforeFile)
      : generateDefaultInnoScript(meta, outputDir, outputBaseName, entries, infoBeforeFile);
    const controlledScript = path.join(contextDir, "setup.controlled.iss");
    await writeFile(controlledScript, scriptContent, "utf8");
    const compiler = await discoverWindowsCompiler("inno");
    const result = runCommand(compiler, [controlledScript], workspace);
    if (!result.ok) {
      throw new Error(result.output || "Inno Setup compilation failed");
    }
    await verifyExecutable(outputPath);
    return { engine: "inno", scriptPath: controlledScript, outputPath };
  }

  // NSIS engine
  const renderedDir = path.join(contextDir, "rendered");
  await mkdir(renderedDir, { recursive: true });
  const managedIncludePath = path.join(renderedDir, "vela-files.nsh");
  await writeFile(managedIncludePath, renderNsisManagedFilesInclude(entries), "utf8");

  const customPath = path.join(contextDir, "setup.nsi");
  const scriptContent = (await existsFile(customPath))
    ? augmentCustomNsisScript(await readFile(customPath, "utf8"), meta, outputPath, managedIncludePath, infoBeforeFile)
    : generateDefaultNsisScript(meta, outputPath, managedIncludePath, entries, infoBeforeFile);
  const controlledScript = path.join(contextDir, "setup.controlled.nsi");
  await writeFile(controlledScript, scriptContent, "utf8");
  const compiler = await discoverWindowsCompiler("nsis");
  const result = runCommand(compiler, ["/V2", controlledScript], workspace);
  if (!result.ok) {
    throw new Error(result.output || "NSIS compilation failed");
  }
  await verifyExecutable(outputPath);
  return { engine: "nsis", scriptPath: controlledScript, outputPath };
}
