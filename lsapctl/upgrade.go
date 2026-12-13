package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/spf13/cobra"
)

const upgradeSchemaVersion = "lsapctl.upgrade/v1"

var (
	maxArchiveEntries         = 50000
	maxArchiveFileSize  int64 = 512 << 20 // 512 MiB
	maxArchiveTotalSize int64 = 2 << 30   // 2 GiB
)

type UpgradeOptions struct {
	PackagePath    string
	SHA256         string
	InstallDir     string
	BackupDir      string
	BackupData     bool
	AllowDowngrade bool
	Force          bool
	SkipDockerLoad bool
	NoRollback     bool
	DryRun         bool
	Yes            bool
	JSON           bool
	NoElevate      bool
	Verbose        bool
}

type UpgradeResult struct {
	SchemaVersion  string   `json:"schemaVersion"`
	OK             bool     `json:"ok"`
	DryRun         bool     `json:"dryRun"`
	ProductID      string   `json:"productId,omitempty"`
	InstallDir     string   `json:"installDir,omitempty"`
	FromVersion    string   `json:"fromVersion,omitempty"`
	ToVersion      string   `json:"toVersion,omitempty"`
	BackupPath     string   `json:"backupPath,omitempty"`
	PreservedPaths []string `json:"preservedPaths,omitempty"`
	OfflineImages  []string `json:"offlineImages,omitempty"`
	RolledBack     bool     `json:"rolledBack"`
	RollbackError  string   `json:"rollbackError,omitempty"`
	Error          string   `json:"error,omitempty"`
}

// Injectable hooks for deterministic unit testing.
var (
	upgradeLoadImagesFn     = loadOfflineDockerImages
	upgradeStartWorkloadsFn = startWorkloadsForUpgrade
	upgradeHealthCheckFn    = buildStatusResult
	upgradeConfirmFn        = defaultUpgradeConfirm
	upgradeSwitchAndStartFn = defaultUpgradeSwitchAndStart
)

func newUpgradeCommand() *cobra.Command {
	var (
		packagePath    string
		sha256Hex      string
		allowDowngrade bool
		force          bool
		noRollback     bool
	)

	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Upgrade an existing installation in place with automatic rollback",
		RunE: func(cmd *cobra.Command, args []string) error {
			uopts := UpgradeOptions{
				PackagePath:    packagePath,
				SHA256:         sha256Hex,
				InstallDir:     opts.InstallDir,
				BackupDir:      opts.BackupDir,
				BackupData:     opts.BackupData,
				AllowDowngrade: allowDowngrade,
				Force:          force,
				SkipDockerLoad: opts.SkipDockerLoad,
				NoRollback:     noRollback,
				DryRun:         opts.DryRun,
				Yes:            opts.Yes,
				JSON:           opts.JSON,
				NoElevate:      opts.NoElevate,
				Verbose:        opts.Verbose,
			}

			if strings.TrimSpace(uopts.PackagePath) == "" {
				err := errors.New("--package is required")
				if uopts.JSON {
					printUpgradeResult(UpgradeResult{
						SchemaVersion: upgradeSchemaVersion,
						OK:            false,
						DryRun:        uopts.DryRun,
						Error:         err.Error(),
					}, true)
				}
				return err
			}

			stagingDir, cleanup, target, err := resolveUpgradeSource(uopts.PackagePath, uopts.SHA256)
			if err != nil {
				if uopts.JSON {
					printUpgradeResult(UpgradeResult{
						SchemaVersion: upgradeSchemaVersion,
						OK:            false,
						DryRun:        uopts.DryRun,
						Error:         err.Error(),
					}, true)
				}
				return err
			}
			cleanedUp := false
			runCleanup := func() {
				if !cleanedUp {
					cleanedUp = true
					cleanup()
				}
			}
			defer runCleanup()

			if !uopts.DryRun {
				installDirCandidate := strings.TrimSpace(uopts.InstallDir)
				if installDirCandidate == "" {
					installDirCandidate = strings.TrimSpace(target.InstallDir)
				}
				elevateNeeded := shouldElevate("upgrade", target, opts)
				if !elevateNeeded && installDirCandidate != "" {
					if current, curErr := readRuntimeManifestFromDir(installDirCandidate); curErr == nil {
						elevateNeeded = shouldElevate("upgrade", current, opts)
					}
				}
				if elevateNeeded {
					runCleanup()
					return elevate("upgrade", opts)
				}
			}

			result, upgradeErr := executeUpgradeWithSource(uopts, stagingDir, target)
			if upgradeErr != nil {
				if uopts.JSON {
					printUpgradeResult(result, true)
				} else if result.RolledBack || result.RollbackError != "" {
					printUpgradeResult(result, false)
				}
				return upgradeErr
			}
			printUpgradeResult(result, uopts.JSON)
			return nil
		},
	}

	cmd.Flags().StringVar(&packagePath, "package", "", "path to upgrade package (.tar.gz/.tgz archive or extracted directory)")
	cmd.Flags().StringVar(&sha256Hex, "sha256", "", "expected SHA-256 hex digest of the upgrade archive file")
	cmd.Flags().BoolVar(&allowDowngrade, "allow-downgrade", false, "allow upgrading to the same or an older version")
	cmd.Flags().BoolVar(&force, "force", false, "force upgrade even if target version is the same or older")
	cmd.Flags().BoolVar(&noRollback, "no-rollback", false, "disable automatic rollback if upgrade fails")
	return cmd
}

