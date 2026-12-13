package nomad

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestNewSchedulerRejectsMissingRunnerTokenForAuthEnabledRealScheduling(t *testing.T) {
	_, err := NewScheduler(config.Config{AuthEnabled: true, DryRun: false})
	if err == nil || !strings.Contains(err.Error(), "AUTH_RUNNER_TOKEN") {
		t.Fatalf("expected missing runner token validation error, got %v", err)
	}
	_, err = NewScheduler(config.Config{AuthEnabled: true, DryRun: false, AuthRunnerToken: "runner"})
	if err == nil || !strings.Contains(err.Error(), "RUNNER_EXECUTION_HMAC_KEY") {
		t.Fatalf("expected missing execution key validation error, got %v", err)
	}
}

func TestNomadJobRunsPackagingRunner(t *testing.T) {
	scheduler := NomadScheduler{cfg: config.Config{
		APIBaseURL:    "http://packaging-api:8080",
		MinIOBucket:   "packaging-artifacts",
		RunnerImage:   "packaging-runner:test",
		RunnerCommand: "bun /app/package-runner.ts",
	}}

	job := scheduler.buildJob(domain.Build{
		ID:        "build-1",
		ProductID: "lsap",
		Target:    "linux",
		Profile:   "qa",
		Version:   "latest",
	}, domain.Product{ID: "lsap", Name: "LSAP"})

	task := job.TaskGroups[0].Tasks[0]
	if task.Config["image"] != "packaging-runner:test" {
		t.Fatalf("runner image not configured: %#v", task.Config["image"])
	}
	args := task.Config["args"].([]string)
	if !strings.Contains(args[1], "package-runner.ts") {
		t.Fatalf("runner command not configured: %#v", args)
	}
	if task.Env["PACKAGING_API_URL"] != "http://packaging-api:8080" {
		t.Fatalf("api env missing: %#v", task.Env)
	}
	if task.Env["TARGET"] != "linux" {
		t.Fatalf("target env missing: %#v", task.Env)
	}
	if job.Meta["packaging.build_id"] != "build-1" || job.Meta["packaging.attempt"] != "0" || job.Meta["packaging.runner_id"] != "" {
		t.Fatalf("dispatch metadata missing or incorrect: %#v", job.Meta)
	}
}

func TestNomadJobDoesNotPassGitLabCredentialsToRunner(t *testing.T) {
	scheduler := NomadScheduler{cfg: config.Config{
		APIBaseURL:           "http://packaging-api:8080",
		S3Bucket:             "packaging-artifacts",
		S3PublicURL:          "https://objects.example.test",
		S3AccessKey:          "conductor-only-access-key",
		S3SecretKey:          "conductor-only-secret-key",
		S3SessionToken:       "conductor-only-session-token",
		RunnerImage:          "packaging-runner:test",
		RunnerCommand:        "bun /app/package-runner.ts",
		GitLabPackageBaseURL: "https://gitlab.example.test",
		GitLabPackageToken:   "gitlab-token",
	}}

	job := scheduler.buildJob(domain.Build{
		ID:        "build-gitlab",
		ProductID: "lsap",
		Target:    "linux",
		Profile:   "qa",
		Version:   "1.0.0",
	}, domain.Product{ID: "lsap", Name: "LSAP"})

	task := job.TaskGroups[0].Tasks[0]
	if _, ok := task.Env["GITLAB_PACKAGE_BASE_URL"]; ok {
		t.Fatalf("gitlab base URL must stay in Conductor: %#v", task.Env)
	}
	if _, ok := task.Env["GITLAB_PACKAGE_TOKEN"]; ok {
		t.Fatalf("gitlab token must stay in Conductor: %#v", task.Env)
	}
	for _, key := range []string{"S3_ACCESS_KEY", "S3_SECRET_KEY", "S3_SESSION_TOKEN", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN"} {
		if _, ok := task.Env[key]; ok {
			t.Fatalf("S3 credential %s must stay in Conductor: %#v", key, task.Env)
		}
	}
	if task.Env["S3_BUCKET"] != "packaging-artifacts" || task.Env["S3_PUBLIC_URL"] != "https://objects.example.test" {
		t.Fatalf("provider-neutral S3 download metadata missing: %#v", task.Env)
	}
}

