package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/domain"
	storepkg "vela/conductor/internal/store"
)

type unavailableSecretReferenceStore struct {
	storepkg.Store
}

func (unavailableSecretReferenceStore) ListSecretReferences() ([]domain.SecretReference, error) {
	return nil, errors.New("secret reference storage unavailable")
}

type productInventoryStore struct {
	storepkg.Store
	products []domain.Product
}

func (s productInventoryStore) ListProducts() ([]domain.Product, error) {
	return s.products, nil
}

type fixedSecretReferenceInventoryStore struct {
	storepkg.Store
	products     []domain.Product
	builds       []domain.Build
	listBuildErr error
}

type overlayInventoryStore struct {
	storepkg.Store
	products    []domain.Product
	overlays    map[string][]storepkg.OverlayRecord
	failingKind string
}

func (s overlayInventoryStore) ListProducts() ([]domain.Product, error) {
	return s.products, nil
}

func (s overlayInventoryStore) ListOverlays(_ string, kind string) ([]storepkg.OverlayRecord, error) {
	if kind == s.failingKind {
		return nil, errors.New("overlay inventory unavailable")
	}
	return s.overlays[kind], nil
}

func (s fixedSecretReferenceInventoryStore) ListProducts() ([]domain.Product, error) {
	return s.products, nil
}

func (s fixedSecretReferenceInventoryStore) ListBuilds() ([]domain.Build, error) {
	if s.listBuildErr != nil {
		return nil, s.listBuildErr
	}
	return s.builds, nil
}

func TestSecretReferenceGovernanceDetectsStaleAndUnmanagedUsage(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	stale := now.Add(-secretReferenceVerificationMaxAge - time.Minute)
	fresh := now.Add(-time.Hour)
	inventory := newSecretReferenceInventory([]string{
		"secret://gitlab/provider",
		"secret:missing/reference",
		"secret:disabled/reference",
	})
	references := []domain.SecretReference{
		{ID: "provider", SecretRef: "secret:gitlab/provider", Status: "enabled", LastCheckAt: &stale, LastSuccessAt: &stale},
		{ID: "disabled", SecretRef: "secret:disabled/reference", Status: "disabled", LastCheckAt: &fresh, LastSuccessAt: &fresh},
	}

	readiness := summarizeSecretReferenceGovernance(references, inventory, true, true, now)
	if readiness.Status != "not_ready" || readiness.Stale != 1 || readiness.Unmanaged != 1 || readiness.DisabledInUse != 1 {
		t.Fatalf("unexpected governance readiness: %#v", readiness)
	}
	if readiness.Healthy != 0 || readiness.InUse != 3 || !readiness.InventoryComplete {
		t.Fatalf("unexpected governance counts: %#v", readiness)
	}
}

func TestMetricsSurviveSecretReferenceStoreFailure(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	server := NewServer(unavailableSecretReferenceStore{Store: dataStore}, nil, nil).Routes()

	response := doRequest(t, server, http.MethodGet, "/metrics", "")
	if response.Code != http.StatusOK {
		t.Fatalf("metrics status = %d: %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	for _, expected := range []string{
		"# TYPE packaging_builds_total gauge",
		"vela_secret_reference_store_up 0",
		"vela_secret_reference_inventory_up 0",
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("metrics missing %q:\n%s", expected, body)
		}
	}
	if strings.Contains(body, "secret reference storage unavailable") {
		t.Fatal("metrics leaked storage error")
	}
}

func TestConfiguredSecretReferencesAreNormalizedAndDeduplicated(t *testing.T) {
	refs := normalizeConfiguredSecretRefs([]string{
		" secret://gitlab/provider ",
		"secret:gitlab/provider",
		"not-a-reference",
		"",
	})
	if len(refs) != 1 || refs[0] != "secret:gitlab/provider" {
		t.Fatalf("normalized refs = %#v", refs)
	}
}

func TestSecretReferenceInventoryIncludesOnlyActionableBuilds(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	server := NewServerWithOptions(productInventoryStore{
		Store: dataStore,
		products: []domain.Product{{
			ID:     "governed-product",
			Config: map[string]any{"signingKey": "secret:product/signing"},
		}},
	}, nil, nil, ServerOptions{
		ConfiguredSecretRefs: []string{"secret:gitlab/webhook"},
	})
	builds := []domain.Build{
		{ID: "pending", Status: domain.BuildPendingApproval, Variables: map[string]any{"token": "secret://build/pending"}},
		{ID: "failed", Status: domain.BuildFailed, FinalConfig: map[string]any{"password": "secret:build/retry"}},
		{ID: "complete", Status: domain.BuildSucceeded, Variables: map[string]any{"old": "secret:build/historical"}},
	}

	inventory, complete := server.secretReferenceInventoryFromBuilds(builds)
	if !complete {
		t.Fatal("expected product inventory to be complete")
	}
	for _, reference := range []string{"secret:gitlab/webhook", "secret:product/signing", "secret:build/pending", "secret:build/retry"} {
		if inventory.usageCount(reference) == 0 {
			t.Fatalf("expected usage for %s", reference)
		}
	}
	if inventory.usageCount("secret:build/historical") != 0 {
		t.Fatal("terminal build must not keep a governance record undeletable")
	}
}

