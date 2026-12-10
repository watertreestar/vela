import { describe, expect, test } from "bun:test";
import { mkdtemp, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import {
  buildWindowsInstaller,
  normalizeVersionInfo,
  resolveWindowsInstallerEngine,
  validateIconFile,
  type WindowsPackagingBuildInput,
} from "./windows-installer.ts";
import { renderWorkloadFiles } from "./dagger/linux-package.ts";

/** Builds a minimal, valid 16x16 32-bit Windows .ico binary (header + directory + DIB bitmap). */
export function makeMinimalValidIco(): Buffer {
  const width = 16;
  const height = 16;
  const dibHeaderSize = 40;
  const xorSize = width * height * 4;
  const andSize = ((width + 31) >> 5) * 4 * height;
  const imageSize = dibHeaderSize + xorSize + andSize;
  const header = Buffer.alloc(6);
  header.writeUInt16LE(0, 0); // reserved
  header.writeUInt16LE(1, 2); // type = ICO
  header.writeUInt16LE(1, 4); // count = 1

  const entry = Buffer.alloc(16);
  entry[0] = width;
  entry[1] = height;
  entry[2] = 0; // palette
  entry[3] = 0; // reserved
  entry.writeUInt16LE(1, 4); // color planes
  entry.writeUInt16LE(32, 6); // bpp
  entry.writeUInt32LE(imageSize, 8);
  entry.writeUInt32LE(6 + 16, 12); // image offset

  const dib = Buffer.alloc(dibHeaderSize);
  dib.writeUInt32LE(dibHeaderSize, 0);
  dib.writeInt32LE(width, 4);
  dib.writeInt32LE(height * 2, 8); // ICO height = 2x (XOR + AND)
  dib.writeUInt16LE(1, 12);
  dib.writeUInt16LE(32, 14);
  dib.writeUInt32LE(0, 16); // BI_RGB
  dib.writeUInt32LE(xorSize + andSize, 20);

  const xorMask = Buffer.alloc(xorSize);
  for (let i = 0; i < width * height; i++) {
    xorMask[i * 4 + 0] = 0xd9; // B
    xorMask[i * 4 + 1] = 0x62; // G
    xorMask[i * 4 + 2] = 0x25; // R
    xorMask[i * 4 + 3] = 0xff; // A
  }
  const andMask = Buffer.alloc(andSize, 0);
  return Buffer.concat([header, entry, dib, xorMask, andMask]);
}

async function createSampleWorkspace(): Promise<string> {
  const ws = await mkdtemp(path.join(os.tmpdir(), "vela-win-inst-"));
  const ctx = path.join(ws, "context");
  await mkdir(path.join(ctx, "components"), { recursive: true });
  await mkdir(path.join(ctx, "rendered"), { recursive: true });
  await mkdir(path.join(ctx, "conf"), { recursive: true });
  await mkdir(path.join(ctx, "plugins", "db"), { recursive: true });
  await mkdir(path.join(ctx, "docs"), { recursive: true });

  await writeFile(path.join(ctx, "components", "core.bin"), "core-binary");
  await writeFile(path.join(ctx, "rendered", "install-config.json"), "{}");
  await writeFile(path.join(ctx, "rendered", "components.json"), JSON.stringify([
    { id: "core", type: "binary", file: "components/core.bin" },
    { id: "db-plugin", type: "database", extracted: true, extractedDir: "plugins/db", file: null },
  ]));
  await writeFile(path.join(ctx, "plugins", "db", "engine.dll"), "db-engine");
  await writeFile(path.join(ctx, "conf", "app.yaml"), "port: 8080\n");
  await writeFile(path.join(ctx, "docs", "LICENSE.txt"), "MIT License\n");
  await writeFile(path.join(ctx, "build-lock.json"), "{}");
  return ws;
}

describe("windows-installer", () => {
  test("normalizes version info and resolves engine", () => {
    expect(normalizeVersionInfo("2.3.4-beta.1")).toBe("2.3.4.0");
    expect(normalizeVersionInfo("1.5")).toBe("1.5.0.0");
    expect(normalizeVersionInfo("latest")).toBe("0.0.0.0");

    expect(resolveWindowsInstallerEngine({ id: "b1" })).toBe("inno");
    expect(resolveWindowsInstallerEngine({ id: "b1", finalConfig: { installer: "NSIS" } })).toBe("nsis");
    expect(
      resolveWindowsInstallerEngine({
        id: "b1",
        buildLock: { windowsInstaller: { engine: "nsis" } },
      }),
    ).toBe("nsis");
    expect(() =>
      resolveWindowsInstallerEngine({ id: "b1", finalConfig: { installer: "wix" } }),
    ).toThrow("unsupported windows installer engine");
  });

  test("validates .ico magic bytes and rejects non-ico payloads", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "vela-ico-"));
    try {
      const okIco = path.join(dir, "ok.ico");
      await writeFile(okIco, makeMinimalValidIco());
      await expect(validateIconFile(okIco)).resolves.toBeUndefined();

      const badIco = path.join(dir, "bad.ico");
      await writeFile(badIco, Buffer.from("\x89PNG\r\n\x1a\nfake-png"));
      await expect(validateIconFile(badIco)).rejects.toThrow("valid Windows .ico");
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });

  test("generates zero-template Inno Setup script with metadata, icon, extracted dir and online config", async () => {
    const ws = await createSampleWorkspace();
    try {
      const build: WindowsPackagingBuildInput = {
        id: "b-inno-auto",
        productId: "demo-win",
        target: "windows",
        version: "2.4.1-rc1",
        finalConfig: { installDir: "C:\\Program Files\\DemoWin", installer: "inno" },
        buildLock: {
          configFiles: [{ path: "conf/app.yaml" }],
          windowsInstaller: {
            engine: "inno",
            iconSha256: "abc",
            metadata: {
              appName: "Demo Windows Suite",
              appId: "com.vela.demowin",
              publisher: "Vela Corp",
              publisherUrl: "https://vela.example.com",
              supportUrl: "https://support.vela.example.com",
              description: "Demo Windows offline installer",
              copyright: "Copyright (c) 2026 Vela Corp",
              iconUploadId: "ico-01",
              licenseFile: "docs/LICENSE.txt",
            },
          },
        },
      };
      const outExe = path.join(ws, "output", "demo-win-setup.exe");
      const invoked: Array<{ cmd: string; args: string[] }> = [];
      const res = await buildWindowsInstaller({
        build,
        workspace: ws,
        outputPath: outExe,
        allowNonWindowsPlatform: true,
        downloadLockedIcon: async (_uploadId, targetPath) => {
          await writeFile(targetPath, makeMinimalValidIco());
        },
        runCommand: (cmd, args) => {
          invoked.push({ cmd, args });
          return { ok: true, output: "compiled" };
        },
        verifyExecutable: async () => {},
      });

      expect(res.engine).toBe("inno");
      expect(invoked.length).toBe(1);
      const iss = await readFile(res.scriptPath, "utf8");
      expect(iss).toContain("AppId=com.vela.demowin");
      expect(iss).toContain("AppName=Demo Windows Suite");
      expect(iss).toContain("AppVersion=2.4.1-rc1");
      expect(iss).toContain("AppPublisher=Vela Corp");
      expect(iss).toContain("AppPublisherURL=https://vela.example.com");
      expect(iss).toContain("VersionInfoVersion=2.4.1.0");
      expect(iss).toContain("VersionInfoCopyright=Copyright (c) 2026 Vela Corp");
      expect(iss).toContain("SetupIconFile=");
      expect(iss).toContain("installer-icon.ico");
      expect(iss).toContain("LicenseFile=");
      expect(iss).toContain('DestDir: "{app}\\conf"');
      expect(iss).toContain('DestDir: "{app}\\plugins\\db"');
    } finally {
      await rm(ws, { recursive: true, force: true });
    }
  });

  test("augments custom setup.iss without duplicating components/* while appending conf/* and release-docs", async () => {
    const ws = await createSampleWorkspace();
    try {
      await mkdir(path.join(ws, "context", "release-docs"), { recursive: true });
      await writeFile(path.join(ws, "context", "release-docs", "RELEASE_NOTES.txt"), "Release 2.0\n");
      await writeFile(
        path.join(ws, "context", "setup.iss"),
        [
          "[Setup]",
          "AppId=CUSTOM",
          "AppName=CustomApp",
          "OutputDir=C:\\ignored",
          "[Files]",
          'Source: "components\\*"; DestDir: "{app}\\components"; Flags: ignoreversion recursesubdirs',
          'Source: "rendered\\*"; DestDir: "{app}\\config"; Flags: ignoreversion recursesubdirs',
        ].join("\n"),
      );
      const build: WindowsPackagingBuildInput = {
        id: "b-inno-custom",
        kind: "release_repackage",
        productId: "custom",
        target: "windows",
        version: "2.0.0",
        buildLock: {
          configFiles: [{ path: "conf/app.yaml" }, { path: "setup.iss" }],
        },
      };
      const outExe = path.join(ws, "output", "custom-setup.exe");
      const res = await buildWindowsInstaller({
        build,
        workspace: ws,
        outputPath: outExe,
        allowNonWindowsPlatform: true,
        runCommand: () => ({ ok: true, output: "ok" }),
        verifyExecutable: async () => {},
      });
      const iss = await readFile(res.scriptPath, "utf8");
      expect(iss).toContain(`OutputBaseFilename=custom-setup`);
      expect(iss).toContain("InfoBeforeFile=");
      expect(iss).toContain('DestDir: "{app}\\conf"');
      expect(iss).toContain('DestDir: "{app}\\plugins\\db"');
      expect(iss).toContain('DestDir: "{app}\\docs"');
      expect(iss).not.toContain("setup.iss");
      // components\* should only appear once (not duplicated)
      expect((iss.match(/components\\\*/gi) || []).length).toBe(1);
    } finally {
      await rm(ws, { recursive: true, force: true });
    }
  });

  test("generates zero-template NSIS script with Unicode, metadata, icon and managed files include", async () => {
    const ws = await createSampleWorkspace();
    try {
      await mkdir(path.join(ws, "context", "assets"), { recursive: true });
      await writeFile(path.join(ws, "context", "assets", "brand.ico"), makeMinimalValidIco());

      const build: WindowsPackagingBuildInput = {
        id: "b-nsis-auto",
        productId: "demo-nsis",
        target: "windows",
        version: "3.1.0",
        finalConfig: { installDir: "C:\\Program Files\\DemoNSIS", installer: "nsis" },
        buildLock: {
          configFiles: [{ path: "conf/app.yaml" }],
          windowsInstaller: {
            engine: "nsis",
            metadata: {
              appName: "Demo NSIS App",
              appId: "DemoNSIS",
              publisher: "Vela Systems",
              publisherUrl: "https://vela.example.com",
              description: "NSIS Offline Installer",
              copyright: "2026 Vela Systems",
              iconPath: "assets/brand.ico",
              licenseFile: "docs/LICENSE.txt",
            },
          },
        },
      };
      const outExe = path.join(ws, "output", "demo-nsis-setup.exe");
      const invoked: Array<{ cmd: string; args: string[] }> = [];
      const res = await buildWindowsInstaller({
        build,
        workspace: ws,
        outputPath: outExe,
        allowNonWindowsPlatform: true,
        runCommand: (cmd, args) => {
          invoked.push({ cmd, args });
          return { ok: true, output: "compiled" };
        },
        verifyExecutable: async () => {},
      });

      expect(res.engine).toBe("nsis");
      expect(invoked.length).toBe(1);
      expect(invoked[0].args[0]).toBe("/V2");
      const nsi = await readFile(res.scriptPath, "utf8");
      expect(nsi).toContain("Unicode True");
      expect(nsi).toContain('VIProductVersion "3.1.0.0"');
      expect(nsi).toContain('VIAddVersionKey "CompanyName" "Vela Systems"');
      expect(nsi).toContain('Icon "');
      expect(nsi).toContain('UninstallIcon "');
      expect(nsi).toContain("Page license");
      expect(nsi).toContain("vela-files.nsh");

      const nsh = await readFile(path.join(ws, "context", "rendered", "vela-files.nsh"), "utf8");
      expect(nsh).toContain('SetOutPath "$INSTDIR\\conf"');
      expect(nsh).toContain('SetOutPath "$INSTDIR\\plugins\\db"');
      expect(nsh).toContain('SetOutPath "$INSTDIR\\components"');
    } finally {
      await rm(ws, { recursive: true, force: true });
    }
  });

  test("augments custom setup.nsi with controlled OutFile and managed files section", async () => {
    const ws = await createSampleWorkspace();
    try {
      await writeFile(
        path.join(ws, "context", "setup.nsi"),
        [
          'Name "CustomNSIS"',
          'OutFile "wrong.exe"',
          'Section "Main"',
          'SectionEnd',
        ].join("\n"),
      );
      const build: WindowsPackagingBuildInput = {
        id: "b-nsis-custom",
        productId: "custom-nsis",
        target: "windows",
        version: "1.0.0",
        buildLock: {
          configFiles: [{ path: "conf/app.yaml" }, { path: "setup.nsi" }],
          windowsInstaller: { engine: "nsis" },
        },
      };
      const outExe = path.join(ws, "output", "custom-nsis-setup.exe");
      const res = await buildWindowsInstaller({
        build,
        workspace: ws,
        outputPath: outExe,
        allowNonWindowsPlatform: true,
        runCommand: () => ({ ok: true, output: "ok" }),
        verifyExecutable: async () => {},
      });
      const nsi = await readFile(res.scriptPath, "utf8");
      expect(nsi).toContain(`OutFile "${outExe.replaceAll("/", "\\")}"`);
      expect(nsi).not.toContain('OutFile "wrong.exe"');
      expect(nsi).toContain('Section "-VelaManagedFiles"');
      expect(nsi).toContain("vela-files.nsh");
    } finally {
      await rm(ws, { recursive: true, force: true });
    }
  });

  test("linux renderWorkloadFiles emits preservePaths and component file paths into lsapctl-runtime.json", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "vela-linux-rt-"));
    try {
      await renderWorkloadFiles(
        {
          schemaVersion: "packaging.dagger/v1",
          buildId: "b-lin-1",
          productId: "lsap",
          target: "linux",
          version: "1.0.0",
          preservePaths: ["data", "var/lib/pg"],
          components: [
            { id: "engine", type: "docker-image", file: "components/engine-v1.tar", sha256: "abc" },
            { id: "db", type: "database", extract: true, extracted: true, extractedDir: "components/db", file: null },
          ],
          config: { installDir: "/opt/lsap" },
          workloads: [],
        },
        dir,
      );
      const rt = JSON.parse(await readFile(path.join(dir, "rendered", "lsapctl-runtime.json"), "utf8")) as {
        preservePaths?: string[];
        components?: Array<{ id: string; type: string; file: string; extracted: boolean; extractedDir: string }>;
      };
      expect(rt.preservePaths).toEqual(["data", "var/lib/pg"]);
      expect(rt.components?.[0]).toMatchObject({
        id: "engine",
        type: "docker-image",
        file: "components/engine-v1.tar",
        extracted: false,
      });
      expect(rt.components?.[1]).toMatchObject({
        id: "db",
        type: "database",
        file: "",
        extracted: true,
        extractedDir: "components/db",
      });
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });
});
