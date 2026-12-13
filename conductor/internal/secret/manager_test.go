package secret

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func assertPolicyViolation(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected SECRET_BACKEND_POLICY_VIOLATION error, got nil")
	}
	var appErr *apperr.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *apperr.AppError, got %T: %v", err, err)
	}
	if appErr.Kind != apperr.KindValidation || appErr.Code != "SECRET_BACKEND_POLICY_VIOLATION" {
		t.Fatalf("expected validation SECRET_BACKEND_POLICY_VIOLATION, got kind=%q code=%q msg=%q", appErr.Kind, appErr.Code, appErr.Message)
	}
}

func TestManagerHotSwitchesWithoutPersistingBootstrapCredentials(t *testing.T) {
	t.Setenv("PACKAGING_SECRET_DEMO", "from-env")
	allowedDir := t.TempDir()
	manager, err := NewManager(config.Config{
		SecretBackend:        "env",
		SecretEnvPrefix:      "PACKAGING_SECRET_",
		SecretAllowedFileDir: allowedDir,
		VaultToken:           "bootstrap-vault-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	if value, err := manager.ResolveRef("secret:demo"); err != nil || value != "from-env" {
		t.Fatalf("unexpected bootstrap resolution value=%q err=%v", value, err)
	}
	file := filepath.Join(allowedDir, "secrets.json")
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
	manager, err := NewManager(config.Config{SecretBackend: "env", VaultAddr: "https://vault.test"})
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

func TestConfigLoadsSecretAllowedFileDir(t *testing.T) {
	want := filepath.Join(t.TempDir(), "secrets")
	t.Setenv("SECRET_ALLOWED_FILE_DIR", want)
	cfg := config.Load()
	if cfg.SecretAllowedFileDir != want {
		t.Fatalf("expected SecretAllowedFileDir=%q, got %q", want, cfg.SecretAllowedFileDir)
	}
}

func TestManagerSOPSTrustBoundary(t *testing.T) {
	original := runSOPSDecrypt
	t.Cleanup(func() { runSOPSDecrypt = original })

	var decryptCalls atomic.Int32
	var gotCmd string
	runSOPSDecrypt = func(command string, file string) ([]byte, error) {
		decryptCalls.Add(1)
		gotCmd = command
		return []byte(`{"demo":"sops-value"}`), nil
	}

	allowedDir := t.TempDir()
	sopsFile := filepath.Join(allowedDir, "secrets.enc.json")
	if err := os.WriteFile(sopsFile, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	manager, err := NewManager(config.Config{
		SecretBackend:        "env",
		SOPSCommand:          "/usr/local/bin/sops-custom",
		SecretAllowedFileDir: allowedDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, badCmd := range []string{"/bin/sh", "cmd.exe", "python", "sops --foo", "sops\n", "/usr/bin/sops"} {
		bad := domain.SecretBackendSettings{Backend: "sops", SOPSCommand: badCmd, SOPSFile: sopsFile}
		assertPolicyViolation(t, manager.TestSettings(bad, "secret:demo"))
		assertPolicyViolation(t, manager.ApplySettings(bad))
	}
	if decryptCalls.Load() != 0 {
		t.Fatalf("disallowed sopsCommand must never invoke runSOPSDecrypt, got %d calls", decryptCalls.Load())
	}

	// Empty sopsCommand normalizes to bootstrap SOPSCommand.
	if err := manager.TestSettings(domain.SecretBackendSettings{Backend: "sops", SOPSFile: sopsFile}, "secret:demo"); err != nil {
		t.Fatalf("expected empty sopsCommand to use bootstrap command, got %v", err)
	}
	if gotCmd != "/usr/local/bin/sops-custom" {
		t.Fatalf("expected bootstrap sops command, got %q", gotCmd)
	}

	// Literal "sops" and exact bootstrap match are allowed.
	if err := manager.ApplySettings(domain.SecretBackendSettings{Backend: "sops", SOPSCommand: "sops", SOPSFile: sopsFile}); err != nil {
		t.Fatalf("expected literal sops command to succeed, got %v", err)
	}
	if manager.Settings().SOPSCommand != "sops" {
		t.Fatalf("unexpected sopsCommand: %q", manager.Settings().SOPSCommand)
	}
	if err := manager.ApplySettings(domain.SecretBackendSettings{Backend: "sops", SOPSCommand: "/usr/local/bin/sops-custom", SOPSFile: sopsFile}); err != nil {
		t.Fatalf("expected bootstrap sops command to succeed, got %v", err)
	}
}

func TestManagerVaultAndNomadSameOriginTrustBoundary(t *testing.T) {
	var attackerHits atomic.Int32
	attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attackerHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer attacker.Close()

	vaultSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/token/lookup-self" {
			_, _ = w.Write([]byte(`{"data":{"id":"ok"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"data":{"custom":"vault-secret"}}}`))
	}))
	defer vaultSrv.Close()

	nomadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/acl/token/self" {
			_, _ = w.Write([]byte(`{"AccessorID":"ok"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Items":{"custom":"nomad-secret"}}`))
	}))
	defer nomadSrv.Close()

	// Without bootstrap VaultAddr/NomadAddr, API must refuse enabling Vault/Nomad.
	noAddrMgr, err := NewManager(config.Config{SecretBackend: "env", VaultToken: "vt", NomadToken: "nt"})
	if err != nil {
		t.Fatal(err)
	}
	assertPolicyViolation(t, noAddrMgr.TestSettings(domain.SecretBackendSettings{Backend: "vault", VaultAddr: attacker.URL}, ""))
	assertPolicyViolation(t, noAddrMgr.ApplySettings(domain.SecretBackendSettings{Backend: "vault", VaultAddr: attacker.URL}))
	assertPolicyViolation(t, noAddrMgr.TestSettings(domain.SecretBackendSettings{Backend: "nomad", NomadAddr: attacker.URL}, ""))
	assertPolicyViolation(t, noAddrMgr.ApplySettings(domain.SecretBackendSettings{Backend: "nomad", NomadAddr: attacker.URL}))

	mgr, err := NewManager(config.Config{
		SecretBackend: "env",
		VaultAddr:     vaultSrv.URL,
		VaultToken:    "secret-vault-token",
		NomadAddr:     nomadSrv.URL,
		NomadToken:    "secret-nomad-token",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Cross-origin, userinfo, control chars, and traversal metadata must be blocked with zero requests to attacker.
	badVault := []domain.SecretBackendSettings{
		{Backend: "vault", VaultAddr: attacker.URL},
		{Backend: "vault-kv2", VaultAddr: "http://127.0.0.1:9999"},
		{Backend: "vault", VaultAddr: "http://user:pass@127.0.0.1:8200"},
		{Backend: "vault", VaultAddr: vaultSrv.URL + "\n"},
		{Backend: "vault", VaultAddr: vaultSrv.URL + "?x=1"},
		{Backend: "vault", VaultAddr: vaultSrv.URL, VaultNamespace: "../escape"},
		{Backend: "vault", VaultAddr: vaultSrv.URL, VaultKVMount: "kv/../other"},
		{Backend: "vault", VaultAddr: vaultSrv.URL, VaultSecretField: "val\x00ue"},
	}
	for _, s := range badVault {
		assertPolicyViolation(t, mgr.TestSettings(s, ""))
		assertPolicyViolation(t, mgr.ApplySettings(s))
	}

	badNomad := []domain.SecretBackendSettings{
		{Backend: "nomad", NomadAddr: attacker.URL},
		{Backend: "nomad-var", NomadAddr: "http://127.0.0.1:9999"},
		{Backend: "nomad", NomadAddr: "http://user:pass@127.0.0.1:4646"},
		{Backend: "nomad", NomadAddr: nomadSrv.URL, NomadVariablePathPrefix: "../escape"},
		{Backend: "nomad", NomadAddr: nomadSrv.URL, NomadNamespace: "bad\nns"},
		{Backend: "nomad", NomadAddr: nomadSrv.URL, NomadRegion: ".."},
		{Backend: "nomad", NomadAddr: nomadSrv.URL, NomadVariableItemKey: "k\x00"},
	}
	for _, s := range badNomad {
		assertPolicyViolation(t, mgr.TestSettings(s, ""))
		assertPolicyViolation(t, mgr.ApplySettings(s))
	}

	if attackerHits.Load() != 0 {
		t.Fatalf("attacker server must receive zero requests, got %d", attackerHits.Load())
	}

	// Empty VaultAddr backfills bootstrap VaultAddr; same-origin metadata updates succeed.
	if err := mgr.TestSettings(domain.SecretBackendSettings{
		Backend:          "vault",
		VaultNamespace:   "team-a",
		VaultKVMount:     "kv",
		VaultSecretField: "custom",
	}, "secret:demo"); err != nil {
		t.Fatalf("expected same-origin vault test to succeed, got %v", err)
	}
	if err := mgr.ApplySettings(domain.SecretBackendSettings{
		Backend:          "vault",
		VaultNamespace:   "team-a",
		VaultKVMount:     "kv",
		VaultSecretField: "custom",
	}); err != nil {
		t.Fatalf("expected same-origin vault apply to succeed, got %v", err)
	}
	if mgr.Settings().VaultAddr != vaultSrv.URL {
		t.Fatalf("expected backfilled VaultAddr=%q, got %q", vaultSrv.URL, mgr.Settings().VaultAddr)
	}

	// Empty NomadAddr backfills bootstrap NomadAddr; same-origin metadata updates succeed.
	if err := mgr.TestSettings(domain.SecretBackendSettings{
		Backend:                 "nomad",
		NomadNamespace:          "packaging",
		NomadRegion:             "global",
		NomadVariablePathPrefix: "platform/secrets",
		NomadVariableItemKey:    "custom",
	}, "secret:demo"); err != nil {
		t.Fatalf("expected same-origin nomad test to succeed, got %v", err)
	}
	if err := mgr.ApplySettings(domain.SecretBackendSettings{
		Backend:                 "nomad",
		NomadNamespace:          "packaging",
		NomadRegion:             "global",
		NomadVariablePathPrefix: "platform/secrets",
		NomadVariableItemKey:    "custom",
	}); err != nil {
		t.Fatalf("expected same-origin nomad apply to succeed, got %v", err)
	}
	if mgr.Settings().NomadAddr != nomadSrv.URL {
		t.Fatalf("expected backfilled NomadAddr=%q, got %q", nomadSrv.URL, mgr.Settings().NomadAddr)
	}
}

func TestManagerFilePathTrustBoundary(t *testing.T) {
	root := t.TempDir()
	allowedDir := filepath.Join(root, "allowed")
	extraDir := filepath.Join(root, "extra")
	outsideDir := filepath.Join(root, "outside")
	for _, dir := range []string{allowedDir, extraDir, outsideDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bootFile := filepath.Join(allowedDir, "bootstrap.json")
	siblingFile := filepath.Join(allowedDir, "sibling.json")
	extraFile := filepath.Join(extraDir, "extra.json")
	outsideFile := filepath.Join(outsideDir, "outside.json")
	for _, f := range []string{bootFile, siblingFile, extraFile, outsideFile} {
		if err := os.WriteFile(f, []byte(`{"demo":"ok"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// No bootstrap file and no SECRET_ALLOWED_FILE_DIR -> reject arbitrary path.
	unconfiguredMgr, err := NewManager(config.Config{SecretBackend: "env"})
	if err != nil {
		t.Fatal(err)
	}
	assertPolicyViolation(t, unconfiguredMgr.TestSettings(domain.SecretBackendSettings{Backend: "file", SecretFile: outsideFile}, ""))
	assertPolicyViolation(t, unconfiguredMgr.ApplySettings(domain.SecretBackendSettings{Backend: "file", SecretFile: outsideFile}))

	// Bootstrap file + SECRET_ALLOWED_FILE_DIR (list): allows bootstrap dir & extra dir, rejects escapes.
	mgr, err := NewManager(config.Config{
		SecretBackend:        "file",
		SecretFile:           bootFile,
		SecretAllowedFileDir: extraDir + string(os.PathListSeparator) + allowedDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.TestSettings(domain.SecretBackendSettings{Backend: "file", SecretFile: siblingFile}, "secret:demo"); err != nil {
		t.Fatalf("expected sibling file in bootstrap dir to succeed, got %v", err)
	}
	if err := mgr.TestSettings(domain.SecretBackendSettings{Backend: "file", SecretFile: extraFile}, "secret:demo"); err != nil {
		t.Fatalf("expected file in SECRET_ALLOWED_FILE_DIR to succeed, got %v", err)
	}

	for _, badPath := range []string{
		"",
		"/etc/passwd",
		outsideFile,
		filepath.Join(allowedDir, "..", "outside", "outside.json"),
		allowedDir, // directory itself
		siblingFile + "\x00.json",
		siblingFile + "\n",
	} {
		assertPolicyViolation(t, mgr.TestSettings(domain.SecretBackendSettings{Backend: "file", SecretFile: badPath}, ""))
		assertPolicyViolation(t, mgr.ApplySettings(domain.SecretBackendSettings{Backend: "file", SecretFile: badPath}))
	}

	// Symlink escape inside allowedDir pointing to outsideFile must be rejected.
	linkPath := filepath.Join(allowedDir, "escape-link.json")
	if err := os.Symlink(outsideFile, linkPath); err == nil {
		assertPolicyViolation(t, mgr.TestSettings(domain.SecretBackendSettings{Backend: "file", SecretFile: linkPath}, ""))
		assertPolicyViolation(t, mgr.ApplySettings(domain.SecretBackendSettings{Backend: "file", SecretFile: linkPath}))
	}
}

func TestManagerResolveBuildAndSecretEnvPrefixHotReload(t *testing.T) {
	t.Setenv("PACKAGING_SECRET_DB_PASSWORD", "env-pass")
	t.Setenv("CUSTOM_SECRET_DB_PASSWORD", "custom-env-pass")
	allowedDir := t.TempDir()
	file := filepath.Join(allowedDir, "secrets.json")
	if err := os.WriteFile(file, []byte(`{"db/password":"file-pass"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(config.Config{
		SecretBackend:        "env",
		SecretAllowedFileDir: allowedDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := mgr.SecretEnvPrefix(); got != "PACKAGING_SECRET_" {
		t.Fatalf("expected default SecretEnvPrefix PACKAGING_SECRET_, got %q", got)
	}

	build := domain.Build{
		ID: "build-secret-mgr",
		FinalConfig: map[string]any{
			"database": map[string]any{"password": "secret:db/password"},
		},
	}
	resolved, err := mgr.ResolveBuild(build)
	if err != nil {
		t.Fatal(err)
	}
	if resolved["PACKAGING_SECRET_DB_PASSWORD"] != "env-pass" {
		t.Fatalf("unexpected initial resolved build secrets: %#v", resolved)
	}

	if err := mgr.ApplySettings(domain.SecretBackendSettings{
		Backend:   "env",
		EnvPrefix: "CUSTOM_SECRET_",
	}); err != nil {
		t.Fatal(err)
	}
	if got := mgr.SecretEnvPrefix(); got != "CUSTOM_SECRET_" {
		t.Fatalf("expected updated SecretEnvPrefix CUSTOM_SECRET_, got %q", got)
	}
	resolved, err = mgr.ResolveBuild(build)
	if err != nil {
		t.Fatal(err)
	}
	if resolved["CUSTOM_SECRET_DB_PASSWORD"] != "custom-env-pass" {
		t.Fatalf("unexpected resolved build secrets after prefix change: %#v", resolved)
	}

	if err := mgr.ApplySettings(domain.SecretBackendSettings{
		Backend:    "file",
		SecretFile: file,
		EnvPrefix:  "FILE_SECRET_",
	}); err != nil {
		t.Fatal(err)
	}
	if got := mgr.SecretEnvPrefix(); got != "FILE_SECRET_" {
		t.Fatalf("expected updated SecretEnvPrefix FILE_SECRET_, got %q", got)
	}
	resolved, err = mgr.ResolveBuild(build)
	if err != nil {
		t.Fatal(err)
	}
	if resolved["FILE_SECRET_DB_PASSWORD"] != "file-pass" {
		t.Fatalf("unexpected resolved build secrets after file switch: %#v", resolved)
	}
}