func TestSecretReferenceInventoryIncludesAllPersistedOverlays(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	base := overlayInventoryStore{
		Store:    dataStore,
		products: []domain.Product{{ID: "overlay-product"}},
		overlays: map[string][]storepkg.OverlayRecord{
			"profiles":  {{Name: "prod", Kind: "profiles", Data: map[string]any{"token": "secret:overlay/profile"}}},
			"customers": {{Name: "acme", Kind: "customers", Data: map[string]any{"password": "secret://overlay/customer"}}},
		},
	}
	server := NewServerWithOptions(base, nil, nil, ServerOptions{})
	inventory, complete := server.secretReferenceInventoryFromBuilds(nil)
	if !complete {
		t.Fatal("expected overlay inventory to be complete")
	}
	for _, reference := range []string{"secret:overlay/profile", "secret:overlay/customer"} {
		if inventory.usageCount(reference) != 1 {
			t.Fatalf("expected overlay usage for %s, inventory=%#v", reference, inventory)
		}
	}
	now := time.Now().UTC()
	if err := dataStore.CreateSecretReference(domain.SecretReference{
		ID: "overlay-profile", Name: "Overlay profile", SecretRef: "secret:overlay/profile",
		Status: "enabled", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithOptions(base, nil, nil, ServerOptions{
		SecretResolver: func(string) (string, error) { return "resolved", nil },
	}).Routes()
	response := doRequest(t, handler, http.MethodGet, "/api/secret-references/readiness", "")
	if response.Code != http.StatusOK {
		t.Fatalf("overlay readiness status = %d: %s", response.Code, response.Body.String())
	}
	var readiness domain.SecretReferenceReadiness
	if err := json.NewDecoder(response.Body).Decode(&readiness); err != nil {
		t.Fatal(err)
	}
	if readiness.InUse != 2 || readiness.Unmanaged != 1 || !readiness.InventoryComplete {
		t.Fatalf("overlay readiness did not include all overlays: %#v", readiness)
	}
	response = doRequest(t, handler, http.MethodDelete, "/api/secret-references/overlay-profile", "")
	if response.Code != http.StatusConflict {
		t.Fatalf("overlay in-use delete status = %d: %s", response.Code, response.Body.String())
	}

	base.failingKind = "customers"
	server = NewServerWithOptions(base, nil, nil, ServerOptions{})
	_, complete = server.secretReferenceInventoryFromBuilds(nil)
	if complete {
		t.Fatal("overlay read failure must make inventory incomplete")
	}
}

func TestBuildDispatchFailsClosedOnSecretGovernanceState(t *testing.T) {
	cases := []struct {
		name      string
		status    string
		reference *domain.SecretReference
		wantCode  string
		endpoint  string
	}{
		{name: "approve unmanaged", status: domain.BuildPendingApproval, wantCode: "SECRET_REFERENCE_UNMANAGED", endpoint: "approve"},
		{name: "approve expired", status: domain.BuildRejected, reference: &domain.SecretReference{ID: "expired", Name: "Expired", SecretRef: "secret:gate/value", Status: "enabled"}, wantCode: "SECRET_REFERENCE_EXPIRED", endpoint: "approve"},
		{name: "retry disabled", status: domain.BuildFailed, reference: &domain.SecretReference{ID: "disabled", Name: "Disabled", SecretRef: "secret:gate/value", Status: "disabled"}, wantCode: "SECRET_REFERENCE_DISABLED", endpoint: "retry"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			dataStore, _ := newTestServerStore(t)
			now := time.Now().UTC()
			if testCase.reference != nil {
				reference := *testCase.reference
				reference.CreatedAt, reference.UpdatedAt = now, now
				if testCase.wantCode == "SECRET_REFERENCE_EXPIRED" {
					expiresAt := now.Add(-time.Minute)
					reference.ExpiresAt = &expiresAt
				}
				if err := dataStore.CreateSecretReference(reference); err != nil {
					t.Fatal(err)
				}
			}
			build := domain.Build{
				ID: "governance-gate", ProductID: "lsap", Target: "linux", Profile: "qa", Version: "1.0.0",
				Status: testCase.status, Variables: map[string]any{"token": "secret:gate/value"}, CreatedAt: now, UpdatedAt: now,
			}
			if err := dataStore.SaveBuild(build); err != nil {
				t.Fatal(err)
			}
			scheduler := &fakeScheduler{}
			server := NewServer(dataStore, scheduler, nil).Routes()
			response := doRequest(t, server, http.MethodPost, "/api/builds/"+build.ID+"/"+testCase.endpoint, "")
			if response.Code != http.StatusConflict {
				t.Fatalf("gate status = %d: %s", response.Code, response.Body.String())
			}
			var apiResponse domain.APIErrorResponse
			if err := json.NewDecoder(response.Body).Decode(&apiResponse); err != nil {
				t.Fatal(err)
			}
			if apiResponse.Error.Code != testCase.wantCode {
				t.Fatalf("gate code = %s, want %s", apiResponse.Error.Code, testCase.wantCode)
			}
			if len(scheduler.submitted) != 0 {
				t.Fatalf("scheduler was called despite governance failure: %#v", scheduler.submitted)
			}
			stored, err := dataStore.ReadBuild(build.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.Status != testCase.status || stored.Attempt != 0 {
				t.Fatalf("governance gate mutated build: %#v", stored)
			}
			events, err := dataStore.ListAuditEvents(domain.AuditEventFilter{Action: "secret.governance.check", BuildID: build.ID})
			if err != nil || len(events) != 1 || events[0].Status != "blocked" || events[0].Metadata["reason"] != testCase.wantCode {
				t.Fatalf("unexpected governance audit: %#v, %v", events, err)
			}
		})
	}
}

func TestSecretReferenceReadinessReportsRuntimeInventoryDrift(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	now := time.Now().UTC()
	if err := dataStore.CreateSecretReference(domain.SecretReference{
		ID:        "disabled",
		Name:      "Disabled but configured",
		SecretRef: "secret:configured/disabled",
		Status:    "disabled",
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	inventoryStore := fixedSecretReferenceInventoryStore{
		Store: dataStore,
		products: []domain.Product{{
			ID:     "inventory-product",
			Config: map[string]any{"token": "secret:product/unmanaged"},
		}},
		builds: []domain.Build{{
			ID:        "inventory-build",
			Status:    domain.BuildFailed,
			Variables: map[string]any{"password": "secret://build/unmanaged"},
		}},
	}
	server := NewServerWithOptions(inventoryStore, nil, nil, ServerOptions{
		Auth: AuthConfig{Enabled: true, ViewerToken: "viewer-token"},
		SecretResolver: func(string) (string, error) {
			return "resolved", nil
		},
		ConfiguredSecretRefs: []string{
			"secret:configured/unmanaged",
			"secret:configured/disabled",
		},
	}).Routes()

	response := doRequestWithHeaders(t, server, http.MethodGet, "/api/secret-references/readiness", "", bearer("viewer-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("readiness status = %d: %s", response.Code, response.Body.String())
	}
	var readiness domain.SecretReferenceReadiness
	if err := json.NewDecoder(response.Body).Decode(&readiness); err != nil {
		t.Fatal(err)
	}
	if readiness.Status != "not_ready" || readiness.Unmanaged != 3 || readiness.DisabledInUse != 1 {
		t.Fatalf("unexpected inventory drift: %#v", readiness)
	}
	if readiness.InUse != 4 || !readiness.InventoryComplete || !readiness.BackendEnabled {
		t.Fatalf("unexpected inventory summary: %#v", readiness)
	}
}

func TestDeleteSecretReferenceRejectsUsageAndInventoryFailure(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	now := time.Now().UTC()
	for _, reference := range []domain.SecretReference{
		{ID: "configured", Name: "Configured", SecretRef: "secret:gitlab/provider", Status: "enabled", CreatedAt: now, UpdatedAt: now},
		{ID: "inventory-failure", Name: "Inventory failure", SecretRef: "secret:delete/fail-closed", Status: "enabled", CreatedAt: now, UpdatedAt: now},
	} {
		if err := dataStore.CreateSecretReference(reference); err != nil {
			t.Fatal(err)
		}
	}

	configuredServer := NewServerWithOptions(dataStore, nil, nil, ServerOptions{
		Auth:                 AuthConfig{Enabled: true, AdminToken: "admin-token"},
		ConfiguredSecretRefs: []string{"secret://gitlab/provider"},
	}).Routes()
	response := doRequestWithHeaders(t, configuredServer, http.MethodDelete, "/api/secret-references/configured", "", bearer("admin-token"))
	if response.Code != http.StatusConflict {
		t.Fatalf("configured delete status = %d: %s", response.Code, response.Body.String())
	}
	if _, err := dataStore.ReadSecretReference("configured"); err != nil {
		t.Fatalf("in-use reference was deleted: %v", err)
	}

	failingInventoryServer := NewServerWithOptions(fixedSecretReferenceInventoryStore{
		Store:        dataStore,
		listBuildErr: errors.New("build inventory unavailable"),
	}, nil, nil, ServerOptions{
		Auth: AuthConfig{Enabled: true, AdminToken: "admin-token"},
	}).Routes()
	response = doRequestWithHeaders(t, failingInventoryServer, http.MethodDelete, "/api/secret-references/inventory-failure", "", bearer("admin-token"))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("inventory failure delete status = %d: %s", response.Code, response.Body.String())
	}
	if _, err := dataStore.ReadSecretReference("inventory-failure"); err != nil {
		t.Fatalf("reference was deleted while inventory unavailable: %v", err)
	}
}

func TestSecretReferenceUpdateInvalidatesVerificationWhenSemanticsChange(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	server := NewServerWithOptions(dataStore, nil, nil, ServerOptions{
		Auth: AuthConfig{Enabled: true, AdminToken: "admin-token", OperatorToken: "operator-token"},
		SecretResolver: func(string) (string, error) {
			return "resolved", nil
		},
	}).Routes()
	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references", `{"id":"rotation","name":"Rotation","secretRef":"secret:rotation/key","status":"enabled","version":"v1","owner":"owner-a"}`, bearer("admin-token"))
	if response.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", response.Code, response.Body.String())
	}

	verify := func() {
		t.Helper()
		verified := doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references/rotation/verify", "", bearer("operator-token"))
		if verified.Code != http.StatusOK {
			t.Fatalf("verify status = %d: %s", verified.Code, verified.Body.String())
		}
	}
	update := func(body string) domain.SecretReference {
		t.Helper()
		updated := doRequestWithHeaders(t, server, http.MethodPut, "/api/secret-references/rotation", body, bearer("admin-token"))
		if updated.Code != http.StatusOK {
			t.Fatalf("update status = %d: %s", updated.Code, updated.Body.String())
		}
		var reference domain.SecretReference
		if err := json.NewDecoder(updated.Body).Decode(&reference); err != nil {
			t.Fatal(err)
		}
		return reference
	}

	verify()
	ownerOnly := update(`{"name":"Rotation","secretRef":"secret:rotation/key","status":"enabled","version":"v1","owner":"owner-b"}`)
	if ownerOnly.LastCheckAt == nil || ownerOnly.LastSuccessAt == nil {
		t.Fatalf("owner-only update discarded verification: %#v", ownerOnly)
	}

	versionChanged := update(`{"name":"Rotation","secretRef":"secret:rotation/key","status":"enabled","version":"v2","owner":"owner-b"}`)
	assertSecretReferenceUnverified(t, versionChanged, "version change")

	verify()
	rotatedAt := time.Now().UTC().Truncate(time.Second)
	rotatedChanged := update(fmt.Sprintf(`{"name":"Rotation","secretRef":"secret:rotation/key","status":"enabled","version":"v2","owner":"owner-b","rotatedAt":%q}`, rotatedAt.Format(time.RFC3339)))
	assertSecretReferenceUnverified(t, rotatedChanged, "rotatedAt change")

	verify()
	disabled := update(fmt.Sprintf(`{"name":"Rotation","secretRef":"secret:rotation/key","status":"disabled","version":"v2","owner":"owner-b","rotatedAt":%q}`, rotatedAt.Format(time.RFC3339)))
	if disabled.LastSuccessAt == nil {
		t.Fatalf("disabling unexpectedly discarded verification before re-enable: %#v", disabled)
	}
	reenabled := update(fmt.Sprintf(`{"name":"Rotation","secretRef":"secret:rotation/key","status":"enabled","version":"v2","owner":"owner-b","rotatedAt":%q}`, rotatedAt.Format(time.RFC3339)))
	assertSecretReferenceUnverified(t, reenabled, "disabled to enabled")
}

func assertSecretReferenceUnverified(t *testing.T, reference domain.SecretReference, scenario string) {
	t.Helper()
	if reference.LastCheckAt != nil || reference.LastSuccessAt != nil || reference.LastFailureAt != nil || reference.LastError != "" {
		t.Fatalf("%s retained stale verification: %#v", scenario, reference)
	}
}
