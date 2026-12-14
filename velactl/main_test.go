package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestRuntimeManifest(t *testing.T, dir string, manifest RuntimeManifest) {
	t.Helper()
	rendered := filepath.Join(dir, "rendered")
	if err := os.MkdirAll(rendered, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rendered, "velactl-runtime.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStatusJSONEmitsSingleValidJSONDocument(t *testing.T) {
	origOut := outputWriter
	origCmd := commandOutputFn
	t.Cleanup(func() {
		outputWriter = origOut
		commandOutputFn = origCmd
	})

	baseDir := t.TempDir()
	manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		BuildID:       "build-42",
		ProductID:     "lsap",
		Version:       "1.2.3",
		InstallDir:    baseDir,
		Files: RuntimeFiles{
			Compose:    "rendered/docker-compose.yml",
			SystemdDir: "systemd",
		},
		Workloads: []RuntimeWorkload{
			{ID: "worker", Runtime: "systemd", UnitName: "lsap-worker.service"},
			{ID: "web", Runtime: "docker", ComposeService: "web"},
		},
	}
	writeTestRuntimeManifest(t, baseDir, manifest)

	commandOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) >= 2 && args[0] == "is-active" {
			return []byte("active\n"), nil
		}
		return []byte(`[{"Service":"web","State":"running","Status":"Up 2 hours"}]`), nil
	}

	var buf bytes.Buffer
	outputWriter = &buf
	res := buildStatusResult(manifest, baseDir, Options{JSON: true})
	printStatus(res, true)

	// Output MUST be strictly a single valid JSON document with no trailing plain text.
	var decoded StatusResult
	dec := json.NewDecoder(bytes.NewReader(buf.Bytes()))
	if err := dec.Decode(&decoded); err != nil {
		t.Fatalf("status --json output is not valid JSON: %v\nraw:\n%s", err, buf.String())
	}
	if dec.More() {
		t.Fatalf("status --json output contained trailing content:\n%s", buf.String())
	}
	if decoded.SchemaVersion != "velactl.status/v1" || decoded.ProductID != "lsap" || len(decoded.Workloads) != 2 {
		t.Fatalf("unexpected decoded status result: %+v", decoded)
	}
	if decoded.Workloads[0].State != "running" {
		t.Fatalf("expected systemd workload state=running, got %+v", decoded.Workloads[0])
	}
}

func TestParseComposePSJSONHandlesNDJSONAndArray(t *testing.T) {
	ndjson := "{\"Service\":\"db\",\"State\":\"exited\",\"Status\":\"Exited (0)\"}\n{\"Service\":\"api\",\"State\":\"running\",\"Status\":\"Up 5m\"}\n"
	state, detail := parseComposePSJSON(ndjson, "api")
	if state != "running" || detail != "Up 5m" {
		t.Fatalf("expected api running, got state=%q detail=%q", state, detail)
	}
	state, _ = parseComposePSJSON("", "api")
	if state != "stopped" {
		t.Fatalf("expected empty ps output to map to stopped, got %q", state)
	}
}

