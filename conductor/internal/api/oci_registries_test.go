package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vela/conductor/internal/store"
)

func TestOCIRegistryAdminWritesHumanReadsAndSecretOnly(t *testing.T) {
	providers, err := store.NewJSONStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := NewServerWithAuth(providers, nil, nil, AuthConfig{Enabled: true, AdminToken: "admin-test", OperatorToken: "operator-test", QAToken: "qa-test", ProductToken: "product-test", ViewerToken: "viewer-test", RunnerToken: "runner-test"})
	mux := http.NewServeMux()
	server.registerOCIRoutes(mux)
	request := func(method, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	payload := `{"id":"harbor","name":"Harbor","driver":"harbor","endpoint":"https://registry.example.test","authMode":"basic","username":"robot","secretRef":"secret:harbor","allowedRepositories":["team/*"],"allowedTokenRealmOrigins":["https://gitlab.example.test"],"enabled":true}`
	response := request("POST", "/api/oci-registries", "admin-test", payload)
	if response.Code != 201 {
		t.Fatalf("create: %d %s", response.Code, response.Body.String())
	}
	for _, token := range []string{"admin-test", "operator-test", "qa-test", "product-test", "viewer-test"} {
		response = request("GET", "/api/oci-registries", token, "")
		var page struct {
			Items []json.RawMessage `json:"items"`
		}
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &page) != nil || len(page.Items) != 1 {
			t.Fatalf("human read %s: %d %s", token, response.Code, response.Body.String())
		}
		if token != "admin-test" {
			for _, action := range []struct{ method, path string }{{"POST", "/api/oci-registries"}, {"PUT", "/api/oci-registries/harbor"}, {"DELETE", "/api/oci-registries/harbor"}, {"POST", "/api/oci-registries/harbor/test"}} {
				if denied := request(action.method, action.path, token, payload); denied.Code != 403 {
					t.Fatalf("non-admin write %s %s: %d", token, action.path, denied.Code)
				}
			}
		}
	}
	if response := request("GET", "/api/oci-registries", "runner-test", ""); response.Code != 403 {
		t.Fatalf("runner read: %d", response.Code)
	}
	for _, invalid := range []string{strings.Replace(payload, `"secret:harbor"`, `"raw-password"`, 1), strings.TrimSuffix(payload, "}") + `,"password":"raw-password"}`} {
		if response := request("POST", "/api/oci-registries", "admin-test", invalid); response.Code != 400 {
			t.Fatalf("raw credential payload accepted: %d", response.Code)
		}
	}
	if response := request("GET", "/api/oci-registries/harbor/tags?repository=other/image", "viewer-test", ""); response.Code != 403 || !strings.Contains(response.Body.String(), "OCI_REPOSITORY_NOT_ALLOWED") {
		t.Fatalf("repository allowlist: %d %s", response.Code, response.Body.String())
	}
	if response := request("DELETE", "/api/oci-registries/harbor", "admin-test", ""); response.Code != 204 {
		t.Fatalf("delete: %d %s", response.Code, response.Body.String())
	}
	if response := request("GET", "/api/oci-registries/harbor", "viewer-test", ""); response.Code != 404 || !strings.Contains(response.Body.String(), "OCI_REGISTRY_NOT_FOUND") {
		t.Fatalf("missing registry: %d %s", response.Code, response.Body.String())
	}
}
