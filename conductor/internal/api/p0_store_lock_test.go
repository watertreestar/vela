package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	storepkg "vela/conductor/internal/store"
)

type bytesMultipartFile struct {
	*bytes.Reader
}

func (bytesMultipartFile) Close() error { return nil }

type countingReleaseStore struct {
	storepkg.Store
	releaseTxCalls     atomic.Int32
	readPointerCalls   atomic.Int32
	listPointersCalls  atomic.Int32
	listPoliciesCalls  atomic.Int32
	readReleaseCalls   atomic.Int32
	listReleasesCalls  atomic.Int32
}

func (s *countingReleaseStore) ReleaseTransaction(update func(*storepkg.ReleaseTransaction) error) error {
	s.releaseTxCalls.Add(1)
	return s.Store.ReleaseTransaction(update)
}

func (s *countingReleaseStore) ReadChannelPointer(productID string, target string, channel string) (domain.ChannelPointer, error) {
	s.readPointerCalls.Add(1)
	return s.Store.ReadChannelPointer(productID, target, channel)
}

func (s *countingReleaseStore) ListChannelPointers(productID string, channel string) ([]domain.ChannelPointer, error) {
	s.listPointersCalls.Add(1)
	return s.Store.ListChannelPointers(productID, channel)
}

func (s *countingReleaseStore) ListChannelAccessPolicies() ([]domain.ChannelAccessPolicy, error) {
	s.listPoliciesCalls.Add(1)
	return s.Store.ListChannelAccessPolicies()
}

func (s *countingReleaseStore) ReadProductRelease(id string) (domain.ProductRelease, error) {
	s.readReleaseCalls.Add(1)
	return s.Store.ReadProductRelease(id)
}

func (s *countingReleaseStore) ListProductReleases(filter domain.ProductReleaseFilter) ([]domain.ProductRelease, error) {
	s.listReleasesCalls.Add(1)
	return s.Store.ListProductReleases(filter)
}

func (s *countingReleaseStore) resetCounts() {
	s.releaseTxCalls.Store(0)
	s.readPointerCalls.Store(0)
	s.listPointersCalls.Store(0)
	s.listPoliciesCalls.Store(0)
	s.readReleaseCalls.Store(0)
	s.listReleasesCalls.Store(0)
}

