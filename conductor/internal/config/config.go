package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port                             string
	DataDir                          string
	ProductsDir                      string
	StoreDriver                      string
	DatabaseURL                      string
	DryRun                           bool
	CORSAllowedOrigins               []string
	MaxJSONBodyBytes                 int64
	NotificationAllowPrivateNetworks bool
	NotificationAllowedHosts         []string
	NomadAddr                 string
	NomadRegion               string
	NomadNamespace            string
	NomadToken                string
	APIBaseURL                string
	UploadMaxBytes            int64
	ComponentInputS3          ComponentInputS3Config
	Astrum                    AstrumConfig
	ArtifactAllowedPrefix     string
	S3Endpoint                string
	S3AccessKeySecretRef      string
	S3SecretKeySecretRef      string
	S3SessionTokenSecretRef   string
	S3AccessKey               string
	S3SecretKey               string
	S3SessionToken            string
	S3Bucket                  string
	S3PublicURL               string
	S3Region                  string
	S3UseSSL                  bool
	S3ForcePathStyle          bool
	S3UseIAM                  bool
	S3DisableAutoCreateBucket bool
	// MinIO fields are retained for source compatibility with older callers.
	// New deployments should use the provider-neutral S3 fields and S3_* envs.
	MinIOEndpoint             string
	MinIOAccessKey            string
	MinIOSecretKey            string
	MinIOBucket               string
	MinIOPublicURL            string
	MinIOUseSSL               bool
	ArtifactStore             string
	RunnerImage               string
	RunnerCommand             string
	DaggerRunnerHost          string
	DaggerDockerSocket        string
	RunnerCacheDir            string
	RunnerBunCacheDir         string
	RunnerDaggerCacheDir      string
	RunnerCPU                 int
	RunnerMemoryMB            int
	RunnerMemoryMaxMB         int
	RunnerDiskMB              int
	RunnerLogMaxFiles         int
	RunnerLogMaxFileMB        int
	RunnerKillTimeout         time.Duration
	RunnerMaxRunDuration      time.Duration
	RunnerRestartAttempts     int
	RunnerRescheduleAttempts  int
	RunnerDockerPrivileged    bool
	LinuxNodeClass            string
	WindowsNodeClass          string
	WindowsRunnerCommand      string
	RunnerTimeout             time.Duration
	ReconcileInterval         time.Duration
	NotificationRetention     time.Duration
	AuthSessionPruneEnabled   bool
	AuthSessionPruneInterval  time.Duration
	AuthSessionPruneGrace     time.Duration
	UploadPruneEnabled        bool
	UploadPruneInterval       time.Duration
	UploadPruneBatchLimit     int
	ArtifactRoot              string
	GitLabPackageBaseURL      string
	GitLabPackageToken        string
	LSAPCTLBuildCmd           string
	LinuxPackagerCmd          string
	WindowsPackagerCmd        string
	WindowsSigningCmd         string
	AuthEnabled               bool
	AuthAdminToken            string
	AuthOperatorToken         string
	AuthQAToken               string
	AuthProductToken          string
	AuthViewerToken           string
	AuthRunnerToken           string
	RunnerAuthTokenFile       string
	RunnerAuthRequired        bool
	RunnerCapabilityTTL       time.Duration
	RunnerExecutionHMACKey    string
	OIDCIssuer                string
	OIDCAuthorizationURL      string
	OIDCAudience              string
	OIDCJWKSURL               string
	OIDCTokenURL              string
	OIDCClientID              string
	OIDCClientSecret          string
	OIDCScope                 string
	OIDCResponseType          string
	OIDCRoleClaim             string
	OIDCSubjectClaim          string
	OIDCAdminRole             string
	OIDCOperatorRole          string
	OIDCQARole                string
	OIDCProductRole           string
	OIDCViewerRole            string
	AuthSessionHMACKey         string
	AuthSessionTTL             time.Duration
	AuthSessionStoreEnabled    bool
	AuthBootstrapAdminUsername string
	AuthBootstrapAdminPassword string
	AuditArchiveHMACKey       string
	AuditArchiveHMACKeyID     string
	AuditArchiveRetentionMode string
	AuditArchiveRetentionDays int
	AuditArchiveLegalHold     bool
	SecretBackend             string
	SecretFile                string
	SecretAllowedFileDir      string
	SecretEnvPrefix           string
	SOPSFile                  string
	SOPSCommand               string
	SOPSSecretField           string
	NomadVariablePathPrefix   string
	NomadVariableItemKey      string
	VaultAddr                 string
	VaultToken                string
	VaultNamespace            string
	VaultKVMount              string
	VaultSecretField          string

	GitLabPackageAllowedProjects     []string
	GitLabPackageRequireSHA256       bool
	GitLabPackageMaxBytes            int64
	GitLabPackageTimeout             time.Duration
	GitLabProviderID                 string
	GitLabProviderName               string
	GitLabProviderAuthMode           string
	GitLabProviderUsername           string
	GitLabProviderSecretRef          string
	GitLabLegacyTokenPolicy          string
	GitLabReadinessProject           string
	GitLabReadinessCacheTTL          time.Duration
	GitLabMaxConcurrentRequests      int
	GitLabRequestsPerSecond          int
	GitLabRetryMaxAttempts           int
	GitLabCircuitFailureThreshold    int
	GitLabCircuitOpenDuration        time.Duration
	GitLabCatalogCacheTTL            time.Duration
	GitLabRegistryUsername           string
	GitLabRegistryScheme             string
	GitLabRegistryMaxBytes           int64
	GitLabRegistryAllowedPlatforms   []string
	GitLabWebhookSecret              string
	GitLabWebhookSecretRef           string
	GitLabWebhookURL                 string
	GitLabWebhookManagementSecretRef string
	GitLabAutomationRulesJSON        string
	GitLabStatusWriteback            bool
	GitLabRequireSecretRefs          bool
	ComponentSourceBindingsFile      string
}

