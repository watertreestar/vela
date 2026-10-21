package api

import (
	"net/http"
	"testing"

	"vela/conductor/internal/config"
	"vela/conductor/internal/secret"
)

func TestSecretBackendSettingsCanBeManagedAndAreAdminOnly(t *testing.T) {
	t.Setenv("VELA_TEST_SECRET_DEMO", "resolved")
	st, _ := newTestServerStore(t)
	manager, err := secret.NewManager(config.Config{SecretBackend: "env", SecretEnvPrefix: "VELA_TEST_SECRET_"})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServerWithOptions(st, &fakeScheduler{}, nil, ServerOptions{Auth: testAuthConfig(), SecretResolver: manager.ResolveRef, SecretBackend: manager}).Routes()

	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/settings/secret-backend/test", `{"backend":"env","envPrefix":"VELA_TEST_SECRET_","testSecretRef":"secret:demo"}`, bearer("admin-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("expected test success, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, server, http.MethodPut, "/api/settings/secret-backend", `{"backend":"env","envPrefix":"VELA_TEST_SECRET_","testSecretRef":"secret:demo"}`, bearer("admin-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("expected update success, got %d: %s", response.Code, response.Body.String())
	}
	persisted, found, err := st.ReadSecretBackendSettings()
	if err != nil || !found || persisted.Backend != "env" || persisted.Origin != "managed" {
		t.Fatalf("unexpected persisted settings: found=%v settings=%#v err=%v", found, persisted, err)
	}
	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/settings/secret-backend", "", bearer("viewer-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("expected viewer read, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, server, http.MethodPut, "/api/settings/secret-backend", `{"backend":"disabled"}`, bearer("operator-token"))
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected admin-only update, got %d", response.Code)
	}
	response = doRequestWithHeaders(t, server, http.MethodPut, "/api/settings/secret-backend", `{"backend":"vault","vaultAddr":"https://vault.test","vaultToken":"must-not-be-accepted"}`, bearer("admin-token"))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected raw credential field rejection, got %d: %s", response.Code, response.Body.String())
	}
}
