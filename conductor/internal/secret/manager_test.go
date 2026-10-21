package secret

import (
	"os"
	"path/filepath"
	"testing"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestManagerHotSwitchesWithoutPersistingBootstrapCredentials(t *testing.T) {
	t.Setenv("PACKAGING_SECRET_DEMO", "from-env")
	manager, err := NewManager(config.Config{SecretBackend: "env", SecretEnvPrefix: "PACKAGING_SECRET_", VaultToken: "bootstrap-vault-token"})
	if err != nil {
		t.Fatal(err)
	}
	if value, err := manager.ResolveRef("secret:demo"); err != nil || value != "from-env" {
		t.Fatalf("unexpected bootstrap resolution value=%q err=%v", value, err)
	}
	file := filepath.Join(t.TempDir(), "secrets.json")
	if err := os.WriteFile(file, []byte(`{"demo":"from-file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := domain.SecretBackendSettings{Backend: "file", SecretFile: file, Origin: "managed"}
	if err := manager.TestSettings(settings, "secret:demo"); err != nil {
		t.Fatal(err)
	}
	if err := manager.ApplySettings(settings); err != nil {
		t.Fatal(err)
	}
	if value, err := manager.ResolveRef("secret:demo"); err != nil || value != "from-file" {
		t.Fatalf("unexpected managed resolution value=%q err=%v", value, err)
	}
	current := manager.Settings()
	if current.Backend != "file" || current.SecretFile != file {
		t.Fatalf("unexpected settings: %#v", current)
	}
}

func TestManagerRejectsBackendThatCannotInitialize(t *testing.T) {
	manager, err := NewManager(config.Config{SecretBackend: "env"})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.ApplySettings(domain.SecretBackendSettings{Backend: "vault", VaultAddr: "https://vault.test"}); err == nil {
		t.Fatal("expected missing bootstrap Vault token to be rejected")
	}
	if manager.Settings().Backend != "env" {
		t.Fatal("failed apply changed active settings")
	}
}
