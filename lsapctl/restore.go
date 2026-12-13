package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AlecAivazis/survey/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/spf13/cobra"
)

type WorkloadStatus struct {
	ID      string `json:"id"`
	Runtime string `json:"runtime"`
	Target  string `json:"target"`
	State   string `json:"state"`
	Detail  string `json:"detail,omitempty"`
}

type StatusResult struct {
	SchemaVersion string           `json:"schemaVersion"`
	OK            bool             `json:"ok"`
	ProductID     string           `json:"productId"`
	Version       string           `json:"version"`
	BuildID       string           `json:"buildId,omitempty"`
	InstallDir    string           `json:"installDir"`
	Doctor        DoctorResult     `json:"doctor"`
	Workloads     []WorkloadStatus `json:"workloads"`
}

type BackupEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	ProductID string `json:"productId,omitempty"`
	Version   string `json:"version,omitempty"`
	BuildID   string `json:"buildId,omitempty"`
	ModTime   string `json:"modTime"`
}

type RestoreResult struct {
	SchemaVersion    string   `json:"schemaVersion"`
	OK               bool     `json:"ok"`
	RestoredFrom     string   `json:"restoredFrom"`
	InstallDir       string   `json:"installDir"`
	PreRestoreBackup string   `json:"preRestoreBackup,omitempty"`
	PreservedPaths   []string `json:"preservedPaths,omitempty"`
	DryRun           bool     `json:"dryRun"`
}

// Injectable runtime hooks for deterministic unit testing.
var (
	commandOutputFn = func(name string, args ...string) ([]byte, error) {
		return execCommand(name, args...).CombinedOutput()
	}
	stopWorkloadBestEffortFn = stopWorkloadsBestEffort
	reinstallSystemdUnitsFn  = reinstallSystemdUnits
	outputWriter   io.Writer = os.Stdout
	nowFn                    = time.Now
)

func buildStatusResult(manifest RuntimeManifest, baseDir string, opts Options) StatusResult {
	doctor := runDoctor(manifest, baseDir, opts, false, "status")
	workloads := filterWorkloads(manifest, opts.Workload)
	statuses := make([]WorkloadStatus, 0, len(workloads))
	allHealthy := doctor.OK
	for _, workload := range workloads {
		ws := inspectWorkloadStatus(manifest, baseDir, workload, opts)
		statuses = append(statuses, ws)
		if ws.State == "failed" || ws.State == "error" {
			allHealthy = false
		}
	}
	return StatusResult{
		SchemaVersion: "lsapctl.status/v1",
		OK:            allHealthy,
		ProductID:     manifest.ProductID,
		Version:       manifest.Version,
		BuildID:       manifest.BuildID,
		InstallDir:    manifest.InstallDir,
		Doctor:        doctor,
		Workloads:     statuses,
	}
}

func inspectWorkloadStatus(manifest RuntimeManifest, baseDir string, workload RuntimeWorkload, opts Options) WorkloadStatus {
	ws := WorkloadStatus{
		ID:      workload.ID,
		Runtime: workload.Runtime,
		Target:  workloadTarget(workload),
		State:   "unknown",
	}
	if opts.DryRun {
		ws.State = "dry-run"
		ws.Detail = "skipped external probe in dry-run mode"
		return ws
	}
	switch workload.Runtime {
	case "systemd":
		out, err := commandOutputFn("systemctl", "is-active", workload.UnitName)
		raw := strings.TrimSpace(string(out))
		ws.Detail = raw
		switch raw {
		case "active":
			ws.State = "running"
		case "inactive", "deactivating":
			ws.State = "stopped"
		case "failed":
			ws.State = "failed"
		case "activating", "reloading":
			ws.State = "starting"
		default:
			if err != nil && raw == "" {
				ws.State = "error"
				ws.Detail = err.Error()
			} else if raw != "" {
				ws.State = raw
			}
		}
	case "docker":
		base := composeCommandFn()
		if base == nil {
			ws.State = "error"
			ws.Detail = "docker compose is not available"
			return ws
		}
		composeFile := resolvePath(baseDir, manifest.Files.Compose)
		args := append(append([]string{}, base[1:]...), "-f", composeFile, "ps", "--format", "json")
		if workload.ComposeService != "" {
			args = append(args, workload.ComposeService)
		}
		out, err := commandOutputFn(base[0], args...)
		raw := strings.TrimSpace(string(out))
		if err != nil {
			ws.State = "error"
			if raw != "" {
				ws.Detail = raw
			} else {
				ws.Detail = err.Error()
			}
			return ws
		}
		state, detail := parseComposePSJSON(raw, workload.ComposeService)
		ws.State = state
		ws.Detail = detail
	}
	return ws
}

