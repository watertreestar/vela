package nomad

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	nomadapi "github.com/hashicorp/nomad/api"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
)

type Scheduler interface {
	Submit(build domain.Build, product domain.Product, executionCapability string) (jobID string, log string, err error)
	Inspect(jobID string) (JobStatus, error)
	Stop(jobID string) error
	CleanupJobVariable(jobID string) error
}

type SecretBuildResolver interface {
	ResolveBuild(build domain.Build) (map[string]string, error)
}

type secretEnvPrefixProvider interface {
	SecretEnvPrefix() string
}

type AuthStateProvider interface {
	AuthEnabled() bool
	AuthRunnerToken() string
}

type SchedulerDeps struct {
	SecretResolver SecretBuildResolver
	AuthProvider   AuthStateProvider
}

type JobStatus struct {
	State       string
	Description string
}

const (
	JobStateUnknown         = "unknown"
	JobStatePending         = "pending"
	JobStateRunning         = "running"
	JobStateComplete        = "complete"
	JobStateFailed          = "failed"
	defaultBuildSecretsFile = "vela-build-secrets.json"
	defaultRunnerTokenFile  = "vela-runner-auth"
	defaultLinuxRunnerUID   = 10001
	defaultLinuxRunnerGID   = 10001
)

type NomadScheduler struct {
	cfg            config.Config
	client         *nomadapi.Client
	secretResolver SecretBuildResolver
	authProvider   AuthStateProvider
}

func NewScheduler(cfg config.Config) (Scheduler, error) {
	return NewSchedulerWithDeps(cfg, SchedulerDeps{})
}

func NewSchedulerWithDeps(cfg config.Config, deps SchedulerDeps) (Scheduler, error) {
	if cfg.DryRun {
		return DryRunScheduler{cfg: cfg}, nil
	}
	authEnabled := cfg.AuthEnabled
	runnerToken := cfg.AuthRunnerToken
	if deps.AuthProvider != nil {
		authEnabled = deps.AuthProvider.AuthEnabled()
		runnerToken = deps.AuthProvider.AuthRunnerToken()
	}
	if authEnabled && strings.TrimSpace(runnerToken) == "" {
		return nil, fmt.Errorf("AUTH_RUNNER_TOKEN is required when AUTH_ENABLED=true and DRY_RUN=false")
	}
	if authEnabled && strings.TrimSpace(cfg.RunnerExecutionHMACKey) == "" {
		return nil, fmt.Errorf("RUNNER_EXECUTION_HMAC_KEY is required when AUTH_ENABLED=true and DRY_RUN=false")
	}
	if authEnabled && !safeTokenFileName(cfg.RunnerAuthTokenFile) {
		return nil, fmt.Errorf("PACKAGING_API_TOKEN_FILE must be a safe relative file name")
	}
	if strings.TrimSpace(cfg.RunnerAuthTokenFile) != "" && !safeTokenFileName(cfg.RunnerAuthTokenFile) {
		return nil, fmt.Errorf("PACKAGING_API_TOKEN_FILE must be a safe relative file name")
	}

	nomadConfig := nomadapi.DefaultConfig()
	nomadConfig.Address = cfg.NomadAddr
	nomadConfig.Region = cfg.NomadRegion
	nomadConfig.Namespace = cfg.NomadNamespace
	nomadConfig.SecretID = cfg.NomadToken
	client, err := nomadapi.NewClient(nomadConfig)
	if err != nil {
		return nil, err
	}
	return NomadScheduler{
		cfg:            cfg,
		client:         client,
		secretResolver: deps.SecretResolver,
		authProvider:   deps.AuthProvider,
	}, nil
}

func (s NomadScheduler) authEnabled() bool {
	if s.authProvider != nil {
		return s.authProvider.AuthEnabled()
	}
	return s.cfg.AuthEnabled
}

func (s NomadScheduler) authRunnerToken() string {
	if s.authProvider != nil {
		return s.authProvider.AuthRunnerToken()
	}
	return s.cfg.AuthRunnerToken
}

