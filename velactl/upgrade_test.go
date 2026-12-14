package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stubUpgradeTestEnv(t *testing.T) {
	t.Helper()
	stubDoctorHooks(t)
	origStop := stopWorkloadBestEffortFn
	origSystemd := reinstallSystemdUnitsFn
	origRunExternal := runExternalCmdFn
	origLoadImages := upgradeLoadImagesFn
	origStart := upgradeStartWorkloadsFn
	origHealth := upgradeHealthCheckFn
	origConfirm := upgradeConfirmFn
	origSwitch := upgradeSwitchAndStartFn
	origNow := nowFn

	t.Cleanup(func() {
		stopWorkloadBestEffortFn = origStop
		reinstallSystemdUnitsFn = origSystemd
		runExternalCmdFn = origRunExternal
		upgradeLoadImagesFn = origLoadImages
		upgradeStartWorkloadsFn = origStart
		upgradeHealthCheckFn = origHealth
		upgradeConfirmFn = origConfirm
		upgradeSwitchAndStartFn = origSwitch
		nowFn = origNow
	})

	currentGOOS = func() string { return "linux" }
	isRootFn = func() bool { return false }
	readOSReleaseFn = func() ([]byte, error) { return []byte("ID=ubuntu\n"), nil }
	lookPathFn = func(file string) (string, error) {
		switch file {
		case "docker", "systemctl":
			return "/usr/bin/" + file, nil
		default:
			return "", errors.New("not found")
		}
	}
	isWritableFn = func(path string) bool { return true }
	dockerInfoFn = func() error { return nil }
	composeCommandFn = func() []string { return []string{"docker", "compose"} }
	runExternalCmdFn = func(opts Options, name string, args ...string) error { return nil }
	stopWorkloadBestEffortFn = func(manifest RuntimeManifest, baseDir string, opts Options) {}
	reinstallSystemdUnitsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error { return nil }
	commandOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) >= 2 && args[0] == "is-active" {
			return []byte("active\n"), nil
		}
		return []byte(`[{"Service":"web","State":"running","Status":"Up 5 seconds"}]`), nil
	}
	nowFn = func() time.Time {
		return time.Date(2026, 12, 13, 8, 30, 0, 0, time.UTC)
	}
}

type tarEntrySpec struct {
	Name     string
	Body     string
	Typeflag byte
	Linkname string
	Mode     int64
}