func TestOverlayAPIRejectsPathTraversalProductIDs(t *testing.T) {
	baseDir := t.TempDir()
	productsDir := filepath.Join(baseDir, "products")
	dataDir := filepath.Join(baseDir, "data")
	if err := os.MkdirAll(filepath.Join(productsDir, "lsap", "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(baseDir, "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(productsDir, "lsap", "product.json"), []byte(`{"id":"lsap","name":"LSAP","targets":["linux"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(productsDir, "lsap", "profiles", "qa.json"), []byte(`{"env":"qa"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "profiles", "shared.json"), []byte(`{"env":"shared"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := storepkg.NewJSONStore(dataDir, productsDir)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServerWithAuth(st, nil, nil, AuthConfig{Enabled: true, AdminToken: "admin-token"})
	routes := server.Routes()

	// Valid product overlay list / get / put / shared fallback work.
	req := httptest.NewRequest(http.MethodGet, "/api/products/lsap/overlays/profiles", nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	w := httptest.NewRecorder()
	routes.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"qa"`) {
		t.Fatalf("valid list overlays failed: %d %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/products/lsap/overlays/profiles/shared", nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"shared"`) {
		t.Fatalf("valid shared fallback overlay failed: %d %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPut, "/api/products/my-prod_1.0/overlays/customers/acme", strings.NewReader(`{"tier":"pro"}`))
	req.Header.Set("Authorization", "Bearer admin-token")
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("valid put overlay failed: %d %s", w.Code, w.Body.String())
	}

	// Encoded traversal paths over HTTP ServeMux must return 400 VALIDATION_INVALID_REQUEST.
	encodedBadIDs := []string{"%2e%2e", "..%2fetc", "a%2fb", "a%5cb"}
	for _, encoded := range encodedBadIDs {
		for _, tc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodGet, "/api/products/" + encoded + "/overlays/profiles", ""},
			{http.MethodGet, "/api/products/" + encoded + "/overlays/profiles/shared", ""},
			{http.MethodPut, "/api/products/" + encoded + "/overlays/profiles/evil", `{"x":1}`},
		} {
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer admin-token")
			rec := httptest.NewRecorder()
			routes.ServeHTTP(rec, r)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "VALIDATION_INVALID_REQUEST") {
				t.Fatalf("%s %s: expected 400 VALIDATION_INVALID_REQUEST, got %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), baseDir) {
				t.Fatalf("%s %s: response leaked host path: %s", tc.method, tc.path, rec.Body.String())
			}
		}
	}

	// Direct handler checks for raw "..", "../etc", "a/b", "%2e%2e" path values.
	for _, rawID := range []string{"..", "../etc", "a/b", "%2e%2e", ""} {
		r := httptest.NewRequest(http.MethodGet, "/overlay", nil)
		r.SetPathValue("id", rawID)
		r.SetPathValue("kind", "profiles")
		r.SetPathValue("name", "shared")
		rec := httptest.NewRecorder()
		server.getProductOverlay(rec, r)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "VALIDATION_INVALID_REQUEST") {
			t.Fatalf("getProductOverlay(%q): expected 400 VALIDATION_INVALID_REQUEST, got %d %s", rawID, rec.Code, rec.Body.String())
		}

		rList := httptest.NewRequest(http.MethodGet, "/overlays", nil)
		rList.SetPathValue("id", rawID)
		rList.SetPathValue("kind", "profiles")
		recList := httptest.NewRecorder()
		server.listProductOverlays(recList, rList)
		if recList.Code != http.StatusBadRequest || !strings.Contains(recList.Body.String(), "VALIDATION_INVALID_REQUEST") {
			t.Fatalf("listProductOverlays(%q): expected 400 VALIDATION_INVALID_REQUEST, got %d %s", rawID, recList.Code, recList.Body.String())
		}

		rPut := httptest.NewRequest(http.MethodPut, "/overlay", strings.NewReader(`{"x":1}`))
		rPut.SetPathValue("id", rawID)
		rPut.SetPathValue("kind", "profiles")
		rPut.SetPathValue("name", "evil")
		recPut := httptest.NewRecorder()
		server.updateProductOverlay(recPut, rPut)
		if recPut.Code != http.StatusBadRequest || !strings.Contains(recPut.Body.String(), "VALIDATION_INVALID_REQUEST") {
			t.Fatalf("updateProductOverlay(%q): expected 400 VALIDATION_INVALID_REQUEST, got %d %s", rawID, recPut.Code, recPut.Body.String())
		}
	}

	if _, err := os.Stat(filepath.Join(baseDir, "profiles", "evil.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected file created outside productsDir: %v", err)
	}
}

func TestReadAndPublicEndpointsNeverInvokeReleaseTransaction(t *testing.T) {
	baseStore := releaseTestStore(t)
	if _, err := baseStore.CreateProduct("product", json.RawMessage(`{"id":"product","name":"Product","targets":["linux","windows"]}`)); err != nil {
		t.Fatal(err)
	}
	counting := &countingReleaseStore{Store: baseStore}
	artifacts, err := artifact.NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	payloadBytes := []byte("release-package-bytes")
	savedUpload, err := artifacts.SaveUpload(
		bytesMultipartFile{Reader: bytes.NewReader(payloadBytes)},
		&multipart.FileHeader{Filename: "product-linux-1.0.0.tar.gz", Size: int64(len(payloadBytes))},
	)
	if err != nil {
		t.Fatal(err)
	}
	savedUpload.RetentionDays = 0
	savedUpload.ExpiresAt = nil
	savedUpload.RetentionStatus = "permanent"
	if err := baseStore.SaveUploadRecord(savedUpload); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := baseStore.CreateSecretReference(domain.SecretReference{
		ID:        "sec-chan",
		SecretRef: "secret:channel-token",
		Name:      "channel-token",
		Status:    "enabled",
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	rel := domain.ProductRelease{
		ID:                       "rel-online",
		ProductID:                "product",
		Version:                  "1.0.0",
		TargetChannel:            domain.ReleaseChannelBeta,
		TargetPlatforms:          []string{"linux"},
		CreatedBy:                "qa",
		DocsStatus:               domain.ReleaseDocsApproved,
		ArtifactsStatus:          domain.ReleaseArtifactsReady,
		RepackageStatus:          domain.ReleaseRepackageSucceeded,
		ReleaseStatus:            domain.ReleaseStatusPublished,
		Revision:                 2,
		ProductNotesRevision:     2,
		EngineeringNotesRevision: 1,
		ProductNotes: &domain.ProductReleaseProductNotes{
			ReleaseTitle:         "Online Revised Title",
			ReleaseNotesMarkdown: "Revised notes",
			UpgradeNotice:        "Revised notice",
			UpdatedBy:            "pm",
			UpdatedAt:            now,
		},
		EngineeringNotes: &domain.ProductReleaseEngineeringNotes{
			MigrationGuide: "Revised migration",
			RollbackGuide:  "Revised rollback",
			UpdatedBy:      "ops",
			UpdatedAt:      now,
		},
		NotesRevisions: []domain.ReleaseNotesRevision{{
			Revision: 1,
			EditedBy: "pm",
			EditedAt: now,
			Reason:   "typo fix",
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := baseStore.ReleaseTransaction(func(tx *storepkg.ReleaseTransaction) error {
		tx.Releases = append(tx.Releases, rel)
		tx.Pointers = append(tx.Pointers,
			domain.ChannelPointer{
				ProductID:               "product",
				Target:                  "linux",
				Channel:                 domain.ReleaseChannelBeta,
				CurrentProductReleaseID: rel.ID,
				CurrentBuildID:          "bld-1",
				CurrentVersion:          "1.0.0",
				UploadID:                savedUpload.ID,
				ArtifactURI:             savedUpload.URI,
				SHA256:                  savedUpload.SHA256,
				Size:                    savedUpload.Size,
				DisplayFileName:         "product-linux-1.0.0.tar.gz",
				ReleaseDocs:             &domain.ReleaseDocsSnapshot{ReleaseTitle: "Initial Title"},
				UpdatedAt:               now,
			},
			domain.ChannelPointer{
				ProductID:               "product",
				Target:                  "windows",
				Channel:                 domain.ReleaseChannelBeta,
				CurrentProductReleaseID: "rel-missing-from-store",
				CurrentBuildID:          "bld-2",
				CurrentVersion:          "1.0.0",
				UploadID:                savedUpload.ID,
				ArtifactURI:             savedUpload.URI,
				SHA256:                  savedUpload.SHA256,
				Size:                    savedUpload.Size,
				DisplayFileName:         "product-win-1.0.0.exe",
				ReleaseDocs:             &domain.ReleaseDocsSnapshot{ReleaseTitle: "Snapshot Fallback Title"},
				UpdatedAt:               now,
			},
		)
		tx.Policies = append(tx.Policies,
			domain.ChannelAccessPolicy{ProductID: "product", Channel: domain.ReleaseChannelBeta, AccessMode: "public"},
			domain.ChannelAccessPolicy{ProductID: "product", Channel: domain.ReleaseChannelStable, AccessMode: "token", TokenSecretRef: "secret:channel-token"},
			domain.ChannelAccessPolicy{ProductID: "product", Target: "linux", Channel: domain.ReleaseChannelRC, AccessMode: "platform"},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	server := NewServerWithAuth(counting, nil, artifacts, AuthConfig{
		Enabled:     true,
		AdminToken:  "admin-token",
		ViewerToken: "viewer-token",
		RunnerToken: "runner-token",
	})
	server.secretResolver = func(ref string) (string, error) {
		if ref == "secret:channel-token" {
			return "valid-dist-token", nil
		}
		return "", nil
	}
	routes := server.Routes()

	// Reset counters after setup.
	counting.resetCounts()

	// 1. GET /api/product-releases and /api/product-releases/{id}
	for _, path := range []string{"/api/product-releases", "/api/product-releases/rel-online"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer viewer-token")
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s failed: %d %s", path, w.Code, w.Body.String())
		}
	}

	// 2. GET /api/products/{id}/channels
	r := httptest.NewRequest(http.MethodGet, "/api/products/product/channels", nil)
	r.Header.Set("Authorization", "Bearer viewer-token")
	w := httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/products/product/channels failed: %d %s", w.Code, w.Body.String())
	}

	// 3. GET /api/releases/.../latest (public, with online revised notes)
	r = httptest.NewRequest(http.MethodGet, "/api/releases/product/linux/beta/latest", nil)
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("public latest failed: %d %s", w.Code, w.Body.String())
	}
	var latest map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &latest); err != nil {
		t.Fatal(err)
	}
	if latest["releaseTitle"] != "Online Revised Title" {
		t.Fatalf("expected online revised title, got %#v", latest["releaseTitle"])
	}

	// 4. GET /api/releases/.../latest when CurrentProductReleaseID is NotFound -> online == nil, falls back to pointer snapshot
	r = httptest.NewRequest(http.MethodGet, "/api/releases/product/windows/beta/latest", nil)
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("public latest with missing release failed: %d %s", w.Code, w.Body.String())
	}
	var fallback map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &fallback); err != nil {
		t.Fatal(err)
	}
	if fallback["releaseTitle"] != "Snapshot Fallback Title" {
		t.Fatalf("expected pointer snapshot fallback title, got %#v", fallback["releaseTitle"])
	}

	// 5. GET /api/releases/.../download (public)
	r = httptest.NewRequest(http.MethodGet, "/api/releases/product/linux/beta/download", nil)
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != string(payloadBytes) {
		t.Fatalf("public download failed: %d %q", w.Code, w.Body.String())
	}

	// 6. Secret reference inventory (governance read path)
	inv, complete, err := server.loadSecretReferenceInventory()
	if err != nil || !complete || inv.usageCount("secret:channel-token") == 0 {
		t.Fatalf("secret reference inventory failed: complete=%v usage=%d err=%v", complete, inv.usageCount("secret:channel-token"), err)
	}

	if txCalls := counting.releaseTxCalls.Load(); txCalls != 0 {
		t.Fatalf("expected 0 ReleaseTransaction calls across all read/public/governance endpoints, got %d", txCalls)
	}
	if counting.listPoliciesCalls.Load() == 0 || counting.readPointerCalls.Load() == 0 || counting.readReleaseCalls.Load() == 0 || counting.listReleasesCalls.Load() == 0 || counting.listPointersCalls.Load() == 0 {
		t.Fatalf("expected direct read methods to be exercised: policies=%d readPtr=%d listPtr=%d readRel=%d listRel=%d",
			counting.listPoliciesCalls.Load(), counting.readPointerCalls.Load(), counting.listPointersCalls.Load(),
			counting.readReleaseCalls.Load(), counting.listReleasesCalls.Load())
	}
}

func TestAuthorizedChannelPointerEnforcesAuthBeforeReadingMissingPointer(t *testing.T) {
	baseStore := releaseTestStore(t)
	counting := &countingReleaseStore{Store: baseStore}
	now := time.Now().UTC()
	if err := baseStore.CreateSecretReference(domain.SecretReference{
		ID:        "sec-token",
		SecretRef: "secret:chan-tok",
		Name:      "chan-tok",
		Status:    "enabled",
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := baseStore.ReleaseTransaction(func(tx *storepkg.ReleaseTransaction) error {
		tx.Policies = append(tx.Policies,
			domain.ChannelAccessPolicy{ProductID: "product", Channel: domain.ReleaseChannelBeta, AccessMode: "public"},
			domain.ChannelAccessPolicy{ProductID: "product", Channel: domain.ReleaseChannelStable, AccessMode: "token", TokenSecretRef: "secret:chan-tok"},
			// rc has no explicit policy -> defaults to platform.
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	server := NewServerWithAuth(counting, nil, nil, AuthConfig{
		Enabled:     true,
		AdminToken:  "admin-token",
		ViewerToken: "viewer-token",
		RunnerToken: "runner-token",
	})
	server.secretResolver = func(ref string) (string, error) {
		return "correct-token", nil
	}
	routes := server.Routes()

	// Case 1: platform channel (missing pointer) without credentials -> 401 without probing pointer.
	counting.resetCounts()
	r := httptest.NewRequest(http.MethodGet, "/api/releases/product/linux/rc/latest", nil)
	w := httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("platform missing pointer unauthorized: expected 401, got %d %s", w.Code, w.Body.String())
	}
	if counting.readPointerCalls.Load() != 0 || counting.releaseTxCalls.Load() != 0 {
		t.Fatalf("platform unauthorized probed pointer or tx: readPtr=%d tx=%d", counting.readPointerCalls.Load(), counting.releaseTxCalls.Load())
	}

	// Case 2: token channel (missing pointer) with bad token -> 401 without probing pointer.
	counting.resetCounts()
	r = httptest.NewRequest(http.MethodGet, "/api/releases/product/linux/stable/latest", nil)
	r.Header.Set("X-Release-Token", "wrong-token")
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "CHANNEL_TOKEN_INVALID") {
		t.Fatalf("token missing pointer bad token: expected 401 CHANNEL_TOKEN_INVALID, got %d %s", w.Code, w.Body.String())
	}
	if counting.readPointerCalls.Load() != 0 || counting.releaseTxCalls.Load() != 0 {
		t.Fatalf("token unauthorized probed pointer or tx: readPtr=%d tx=%d", counting.readPointerCalls.Load(), counting.releaseTxCalls.Load())
	}

	// Case 3: runner role on public channel -> 403 without probing pointer or policies.
	counting.resetCounts()
	r = httptest.NewRequest(http.MethodGet, "/api/releases/product/linux/beta/latest", nil)
	r.Header.Set("Authorization", "Bearer runner-token")
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("runner role on channel: expected 403, got %d %s", w.Code, w.Body.String())
	}
	if counting.readPointerCalls.Load() != 0 || counting.releaseTxCalls.Load() != 0 {
		t.Fatalf("runner forbidden probed pointer or tx: readPtr=%d tx=%d", counting.readPointerCalls.Load(), counting.releaseTxCalls.Load())
	}

	// Case 4: public channel (missing pointer) -> 404 CHANNEL_POINTER_NOT_FOUND, 0 ReleaseTransaction calls.
	counting.resetCounts()
	r = httptest.NewRequest(http.MethodGet, "/api/releases/product/linux/beta/latest", nil)
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "CHANNEL_POINTER_NOT_FOUND") {
		t.Fatalf("public missing pointer: expected 404 CHANNEL_POINTER_NOT_FOUND, got %d %s", w.Code, w.Body.String())
	}
	if counting.readPointerCalls.Load() != 1 || counting.releaseTxCalls.Load() != 0 {
		t.Fatalf("public missing pointer counts: readPtr=%d tx=%d", counting.readPointerCalls.Load(), counting.releaseTxCalls.Load())
	}

	// Case 5: authorized token on missing pointer -> passes auth, then returns 404 CHANNEL_POINTER_NOT_FOUND.
	counting.resetCounts()
	r = httptest.NewRequest(http.MethodGet, "/api/releases/product/linux/stable/latest", nil)
	r.Header.Set("X-Release-Token", "correct-token")
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "CHANNEL_POINTER_NOT_FOUND") {
		t.Fatalf("token valid on missing pointer: expected 404 CHANNEL_POINTER_NOT_FOUND, got %d %s", w.Code, w.Body.String())
	}
	if counting.readPointerCalls.Load() != 1 || counting.releaseTxCalls.Load() != 0 {
		t.Fatalf("token valid missing pointer counts: readPtr=%d tx=%d", counting.readPointerCalls.Load(), counting.releaseTxCalls.Load())
	}
}
