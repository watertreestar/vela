package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func runOCIRegistryStoreContract(t *testing.T, providers OCIRegistryStore, reopen func() OCIRegistryStore) {
	t.Helper()
	provider := domain.OCIRegistryProvider{ID: "harbor", Name: "Harbor", Driver: "harbor", Endpoint: "https://registry.example.test", AuthMode: "basic", Username: "robot", SecretRef: "secret:harbor", AllowedTokenRealmOrigins: []string{"https://gitlab.example.test"}, AllowedRepositories: []string{"team/*"}, Enabled: true, UpdatedAt: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)}
	if err := providers.CreateOCIRegistry(provider); err != nil {
		t.Fatal(err)
	}
	if err := providers.CreateOCIRegistry(provider); err == nil {
		t.Fatal("duplicate OCI provider accepted")
	}
	providers = reopen()
	read, err := providers.ReadOCIRegistry(provider.ID)
	if err != nil || read.SecretRef != provider.SecretRef || len(read.AllowedTokenRealmOrigins) != 1 || read.AllowedTokenRealmOrigins[0] != "https://gitlab.example.test" {
		t.Fatalf("OCI provider lost on restart: %#v %v", read, err)
	}
	second := provider
	second.ID = "zot"
	second.Driver = "zot"
	second.SecretRef = "secret:zot"
	if err := providers.CreateOCIRegistry(second); err != nil {
		t.Fatal(err)
	}
	rows, err := providers.ListOCIRegistries()
	if err != nil || len(rows) != 2 || rows[0].SecretRef == rows[1].SecretRef {
		t.Fatal("multiple provider credentials were not isolated")
	}
	provider.Name = "Updated Harbor"
	expected := provider.UpdatedAt
	provider.UpdatedAt = provider.UpdatedAt.Add(time.Second)
	if err := providers.UpdateOCIRegistry(provider, expected); err != nil {
		t.Fatal(err)
	}
	if err := providers.UpdateOCIRegistry(provider, expected); err == nil {
		t.Fatal("stale OCI provider update succeeded")
	}
	if err := providers.DeleteOCIRegistry(provider.ID); err != nil {
		t.Fatal(err)
	}
	_, err = providers.ReadOCIRegistry(provider.ID)
	var appErr *apperr.AppError
	if !errors.As(err, &appErr) || appErr.Code != "OCI_REGISTRY_NOT_FOUND" {
		t.Fatalf("missing OCI provider code: %v", err)
	}
	rows, err = reopen().ListOCIRegistries()
	if err != nil || len(rows) != 1 || rows[0].ID != "zot" {
		t.Fatal("delete changed another provider")
	}
}

func TestJSONOCIRegistryStore(t *testing.T) {
	dataDir, productsDir := t.TempDir(), t.TempDir()
	open := func() OCIRegistryStore {
		providers, err := NewJSONStore(dataDir, productsDir)
		if err != nil {
			t.Fatal(err)
		}
		return providers
	}
	runOCIRegistryStoreContract(t, open(), open)
}

func TestPostgresOCIRegistryStore(t *testing.T) {
	databaseURL := os.Getenv("VELA_TEST_POSTGRES_URL")
	if databaseURL == "" {
		t.Skip("set VELA_TEST_POSTGRES_URL to run PostgreSQL OCI persistence integration")
	}
	config, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("vela_oci_%d", time.Now().UnixNano())
	if _, err := admin.Exec(`create schema ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(`drop schema ` + schema + ` cascade`); err != nil {
			t.Error(err)
		}
	})
	scoped := config.Copy()
	scoped.RuntimeParams["search_path"] = schema
	open := func() OCIRegistryStore {
		db := stdlib.OpenDB(*scoped)
		t.Cleanup(func() { db.Close() })
		providers := &PostgresStore{db: db}
		if err := providers.migrate(context.Background()); err != nil {
			t.Fatal(err)
		}
		return providers
	}
	runOCIRegistryStoreContract(t, open(), open)
}