func Load() Config {
	s3Endpoint := envFirst("S3_ENDPOINT", "MINIO_ENDPOINT")
	s3AccessKey := envFirst("S3_ACCESS_KEY", "MINIO_ACCESS_KEY", "AWS_ACCESS_KEY_ID")
	s3SecretKey := envFirst("S3_SECRET_KEY", "MINIO_SECRET_KEY", "AWS_SECRET_ACCESS_KEY")
	s3SessionToken := envFirst("S3_SESSION_TOKEN", "AWS_SESSION_TOKEN")
	s3Bucket := envFirstDefault("packaging-artifacts", "S3_BUCKET", "MINIO_BUCKET")
	s3PublicURL := envFirst("S3_PUBLIC_URL", "MINIO_PUBLIC_URL")
	s3Region := envFirst("S3_REGION", "AWS_REGION", "AWS_DEFAULT_REGION")
	s3UseSSL := envBoolFirst(strings.HasPrefix(strings.ToLower(s3Endpoint), "https://"), "S3_USE_SSL", "MINIO_USE_SSL")
	dryRun := env("DRY_RUN", "true") != "false"
	return Config{
		Port:                             env("PORT", "8080"),
		DataDir:                          env("DATA_DIR", "./data"),
		ProductsDir:                      env("PRODUCTS_DIR", "../products"),
		StoreDriver:                      env("STORE_DRIVER", "postgres"),
		DatabaseURL:                      env("DATABASE_URL", "postgres://packaging:packaging@127.0.0.1:5432/packaging?sslmode=disable"),
		DryRun:                           dryRun,
		CORSAllowedOrigins:               envCORSAllowedOrigins(dryRun),
		MaxJSONBodyBytes:                 envInt64("MAX_JSON_BODY_BYTES", 4<<20),
		NotificationAllowPrivateNetworks: envBool("NOTIFICATION_ALLOW_PRIVATE_NETWORKS", false),
		NotificationAllowedHosts:         envLowerList("NOTIFICATION_ALLOWED_HOSTS"),
		NomadAddr:             env("NOMAD_ADDR", "http://127.0.0.1:4646"),
		NomadRegion:           env("NOMAD_REGION", "global"),
		NomadNamespace:        env("NOMAD_NAMESPACE", "default"),
		NomadToken:            os.Getenv("NOMAD_TOKEN"),
		APIBaseURL:            env("PACKAGING_API_URL", "http://127.0.0.1:8080"),
		UploadMaxBytes:        envInt64("UPLOAD_MAX_BYTES", 8<<30),
		Astrum:                AstrumConfig{Endpoint: os.Getenv("ASTRUM_ENDPOINT"), Repository: os.Getenv("ASTRUM_REPOSITORY"), AuthMode: env("ASTRUM_AUTH_MODE", "basic"), Username: os.Getenv("ASTRUM_USERNAME"), SecretRef: os.Getenv("ASTRUM_SECRET_REF")},
		ArtifactAllowedPrefix: os.Getenv("ARTIFACT_ALLOWED_PREFIX"),
		ComponentInputS3: ComponentInputS3Config{
			MaxConcurrent:  envInt("COMPONENT_INPUT_S3_MAX_CONCURRENT", 4),
			TempMaxBytes:   envInt64("COMPONENT_INPUT_S3_TEMP_MAX_BYTES", 16<<30),
			MaxBytes:       envInt64("COMPONENT_INPUT_S3_MAX_BYTES", 8<<30),
			TimeoutSeconds: envInt("COMPONENT_INPUT_S3_TIMEOUT_SECONDS", 300),
			Endpoint:       os.Getenv("COMPONENT_INPUT_S3_ENDPOINT"), Bucket: os.Getenv("COMPONENT_INPUT_S3_BUCKET"),
			Region:                os.Getenv("COMPONENT_INPUT_S3_REGION"),
			UseSSL:                envBoolFirst(strings.HasPrefix(strings.ToLower(os.Getenv("COMPONENT_INPUT_S3_ENDPOINT")), "https://"), "COMPONENT_INPUT_S3_USE_SSL"),
			ForcePathStyle:        env("COMPONENT_INPUT_S3_FORCE_PATH_STYLE", "false") == "true",
			UseIAM:                env("COMPONENT_INPUT_S3_USE_IAM", "false") == "true",
			AccessKeySecretRef:    os.Getenv("COMPONENT_INPUT_S3_ACCESS_KEY_SECRET_REF"),
			SecretKeySecretRef:    os.Getenv("COMPONENT_INPUT_S3_SECRET_KEY_SECRET_REF"),
			SessionTokenSecretRef: os.Getenv("COMPONENT_INPUT_S3_SESSION_TOKEN_SECRET_REF"),
		},
		S3Endpoint:                s3Endpoint,
		S3AccessKey:               s3AccessKey,
		S3SecretKey:               s3SecretKey,
		S3SessionToken:            s3SessionToken,
		S3Bucket:                  s3Bucket,
		S3PublicURL:               s3PublicURL,
		S3Region:                  s3Region,
		S3UseSSL:                  s3UseSSL,
		S3ForcePathStyle:          env("S3_FORCE_PATH_STYLE", "false") == "true",
		S3UseIAM:                  env("S3_USE_IAM", "false") == "true",
		S3DisableAutoCreateBucket: env("S3_AUTO_CREATE_BUCKET", "true") == "false",
		MinIOEndpoint:             s3Endpoint,
		MinIOAccessKey:            s3AccessKey,
		MinIOSecretKey:            s3SecretKey,
		MinIOBucket:               s3Bucket,
		MinIOPublicURL:            s3PublicURL,
		MinIOUseSSL:               s3UseSSL,
		ArtifactStore:             env("ARTIFACT_STORE", artifactStoreDefault()),
		RunnerImage:               env("PACKAGING_RUNNER_IMAGE", "packaging-runner:local"),
		RunnerCommand:             env("PACKAGING_RUNNER_COMMAND", "bun /app/package-runner.ts"),
		DaggerRunnerHost:          os.Getenv("DAGGER_RUNNER_HOST"),
		DaggerDockerSocket:        env("DAGGER_DOCKER_SOCKET", "/var/run/docker.sock"),
		RunnerCacheDir:            env("RUNNER_CACHE_DIR", "/var/cache/packaging"),
		RunnerBunCacheDir:         env("RUNNER_BUN_CACHE_DIR", "/var/cache/packaging/bun"),
		RunnerDaggerCacheDir:      env("RUNNER_DAGGER_CACHE_DIR", "/var/cache/packaging/dagger"),
		RunnerCPU:                 envInt("RUNNER_CPU", 2000),
		RunnerMemoryMB:            envInt("RUNNER_MEMORY_MB", 4096),
		RunnerMemoryMaxMB:         envInt("RUNNER_MEMORY_MAX_MB", 0),
		RunnerDiskMB:              envInt("RUNNER_DISK_MB", 4096),
		RunnerLogMaxFiles:         envInt("RUNNER_LOG_MAX_FILES", 10),
		RunnerLogMaxFileMB:        envInt("RUNNER_LOG_MAX_FILE_MB", 20),
		RunnerKillTimeout:         envDuration("RUNNER_KILL_TIMEOUT_SECONDS", 30),
		RunnerMaxRunDuration:      envDuration("RUNNER_MAX_RUN_SECONDS", 3600),
		RunnerRestartAttempts:     envInt("RUNNER_RESTART_ATTEMPTS", 0),
		RunnerRescheduleAttempts:  envInt("RUNNER_RESCHEDULE_ATTEMPTS", 0),
		RunnerDockerPrivileged:    env("RUNNER_DOCKER_PRIVILEGED", "false") == "true",
		LinuxNodeClass:            env("NOMAD_LINUX_NODE_CLASS", "linux-packager"),
		WindowsNodeClass:          env("NOMAD_WINDOWS_NODE_CLASS", "windows-packager"),
		WindowsRunnerCommand:      env("WINDOWS_RUNNER_COMMAND", "bun C:\\packaging-runner\\package-runner.ts"),
		RunnerTimeout:             envDuration("RUNNER_TIMEOUT_SECONDS", 1800),
		ReconcileInterval:         envDuration("RECONCILE_INTERVAL_SECONDS", 30),
		NotificationRetention:     envDays("NOTIFICATION_RETENTION_DAYS", 90),
		AuthSessionPruneEnabled:   envBool("AUTH_SESSION_PRUNE_ENABLED", true),
		AuthSessionPruneInterval:  envDuration("AUTH_SESSION_PRUNE_INTERVAL_SECONDS", 3600),
		AuthSessionPruneGrace:     envHours("AUTH_SESSION_PRUNE_GRACE_HOURS", 24),
		UploadPruneEnabled:        envBool("UPLOAD_PRUNE_ENABLED", false),
		UploadPruneInterval:       envDuration("UPLOAD_PRUNE_INTERVAL_SECONDS", 3600),
		UploadPruneBatchLimit:     envPositiveInt("UPLOAD_PRUNE_BATCH_LIMIT", 100),
		ArtifactRoot:              os.Getenv("ARTIFACT_ROOT"),
		GitLabPackageBaseURL:      os.Getenv("GITLAB_PACKAGE_BASE_URL"),
		GitLabPackageToken:        os.Getenv("GITLAB_PACKAGE_TOKEN"),
		LSAPCTLBuildCmd:           os.Getenv("LSAPCTL_BUILD_CMD"),
		LinuxPackagerCmd:          os.Getenv("LINUX_PACKAGER_CMD"),
		WindowsPackagerCmd:        os.Getenv("WINDOWS_PACKAGER_CMD"),
		WindowsSigningCmd:         os.Getenv("WINDOWS_SIGNING_CMD"),
		AuthEnabled:               env("AUTH_ENABLED", "false") == "true",
		AuthAdminToken:            os.Getenv("AUTH_ADMIN_TOKEN"),
		AuthOperatorToken:         os.Getenv("AUTH_OPERATOR_TOKEN"),
		AuthQAToken:               os.Getenv("AUTH_QA_TOKEN"),
		AuthProductToken:          os.Getenv("AUTH_PRODUCT_TOKEN"),
		AuthViewerToken:            os.Getenv("AUTH_VIEWER_TOKEN"),
		AuthRunnerToken:            os.Getenv("AUTH_RUNNER_TOKEN"),
		AuthBootstrapAdminUsername: os.Getenv("AUTH_BOOTSTRAP_ADMIN_USERNAME"),
		AuthBootstrapAdminPassword: os.Getenv("AUTH_BOOTSTRAP_ADMIN_PASSWORD"),
		RunnerAuthTokenFile:       env("PACKAGING_API_TOKEN_FILE", "vela-runner-auth"),
		RunnerAuthRequired:        env("RUNNER_AUTH_REQUIRED", "false") == "true",
		RunnerCapabilityTTL:       envDuration("RUNNER_CAPABILITY_TTL_SECONDS", 900),
		RunnerExecutionHMACKey:    os.Getenv("RUNNER_EXECUTION_HMAC_KEY"),
		OIDCIssuer:                os.Getenv("OIDC_ISSUER"),
		OIDCAuthorizationURL:      os.Getenv("OIDC_AUTHORIZATION_URL"),
		OIDCAudience:              os.Getenv("OIDC_AUDIENCE"),
		OIDCJWKSURL:               os.Getenv("OIDC_JWKS_URL"),
		OIDCTokenURL:              os.Getenv("OIDC_TOKEN_URL"),
		OIDCClientID:              os.Getenv("OIDC_CLIENT_ID"),
		OIDCClientSecret:          os.Getenv("OIDC_CLIENT_SECRET"),
		OIDCScope:                 env("OIDC_SCOPE", "openid profile email"),
		OIDCResponseType:          env("OIDC_RESPONSE_TYPE", "code"),
		OIDCRoleClaim:             env("OIDC_ROLE_CLAIM", "roles"),
		OIDCSubjectClaim:          env("OIDC_SUBJECT_CLAIM", "sub"),
		OIDCAdminRole:             env("OIDC_ADMIN_ROLE", "admin"),
		OIDCOperatorRole:          env("OIDC_OPERATOR_ROLE", "operator"),
		OIDCQARole:                env("OIDC_QA_ROLE", "qa"),
		OIDCProductRole:           env("OIDC_PRODUCT_ROLE", "product"),
		OIDCViewerRole:            env("OIDC_VIEWER_ROLE", "viewer"),
		AuthSessionHMACKey:        os.Getenv("AUTH_SESSION_HMAC_KEY"),
		AuthSessionTTL:            envDuration("AUTH_SESSION_TTL_SECONDS", 3600),
		AuthSessionStoreEnabled:   env("AUTH_SESSION_STORE_ENABLED", "false") == "true",
		AuditArchiveHMACKey:       os.Getenv("AUDIT_ARCHIVE_HMAC_KEY"),
		AuditArchiveHMACKeyID:     os.Getenv("AUDIT_ARCHIVE_HMAC_KEY_ID"),
		AuditArchiveRetentionMode: env("AUDIT_ARCHIVE_RETENTION_MODE", ""),
		AuditArchiveRetentionDays: envInt("AUDIT_ARCHIVE_RETENTION_DAYS", 0),
		AuditArchiveLegalHold:     env("AUDIT_ARCHIVE_LEGAL_HOLD", "false") == "true",
		SecretBackend:             env("SECRET_BACKEND", "env"),
		SecretFile:                os.Getenv("SECRET_FILE"),
		SecretAllowedFileDir:      os.Getenv("SECRET_ALLOWED_FILE_DIR"),
		SecretEnvPrefix:           env("SECRET_ENV_PREFIX", "PACKAGING_SECRET_"),
		SOPSFile:                  os.Getenv("SOPS_FILE"),
		SOPSCommand:               env("SOPS_COMMAND", "sops"),
		SOPSSecretField:           env("SOPS_SECRET_FIELD", "value"),
		NomadVariablePathPrefix:   env("NOMAD_VARIABLE_PATH_PREFIX", "packaging/secrets"),
		NomadVariableItemKey:      env("NOMAD_VARIABLE_ITEM_KEY", "value"),
		VaultAddr:                 os.Getenv("VAULT_ADDR"),
		VaultToken:                os.Getenv("VAULT_TOKEN"),
		VaultNamespace:            os.Getenv("VAULT_NAMESPACE"),
		VaultKVMount:              env("VAULT_KV_MOUNT", "secret"),
		VaultSecretField:          env("VAULT_SECRET_FIELD", "value"),

		GitLabPackageAllowedProjects:     envList("GITLAB_PACKAGE_ALLOWED_PROJECTS"),
		GitLabPackageRequireSHA256:       env("GITLAB_PACKAGE_REQUIRE_SHA256", "false") == "true",
		GitLabPackageMaxBytes:            envInt64("GITLAB_PACKAGE_MAX_BYTES", 1<<30),
		GitLabPackageTimeout:             envDuration("GITLAB_PACKAGE_TIMEOUT_SECONDS", 30),
		GitLabProviderID:                 env("GITLAB_PROVIDER_ID", "default"),
		GitLabProviderName:               env("GITLAB_PROVIDER_NAME", env("GITLAB_PROVIDER_ID", "default")),
		GitLabProviderAuthMode:           strings.ToLower(strings.TrimSpace(env("GITLAB_PROVIDER_AUTH_MODE", "private-token"))),
		GitLabProviderUsername:           strings.TrimSpace(os.Getenv("GITLAB_PROVIDER_USERNAME")),
		GitLabProviderSecretRef:          os.Getenv("GITLAB_PROVIDER_SECRET_REF"),
		GitLabLegacyTokenPolicy:          strings.ToLower(strings.TrimSpace(env("GITLAB_LEGACY_TOKEN_POLICY", "warn"))),
		GitLabReadinessProject:           strings.TrimSpace(os.Getenv("GITLAB_PROVIDER_READINESS_PROJECT")),
		GitLabReadinessCacheTTL:          envDuration("GITLAB_READINESS_CACHE_SECONDS", 30),
		GitLabMaxConcurrentRequests:      envInt("GITLAB_MAX_CONCURRENT_REQUESTS", 8),
		GitLabRequestsPerSecond:          envInt("GITLAB_REQUESTS_PER_SECOND", 10),
		GitLabRetryMaxAttempts:           envInt("GITLAB_RETRY_MAX_ATTEMPTS", 3),
		GitLabCircuitFailureThreshold:    envInt("GITLAB_CIRCUIT_FAILURE_THRESHOLD", 5),
		GitLabCircuitOpenDuration:        envDuration("GITLAB_CIRCUIT_OPEN_SECONDS", 30),
		GitLabCatalogCacheTTL:            envDuration("GITLAB_CATALOG_CACHE_SECONDS", 15),
		GitLabRegistryUsername:           env("GITLAB_REGISTRY_USERNAME", "oauth2"),
		GitLabRegistryScheme:             strings.ToLower(strings.TrimSpace(os.Getenv("GITLAB_REGISTRY_SCHEME"))),
		GitLabRegistryMaxBytes:           envInt64("GITLAB_REGISTRY_MAX_BYTES", 8<<30),
		GitLabRegistryAllowedPlatforms:   envListDefault("GITLAB_REGISTRY_ALLOWED_PLATFORMS", []string{"linux/amd64", "linux/arm64"}),
		GitLabWebhookSecret:              os.Getenv("GITLAB_WEBHOOK_SECRET"),
		GitLabWebhookSecretRef:           os.Getenv("GITLAB_WEBHOOK_SECRET_REF"),
		GitLabWebhookURL:                 strings.TrimSpace(os.Getenv("GITLAB_WEBHOOK_URL")),
		GitLabWebhookManagementSecretRef: strings.TrimSpace(os.Getenv("GITLAB_WEBHOOK_MANAGEMENT_SECRET_REF")),
		GitLabAutomationRulesJSON:        os.Getenv("GITLAB_AUTOMATION_RULES_JSON"),
		GitLabStatusWriteback:            env("GITLAB_STATUS_WRITEBACK", "false") == "true",
		GitLabRequireSecretRefs:          env("GITLAB_REQUIRE_SECRET_REFS", "false") == "true",
		ComponentSourceBindingsFile:      env("COMPONENT_SOURCE_BINDINGS_FILE", filepath.Join(env("PRODUCTS_DIR", "../products"), "source-bindings.json")),
	}
}