func executeUpgrade(uopts UpgradeOptions) (UpgradeResult, error) {
	result := UpgradeResult{
		SchemaVersion: upgradeSchemaVersion,
		OK:            false,
		DryRun:        uopts.DryRun,
	}
	if strings.TrimSpace(uopts.PackagePath) == "" {
		err := errors.New("--package is required")
		result.Error = err.Error()
		return result, err
	}

	stagingDir, cleanup, target, err := resolveUpgradeSource(uopts.PackagePath, uopts.SHA256)
	if err != nil {
		result.Error = err.Error()
		return result, err
	}
	defer cleanup()

	return executeUpgradeWithSource(uopts, stagingDir, target)
}

func executeUpgradeWithSource(uopts UpgradeOptions, stagingDir string, target RuntimeManifest) (UpgradeResult, error) {
	result := UpgradeResult{
		SchemaVersion: upgradeSchemaVersion,
		OK:            false,
		DryRun:        uopts.DryRun,
		ProductID:     target.ProductID,
		ToVersion:     target.Version,
	}
	fail := func(err error) (UpgradeResult, error) {
		result.OK = false
		result.Error = err.Error()
		return result, err
	}

	// 2. Validate installDir and verify an existing installation is present.
	rawInstallDir := strings.TrimSpace(uopts.InstallDir)
	if rawInstallDir == "" {
		rawInstallDir = strings.TrimSpace(target.InstallDir)
	}
	installAbs, err := validateSafeInstallDir(rawInstallDir)
	if err != nil {
		return fail(err)
	}
	result.InstallDir = installAbs

	stagingAbs, err := filepath.Abs(stagingDir)
	if err != nil {
		return fail(err)
	}
	if pathsOverlap(stagingAbs, installAbs) {
		return fail(fmt.Errorf("upgrade package path %s and install directory %s must not overlap", stagingAbs, installAbs))
	}

	installInfo, err := os.Stat(installAbs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fail(fmt.Errorf("install directory %s does not exist; use 'lsapctl install' for a fresh installation", installAbs))
		}
		return fail(err)
	}
	if !installInfo.IsDir() {
		return fail(fmt.Errorf("install path %s is not a directory", installAbs))
	}

	current, err := readRuntimeManifestFromDir(installAbs)
	if err != nil {
		return fail(fmt.Errorf("no valid existing installation found in %s; use 'lsapctl install' for a fresh installation (%w)", installAbs, err))
	}
	result.FromVersion = current.Version

	// 3. Verify same product (reject cross-product overwrite).
	currentProduct := strings.TrimSpace(current.ProductID)
	targetProduct := strings.TrimSpace(target.ProductID)
	if currentProduct == "" || targetProduct == "" || currentProduct != targetProduct {
		return fail(fmt.Errorf("product mismatch: installed product is %q, upgrade package product is %q; refusing cross-product overwrite", current.ProductID, target.ProductID))
	}

	// 4. Enforce version policy (Scheme A: reject same/downgrade unless --allow-downgrade or --force).
	cmp := compareVersions(current.Version, target.Version)
	if cmp >= 0 && !uopts.AllowDowngrade && !uopts.Force {
		if cmp == 0 {
			return fail(fmt.Errorf("target version %q matches installed version %q (use --allow-downgrade or --force to proceed)", target.Version, current.Version))
		}
		return fail(fmt.Errorf("target version %q is older than installed version %q (downgrade rejected; use --allow-downgrade or --force to proceed)", target.Version, current.Version))
	}

	// 5. Run preflight doctor against the target package.
	targetForDoctor := target
	targetForDoctor.InstallDir = installAbs
	docOpts := Options{
		InstallDir:     installAbs,
		BackupDir:      uopts.BackupDir,
		BackupData:     uopts.BackupData,
		SkipDockerLoad: uopts.SkipDockerLoad,
		DryRun:         uopts.DryRun,
		Yes:            uopts.Yes,
		JSON:           uopts.JSON,
		NoElevate:      uopts.NoElevate,
		Verbose:        uopts.Verbose,
	}
	doctorRes := runDoctor(targetForDoctor, stagingAbs, docOpts, !uopts.DryRun, "upgrade")
	if !doctorRes.OK {
		var errMsgs []string
		for _, c := range doctorRes.Checks {
			if c.Severity == "error" {
				errMsgs = append(errMsgs, fmt.Sprintf("%s: %s", c.ID, c.Message))
			}
		}
		return fail(fmt.Errorf("preflight doctor checks failed: %s", strings.Join(errMsgs, "; ")))
	}

	// 6. Compute merged preservePaths and planned offline images & backup path.
	preservedPaths := mergePreservePaths(current, target)
	result.PreservedPaths = preservedPaths

	if !uopts.SkipDockerLoad {
		for _, comp := range offlineDockerImageComponents(target) {
			if rel := normalizeSafeRelPath(comp.File); rel != "" {
				result.OfflineImages = append(result.OfflineImages, rel)
			} else if comp.ID != "" {
				result.OfflineImages = append(result.OfflineImages, comp.ID)
			}
		}
	}

	backupRoot := defaultBackupRoot(installAbs, uopts.BackupDir)
	backupRootAbs, err := filepath.Abs(backupRoot)
	if err != nil {
		return fail(err)
	}
	if pathsOverlap(backupRootAbs, installAbs) {
		return fail(fmt.Errorf("backup directory %s and install directory %s must not overlap", backupRootAbs, installAbs))
	}
	backupPath := nextUpgradeBackupPath(backupRootAbs, current.Version)
	result.BackupPath = backupPath

	// 7. Dry-run returns complete plan without mutating disk or stopping services.
	if uopts.DryRun {
		result.OK = true
		return result, nil
	}

	// 8. Confirm target unless --yes.
	if !uopts.Yes {
		msg := fmt.Sprintf("Upgrade %s in %s from %s to %s?", target.ProductID, installAbs, current.Version, target.Version)
		confirmed, confirmErr := upgradeConfirmFn(msg)
		if confirmErr != nil {
			return fail(confirmErr)
		}
		if !confirmed {
			return fail(errors.New("upgrade canceled"))
		}
	}

	// 9. Create pre-upgrade backup snapshot.
	if err := os.MkdirAll(backupRootAbs, 0o755); err != nil {
		return fail(fmt.Errorf("failed to create backup root %s: %w", backupRootAbs, err))
	}
	var backupSkipFn func(rel string, info os.FileInfo) bool
	if !uopts.BackupData {
		backupSkipFn = func(rel string, info os.FileInfo) bool {
			return isPreservedRelPath(rel, preservedPaths)
		}
	}
	if err := copyDirFiltered(installAbs, backupPath, backupSkipFn); err != nil {
		return fail(fmt.Errorf("failed to create pre-upgrade backup at %s: %w", backupPath, err))
	}

	// 10. Execute switch, load images, reinstall units, start workloads, and run health check.
	switchErr := upgradeSwitchAndStartFn(current, target, stagingAbs, installAbs, preservedPaths, uopts)
	if switchErr != nil {
		result.OK = false
		result.Error = switchErr.Error()

		// 11. Automatic rollback unless --no-rollback.
		if !uopts.NoRollback {
			restoreOpts := Options{
				InstallDir:     installAbs,
				BackupDir:      uopts.BackupDir,
				BackupData:     uopts.BackupData,
				SkipDockerLoad: uopts.SkipDockerLoad,
				DryRun:         false,
				Yes:            true,
				JSON:           uopts.JSON,
				NoElevate:      true,
				Verbose:        uopts.Verbose,
			}
			if _, rbErr := executeRestore(installAbs, backupPath, restoreOpts); rbErr != nil {
				result.RolledBack = false
				result.RollbackError = rbErr.Error()
			} else if len(current.Workloads) > 0 {
				if restartErr := upgradeStartWorkloadsFn(current, installAbs, restoreOpts); restartErr != nil {
					result.RolledBack = false
					result.RollbackError = fmt.Sprintf("files restored but failed to restart previous workloads: %v", restartErr)
				} else {
					result.RolledBack = true
				}
			} else {
				result.RolledBack = true
			}
		}
		return result, switchErr
	}

	result.OK = true
	return result, nil
}

