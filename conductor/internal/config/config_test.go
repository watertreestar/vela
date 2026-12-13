package config

import (
	"os"
	"reflect"
	"testing"
	"time"
)

func TestLoadGitLabPackagePolicy(t *testing.T) {
	t.Setenv("GITLAB_PACKAGE_ALLOWED_PROJECTS", "42, platform/*, ")
	t.Setenv("GITLAB_PACKAGE_REQUIRE_SHA256", "true")
	t.Setenv("GITLAB_PACKAGE_MAX_BYTES", "4096")
	t.Setenv("GITLAB_PACKAGE_TIMEOUT_SECONDS", "12")
	t.Setenv("GITLAB_PROVIDER_ID", "corp-gitlab")
	t.Setenv("GITLAB_PROVIDER_AUTH_MODE", "deploy-token")
	t.Setenv("GITLAB_PROVIDER_USERNAME", "gitlab+deploy-token-7")
	t.Setenv("GITLAB_PROVIDER_SECRET_REF", "secret:gitlab/corp-reader")
	t.Setenv("GITLAB_LEGACY_TOKEN_POLICY", "deny")
	t.Setenv("GITLAB_PROVIDER_READINESS_PROJECT", "42")
	t.Setenv("GITLAB_READINESS_CACHE_SECONDS", "45")
	t.Setenv("GITLAB_MAX_CONCURRENT_REQUESTS", "6")
	t.Setenv("GITLAB_REQUESTS_PER_SECOND", "12")
	t.Setenv("GITLAB_RETRY_MAX_ATTEMPTS", "4")
	t.Setenv("GITLAB_CIRCUIT_FAILURE_THRESHOLD", "7")
	t.Setenv("GITLAB_CIRCUIT_OPEN_SECONDS", "25")
	t.Setenv("GITLAB_CATALOG_CACHE_SECONDS", "20")
	t.Setenv("GITLAB_REGISTRY_USERNAME", "deploy-reader")
	t.Setenv("GITLAB_REGISTRY_SCHEME", "https")
	t.Setenv("GITLAB_REGISTRY_MAX_BYTES", "8192")
	t.Setenv("GITLAB_REGISTRY_ALLOWED_PLATFORMS", "linux/amd64, linux/arm64")
	t.Setenv("GITLAB_WEBHOOK_SECRET", "webhook-secret")
	t.Setenv("GITLAB_WEBHOOK_SECRET_REF", "secret:gitlab/webhook")
	t.Setenv("GITLAB_WEBHOOK_URL", "https://vela.example.test/api/integrations/gitlab/events/corp-gitlab")
	t.Setenv("GITLAB_WEBHOOK_MANAGEMENT_SECRET_REF", "secret:gitlab/webhook-manager")
	t.Setenv("GITLAB_AUTOMATION_RULES_JSON", `[{"providerId":"corp-gitlab","project":"42","refs":["main"]}]`)
	t.Setenv("GITLAB_STATUS_WRITEBACK", "true")
	t.Setenv("GITLAB_REQUIRE_SECRET_REFS", "true")
	t.Setenv("COMPONENT_SOURCE_BINDINGS_FILE", "/etc/vela/source-bindings.json")

	cfg := Load()
	if !reflect.DeepEqual(cfg.GitLabPackageAllowedProjects, []string{"42", "platform/*"}) {
		t.Fatalf("unexpected allowed projects: %#v", cfg.GitLabPackageAllowedProjects)
	}
	if !cfg.GitLabPackageRequireSHA256 {
		t.Fatal("expected GitLab sha256 sidecar policy to be enabled")
	}
	if cfg.GitLabPackageMaxBytes != 4096 {
		t.Fatalf("unexpected GitLab max bytes: %d", cfg.GitLabPackageMaxBytes)
	}
	if cfg.GitLabPackageTimeout != 12*time.Second {
		t.Fatalf("unexpected GitLab timeout: %s", cfg.GitLabPackageTimeout)
	}
	if cfg.GitLabProviderID != "corp-gitlab" {
		t.Fatalf("unexpected GitLab provider id: %s", cfg.GitLabProviderID)
	}
	if cfg.GitLabProviderSecretRef != "secret:gitlab/corp-reader" {
		t.Fatalf("unexpected GitLab provider secret ref: %s", cfg.GitLabProviderSecretRef)
	}
	if cfg.GitLabProviderAuthMode != "deploy-token" || cfg.GitLabProviderUsername != "gitlab+deploy-token-7" ||
		cfg.GitLabLegacyTokenPolicy != "deny" || cfg.GitLabReadinessProject != "42" || cfg.GitLabReadinessCacheTTL != 45*time.Second {
		t.Fatalf("unexpected GitLab provider auth/readiness config: %#v", cfg)
	}
	if cfg.GitLabMaxConcurrentRequests != 6 || cfg.GitLabRequestsPerSecond != 12 || cfg.GitLabRetryMaxAttempts != 4 ||
		cfg.GitLabCircuitFailureThreshold != 7 || cfg.GitLabCircuitOpenDuration != 25*time.Second || cfg.GitLabCatalogCacheTTL != 20*time.Second {
		t.Fatalf("unexpected GitLab resilience config: %#v", cfg)
	}
	if cfg.GitLabRegistryUsername != "deploy-reader" || cfg.GitLabRegistryScheme != "https" || cfg.GitLabRegistryMaxBytes != 8192 ||
		!reflect.DeepEqual(cfg.GitLabRegistryAllowedPlatforms, []string{"linux/amd64", "linux/arm64"}) {
		t.Fatalf("unexpected GitLab registry config: %#v", cfg)
	}
	if cfg.GitLabWebhookSecret != "webhook-secret" || cfg.GitLabWebhookSecretRef != "secret:gitlab/webhook" ||
		cfg.GitLabWebhookURL != "https://vela.example.test/api/integrations/gitlab/events/corp-gitlab" ||
		cfg.GitLabWebhookManagementSecretRef != "secret:gitlab/webhook-manager" ||
		cfg.GitLabAutomationRulesJSON == "" || !cfg.GitLabStatusWriteback || !cfg.GitLabRequireSecretRefs ||
		cfg.ComponentSourceBindingsFile != "/etc/vela/source-bindings.json" {
		t.Fatalf("unexpected GitLab automation config: %#v", cfg)
	}
}