func TestRestoreListAutoStopSafetyBackupAndFileRecovery(t *testing.T) {
	origStop := stopWorkloadBestEffortFn
	origSystemd := reinstallSystemdUnitsFn
	origNow := nowFn
	t.Cleanup(func() {
		stopWorkloadBestEffortFn = origStop
		reinstallSystemdUnitsFn = origSystemd
		nowFn = origNow
	})

	stoppedCount := 0
	systemdReinstalled := 0
	stopWorkloadBestEffortFn = func(manifest RuntimeManifest, baseDir string, opts Options) {
		stoppedCount++
	}
	reinstallSystemdUnitsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error {
		systemdReinstalled++
		return nil
	}
	nowFn = func() time.Time {
		return time.Date(2026, 12, 7, 18, 45, 0, 0, time.UTC)
	}

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	backupRoot := filepath.Join(root, ".velactl-backups")

	// Current installed v2.0.0
	currentManifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "2.0.0",
		InstallDir:    installDir,
		Workloads:     []RuntimeWorkload{{ID: "worker", Runtime: "systemd", UnitName: "lsap-worker.service"}},
	}
	writeTestRuntimeManifest(t, installDir, currentManifest)
	if err := os.WriteFile(filepath.Join(installDir, "marker.txt"), []byte("version-2.0.0"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Backup v1.0.0 (valid) + an invalid dir that should be ignored by listBackups
	backupV1 := filepath.Join(backupRoot, "lsap-20261207-120000")
	backupManifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "1.0.0",
		InstallDir:    installDir,
		Workloads:     []RuntimeWorkload{{ID: "worker", Runtime: "systemd", UnitName: "lsap-worker.service"}},
	}
	writeTestRuntimeManifest(t, backupV1, backupManifest)
	if err := os.WriteFile(filepath.Join(backupV1, "marker.txt"), []byte("version-1.0.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backupRoot, "lsap-corrupt"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. listBackups returns only valid backup
	backups, err := listBackups(installDir, backupRoot)
	if err != nil || len(backups) != 1 || backups[0].Version != "1.0.0" {
		t.Fatalf("expected 1 valid backup (v1.0.0), got %+v err=%v", backups, err)
	}

	// 2. dry-run does not modify files or stop workloads
	dryRes, err := executeRestore(installDir, "", Options{Yes: true, DryRun: true, BackupDir: backupRoot})
	if err != nil || !dryRes.DryRun || dryRes.RestoredFrom != backupV1 {
		t.Fatalf("unexpected dry-run result: %+v err=%v", dryRes, err)
	}
	if stoppedCount != 0 {
		t.Fatalf("dry-run must not stop workloads, got %d", stoppedCount)
	}
	raw, _ := os.ReadFile(filepath.Join(installDir, "marker.txt"))
	if string(raw) != "version-2.0.0" {
		t.Fatalf("dry-run modified installDir marker: %q", string(raw))
	}

	// 3. Real restore stops active workloads, creates pre-restore safety backup, restores v1.0.0, reinstalls systemd units
	res, err := executeRestore(installDir, "", Options{Yes: true, BackupDir: backupRoot})
	if err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if stoppedCount != 1 || systemdReinstalled != 1 {
		t.Fatalf("expected stop=1 systemdReinstall=1, got stop=%d systemd=%d", stoppedCount, systemdReinstalled)
	}
	raw, _ = os.ReadFile(filepath.Join(installDir, "marker.txt"))
	if string(raw) != "version-1.0.0" {
		t.Fatalf("expected restored marker version-1.0.0, got %q", string(raw))
	}
	if res.PreRestoreBackup == "" || !strings.Contains(res.PreRestoreBackup, "pre-restore-20261207-184500") {
		t.Fatalf("expected pre-restore safety backup path, got %q", res.PreRestoreBackup)
	}
	safetyRaw, err := os.ReadFile(filepath.Join(res.PreRestoreBackup, "marker.txt"))
	if err != nil || string(safetyRaw) != "version-2.0.0" {
		t.Fatalf("expected pre-restore safety backup to preserve v2.0.0, got %q err=%v", string(safetyRaw), err)
	}
}

func TestRestoreRejectsInvalidAndOverlappingPaths(t *testing.T) {
	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Missing backup
	if _, err := executeRestore(installDir, filepath.Join(root, "does-not-exist"), Options{Yes: true}); err == nil {
		t.Fatal("expected error for missing backup directory")
	}
	// Backup without runtime manifest
	corrupt := filepath.Join(root, "corrupt")
	if err := os.MkdirAll(corrupt, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := executeRestore(installDir, corrupt, Options{Yes: true}); err == nil {
		t.Fatal("expected error for backup without runtime manifest")
	}
	// Overlapping path (backup inside installDir)
	nested := filepath.Join(installDir, "nested-backup")
	writeTestRuntimeManifest(t, nested, RuntimeManifest{SchemaVersion: "velactl.runtime/v1", ProductID: "lsap", Version: "1.0.0"})
	if _, err := executeRestore(installDir, nested, Options{Yes: true}); err == nil {
		t.Fatal("expected error for overlapping backup and installDir")
	}
	// Root directory protection
	if _, err := executeRestore("/", nested, Options{Yes: true}); err == nil {
		t.Fatal("expected error refusing filesystem root as installDir")
	}
}

func TestSyncInstallDirPreservesExistingDataAndBackupSkipsPreservedByDefault(t *testing.T) {
	root := t.TempDir()
	pkgDir := filepath.Join(root, "pkg")
	installDir := filepath.Join(root, "install")
	backupRoot := filepath.Join(root, "backups")

	// Package contains conf/app.yaml (new), data/seed.txt (package seed), logs/init.log
	for rel, content := range map[string]string{
		"conf/app.yaml":  "version: 2.0.0\n",
		"data/seed.txt":  "pkg-seed-v2\n",
		"logs/init.log":  "pkg-log-v2\n",
		"app/server.bin": "bin-v2",
	} {
		full := filepath.Join(pkgDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "2.0.0",
		InstallDir:    installDir,
	}

	// 1. First install into empty installDir creates everything including initial data/
	syncInstallDir(pkgDir, installDir, effectivePreservePaths(manifest), Options{Yes: true})
	gotSeed, err := os.ReadFile(filepath.Join(installDir, "data", "seed.txt"))
	if err != nil || string(gotSeed) != "pkg-seed-v2\n" {
		t.Fatalf("first install should initialize data/seed.txt, got %q err=%v", string(gotSeed), err)
	}

	// Simulate customer runtime data and old config in installDir
	if err := os.WriteFile(filepath.Join(installDir, "data", "seed.txt"), []byte("customer-prod-data\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "data", "pg.dat"), []byte("live-db-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "conf", "app.yaml"), []byte("version: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Default backupInstall skips data/ and logs/
	backupInstall(manifest, Options{Yes: true, BackupDir: backupRoot})
	entries, err := os.ReadDir(backupRoot)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 default backup dir, got %v err=%v", entries, err)
	}
	defaultBackup := filepath.Join(backupRoot, entries[0].Name())
	if pathExists(filepath.Join(defaultBackup, "data")) || pathExists(filepath.Join(defaultBackup, "logs")) {
		t.Fatalf("default backup must skip preserved data/logs directories")
	}
	if !pathExists(filepath.Join(defaultBackup, "conf", "app.yaml")) {
		t.Fatalf("default backup must include conf/app.yaml")
	}

	// 3. Explicit --backup-data includes data/ and logs/
	backupRootWithData := filepath.Join(root, "backups-with-data")
	backupInstall(manifest, Options{Yes: true, BackupDir: backupRootWithData, BackupData: true})
	entries2, err := os.ReadDir(backupRootWithData)
	if err != nil || len(entries2) != 1 {
		t.Fatalf("expected 1 backup dir with data, got %v err=%v", entries2, err)
	}
	withDataBackup := filepath.Join(backupRootWithData, entries2[0].Name())
	if !pathExists(filepath.Join(withDataBackup, "data", "pg.dat")) {
		t.Fatalf("--backup-data must include data/pg.dat")
	}

	// 4. Re-install updates conf/app.yaml while preserving existing data/
	syncInstallDir(pkgDir, installDir, effectivePreservePaths(manifest), Options{Yes: true})
	gotConf, _ := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
	if string(gotConf) != "version: 2.0.0\n" {
		t.Fatalf("expected conf/app.yaml updated to v2, got %q", string(gotConf))
	}
	gotSeedAfter, _ := os.ReadFile(filepath.Join(installDir, "data", "seed.txt"))
	if string(gotSeedAfter) != "customer-prod-data\n" {
		t.Fatalf("existing data/seed.txt must be preserved, got %q", string(gotSeedAfter))
	}
	if !pathExists(filepath.Join(installDir, "data", "pg.dat")) {
		t.Fatalf("existing data/pg.dat must remain intact")
	}
}

func TestLoadOfflineDockerImagesRunsLoadSkipsAndBlocksTraversal(t *testing.T) {
	origRun := runExternalCmdFn
	t.Cleanup(func() { runExternalCmdFn = origRun })

	var calls [][]string
	runExternalCmdFn = func(opts Options, name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	}

	baseDir := t.TempDir()
	imgFile := filepath.Join(baseDir, "components", "engine-v1.tar")
	if err := os.MkdirAll(filepath.Dir(imgFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgFile, []byte("tar-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		Components: []RuntimeComponent{
			{ID: "engine", Type: "docker-image", File: "components/engine-v1.tar"},
			{ID: "ui", Type: "archive", File: "components/ui.tar.gz"},
			{ID: "db", Type: "database", Extract: true, Extracted: true, ExtractedDir: "components/db"},
		},
	}

	// Normal load runs docker load -i once
	if err := loadOfflineDockerImages(manifest, baseDir, Options{Yes: true}, nil); err != nil {
		t.Fatalf("unexpected docker load error: %v", err)
	}
	if len(calls) != 1 || calls[0][0] != "docker" || calls[0][1] != "load" || calls[0][2] != "-i" || calls[0][3] != imgFile {
		t.Fatalf("unexpected docker load calls: %+v", calls)
	}

	// --skip-docker-load skips invocation
	calls = nil
	if err := loadOfflineDockerImages(manifest, baseDir, Options{Yes: true, SkipDockerLoad: true}, nil); err != nil {
		t.Fatalf("unexpected skip error: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("expected 0 calls with --skip-docker-load, got %+v", calls)
	}

	// Path traversal rejected
	badManifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		Components: []RuntimeComponent{
			{ID: "evil", Type: "docker-image", File: "../escape.tar"},
		},
	}
	if err := loadOfflineDockerImages(badManifest, baseDir, Options{Yes: true}, nil); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected traversal rejection, got err=%v", err)
	}
}

func writeTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRestoreDefaultBackupPreservesRuntimeDataAndLogs(t *testing.T) {
	origStop := stopWorkloadBestEffortFn
	origSystemd := reinstallSystemdUnitsFn
	origNow := nowFn
	origOut := outputWriter
	t.Cleanup(func() {
		stopWorkloadBestEffortFn = origStop
		reinstallSystemdUnitsFn = origSystemd
		nowFn = origNow
		outputWriter = origOut
	})

	stopWorkloadBestEffortFn = func(manifest RuntimeManifest, baseDir string, opts Options) {}
	reinstallSystemdUnitsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error { return nil }
	nowFn = func() time.Time {
		return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	}

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	backupRoot := filepath.Join(root, ".velactl-backups")

	v1Manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "1.0.0",
		InstallDir:    installDir,
	}
	writeTestRuntimeManifest(t, installDir, v1Manifest)
	writeTestFiles(t, installDir, map[string]string{
		"conf/app.yaml":  "version: 1.0.0\n",
		"app/server.bin": "bin-v1",
		"data/db.sqlite": "v1-initial-db",
		"logs/app.log":   "v1-initial-log\n",
	})

	// Create a default pre-install backup (skips data/ and logs/).
	backupInstall(v1Manifest, Options{Yes: true, BackupDir: backupRoot})
	backups, err := listBackups(installDir, backupRoot)
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected 1 default backup, got %+v err=%v", backups, err)
	}
	if pathExists(filepath.Join(backups[0].Path, "data")) || pathExists(filepath.Join(backups[0].Path, "logs")) {
		t.Fatalf("default backup must not contain data/ or logs/")
	}

	// Simulate upgrade to v2 and runtime mutations in data/ and logs/.
	v2Manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "2.0.0",
		InstallDir:    installDir,
	}
	writeTestRuntimeManifest(t, installDir, v2Manifest)
	writeTestFiles(t, installDir, map[string]string{
		"conf/app.yaml":  "version: 2.0.0\n",
		"app/server.bin": "bin-v2",
		"app/v2-only.go": "only-in-v2",
		"data/db.sqlite": "live-prod-db-bytes-\x00\x01\x02",
		"logs/app.log":   "live-prod-log-line-1\nlive-prod-log-line-2\n",
	})

	// Dry-run should report preserved paths without modifying files.
	dryRes, err := executeRestore(installDir, "", Options{Yes: true, DryRun: true, BackupDir: backupRoot})
	if err != nil {
		t.Fatalf("dry-run restore failed: %v", err)
	}
	if strings.Join(dryRes.PreservedPaths, ",") != "data,logs" {
		t.Fatalf("expected dry-run preservedPaths [data logs], got %v", dryRes.PreservedPaths)
	}

	// Execute real restore and verify JSON output.
	res, err := executeRestore(installDir, "", Options{Yes: true, JSON: true, BackupDir: backupRoot})
	if err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	var buf bytes.Buffer
	outputWriter = &buf
	printRestoreResult(res, true)
	var decoded RestoreResult
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("failed to decode restore JSON: %v\n%s", err, buf.String())
	}
	if strings.Join(decoded.PreservedPaths, ",") != "data,logs" {
		t.Fatalf("expected restored JSON preservedPaths [data logs], got %v", decoded.PreservedPaths)
	}

	// Application files restored to v1 and v2-only file removed.
	gotConf, err := os.ReadFile(filepath.Join(installDir, "conf", "app.yaml"))
	if err != nil || string(gotConf) != "version: 1.0.0\n" {
		t.Fatalf("expected v1 conf/app.yaml, got %q err=%v", string(gotConf), err)
	}
	gotBin, err := os.ReadFile(filepath.Join(installDir, "app", "server.bin"))
	if err != nil || string(gotBin) != "bin-v1" {
		t.Fatalf("expected v1 app/server.bin, got %q err=%v", string(gotBin), err)
	}
	if pathExists(filepath.Join(installDir, "app", "v2-only.go")) {
		t.Fatalf("expected v2-only file to be removed on restore")
	}

	// Runtime data/ and logs/ bytes preserved untouched.
	gotDB, err := os.ReadFile(filepath.Join(installDir, "data", "db.sqlite"))
	if err != nil || string(gotDB) != "live-prod-db-bytes-\x00\x01\x02" {
		t.Fatalf("expected data/db.sqlite preserved verbatim, got %q err=%v", string(gotDB), err)
	}
	gotLog, err := os.ReadFile(filepath.Join(installDir, "logs", "app.log"))
	if err != nil || string(gotLog) != "live-prod-log-line-1\nlive-prod-log-line-2\n" {
		t.Fatalf("expected logs/app.log preserved verbatim, got %q err=%v", string(gotLog), err)
	}

	// Pre-restore safety backup still captured the full v2 directory.
	safetyDB, err := os.ReadFile(filepath.Join(res.PreRestoreBackup, "data", "db.sqlite"))
	if err != nil || string(safetyDB) != "live-prod-db-bytes-\x00\x01\x02" {
		t.Fatalf("expected pre-restore backup to contain data/db.sqlite, got %q err=%v", string(safetyDB), err)
	}
}

func TestRestoreNestedPreservedPathsKeepDataAndCleanSiblings(t *testing.T) {
	origStop := stopWorkloadBestEffortFn
	origSystemd := reinstallSystemdUnitsFn
	origNow := nowFn
	t.Cleanup(func() {
		stopWorkloadBestEffortFn = origStop
		reinstallSystemdUnitsFn = origSystemd
		nowFn = origNow
	})

	stopWorkloadBestEffortFn = func(manifest RuntimeManifest, baseDir string, opts Options) {}
	reinstallSystemdUnitsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error { return nil }
	nowFn = func() time.Time {
		return time.Date(2026, 12, 12, 11, 0, 0, 0, time.UTC)
	}

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	backupRoot := filepath.Join(root, ".velactl-backups")
	backupDir := filepath.Join(backupRoot, "lsap-20261212-090000")

	// Current v2 declares var/data and state/runtime; restored v1 declares var/data.
	// Merging both manifests must protect both var/data and state/runtime.
	currentManifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "2.0.0",
		InstallDir:    installDir,
		PreservePaths: []string{"var/data", "state/runtime"},
	}
	writeTestRuntimeManifest(t, installDir, currentManifest)
	writeTestFiles(t, installDir, map[string]string{
		"marker.txt":               "v2",
		"var/data/keep.txt":        "keep-me-forever",
		"var/data/nested/deep.dat": "deep-state",
		"var/cache/old.txt":        "v2-cache-content",
		"var/cache/stale.txt":      "remove-me",
		"var/sibling.txt":          "remove-sibling",
		"state/runtime/live.db":    "live-state-from-v2",
		"state/tmp/junk.txt":       "remove-state-tmp",
	})

	restoredManifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "1.0.0",
		InstallDir:    installDir,
		PreservePaths: []string{"var/data"},
	}
	writeTestRuntimeManifest(t, backupDir, restoredManifest)
	writeTestFiles(t, backupDir, map[string]string{
		"marker.txt":        "v1",
		"var/cache/old.txt": "v1-cache-restored",
	})

	res, err := executeRestore(installDir, backupDir, Options{Yes: true, BackupDir: backupRoot})
	if err != nil {
		t.Fatalf("restore with nested preservePaths failed: %v", err)
	}
	if strings.Join(res.PreservedPaths, ",") != "var/data,state/runtime" {
		t.Fatalf("expected preservedPaths [var/data state/runtime], got %v", res.PreservedPaths)
	}

	// Nested preserved paths remain intact.
	gotKeep, err := os.ReadFile(filepath.Join(installDir, "var", "data", "keep.txt"))
	if err != nil || string(gotKeep) != "keep-me-forever" {
		t.Fatalf("expected var/data/keep.txt preserved, got %q err=%v", string(gotKeep), err)
	}
	gotDeep, err := os.ReadFile(filepath.Join(installDir, "var", "data", "nested", "deep.dat"))
	if err != nil || string(gotDeep) != "deep-state" {
		t.Fatalf("expected var/data/nested/deep.dat preserved, got %q err=%v", string(gotDeep), err)
	}
	gotState, err := os.ReadFile(filepath.Join(installDir, "state", "runtime", "live.db"))
	if err != nil || string(gotState) != "live-state-from-v2" {
		t.Fatalf("expected state/runtime/live.db preserved, got %q err=%v", string(gotState), err)
	}

	// Sibling non-preserved entries under shared ancestors were cleaned and restored from backup.
	gotCache, err := os.ReadFile(filepath.Join(installDir, "var", "cache", "old.txt"))
	if err != nil || string(gotCache) != "v1-cache-restored" {
		t.Fatalf("expected var/cache/old.txt restored to v1, got %q err=%v", string(gotCache), err)
	}
	for _, shouldBeGone := range []string{
		filepath.Join(installDir, "var", "cache", "stale.txt"),
		filepath.Join(installDir, "var", "sibling.txt"),
		filepath.Join(installDir, "state", "tmp", "junk.txt"),
	} {
		if pathExists(shouldBeGone) {
			t.Fatalf("expected non-preserved sibling %s to be cleaned", shouldBeGone)
		}
	}
	gotMarker, err := os.ReadFile(filepath.Join(installDir, "marker.txt"))
	if err != nil || string(gotMarker) != "v1" {
		t.Fatalf("expected marker.txt restored to v1, got %q err=%v", string(gotMarker), err)
	}
}