func artifactStoreDefault() string {
	if envFirst("S3_ENDPOINT", "MINIO_ENDPOINT") != "" {
		return "s3"
	}
	return "local"
}

func (c Config) EffectiveS3Endpoint() string {
	return firstNonEmpty(c.S3Endpoint, c.MinIOEndpoint)
}

func (c Config) EffectiveS3AccessKey() string {
	return firstNonEmpty(c.S3AccessKey, c.MinIOAccessKey)
}

func (c Config) EffectiveS3SecretKey() string {
	return firstNonEmpty(c.S3SecretKey, c.MinIOSecretKey)
}

func (c Config) EffectiveS3Bucket() string {
	return firstNonEmpty(c.S3Bucket, c.MinIOBucket, "packaging-artifacts")
}

func (c Config) EffectiveS3PublicURL() string {
	return firstNonEmpty(c.S3PublicURL, c.MinIOPublicURL)
}

func (c Config) EffectiveS3UseSSL() bool {
	if c.S3Endpoint != "" || c.S3UseSSL {
		return c.S3UseSSL
	}
	return c.MinIOUseSSL
}

func env(key string, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func envFirst(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func envFirstDefault(fallback string, keys ...string) string {
	if value := envFirst(keys...); value != "" {
		return value
	}
	return fallback
}

func envBoolFirst(fallback bool, keys ...string) bool {
	for _, key := range keys {
		if value, ok := os.LookupEnv(key); ok {
			return strings.EqualFold(strings.TrimSpace(value), "true")
		}
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envHours(key string, fallbackHours int) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return time.Duration(fallbackHours) * time.Hour
	}
	hours, err := strconv.Atoi(value)
	if err != nil || hours < 0 {
		return time.Duration(fallbackHours) * time.Hour
	}
	if hours == 0 {
		return 0
	}
	return time.Duration(hours) * time.Hour
}

func envPositiveInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func envDuration(key string, fallbackSeconds int) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return time.Duration(fallbackSeconds) * time.Second
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return time.Duration(fallbackSeconds) * time.Second
	}
	return time.Duration(seconds) * time.Second
}

