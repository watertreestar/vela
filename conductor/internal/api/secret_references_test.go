package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vela/conductor/internal/domain"
	storepkg "vela/conductor/internal/store"
)

type blockingSecretReferenceInventoryStore struct {
	storepkg.Store
	started chan struct{}
	proceed chan struct{}
}

func (s blockingSecretReferenceInventoryStore) ListBuilds() ([]domain.Build, error) {
	close(s.started)
	<-s.proceed
	return s.Store.ListBuilds()
}

func TestSecretReferenceManagementLifecycleNeverReturnsValues(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	resolved := "top-secret-value"
	server := NewServerWithOptions(dataStore, &fakeScheduler{}, nil, ServerOptions{
		Auth: AuthConfig{Enabled: true, AdminToken: "admin-token", OperatorToken: "operator-token", ViewerToken: "viewer-token"},
		SecretResolver: func(ref string) (string, error) {
			if ref != "secret:gitlab/corp-reader" {
				t.Fatalf("unexpected ref: %s", ref)
			}
			return resolved, nil
		},
	}).Routes()

	body := `{"id":"gitlab-reader","name":"GitLab package reader","secretRef":"secret://gitlab/corp-reader","purpose":"Read packages","owner":"release-platform","status":"enabled","version":"v3"}`
	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references", body, bearer("viewer-token"))
	if response.Code != http.StatusForbidden {
		t.Fatalf("viewer create status = %d", response.Code)
	}
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references", body, bearer("admin-token"))
	if response.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), resolved) {
		t.Fatal("create response leaked secret value")
	}

	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references/gitlab-reader/verify", "", bearer("operator-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("verify status = %d: %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), resolved) {
		t.Fatal("verify response leaked secret value")
	}

	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/secret-references/readiness", "", bearer("viewer-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("readiness status = %d: %s", response.Code, response.Body.String())
	}
	var readiness domain.SecretReferenceReadiness
	if err := json.NewDecoder(response.Body).Decode(&readiness); err != nil {
		t.Fatal(err)
	}
	if readiness.Status != "ready" || readiness.Healthy != 1 || readiness.Total != 1 {
		t.Fatalf("unexpected readiness: %#v", readiness)
	}

	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/audit-events?resourceType=secret_reference", "", bearer("viewer-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("audit status = %d", response.Code)
	}
	if strings.Contains(response.Body.String(), resolved) {
		t.Fatal("audit response leaked secret value")
	}
	for _, action := range []string{"secret.reference.create", "secret.reference.verify"} {
		if !strings.Contains(response.Body.String(), action) {
			t.Fatalf("missing audit action %s", action)
		}
	}

	response = doRequestWithHeaders(t, server, http.MethodDelete, "/api/secret-references/gitlab-reader", "", bearer("admin-token"))
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d: %s", response.Code, response.Body.String())
	}
}

func TestSecretReferenceVerifyDoesNotOverwriteConcurrentDisable(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	resolverStarted := make(chan struct{})
	continueResolver := make(chan struct{})
	server := NewServerWithOptions(dataStore, &fakeScheduler{}, nil, ServerOptions{
		Auth: AuthConfig{Enabled: true, AdminToken: "admin-token", OperatorToken: "operator-token"},
		SecretResolver: func(string) (string, error) {
			close(resolverStarted)
			<-continueResolver
			return "resolved-value", nil
		},
	}).Routes()
	body := `{"id":"race","name":"Race","secretRef":"secret:race","status":"enabled"}`
	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references", body, bearer("admin-token"))
	if response.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", response.Code, response.Body.String())
	}

	var wait sync.WaitGroup
	wait.Add(1)
	var verifyStatus int
	go func() {
		defer wait.Done()
		verifyStatus = doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references/race/verify", "", bearer("operator-token")).Code
	}()
	<-resolverStarted
	updateBody := `{"name":"Race","secretRef":"secret:race","status":"disabled","owner":"new-owner"}`
	response = doRequestWithHeaders(t, server, http.MethodPut, "/api/secret-references/race", updateBody, bearer("admin-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("update status = %d: %s", response.Code, response.Body.String())
	}
	close(continueResolver)
	wait.Wait()
	if verifyStatus != http.StatusConflict {
		t.Fatalf("verify status = %d, want 409", verifyStatus)
	}
	current, err := dataStore.ReadSecretReference("race")
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != "disabled" || current.Owner != "new-owner" || current.LastCheckAt != nil {
		t.Fatalf("verification overwrote update: %#v", current)
	}
}