func (s NomadScheduler) secretEnvPrefix() string {
	if provider, ok := s.secretResolver.(secretEnvPrefixProvider); ok {
		if prefix := provider.SecretEnvPrefix(); prefix != "" {
			return prefix
		}
	}
	return s.cfg.SecretEnvPrefix
}

func (s NomadScheduler) runnerAuthTokenFile() string {
	if trimmed := strings.TrimSpace(s.cfg.RunnerAuthTokenFile); trimmed != "" {
		return trimmed
	}
	return defaultRunnerTokenFile
}

func (s NomadScheduler) resolveBuildSecrets(build domain.Build) (map[string]string, error) {
	if s.secretResolver != nil {
		return s.secretResolver.ResolveBuild(build)
	}
	resolver, err := secret.NewResolver(s.cfg)
	if err != nil {
		return nil, err
	}
	return resolver.ResolveBuild(build)
}

func (s NomadScheduler) Submit(build domain.Build, product domain.Product, executionCapability string) (string, string, error) {
	authEnabled := s.authEnabled()
	runnerToken := s.authRunnerToken()
	job, resolvedSecrets, err := s.buildJobSpecWithAuth(build, product, authEnabled)
	if err != nil {
		return "", "", err
	}
	hasBuildSecrets := len(resolvedSecrets) > 0
	variablePath := ""
	if authEnabled || hasBuildSecrets {
		items := nomadapi.VariableItems{}
		if authEnabled {
			if strings.TrimSpace(runnerToken) == "" {
				return "", "", fmt.Errorf("AUTH_RUNNER_TOKEN is required when auth is enabled")
			}
			if strings.TrimSpace(executionCapability) == "" {
				return "", "", fmt.Errorf("execution capability is required when auth is enabled")
			}
			items["runner_bearer"] = runnerToken
			items["execution_capability"] = executionCapability
		}
		if hasBuildSecrets {
			encodedSecrets, err := json.Marshal(resolvedSecrets)
			if err != nil {
				return "", "", fmt.Errorf("marshal build secrets: %w", err)
			}
			items["build_secrets_json"] = string(encodedSecrets)
		}
		variablePath = runnerVariablePath(*job.ID)
		_, _, err = s.client.Variables().Create(&nomadapi.Variable{
			Path:  variablePath,
			Items: items,
		}, nil)
		if err != nil {
			return "", "", fmt.Errorf("create runner credential variable: %w", err)
		}
	}
	_, _, err = s.client.Jobs().Register(job, nil)
	if err != nil {
		if variablePath != "" {
			_ = s.deleteJobVariable(*job.ID)
		}
		return "", "", err
	}
	return *job.ID, fmt.Sprintf("submitted Nomad job %s", *job.ID), nil
}

func (s NomadScheduler) buildJob(build domain.Build, product domain.Product) *nomadapi.Job {
	job, err := s.buildJobWithSecrets(build, product)
	if err != nil {
		return nil
	}
	return job
}

func (s NomadScheduler) buildJobWithSecrets(build domain.Build, product domain.Product) (*nomadapi.Job, error) {
	job, _, err := s.buildJobSpecWithAuth(build, product, s.authEnabled())
	return job, err
}