func envDays(key string, fallbackDays int) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return time.Duration(fallbackDays) * 24 * time.Hour
	}
	days, err := strconv.Atoi(value)
	if err != nil || days < 0 {
		return time.Duration(fallbackDays) * 24 * time.Hour
	}
	if days == 0 {
		return 0
	}
	return time.Duration(days) * 24 * time.Hour
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func envInt64(key string, fallback int64) int64 {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func envList(key string) []string {
	values := []string{}
	for _, value := range strings.Split(os.Getenv(key), ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func envListDefault(key string, fallback []string) []string {
	values := envList(key)
	if len(values) == 0 {
		return append([]string(nil), fallback...)
	}
	return values
}

func envLowerList(key string) []string {
	var values []string
	for _, value := range strings.Split(os.Getenv(key), ",") {
		if value = strings.ToLower(strings.TrimSpace(value)); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func envCORSAllowedOrigins(dryRun bool) []string {
	raw, ok := os.LookupEnv("CORS_ALLOWED_ORIGINS")
	if !ok {
		if dryRun {
			return []string{"*"}
		}
		return nil
	}
	var origins []string
	for _, value := range strings.Split(raw, ",") {
		if value = strings.TrimSpace(value); value != "" {
			origins = append(origins, value)
		}
	}
	return origins
}