func TestNomadJobAppliesProductionPolicyDefaults(t *testing.T) {
	scheduler := NomadScheduler{cfg: config.Config{
		APIBaseURL:    "http://packaging-api:8080",
		MinIOBucket:   "packaging-artifacts",
		RunnerImage:   "packaging-runner:test",
		RunnerCommand: "bun /app/package-runner.ts",
	}}

	job := scheduler.buildJob(domain.Build{
		ID:        "build-policy-defaults",
		ProductID: "lsap",
		Target:    "linux",
		Profile:   "qa",
		Version:   "1.0.0",
	}, domain.Product{ID: "lsap", Name: "LSAP"})

	group := job.TaskGroups[0]
	task := group.Tasks[0]
	if *task.Resources.CPU != 2000 || *task.Resources.MemoryMB != 4096 || *task.Resources.DiskMB != 4096 {
		t.Fatalf("unexpected default resources: %#v", task.Resources)
	}
	if *task.LogConfig.MaxFiles != 10 || *task.LogConfig.MaxFileSizeMB != 20 || *task.LogConfig.Disabled {
		t.Fatalf("unexpected log config: %#v", task.LogConfig)
	}
	if *group.RestartPolicy.Attempts != 0 || *group.RestartPolicy.Mode != "fail" {
		t.Fatalf("unexpected restart policy: %#v", group.RestartPolicy)
	}
	if *group.ReschedulePolicy.Attempts != 0 || *group.ReschedulePolicy.Unlimited {
		t.Fatalf("unexpected reschedule policy: %#v", group.ReschedulePolicy)
	}
	if *group.EphemeralDisk.SizeMB != 4096 || *group.EphemeralDisk.Sticky || *group.EphemeralDisk.Migrate {
		t.Fatalf("unexpected ephemeral disk: %#v", group.EphemeralDisk)
	}
}

func TestNomadJobAppliesConfiguredProductionPolicy(t *testing.T) {
	scheduler := NomadScheduler{cfg: config.Config{
		APIBaseURL:               "http://packaging-api:8080",
		MinIOBucket:              "packaging-artifacts",
		RunnerImage:              "packaging-runner:test",
		RunnerCommand:            "bun /app/package-runner.ts",
		RunnerCPU:                3500,
		RunnerMemoryMB:           6144,
		RunnerMemoryMaxMB:        8192,
		RunnerDiskMB:             10240,
		RunnerLogMaxFiles:        4,
		RunnerLogMaxFileMB:       50,
		RunnerKillTimeout:        45 * time.Second,
		RunnerMaxRunDuration:     2 * time.Hour,
		RunnerRestartAttempts:    1,
		RunnerRescheduleAttempts: 2,
		RunnerDockerPrivileged:   true,
	}}

	job := scheduler.buildJob(domain.Build{
		ID:        "build-policy-custom",
		ProductID: "lsap",
		Target:    "linux",
		Profile:   "qa",
		Version:   "1.0.0",
	}, domain.Product{ID: "lsap", Name: "LSAP"})

	group := job.TaskGroups[0]
	task := group.Tasks[0]
	if *task.Resources.CPU != 3500 || *task.Resources.MemoryMB != 6144 || *task.Resources.MemoryMaxMB != 8192 || *task.Resources.DiskMB != 10240 {
		t.Fatalf("configured resources not applied: %#v", task.Resources)
	}
	if *task.LogConfig.MaxFiles != 4 || *task.LogConfig.MaxFileSizeMB != 50 {
		t.Fatalf("configured log config not applied: %#v", task.LogConfig)
	}
	if *task.KillTimeout != 45*time.Second || *group.MaxRunDuration != 2*time.Hour {
		t.Fatalf("configured durations not applied: kill=%v max=%v", task.KillTimeout, group.MaxRunDuration)
	}
	if *group.RestartPolicy.Attempts != 1 || *group.ReschedulePolicy.Attempts != 2 {
		t.Fatalf("configured retry policy not applied: restart=%#v reschedule=%#v", group.RestartPolicy, group.ReschedulePolicy)
	}
	if *group.EphemeralDisk.SizeMB != 10240 {
		t.Fatalf("configured ephemeral disk not applied: %#v", group.EphemeralDisk)
	}
	if task.Config["privileged"] != true {
		t.Fatalf("docker privileged flag not applied: %#v", task.Config)
	}
}