func TestRestoreBackupContainingDataOverwritesAndRestoresData(t *testing.T) {
	origStop := stopWorkloadBestEffortFn
	origSystemd := reinstallSystemdUnitsFn
	origNow := nowFn
	t.Cleanup(func() {
		stopWorkloadBestEffortFn = origStop
		reinstallSystemdUnitsFn = origSystemd
		nowFn = origNow
	})

	stopWorkloadBestEffortFn = func(manifest RuntimeManifest, baseDir string, opts Options) {}
	reinstallSystemdUnitsFn = func(manifest RuntimeManifest, baseDir string, opts Options) error { return nil }
	ts := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	nowFn = func() time.Time {
		cur := ts
		ts = ts.Add(time.Minute)
		return cur
	}

	root := t.TempDir()
	installDir := filepath.Join(root, "lsap")
	backupRoot := filepath.Join(root, ".velactl-backups")

	v1Manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "1.0.0",
		InstallDir:    installDir,
	}
	writeTestRuntimeManifest(t, installDir, v1Manifest)
	writeTestFiles(t, installDir, map[string]string{
		"conf/app.yaml":  "version: 1.0.0\n",
		"data/db.sqlite": "v1-data-snapshot",
		"logs/app.log":   "v1-log-snapshot",
	})

	// Explicit --backup-data backup includes data/ and logs/.
	backupInstall(v1Manifest, Options{Yes: true, BackupDir: backupRoot, BackupData: true})
	backups, err := listBackups(installDir, backupRoot)
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected 1 backup with data, got %+v err=%v", backups, err)
	}
	dataBackupPath := backups[0].Path
	if !pathExists(filepath.Join(dataBackupPath, "data", "db.sqlite")) {
		t.Fatalf("expected --backup-data backup to contain data/db.sqlite")
	}

	// Mutate installDir data/ and logs/ to simulate v2 state.
	v2Manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "2.0.0",
		InstallDir:    installDir,
	}
	writeTestRuntimeManifest(t, installDir, v2Manifest)
	writeTestFiles(t, installDir, map[string]string{
		"conf/app.yaml":   "version: 2.0.0\n",
		"data/db.sqlite":  "v2-mutated-data",
		"data/v2-only.db": "should-be-cleaned-by-data-restore",
		"logs/app.log":    "v2-mutated-log",
	})

	// 1. Restore from --backup-data backup overwrites data/ and logs/.
	res, err := executeRestore(installDir, dataBackupPath, Options{Yes: true, BackupDir: backupRoot})
	if err != nil {
		t.Fatalf("restore from --backup-data backup failed: %v", err)
	}
	if len(res.PreservedPaths) != 0 {
		t.Fatalf("expected no skipped preservedPaths when backup includes data/ and logs/, got %v", res.PreservedPaths)
	}
	gotDB, err := os.ReadFile(filepath.Join(installDir, "data", "db.sqlite"))
	if err != nil || string(gotDB) != "v1-data-snapshot" {
		t.Fatalf("expected data/db.sqlite restored from backup, got %q err=%v", string(gotDB), err)
	}
	if pathExists(filepath.Join(installDir, "data", "v2-only.db")) {
		t.Fatalf("expected data/v2-only.db removed when restoring backup that contains data/")
	}
	gotLog, err := os.ReadFile(filepath.Join(installDir, "logs", "app.log"))
	if err != nil || string(gotLog) != "v1-log-snapshot" {
		t.Fatalf("expected logs/app.log restored from backup, got %q err=%v", string(gotLog), err)
	}

	// 2. Restore from pre-restore safety backup (which also contains data/) restores v2 data back.
	res2, err := executeRestore(installDir, res.PreRestoreBackup, Options{Yes: true, BackupDir: backupRoot})
	if err != nil {
		t.Fatalf("restore from pre-restore safety backup failed: %v", err)
	}
	if len(res2.PreservedPaths) != 0 {
		t.Fatalf("expected no skipped preservedPaths when restoring pre-restore backup, got %v", res2.PreservedPaths)
	}
	gotDB2, err := os.ReadFile(filepath.Join(installDir, "data", "db.sqlite"))
	if err != nil || string(gotDB2) != "v2-mutated-data" {
		t.Fatalf("expected data/db.sqlite restored from pre-restore backup, got %q err=%v", string(gotDB2), err)
	}
	gotExtra2, err := os.ReadFile(filepath.Join(installDir, "data", "v2-only.db"))
	if err != nil || string(gotExtra2) != "should-be-cleaned-by-data-restore" {
		t.Fatalf("expected data/v2-only.db restored from pre-restore backup, got %q err=%v", string(gotExtra2), err)
	}
}

