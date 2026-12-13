package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func TestOverlayProductIDValidationAndRootIsolation(t *testing.T) {
	baseDir := t.TempDir()
	productsDir := filepath.Join(baseDir, "products")
	if err := os.MkdirAll(filepath.Join(productsDir, "lsap", "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(baseDir, "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(baseDir, "etc", "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(productsDir, "lsap", "profiles", "qa.json"), []byte(`{"scope":"product"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "profiles", "shared.json"), []byte(`{"scope":"shared"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "etc", "profiles", "secret.json"), []byte(`{"scope":"outside"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Valid product IDs work, including dots/underscores/hyphens and shared fallback.
	if _, err := writeOverlayFile(productsDir, "my-prod_1.0", "customers", "acme", json.RawMessage(`{"tier":"enterprise"}`)); err != nil {
		t.Fatalf("write valid product overlay failed: %v", err)
	}
	records, err := listOverlayFiles(productsDir, "my-prod_1.0", "customers")
	if err != nil || len(records) != 1 || records[0].Name != "acme" {
		t.Fatalf("list valid product overlay failed: records=%+v err=%v", records, err)
	}
	shared, err := readOverlayFile(productsDir, "lsap", "profiles", "shared")
	if err != nil || shared["scope"] != "shared" {
		t.Fatalf("shared overlay fallback failed: %+v err=%v", shared, err)
	}

	invalidIDs := []string{
		"",
		"   ",
		".",
		"..",
		"../etc",
		"a/b",
		`a\b`,
		"%2e%2e",
		"a..b",
		"a:b",
		"bad\x00id",
		"bad\nid",
		strings.Repeat("a", 65),
	}
	assertInvalidProductID := func(t *testing.T, id string, op string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s(%q): expected validation error, got nil", op, id)
		}
		var appErr *apperr.AppError
		if !errors.As(err, &appErr) {
			t.Fatalf("%s(%q): expected *apperr.AppError, got %T (%v)", op, id, err, err)
		}
		if appErr.Kind != apperr.KindValidation || appErr.Code != "VALIDATION_INVALID_REQUEST" || appErr.Field != "id" {
			t.Fatalf("%s(%q): unexpected error metadata: kind=%q code=%q field=%q", op, id, appErr.Kind, appErr.Code, appErr.Field)
		}
	}

	for _, badID := range invalidIDs {
		_, err := listOverlayFiles(productsDir, badID, "profiles")
		assertInvalidProductID(t, badID, "listOverlayFiles", err)

		_, err = readOverlayFile(productsDir, badID, "profiles", "shared")
		assertInvalidProductID(t, badID, "readOverlayFile", err)

		_, err = writeOverlayFile(productsDir, badID, "profiles", "pwned", json.RawMessage(`{"x":1}`))
		assertInvalidProductID(t, badID, "writeOverlayFile", err)
	}

	// Ensure no traversal write escaped productsDir.
	if _, err := os.Stat(filepath.Join(baseDir, "profiles", "pwned.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no file written in parent profiles dir, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "etc", "profiles", "pwned.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no file written in outside etc dir, stat err=%v", err)
	}

	// Invalid overlay names including "." and ".." are rejected too.
	for _, badName := range []string{"", ".", "..", "a..b", "../bad"} {
		if _, err := readOverlayFile(productsDir, "lsap", "profiles", badName); err == nil {
			t.Fatalf("readOverlayFile with bad name %q should fail", badName)
		}
		if _, err := writeOverlayFile(productsDir, "lsap", "profiles", badName, json.RawMessage(`{}`)); err == nil {
			t.Fatalf("writeOverlayFile with bad name %q should fail", badName)
		}
	}
}

func TestJSONStoreLockFreeReleaseChannelAndPolicyReads(t *testing.T) {
	dataDir := t.TempDir()
	productsDir := t.TempDir()
	st, err := NewJSONStore(dataDir, productsDir)
	if err != nil {
		t.Fatal(err)
	}

	// Empty policies returns a non-nil empty slice.
	policies, err := st.ListChannelAccessPolicies()
	if err != nil {
		t.Fatalf("empty ListChannelAccessPolicies failed: %v", err)
	}
	if policies == nil || len(policies) != 0 {
		t.Fatalf("expected non-nil empty policy slice, got %#v", policies)
	}

	// Missing release / pointer return exact NotFound error codes.
	if _, err := st.ReadProductRelease("missing-rel"); err == nil {
		t.Fatal("expected missing release error")
	} else {
		var appErr *apperr.AppError
		if !errors.As(err, &appErr) || appErr.Kind != apperr.KindNotFound || appErr.Code != "RELEASE_NOT_FOUND" {
			t.Fatalf("unexpected missing release error: %v", err)
		}
	}
	if _, err := st.ReadChannelPointer("lsap", "linux", "stable"); err == nil {
		t.Fatal("expected missing pointer error")
	} else {
		var appErr *apperr.AppError
		if !errors.As(err, &appErr) || appErr.Kind != apperr.KindNotFound || appErr.Code != "CHANNEL_POINTER_NOT_FOUND" {
			t.Fatalf("unexpected missing pointer error: %v", err)
		}
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	relA := sampleProductRelease("rel_a", "1.0.0", domain.ReleaseChannelBeta, now)
	relA.DocsStatus = domain.ReleaseDocsApproved
	relA.BoundBuilds = []domain.ProductReleaseBoundBuild{
		{Target: "linux", SourceQABuildID: "qa-1", RepackagedBuildID: "repack-1"},
	}
	relB := sampleProductRelease("rel_b", "1.1.0", domain.ReleaseChannelStable, now)
	relB.ReleaseStatus = domain.ReleaseStatusPublished
	relB.DocsStatus = domain.ReleaseDocsApproved
	relB.BoundBuilds = []domain.ProductReleaseBoundBuild{
		{Target: "windows", SourceQABuildID: "qa-2", RepackagedBuildID: "repack-2"},
	}
	relC := sampleProductRelease("rel_c", "2.0.0", domain.ReleaseChannelStable, now.Add(time.Minute))
	relC.ProductID = "other"

	if err := st.ReleaseTransaction(func(tx *ReleaseTransaction) error {
		tx.Releases = append(tx.Releases, relA, relB, relC)
		tx.Pointers = append(tx.Pointers,
			domain.ChannelPointer{ProductID: "lsap", Target: "windows", Channel: "stable", CurrentProductReleaseID: "rel_b", CurrentBuildID: "repack-2", CurrentVersion: "1.1.0", UploadID: "u2", SHA256: "s2"},
			domain.ChannelPointer{ProductID: "lsap", Target: "linux", Channel: "beta", CurrentProductReleaseID: "rel_a", CurrentBuildID: "repack-1", CurrentVersion: "1.0.0", UploadID: "u1", SHA256: "s1"},
			domain.ChannelPointer{ProductID: "other", Target: "linux", Channel: "stable", CurrentProductReleaseID: "rel_c", CurrentBuildID: "repack-3", CurrentVersion: "2.0.0", UploadID: "u3", SHA256: "s3"},
		)
		tx.Policies = append(tx.Policies,
			domain.ChannelAccessPolicy{ProductID: "lsap", Channel: "beta", AccessMode: "public"},
			domain.ChannelAccessPolicy{ProductID: "lsap", Target: "windows", Channel: "stable", AccessMode: "token", TokenSecretRef: "secret:win"},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Corrupt unrelated JSON files to prove read methods only read their own single projection file,
	// never invoking ReleaseTransaction's full multi-file load.
	if err := os.WriteFile(filepath.Join(dataDir, "audit_events.json"), []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "notifications.json"), []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotRel, err := st.ReadProductRelease("rel_b")
	if err != nil || gotRel.ID != "rel_b" || gotRel.Version != "1.1.0" {
		t.Fatalf("ReadProductRelease mismatch: %+v err=%v", gotRel, err)
	}

	// Verify sorting (UpdatedAt DESC, then ID DESC) and Limit.
	allRels, err := st.ListProductReleases(domain.ProductReleaseFilter{})
	if err != nil || len(allRels) != 3 || allRels[0].ID != "rel_c" || allRels[1].ID != "rel_b" || allRels[2].ID != "rel_a" {
		t.Fatalf("unexpected ListProductReleases order: %+v err=%v", allRels, err)
	}
	limited, err := st.ListProductReleases(domain.ProductReleaseFilter{Limit: 2})
	if err != nil || len(limited) != 2 || limited[0].ID != "rel_c" || limited[1].ID != "rel_b" {
		t.Fatalf("unexpected limited ListProductReleases: %+v err=%v", limited, err)
	}
	byBuild, err := st.ListProductReleases(domain.ProductReleaseFilter{ProductID: "lsap", BuildID: "repack-1"})
	if err != nil || len(byBuild) != 1 || byBuild[0].ID != "rel_a" {
		t.Fatalf("unexpected build-filtered ListProductReleases: %+v err=%v", byBuild, err)
	}
	byStatus, err := st.ListProductReleases(domain.ProductReleaseFilter{
		ProductID:     "lsap",
		Channel:       domain.ReleaseChannelStable,
		ReleaseStatus: domain.ReleaseStatusPublished,
		DocsStatus:    domain.ReleaseDocsApproved,
	})
	if err != nil || len(byStatus) != 1 || byStatus[0].ID != "rel_b" {
		t.Fatalf("unexpected combined-filtered ListProductReleases: %+v err=%v", byStatus, err)
	}

	gotPtr, err := st.ReadChannelPointer("lsap", "windows", "stable")
	if err != nil || gotPtr.CurrentVersion != "1.1.0" {
		t.Fatalf("ReadChannelPointer mismatch: %+v err=%v", gotPtr, err)
	}
	ptrs, err := st.ListChannelPointers("lsap", "")
	if err != nil || len(ptrs) != 2 || ptrs[0].Channel != "beta" || ptrs[1].Channel != "stable" {
		t.Fatalf("unexpected ListChannelPointers order: %+v err=%v", ptrs, err)
	}
	stablePtrs, err := st.ListChannelPointers("lsap", "stable")
	if err != nil || len(stablePtrs) != 1 || stablePtrs[0].Target != "windows" {
		t.Fatalf("unexpected channel-filtered ListChannelPointers: %+v err=%v", stablePtrs, err)
	}

	gotPolicies, err := st.ListChannelAccessPolicies()
	if err != nil || len(gotPolicies) != 2 {
		t.Fatalf("unexpected ListChannelAccessPolicies: %+v err=%v", gotPolicies, err)
	}
}

func openIsolatedPostgresStore(t *testing.T, productsDir string) *PostgresStore {
	t.Helper()
	url := os.Getenv("VELA_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("set VELA_TEST_POSTGRES_URL for isolated PostgreSQL store tests")
	}
	config, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = admin.Close() })
	schema := fmt.Sprintf("vela_p0_%d", time.Now().UnixNano())
	if _, err := admin.Exec(`create schema ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(`drop schema ` + schema + ` cascade`); err != nil {
			t.Error(err)
		}
	})
	config.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = db.Close() })
	st := &PostgresStore{db: db, productsDir: productsDir}
	if err := st.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestPostgresSeedProductsPreservesModifiedManifest(t *testing.T) {
	productsDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(productsDir, "lsap"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(productsDir, "template-only-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	initialManifest := `{"id":"lsap","name":"Initial Disk Name","versions":["1.0.0"]}`
	if err := os.WriteFile(filepath.Join(productsDir, "lsap", "product.json"), []byte(initialManifest), 0o644); err != nil {
		t.Fatal(err)
	}

	st := openIsolatedPostgresStore(t, productsDir)
	ctx := context.Background()
	if err := st.seedProducts(ctx); err != nil {
		t.Fatalf("initial seedProducts failed: %v", err)
	}

	// Edit manifest in PostgreSQL via WriteProductManifest.
	editedManifest := json.RawMessage(`{"id":"lsap","name":"Edited DB Name","versions":["1.0.0","2.0.0"]}`)
	if _, err := st.WriteProductManifest("lsap", editedManifest); err != nil {
		t.Fatalf("WriteProductManifest failed: %v", err)
	}

	// Add a brand-new product on disk to verify new seeds are still inserted.
	if err := os.MkdirAll(filepath.Join(productsDir, "beta-app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(productsDir, "beta-app", "product.json"), []byte(`{"id":"beta-app","name":"Beta App"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Simulate Conductor restart re-running seedProducts.
	if err := st.seedProducts(ctx); err != nil {
		t.Fatalf("restart seedProducts failed: %v", err)
	}

	got, err := st.ReadProduct("lsap")
	if err != nil {
		t.Fatalf("ReadProduct(lsap) failed: %v", err)
	}
	if got.Name != "Edited DB Name" || len(got.Versions) != 2 || got.Versions[1] != "2.0.0" {
		t.Fatalf("seedProducts overwrote DB-edited manifest: %+v", got)
	}

	second, err := st.ReadProduct("beta-app")
	if err != nil || second.Name != "Beta App" {
		t.Fatalf("expected new disk seed product to be inserted, got %+v err=%v", second, err)
	}
}

func TestPostgresLockFreeReleaseChannelAndPolicyReads(t *testing.T) {
	st := openIsolatedPostgresStore(t, t.TempDir())

	// Empty policies returns non-nil empty slice.
	policies, err := st.ListChannelAccessPolicies()
	if err != nil || policies == nil || len(policies) != 0 {
		t.Fatalf("expected empty policy slice, got %#v err=%v", policies, err)
	}

	// Missing release / pointer NotFound error codes match JSONStore.
	if _, err := st.ReadProductRelease("missing-rel"); err == nil {
		t.Fatal("expected missing release error")
	} else {
		var appErr *apperr.AppError
		if !errors.As(err, &appErr) || appErr.Kind != apperr.KindNotFound || appErr.Code != "RELEASE_NOT_FOUND" {
			t.Fatalf("unexpected missing release error: %v", err)
		}
	}
	if _, err := st.ReadChannelPointer("lsap", "linux", "stable"); err == nil {
		t.Fatal("expected missing pointer error")
	} else {
		var appErr *apperr.AppError
		if !errors.As(err, &appErr) || appErr.Kind != apperr.KindNotFound || appErr.Code != "CHANNEL_POINTER_NOT_FOUND" {
			t.Fatalf("unexpected missing pointer error: %v", err)
		}
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	relA := sampleProductRelease("rel_a", "1.0.0", domain.ReleaseChannelBeta, now)
	relA.DocsStatus = domain.ReleaseDocsApproved
	relA.BoundBuilds = []domain.ProductReleaseBoundBuild{
		{Target: "linux", SourceQABuildID: "qa-1", RepackagedBuildID: "repack-1"},
	}
	relB := sampleProductRelease("rel_b", "1.1.0", domain.ReleaseChannelStable, now)
	relB.ReleaseStatus = domain.ReleaseStatusPublished
	relB.DocsStatus = domain.ReleaseDocsApproved

	if err := st.ReleaseTransaction(func(tx *ReleaseTransaction) error {
		tx.Releases = append(tx.Releases, relA, relB)
		tx.Pointers = append(tx.Pointers,
			domain.ChannelPointer{ProductID: "lsap", Target: "windows", Channel: "stable", CurrentProductReleaseID: "rel_b", CurrentBuildID: "repack-2", CurrentVersion: "1.1.0", UploadID: "u2", SHA256: "s2"},
			domain.ChannelPointer{ProductID: "lsap", Target: "linux", Channel: "beta", CurrentProductReleaseID: "rel_a", CurrentBuildID: "repack-1", CurrentVersion: "1.0.0", UploadID: "u1", SHA256: "s1"},
		)
		tx.Policies = append(tx.Policies,
			domain.ChannelAccessPolicy{ProductID: "lsap", Channel: "beta", AccessMode: "public"},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Hold an EXCLUSIVE lock on builds in a separate transaction; ReleaseTransaction
	// would block trying to LOCK TABLE builds, while lock-free SELECT reads must succeed immediately.
	tx, err := st.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`lock table builds in exclusive mode`); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		if rel, err := st.ReadProductRelease("rel_b"); err != nil || rel.ID != "rel_b" {
			done <- fmt.Errorf("ReadProductRelease: %+v %v", rel, err)
			return
		}
		if rels, err := st.ListProductReleases(domain.ProductReleaseFilter{ProductID: "lsap", BuildID: "qa-1"}); err != nil || len(rels) != 1 || rels[0].ID != "rel_a" {
			done <- fmt.Errorf("ListProductReleases: %+v %v", rels, err)
			return
		}
		if ptr, err := st.ReadChannelPointer("lsap", "linux", "beta"); err != nil || ptr.CurrentVersion != "1.0.0" {
			done <- fmt.Errorf("ReadChannelPointer: %+v %v", ptr, err)
			return
		}
		if ptrs, err := st.ListChannelPointers("lsap", ""); err != nil || len(ptrs) != 2 || ptrs[0].Channel != "beta" {
			done <- fmt.Errorf("ListChannelPointers: %+v %v", ptrs, err)
			return
		}
		if pols, err := st.ListChannelAccessPolicies(); err != nil || len(pols) != 1 || pols[0].AccessMode != "public" {
			done <- fmt.Errorf("ListChannelAccessPolicies: %+v %v", pols, err)
			return
		}
		done <- nil
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("lock-free release/channel reads blocked on builds table lock")
	}
}