func TestNomadJobUsesRawExecForWindowsRunner(t *testing.T) {
	scheduler := NomadScheduler{cfg: config.Config{
		APIBaseURL:           "http://packaging-api:8080",
		MinIOBucket:          "packaging-artifacts",
		WindowsNodeClass:     "windows-packager",
		WindowsRunnerCommand: "bun C:\\packaging-runner\\package-runner.ts",
		WindowsPackagerCmd:   "iscc C:\\packaging\\setup.iss",
		WindowsSigningCmd:    "signtool sign /fd SHA256 C:\\packaging\\setup.exe",
	}}

	job := scheduler.buildJob(domain.Build{
		ID:        "build-2",
		ProductID: "lsap",
		Target:    "windows",
		Profile:   "qa",
		Version:   "latest",
	}, domain.Product{ID: "lsap", Name: "LSAP"})

	group := job.TaskGroups[0]
	task := group.Tasks[0]
	if task.Driver != "raw_exec" {
		t.Fatalf("windows job should use raw_exec: %s", task.Driver)
	}
	if task.Config["command"] != "powershell.exe" {
		t.Fatalf("windows command not configured: %#v", task.Config)
	}
	if group.Constraints[0].RTarget != "windows" {
		t.Fatalf("windows kernel constraint missing: %#v", group.Constraints)
	}
	if group.Constraints[1].RTarget != "windows-packager" {
		t.Fatalf("windows node class missing: %#v", group.Constraints)
	}
	if task.Env["WINDOWS_PACKAGER_CMD"] != "iscc C:\\packaging\\setup.iss" {
		t.Fatalf("windows packager env missing: %#v", task.Env)
	}
	if task.Env["WINDOWS_SIGNING_CMD"] != "signtool sign /fd SHA256 C:\\packaging\\setup.exe" {
		t.Fatalf("windows signing env missing: %#v", task.Env)
	}
	if task.Env["VELA_WINDOWS_SIGNING_ENABLED"] != "true" {
		t.Fatalf("expected VELA_WINDOWS_SIGNING_ENABLED=true, got %#v", task.Env)
	}
}

func TestNomadJobSkipsWindowsSigningWhenDisabled(t *testing.T) {
	scheduler := NomadScheduler{cfg: config.Config{
		APIBaseURL:           "http://packaging-api:8080",
		MinIOBucket:          "packaging-artifacts",
		WindowsNodeClass:     "windows-packager",
		WindowsRunnerCommand: "bun C:\\packaging-runner\\package-runner.ts",
		WindowsPackagerCmd:   "iscc C:\\packaging\\setup.iss",
		WindowsSigningCmd:    "signtool sign /fd SHA256 C:\\packaging\\setup.exe",
	}}

	job := scheduler.buildJob(domain.Build{
		ID:                      "build-2-nosign",
		ProductID:               "lsap",
		Target:                  "windows",
		Profile:                 "qa",
		Version:                 "1.0.0",
		WindowsSigningRequested: false,
		WindowsSigningStatus:    "skipped",
	}, domain.Product{ID: "lsap", Name: "LSAP"})

	task := job.TaskGroups[0].Tasks[0]
	if _, exists := task.Env["WINDOWS_SIGNING_CMD"]; exists {
		t.Fatalf("expected WINDOWS_SIGNING_CMD to be omitted when signing is skipped: %#v", task.Env)
	}
	if task.Env["VELA_WINDOWS_SIGNING_ENABLED"] != "false" {
		t.Fatalf("expected VELA_WINDOWS_SIGNING_ENABLED=false, got %#v", task.Env)
	}
}