func stubDoctorHooks(t *testing.T) {
	t.Helper()
	origGOOS := currentGOOS
	origIsRoot := isRootFn
	origOSRelease := readOSReleaseFn
	origLookPath := lookPathFn
	origWritable := isWritableFn
	origDockerInfo := dockerInfoFn
	origCompose := composeCommandFn
	origCmdOut := commandOutputFn
	origOut := outputWriter
	origExit := exitFn
	origOpts := opts
	t.Cleanup(func() {
		currentGOOS = origGOOS
		isRootFn = origIsRoot
		readOSReleaseFn = origOSRelease
		lookPathFn = origLookPath
		isWritableFn = origWritable
		dockerInfoFn = origDockerInfo
		composeCommandFn = origCompose
		commandOutputFn = origCmdOut
		outputWriter = origOut
		exitFn = origExit
		opts = origOpts
	})
}

func findCheck(checks []Check, id string) (Check, bool) {
	for _, c := range checks {
		if c.ID == id {
			return c, true
		}
	}
	return Check{}, false
}

func TestSelectWorkloads(t *testing.T) {
	manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		Workloads: []RuntimeWorkload{
			{ID: "worker", Runtime: "systemd", UnitName: "lsap-worker.service"},
			{ID: "web", Runtime: "docker", ComposeService: "web-svc"},
		},
	}

	all, err := selectWorkloads(manifest, "")
	if err != nil || len(all) != 2 {
		t.Fatalf("expected all 2 workloads, got %+v err=%v", all, err)
	}

	byID, err := selectWorkloads(manifest, "web")
	if err != nil || len(byID) != 1 || byID[0].ID != "web" {
		t.Fatalf("expected match by ID, got %+v err=%v", byID, err)
	}

	byUnit, err := selectWorkloads(manifest, "lsap-worker.service")
	if err != nil || len(byUnit) != 1 || byUnit[0].ID != "worker" {
		t.Fatalf("expected match by UnitName, got %+v err=%v", byUnit, err)
	}

	byCompose, err := selectWorkloads(manifest, "web-svc")
	if err != nil || len(byCompose) != 1 || byCompose[0].ID != "web" {
		t.Fatalf("expected match by ComposeService, got %+v err=%v", byCompose, err)
	}

	if _, err := selectWorkloads(manifest, "nonexistent"); err == nil || !strings.Contains(err.Error(), "nonexistent") {
		t.Fatalf("expected error for unknown workload, got err=%v", err)
	}
}