func TestLoadS3ConfigurationPrefersProviderNeutralNames(t *testing.T) {
	t.Setenv("S3_ENDPOINT", "https://objects.example.test")
	t.Setenv("S3_ACCESS_KEY", "s3-access")
	t.Setenv("S3_SECRET_KEY", "s3-secret")
	t.Setenv("S3_SESSION_TOKEN", "temporary-token")
	t.Setenv("S3_BUCKET", "vela-artifacts")
	t.Setenv("S3_PUBLIC_URL", "https://cdn.example.test")
	t.Setenv("S3_REGION", "cn-north-1")
	t.Setenv("S3_FORCE_PATH_STYLE", "true")
	t.Setenv("S3_USE_IAM", "true")
	t.Setenv("MINIO_ENDPOINT", "legacy.example.test:9000")
	t.Setenv("MINIO_ACCESS_KEY", "legacy-access")
	t.Setenv("MINIO_SECRET_KEY", "legacy-secret")

	cfg := Load()
	if cfg.ArtifactStore != "s3" || cfg.S3Endpoint != "https://objects.example.test" || cfg.S3AccessKey != "s3-access" ||
		cfg.S3SecretKey != "s3-secret" || cfg.S3SessionToken != "temporary-token" || cfg.S3Bucket != "vela-artifacts" ||
		cfg.S3PublicURL != "https://cdn.example.test" || cfg.S3Region != "cn-north-1" || !cfg.S3UseSSL || !cfg.S3ForcePathStyle || !cfg.S3UseIAM {
		t.Fatalf("unexpected S3 configuration: %#v", cfg)
	}
}

