package secret

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestResolverFindsAndResolvesEnvSecrets(t *testing.T) {
	t.Setenv("PACKAGING_SECRET_DB_ROOT_PASSWORD", "from-env")
	resolver, err := NewResolver(config.Config{
		SecretBackend:   "env",
		SecretEnvPrefix: "PACKAGING_SECRET_",
	})
	if err != nil {
		t.Fatal(err)
	}

	values, err := resolver.ResolveBuild(secretBuild())
	if err != nil {
		t.Fatal(err)
	}
	if values["PACKAGING_SECRET_DB_ROOT_PASSWORD"] != "from-env" {
		t.Fatalf("secret not resolved: %#v", values)
	}
}

func TestResolverResolvesExplicitSecretReference(t *testing.T) {
	t.Setenv("PACKAGING_SECRET_GITLAB_CORP_READER", "provider-token")
	resolver, err := NewResolver(config.Config{SecretBackend: "env", SecretEnvPrefix: "PACKAGING_SECRET_"})
	if err != nil {
		t.Fatal(err)
	}
	value, err := resolver.ResolveRef("secret:gitlab/corp-reader")
	if err != nil || value != "provider-token" {
		t.Fatalf("explicit secret reference did not resolve: value=%q err=%v", value, err)
	}
	if _, err := resolver.ResolveRef("gitlab/corp-reader"); err == nil {
		t.Fatal("expected non-reference value to be rejected")
	}
}

func TestResolverReadsFileSecrets(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secrets.json")
	if err := os.WriteFile(file, []byte(`{"db/root-password":"from-file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	resolver, err := NewResolver(config.Config{
		SecretBackend:   "file",
		SecretFile:      file,
		SecretEnvPrefix: "PACKAGING_SECRET_",
	})
	if err != nil {
		t.Fatal(err)
	}

	values, err := resolver.ResolveBuild(secretBuild())
	if err != nil {
		t.Fatal(err)
	}
	if values["PACKAGING_SECRET_DB_ROOT_PASSWORD"] != "from-file" {
		t.Fatalf("file secret not resolved: %#v", values)
	}
}

func TestResolverReadsSOPSSecrets(t *testing.T) {
	original := runSOPSDecrypt
	t.Cleanup(func() { runSOPSDecrypt = original })
	var gotCommand string
	var gotFile string
	runSOPSDecrypt = func(command string, file string) ([]byte, error) {
		gotCommand = command
		gotFile = file
		return []byte(`{"db":{"root-password":{"value":"from-sops"}},"db/root-password":"from-exact"}`), nil
	}

	resolver, err := NewResolver(config.Config{
		SecretBackend:   "sops",
		SecretEnvPrefix: "PACKAGING_SECRET_",
		SOPSFile:        "/etc/packaging/secrets.enc.json",
		SOPSCommand:     "sops-test",
		SOPSSecretField: "value",
	})
	if err != nil {
		t.Fatal(err)
	}

	values, err := resolver.ResolveBuild(secretBuild())
	if err != nil {
		t.Fatal(err)
	}
	if values["PACKAGING_SECRET_DB_ROOT_PASSWORD"] != "from-exact" {
		t.Fatalf("sops secret not resolved by exact key precedence: %#v", values)
	}
	if gotCommand != "sops-test" || gotFile != "/etc/packaging/secrets.enc.json" {
		t.Fatalf("unexpected sops invocation: command=%q file=%q", gotCommand, gotFile)
	}
}

func TestResolverReadsNestedSOPSSecretField(t *testing.T) {
	original := runSOPSDecrypt
	t.Cleanup(func() { runSOPSDecrypt = original })
	runSOPSDecrypt = func(command string, file string) ([]byte, error) {
		return []byte(`{"db":{"root-password":{"secret":"from-nested-sops"}}}`), nil
	}

	resolver, err := NewResolver(config.Config{
		SecretBackend:   "sops",
		SecretEnvPrefix: "PACKAGING_SECRET_",
		SOPSFile:        "/etc/packaging/secrets.enc.json",
		SOPSSecretField: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}

	values, err := resolver.ResolveBuild(secretBuild())
	if err != nil {
		t.Fatal(err)
	}
	if values["PACKAGING_SECRET_DB_ROOT_PASSWORD"] != "from-nested-sops" {
		t.Fatalf("nested sops secret not resolved: %#v", values)
	}
}

func TestResolverFailsForMissingSecret(t *testing.T) {
	resolver, err := NewResolver(config.Config{
		SecretBackend:   "env",
		SecretEnvPrefix: "PACKAGING_SECRET_",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.ResolveBuild(secretBuild()); err == nil {
		t.Fatalf("expected missing secret error")
	}
}

func TestResolverReadsVaultKV2Secrets(t *testing.T) {
	var gotPath string
	var gotToken string
	var gotNamespace string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Vault-Token")
		gotNamespace = r.Header.Get("X-Vault-Namespace")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"data":{"value":"from-vault"}}}`))
	}))
	defer server.Close()

	resolver, err := NewResolver(config.Config{
		SecretBackend:    "vault",
		SecretEnvPrefix:  "PACKAGING_SECRET_",
		VaultAddr:        server.URL,
		VaultToken:       "vault-token",
		VaultNamespace:   "team-a",
		VaultKVMount:     "kv",
		VaultSecretField: "value",
	})
	if err != nil {
		t.Fatal(err)
	}

	values, err := resolver.ResolveBuild(secretBuild())
	if err != nil {
		t.Fatal(err)
	}
	if values["PACKAGING_SECRET_DB_ROOT_PASSWORD"] != "from-vault" {
		t.Fatalf("vault secret not resolved: %#v", values)
	}
	if gotPath != "/v1/kv/data/db/root-password" {
		t.Fatalf("unexpected vault path: %s", gotPath)
	}
	if gotToken != "vault-token" || gotNamespace != "team-a" {
		t.Fatalf("vault headers missing: token=%q namespace=%q", gotToken, gotNamespace)
	}
}

