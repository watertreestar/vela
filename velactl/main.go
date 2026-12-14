package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/AlecAivazis/survey/v2"
	"github.com/briandowns/spinner"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/spf13/cobra"
)

type RuntimeManifest struct {
	SchemaVersion string             `json:"schemaVersion"`
	BuildID       string             `json:"buildId"`
	ProductID     string             `json:"productId"`
	Version       string             `json:"version"`
	InstallDir    string             `json:"installDir"`
	Files         RuntimeFiles       `json:"files"`
	PreservePaths []string           `json:"preservePaths,omitempty"`
	Components    []RuntimeComponent `json:"components,omitempty"`
	Workloads     []RuntimeWorkload  `json:"workloads"`
}

type RuntimeComponent struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	Version      string `json:"version,omitempty"`
	TargetPath   string `json:"targetPath,omitempty"`
	File         string `json:"file,omitempty"`
	Extract      bool   `json:"extract,omitempty"`
	Extracted    bool   `json:"extracted,omitempty"`
	ExtractedDir string `json:"extractedDir,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
}

type RuntimeFiles struct {
	Compose    string `json:"compose"`
	SystemdDir string `json:"systemdDir"`
	Config     string `json:"config"`
	BuildLock  string `json:"buildLock"`
	Workloads  string `json:"workloads"`
}

type RuntimeWorkload struct {
	ID             string `json:"id"`
	Runtime        string `json:"runtime"`
	Component      string `json:"component"`
	Module         string `json:"module"`
	ComposeService string `json:"composeService"`
	UnitName       string `json:"unitName"`
}

type Options struct {
	Manifest    string
	Workload    string
	JSON        bool
	Yes         bool
	NoElevate   bool
	DryRun      bool
	Verbose     bool
	InstallDir     string
	BackupDir      string
	NoBackup       bool
	BackupData     bool
	SkipDockerLoad bool
	Interactive    bool
}

type Check struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type DoctorResult struct {
	OK     bool    `json:"ok"`
	Checks []Check `json:"checks"`
}

var opts Options
var (
	currentGOOS      = func() string { return runtime.GOOS }
	isRootFn         = isRoot
	readOSReleaseFn  = func() ([]byte, error) { return os.ReadFile("/etc/os-release") }
	lookPathFn       = exec.LookPath
	isWritableFn     = isWritable
	dockerInfoFn     = func() error { return execCommand("docker", "info").Run() }
	composeCommandFn = composeCommand
	exitFn           = os.Exit
)
var (
	styleOK      = lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Bold(true)
	styleWarn    = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)
	styleError   = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	styleInfo    = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true)
	styleHeading = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("63"))
)

func main() {
	root := newRootCommand()
	if err := root.Execute(); err != nil {
		exitError(err)
	}
}

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "velactl",
		Short: "Manage LSAP package workloads",
		Long:  "velactl installs, starts, stops, restarts, checks, and uninstalls Docker and systemd workloads from velactl-runtime.json.",
		Example: strings.TrimSpace(`