func writeTestTarGz(t *testing.T, archivePath string, entries []tarEntrySpec) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	gzw := gzip.NewWriter(f)
	tw := tar.NewWriter(gzw)
	for _, entry := range entries {
		tf := entry.Typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		mode := entry.Mode
		if mode == 0 {
			if tf == tar.TypeDir {
				mode = 0o755
			} else {
				mode = 0o644
			}
		}
		hdr := &tar.Header{
			Name:     entry.Name,
			Mode:     mode,
			Typeflag: tf,
			Linkname: entry.Linkname,
		}
		if tf == tar.TypeReg || tf == tar.TypeRegA {
			hdr.Size = int64(len(entry.Body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if tf == tar.TypeReg || tf == tar.TypeRegA {
			if _, err := tw.Write([]byte(entry.Body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func makeDockerManifest(productID, version, installDir string, preserve []string) RuntimeManifest {
	return RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		BuildID:       "build-" + version,
		ProductID:     productID,
		Version:       version,
		InstallDir:    installDir,
		PreservePaths: preserve,
		Files: RuntimeFiles{
			Compose: "rendered/docker-compose.yml",
		},
		Workloads: []RuntimeWorkload{
			{ID: "web", Runtime: "docker", ComposeService: "web"},
		},
	}
}

func TestCompareVersionsSemVerAndFallback(t *testing.T) {
	cases := []struct {
		current string
		target  string
		want    int
	}{
		{"1.0.0", "1.1.0", -1},
		{"1.1.0", "1.0.0", 1},
		{"1.1.0", "1.1.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"v1.0.0", "v1.0.1", -1},
		{"1.10.0", "1.2.0", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-alpha.2", "1.0.0-alpha.10", -1},
		{"1.0.0-alpha.10", "1.0.0-alpha.2", 1},
		{"1.0.0-1", "1.0.0-alpha", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0+build.1", "1.0.0+build.2", 0},
		{"nightly-2026", "nightly-2026", 0},
		{"20260101", "20260201", -1},
		{"20260201", "20260101", 1},
	}

	for _, tc := range cases {
		got := compareVersions(tc.current, tc.target)
		if got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.current, tc.target, got, tc.want)
		}
	}
}

func TestUpgradeDirectoryPreservesDataAndNestedPaths(t *testing.T) {
	stubUpgradeTestEnv(t)

	var cmdCalls [][]string
	runExternalCmdFn = func(opts Options, name string, args ...string) error {
		cmdCalls = append(cmdCalls, append([]string{name}, args...))
		return nil
	}
	stopCalls := 0
	stopWorkloadBestEffortFn = func(manifest RuntimeManifest, baseDir string, opts Options) {
		stopCalls++
	}

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	pkgDir := filepath.Join(root, "pkg-v1.1.0")
	backupRoot := filepath.Join(root, "backups")

	// Existing v1.0.0 installation with customer runtime data in data/ and nested var/data/.
	v1Manifest := makeDockerManifest("lsap", "1.0.0", installDir, []string{"data", "var/data"})
	writeTestRuntimeManifest(t, installDir, v1Manifest)
	writeTestFiles(t, installDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.0.0\n",
		"conf/app.yaml":               "version: 1.0.0\n",
		"old-only.txt":                "remove-me-on-upgrade",
		"data/state.db":               "customer-live-db-bytes",
		"var/data/nested.bin":         "nested-live-state",
		"var/cache/old.tmp":           "stale-cache",
		"velactl":                     "binary-v1.0.0",
	})

	// New v1.1.0 directory package with seed files inside preserved paths + offline image.
	v2Manifest := makeDockerManifest("lsap", "1.1.0", installDir, []string{"data", "var/data"})
	v2Manifest.Components = []RuntimeComponent{
		{ID: "web-img", Type: "docker-image", File: "components/web-1.1.0.tar"},
	}
	writeTestRuntimeManifest(t, pkgDir, v2Manifest)
	writeTestFiles(t, pkgDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.1.0\n",
		"conf/app.yaml":               "version: 1.1.0\n",
		"new-only.txt":                "added-in-v1.1.0",
		"data/state.db":               "pkg-seed-must-not-overwrite",
		"var/data/nested.bin":         "pkg-nested-seed-must-not-overwrite",
		"var/cache/fresh.tmp":         "fresh-cache-v1.1.0",
		"components/web-1.1.0.tar":    "fake-docker-image-tar",
		"velactl":                     "binary-v1.1.0",
	})

	res, err := executeUpgrade(UpgradeOptions{
		PackagePath: pkgDir,
		InstallDir:  installDir,
		BackupDir:   backupRoot,
		Yes:         true,
	})
	if err != nil {
		t.Fatalf("executeUpgrade failed: %v (res=%+v)", err, res)
	}
	if !res.OK || res.RolledBack || res.FromVersion != "1.0.0" || res.ToVersion != "1.1.0" || res.ProductID != "lsap" {
		t.Fatalf("unexpected upgrade result: %+v", res)
	}
	if stopCalls != 1 {
		t.Fatalf("expected stopWorkloadsBestEffort called once, got %d", stopCalls)
	}

	// Verify application files updated & stale files removed.
	gotConf, _ := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
	if string(gotConf) != "version: 1.1.0\n" {
		t.Fatalf("expected conf/app.yaml upgraded to v1.1.0, got %q", string(gotConf))
	}
	if pathExists(filepath.Join(installDir, "old-only.txt")) {
		t.Fatal("expected old-only.txt to be cleaned during upgrade")
	}
	if pathExists(filepath.Join(installDir, "var", "cache", "old.tmp")) {
		t.Fatal("expected non-preserved sibling var/cache/old.tmp to be cleaned")
	}
	gotNew, _ := os.ReadFile(filepath.Join(installDir, "new-only.txt"))
	if string(gotNew) != "added-in-v1.1.0" {
		t.Fatalf("expected new-only.txt copied, got %q", string(gotNew))
	}
	gotBin, _ := os.ReadFile(filepath.Join(installDir, "velactl"))
	if string(gotBin) != "binary-v1.1.0" {
		t.Fatalf("expected velactl binary updated, got %q", string(gotBin))
	}

	// Verify preserved data/ and nested var/data/ untouched.
	gotDB, _ := os.ReadFile(filepath.Join(installDir, "data", "state.db"))
	if string(gotDB) != "customer-live-db-bytes" {
		t.Fatalf("data/state.db must be preserved untouched, got %q", string(gotDB))
	}
	gotNested, _ := os.ReadFile(filepath.Join(installDir, "var", "data", "nested.bin"))
	if string(gotNested) != "nested-live-state" {
		t.Fatalf("var/data/nested.bin must be preserved untouched, got %q", string(gotNested))
	}

	// Verify pre-upgrade backup skipped preserved data by default.
	if res.BackupPath == "" || !strings.Contains(filepath.Base(res.BackupPath), "20261213-083000-upgrade-from-1.0.0") {
		t.Fatalf("unexpected backup path: %q", res.BackupPath)
	}
	if pathExists(filepath.Join(res.BackupPath, "data")) || pathExists(filepath.Join(res.BackupPath, "var", "data")) {
		t.Fatalf("default upgrade backup must skip preserved paths, backup=%s", res.BackupPath)
	}
	backupConf, _ := os.ReadFile(filepath.Join(res.BackupPath, "conf", "app.yaml"))
	if string(backupConf) != "version: 1.0.0\n" {
		t.Fatalf("backup must contain v1.0.0 conf/app.yaml, got %q", string(backupConf))
	}

	// Verify docker load and compose up were invoked.
	sawDockerLoad := false
	sawComposeUp := false
	for _, call := range cmdCalls {
		joined := strings.Join(call, " ")
		if strings.HasPrefix(joined, "docker load -i ") {
			sawDockerLoad = true
		}
		if strings.Contains(joined, "compose -f ") && strings.HasSuffix(joined, " up -d") {
			sawComposeUp = true
		}
	}
	if !sawDockerLoad || !sawComposeUp {
		t.Fatalf("expected docker load and compose up calls, got %+v", cmdCalls)
	}

	// Verify --backup-data includes preserved data in pre-upgrade backup.
	pkgV12 := filepath.Join(root, "pkg-v1.2.0")
	writeTestRuntimeManifest(t, pkgV12, makeDockerManifest("lsap", "1.2.0", installDir, []string{"data", "var/data"}))
	writeTestFiles(t, pkgV12, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.2.0\n",
	})
	res2, err := executeUpgrade(UpgradeOptions{
		PackagePath: pkgV12,
		InstallDir:  installDir,
		BackupDir:   backupRoot,
		BackupData:  true,
		Yes:         true,
	})
	if err != nil {
		t.Fatalf("second upgrade with --backup-data failed: %v", err)
	}
	if !pathExists(filepath.Join(res2.BackupPath, "data", "state.db")) {
		t.Fatalf("expected --backup-data backup to contain data/state.db")
	}
}

func TestUpgradeArchiveTarGzAndSHA256Verification(t *testing.T) {
	stubUpgradeTestEnv(t)

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	backupRoot := filepath.Join(root, "backups")

	writeTestRuntimeManifest(t, installDir, makeDockerManifest("lsap", "1.0.0", installDir, []string{"data"}))
	writeTestFiles(t, installDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.0.0\n",
		"conf/app.yaml":               "version: 1.0.0\n",
		"data/state.db":               "keep-archive-test-data",
	})

	manifestJSON, err := json.MarshalIndent(makeDockerManifest("lsap", "1.1.0", installDir, []string{"data"}), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(root, "lsap-1.1.0.tar.gz")
	goodSHA := writeTestTarGz(t, archivePath, []tarEntrySpec{
		{Name: "lsap-1.1.0/", Typeflag: tar.TypeDir},
		{Name: "lsap-1.1.0/rendered/velactl-runtime.json", Body: string(manifestJSON)},
		{Name: "lsap-1.1.0/rendered/docker-compose.yml", Body: "services:\n  web:\n    image: app:1.1.0\n"},
		{Name: "lsap-1.1.0/conf/app.yaml", Body: "version: 1.1.0\n"},
		{Name: "lsap-1.1.0/velactl", Body: "bin-1.1.0", Mode: 0o755},
	})

	// 1. Wrong SHA-256 must fail before extraction and make zero changes to disk.
	badSHA := strings.Repeat("0", 64)
	resBad, err := executeUpgrade(UpgradeOptions{
		PackagePath: archivePath,
		SHA256:      badSHA,
		InstallDir:  installDir,
		BackupDir:   backupRoot,
		Yes:         true,
	})
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error, got err=%v res=%+v", err, resBad)
	}
	if pathExists(backupRoot) {
		t.Fatal("failed sha256 verification must not create backup directory")
	}
	gotConf, _ := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
	if string(gotConf) != "version: 1.0.0\n" {
		t.Fatalf("failed sha256 must not modify installDir, got %q", string(gotConf))
	}

	// 2. --sha256 rejected when --package is a directory.
	dirPkg := filepath.Join(root, "dir-pkg")
	writeTestRuntimeManifest(t, dirPkg, makeDockerManifest("lsap", "1.1.0", installDir, nil))
	if _, err := executeUpgrade(UpgradeOptions{
		PackagePath: dirPkg,
		SHA256:      goodSHA,
		InstallDir:  installDir,
		Yes:         true,
	}); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("expected error rejecting --sha256 with directory package, got %v", err)
	}

	// 3. Valid --sha256 succeeds on .tar.gz with single top-level directory.
	resOK, err := executeUpgrade(UpgradeOptions{
		PackagePath: archivePath,
		SHA256:      strings.ToUpper(goodSHA),
		InstallDir:  installDir,
		BackupDir:   backupRoot,
		Yes:         true,
	})
	if err != nil || !resOK.OK || resOK.ToVersion != "1.1.0" {
		t.Fatalf("expected valid tar.gz upgrade to succeed, got res=%+v err=%v", resOK, err)
	}
	gotConfAfter, _ := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
	if string(gotConfAfter) != "version: 1.1.0\n" {
		t.Fatalf("expected conf/app.yaml updated to v1.1.0, got %q", string(gotConfAfter))
	}
	gotDataAfter, _ := os.ReadFile(filepath.Join(installDir, "data", "state.db"))
	if string(gotDataAfter) != "keep-archive-test-data" {
		t.Fatalf("expected data/state.db preserved, got %q", string(gotDataAfter))
	}
}

func TestExtractUpgradeArchiveSecurityRejectsTraversalSymlinkDeviceAndLimits(t *testing.T) {
	root := t.TempDir()

	cases := []struct {
		name    string
		entries []tarEntrySpec
		wantErr string
	}{
		{
			name: "tarslip parent traversal",
			entries: []tarEntrySpec{
				{Name: "../evil.txt", Body: "pwn"},
			},
			wantErr: "traversal",
		},
		{
			name: "tarslip nested traversal",
			entries: []tarEntrySpec{
				{Name: "pkg/../../evil.txt", Body: "pwn"},
			},
			wantErr: "traversal",
		},
		{
			name: "absolute path",
			entries: []tarEntrySpec{
				{Name: "/etc/evil.txt", Body: "pwn"},
			},
			wantErr: "absolute",
		},
		{
			name: "backslash path",
			entries: []tarEntrySpec{
				{Name: `pkg\..\evil.txt`, Body: "pwn"},
			},
			wantErr: "backslash",
		},
		{
			name: "symlink escaping destDir",
			entries: []tarEntrySpec{
				{Name: "evil-link", Typeflag: tar.TypeSymlink, Linkname: "../../etc/passwd"},
			},
			wantErr: "escaping",
		},
		{
			name: "absolute symlink target",
			entries: []tarEntrySpec{
				{Name: "abs-link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
			},
			wantErr: "absolute symlink",
		},
		{
			name: "hardlink escaping destDir",
			entries: []tarEntrySpec{
				{Name: "hard-evil", Typeflag: tar.TypeLink, Linkname: "../outside.txt"},
			},
			wantErr: "hardlink",
		},
		{
			name: "fifo node rejected",
			entries: []tarEntrySpec{
				{Name: "pipe-node", Typeflag: tar.TypeFifo},
			},
			wantErr: "unsupported or unsafe",
		},
		{
			name: "char device rejected",
			entries: []tarEntrySpec{
				{Name: "char-dev", Typeflag: tar.TypeChar},
			},
			wantErr: "unsupported or unsafe",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archivePath := filepath.Join(root, strings.ReplaceAll(tc.name, " ", "_")+".tar.gz")
			writeTestTarGz(t, archivePath, tc.entries)
			destDir := filepath.Join(root, "out-"+strings.ReplaceAll(tc.name, " ", "_"))
			_, err := extractUpgradeArchive(archivePath, destDir)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantErr)) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}

	// Unsupported archive extension rejected.
	zipPath := filepath.Join(root, "pkg.zip")
	if err := os.WriteFile(zipPath, []byte("not-a-tar"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractUpgradeArchive(zipPath, filepath.Join(root, "out-zip")); err == nil || !strings.Contains(err.Error(), "unsupported archive format") {
		t.Fatalf("expected unsupported archive format error, got %v", err)
	}

	// File size limit enforced.
	origFileMax := maxArchiveFileSize
	origTotalMax := maxArchiveTotalSize
	origEntryMax := maxArchiveEntries
	t.Cleanup(func() {
		maxArchiveFileSize = origFileMax
		maxArchiveTotalSize = origTotalMax
		maxArchiveEntries = origEntryMax
	})

	maxArchiveFileSize = 10
	bigArchive := filepath.Join(root, "big.tar.gz")
	writeTestTarGz(t, bigArchive, []tarEntrySpec{{Name: "a.txt", Body: "0123456789ABCDEF"}})
	if _, err := extractUpgradeArchive(bigArchive, filepath.Join(root, "out-big")); err == nil || !strings.Contains(err.Error(), "per-file size limit") {
		t.Fatalf("expected per-file size limit error, got %v", err)
	}

	maxArchiveFileSize = 100
	maxArchiveTotalSize = 15
	totalArchive := filepath.Join(root, "total.tar.gz")
	writeTestTarGz(t, totalArchive, []tarEntrySpec{
		{Name: "a.txt", Body: "1234567890"},
		{Name: "b.txt", Body: "1234567890"},
	})
	if _, err := extractUpgradeArchive(totalArchive, filepath.Join(root, "out-total")); err == nil || !strings.Contains(err.Error(), "total extracted size limit") {
		t.Fatalf("expected total size limit error, got %v", err)
	}

	maxArchiveTotalSize = 1000
	maxArchiveEntries = 2
	manyArchive := filepath.Join(root, "many.tar.gz")
	writeTestTarGz(t, manyArchive, []tarEntrySpec{
		{Name: "1.txt", Body: "a"},
		{Name: "2.txt", Body: "b"},
		{Name: "3.txt", Body: "c"},
	})
	if _, err := extractUpgradeArchive(manyArchive, filepath.Join(root, "out-many")); err == nil || !strings.Contains(err.Error(), "maximum entry count") {
		t.Fatalf("expected maximum entry count error, got %v", err)
	}
}

func TestUpgradeRejectsCrossProductAndMissingInstall(t *testing.T) {
	stubUpgradeTestEnv(t)

	root := t.TempDir()
	installDir := filepath.Join(root, "product-a")
	pkgB := filepath.Join(root, "pkg-product-b")

	writeTestRuntimeManifest(t, installDir, makeDockerManifest("product-a", "1.0.0", installDir, nil))
	writeTestFiles(t, installDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: a:1.0.0\n",
		"marker.txt":                  "product-a-v1",
	})

	writeTestRuntimeManifest(t, pkgB, makeDockerManifest("product-b", "2.0.0", installDir, nil))
	writeTestFiles(t, pkgB, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: b:2.0.0\n",
		"marker.txt":                  "product-b-v2",
	})

	// 1. Cross-product rejected without modifying disk.
	res, err := executeUpgrade(UpgradeOptions{
		PackagePath: pkgB,
		InstallDir:  installDir,
		Yes:         true,
	})
	if err == nil || !strings.Contains(err.Error(), "product mismatch") {
		t.Fatalf("expected product mismatch error, got err=%v res=%+v", err, res)
	}
	marker, _ := os.ReadFile(filepath.Join(installDir, "marker.txt"))
	if string(marker) != "product-a-v1" {
		t.Fatalf("cross-product rejection must not modify installDir, got %q", string(marker))
	}

	// 2. Missing installDir rejected with guidance to use velactl install.
	missingDir := filepath.Join(root, "does-not-exist")
	_, err = executeUpgrade(UpgradeOptions{
		PackagePath: pkgB,
		InstallDir:  missingDir,
		Yes:         true,
	})
	if err == nil || !strings.Contains(err.Error(), "velactl install") {
		t.Fatalf("expected error instructing velactl install for missing dir, got %v", err)
	}

	// 3. Existing directory without runtime manifest rejected with guidance to use velactl install.
	emptyDir := filepath.Join(root, "empty-dir")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = executeUpgrade(UpgradeOptions{
		PackagePath: pkgB,
		InstallDir:  emptyDir,
		Yes:         true,
	})
	if err == nil || !strings.Contains(err.Error(), "velactl install") {
		t.Fatalf("expected error instructing velactl install for dir without manifest, got %v", err)
	}
}

func TestUpgradeVersionPolicySameAndDowngrade(t *testing.T) {
	stubUpgradeTestEnv(t)

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	backupRoot := filepath.Join(root, "backups")
	pkgSame := filepath.Join(root, "pkg-1.1.0")
	pkgOlder := filepath.Join(root, "pkg-1.0.0")

	writeTestRuntimeManifest(t, installDir, makeDockerManifest("lsap", "1.1.0", installDir, nil))
	writeTestFiles(t, installDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.1.0\n",
		"marker.txt":                  "installed-1.1.0",
	})

	writeTestRuntimeManifest(t, pkgSame, makeDockerManifest("lsap", "1.1.0", installDir, nil))
	writeTestFiles(t, pkgSame, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.1.0\n",
		"marker.txt":                  "reinstalled-1.1.0",
	})

	writeTestRuntimeManifest(t, pkgOlder, makeDockerManifest("lsap", "1.0.0", installDir, nil))
	writeTestFiles(t, pkgOlder, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.0.0\n",
		"marker.txt":                  "downgraded-1.0.0",
	})

	// 1. Same version rejected by default.
	if _, err := executeUpgrade(UpgradeOptions{
		PackagePath: pkgSame,
		InstallDir:  installDir,
		BackupDir:   backupRoot,
		Yes:         true,
	}); err == nil || !strings.Contains(err.Error(), "matches installed version") {
		t.Fatalf("expected same-version rejection, got %v", err)
	}

	// 2. Downgrade rejected by default without touching disk.
	if _, err := executeUpgrade(UpgradeOptions{
		PackagePath: pkgOlder,
		InstallDir:  installDir,
		BackupDir:   backupRoot,
		Yes:         true,
	}); err == nil || !strings.Contains(err.Error(), "downgrade rejected") {
		t.Fatalf("expected downgrade rejection, got %v", err)
	}
	if pathExists(backupRoot) {
		t.Fatal("rejected version policy must not create backups")
	}
	gotMarker, _ := os.ReadFile(filepath.Join(installDir, "marker.txt"))
	if string(gotMarker) != "installed-1.1.0" {
		t.Fatalf("rejected downgrade must not mutate installDir, got %q", string(gotMarker))
	}

	// 3. Same version succeeds with --force.
	resForce, err := executeUpgrade(UpgradeOptions{
		PackagePath: pkgSame,
		InstallDir:  installDir,
		BackupDir:   backupRoot,
		Force:       true,
		Yes:         true,
	})
	if err != nil || !resForce.OK {
		t.Fatalf("expected --force same-version upgrade to succeed, got res=%+v err=%v", resForce, err)
	}
	gotMarker, _ = os.ReadFile(filepath.Join(installDir, "marker.txt"))
	if string(gotMarker) != "reinstalled-1.1.0" {
		t.Fatalf("expected marker updated by --force, got %q", string(gotMarker))
	}

	// 4. Downgrade succeeds with --allow-downgrade.
	resDown, err := executeUpgrade(UpgradeOptions{
		PackagePath:    pkgOlder,
		InstallDir:     installDir,
		BackupDir:      backupRoot,
		AllowDowngrade: true,
		Yes:            true,
	})
	if err != nil || !resDown.OK || resDown.ToVersion != "1.0.0" {
		t.Fatalf("expected --allow-downgrade to succeed, got res=%+v err=%v", resDown, err)
	}
	gotMarker, _ = os.ReadFile(filepath.Join(installDir, "marker.txt"))
	if string(gotMarker) != "downgraded-1.0.0" {
		t.Fatalf("expected marker downgraded to 1.0.0, got %q", string(gotMarker))
	}
}

