package api

import (
	"errors"
	"net/http"
	"reflect"

	"testing"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"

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

// Inject failures at each durable step without modifying the real Store.
type failingStorageSettingsStore struct {
	store.Store
	failInventory bool
}

func (s failingStorageSettingsStore) WriteStorageProviders(p []domain.StorageProviderSnapshot) error {
	if s.failInventory {
		return errors.New("inventory write failed")
	}
	return s.Store.WriteStorageProviders(p)
}
func (s failingStorageSettingsStore) WriteArtifactStorageSettings(domain.ArtifactStorageSettings) error {
	return errors.New("default write failed")
}
func TestArtifactStoragePersistenceFailureDoesNotPublish(t *testing.T) {
	for _, failInventory := range []bool{true, false} {
		t.Run(map[bool]string{true: "inventory", false: "default"}[failInventory], func(t *testing.T) {
			st, _ := newTestServerStore(t)
			manager, err := artifact.NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			before := manager.StorageSettings()
			server := NewServerWithAuth(failingStorageSettingsStore{Store: st, failInventory: failInventory}, &fakeScheduler{}, manager, testAuthConfig()).Routes()
			response := doRequestWithHeaders(t, server, http.MethodPut, "/api/settings/artifact-storage", `{"backend":"local","credentialMode":"bootstrap"}`, bearer("admin-token"))
			if response.Code != http.StatusInternalServerError {
				t.Fatalf("got %d: %s", response.Code, response.Body.String())
			}
			if !reflect.DeepEqual(before, manager.StorageSettings()) {
				t.Fatal("failed persistence published runtime default")
			}
			if _, found, err := st.ReadArtifactStorageSettings(); err != nil || found {
				t.Fatalf("default persisted on failure: %v %v", found, err)
			}
		})
	}
}