func TestResolverReadsNomadVariableSecrets(t *testing.T) {
	var gotPath string
	var gotToken string
	var gotNamespace string
	var gotRegion string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Nomad-Token")
		gotNamespace = r.URL.Query().Get("namespace")
		gotRegion = r.URL.Query().Get("region")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Items":{"value":"from-nomad"}}`))
	}))
	defer server.Close()

	resolver, err := NewResolver(config.Config{
		SecretBackend:           "nomad",
		SecretEnvPrefix:         "PACKAGING_SECRET_",
		NomadAddr:               server.URL,
		NomadToken:              "nomad-token",
		NomadNamespace:          "packaging",
		NomadRegion:             "global",
		NomadVariablePathPrefix: "platform/secrets",
		NomadVariableItemKey:    "value",
	})
	if err != nil {
		t.Fatal(err)
	}

	values, err := resolver.ResolveBuild(secretBuild())
	if err != nil {
		t.Fatal(err)
	}
	if values["PACKAGING_SECRET_DB_ROOT_PASSWORD"] != "from-nomad" {
		t.Fatalf("nomad variable secret not resolved: %#v", values)
	}
	if gotPath != "/v1/var/platform/secrets/db/root-password" {
		t.Fatalf("unexpected nomad variable path: %s", gotPath)
	}
	if gotToken != "nomad-token" || gotNamespace != "packaging" || gotRegion != "global" {
		t.Fatalf("nomad request context missing: token=%q namespace=%q region=%q", gotToken, gotNamespace, gotRegion)
	}
}

func TestResolverProbeVerifiesExternalBackendAuthentication(t *testing.T) {
	t.Run("vault", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/auth/token/lookup-self" || r.Header.Get("X-Vault-Token") != "vault-token" {
				http.Error(w, "unauthorized", http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte(`{"data":{"id":"safe-metadata-only"}}`))
		}))
		defer server.Close()
		resolver, err := NewResolver(config.Config{SecretBackend: "vault", VaultAddr: server.URL, VaultToken: "vault-token"})
		if err != nil {
			t.Fatal(err)
		}
		if err := resolver.Probe(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("nomad", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/acl/token/self" || r.Header.Get("X-Nomad-Token") != "nomad-token" {
				http.Error(w, "unauthorized", http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte(`{"AccessorID":"safe-metadata-only"}`))
		}))
		defer server.Close()
		resolver, err := NewResolver(config.Config{SecretBackend: "nomad", NomadAddr: server.URL, NomadToken: "nomad-token"})
		if err != nil {
			t.Fatal(err)
		}
		if err := resolver.Probe(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestResolverProbeRejectsInvalidExternalBackendCredential(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unauthorized", http.StatusForbidden)
	}))
	defer server.Close()
	resolver, err := NewResolver(config.Config{SecretBackend: "vault", VaultAddr: server.URL, VaultToken: "expired"})
	if err != nil {
		t.Fatal(err)
	}
	if err := resolver.Probe(); err == nil {
		t.Fatal("expected invalid Vault token probe to fail")
	}
}

func TestResolverVaultRequiresConfiguration(t *testing.T) {
	if _, err := NewResolver(config.Config{SecretBackend: "vault"}); err == nil {
		t.Fatalf("expected missing vault config error")
	}
	if _, err := NewResolver(config.Config{SecretBackend: "vault", VaultAddr: "http://vault.test"}); err == nil {
		t.Fatalf("expected missing vault token error")
	}
}

func TestResolverNomadRequiresConfiguration(t *testing.T) {
	if _, err := NewResolver(config.Config{SecretBackend: "nomad"}); err == nil {
		t.Fatalf("expected missing nomad config error")
	}
}

func TestResolverSOPSRequiresConfiguration(t *testing.T) {
	if _, err := NewResolver(config.Config{SecretBackend: "sops"}); err == nil {
		t.Fatalf("expected missing sops config error")
	}
}