func TestUpgradeDryRunMakesZeroFilesystemChanges(t *testing.T) {
	stubUpgradeTestEnv(t)

	stopCalls := 0
	startCalls := 0
	stopWorkloadBestEffortFn = func(manifest RuntimeManifest, baseDir string, opts Options) {
		stopCalls++
	}
	upgradeStartWorkloadsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error {
		startCalls++
		return nil
	}

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	pkgDir := filepath.Join(root, "pkg-v1.1.0")
	backupRoot := filepath.Join(root, "backups")

	writeTestRuntimeManifest(t, installDir, makeDockerManifest("lsap", "1.0.0", installDir, []string{"data"}))
	writeTestFiles(t, installDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.0.0\n",
		"conf/app.yaml":               "version: 1.0.0\n",
		"data/state.db":               "dry-run-untouched",
	})

	v2Manifest := makeDockerManifest("lsap", "1.1.0", installDir, []string{"data", "logs"})
	v2Manifest.Components = []RuntimeComponent{
		{ID: "web-img", Type: "docker-image", File: "components/web.tar"},
	}
	writeTestRuntimeManifest(t, pkgDir, v2Manifest)
	writeTestFiles(t, pkgDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.1.0\n",
		"conf/app.yaml":               "version: 1.1.0\n",
		"components/web.tar":          "tar-bytes",
	})

	res, err := executeUpgrade(UpgradeOptions{
		PackagePath: pkgDir,
		InstallDir:  installDir,
		BackupDir:   backupRoot,
		DryRun:      true,
	})
	if err != nil {
		t.Fatalf("dry-run upgrade failed: %v", err)
	}
	if !res.OK || !res.DryRun || res.FromVersion != "1.0.0" || res.ToVersion != "1.1.0" {
		t.Fatalf("unexpected dry-run result: %+v", res)
	}
	if len(res.OfflineImages) != 1 || res.OfflineImages[0] != "components/web.tar" {
		t.Fatalf("expected planned offlineImages [components/web.tar], got %v", res.OfflineImages)
	}
	if strings.Join(res.PreservedPaths, ",") != "data,logs" {
		t.Fatalf("expected preservedPaths [data logs], got %v", res.PreservedPaths)
	}
	if stopCalls != 0 || startCalls != 0 {
		t.Fatalf("dry-run must not stop or start workloads, got stop=%d start=%d", stopCalls, startCalls)
	}
	if pathExists(backupRoot) {
		t.Fatal("dry-run must not create backup directory")
	}
	gotConf, _ := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
	if string(gotConf) != "version: 1.0.0\n" {
		t.Fatalf("dry-run modified installDir conf/app.yaml: %q", string(gotConf))
	}
}