func TestShouldElevateBySelectedWorkloads(t *testing.T) {
	stubDoctorHooks(t)
	currentGOOS = func() string { return "linux" }
	isRootFn = func() bool { return false }

	dockerOnly := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		Workloads: []RuntimeWorkload{
			{ID: "web", Runtime: "docker", ComposeService: "web"},
		},
	}
	mixed := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		Workloads: []RuntimeWorkload{
			{ID: "web", Runtime: "docker", ComposeService: "web-svc"},
			{ID: "worker", Runtime: "systemd", UnitName: "lsap-worker.service"},
		},
	}

	// install/uninstall/restore always elevate on Linux non-root.
	for _, cmd := range []string{"install", "uninstall", "restore"} {
		if !shouldElevate(cmd, dockerOnly, Options{}) {
			t.Fatalf("expected %s to require elevation on Linux non-root", cmd)
		}
	}

	// Pure Docker start/stop/restart must NOT elevate.
	for _, cmd := range []string{"start", "stop", "restart"} {
		if shouldElevate(cmd, dockerOnly, Options{}) {
			t.Fatalf("pure docker %s must not elevate", cmd)
		}
	}

	// Mixed manifest: full start elevates, docker workload does NOT elevate, systemd workload DOES elevate.
	for _, cmd := range []string{"start", "stop", "restart"} {
		if !shouldElevate(cmd, mixed, Options{}) {
			t.Fatalf("mixed manifest full %s must elevate", cmd)
		}
		if shouldElevate(cmd, mixed, Options{Workload: "web"}) {
			t.Fatalf("mixed manifest %s --workload web (docker) must not elevate", cmd)
		}
		if shouldElevate(cmd, mixed, Options{Workload: "web-svc"}) {
			t.Fatalf("mixed manifest %s --workload web-svc (docker composeService) must not elevate", cmd)
		}
		if !shouldElevate(cmd, mixed, Options{Workload: "worker"}) {
			t.Fatalf("mixed manifest %s --workload worker (systemd) must elevate", cmd)
		}
		if !shouldElevate(cmd, mixed, Options{Workload: "lsap-worker.service"}) {
			t.Fatalf("mixed manifest %s --workload lsap-worker.service (systemd unitName) must elevate", cmd)
		}
		if shouldElevate(cmd, mixed, Options{Workload: "missing"}) {
			t.Fatalf("unknown workload must not trigger elevation for %s", cmd)
		}
	}

	// Read-only commands never elevate.
	for _, cmd := range []string{"doctor", "status"} {
		if shouldElevate(cmd, mixed, Options{}) {
			t.Fatalf("%s must not elevate", cmd)
		}
	}

	// Guards: --no-elevate, root, non-linux never elevate.
	if shouldElevate("install", mixed, Options{NoElevate: true}) {
		t.Fatal("--no-elevate must suppress elevation")
	}
	isRootFn = func() bool { return true }
	if shouldElevate("install", mixed, Options{}) {
		t.Fatal("root must not elevate")
	}
	isRootFn = func() bool { return false }
	currentGOOS = func() string { return "windows" }
	if shouldElevate("install", mixed, Options{}) {
		t.Fatal("non-linux must not elevate")
	}
}