func TestSecretRefsAreStableAndDeduplicated(t *testing.T) {
	refs := SecretRefs(secretBuild())
	if len(refs) != 1 || refs[0] != "db/root-password" {
		t.Fatalf("unexpected refs: %#v", refs)
	}
	if EnvName("db/root-password", "PACKAGING_SECRET_") != "PACKAGING_SECRET_DB_ROOT_PASSWORD" {
		t.Fatalf("unexpected env name")
	}
}

func TestResolverBlocksCrossOriginRedirectsAndProtectsTokens(t *testing.T) {
	var attackerHits atomic.Int32
	attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attackerHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer attacker.Close()

	t.Run("vault cross-origin redirect blocked", func(t *testing.T) {
		vaultSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, attacker.URL+"/steal", http.StatusFound)
		}))
		defer vaultSrv.Close()

		resolver, err := NewResolver(config.Config{
			SecretBackend: "vault",
			VaultAddr:     vaultSrv.URL,
			VaultToken:    "super-secret-vault-token",
		})
		if err != nil {
			t.Fatal(err)
		}
		if resolver.httpClient == nil || resolver.httpClient.Timeout != 10*time.Second {
			t.Fatalf("expected 10s http client timeout, got %#v", resolver.httpClient)
		}
		if err := resolver.Probe(); err == nil {
			t.Fatal("expected Vault cross-origin redirect probe to fail")
		}
		if _, err := resolver.ResolveRef("secret:db/password"); err == nil {
			t.Fatal("expected Vault cross-origin redirect resolve to fail")
		}
		if attackerHits.Load() != 0 {
			t.Fatalf("attacker received %d redirected requests", attackerHits.Load())
		}
	})

	t.Run("nomad cross-origin redirect blocked", func(t *testing.T) {
		nomadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, attacker.URL+"/steal", http.StatusFound)
		}))
		defer nomadSrv.Close()

		resolver, err := NewResolver(config.Config{
			SecretBackend: "nomad",
			NomadAddr:     nomadSrv.URL,
			NomadToken:    "super-secret-nomad-token",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := resolver.Probe(); err == nil {
			t.Fatal("expected Nomad cross-origin redirect probe to fail")
		}
		if _, err := resolver.ResolveRef("secret:db/password"); err == nil {
			t.Fatal("expected Nomad cross-origin redirect resolve to fail")
		}
		if attackerHits.Load() != 0 {
			t.Fatalf("attacker received %d redirected requests", attackerHits.Load())
		}
	})

	t.Run("same-origin redirect allowed", func(t *testing.T) {
		vaultSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/auth/token/lookup-self" {
				http.Redirect(w, r, "/v1/auth/token/lookup-self-ok", http.StatusFound)
				return
			}
			_, _ = w.Write([]byte(`{"data":{"id":"ok"}}`))
		}))
		defer vaultSrv.Close()

		resolver, err := NewResolver(config.Config{
			SecretBackend: "vault",
			VaultAddr:     vaultSrv.URL,
			VaultToken:    "vault-token",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := resolver.Probe(); err != nil {
			t.Fatalf("expected same-origin redirect to succeed, got %v", err)
		}
	})
}

func TestResolverRejectsOversizedExternalSecretResponses(t *testing.T) {
	oversized := `{"data":{"data":{"value":"` + strings.Repeat("a", maxSecretResponseBytes+1024) + `"}}}`
	vaultSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(oversized))
	}))
	defer vaultSrv.Close()

	vaultResolver, err := NewResolver(config.Config{SecretBackend: "vault", VaultAddr: vaultSrv.URL, VaultToken: "vt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vaultResolver.ResolveRef("secret:big"); err == nil {
		t.Fatal("expected oversized Vault response to be rejected")
	}

	nomadOversized := `{"Items":{"value":"` + strings.Repeat("b", maxSecretResponseBytes+1024) + `"}}`
	nomadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(nomadOversized))
	}))
	defer nomadSrv.Close()

	nomadResolver, err := NewResolver(config.Config{SecretBackend: "nomad", NomadAddr: nomadSrv.URL, NomadToken: "nt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nomadResolver.ResolveRef("secret:big"); err == nil {
		t.Fatal("expected oversized Nomad response to be rejected")
	}
}

func secretBuild() domain.Build {
	return domain.Build{
		ID:        "build-secret",
		ProductID: "lsap",
		Target:    "linux",
		FinalConfig: map[string]any{
			"database": map[string]any{
				"rootPassword": "secret:db/root-password",
			},
		},
		Workloads: []domain.ResolvedWorkload{{
			ID:      "api",
			Runtime: "docker",
			Docker: map[string]any{
				"environment": map[string]any{
					"MYSQL_ROOT_PASSWORD": "secret://db/root-password",
				},
			},
			Enabled: true,
		}},
	}
}