func defaultUpgradeSwitchAndStart(
	current RuntimeManifest,
	target RuntimeManifest,
	stagingDir string,
	installAbs string,
	preservedPaths []string,
	uopts UpgradeOptions,
) error {
	runOpts := Options{
		InstallDir:     installAbs,
		BackupDir:      uopts.BackupDir,
		BackupData:     uopts.BackupData,
		SkipDockerLoad: uopts.SkipDockerLoad,
		DryRun:         false,
		Yes:            true,
		JSON:           uopts.JSON,
		NoElevate:      true,
		Verbose:        uopts.Verbose,
	}

	// Stop old workloads (best effort).
	if len(current.Workloads) > 0 {
		stopWorkloadBestEffortFn(current, installAbs, runOpts)
	}

	// Record existing preserved paths after stopping workloads so shutdown artifacts are protected.
	existingPreserved := make([]string, 0, len(preservedPaths))
	for _, p := range preservedPaths {
		if pathPresent(filepath.Join(installAbs, filepath.FromSlash(p))) {
			existingPreserved = append(existingPreserved, p)
		}
	}

	// Clean non-preserved files and copy new package contents into installAbs.
	if err := cleanDirExcept(installAbs, "", preservedPaths); err != nil {
		return fmt.Errorf("failed to clean install directory: %w", err)
	}
	if err := copyDirFiltered(stagingDir, installAbs, func(rel string, info os.FileInfo) bool {
		return isPreservedRelPath(rel, existingPreserved)
	}); err != nil {
		return fmt.Errorf("failed to copy upgrade package files: %w", err)
	}

	// Explicitly copy lsapctl binary if present in stagingDir, preserving executable bits atomically.
	stagingBin := filepath.Join(stagingDir, "lsapctl")
	if binInfo, err := os.Stat(stagingBin); err == nil && binInfo.Mode().IsRegular() {
		mode := binInfo.Mode().Perm()
		if mode&0o111 == 0 {
			mode |= 0o755
		}
		if err := copyFileAtomic(stagingBin, filepath.Join(installAbs, "lsapctl"), mode); err != nil {
			return fmt.Errorf("failed to update lsapctl binary: %w", err)
		}
	}

	// Load offline Docker images unless --skip-docker-load.
	if !uopts.SkipDockerLoad && len(offlineDockerImageComponents(target)) > 0 {
		if err := upgradeLoadImagesFn(target, installAbs, runOpts, nil); err != nil {
			return fmt.Errorf("failed to load offline Docker images: %w", err)
		}
	}

	// Reinstall systemd units if target defines systemd workloads.
	if hasRuntime(target, "systemd") {
		if err := reinstallSystemdUnitsFn(target, installAbs, runOpts); err != nil {
			return fmt.Errorf("failed to reinstall systemd units: %w", err)
		}
	}

	// Start target workloads.
	if len(target.Workloads) > 0 {
		if err := upgradeStartWorkloadsFn(target, installAbs, runOpts); err != nil {
			return fmt.Errorf("failed to start upgraded workloads: %w", err)
		}
	}

	// Run post-upgrade health check.
	targetAtInstall := target
	targetAtInstall.InstallDir = installAbs
	status := upgradeHealthCheckFn(targetAtInstall, installAbs, runOpts)
	if !status.OK {
		return errors.New("post-upgrade health check failed")
	}
	for _, ws := range status.Workloads {
		if ws.State != "running" && ws.State != "starting" {
			return fmt.Errorf("post-upgrade workload %q is unhealthy (state=%s detail=%s)", ws.ID, ws.State, ws.Detail)
		}
	}

	return nil
}