func TestRunDoctorSelectedWorkloadsAndSystemdWritability(t *testing.T) {
	stubDoctorHooks(t)
	currentGOOS = func() string { return "linux" }
	isRootFn = func() bool { return false }
	readOSReleaseFn = func() ([]byte, error) { return []byte("ID=\"rocky\"\nVERSION_ID=\"9.3\"\n"), nil }
	dockerInfoFn = func() error { return nil }
	composeCommandFn = func() []string { return []string{"docker", "compose"} }

	baseDir := t.TempDir()
	writeTestFiles(t, baseDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: nginx\n",
		"systemd/lsap-worker.service": "[Unit]\nDescription=worker\n",
	})

	dockerOnly := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		InstallDir:    baseDir,
		Files:         RuntimeFiles{Compose: "rendered/docker-compose.yml"},
		Workloads: []RuntimeWorkload{
			{ID: "web", Runtime: "docker", ComposeService: "web"},
		},
	}
	mixed := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		InstallDir:    baseDir,
		Files: RuntimeFiles{
			Compose:    "rendered/docker-compose.yml",
			SystemdDir: "systemd",
		},
		Components: []RuntimeComponent{
			{ID: "img", Type: "docker-image", File: "components/app.tar"},
		},
		Workloads: []RuntimeWorkload{
			{ID: "web", Runtime: "docker", ComposeService: "web"},
			{ID: "worker", Runtime: "systemd", UnitName: "lsap-worker.service"},
		},
	}

	writableCalls := 0
	isWritableFn = func(path string) bool {
		writableCalls++
		return false
	}
	lookPathFn = func(file string) (string, error) {
		switch file {
		case "docker", "systemctl":
			return "/usr/bin/" + file, nil
		default:
			return "", errors.New("not found")
		}
	}

	// 1. Pure Docker non-root start/stop/restart with strict=true must pass with OK=true.
	for _, cmd := range []string{"start", "stop", "restart"} {
		res := runDoctor(dockerOnly, baseDir, Options{}, true, cmd)
		if !res.OK {
			t.Fatalf("pure docker non-root %s should pass doctor, got checks=%+v", cmd, res.Checks)
		}
		if _, found := findCheck(res.Checks, "permission.root"); found {
			t.Fatalf("pure docker non-root %s must not emit permission.root", cmd)
		}
	}

	// 2. Pure Docker non-root install/uninstall/restore with strict=true must require root.
	for _, cmd := range []string{"install", "uninstall", "restore"} {
		res := runDoctor(dockerOnly, baseDir, Options{}, true, cmd)
		if res.OK {
			t.Fatalf("non-root %s must fail doctor", cmd)
		}
		if c, found := findCheck(res.Checks, "permission.root"); !found || c.Severity != "error" {
			t.Fatalf("non-root %s must emit permission.root error, got checks=%+v", cmd, res.Checks)
		}
	}

	// 3. Mixed manifest non-root start --workload web ignores systemd entirely (even if systemctl is absent).
	lookPathFn = func(file string) (string, error) {
		if file == "docker" {
			return "/usr/bin/docker", nil
		}
		return "", errors.New("not found")
	}
	writableCalls = 0
	resDockerSlice := runDoctor(mixed, baseDir, Options{Workload: "web"}, true, "start")
	if !resDockerSlice.OK {
		t.Fatalf("mixed manifest --workload web non-root start must pass without systemctl/root, got %+v", resDockerSlice.Checks)
	}
	if writableCalls != 0 {
		t.Fatalf("docker workload selection must not probe /etc/systemd/system writability, calls=%d", writableCalls)
	}

	// 4. Mixed manifest root start/stop/restart --workload worker checks systemctl, NOT /etc/systemd/system writability or docker.
	isRootFn = func() bool { return true }
	lookPathFn = func(file string) (string, error) {
		if file == "systemctl" {
			return "/usr/bin/systemctl", nil
		}
		return "", errors.New("not found")
	}
	dockerInfoFn = func() error { return errors.New("docker down") }
	composeCommandFn = func() []string { return nil }
	for _, cmd := range []string{"start", "stop", "restart"} {
		writableCalls = 0
		res := runDoctor(mixed, baseDir, Options{Workload: "worker"}, true, cmd)
		if !res.OK {
			t.Fatalf("systemd %s must not require /etc/systemd/system writability or docker, got %+v", cmd, res.Checks)
		}
		if writableCalls != 0 {
			t.Fatalf("systemd %s must not check /etc/systemd/system writability, calls=%d", cmd, writableCalls)
		}
		if _, found := findCheck(res.Checks, "systemd.permission"); found {
			t.Fatalf("systemd %s must not emit systemd.permission", cmd)
		}
	}

	// 5. install/uninstall/restore DO check /etc/systemd/system writability and emit error when not writable.
	for _, cmd := range []string{"install", "uninstall", "restore"} {
		writableCalls = 0
		res := runDoctor(mixed, baseDir, Options{Workload: "worker", SkipDockerLoad: true}, true, cmd)
		if res.OK {
			t.Fatalf("systemd %s with read-only /etc/systemd/system must fail", cmd)
		}
		if writableCalls == 0 {
			t.Fatalf("systemd %s must check /etc/systemd/system writability", cmd)
		}
		if c, found := findCheck(res.Checks, "systemd.permission"); !found || c.Severity != "error" {
			t.Fatalf("systemd %s must emit systemd.permission error, got %+v", cmd, res.Checks)
		}
	}

	// 6. Explicit doctor checks /etc/systemd/system writability (warning when !strict, error when strict).
	writableCalls = 0
	resDoctorNonStrict := runDoctor(mixed, baseDir, Options{Workload: "worker", SkipDockerLoad: true}, false, "doctor")
	if writableCalls == 0 {
		t.Fatal("explicit doctor must check /etc/systemd/system writability")
	}
	if c, found := findCheck(resDoctorNonStrict.Checks, "systemd.permission"); !found || c.Severity != "warning" {
		t.Fatalf("non-strict doctor should report systemd.permission warning, got %+v", resDoctorNonStrict.Checks)
	}

	writableCalls = 0
	resDoctorStrict := runDoctor(mixed, baseDir, Options{Workload: "worker", SkipDockerLoad: true}, true, "doctor")
	if resDoctorStrict.OK || writableCalls == 0 {
		t.Fatalf("strict doctor with read-only /etc/systemd/system must fail, res=%+v calls=%d", resDoctorStrict, writableCalls)
	}
	if c, found := findCheck(resDoctorStrict.Checks, "systemd.permission"); !found || c.Severity != "error" {
		t.Fatalf("strict doctor should report systemd.permission error, got %+v", resDoctorStrict.Checks)
	}

	// 7. Unknown workload records workload.select error without exiting.
	resUnknown := runDoctor(mixed, baseDir, Options{Workload: "does-not-exist"}, true, "start")
	if resUnknown.OK {
		t.Fatal("unknown workload must fail doctor")
	}
	if c, found := findCheck(resUnknown.Checks, "workload.select"); !found || c.Severity != "error" {
		t.Fatalf("expected workload.select error, got %+v", resUnknown.Checks)
	}
}