func TestLoadS3ConfigurationAcceptsLegacyMinIONames(t *testing.T) {
	t.Setenv("MINIO_ENDPOINT", "127.0.0.1:9000")
	t.Setenv("MINIO_ACCESS_KEY", "legacy-access")
	t.Setenv("MINIO_SECRET_KEY", "legacy-secret")
	t.Setenv("MINIO_BUCKET", "legacy-bucket")
	t.Setenv("MINIO_USE_SSL", "true")

	cfg := Load()
	if cfg.ArtifactStore != "s3" || cfg.S3Endpoint != "127.0.0.1:9000" || cfg.S3AccessKey != "legacy-access" ||
		cfg.S3SecretKey != "legacy-secret" || cfg.S3Bucket != "legacy-bucket" || !cfg.S3UseSSL {
		t.Fatalf("unexpected legacy S3 compatibility configuration: %#v", cfg)
	}
}

func TestLoadQAAndProductAuthConfiguration(t *testing.T) {
	t.Setenv("AUTH_QA_TOKEN", "qa-token")
	t.Setenv("AUTH_PRODUCT_TOKEN", "product-token")
	t.Setenv("OIDC_QA_ROLE", "platform-qa")
	t.Setenv("OIDC_PRODUCT_ROLE", "platform-product")
	cfg := Load()
	if cfg.AuthQAToken != "qa-token" || cfg.AuthProductToken != "product-token" {
		t.Error("QA and product static tokens were not loaded")
	}
	if cfg.OIDCQARole != "platform-qa" || cfg.OIDCProductRole != "platform-product" {
		t.Fatalf("unexpected OIDC role mappings: qa=%q product=%q", cfg.OIDCQARole, cfg.OIDCProductRole)
	}
}

func TestLoadQAAndProductAuthDefaults(t *testing.T) {
	t.Setenv("AUTH_QA_TOKEN", "")
	t.Setenv("AUTH_PRODUCT_TOKEN", "")
	t.Setenv("OIDC_QA_ROLE", "")
	t.Setenv("OIDC_PRODUCT_ROLE", "")
	cfg := Load()
	if cfg.AuthQAToken != "" || cfg.AuthProductToken != "" {
		t.Error("static role tokens must not have default credentials")
	}
	if cfg.OIDCQARole != "qa" || cfg.OIDCProductRole != "product" {
		t.Fatalf("unexpected default OIDC roles: qa=%q product=%q", cfg.OIDCQARole, cfg.OIDCProductRole)
	}
}