func TestUpgradeFailureTriggersAutomaticRollbackAndNoRollbackFlag(t *testing.T) {
	t.Run("start failure auto-rolls back and restarts v1.0.0 while preserving data", func(t *testing.T) {
		stubUpgradeTestEnv(t)

		var startedVersions []string
		upgradeStartWorkloadsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error {
			startedVersions = append(startedVersions, manifest.Version)
			if manifest.Version == "1.1.0" {
				return errors.New("simulated container startup crash")
			}
			return nil
		}

		root := t.TempDir()
		installDir := filepath.Join(root, "lsap")
		pkgDir := filepath.Join(root, "pkg-v1.1.0")
		backupRoot := filepath.Join(root, "backups")

		writeTestRuntimeManifest(t, installDir, makeDockerManifest("lsap", "1.0.0", installDir, []string{"data"}))
		writeTestFiles(t, installDir, map[string]string{
			"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.0.0\n",
			"conf/app.yaml":               "version: 1.0.0\n",
			"data/state.db":               "critical-prod-state",
		})

		writeTestRuntimeManifest(t, pkgDir, makeDockerManifest("lsap", "1.1.0", installDir, []string{"data"}))
		writeTestFiles(t, pkgDir, map[string]string{
			"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.1.0\n",
			"conf/app.yaml":               "version: 1.1.0\n",
			"v11-only.txt":                "must-be-removed-on-rollback",
		})

		res, err := executeUpgrade(UpgradeOptions{
			PackagePath: pkgDir,
			InstallDir:  installDir,
			BackupDir:   backupRoot,
			Yes:         true,
		})
		if err == nil {
			t.Fatal("expected error when start fails")
		}
		if res.OK || !res.RolledBack || res.RollbackError != "" {
			t.Fatalf("expected OK=false RolledBack=true RollbackError=\"\", got %+v", res)
		}
		if strings.Join(startedVersions, ",") != "1.1.0,1.0.0" {
			t.Fatalf("expected start calls [1.1.0 1.0.0], got %v", startedVersions)
		}

		// Files restored to v1.0.0, v1.1.0-only removed, data/ preserved untouched.
		gotConf, _ := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
		if string(gotConf) != "version: 1.0.0\n" {
			t.Fatalf("expected conf/app.yaml rolled back to 1.0.0, got %q", string(gotConf))
		}
		if pathExists(filepath.Join(installDir, "v11-only.txt")) {
			t.Fatal("expected v11-only.txt removed on rollback")
		}
		gotDB, _ := os.ReadFile(filepath.Join(installDir, "data", "state.db"))
		if string(gotDB) != "critical-prod-state" {
			t.Fatalf("expected data/state.db preserved across rollback, got %q", string(gotDB))
		}
		restoredManifest, mErr := readRuntimeManifestFromDir(installDir)
		if mErr != nil || restoredManifest.Version != "1.0.0" {
			t.Fatalf("expected restored manifest version 1.0.0, got %+v err=%v", restoredManifest, mErr)
		}
	})

	t.Run("healthcheck failure auto-rolls back", func(t *testing.T) {
		stubUpgradeTestEnv(t)

		upgradeHealthCheckFn = func(manifest RuntimeManifest, baseDir string, opts Options) StatusResult {
			return StatusResult{
				SchemaVersion: "velactl.status/v1",
				OK:            false,
				Version:       manifest.Version,
				Workloads: []WorkloadStatus{
					{ID: "web", Runtime: "docker", State: "failed", Detail: "crash loop"},
				},
			}
		}

		root := t.TempDir()
		installDir := filepath.Join(root, "lsap")
		pkgDir := filepath.Join(root, "pkg-v1.1.0")
		backupRoot := filepath.Join(root, "backups")

		writeTestRuntimeManifest(t, installDir, makeDockerManifest("lsap", "1.0.0", installDir, []string{"data"}))
		writeTestFiles(t, installDir, map[string]string{
			"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.0.0\n",
			"conf/app.yaml":               "version: 1.0.0\n",
			"data/state.db":               "health-rollback-data",
		})

		writeTestRuntimeManifest(t, pkgDir, makeDockerManifest("lsap", "1.1.0", installDir, []string{"data"}))
		writeTestFiles(t, pkgDir, map[string]string{
			"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.1.0\n",
			"conf/app.yaml":               "version: 1.1.0\n",
		})

		res, err := executeUpgrade(UpgradeOptions{
			PackagePath: pkgDir,
			InstallDir:  installDir,
			BackupDir:   backupRoot,
			Yes:         true,
		})
		if err == nil || !strings.Contains(err.Error(), "health check failed") {
			t.Fatalf("expected health check failure error, got err=%v res=%+v", err, res)
		}
		if res.OK || !res.RolledBack || res.RollbackError != "" {
			t.Fatalf("expected rolled back result, got %+v", res)
		}
		gotConf, _ := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
		if string(gotConf) != "version: 1.0.0\n" {
			t.Fatalf("expected v1.0.0 restored, got %q", string(gotConf))
		}
		gotDB, _ := os.ReadFile(filepath.Join(installDir, "data", "state.db"))
		if string(gotDB) != "health-rollback-data" {
			t.Fatalf("expected data/state.db preserved, got %q", string(gotDB))
		}
	})

	t.Run("--no-rollback skips rollback on failure", func(t *testing.T) {
		stubUpgradeTestEnv(t)

		upgradeStartWorkloadsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error {
			return errors.New("start failed intentionally")
		}

		root := t.TempDir()
		installDir := filepath.Join(root, "lsap")
		pkgDir := filepath.Join(root, "pkg-v1.1.0")
		backupRoot := filepath.Join(root, "backups")

		writeTestRuntimeManifest(t, installDir, makeDockerManifest("lsap", "1.0.0", installDir, []string{"data"}))
		writeTestFiles(t, installDir, map[string]string{
			"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.0.0\n",
			"conf/app.yaml":               "version: 1.0.0\n",
			"data/state.db":               "preserve-me",
		})

		writeTestRuntimeManifest(t, pkgDir, makeDockerManifest("lsap", "1.1.0", installDir, []string{"data"}))
		writeTestFiles(t, pkgDir, map[string]string{
			"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.1.0\n",
			"conf/app.yaml":               "version: 1.1.0\n",
		})

		res, err := executeUpgrade(UpgradeOptions{
			PackagePath: pkgDir,
			InstallDir:  installDir,
			BackupDir:   backupRoot,
			NoRollback:  true,
			Yes:         true,
		})
		if err == nil {
			t.Fatal("expected error on start failure")
		}
		if res.OK || res.RolledBack {
			t.Fatalf("expected OK=false RolledBack=false with --no-rollback, got %+v", res)
		}
		// v1.1.0 files remain on disk because rollback was disabled.
		gotConf, _ := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
		if string(gotConf) != "version: 1.1.0\n" {
			t.Fatalf("expected v1.1.0 files left in place with --no-rollback, got %q", string(gotConf))
		}
		gotDB, _ := os.ReadFile(filepath.Join(installDir, "data", "state.db"))
		if string(gotDB) != "preserve-me" {
			t.Fatalf("expected data/state.db preserved, got %q", string(gotDB))
		}
	})
}