func TestParseOSReleaseIDAndDoctorDetection(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		wantID    string
		certified bool
	}{
		{
			name:      "quoted rhel",
			content:   "NAME=\"Red Hat Enterprise Linux\"\nID=\"rhel\"\nVERSION_ID=\"9.2\"\n",
			wantID:    "rhel",
			certified: true,
		},
		{
			name:      "quoted rocky with CRLF",
			content:   "# comment\r\nID=\"rocky\"\r\nID_LIKE=\"rhel centos fedora\"\r\n",
			wantID:    "rocky",
			certified: true,
		},
		{
			name:      "quoted almalinux mixed case",
			content:   "PRETTY_NAME=\"AlmaLinux 9\"\nID=\"AlmaLinux\"\n",
			wantID:    "almalinux",
			certified: true,
		},
		{
			name:      "single-quoted centos",
			content:   "ID='centos'\n",
			wantID:    "centos",
			certified: true,
		},
		{
			name:      "unquoted ubuntu",
			content:   "NAME=\"Ubuntu\"\nID=ubuntu\n",
			wantID:    "ubuntu",
			certified: true,
		},
		{
			name:      "unquoted debian",
			content:   "ID=debian\n",
			wantID:    "debian",
			certified: true,
		},
		{
			name:      "reject BUILD_ID false positive",
			content:   "NAME=\"Custom Linux\"\nBUILD_ID=ubuntu\nVERSION_ID=\"1.0\"\n",
			wantID:    "",
			certified: false,
		},
		{
			name:      "reject ubuntu-core prefix false positive",
			content:   "NAME=\"Ubuntu Core\"\nID=ubuntu-core\n",
			wantID:    "ubuntu-core",
			certified: false,
		},
		{
			name:      "reject quoted ubuntu-core",
			content:   "ID=\"ubuntu-core\"\n",
			wantID:    "ubuntu-core",
			certified: false,
		},
		{
			name:      "ignore commented ID line",
			content:   "# ID=ubuntu\nID=alpine\n",
			wantID:    "alpine",
			certified: false,
		},
		{
			name:      "ignore ID_LIKE when ID is uncertified",
			content:   "ID_LIKE=debian\nID=kali\n",
			wantID:    "kali",
			certified: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseOSReleaseID(tc.content)
			if got != tc.wantID {
				t.Fatalf("parseOSReleaseID() = %q, want %q", got, tc.wantID)
			}
			if isCertifiedOSReleaseID(got) != tc.certified {
				t.Fatalf("isCertifiedOSReleaseID(%q) = %v, want %v", got, isCertifiedOSReleaseID(got), tc.certified)
			}
		})
	}

	// Verify runDoctor reflects os.family info vs warning accurately.
	stubDoctorHooks(t)
	currentGOOS = func() string { return "linux" }
	isRootFn = func() bool { return false }
	lookPathFn = func(file string) (string, error) { return "", errors.New("not found") }

	readOSReleaseFn = func() ([]byte, error) { return []byte("ID=\"rocky\"\n"), nil }
	resOK := runDoctor(RuntimeManifest{SchemaVersion: "velactl.runtime/v1"}, t.TempDir(), Options{}, false, "doctor")
	if c, found := findCheck(resOK.Checks, "os.family"); !found || c.Severity != "info" {
		t.Fatalf("expected os.family info for ID=\"rocky\", got %+v", resOK.Checks)
	}

	readOSReleaseFn = func() ([]byte, error) { return []byte("BUILD_ID=ubuntu\nID=ubuntu-core\n"), nil }
	resWarn := runDoctor(RuntimeManifest{SchemaVersion: "velactl.runtime/v1"}, t.TempDir(), Options{}, false, "doctor")
	if c, found := findCheck(resWarn.Checks, "os.family"); !found || c.Severity != "warning" {
		t.Fatalf("expected os.family warning for BUILD_ID=ubuntu + ID=ubuntu-core, got %+v", resWarn.Checks)
	}
}

