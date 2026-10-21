package api

import (
	"net/http"
	"testing"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
)

func TestArtifactStorageSettingsCanBeManagedAndApplied(t *testing.T) {
	st, _ := newTestServerStore(t)
	manager, err := artifact.NewManager(config.Config{DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServerWithAuth(st, &fakeScheduler{}, manager, testAuthConfig()).Routes()

	response := doRequestWithHeaders(t, server, http.MethodPut, "/api/settings/artifact-storage", `{"backend":"local","credentialMode":"bootstrap"}`, bearer("admin-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("expected settings update success, got %d: %s", response.Code, response.Body.String())
	}
	persisted, found, err := st.ReadArtifactStorageSettings()
	if err != nil || !found || persisted.Backend != "local" || persisted.Origin != "managed" {
		t.Fatalf("unexpected persisted settings: found=%v settings=%#v err=%v", found, persisted, err)
	}

	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/settings/artifact-storage", "", bearer("viewer-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("expected viewer settings read, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, server, http.MethodPut, "/api/settings/artifact-storage", `{"backend":"local"}`, bearer("operator-token"))
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected admin-only settings write, got %d", response.Code)
	}
	response = doRequestWithHeaders(t, server, http.MethodPut, "/api/settings/artifact-storage", `{"backend":"s3","endpoint":"https://objects.example.test","bucket":"artifacts","accessKey":"raw-key","secretKey":"raw-secret"}`, bearer("admin-token"))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected raw credential fields to be rejected, got %d: %s", response.Code, response.Body.String())
	}
}
