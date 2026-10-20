package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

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
	readiness := summarizeSecretReferenceReadiness(references, true, now)
	if readiness.Status != "not_ready" || readiness.Failing != 1 || readiness.Expiring != 1 || readiness.Unchecked != 1 {
		t.Fatalf("unexpected readiness: %#v", readiness)
	}
	metrics := buildSecretReferenceMetrics(references, now)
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
