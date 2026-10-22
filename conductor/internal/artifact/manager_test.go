package artifact

import (
	"testing"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestManagerAppliesLocalStorageSettings(t *testing.T) {
	manager, err := NewManager(config.Config{DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings := domain.ArtifactStorageSettings{Backend: "local", CredentialMode: "bootstrap"}
	if err := manager.TestStorageSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := manager.ApplyStorageSettings(settings); err != nil {
		t.Fatal(err)
	}
	if current := manager.StorageSettings(); current.Backend != "local" || current.Origin != "managed" {
		t.Fatalf("unexpected active settings: %#v", current)
	}
}

func TestManagerResolvesS3CredentialReferencesWithoutPersistingValues(t *testing.T) {
	manager := &Manager{
		base: config.Config{DataDir: t.TempDir(), ArtifactStore: "local"},
		resolve: func(ref string) (string, error) {
			return map[string]string{"secret:s3/access": "access", "secret:s3/secret": "secret"}[ref], nil
		},
	}
	settings := domain.ArtifactStorageSettings{
		Backend: "s3", Endpoint: "objects.example.test", Bucket: "artifacts", CredentialMode: "secret-refs",
		AccessKeySecretRef: "secret:s3/access", SecretKeySecretRef: "secret:s3/secret",
	}
	cfg, err := manager.configFor(settings, true)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.S3AccessKey != "access" || cfg.S3SecretKey != "secret" || !cfg.S3DisableAutoCreateBucket {
		t.Fatalf("unexpected resolved S3 config: %#v", cfg)
	}
	if settings.AccessKeySecretRef == cfg.S3AccessKey || settings.SecretKeySecretRef == cfg.S3SecretKey {
		t.Fatal("credential values leaked into managed settings")
	}
}

func TestManagerKeepsBootstrapGitLabFallbackWhileStorageChanges(t *testing.T) {
	manager, err := NewManager(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: "https://gitlab.example.test", GitLabPackageToken: "legacy-bootstrap-token",
		GitLabProviderID: "bootstrap", GitLabLegacyTokenPolicy: "allow",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings := domain.ArtifactStorageSettings{Backend: "local", CredentialMode: "bootstrap"}
	if err := manager.TestStorageSettings(settings); err != nil {
		t.Fatalf("storage test should preserve bootstrap GitLab fallback: %v", err)
	}
	if err := manager.ApplyStorageSettings(settings); err != nil {
		t.Fatalf("storage apply should preserve bootstrap GitLab fallback: %v", err)
	}
	providers := manager.SourceProviders()
	if len(providers) != 1 || providers[0].ID != "bootstrap" || !providers[0].AuthConfigured {
		t.Fatalf("unexpected provider after storage switch: %#v", providers)
	}
}