func TestSecretReferenceDeleteRejectsConcurrentEdit(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	now := time.Now().UTC()
	reference := domain.SecretReference{ID: "delete-race", Name: "Delete race", SecretRef: "secret:delete/race", Status: "enabled", CreatedAt: now, UpdatedAt: now}
	if err := dataStore.CreateSecretReference(reference); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	proceed := make(chan struct{})
	server := NewServerWithOptions(blockingSecretReferenceInventoryStore{Store: dataStore, started: started, proceed: proceed}, &fakeScheduler{}, nil, ServerOptions{
		Auth: AuthConfig{Enabled: true, AdminToken: "admin-token"},
	}).Routes()

	var wait sync.WaitGroup
	wait.Add(1)
	var deleteStatus int
	go func() {
		defer wait.Done()
		deleteStatus = doRequestWithHeaders(t, server, http.MethodDelete, "/api/secret-references/delete-race", "", bearer("admin-token")).Code
	}()
	<-started
	edited := reference
	edited.Owner = "new-owner"
	edited.UpdatedAt = now.Add(time.Second)
	if err := dataStore.UpdateSecretReference(edited, reference.UpdatedAt); err != nil {
		close(proceed)
		t.Fatal(err)
	}
	close(proceed)
	wait.Wait()
	if deleteStatus != http.StatusConflict {
		t.Fatalf("delete status = %d, want 409", deleteStatus)
	}
	current, err := dataStore.ReadSecretReference(reference.ID)
	if err != nil {
		t.Fatalf("concurrently edited reference was deleted: %v", err)
	}
	if current.Owner != "new-owner" {
		t.Fatalf("concurrent edit was lost: %#v", current)
	}
}

func TestSecretReferenceStoreFailuresRemainServerErrors(t *testing.T) {
	_, productsDir := newTestServerStore(t)
	dataDir := t.TempDir()
	dataStore, err := storepkg.NewJSONStore(dataDir, productsDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "secret_references.json"), []byte("not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := NewServerWithOptions(dataStore, &fakeScheduler{}, nil, ServerOptions{
		Auth: AuthConfig{Enabled: true, AdminToken: "admin-token", OperatorToken: "operator-token"},
	}).Routes()

	response := doRequestWithHeaders(t, server, http.MethodGet, "/api/secret-references/unknown", "", bearer("operator-token"))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("read store failure status = %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references", `{"id":"new","name":"New","secretRef":"secret:new"}`, bearer("admin-token"))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("create store failure status = %d: %s", response.Code, response.Body.String())
	}
}

func TestSecretReferenceReadinessAndMetricsAreAggregateOnly(t *testing.T) {
	now := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	checked := now.Add(-time.Hour)
	failure := now.Add(-30 * time.Minute)
	expires := now.Add(7 * 24 * time.Hour)
	references := []domain.SecretReference{
		{ID: "private-id", SecretRef: "secret:private/path", Status: "enabled", LastCheckAt: &checked, LastFailureAt: &failure},
		{ID: "rotating", SecretRef: "secret:rotating/path", Status: "enabled", LastCheckAt: &checked, LastSuccessAt: &checked, ExpiresAt: &expires},
		{ID: "unchecked", SecretRef: "secret:unchecked/path", Status: "enabled"},
	}
	inventory := newSecretReferenceInventory(nil)
	readiness := summarizeSecretReferenceGovernance(references, inventory, true, true, now)
	if readiness.Status != "not_ready" || readiness.Failing != 1 || readiness.Expiring != 1 || readiness.Unchecked != 1 {
		t.Fatalf("unexpected readiness: %#v", readiness)
	}
	metrics := buildSecretReferenceOperationalMetrics(references, inventory, true, true, true, now)
	if strings.Contains(metrics, "private-id") || strings.Contains(metrics, "private/path") {
		t.Fatalf("metrics leaked reference identity: %s", metrics)
	}
	for _, state := range []string{`state="failing"} 1`, `state="expiring"} 1`, `state="unchecked"} 1`} {
		if !strings.Contains(metrics, state) {
			t.Fatalf("missing metric %q in %s", state, metrics)
		}
	}
}

func TestSecretReferenceValidationAndFailedVerification(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	resolveErr := errors.New("backend credential rejected")
	server := NewServerWithOptions(dataStore, &fakeScheduler{}, nil, ServerOptions{
		Auth:           AuthConfig{Enabled: true, AdminToken: "admin-token", OperatorToken: "operator-token"},
		SecretResolver: func(string) (string, error) { return "", resolveErr },
	}).Routes()

	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references", `{"name":"bad","secretRef":"https://secret.invalid/value"}`, bearer("admin-token"))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid ref status = %d: %s", response.Code, response.Body.String())
	}

	body := `{"id":"signing","name":"Signing key","secretRef":"secret:signing/release","status":"enabled"}`
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references", body, bearer("admin-token"))
	if response.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/secret-references/signing/verify", "", bearer("operator-token"))
	if response.Code != http.StatusBadGateway {
		t.Fatalf("failed verify status = %d: %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), resolveErr.Error()) {
		t.Fatal("resolution cause must not be returned")
	}

	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/secret-references/signing", "", bearer("operator-token"))
	var reference domain.SecretReference
	if err := json.NewDecoder(response.Body).Decode(&reference); err != nil {
		t.Fatal(err)
	}
	if reference.LastFailureAt == nil || reference.LastError != "resolution failed" {
		t.Fatalf("unexpected failed state: %#v", reference)
	}
}