func (s NomadScheduler) buildJobSpecWithAuth(build domain.Build, product domain.Product, authEnabled bool) (*nomadapi.Job, map[string]string, error) {
	jobID := jobID(build)
	taskName := "package"
	groupName := "builder"
	driver := "docker"

	config := map[string]any{
		"image":   s.cfg.RunnerImage,
		"command": "sh",
		"args": []string{
			"-lc",
			s.cfg.RunnerCommand,
		},
	}
	if s.cfg.RunnerDockerPrivileged {
		config["privileged"] = true
	}
	volumes := []string{}
	if s.cfg.DaggerDockerSocket != "" {
		volumes = append(volumes, fmt.Sprintf("%s:/var/run/docker.sock", s.cfg.DaggerDockerSocket))
	}
	if s.cfg.RunnerBunCacheDir != "" {
		volumes = append(volumes, fmt.Sprintf("%s:/root/.bun/install/cache", s.cfg.RunnerBunCacheDir))
	}
	if s.cfg.RunnerDaggerCacheDir != "" {
		volumes = append(volumes, fmt.Sprintf("%s:/root/.cache/dagger", s.cfg.RunnerDaggerCacheDir))
	}
	if s.cfg.ArtifactRoot != "" {
		volumes = append(volumes, fmt.Sprintf("%s:/artifacts", s.cfg.ArtifactRoot))
	}
	if len(volumes) > 0 {
		config["volumes"] = volumes
	}
	constraintClass := s.cfg.LinuxNodeClass
	if build.Target == "windows" {
		driver = "raw_exec"
		constraintClass = s.cfg.WindowsNodeClass
		config = map[string]any{
			"command": "powershell.exe",
			"args": []string{
				"-NoProfile",
				"-ExecutionPolicy",
				"Bypass",
				"-Command",
				s.cfg.WindowsRunnerCommand,
			},
		}
	}

	env := map[string]string{
		"BUILD_ID":          build.ID,
		"PACKAGING_API_URL": s.cfg.APIBaseURL,
		"RUNNER_ID":         fmt.Sprintf("nomad-%s-a%d", build.ID, build.Attempt),
		"NOMAD_JOB_ID":      jobID,
		"NOMAD_TASK_GROUP":  groupName,
		"NOMAD_TASK_NAME":   taskName,
		"PRODUCT_ID":        build.ProductID,
		"PRODUCT_NAME":      product.Name,
		"TARGET":            build.Target,
		"PROFILE":           build.Profile,
		"CUSTOMER":          build.Customer,
		"VERSION":           build.Version,
		"S3_BUCKET":         s.cfg.EffectiveS3Bucket(),
	}
	addEnv(env, "S3_PUBLIC_URL", s.cfg.EffectiveS3PublicURL())
	if build.Target == "linux" && s.cfg.ArtifactRoot != "" {
		addEnv(env, "ARTIFACT_ROOT", "/artifacts")
	} else {
		addEnv(env, "ARTIFACT_ROOT", s.cfg.ArtifactRoot)
	}
	addEnv(env, "DAGGER_RUNNER_HOST", s.cfg.DaggerRunnerHost)
	addEnv(env, "DAGGER_CACHE_DIR", "/root/.cache/dagger")
	addEnv(env, "BUN_INSTALL_CACHE_DIR", "/root/.bun/install/cache")
	addEnv(env, "HTTP_PROXY", envValue("HTTP_PROXY"))
	addEnv(env, "HTTPS_PROXY", envValue("HTTPS_PROXY"))
	addEnv(env, "NO_PROXY", envValue("NO_PROXY"))
	addEnv(env, "http_proxy", envValue("http_proxy"))
	addEnv(env, "https_proxy", envValue("https_proxy"))
	addEnv(env, "no_proxy", envValue("no_proxy"))
	addEnv(env, "VELACTL_BUILD_CMD", s.cfg.VelactlBuildCmd)
	addEnv(env, "LINUX_PACKAGER_CMD", s.cfg.LinuxPackagerCmd)
	addEnv(env, "WINDOWS_PACKAGER_CMD", s.cfg.WindowsPackagerCmd)
	if build.Target == "windows" {
		wantSign := build.WindowsSigningRequested || (build.WindowsSigningStatus == "" && strings.TrimSpace(s.cfg.WindowsSigningCmd) != "")
		if wantSign && build.WindowsSigningStatus != "skipped" {
			addEnv(env, "WINDOWS_SIGNING_CMD", s.cfg.WindowsSigningCmd)
			env["VELA_WINDOWS_SIGNING_ENABLED"] = "true"
		} else {
			env["VELA_WINDOWS_SIGNING_ENABLED"] = "false"
		}
	} else {
		addEnv(env, "WINDOWS_SIGNING_CMD", s.cfg.WindowsSigningCmd)
	}
	addEnv(env, "SECRET_ENV_PREFIX", s.secretEnvPrefix())
	tokenFile := s.runnerAuthTokenFile()
	if authEnabled {
		if !safeTokenFileName(tokenFile) {
			return nil, nil, fmt.Errorf("PACKAGING_API_TOKEN_FILE must be a safe relative file name")
		}
		env["PACKAGING_API_TOKEN_FILE"] = tokenFile
		env["RUNNER_EXECUTION_FILE"] = "vela-runner-execution"
		env["RUNNER_AUTH_REQUIRED"] = "true"
	}
	for key, value := range build.Variables {
		env["VAR_"+strings.ToUpper(key)] = fmt.Sprint(value)
	}
	resolvedSecrets, err := s.resolveBuildSecrets(build)
	if err != nil {
		return nil, nil, err
	}
	hasBuildSecrets := len(resolvedSecrets) > 0
	if hasBuildSecrets {
		env["PACKAGING_BUILD_SECRETS_FILE"] = defaultBuildSecretsFile
	}

	return &nomadapi.Job{
		ID:   &jobID,
		Name: &jobID,
		Type: ptr("batch"),
		Meta: map[string]string{
			"packaging.build_id":  build.ID,
			"packaging.attempt":   strconv.Itoa(build.Attempt),
			"packaging.runner_id": build.RunnerID,
		},
		Datacenters: []string{"dc1"},
		TaskGroups: []*nomadapi.TaskGroup{{
			Name:             &groupName,
			Count:            ptr(1),
			Constraints:      placementConstraints(build.Target, constraintClass),
			RestartPolicy:    restartPolicy(s.cfg),
			ReschedulePolicy: reschedulePolicy(s.cfg),
			EphemeralDisk:    ephemeralDisk(s.cfg),
			MaxRunDuration:   durationPtr(s.cfg.RunnerMaxRunDuration),
			Tasks: []*nomadapi.Task{{
				Name:        taskName,
				Driver:      driver,
				Config:      config,
				Env:         env,
				Resources:   taskResources(s.cfg),
				LogConfig:   logConfig(s.cfg),
				KillTimeout: durationPtr(s.cfg.RunnerKillTimeout),
				Templates:   runnerJobTemplates(authEnabled, tokenFile, hasBuildSecrets, jobID, build.Target),
				Identities:  runnerWorkloadIdentities(authEnabled || hasBuildSecrets),
			}},
		}},
	}, resolvedSecrets, nil
}