func TestLoadPrunerDefaultsAndOverrides(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		for _, key := range []string{
			"AUTH_SESSION_PRUNE_ENABLED",
			"AUTH_SESSION_PRUNE_INTERVAL_SECONDS",
			"AUTH_SESSION_PRUNE_GRACE_HOURS",
			"UPLOAD_PRUNE_ENABLED",
			"UPLOAD_PRUNE_INTERVAL_SECONDS",
			"UPLOAD_PRUNE_BATCH_LIMIT",
		} {
			t.Setenv(key, "")
		}
		cfg := Load()
		if !cfg.AuthSessionPruneEnabled {
			t.Fatal("expected AuthSessionPruneEnabled default true")
		}
		if cfg.AuthSessionPruneInterval != 3600*time.Second {
			t.Fatalf("expected AuthSessionPruneInterval=3600s, got %s", cfg.AuthSessionPruneInterval)
		}
		if cfg.AuthSessionPruneGrace != 24*time.Hour {
			t.Fatalf("expected AuthSessionPruneGrace=24h, got %s", cfg.AuthSessionPruneGrace)
		}
		if cfg.UploadPruneEnabled {
			t.Fatal("expected UploadPruneEnabled default false")
		}
		if cfg.UploadPruneInterval != 3600*time.Second {
			t.Fatalf("expected UploadPruneInterval=3600s, got %s", cfg.UploadPruneInterval)
		}
		if cfg.UploadPruneBatchLimit != 100 {
			t.Fatalf("expected UploadPruneBatchLimit=100, got %d", cfg.UploadPruneBatchLimit)
		}
	})

	t.Run("overrides", func(t *testing.T) {
		t.Setenv("AUTH_SESSION_PRUNE_ENABLED", "false")
		t.Setenv("AUTH_SESSION_PRUNE_INTERVAL_SECONDS", "900")
		t.Setenv("AUTH_SESSION_PRUNE_GRACE_HOURS", "48")
		t.Setenv("UPLOAD_PRUNE_ENABLED", "true")
		t.Setenv("UPLOAD_PRUNE_INTERVAL_SECONDS", "1800")
		t.Setenv("UPLOAD_PRUNE_BATCH_LIMIT", "250")
		cfg := Load()
		if cfg.AuthSessionPruneEnabled {
			t.Fatal("expected AuthSessionPruneEnabled=false")
		}
		if cfg.AuthSessionPruneInterval != 900*time.Second {
			t.Fatalf("unexpected AuthSessionPruneInterval: %s", cfg.AuthSessionPruneInterval)
		}
		if cfg.AuthSessionPruneGrace != 48*time.Hour {
			t.Fatalf("unexpected AuthSessionPruneGrace: %s", cfg.AuthSessionPruneGrace)
		}
		if !cfg.UploadPruneEnabled {
			t.Fatal("expected UploadPruneEnabled=true")
		}
		if cfg.UploadPruneInterval != 1800*time.Second {
			t.Fatalf("unexpected UploadPruneInterval: %s", cfg.UploadPruneInterval)
		}
		if cfg.UploadPruneBatchLimit != 250 {
			t.Fatalf("unexpected UploadPruneBatchLimit: %d", cfg.UploadPruneBatchLimit)
		}
	})

	t.Run("invalid_values_fallback", func(t *testing.T) {
		t.Setenv("AUTH_SESSION_PRUNE_ENABLED", "not-a-bool")
		t.Setenv("AUTH_SESSION_PRUNE_INTERVAL_SECONDS", "0")
		t.Setenv("AUTH_SESSION_PRUNE_GRACE_HOURS", "-5")
		t.Setenv("UPLOAD_PRUNE_ENABLED", "not-a-bool")
		t.Setenv("UPLOAD_PRUNE_INTERVAL_SECONDS", "-10")
		t.Setenv("UPLOAD_PRUNE_BATCH_LIMIT", "0")
		cfg := Load()
		if !cfg.AuthSessionPruneEnabled || cfg.AuthSessionPruneInterval != 3600*time.Second || cfg.AuthSessionPruneGrace != 24*time.Hour {
			t.Fatalf("unexpected auth session pruner fallback: %#v", cfg)
		}
		if cfg.UploadPruneEnabled || cfg.UploadPruneInterval != 3600*time.Second || cfg.UploadPruneBatchLimit != 100 {
			t.Fatalf("unexpected upload pruner fallback: %#v", cfg)
		}
	})
}

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
}