./velactl doctor
./velactl install --interactive
./velactl restart --workload location-worker
./velactl status --json
./velactl install --yes
./velactl completion bash | sudo tee /etc/bash_completion.d/velactl >/dev/null
`),
		SilenceUsage: true,
	}

	root.PersistentFlags().StringVar(&opts.Manifest, "manifest", "", "runtime manifest path")
	root.PersistentFlags().StringVar(&opts.Workload, "workload", "", "operate on one workload id")
	root.PersistentFlags().BoolVar(&opts.JSON, "json", false, "print JSON output where supported")
	root.PersistentFlags().BoolVar(&opts.Yes, "yes", false, "assume yes for prompts")
	root.PersistentFlags().BoolVar(&opts.NoElevate, "no-elevate", false, "do not re-exec through sudo")
	root.PersistentFlags().BoolVar(&opts.DryRun, "dry-run", false, "print actions without executing commands")
	root.PersistentFlags().BoolVar(&opts.Verbose, "verbose", false, "print command details")
	root.PersistentFlags().StringVar(&opts.InstallDir, "install-dir", "", "override target install directory")
	root.PersistentFlags().StringVar(&opts.BackupDir, "backup-dir", "", "directory used for install backups")
	root.PersistentFlags().BoolVar(&opts.NoBackup, "no-backup", false, "skip backup before install")
	root.PersistentFlags().BoolVar(&opts.BackupData, "backup-data", false, "include preserved runtime data directories in pre-install backup")
	root.PersistentFlags().BoolVar(&opts.SkipDockerLoad, "skip-docker-load", false, "skip loading offline Docker image tarballs during install")
	root.PersistentFlags().BoolVar(&opts.Interactive, "interactive", false, "prompt for install options")

	root.AddCommand(command("doctor", "Check OS, permissions, systemd, Docker, files, and conflicts", func(manifest RuntimeManifest, baseDir string) {
		result := runDoctor(manifest, baseDir, opts, false, "doctor")
		printDoctor(result, opts.JSON)
		if !result.OK {
			exitFn(2)
		}
	}))
	root.AddCommand(command("install", "Install systemd units and prepare Docker workloads", func(manifest RuntimeManifest, baseDir string) {
		manifest = resolveInstallOptions(manifest, opts)
		requireDoctor(manifest, baseDir, opts, true, "install")
		runInstall(manifest, baseDir, opts)
	}))
	root.AddCommand(command("start", "Start Docker and systemd workloads", func(manifest RuntimeManifest, baseDir string) {
		requireDoctor(manifest, baseDir, opts, true, "start")
		runStart(manifest, baseDir, opts)
	}))
	root.AddCommand(command("stop", "Stop Docker and systemd workloads", func(manifest RuntimeManifest, baseDir string) {
		requireDoctor(manifest, baseDir, opts, true, "stop")
		runStop(manifest, baseDir, opts)
	}))
	root.AddCommand(command("restart", "Restart Docker and systemd workloads", func(manifest RuntimeManifest, baseDir string) {
		requireDoctor(manifest, baseDir, opts, true, "restart")
		runStop(manifest, baseDir, opts)
		runStart(manifest, baseDir, opts)
	}))
	root.AddCommand(command("status", "Show workload status", func(manifest RuntimeManifest, baseDir string) {
		result := buildStatusResult(manifest, baseDir, opts)
		printStatus(result, opts.JSON)
		if !result.OK {
			exitFn(2)
		}
	}))
	root.AddCommand(newRestoreCommand())
	root.AddCommand(newUpgradeCommand())
	root.AddCommand(command("uninstall", "Stop and remove installed systemd units", func(manifest RuntimeManifest, baseDir string) {
		requireDoctor(manifest, baseDir, opts, true, "uninstall")
		runUninstall(manifest, baseDir, opts)
	}))

	return root
}

func command(name string, short string, run func(RuntimeManifest, string)) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: short,
		RunE: func(cmd *cobra.Command, args []string) error {
			manifest, baseDir, err := loadManifest(opts.Manifest)
			if err != nil {
				return err
			}
			if opts.InstallDir != "" {
				manifest.InstallDir = opts.InstallDir
			}
			if shouldElevate(name, manifest, opts) {
				return elevate(name, opts)
			}
			run(manifest, baseDir)
			return nil
		},
	}
}

func loadManifest(path string) (RuntimeManifest, string, error) {
	candidates := []string{}
	if path != "" {
		candidates = append(candidates, path)
	} else {
		candidates = append(candidates,
			"rendered/velactl-runtime.json",
			"velactl-runtime.json",
			"/opt/lsap/rendered/velactl-runtime.json",
		)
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
			return RuntimeManifest{}, "", err
		}
		if manifest.SchemaVersion != "velactl.runtime/v1" {
			return RuntimeManifest{}, "", fmt.Errorf("unsupported runtime manifest schema %q", manifest.SchemaVersion)
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			return RuntimeManifest{}, "", err
		}
		manifestDir := filepath.Dir(abs)
		if filepath.Base(manifestDir) == "rendered" {
			return manifest, filepath.Dir(manifestDir), nil
		}
		return manifest, manifestDir, nil
	}
	return RuntimeManifest{}, "", fmt.Errorf("runtime manifest not found: %w", lastErr)
}

func parseOSReleaseID(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "ID=") {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(line, "ID="))
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		return strings.ToLower(strings.TrimSpace(val))
	}
	return ""
}

func isCertifiedOSReleaseID(id string) bool {
	switch id {
	case "centos", "rhel", "rocky", "almalinux", "ubuntu", "debian":
		return true
	default:
		return false
	}
}

func runDoctor(manifest RuntimeManifest, baseDir string, opts Options, strict bool, commandName string) DoctorResult {
	checks := []Check{}
	add := func(id, severity, message string) {
		checks = append(checks, Check{ID: id, Severity: severity, Message: message})
	}

	if currentGOOS() != "linux" {
		add("os.linux", "error", "velactl currently supports Linux runtime management")
	}
	if content, err := readOSReleaseFn(); err == nil {
		if !isCertifiedOSReleaseID(parseOSReleaseID(string(content))) {
			add("os.family", "warning", "Linux distribution is not explicitly certified")
		} else {
			add("os.family", "info", "Linux distribution detected")
		}
	} else {
		add("os.release", "warning", "/etc/os-release is not readable")
	}

	if strict && needsRootForCommand(commandName, manifest, opts) && !isRootFn() {
		add("permission.root", "error", "this command requires root privileges")
	}
	if manifest.InstallDir != "" {
		parent := filepath.Dir(manifest.InstallDir)
		if !pathExists(parent) {
			if strict && isRootFn() {
				add("path.install_parent", "info", "install directory parent will be created: "+parent)
			} else {
				add("path.install_parent", "error", "install directory parent does not exist: "+parent)
			}
		}
	}

	selectedWorkloads, selectErr := selectWorkloads(manifest, opts.Workload)
	if selectErr != nil {
		add("workload.select", "error", selectErr.Error())
	}

	if hasWorkloadRuntime(selectedWorkloads, "systemd") {
		if _, err := lookPathFn("systemctl"); err != nil {
			add("systemd.systemctl", "error", "systemctl is required for systemd workloads")
		}
		if checksSystemdWritability(commandName) && !isWritableFn("/etc/systemd/system") {
			severity := "error"
			if !strict {
				severity = "warning"
			}
			add("systemd.permission", severity, "/etc/systemd/system is not writable")
		}
		systemdDir := resolvePath(baseDir, manifest.Files.SystemdDir)
		if systemdDir == "" || !pathExists(systemdDir) {
			add("systemd.units", "error", "systemd unit directory is missing")
		}
	}

	if hasWorkloadRuntime(selectedWorkloads, "docker") {
		if _, err := lookPathFn("docker"); err != nil {
			add("docker.cli", "error", "docker CLI is required for docker workloads")
		}
		if composeCommandFn() == nil {
			add("docker.compose", "error", "docker compose plugin or docker-compose is required")
		}
		if err := dockerInfoFn(); err != nil {
			add("docker.daemon", "error", "Docker daemon is not reachable; if this is a permission error, run with sudo or add the user to the docker group")
		}
		compose := resolvePath(baseDir, manifest.Files.Compose)
		if compose == "" || !pathExists(compose) {
			add("docker.compose_file", "error", "docker compose file is missing")
		}
	} else if !opts.SkipDockerLoad && len(offlineDockerImageComponents(manifest)) > 0 && (commandName == "install" || commandName == "upgrade" || commandName == "doctor" || commandName == "") {
		if _, err := lookPathFn("docker"); err != nil {
			add("docker.cli", "error", "docker CLI is required to load offline image tarballs (or pass --skip-docker-load)")
		} else if err := dockerInfoFn(); err != nil {
			add("docker.daemon", "error", "Docker daemon is not reachable for offline image load")
		}
	}

	if _, err := lookPathFn("getenforce"); err == nil {
		output, _ := exec.Command("getenforce").Output()
		if strings.TrimSpace(string(output)) == "Enforcing" {
			add("selinux.mode", "warning", "SELinux is enforcing; verify bind mount labels")
		}
	}
	if _, err := lookPathFn("firewall-cmd"); err == nil {
		add("firewalld.present", "info", "firewalld is installed; verify required ports")
	}

	for _, workload := range selectedWorkloads {
		if workload.Runtime == "systemd" && workload.UnitName != "" && pathExists(filepath.Join("/etc/systemd/system", workload.UnitName)) && strict {
			add("systemd.conflict."+workload.ID, "warning", "systemd unit already exists: "+workload.UnitName)
		}
	}

	ok := true
	for _, check := range checks {
		if check.Severity == "error" {
			ok = false
			break
		}
	}
	return DoctorResult{OK: ok, Checks: checks}
}

func requireDoctor(manifest RuntimeManifest, baseDir string, opts Options, strict bool, commandName string) {
	result := runDoctor(manifest, baseDir, opts, strict, commandName)
	if opts.Verbose || !result.OK {
		printDoctor(result, opts.JSON)
	}
	if !result.OK {
		exitFn(2)
	}
}

func printDoctor(result DoctorResult, asJSON bool) {
	if asJSON {
		_ = json.NewEncoder(os.Stdout).Encode(result)
		return
	}
	if result.OK {
		fmt.Println(styleOK.Render("OK") + " environment checks passed")
	}
	rows := [][]string{}
	for _, check := range result.Checks {
		rows = append(rows, []string{severityLabel(check.Severity), check.ID, check.Message})
	}
	if len(rows) > 0 {
		fmt.Println(table.New().
			Border(lipgloss.NormalBorder()).
			Headers("Severity", "Check", "Message").
			Rows(rows...).
			Render())
	}
}

func runInstall(manifest RuntimeManifest, baseDir string, opts Options) {
	confirmInstallTarget(manifest, opts)
	if !opts.NoBackup {
		backupInstall(manifest, opts)
	}
	workloads := filterWorkloads(manifest, opts.Workload)
	offlineImages := offlineDockerImageComponents(manifest)
	extraSteps := 2
	if !opts.SkipDockerLoad {
		extraSteps += len(offlineImages)
	}
	progress := newProgress(len(workloads) + extraSteps)
	if manifest.InstallDir != "" {
		progress.Step("sync package files to " + manifest.InstallDir)
		syncInstallDir(baseDir, manifest.InstallDir, effectivePreservePaths(manifest), opts)
		baseDir = manifest.InstallDir
	}
	if err := loadOfflineDockerImages(manifest, baseDir, opts, progress); err != nil {
		exitError(err)
	}
	hasSystemd := false
	for _, workload := range workloads {
		if workload.Runtime != "systemd" {
			continue
		}
		hasSystemd = true
		unitName := workload.UnitName
		source := filepath.Join(resolvePath(baseDir, manifest.Files.SystemdDir), unitName)
		target := filepath.Join("/etc/systemd/system", unitName)
		progress.Step("install systemd unit " + unitName)
		runCopy(source, target, opts)
	}
	if hasSystemd {
		progress.Step("reload systemd")
		runCmd(opts, "systemctl", "daemon-reload")
		for _, workload := range workloads {
			if workload.Runtime == "systemd" {
				runCmd(opts, "systemctl", "enable", workload.UnitName)
			}
		}
	}
	fmt.Println(styleOK.Render("install completed"))
}

var defaultPreservePaths = []string{"data", "logs"}

var runExternalCmdFn = func(opts Options, name string, args ...string) error {
	if opts.Verbose || opts.DryRun {
		fmt.Println("+", name, strings.Join(args, " "))
	}
	if opts.DryRun {
		return nil
	}
	spin := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	spin.Suffix = " " + name + " " + strings.Join(args, " ")
	if !opts.Verbose {
		spin.Start()
		defer spin.Stop()
	}
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func effectivePreservePaths(manifest RuntimeManifest) []string {
	raw := manifest.PreservePaths
	if len(raw) == 0 {
		raw = defaultPreservePaths
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		clean := normalizeSafeRelPath(item)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
	}
	return out
}

func normalizeSafeRelPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "\\") || strings.Contains(trimmed, "\\") {
		return ""
	}
	trimmed = strings.TrimSuffix(trimmed, "/")
	cleaned := filepath.ToSlash(filepath.Clean(trimmed))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return ""
	}
	return cleaned
}

func isPreservedRelPath(rel string, preservePaths []string) bool {
	norm := filepath.ToSlash(filepath.Clean(rel))
	if norm == "." || norm == "" {
		return false
	}
	for _, p := range preservePaths {
		if norm == p || strings.HasPrefix(norm, p+"/") {
			return true
		}
	}
	return false
}

func offlineDockerImageComponents(manifest RuntimeManifest) []RuntimeComponent {
	var out []RuntimeComponent
	for _, comp := range manifest.Components {
		if strings.EqualFold(strings.TrimSpace(comp.Type), "docker-image") && !comp.Extract && !comp.Extracted && strings.TrimSpace(comp.File) != "" {
			out = append(out, comp)
		}
	}
	return out
}

func loadOfflineDockerImages(manifest RuntimeManifest, baseDir string, opts Options, progress *progress) error {
	images := offlineDockerImageComponents(manifest)
	if len(images) == 0 {
		return nil
	}
	if opts.SkipDockerLoad {
		fmt.Println(styleInfo.Render("skip"), fmt.Sprintf("skipping docker load for %d offline image(s) (--skip-docker-load)", len(images)))
		return nil
	}
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return err
	}
	for _, comp := range images {
		rel := normalizeSafeRelPath(comp.File)
		if rel == "" {
			return fmt.Errorf("unsafe offline docker image path for component %q: %q", comp.ID, comp.File)
		}
		full := filepath.Join(baseAbs, filepath.FromSlash(rel))
		if !strings.HasPrefix(full, baseAbs+string(os.PathSeparator)) {
			return fmt.Errorf("offline docker image path escapes base dir for component %q: %q", comp.ID, comp.File)
		}
		if !opts.DryRun && !pathExists(full) {
			return fmt.Errorf("offline docker image file not found for component %q: %s", comp.ID, full)
		}
		if progress != nil {
			progress.Step("load offline docker image " + comp.ID)
		}
		if err := runExternalCmdFn(opts, "docker", "load", "-i", full); err != nil {
			return fmt.Errorf("docker load failed for component %q (%s): %w", comp.ID, rel, err)
		}
	}
	return nil
}

func syncInstallDir(source string, target string, preservePaths []string, opts Options) {
	sourceAbs, _ := filepath.Abs(source)
	targetAbs, _ := filepath.Abs(target)
	if sourceAbs == targetAbs {
		return
	}
	if strings.HasPrefix(targetAbs, sourceAbs+string(os.PathSeparator)) {
		exitError(fmt.Errorf("install directory cannot be inside package source directory: %s", targetAbs))
	}
	existingPreserved := make([]string, 0, len(preservePaths))
	for _, p := range preservePaths {
		if pathExists(filepath.Join(targetAbs, filepath.FromSlash(p))) {
			existingPreserved = append(existingPreserved, p)
		}
	}
	if opts.Verbose || opts.DryRun {
		fmt.Printf("+ sync %s %s\n", sourceAbs, targetAbs)
	}
	for _, p := range existingPreserved {
		fmt.Println(styleInfo.Render("preserve"), filepath.Join(targetAbs, filepath.FromSlash(p)))
	}
	if opts.DryRun {
		return
	}
	if err := copyDirFiltered(sourceAbs, targetAbs, func(rel string, info os.FileInfo) bool {
		return isPreservedRelPath(rel, existingPreserved)
	}); err != nil {
		exitError(err)
	}
}

func runStart(manifest RuntimeManifest, baseDir string, opts Options) {
	workloads := filterWorkloads(manifest, opts.Workload)
	progress := newProgress(len(workloads))
	if hasWorkloadRuntime(workloads, "docker") {
		progress.Step("start docker compose workloads")
		args := []string{"up", "-d"}
		if opts.Workload != "" {
			for _, workload := range workloads {
				if workload.Runtime == "docker" && workload.ComposeService != "" {
					args = append(args, workload.ComposeService)
				}
			}
		}
		runCompose(opts, resolvePath(baseDir, manifest.Files.Compose), args...)
	}
	for _, workload := range workloads {
		if workload.Runtime == "systemd" {
			progress.Step("start " + workload.UnitName)
			runCmd(opts, "systemctl", "start", workload.UnitName)
		}
	}
}

func runStop(manifest RuntimeManifest, baseDir string, opts Options) {
	workloads := filterWorkloads(manifest, opts.Workload)
	progress := newProgress(len(workloads))
	for _, workload := range workloads {
		if workload.Runtime == "systemd" {
			progress.Step("stop " + workload.UnitName)
			runCmd(opts, "systemctl", "stop", workload.UnitName)
		}
	}
	if hasWorkloadRuntime(workloads, "docker") {
		progress.Step("stop docker compose workloads")
		if opts.Workload != "" {
			for _, workload := range workloads {
				if workload.Runtime == "docker" && workload.ComposeService != "" {
					runCompose(opts, resolvePath(baseDir, manifest.Files.Compose), "stop", workload.ComposeService)
				}
			}
		} else {
			runCompose(opts, resolvePath(baseDir, manifest.Files.Compose), "down")
		}
	}
}

func runUninstall(manifest RuntimeManifest, baseDir string, opts Options) {
	workloads := filterWorkloads(manifest, opts.Workload)
	runStop(manifest, baseDir, opts)
	progress := newProgress(len(workloads) + 1)
	hasSystemd := false
	for _, workload := range workloads {
		if workload.Runtime != "systemd" {
			continue
		}
		hasSystemd = true
		progress.Step("disable and remove " + workload.UnitName)
		runCmd(opts, "systemctl", "disable", workload.UnitName)
		runRemove(filepath.Join("/etc/systemd/system", workload.UnitName), opts)
	}
	if hasSystemd {
		progress.Step("reload systemd")
		runCmd(opts, "systemctl", "daemon-reload")
	}
}

type progress struct {
	total int
	done  int
}

func newProgress(total int) *progress {
	if total <= 0 {
		total = 1
	}
	return &progress{total: total}
}

func (p *progress) Step(message string) {
	p.done++
	if p.done > p.total {
		p.total = p.done
	}
	fmt.Printf("%s %s\n", styleInfo.Render(fmt.Sprintf("[%d/%d]", p.done, p.total)), message)
}

func needsRootForCommand(commandName string, manifest RuntimeManifest, opts Options) bool {
	switch commandName {
	case "install", "uninstall", "restore":
		return true
	case "start", "stop", "restart", "upgrade":
		selected, err := selectWorkloads(manifest, opts.Workload)
		if err != nil {
			return false
		}
		return hasWorkloadRuntime(selected, "systemd")
	default:
		return false
	}
}

func checksSystemdWritability(commandName string) bool {
	switch commandName {
	case "install", "uninstall", "restore", "upgrade", "doctor":
		return true
	default:
		return false
	}
}

func shouldElevate(commandName string, manifest RuntimeManifest, opts Options) bool {
	if opts.NoElevate || isRootFn() || currentGOOS() != "linux" {
		return false
	}
	return needsRootForCommand(commandName, manifest, opts)
}

func elevate(commandName string, opts Options) error {
	if _, err := exec.LookPath("sudo"); err != nil {
		return fmt.Errorf("%s requires root privileges; sudo is not available, please run as root", commandName)
	}
	if !opts.Yes {
		confirm := true
		if err := survey.AskOne(&survey.Confirm{
			Message: fmt.Sprintf("%s requires root privileges. Re-run with sudo?", commandName),
			Default: true,
		}, &confirm); err != nil {
			return err
		}
		if !confirm {
			return fmt.Errorf("%s requires root privileges; run again with sudo or use --yes to allow automatic elevation", commandName)
		}
	}
	args := append([]string{os.Args[0]}, os.Args[1:]...)
	cmd := exec.Command("sudo", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func selectWorkloads(manifest RuntimeManifest, workloadID string) ([]RuntimeWorkload, error) {
	if workloadID == "" {
		return manifest.Workloads, nil
	}
	for _, workload := range manifest.Workloads {
		if workload.ID == workloadID || workload.UnitName == workloadID || workload.ComposeService == workloadID {
			return []RuntimeWorkload{workload}, nil
		}
	}
	return nil, fmt.Errorf("workload %q not found", workloadID)
}

func filterWorkloads(manifest RuntimeManifest, id string) []RuntimeWorkload {
	workloads, err := selectWorkloads(manifest, id)
	if err != nil {
		exitError(err)
		return nil
	}
	return workloads
}

func hasRuntime(manifest RuntimeManifest, runtimeName string) bool {
	return hasWorkloadRuntime(manifest.Workloads, runtimeName)
}

func hasWorkloadRuntime(workloads []RuntimeWorkload, runtimeName string) bool {
	for _, workload := range workloads {
		if workload.Runtime == runtimeName {
			return true
		}
	}
	return false
}

func composeCommand() []string {
	if _, err := exec.LookPath("docker"); err == nil {
		if exec.Command("docker", "compose", "version").Run() == nil {
			return []string{"docker", "compose"}
		}
	}
	if _, err := exec.LookPath("docker-compose"); err == nil {
		return []string{"docker-compose"}
	}
	return nil
}

func runCompose(opts Options, composeFile string, args ...string) {
	base := composeCommand()
	if base == nil {
		exitError(errors.New("docker compose or docker-compose is required"))
	}
	fullArgs := append(base[1:], "-f", composeFile)
	fullArgs = append(fullArgs, args...)
	runCmd(opts, base[0], fullArgs...)
}

func runCmd(opts Options, name string, args ...string) {
	if err := runExternalCmdFn(opts, name, args...); err != nil {
		exitError(err)
	}
}

func resolveInstallOptions(manifest RuntimeManifest, opts Options) RuntimeManifest {
	if opts.InstallDir != "" {
		manifest.InstallDir = opts.InstallDir
		return manifest
	}
	value := manifest.InstallDir
	if value == "" {
		value = "/opt/lsap"
	}
	if !opts.Yes {
		prompt := &survey.Input{
			Message: "Install directory:",
			Default: value,
		}
		if err := survey.AskOne(prompt, &value); err != nil {
			exitError(err)
		}
	}
	manifest.InstallDir = value
	return manifest
}

func confirmInstallTarget(manifest RuntimeManifest, opts Options) {
	if manifest.InstallDir == "" {
		exitError(errors.New("install directory is required"))
	}
	if opts.DryRun {
		fmt.Println(styleInfo.Render("install dir"), manifest.InstallDir)
		return
	}
	notEmpty, err := dirExistsNotEmpty(manifest.InstallDir)
	if err != nil {
		exitError(err)
	}
	if !notEmpty {
		return
	}
	if opts.Yes {
		fmt.Println(styleWarn.Render("warning"), "install directory exists and is not empty:", manifest.InstallDir)
		return
	}
	confirm := false
	if err := survey.AskOne(&survey.Confirm{
		Message: fmt.Sprintf("Install directory %s exists and is not empty. Continue?", manifest.InstallDir),
		Default: false,
	}, &confirm); err != nil {
		exitError(err)
	}
	if !confirm {
		exitError(errors.New("install canceled"))
	}
}

func backupInstall(manifest RuntimeManifest, opts Options) {
	if manifest.InstallDir == "" || !pathExists(manifest.InstallDir) {
		return
	}
	if opts.Interactive && !opts.Yes {
		confirm := true
		if err := survey.AskOne(&survey.Confirm{
			Message: fmt.Sprintf("Backup existing install directory %s?", manifest.InstallDir),
			Default: true,
		}, &confirm); err != nil {
			exitError(err)
		}
		if !confirm {
			return
		}
	}
	root := opts.BackupDir
	if root == "" {
		root = filepath.Join(filepath.Dir(manifest.InstallDir), ".velactl-backups")
	}
	target := filepath.Join(root, filepath.Base(manifest.InstallDir)+"-"+time.Now().Format("20060102-150405"))
	preserved := effectivePreservePaths(manifest)
	if !opts.BackupData && len(preserved) > 0 {
		fmt.Println(styleInfo.Render("backup"), manifest.InstallDir, "->", target, fmt.Sprintf("(skipping preserved: %s; use --backup-data to include)", strings.Join(preserved, ", ")))
	} else {
		fmt.Println(styleInfo.Render("backup"), manifest.InstallDir, "->", target)
	}
	if opts.DryRun {
		return
	}
	skipFn := func(rel string, info os.FileInfo) bool {
		if opts.BackupData {
			return false
		}
		return isPreservedRelPath(rel, preserved)
	}
	if err := copyDirFiltered(manifest.InstallDir, target, skipFn); err != nil {
		exitError(err)
	}
}

func copyDir(source string, target string) error {
	return copyDirFiltered(source, target, nil)
}

func copyDirFiltered(source string, target string, skipFn func(rel string, info os.FileInfo) bool) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", source)
	}
	return filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative != "." && skipFn != nil && skipFn(relative, info) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		destination := filepath.Join(target, relative)
		if info.IsDir() {
			return os.MkdirAll(destination, info.Mode())
		}
		return copyFile(path, destination, info.Mode())
	})
}

func copyFile(source string, target string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func severityLabel(severity string) string {
	switch severity {
	case "error":
		return styleError.Render("ERROR")
	case "warning":
		return styleWarn.Render("WARN")
	case "info":
		return styleInfo.Render("INFO")
	default:
		return severity
	}
}

func workloadTarget(workload RuntimeWorkload) string {
	if workload.Runtime == "systemd" {
		return workload.UnitName
	}
	if workload.Runtime == "docker" {
		return workload.ComposeService
	}
	return ""
}

func runCopy(source string, target string, opts Options) {
	if opts.Verbose || opts.DryRun {
		fmt.Printf("+ copy %s %s\n", source, target)
	}
	if opts.DryRun {
		return
	}
	content, err := os.ReadFile(source)
	if err != nil {
		exitError(err)
	}
	if err := os.WriteFile(target, content, 0o644); err != nil {
		exitError(err)
	}
}

func runRemove(target string, opts Options) {
	if opts.Verbose || opts.DryRun {
		fmt.Println("+ remove", target)
	}
	if opts.DryRun {
		return
	}
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		exitError(err)
	}
}

func execCommand(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

func resolvePath(baseDir string, value string) string {
	if value == "" {
		return ""
	}
	if filepath.IsAbs(value) {
		return value
	}
	return filepath.Join(baseDir, value)
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dirExistsNotEmpty(path string) (bool, error) {
	entries, err := os.ReadDir(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return len(entries) > 0, nil
}

func isWritable(path string) bool {
	test := filepath.Join(path, ".velactl-write-test-"+strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(test, []byte("test"), 0o600); err != nil {
		return false
	}
	_ = os.Remove(test)
	return true
}

func exitError(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