func startWorkloadsForUpgrade(manifest RuntimeManifest, baseDir string, opts Options) error {
	if hasWorkloadRuntime(manifest.Workloads, "docker") {
		base := composeCommandFn()
		if base == nil {
			return errors.New("docker compose or docker-compose is required")
		}
		composeFile := resolvePath(baseDir, manifest.Files.Compose)
		args := append(append([]string{}, base[1:]...), "-f", composeFile, "up", "-d")
		if err := runExternalCmdFn(opts, base[0], args...); err != nil {
			return fmt.Errorf("docker compose up failed: %w", err)
		}
	}
	for _, workload := range manifest.Workloads {
		if workload.Runtime == "systemd" && workload.UnitName != "" {
			if err := runExternalCmdFn(opts, "systemctl", "start", workload.UnitName); err != nil {
				return fmt.Errorf("systemctl start %s failed: %w", workload.UnitName, err)
			}
		}
	}
	return nil
}

func defaultUpgradeConfirm(message string) (bool, error) {
	confirm := false
	if err := survey.AskOne(&survey.Confirm{
		Message: message,
		Default: false,
	}, &confirm); err != nil {
		return false, err
	}
	return confirm, nil
}

func resolveUpgradeSource(packagePath string, expectedSHA256 string) (string, func(), RuntimeManifest, error) {
	pkgPath := strings.TrimSpace(packagePath)
	if pkgPath == "" {
		return "", func() {}, RuntimeManifest{}, errors.New("--package is required")
	}
	info, err := os.Stat(pkgPath)
	if err != nil {
		return "", func() {}, RuntimeManifest{}, fmt.Errorf("upgrade package %q is not accessible: %w", pkgPath, err)
	}

	if info.IsDir() {
		if strings.TrimSpace(expectedSHA256) != "" {
			return "", func() {}, RuntimeManifest{}, errors.New("--sha256 is only supported when --package is an archive file, not a directory")
		}
		pkgAbs, err := filepath.Abs(pkgPath)
		if err != nil {
			return "", func() {}, RuntimeManifest{}, err
		}
		rootDir, err := resolveExtractedPackageRoot(pkgAbs)
		if err != nil {
			return "", func() {}, RuntimeManifest{}, err
		}
		manifest, err := readRuntimeManifestFromDir(rootDir)
		if err != nil {
			return "", func() {}, RuntimeManifest{}, err
		}
		return rootDir, func() {}, manifest, nil
	}

	if strings.TrimSpace(expectedSHA256) != "" {
		if err := verifyFileSHA256(pkgPath, expectedSHA256); err != nil {
			return "", func() {}, RuntimeManifest{}, err
		}
	}

	tmpDir, err := os.MkdirTemp("", "lsapctl-upgrade-*")
	if err != nil {
		return "", func() {}, RuntimeManifest{}, fmt.Errorf("failed to create temporary extraction directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }

	rootDir, err := extractUpgradeArchive(pkgPath, tmpDir)
	if err != nil {
		cleanup()
		return "", func() {}, RuntimeManifest{}, err
	}
	manifest, err := readRuntimeManifestFromDir(rootDir)
	if err != nil {
		cleanup()
		return "", func() {}, RuntimeManifest{}, err
	}
	return rootDir, cleanup, manifest, nil
}

func verifyFileSHA256(filePath string, expectedHex string) error {
	expected := strings.ToLower(strings.TrimSpace(expectedHex))
	if len(expected) != 64 {
		return fmt.Errorf("invalid --sha256 digest %q: expected 64 hex characters", expectedHex)
	}
	if _, err := hex.DecodeString(expected); err != nil {
		return fmt.Errorf("invalid --sha256 digest %q: %w", expectedHex, err)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("failed to open package %q for sha256 verification: %w", filePath, err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("failed to hash package %q: %w", filePath, err)
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
		return fmt.Errorf("sha256 mismatch for %s: expected %s, got %s", filePath, expected, actual)
	}
	return nil
}

func extractUpgradeArchive(archivePath string, destDir string) (string, error) {
	lowerName := strings.ToLower(strings.TrimSpace(archivePath))
	if !strings.HasSuffix(lowerName, ".tar.gz") && !strings.HasSuffix(lowerName, ".tgz") {
		return "", fmt.Errorf("unsupported archive format %q: only .tar.gz and .tgz are supported", archivePath)
	}

	destAbs, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(destAbs, 0o755); err != nil {
		return "", err
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return "", fmt.Errorf("failed to open archive %q: %w", archivePath, err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("failed to open gzip stream in %q: %w", archivePath, err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	entryCount := 0
	var totalBytes int64

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("failed reading tar archive %q: %w", archivePath, err)
		}

		// Skip PAX global/extended metadata headers.
		if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}

		entryCount++
		if entryCount > maxArchiveEntries {
			return "", fmt.Errorf("archive exceeds maximum entry count (%d)", maxArchiveEntries)
		}

		cleanRel, targetPath, err := validateTarEntryPath(destAbs, hdr.Name)
		if err != nil {
			return "", err
		}

		if cleanRel == "." {
			if hdr.Typeflag == tar.TypeDir {
				continue
			}
			return "", fmt.Errorf("refusing non-directory entry at archive root: %q", hdr.Name)
		}

		if err := ensureNoSymlinkAncestors(destAbs, cleanRel); err != nil {
			return "", err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := rejectExistingSymlink(targetPath); err != nil {
				return "", err
			}
			mode := os.FileMode(hdr.Mode).Perm()
			if mode == 0 {
				mode = 0o755
			} else {
				mode |= 0o700
			}
			if err := os.MkdirAll(targetPath, mode); err != nil {
				return "", err
			}

		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 {
				return "", fmt.Errorf("refusing tar entry %q with negative size %d", hdr.Name, hdr.Size)
			}
			if hdr.Size > maxArchiveFileSize {
				return "", fmt.Errorf("tar entry %q exceeds per-file size limit (%d bytes)", hdr.Name, maxArchiveFileSize)
			}
			if totalBytes+hdr.Size > maxArchiveTotalSize {
				return "", fmt.Errorf("archive exceeds total extracted size limit (%d bytes)", maxArchiveTotalSize)
			}
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return "", err
			}
			if err := rejectExistingSymlink(targetPath); err != nil {
				return "", err
			}
			mode := os.FileMode(hdr.Mode).Perm()
			if mode == 0 {
				mode = 0o644
			} else {
				mode |= 0o600
			}
			out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return "", err
			}
			written, copyErr := io.Copy(out, io.LimitReader(tr, maxArchiveFileSize+1))
			closeErr := out.Close()
			if copyErr != nil {
				_ = os.Remove(targetPath)
				return "", fmt.Errorf("failed extracting %q: %w", hdr.Name, copyErr)
			}
			if closeErr != nil {
				_ = os.Remove(targetPath)
				return "", fmt.Errorf("failed closing %q: %w", hdr.Name, closeErr)
			}
			if written > maxArchiveFileSize {
				_ = os.Remove(targetPath)
				return "", fmt.Errorf("tar entry %q exceeded per-file size limit (%d bytes)", hdr.Name, maxArchiveFileSize)
			}
			totalBytes += written
			if totalBytes > maxArchiveTotalSize {
				_ = os.Remove(targetPath)
				return "", fmt.Errorf("archive exceeded total extracted size limit (%d bytes)", maxArchiveTotalSize)
			}

		case tar.TypeSymlink:
			if err := validateSymlinkTarget(destAbs, targetPath, hdr.Name, hdr.Linkname); err != nil {
				return "", err
			}
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return "", err
			}
			_ = os.Remove(targetPath)
			if err := os.Symlink(hdr.Linkname, targetPath); err != nil {
				return "", fmt.Errorf("failed creating symlink %q -> %q: %w", hdr.Name, hdr.Linkname, err)
			}

		case tar.TypeLink:
			linkRel, linkSrc, err := validateTarEntryPath(destAbs, hdr.Linkname)
			if err != nil {
				return "", fmt.Errorf("unsafe hardlink target %q for %q: %w", hdr.Linkname, hdr.Name, err)
			}
			if linkRel == "." {
				return "", fmt.Errorf("refusing hardlink %q pointing to archive root", hdr.Name)
			}
			if err := ensureNoSymlinkAncestors(destAbs, linkRel); err != nil {
				return "", err
			}
			if err := rejectExistingSymlink(linkSrc); err != nil {
				return "", err
			}
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return "", err
			}
			_ = os.Remove(targetPath)
			if err := os.Link(linkSrc, targetPath); err != nil {
				return "", fmt.Errorf("failed creating hardlink %q -> %q: %w", hdr.Name, hdr.Linkname, err)
			}

		default:
			return "", fmt.Errorf("refusing unsupported or unsafe tar entry type %q for %q", hdr.Typeflag, hdr.Name)
		}
	}

	return resolveExtractedPackageRoot(destAbs)
}

