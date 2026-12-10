package main

import (
	"bytes"
	"encoding/json"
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
	if err := os.WriteFile(filepath.Join(rendered, "lsapctl-runtime.json"), data, 0o644); err != nil {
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
		SchemaVersion: "lsapctl.runtime/v1",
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
	if decoded.SchemaVersion != "lsapctl.status/v1" || decoded.ProductID != "lsap" || len(decoded.Workloads) != 2 {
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
	backupRoot := filepath.Join(root, ".lsapctl-backups")

	// Current installed v2.0.0
	currentManifest := RuntimeManifest{
		SchemaVersion: "lsapctl.runtime/v1",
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
		SchemaVersion: "lsapctl.runtime/v1",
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
	writeTestRuntimeManifest(t, nested, RuntimeManifest{SchemaVersion: "lsapctl.runtime/v1", ProductID: "lsap", Version: "1.0.0"})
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
		SchemaVersion: "lsapctl.runtime/v1",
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
		SchemaVersion: "lsapctl.runtime/v1",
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
		SchemaVersion: "lsapctl.runtime/v1",
		Components: []RuntimeComponent{
			{ID: "evil", Type: "docker-image", File: "../escape.tar"},
		},
	}
	if err := loadOfflineDockerImages(badManifest, baseDir, Options{Yes: true}, nil); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected traversal rejection, got err=%v", err)
	}
}