func TestUpgradeCLIJSONOutputOnSuccessAndRolledBackFailure(t *testing.T) {
	stubUpgradeTestEnv(t)

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	pkgV11 := filepath.Join(root, "pkg-v1.1.0")
	pkgV12 := filepath.Join(root, "pkg-v1.2.0")
	backupRoot := filepath.Join(root, "backups")

	writeTestRuntimeManifest(t, installDir, makeDockerManifest("lsap", "1.0.0", installDir, []string{"data"}))
	writeTestFiles(t, installDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.0.0\n",
		"conf/app.yaml":               "version: 1.0.0\n",
		"data/state.db":               "cli-json-data",
	})

	writeTestRuntimeManifest(t, pkgV11, makeDockerManifest("lsap", "1.1.0", installDir, []string{"data"}))
	writeTestFiles(t, pkgV11, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.1.0\n",
		"conf/app.yaml":               "version: 1.1.0\n",
	})

	writeTestRuntimeManifest(t, pkgV12, makeDockerManifest("lsap", "1.2.0", installDir, []string{"data"}))
	writeTestFiles(t, pkgV12, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: app:1.2.0\n",
		"conf/app.yaml":               "version: 1.2.0\n",
	})

	// 1. Success via CLI emits single valid velactl.upgrade/v1 JSON document.
	var okBuf bytes.Buffer
	outputWriter = &okBuf
	opts = Options{}
	cmdOK := newRootCommand()
	cmdOK.SetErr(&bytes.Buffer{})
	cmdOK.SetArgs([]string{
		"upgrade",
		"--package", pkgV11,
		"--install-dir", installDir,
		"--backup-dir", backupRoot,
		"--yes",
		"--json",
	})
	if err := cmdOK.Execute(); err != nil {
		t.Fatalf("CLI upgrade expected success, got err=%v\noutput:\n%s", err, okBuf.String())
	}

	var decodedOK UpgradeResult
	decOK := json.NewDecoder(bytes.NewReader(okBuf.Bytes()))
	if err := decOK.Decode(&decodedOK); err != nil {
		t.Fatalf("success JSON invalid: %v\nraw:\n%s", err, okBuf.String())
	}
	if decOK.More() {
		t.Fatalf("success JSON had trailing content:\n%s", okBuf.String())
	}
	if decodedOK.SchemaVersion != "velactl.upgrade/v1" || !decodedOK.OK || decodedOK.RolledBack || decodedOK.FromVersion != "1.0.0" || decodedOK.ToVersion != "1.1.0" {
		t.Fatalf("unexpected decoded success UpgradeResult: %+v", decodedOK)
	}

	// 2. Rolled-back failure via CLI returns non-nil error AND emits single valid velactl.upgrade/v1 JSON document.
	upgradeStartWorkloadsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error {
		if manifest.Version == "1.2.0" {
			return errors.New("boom on 1.2.0 start")
		}
		return nil
	}
	var failBuf bytes.Buffer
	outputWriter = &failBuf
	opts = Options{}
	cmdFail := newRootCommand()
	cmdFail.SetErr(&bytes.Buffer{})
	cmdFail.SetArgs([]string{
		"upgrade",
		"--package", pkgV12,
		"--install-dir", installDir,
		"--backup-dir", backupRoot,
		"--yes",
		"--json",
	})
	err := cmdFail.Execute()
	if err == nil {
		t.Fatal("expected CLI upgrade to return non-nil error on rolled-back failure")
	}

	var decodedFail UpgradeResult
	decFail := json.NewDecoder(bytes.NewReader(failBuf.Bytes()))
	if decErr := decFail.Decode(&decodedFail); decErr != nil {
		t.Fatalf("failure JSON invalid: %v\nraw:\n%s", decErr, failBuf.String())
	}
	if decFail.More() {
		t.Fatalf("failure JSON had trailing content:\n%s", failBuf.String())
	}
	if decodedFail.SchemaVersion != "velactl.upgrade/v1" || decodedFail.OK || !decodedFail.RolledBack || decodedFail.Error == "" {
		t.Fatalf("unexpected decoded failure UpgradeResult: %+v", decodedFail)
	}
	if decodedFail.FromVersion != "1.1.0" || decodedFail.ToVersion != "1.2.0" {
		t.Fatalf("expected from=1.1.0 to=1.2.0 in failure JSON, got %+v", decodedFail)
	}
}

