package config

import (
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
	t.Setenv("GITLAB_PROVIDER_SECRET_REF", "secret:gitlab/corp-reader")
	t.Setenv("GITLAB_REGISTRY_USERNAME", "deploy-reader")
	t.Setenv("GITLAB_REGISTRY_SCHEME", "https")
	t.Setenv("GITLAB_REGISTRY_MAX_BYTES", "8192")
	t.Setenv("GITLAB_REGISTRY_ALLOWED_PLATFORMS", "linux/amd64, linux/arm64")
	t.Setenv("GITLAB_WEBHOOK_SECRET", "webhook-secret")
	t.Setenv("GITLAB_WEBHOOK_SECRET_REF", "secret:gitlab/webhook")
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
	if cfg.GitLabRegistryUsername != "deploy-reader" || cfg.GitLabRegistryScheme != "https" || cfg.GitLabRegistryMaxBytes != 8192 ||
		!reflect.DeepEqual(cfg.GitLabRegistryAllowedPlatforms, []string{"linux/amd64", "linux/arm64"}) {
		t.Fatalf("unexpected GitLab registry config: %#v", cfg)
	}
	if cfg.GitLabWebhookSecret != "webhook-secret" || cfg.GitLabWebhookSecretRef != "secret:gitlab/webhook" ||
		cfg.GitLabAutomationRulesJSON == "" || !cfg.GitLabStatusWriteback || !cfg.GitLabRequireSecretRefs ||
		cfg.ComponentSourceBindingsFile != "/etc/vela/source-bindings.json" {
		t.Fatalf("unexpected GitLab automation config: %#v", cfg)
	}
}