func validateTarEntryPath(destAbs string, rawName string) (string, string, error) {
	if rawName == "" {
		return "", "", errors.New("refusing empty tar entry path")
	}
	if strings.ContainsRune(rawName, '\x00') {
		return "", "", fmt.Errorf("refusing tar entry path with NUL byte: %q", rawName)
	}
	if strings.Contains(rawName, "\\") {
		return "", "", fmt.Errorf("refusing tar entry path with backslash: %q", rawName)
	}
	if strings.HasPrefix(rawName, "/") || filepath.IsAbs(rawName) || hasWindowsDrivePrefix(rawName) {
		return "", "", fmt.Errorf("refusing absolute tar entry path: %q", rawName)
	}
	for _, seg := range strings.Split(rawName, "/") {
		if seg == ".." {
			return "", "", fmt.Errorf("refusing tar entry path traversal: %q", rawName)
		}
	}

	cleaned := path.Clean(rawName)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", "", fmt.Errorf("refusing tar entry path traversal: %q", rawName)
	}
	if cleaned == "." {
		return ".", destAbs, nil
	}

	targetPath := filepath.Join(destAbs, filepath.FromSlash(cleaned))
	if !isPathWithinBase(destAbs, targetPath) {
		return "", "", fmt.Errorf("tar entry path %q escapes extraction directory", rawName)
	}
	return cleaned, targetPath, nil
}