func TestUpgradeRootPrivilegeAndDoctorConsistency(t *testing.T) {
	stubUpgradeTestEnv(t)
	isRootFn = func() bool { return false }
	isWritableFn = func(path string) bool { return false }

	baseDir := t.TempDir()
	writeTestFiles(t, baseDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: nginx\n",
		"systemd/lsap-worker.service": "[Unit]\nDescription=worker\n",
	})

	dockerOnly := makeDockerManifest("lsap", "1.1.0", baseDir, nil)
	systemdManifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "1.1.0",
		InstallDir:    baseDir,
		Files:         RuntimeFiles{SystemdDir: "systemd"},
		Workloads: []RuntimeWorkload{
			{ID: "worker", Runtime: "systemd", UnitName: "lsap-worker.service"},
		},
	}

	// Pure Docker upgrade must NOT require root or elevate.
	if needsRootForCommand("upgrade", dockerOnly, Options{}) {
		t.Fatal("pure docker upgrade must not require root")
	}
	if shouldElevate("upgrade", dockerOnly, Options{}) {
		t.Fatal("pure docker upgrade must not elevate")
	}
	docDocker := runDoctor(dockerOnly, baseDir, Options{}, true, "upgrade")
	if !docDocker.OK {
		t.Fatalf("pure docker non-root upgrade doctor should pass, got %+v", docDocker.Checks)
	}

	// Systemd upgrade MUST require root, elevate on non-root Linux, and check /etc/systemd/system writability.
	if !needsRootForCommand("upgrade", systemdManifest, Options{}) {
		t.Fatal("systemd upgrade must require root")
	}
	if !shouldElevate("upgrade", systemdManifest, Options{}) {
		t.Fatal("systemd upgrade must elevate on non-root Linux")
	}
	if !checksSystemdWritability("upgrade") {
		t.Fatal("upgrade must check systemd writability")
	}
	docSystemd := runDoctor(systemdManifest, baseDir, Options{}, true, "upgrade")
	if docSystemd.OK {
		t.Fatalf("non-root systemd upgrade doctor must fail, got %+v", docSystemd.Checks)
	}
	if c, found := findCheck(docSystemd.Checks, "permission.root"); !found || c.Severity != "error" {
		t.Fatalf("expected permission.root error, got %+v", docSystemd.Checks)
	}
	if c, found := findCheck(docSystemd.Checks, "systemd.permission"); !found || c.Severity != "error" {
		t.Fatalf("expected systemd.permission error, got %+v", docSystemd.Checks)
	}
}