func parseComposePSJSON(raw string, service string) (string, string) {
	if raw == "" || raw == "[]" {
		return "stopped", "no containers running"
	}
	type containerRow struct {
		Service string `json:"Service"`
		Name    string `json:"Name"`
		State   string `json:"State"`
		Status  string `json:"Status"`
	}
	var rows []containerRow
	if strings.HasPrefix(raw, "[") {
		if err := json.Unmarshal([]byte(raw), &rows); err != nil {
			return "unknown", raw
		}
	} else {
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var row containerRow
			if err := json.Unmarshal([]byte(line), &row); err == nil {
				rows = append(rows, row)
			}
		}
	}
	if len(rows) == 0 {
		return "stopped", "no containers found"
	}
	chosen := rows[0]
	if service != "" {
		for _, row := range rows {
			if row.Service == service {
				chosen = row
				break
			}
		}
	}
	state := strings.ToLower(strings.TrimSpace(chosen.State))
	switch state {
	case "running":
		return "running", chosen.Status
	case "exited", "dead", "created":
		return "stopped", chosen.Status
	case "restarting":
		return "starting", chosen.Status
	case "":
		return "unknown", chosen.Status
	default:
		return state, chosen.Status
	}
}

func printStatus(result StatusResult, asJSON bool) {
	if asJSON {
		enc := json.NewEncoder(outputWriter)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
		return
	}
	printDoctor(result.Doctor, false)
	rows := [][]string{}
	for _, ws := range result.Workloads {
		rows = append(rows, []string{ws.ID, ws.Runtime, ws.Target, ws.State, ws.Detail})
	}
	fmt.Fprintln(outputWriter, styleHeading.Render("Workloads"))
	if len(rows) > 0 {
		fmt.Fprintln(outputWriter, table.New().
			Border(lipgloss.NormalBorder()).
			Headers("ID", "Runtime", "Target", "State", "Detail").
			Rows(rows...).
			Render())
	} else {
		fmt.Fprintln(outputWriter, "No workloads configured.")
	}
}

func newRestoreCommand() *cobra.Command {
	var backupPath string
	var listOnly bool
	cmd := &cobra.Command{
		Use:   "restore",
		Short: "Restore an installation from a previous lsapctl backup",
		RunE: func(cmd *cobra.Command, args []string) error {
			var manifest RuntimeManifest
			var err error
			if opts.Manifest != "" || !listOnly {
				manifest, _, err = loadManifest(opts.Manifest)
				if err != nil && opts.InstallDir == "" {
					return err
				}
			}
			if opts.InstallDir != "" {
				manifest.InstallDir = opts.InstallDir
			}
			if manifest.InstallDir == "" {
				manifest.InstallDir = "/opt/lsap"
			}
			if !listOnly && shouldElevate("restore", manifest, opts) {
				return elevate("restore", opts)
			}
			if listOnly {
				entries, listErr := listBackups(manifest.InstallDir, opts.BackupDir)
				if listErr != nil {
					return listErr
				}
				printBackupList(entries, opts.JSON)
				return nil
			}
			result, restoreErr := executeRestore(manifest.InstallDir, backupPath, opts)
			if restoreErr != nil {
				return restoreErr
			}
			printRestoreResult(result, opts.JSON)
			return nil
		},
	}
	cmd.Flags().StringVar(&backupPath, "backup", "", "path to backup directory to restore (defaults to latest valid backup)")
	cmd.Flags().BoolVar(&listOnly, "list", false, "list available backups without modifying the installation")
	return cmd
}

func defaultBackupRoot(installDir string, override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	return filepath.Join(filepath.Dir(filepath.Clean(installDir)), ".lsapctl-backups")
}