func validateSymlinkTarget(destAbs string, linkPath string, entryName string, linkTarget string) error {
	if linkTarget == "" {
		return fmt.Errorf("refusing empty symlink target for %q", entryName)
	}
	if strings.ContainsRune(linkTarget, '\x00') || strings.Contains(linkTarget, "\\") {
		return fmt.Errorf("refusing unsafe symlink target %q for %q", linkTarget, entryName)
	}
	if strings.HasPrefix(linkTarget, "/") || filepath.IsAbs(linkTarget) || hasWindowsDrivePrefix(linkTarget) {
		return fmt.Errorf("refusing absolute symlink target %q for %q", linkTarget, entryName)
	}
	seenNonParent := false
	for _, seg := range strings.Split(linkTarget, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			if seenNonParent {
				return fmt.Errorf("refusing symlink target %q with non-leading '..' for %q", linkTarget, entryName)
			}
		} else {
			seenNonParent = true
		}
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(linkPath), filepath.FromSlash(linkTarget)))
	if !isPathWithinBase(destAbs, resolved) {
		return fmt.Errorf("refusing symlink %q -> %q escaping extraction directory", entryName, linkTarget)
	}
	relResolved, err := filepath.Rel(destAbs, resolved)
	if err != nil {
		return fmt.Errorf("refusing symlink %q -> %q: %w", entryName, linkTarget, err)
	}
	relSlash := filepath.ToSlash(relResolved)
	if relSlash == ".." || strings.HasPrefix(relSlash, "../") {
		return fmt.Errorf("refusing symlink %q -> %q escaping extraction directory", entryName, linkTarget)
	}
	if relSlash != "." {
		if err := ensureNoSymlinkAncestors(destAbs, relSlash); err != nil {
			return fmt.Errorf("refusing chained symlink %q -> %q: %w", entryName, linkTarget, err)
		}
	}
	return nil
}

func ensureNoSymlinkAncestors(destAbs string, cleanRel string) error {
	parts := strings.Split(cleanRel, "/")
	cur := destAbs
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "" || parts[i] == "." {
			continue
		}
		cur = filepath.Join(cur, parts[i])
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing extraction through symlink ancestor %q", cur)
		}
	}
	return nil
}