func TestLoadManifestBaseDirResolution(t *testing.T) {
	manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		ProductID:     "lsap",
		Version:       "1.0.0",
		Files:         RuntimeFiles{Compose: "docker-compose.yml"},
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: rendered/velactl-runtime.json -> baseDir is package root (parent of rendered/).
	pkgRendered := t.TempDir()
	renderedPath := filepath.Join(pkgRendered, "rendered", "velactl-runtime.json")
	if err := os.MkdirAll(filepath.Dir(renderedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(renderedPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	_, gotRenderedBase, err := loadManifest(renderedPath)
	if err != nil {
		t.Fatalf("loadManifest(rendered) failed: %v", err)
	}
	if gotRenderedBase != pkgRendered {
		t.Fatalf("rendered manifest baseDir = %q, want %q", gotRenderedBase, pkgRendered)
	}

	// Case 2: ./velactl-runtime.json (not under rendered/) -> baseDir is manifest's own directory, NOT its parent.
	pkgFlat := t.TempDir()
	flatPath := filepath.Join(pkgFlat, "velactl-runtime.json")
	if err := os.WriteFile(flatPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	_, gotFlatBase, err := loadManifest(flatPath)
	if err != nil {
		t.Fatalf("loadManifest(flat) failed: %v", err)
	}
	if gotFlatBase != pkgFlat {
		t.Fatalf("flat manifest baseDir = %q, want %q (must not climb to parent dir)", gotFlatBase, pkgFlat)
	}

	// Case 3: default candidate discovery in cwd for ./velactl-runtime.json.
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	if err := os.Chdir(pkgFlat); err != nil {
		t.Fatal(err)
	}
	_, gotCWDBase, err := loadManifest("")
	if err != nil {
		t.Fatalf("loadManifest(\"\") in flat dir failed: %v", err)
	}
	wantFlatAbs, _ := filepath.Abs(pkgFlat)
	gotCWDAbs, _ := filepath.Abs(gotCWDBase)
	if !strings.EqualFold(gotCWDAbs, wantFlatAbs) {
		t.Fatalf("cwd flat manifest baseDir = %q, want %q", gotCWDAbs, wantFlatAbs)
	}
}

func TestStatusCommandExitCodeAndSingleJSONDocument(t *testing.T) {
	stubDoctorHooks(t)
	currentGOOS = func() string { return "linux" }
	isRootFn = func() bool { return false }
	readOSReleaseFn = func() ([]byte, error) { return []byte("ID=ubuntu\n"), nil }
	lookPathFn = func(file string) (string, error) {
		if file == "docker" {
			return "/usr/bin/docker", nil
		}
		return "", errors.New("not found")
	}
	dockerInfoFn = func() error { return nil }
	composeCommandFn = func() []string { return []string{"docker", "compose"} }

	baseDir := t.TempDir()
	writeTestFiles(t, baseDir, map[string]string{
		"rendered/docker-compose.yml": "services:\n  web:\n    image: nginx\n",
	})
	manifest := RuntimeManifest{
		SchemaVersion: "velactl.runtime/v1",
		BuildID:       "build-99",
		ProductID:     "lsap",
		Version:       "2.1.0",
		InstallDir:    baseDir,
		Files:         RuntimeFiles{Compose: "rendered/docker-compose.yml"},
		Workloads: []RuntimeWorkload{
			{ID: "web", Runtime: "docker", ComposeService: "web"},
		},
	}
	writeTestRuntimeManifest(t, baseDir, manifest)
	manifestPath := filepath.Join(baseDir, "rendered", "velactl-runtime.json")

	// Case 1: unhealthy status (!result.OK) prints single valid JSON document and exits with code 2.
	commandOutputFn = func(name string, args ...string) ([]byte, error) {
		return []byte("compose daemon error"), errors.New("exit status 1")
	}
	var unhealthyBuf bytes.Buffer
	outputWriter = &unhealthyBuf
	exitCode := 0
	exitFn = func(code int) { exitCode = code }
	opts = Options{}

	root := newRootCommand()
	root.SetArgs([]string{"status", "--manifest", manifestPath, "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("status command returned unexpected error: %v", err)
	}
	if exitCode != 2 {
		t.Fatalf("expected status exit code 2 when !result.OK, got %d", exitCode)
	}
	var unhealthy StatusResult
	dec := json.NewDecoder(bytes.NewReader(unhealthyBuf.Bytes()))
	if err := dec.Decode(&unhealthy); err != nil {
		t.Fatalf("unhealthy status --json is not valid JSON: %v\nraw:\n%s", err, unhealthyBuf.String())
	}
	if dec.More() {
		t.Fatalf("unhealthy status --json emitted trailing content:\n%s", unhealthyBuf.String())
	}
	if unhealthy.OK {
		t.Fatalf("expected unhealthy.OK == false, got %+v", unhealthy)
	}

	// Case 2: healthy status (result.OK) prints single valid JSON document and exits 0 (exitFn not called).
	commandOutputFn = func(name string, args ...string) ([]byte, error) {
		return []byte(`[{"Service":"web","State":"running","Status":"Up 10m"}]`), nil
	}
	var healthyBuf bytes.Buffer
	outputWriter = &healthyBuf
	exitCode = 0
	opts = Options{}

	rootOK := newRootCommand()
	rootOK.SetArgs([]string{"status", "--manifest", manifestPath, "--json"})
	if err := rootOK.Execute(); err != nil {
		t.Fatalf("healthy status command returned unexpected error: %v", err)
	}
	if exitCode != 0 {
		t.Fatalf("expected healthy status exit code 0, got %d", exitCode)
	}
	var healthy StatusResult
	decOK := json.NewDecoder(bytes.NewReader(healthyBuf.Bytes()))
	if err := decOK.Decode(&healthy); err != nil {
		t.Fatalf("healthy status --json is not valid JSON: %v\nraw:\n%s", err, healthyBuf.String())
	}
	if decOK.More() {
		t.Fatalf("healthy status --json emitted trailing content:\n%s", healthyBuf.String())
	}
	if !healthy.OK || len(healthy.Workloads) != 1 || healthy.Workloads[0].State != "running" {
		t.Fatalf("unexpected healthy status result: %+v", healthy)
	}
}