func validateSafeInstallDir(installDir string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(installDir))
	if cleaned == "" || cleaned == "." || cleaned == string(filepath.Separator) {
		return "", fmt.Errorf("refusing to operate on unsafe install directory %q", installDir)
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return "", err
	}
	if filepath.Dir(abs) == abs {
		return "", fmt.Errorf("refusing to operate on filesystem root %q", abs)
	}
	return abs, nil
}

func readBackupManifest(backupDir string) (RuntimeManifest, error) {
	candidates := []string{
		filepath.Join(backupDir, "rendered", "lsapctl-runtime.json"),
		filepath.Join(backupDir, "lsapctl-runtime.json"),
	}
	var content []byte
	var err error
	for _, candidate := range candidates {
		content, err = os.ReadFile(candidate)
		if err == nil {
			break
		}
	}
	if err != nil {
		return RuntimeManifest{}, fmt.Errorf("backup %q is missing rendered/lsapctl-runtime.json: %w", backupDir, err)
	}
	var manifest RuntimeManifest
	if err := json.Unmarshal(content, &manifest); err != nil {
		return RuntimeManifest{}, fmt.Errorf("backup %q has invalid runtime manifest: %w", backupDir, err)
	}
	if manifest.SchemaVersion != "lsapctl.runtime/v1" {
		return RuntimeManifest{}, fmt.Errorf("backup %q has unsupported schemaVersion %q", backupDir, manifest.SchemaVersion)
	}
	return manifest, nil
}