func TestNomadJobInjectsResolvedSecretEnvironment(t *testing.T) {
	t.Setenv("PACKAGING_SECRET_DB_ROOT_PASSWORD", "secret-value")
	scheduler := NomadScheduler{cfg: config.Config{
		APIBaseURL:      "http://packaging-api:8080",
		MinIOBucket:     "packaging-artifacts",
		RunnerImage:     "packaging-runner:test",
		RunnerCommand:   "bun /app/package-runner.ts",
		SecretBackend:   "env",
		SecretEnvPrefix: "PACKAGING_SECRET_",
	}}

	job, resolvedSecrets, err := scheduler.buildJobSpecWithAuth(domain.Build{
		ID:        "build-secret",
		ProductID: "lsap",
		Target:    "linux",
		Profile:   "qa",
		Version:   "1.0.0",
		FinalConfig: map[string]any{
			"database": map[string]any{
				"rootPassword": "secret:db/root-password",
			},
		},
	}, domain.Product{ID: "lsap", Name: "LSAP"}, false)
	if err != nil {
		t.Fatal(err)
	}

	task := job.TaskGroups[0].Tasks[0]
	if _, exists := task.Env["PACKAGING_SECRET_DB_ROOT_PASSWORD"]; exists {
		t.Fatalf("plaintext build secret must not be placed in task.Env: %#v", task.Env)
	}
	if task.Env["VAR_ROOTPASSWORD"] == "secret-value" {
		t.Fatalf("secret value should not be copied into build variables: %#v", task.Env)
	}
	if task.Env["PACKAGING_BUILD_SECRETS_FILE"] != defaultBuildSecretsFile {
		t.Fatalf("expected PACKAGING_BUILD_SECRETS_FILE=%q, got %#v", defaultBuildSecretsFile, task.Env)
	}
	if resolvedSecrets["PACKAGING_SECRET_DB_ROOT_PASSWORD"] != "secret-value" {
		t.Fatalf("expected resolved secret for Nomad variable, got %#v", resolvedSecrets)
	}
	if len(task.Templates) != 1 {
		t.Fatalf("expected 1 build secrets template, got %#v", task.Templates)
	}
	tmpl := task.Templates[0]
	expectedVariablePath := "nomad/jobs/" + *job.ID + "/" + *job.TaskGroups[0].Name + "/" + task.Name
	if *tmpl.DestPath != "secrets/"+defaultBuildSecretsFile || *tmpl.Envvars || *tmpl.ChangeMode != "noop" || !*tmpl.ErrMissingKey {
		t.Fatalf("unexpected build secrets template config: %#v", tmpl)
	}
	if tmpl.Perms == nil || *tmpl.Perms != "0400" || tmpl.Uid == nil || *tmpl.Uid != defaultLinuxRunnerUID || tmpl.Gid == nil || *tmpl.Gid != defaultLinuxRunnerGID {
		t.Fatalf("expected Linux build secrets template perms 0400 and uid/gid %d/%d, got %#v", defaultLinuxRunnerUID, defaultLinuxRunnerGID, tmpl)
	}
	if !strings.Contains(*tmpl.EmbeddedTmpl, `nomadVar "`+expectedVariablePath+`"`) || !strings.Contains(*tmpl.EmbeddedTmpl, ".build_secrets_json") {
		t.Fatalf("unexpected build secrets embedded template: %s", *tmpl.EmbeddedTmpl)
	}
	if len(task.Identities) != 1 || !task.Identities[0].File || task.Identities[0].Env {
		t.Fatalf("expected workload identity for build secrets when auth is disabled, got %#v", task.Identities)
	}
	serialized, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(serialized), "secret-value") {
		t.Fatal("plaintext build secret must not appear in serialized Nomad job")
	}
}

func TestAuthEnabledJobRendersRunnerBearerFromNomadSecrets(t *testing.T) {
	scheduler := NomadScheduler{cfg: config.Config{
		AuthEnabled:            true,
		AuthRunnerToken:        "must-not-appear-in-job",
		RunnerAuthTokenFile:    "vela-runner-auth",
		RunnerExecutionHMACKey: "execution-key",
		APIBaseURL:             "http://packaging-api:8080",
	}}
	job, err := scheduler.buildJobWithSecrets(domain.Build{ID: "build-auth", ProductID: "lsap", Target: "linux"}, domain.Product{})
	if err != nil {
		t.Fatal(err)
	}
	task := job.TaskGroups[0].Tasks[0]
	if task.Env["PACKAGING_API_TOKEN_FILE"] != "vela-runner-auth" || task.Env["RUNNER_AUTH_REQUIRED"] != "true" {
		t.Fatalf("runner auth file configuration missing: %#v", task.Env)
	}
	if _, found := task.Env["AUTH_RUNNER_TOKEN"]; found {
		t.Fatalf("runner bearer must not be put in task environment: %#v", task.Env)
	}
	if len(task.Templates) != 2 || *task.Templates[0].DestPath != "secrets/vela-runner-auth" || *task.Templates[1].DestPath != "secrets/vela-runner-execution" || *task.Templates[0].Envvars || *task.Templates[1].Envvars {
		t.Fatalf("runner secret templates incorrect: %#v", task.Templates)
	}
	expectedVariablePath := "nomad/jobs/" + *job.ID + "/" + *job.TaskGroups[0].Name + "/" + task.Name
	for _, template := range task.Templates {
		if !strings.Contains(*template.EmbeddedTmpl, `nomadVar "`+expectedVariablePath+`"`) {
			t.Fatalf("runner variable is outside Nomad's implicit task identity ACL: %s", *template.EmbeddedTmpl)
		}
	}
	if *task.Templates[0].Perms != "0400" || *task.Templates[1].Perms != "0400" || !strings.Contains(*task.Templates[1].EmbeddedTmpl, "execution_capability") {
		t.Fatalf("runner secret template permissions/path incorrect: %#v", task.Templates[0])
	}
	if len(task.Identities) != 1 || !task.Identities[0].File || task.Identities[0].Env {
		t.Fatalf("runner workload identity incorrect: %#v", task.Identities)
	}
	serialized, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(serialized), "must-not-appear-in-job") {
		t.Fatal("runner bearer must not appear in serialized Nomad job")
	}
}