func (s NomadScheduler) Inspect(jobID string) (JobStatus, error) {
	allocations, _, err := s.client.Jobs().Allocations(jobID, true, nil)
	if err != nil {
		return JobStatus{}, err
	}
	if len(allocations) == 0 {
		return JobStatus{State: JobStatePending, Description: "nomad job has no allocations yet"}, nil
	}

	complete := 0
	for _, allocation := range allocations {
		description := allocation.ClientDescription
		if allocation.DesiredDescription != "" {
			description = allocation.DesiredDescription
		}
		if allocation.ClientStatus == "failed" || allocation.ClientStatus == "lost" {
			return JobStatus{State: JobStateFailed, Description: description}, nil
		}
		for taskName, task := range allocation.TaskStates {
			if task.Failed {
				return JobStatus{State: JobStateFailed, Description: fmt.Sprintf("task %s failed", taskName)}, nil
			}
		}
		switch allocation.ClientStatus {
		case "running":
			return JobStatus{State: JobStateRunning, Description: description}, nil
		case "pending":
			return JobStatus{State: JobStatePending, Description: description}, nil
		case "complete":
			complete++
		}
	}
	if complete == len(allocations) {
		return JobStatus{State: JobStateComplete, Description: "all allocations completed"}, nil
	}
	return JobStatus{State: JobStateUnknown, Description: "nomad allocation state is mixed"}, nil
}