func rejectExistingSymlink(targetPath string) error {
	info, err := os.Lstat(targetPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to overwrite symlink %q", targetPath)
	}
	return nil
}

func hasWindowsDrivePrefix(p string) bool {
	if len(p) < 2 {
		return false
	}
	c := p[0]
	return ((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) && p[1] == ':'
}

func isPathWithinBase(baseAbs string, candidate string) bool {
	cleanBase := filepath.Clean(baseAbs)
	cleanCand := filepath.Clean(candidate)
	if cleanCand == cleanBase {
		return true
	}
	return strings.HasPrefix(cleanCand, cleanBase+string(os.PathSeparator))
}

func pathsOverlap(aAbs string, bAbs string) bool {
	a := filepath.Clean(aAbs)
	b := filepath.Clean(bAbs)
	if a == b {
		return true
	}
	return strings.HasPrefix(a, b+string(os.PathSeparator)) || strings.HasPrefix(b, a+string(os.PathSeparator))
}

func resolveExtractedPackageRoot(destDir string) (string, error) {
	destAbs, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	if hasRuntimeManifestFile(destAbs) {
		return destAbs, nil
	}
	entries, err := os.ReadDir(destAbs)
	if err != nil {
		return "", err
	}
	if len(entries) == 1 && entries[0].IsDir() {
		child := filepath.Join(destAbs, entries[0].Name())
		if hasRuntimeManifestFile(child) {
			return child, nil
		}
	}
	return "", fmt.Errorf("package directory %q does not contain rendered/lsapctl-runtime.json or lsapctl-runtime.json", destAbs)
}

func hasRuntimeManifestFile(dir string) bool {
	for _, candidate := range []string{
		filepath.Join(dir, "rendered", "lsapctl-runtime.json"),
		filepath.Join(dir, "lsapctl-runtime.json"),
	} {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func readRuntimeManifestFromDir(dir string) (RuntimeManifest, error) {
	candidates := []string{
		filepath.Join(dir, "rendered", "lsapctl-runtime.json"),
		filepath.Join(dir, "lsapctl-runtime.json"),
	}
	var lastErr error
	for _, candidate := range candidates {
		content, err := os.ReadFile(candidate)
		if err != nil {
			lastErr = err
			continue
		}
		var manifest RuntimeManifest
		if err := json.Unmarshal(content, &manifest); err != nil {
			return RuntimeManifest{}, fmt.Errorf("invalid runtime manifest %s: %w", candidate, err)
		}
		if manifest.SchemaVersion != "lsapctl.runtime/v1" {
			return RuntimeManifest{}, fmt.Errorf("unsupported runtime manifest schemaVersion %q in %s", manifest.SchemaVersion, candidate)
		}
		return manifest, nil
	}
	return RuntimeManifest{}, fmt.Errorf("runtime manifest not found in %s: %w", dir, lastErr)
}

type parsedSemVer struct {
	major      uint64
	minor      uint64
	patch      uint64
	prerelease []string
}

func parseSemVer(raw string) (parsedSemVer, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return parsedSemVer{}, false
	}
	if s[0] == 'v' || s[0] == 'V' {
		s = s[1:]
	}
	if s == "" {
		return parsedSemVer{}, false
	}
	// Strip build metadata (+...) per SemVer 2.0.0.
	if plusIdx := strings.IndexByte(s, '+'); plusIdx >= 0 {
		if plusIdx == len(s)-1 {
			return parsedSemVer{}, false
		}
		s = s[:plusIdx]
	}

	var preParts []string
	if dashIdx := strings.IndexByte(s, '-'); dashIdx >= 0 {
		pre := s[dashIdx+1:]
		if pre == "" {
			return parsedSemVer{}, false
		}
		preParts = strings.Split(pre, ".")
		for _, p := range preParts {
			if p == "" {
				return parsedSemVer{}, false
			}
		}
		s = s[:dashIdx]
	}

	core := strings.Split(s, ".")
	if len(core) != 3 {
		return parsedSemVer{}, false
	}
	vals := make([]uint64, 3)
	for i, part := range core {
		if !isASCIIDigits(part) {
			return parsedSemVer{}, false
		}
		v, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return parsedSemVer{}, false
		}
		vals[i] = v
	}
	return parsedSemVer{
		major:      vals[0],
		minor:      vals[1],
		patch:      vals[2],
		prerelease: preParts,
	}, true
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func compareUint64(a, b uint64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func compareNumericStrings(a, b string) int {
	// Strip leading zeros for numeric comparison.
	aTrim := strings.TrimLeft(a, "0")
	bTrim := strings.TrimLeft(b, "0")
	if len(aTrim) != len(bTrim) {
		if len(aTrim) < len(bTrim) {
			return -1
		}
		return 1
	}
	return strings.Compare(aTrim, bTrim)
}

// compareVersions compares current against target:
// returns -1 if current < target (upgrade), 0 if equal, +1 if current > target (downgrade).
func compareVersions(current, target string) int {
	curTrim := strings.TrimSpace(current)
	tgtTrim := strings.TrimSpace(target)
	if curTrim == tgtTrim {
		return 0
	}

	cv, curOK := parseSemVer(curTrim)
	tv, tgtOK := parseSemVer(tgtTrim)
	if curOK && tgtOK {
		if d := compareUint64(cv.major, tv.major); d != 0 {
			return d
		}
		if d := compareUint64(cv.minor, tv.minor); d != 0 {
			return d
		}
		if d := compareUint64(cv.patch, tv.patch); d != 0 {
			return d
		}
		// SemVer precedence: release > prerelease.
		if len(cv.prerelease) == 0 && len(tv.prerelease) == 0 {
			return 0
		}
		if len(cv.prerelease) == 0 {
			return 1
		}
		if len(tv.prerelease) == 0 {
			return -1
		}
		limit := len(cv.prerelease)
		if len(tv.prerelease) < limit {
			limit = len(tv.prerelease)
		}
		for i := 0; i < limit; i++ {
			a := cv.prerelease[i]
			b := tv.prerelease[i]
			if a == b {
				continue
			}
			aNum := isASCIIDigits(a)
			bNum := isASCIIDigits(b)
			switch {
			case aNum && bNum:
				if d := compareNumericStrings(a, b); d != 0 {
					return d
				}
			case aNum && !bNum:
				return -1
			case !aNum && bNum:
				return 1
			default:
				return strings.Compare(a, b)
			}
		}
		if len(cv.prerelease) < len(tv.prerelease) {
			return -1
		}
		if len(cv.prerelease) > len(tv.prerelease) {
			return 1
		}
		return 0
	}

	return strings.Compare(curTrim, tgtTrim)
}

func sanitizePathToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	cleaned := strings.Trim(b.String(), ".-")
	if cleaned == "" {
		return "unknown"
	}
	return cleaned
}

func nextUpgradeBackupPath(backupRootAbs string, fromVersion string) string {
	baseName := fmt.Sprintf("%s-upgrade-from-%s", nowFn().Format("20060102-150405"), sanitizePathToken(fromVersion))
	candidate := filepath.Join(backupRootAbs, baseName)
	if !pathPresent(candidate) {
		return candidate
	}
	for i := 1; i <= 999; i++ {
		next := filepath.Join(backupRootAbs, fmt.Sprintf("%s-%d", baseName, i))
		if !pathPresent(next) {
			return next
		}
	}
	return candidate
}

func copyFileAtomic(source string, target string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()

	tmpFile, err := os.CreateTemp(filepath.Dir(target), ".lsapctl-bin-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmpFile, in); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}

func printUpgradeResult(result UpgradeResult, asJSON bool) {
	if asJSON {
		enc := json.NewEncoder(outputWriter)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
		return
	}
	if result.DryRun {
		fmt.Fprintf(outputWriter, "%s dry-run upgrade %s (%s -> %s) in %s\n",
			styleInfo.Render("DRY-RUN"), result.ProductID, result.FromVersion, result.ToVersion, result.InstallDir)
		if result.BackupPath != "" {
			fmt.Fprintf(outputWriter, "  would create pre-upgrade backup: %s\n", result.BackupPath)
		}
		if len(result.PreservedPaths) > 0 {
			fmt.Fprintf(outputWriter, "  would preserve runtime paths: %s\n", strings.Join(result.PreservedPaths, ", "))
		}
		if len(result.OfflineImages) > 0 {
			fmt.Fprintf(outputWriter, "  would load offline images: %s\n", strings.Join(result.OfflineImages, ", "))
		}
		return
	}
	if result.OK {
		fmt.Fprintf(outputWriter, "%s upgraded %s (%s -> %s) in %s\n",
			styleOK.Render("OK"), result.ProductID, result.FromVersion, result.ToVersion, result.InstallDir)
		if result.BackupPath != "" {
			fmt.Fprintf(outputWriter, "  pre-upgrade backup saved at: %s\n", result.BackupPath)
		}
		if len(result.PreservedPaths) > 0 {
			fmt.Fprintf(outputWriter, "  preserved runtime paths: %s\n", strings.Join(result.PreservedPaths, ", "))
		}
		return
	}
	fmt.Fprintf(outputWriter, "%s upgrade %s (%s -> %s) failed: %s\n",
		styleError.Render("ERROR"), result.ProductID, result.FromVersion, result.ToVersion, result.Error)
	if result.RolledBack {
		fmt.Fprintf(outputWriter, "  %s automatically rolled back to %s from %s\n",
			styleWarn.Render("ROLLED BACK"), result.FromVersion, result.BackupPath)
	} else if result.RollbackError != "" {
		fmt.Fprintf(outputWriter, "  %s automatic rollback failed: %s\n",
			styleError.Render("ROLLBACK ERROR"), result.RollbackError)
	}
}