func TestWindowsAuthTemplateDoesNotClaimPOSIXPermissions(t *testing.T) {
	scheduler := NomadScheduler{cfg: config.Config{AuthEnabled: true, AuthRunnerToken: "must-not-appear-in-job", RunnerAuthTokenFile: "vela-runner-auth"}}
	job, err := scheduler.buildJobWithSecrets(domain.Build{ID: "build-auth-windows", ProductID: "lsap", Target: "windows"}, domain.Product{})
	if err != nil {
		t.Fatal(err)
	}
	if job.TaskGroups[0].Tasks[0].Templates[0].Perms != nil {
		t.Fatal("Windows template must rely on allocation secrets directory ACLs, not POSIX permissions")
	}
}

func TestNomadJobInjectsCustomSecretPrefixForRunner(t *testing.T) {
	t.Setenv("CUSTOM_SECRET_DB_ROOT_PASSWORD", "custom-secret")
	scheduler := NomadScheduler{cfg: config.Config{
		APIBaseURL:      "http://packaging-api:8080",
		MinIOBucket:     "packaging-artifacts",
		RunnerImage:     "packaging-runner:test",
		RunnerCommand:   "bun /app/package-runner.ts",
		SecretBackend:   "env",
		SecretEnvPrefix: "CUSTOM_SECRET_",
	}}

	job, resolvedSecrets, err := scheduler.buildJobSpecWithAuth(domain.Build{
		ID:        "build-secret-prefix",
		ProductID: "lsap",
		Target:    "windows",
		Profile:   "qa",
		Version:   "1.0.0",
		FinalConfig: map[string]any{
			"database": map[string]any{
				"rootPassword": "secret:db/root-password",
			},
		},
	}, domain.Product{ID: "lsap", Name: "LSAP"}, false)
	if err != nil {
		t.Fatal(err)
	}

	task := job.TaskGroups[0].Tasks[0]
	if task.Env["SECRET_ENV_PREFIX"] != "CUSTOM_SECRET_" {
		t.Fatalf("secret prefix missing: %#v", task.Env)
	}
	if _, exists := task.Env["CUSTOM_SECRET_DB_ROOT_PASSWORD"]; exists {
		t.Fatalf("plaintext custom secret must not be placed in task.Env: %#v", task.Env)
	}
	if task.Env["PACKAGING_BUILD_SECRETS_FILE"] != defaultBuildSecretsFile {
		t.Fatalf("expected PACKAGING_BUILD_SECRETS_FILE=%q, got %#v", defaultBuildSecretsFile, task.Env)
	}
	if resolvedSecrets["CUSTOM_SECRET_DB_ROOT_PASSWORD"] != "custom-secret" {
		t.Fatalf("custom secret missing from resolved map: %#v", resolvedSecrets)
	}
	if len(task.Templates) != 1 || *task.Templates[0].DestPath != "secrets/"+defaultBuildSecretsFile {
		t.Fatalf("expected Windows build secrets template, got %#v", task.Templates)
	}
	if task.Templates[0].Perms != nil {
		t.Fatalf("Windows build secrets template must not set POSIX perms: %#v", task.Templates[0].Perms)
	}
	serialized, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(serialized), "custom-secret") {
		t.Fatal("plaintext custom secret must not appear in serialized Nomad job")
	}
}