func TestLoadSecurityHardeningDefaultsAndOverrides(t *testing.T) {
	t.Run("defaults_dry_run_true", func(t *testing.T) {
		t.Setenv("DRY_RUN", "true")
		unsetEnvForTest(t, "CORS_ALLOWED_ORIGINS")
		unsetEnvForTest(t, "MAX_JSON_BODY_BYTES")
		unsetEnvForTest(t, "NOTIFICATION_ALLOW_PRIVATE_NETWORKS")
		unsetEnvForTest(t, "NOTIFICATION_ALLOWED_HOSTS")

		cfg := Load()
		if !cfg.DryRun {
			t.Fatal("expected DryRun=true")
		}
		if !reflect.DeepEqual(cfg.CORSAllowedOrigins, []string{"*"}) {
			t.Fatalf("expected wildcard CORS in dry-run when unset, got %#v", cfg.CORSAllowedOrigins)
		}
		if cfg.MaxJSONBodyBytes != 4<<20 {
			t.Fatalf("expected default MaxJSONBodyBytes=%d, got %d", 4<<20, cfg.MaxJSONBodyBytes)
		}
		if cfg.NotificationAllowPrivateNetworks {
			t.Fatal("expected NotificationAllowPrivateNetworks default false")
		}
		if len(cfg.NotificationAllowedHosts) != 0 {
			t.Fatalf("expected empty NotificationAllowedHosts by default, got %#v", cfg.NotificationAllowedHosts)
		}
	})

	t.Run("defaults_dry_run_false", func(t *testing.T) {
		t.Setenv("DRY_RUN", "false")
		unsetEnvForTest(t, "CORS_ALLOWED_ORIGINS")
		unsetEnvForTest(t, "MAX_JSON_BODY_BYTES")
		unsetEnvForTest(t, "NOTIFICATION_ALLOW_PRIVATE_NETWORKS")
		unsetEnvForTest(t, "NOTIFICATION_ALLOWED_HOSTS")

		cfg := Load()
		if cfg.DryRun {
			t.Fatal("expected DryRun=false")
		}
		if cfg.CORSAllowedOrigins != nil {
			t.Fatalf("expected nil CORSAllowedOrigins (same-origin) when DRY_RUN=false and unset, got %#v", cfg.CORSAllowedOrigins)
		}
		if cfg.MaxJSONBodyBytes != 4<<20 {
			t.Fatalf("expected default MaxJSONBodyBytes=%d, got %d", 4<<20, cfg.MaxJSONBodyBytes)
		}
		if cfg.NotificationAllowPrivateNetworks {
			t.Fatal("expected NotificationAllowPrivateNetworks default false")
		}
		if len(cfg.NotificationAllowedHosts) != 0 {
			t.Fatalf("expected empty NotificationAllowedHosts by default, got %#v", cfg.NotificationAllowedHosts)
		}
	})

	t.Run("explicit_empty_cors_honored_in_dry_run", func(t *testing.T) {
		t.Setenv("DRY_RUN", "true")
		t.Setenv("CORS_ALLOWED_ORIGINS", "")

		cfg := Load()
		if len(cfg.CORSAllowedOrigins) != 0 {
			t.Fatalf("expected explicit empty CORS_ALLOWED_ORIGINS to disable wildcard even in dry-run, got %#v", cfg.CORSAllowedOrigins)
		}
	})

	t.Run("explicit_overrides", func(t *testing.T) {
		t.Setenv("DRY_RUN", "false")
		t.Setenv("CORS_ALLOWED_ORIGINS", " https://studio.example.com , https://ops.example.com:8443 , ")
		t.Setenv("MAX_JSON_BODY_BYTES", "1048576")
		t.Setenv("NOTIFICATION_ALLOW_PRIVATE_NETWORKS", "true")
		t.Setenv("NOTIFICATION_ALLOWED_HOSTS", " Hook.Internal , 10.0.0.5:8443 , ")

		cfg := Load()
		if !reflect.DeepEqual(cfg.CORSAllowedOrigins, []string{"https://studio.example.com", "https://ops.example.com:8443"}) {
			t.Fatalf("unexpected CORSAllowedOrigins: %#v", cfg.CORSAllowedOrigins)
		}
		if cfg.MaxJSONBodyBytes != 1048576 {
			t.Fatalf("unexpected MaxJSONBodyBytes: %d", cfg.MaxJSONBodyBytes)
		}
		if !cfg.NotificationAllowPrivateNetworks {
			t.Fatal("expected NotificationAllowPrivateNetworks=true")
		}
		if !reflect.DeepEqual(cfg.NotificationAllowedHosts, []string{"hook.internal", "10.0.0.5:8443"}) {
			t.Fatalf("unexpected NotificationAllowedHosts: %#v", cfg.NotificationAllowedHosts)
		}
	})

	t.Run("invalid_overrides_fallback", func(t *testing.T) {
		t.Setenv("MAX_JSON_BODY_BYTES", "-10")
		t.Setenv("NOTIFICATION_ALLOW_PRIVATE_NETWORKS", "not-a-bool")
		cfg := Load()
		if cfg.MaxJSONBodyBytes != 4<<20 {
			t.Fatalf("expected fallback MaxJSONBodyBytes=%d, got %d", 4<<20, cfg.MaxJSONBodyBytes)
		}
		if cfg.NotificationAllowPrivateNetworks {
			t.Fatal("expected fallback NotificationAllowPrivateNetworks=false")
		}
	})
}