func (s NomadScheduler) Stop(jobID string) error {
	_, _, err := s.client.Jobs().Deregister(jobID, false, nil)
	if deleteErr := s.deleteJobVariable(jobID); deleteErr != nil && err == nil {
		err = deleteErr
	}
	return err
}

func (s NomadScheduler) CleanupJobVariable(jobID string) error {
	return s.deleteJobVariable(jobID)
}

func (s NomadScheduler) deleteJobVariable(jobID string) error {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" || s.client == nil {
		return nil
	}
	_, err := s.client.Variables().Delete(runnerVariablePath(jobID), nil)
	if err != nil {
		if isNomadNotFoundError(err) {
			return nil
		}
		return fmt.Errorf("delete runner credential variable: %w", err)
	}
	return nil
}

func isNomadNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, nomadapi.ErrVariablePathNotFound) {
		return true
	}
	var unexpected nomadapi.UnexpectedResponseError
	if errors.As(err, &unexpected) && unexpected.HasStatusCode() && unexpected.StatusCode() == http.StatusNotFound {
		return true
	}
	var unexpectedPtr *nomadapi.UnexpectedResponseError
	if errors.As(err, &unexpectedPtr) && unexpectedPtr != nil && unexpectedPtr.HasStatusCode() && unexpectedPtr.StatusCode() == http.StatusNotFound {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "404") || strings.Contains(msg, "not found")
}

type DryRunScheduler struct {
	cfg config.Config
}

func (s DryRunScheduler) Submit(build domain.Build, product domain.Product, _ string) (string, string, error) {
	id := jobID(build)
	log := fmt.Sprintf(
		"dry-run: would submit Nomad batch job %s for product=%s target=%s profile=%s version=%s bucket=%s",
		id,
		product.ID,
		build.Target,
		build.Profile,
		build.Version,
		s.cfg.EffectiveS3Bucket(),
	)
	return id, log, nil
}

func (s DryRunScheduler) Inspect(jobID string) (JobStatus, error) {
	return JobStatus{State: JobStateUnknown, Description: "dry-run scheduler does not inspect nomad allocations"}, nil
}

func (s DryRunScheduler) Stop(jobID string) error {
	return nil
}

func (s DryRunScheduler) CleanupJobVariable(jobID string) error {
	return nil
}

func jobID(build domain.Build) string {
	return fmt.Sprintf("pkg-%s-%s-a%d", build.ProductID, build.ID, build.Attempt)
}

func runnerVariablePath(jobID string) string {
	return fmt.Sprintf("nomad/jobs/%s/builder/package", jobID)
}

func safeTokenFileName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && !strings.ContainsAny(name, `/\\`) && name != "." && name != ".."
}

func runnerJobTemplates(authEnabled bool, tokenFile string, hasBuildSecrets bool, jobID, target string) []*nomadapi.Template {
	if !authEnabled && !hasBuildSecrets {
		return nil
	}
	templates := make([]*nomadapi.Template, 0, 3)
	if authEnabled {
		files := []struct{ name, item string }{{tokenFile, "runner_bearer"}, {"vela-runner-execution", "execution_capability"}}
		for _, file := range files {
			template := &nomadapi.Template{
				DestPath:      ptr(fmt.Sprintf("secrets/%s", file.name)),
				EmbeddedTmpl:  ptr(fmt.Sprintf(`{{ with nomadVar %q }}{{ .%s }}{{ end }}`, runnerVariablePath(jobID), file.item)),
				Envvars:       ptr(false),
				ChangeMode:    ptr("noop"),
				ErrMissingKey: ptr(true),
			}
			if target != "windows" {
				template.Perms = ptr("0400")
				template.Uid = ptr(defaultLinuxRunnerUID)
				template.Gid = ptr(defaultLinuxRunnerGID)
			}
			templates = append(templates, template)
		}
	}
	if hasBuildSecrets {
		templates = append(templates, buildSecretsTemplate(jobID, target))
	}
	return templates
}