func listBackups(installDir string, backupDirOverride string) ([]BackupEntry, error) {
	installAbs, err := validateSafeInstallDir(installDir)
	if err != nil {
		return nil, err
	}
	root := defaultBackupRoot(installAbs, backupDirOverride)
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return []BackupEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	prefix := filepath.Base(installAbs) + "-"
	out := []BackupEntry{}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		full := filepath.Join(root, entry.Name())
		manifest, err := readBackupManifest(full)
		if err != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupEntry{
			Name:      entry.Name(),
			Path:      full,
			ProductID: manifest.ProductID,
			Version:   manifest.Version,
			BuildID:   manifest.BuildID,
			ModTime:   info.ModTime().UTC().Format(time.RFC3339),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ModTime != out[j].ModTime {
			return out[i].ModTime > out[j].ModTime
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

func executeRestore(installDir string, requestedBackup string, opts Options) (RestoreResult, error) {
	installAbs, err := validateSafeInstallDir(installDir)
	if err != nil {
		return RestoreResult{}, err
	}
	source := strings.TrimSpace(requestedBackup)
	if source == "" {
		backups, listErr := listBackups(installAbs, opts.BackupDir)
		if listErr != nil {
			return RestoreResult{}, listErr
		}
		if len(backups) == 0 {
			return RestoreResult{}, fmt.Errorf("no valid backups found for %s in %s", installAbs, defaultBackupRoot(installAbs, opts.BackupDir))
		}
		source = backups[0].Path
	}
	sourceAbs, err := filepath.Abs(source)
	if err != nil {
		return RestoreResult{}, err
	}
	info, err := os.Stat(sourceAbs)
	if err != nil || !info.IsDir() {
		return RestoreResult{}, fmt.Errorf("backup directory does not exist: %s", sourceAbs)
	}
	if sourceAbs == installAbs ||
		strings.HasPrefix(sourceAbs, installAbs+string(os.PathSeparator)) ||
		strings.HasPrefix(installAbs, sourceAbs+string(os.PathSeparator)) {
		return RestoreResult{}, fmt.Errorf("backup path %s and install directory %s must not overlap", sourceAbs, installAbs)
	}
	restoredManifest, err := readBackupManifest(sourceAbs)
	if err != nil {
		return RestoreResult{}, err
	}

	if !opts.DryRun && !opts.Yes {
		confirm := false
		if err := survey.AskOne(&survey.Confirm{
			Message: fmt.Sprintf("Stop workloads and restore %s from %s?", installAbs, sourceAbs),
			Default: false,
		}, &confirm); err != nil {
			return RestoreResult{}, err
		}
		if !confirm {
			return RestoreResult{}, errors.New("restore canceled")
		}
	}

	root := defaultBackupRoot(installAbs, opts.BackupDir)
	safetyPath := filepath.Join(root, filepath.Base(installAbs)+"-pre-restore-"+nowFn().Format("20060102-150405"))
	result := RestoreResult{
		SchemaVersion: "lsapctl.restore/v1",
		OK:            true,
		RestoredFrom:  sourceAbs,
		InstallDir:    installAbs,
		DryRun:        opts.DryRun,
	}

	currentManifest, currentManifestErr := readBackupManifest(installAbs)
	hasCurrentManifest := currentManifestErr == nil
	preserved := resolveRestorePreservedPaths(installAbs, sourceAbs, currentManifest, hasCurrentManifest, restoredManifest)
	if len(preserved) > 0 {
		result.PreservedPaths = preserved
	}

	hasExisting, err := dirExistsNotEmpty(installAbs)
	if err != nil {
		return RestoreResult{}, err
	}
	if hasExisting {
		result.PreRestoreBackup = safetyPath
	}
	if opts.DryRun {
		return result, nil
	}

	// 1. Stop currently active workloads (best effort so restore proceeds even if already stopped).
	if hasCurrentManifest && len(currentManifest.Workloads) > 0 {
		stopWorkloadBestEffortFn(currentManifest, installAbs, opts)
	}

	// 2. Create pre-restore safety backup before modifying target directory.
	if hasExisting {
		if err := copyDir(installAbs, safetyPath); err != nil {
			return RestoreResult{}, fmt.Errorf("failed to create pre-restore safety backup: %w", err)
		}
	}

	// Recompute preserved runtime paths after stopping workloads in case shutdown wrote logs or state.
	preserved = resolveRestorePreservedPaths(installAbs, sourceAbs, currentManifest, hasCurrentManifest, restoredManifest)
	result.PreservedPaths = preserved

	// 3. Clear target directory entries (keeping the directory itself and preserved runtime paths absent from the backup)
	// and copy backup into place.
	if err := os.MkdirAll(installAbs, 0o755); err != nil {
		return RestoreResult{}, err
	}
	if err := cleanDirExcept(installAbs, "", preserved); err != nil {
		return RestoreResult{}, err
	}
	if err := copyDirFiltered(sourceAbs, installAbs, func(rel string, info os.FileInfo) bool {
		return isPreservedRelPath(rel, preserved)
	}); err != nil {
		return RestoreResult{}, fmt.Errorf("failed to copy backup into %s (pre-restore backup preserved at %s): %w", installAbs, safetyPath, err)
	}

	// 4. Re-install systemd units if present in the restored manifest.
	if hasRuntime(restoredManifest, "systemd") {
		if err := reinstallSystemdUnitsFn(restoredManifest, installAbs, opts); err != nil {
			return RestoreResult{}, err
		}
	}

	return result, nil
}

func pathPresent(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func mergePreservePaths(manifests ...RuntimeManifest) []string {
	out := make([]string, 0, len(defaultPreservePaths))
	seen := map[string]bool{}
	for _, manifest := range manifests {
		for _, p := range effectivePreservePaths(manifest) {
			key := strings.ToLower(p)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, p)
		}
	}
	return out
}

func resolveRestorePreservedPaths(installAbs string, sourceAbs string, currentManifest RuntimeManifest, hasCurrentManifest bool, restoredManifest RuntimeManifest) []string {
	var candidates []string
	if hasCurrentManifest {
		candidates = mergePreservePaths(currentManifest, restoredManifest)
	} else {
		candidates = mergePreservePaths(restoredManifest)
	}
	var preserved []string
	for _, p := range candidates {
		if pathPresent(filepath.Join(sourceAbs, filepath.FromSlash(p))) {
			continue
		}
		if !pathPresent(filepath.Join(installAbs, filepath.FromSlash(p))) {
			continue
		}
		preserved = append(preserved, p)
	}
	return preserved
}

func isAncestorOfPreservedRelPath(rel string, preservePaths []string) bool {
	norm := filepath.ToSlash(filepath.Clean(rel))
	if norm == "." || norm == "" {
		return false
	}
	prefix := norm + "/"
	for _, p := range preservePaths {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func cleanDirExcept(rootDir string, relDir string, preservePaths []string) error {
	targetDir := rootDir
	if relDir != "" {
		targetDir = filepath.Join(rootDir, filepath.FromSlash(relDir))
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		entryRel := entry.Name()
		if relDir != "" {
			entryRel = relDir + "/" + entry.Name()
		}
		if isPreservedRelPath(entryRel, preservePaths) {
			continue
		}
		if isAncestorOfPreservedRelPath(entryRel, preservePaths) && entry.IsDir() {
			if err := cleanDirExcept(rootDir, entryRel, preservePaths); err != nil {
				return err
			}
			continue
		}
		if err := os.RemoveAll(filepath.Join(targetDir, entry.Name())); err != nil {
			return fmt.Errorf("failed to clean %s before restore: %w", entryRel, err)
		}
	}
	return nil
}

func stopWorkloadsBestEffort(manifest RuntimeManifest, baseDir string, opts Options) {
	for _, workload := range manifest.Workloads {
		if workload.Runtime == "systemd" && workload.UnitName != "" {
			_, _ = commandOutputFn("systemctl", "stop", workload.UnitName)
		}
	}
	if hasRuntime(manifest, "docker") {
		if base := composeCommandFn(); base != nil {
			composeFile := resolvePath(baseDir, manifest.Files.Compose)
			if pathExists(composeFile) {
				args := append(append([]string{}, base[1:]...), "-f", composeFile, "down")
				_, _ = commandOutputFn(base[0], args...)
			}
		}
	}
}

func reinstallSystemdUnits(manifest RuntimeManifest, baseDir string, opts Options) error {
	for _, workload := range manifest.Workloads {
		if workload.Runtime != "systemd" || workload.UnitName == "" {
			continue
		}
		source := filepath.Join(resolvePath(baseDir, manifest.Files.SystemdDir), workload.UnitName)
		content, err := os.ReadFile(source)
		if err != nil {
			return fmt.Errorf("failed to read restored systemd unit %s: %w", source, err)
		}
		target := filepath.Join("/etc/systemd/system", workload.UnitName)
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return fmt.Errorf("failed to install restored systemd unit %s: %w", target, err)
		}
	}
	if out, err := commandOutputFn("systemctl", "daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	for _, workload := range manifest.Workloads {
		if workload.Runtime == "systemd" && workload.UnitName != "" {
			if out, err := commandOutputFn("systemctl", "enable", workload.UnitName); err != nil {
				return fmt.Errorf("systemctl enable %s failed: %s (%w)", workload.UnitName, strings.TrimSpace(string(out)), err)
			}
		}
	}
	return nil
}

func printBackupList(entries []BackupEntry, asJSON bool) {
	if asJSON {
		enc := json.NewEncoder(outputWriter)
		enc.SetIndent("", "  ")
		_ = enc.Encode(entries)
		return
	}
	if len(entries) == 0 {
		fmt.Fprintln(outputWriter, "No backups found.")
		return
	}
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, []string{entry.Name, entry.Version, entry.ModTime, entry.Path})
	}
	fmt.Fprintln(outputWriter, table.New().
		Border(lipgloss.NormalBorder()).
		Headers("Backup", "Version", "Modified (UTC)", "Path").
		Rows(rows...).
		Render())
}

func printRestoreResult(result RestoreResult, asJSON bool) {
	if asJSON {
		enc := json.NewEncoder(outputWriter)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
		return
	}
	if result.DryRun {
		fmt.Fprintf(outputWriter, "%s dry-run restore %s <- %s\n", styleInfo.Render("DRY-RUN"), result.InstallDir, result.RestoredFrom)
		if result.PreRestoreBackup != "" {
			fmt.Fprintf(outputWriter, "  would create pre-restore safety backup: %s\n", result.PreRestoreBackup)
		}
		if len(result.PreservedPaths) > 0 {
			fmt.Fprintf(outputWriter, "  would preserve runtime paths: %s\n", strings.Join(result.PreservedPaths, ", "))
		}
		return
	}
	fmt.Fprintf(outputWriter, "%s restored %s from %s\n", styleOK.Render("OK"), result.InstallDir, result.RestoredFrom)
	if result.PreRestoreBackup != "" {
		fmt.Fprintf(outputWriter, "  pre-restore safety backup saved at: %s\n", result.PreRestoreBackup)
	}
	if len(result.PreservedPaths) > 0 {
		fmt.Fprintf(outputWriter, "  preserved runtime paths: %s\n", strings.Join(result.PreservedPaths, ", "))
	}
}
