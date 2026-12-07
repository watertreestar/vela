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