func buildSecretsTemplate(jobID, target string) *nomadapi.Template {
	template := &nomadapi.Template{
		DestPath:      ptr("secrets/" + defaultBuildSecretsFile),
		EmbeddedTmpl:  ptr(fmt.Sprintf(`{{ with nomadVar %q }}{{ .build_secrets_json }}{{ end }}`, runnerVariablePath(jobID))),
		Envvars:       ptr(false),
		ChangeMode:    ptr("noop"),
		ErrMissingKey: ptr(true),
	}
	if target != "windows" {
		template.Perms = ptr("0400")
		template.Uid = ptr(defaultLinuxRunnerUID)
		template.Gid = ptr(defaultLinuxRunnerGID)
	}
	return template
}

func runnerWorkloadIdentities(enabled bool) []*nomadapi.WorkloadIdentity {
	if !enabled {
		return nil
	}
	return []*nomadapi.WorkloadIdentity{{Name: "runner-variable", File: true, Env: false}}
}

func ptr[T any](value T) *T {
	return &value
}

func addEnv(env map[string]string, key string, value string) {
	if value != "" {
		env[key] = value
	}
}

func envValue(key string) string {
	return os.Getenv(key)
}

func placementConstraints(target string, nodeClass string) []*nomadapi.Constraint {
	constraints := []*nomadapi.Constraint{}
	if target == "windows" {
		constraints = append(constraints, nomadapi.NewConstraint("${attr.kernel.name}", "=", "windows"))
	} else {
		constraints = append(constraints, nomadapi.NewConstraint("${attr.kernel.name}", "=", "linux"))
	}
	if nodeClass != "" {
		constraints = append(constraints, nomadapi.NewConstraint("${meta.node_class}", "=", nodeClass))
	}
	return constraints
}

func taskResources(cfg config.Config) *nomadapi.Resources {
	resources := &nomadapi.Resources{
		CPU:      ptr(positiveOrDefault(cfg.RunnerCPU, 2000)),
		MemoryMB: ptr(positiveOrDefault(cfg.RunnerMemoryMB, 4096)),
		DiskMB:   ptr(positiveOrDefault(cfg.RunnerDiskMB, 4096)),
	}
	if cfg.RunnerMemoryMaxMB > 0 {
		resources.MemoryMaxMB = ptr(cfg.RunnerMemoryMaxMB)
	}
	return resources
}

func logConfig(cfg config.Config) *nomadapi.LogConfig {
	return &nomadapi.LogConfig{
		MaxFiles:      ptr(positiveOrDefault(cfg.RunnerLogMaxFiles, 10)),
		MaxFileSizeMB: ptr(positiveOrDefault(cfg.RunnerLogMaxFileMB, 20)),
		Disabled:      ptr(false),
	}
}

func restartPolicy(cfg config.Config) *nomadapi.RestartPolicy {
	return &nomadapi.RestartPolicy{
		Attempts: ptr(nonNegativeOrDefault(cfg.RunnerRestartAttempts, 0)),
		Mode:     ptr("fail"),
	}
}

func reschedulePolicy(cfg config.Config) *nomadapi.ReschedulePolicy {
	return &nomadapi.ReschedulePolicy{
		Attempts:  ptr(nonNegativeOrDefault(cfg.RunnerRescheduleAttempts, 0)),
		Unlimited: ptr(false),
	}
}

func ephemeralDisk(cfg config.Config) *nomadapi.EphemeralDisk {
	return &nomadapi.EphemeralDisk{
		Sticky:  ptr(false),
		Migrate: ptr(false),
		SizeMB:  ptr(positiveOrDefault(cfg.RunnerDiskMB, 4096)),
	}
}

func durationPtr(value time.Duration) *time.Duration {
	if value <= 0 {
		return nil
	}
	return &value
}

func nonNegativeOrDefault(value int, fallback int) int {
	if value < 0 {
		return fallback
	}
	return value
}

func positiveOrDefault(value int, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}
