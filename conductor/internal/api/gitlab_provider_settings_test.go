package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestManagedGitLabProviderUsesGovernedOrganizationCredential(t *testing.T) {
	var projectRequests int
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/projects" || r.URL.Query().Get("membership") != "true" {
			t.Fatalf("unexpected GitLab readiness request: %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		if r.Header.Get("PRIVATE-TOKEN") != "organization-token" {
			t.Fatal("managed provider did not resolve its server-side credential")
		}
		projectRequests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":42,"name":"engine","path":"engine","path_with_namespace":"platform/engine"}]`))
	}))
	defer gitlab.Close()

	dataStore, _ := newTestServerStore(t)
	now := time.Now().UTC()
	if err := dataStore.CreateSecretReference(domain.SecretReference{
		ID: "gitlab-org", Name: "GitLab organization token", SecretRef: "secret:gitlab/org-reader",
		Purpose: "Provider project discovery", Owner: "platform", Status: "enabled", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	manager, err := artifact.NewManager(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageTimeout: time.Second, GitLabProviderID: "bootstrap",
	}, func(ref string) (string, error) {
		if ref != "secret:gitlab/org-reader" {
			return "", fmt.Errorf("unexpected secret reference: %s", ref)
		}
		return "organization-token", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithOptions(dataStore, &fakeScheduler{}, manager, ServerOptions{Auth: testAuthConfig()}).Routes()
	body := fmt.Sprintf(`{"enabled":true,"id":"corp-gitlab","name":"Company GitLab","baseUrl":%q,"credentialType":"service-account-pat","secretRef":"secret:gitlab/org-reader","allowedProjects":[]}`, gitlab.URL)

	response := doRequestWithHeaders(t, handler, http.MethodPost, "/api/settings/gitlab-provider/test", body, bearer("admin-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"ready"`) {
		t.Fatalf("expected ready provider test, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/gitlab-provider", body, bearer("admin-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("expected provider update success, got %d: %s", response.Code, response.Body.String())
	}
	persisted, found, err := dataStore.ReadGitLabProviderSettings()
	if err != nil || !found || persisted.SecretRef != "secret:gitlab/org-reader" || len(persisted.AllowedProjects) != 0 {
		t.Fatalf("unexpected persisted provider settings: found=%v settings=%#v err=%v", found, persisted, err)
	}
	if projectRequests < 2 {
		t.Fatalf("expected test and apply readiness requests, got %d", projectRequests)
	}

	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/settings/gitlab-provider", "", bearer("viewer-token"))
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "organization-token") {
		t.Fatalf("viewer response failed or leaked credential: %d %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/gitlab-provider", body, bearer("operator-token"))
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected admin-only provider update, got %d", response.Code)
	}
}

func TestManagedGitLabProviderRejectsRawAndUnmanagedCredentials(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	manager, err := artifact.NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, func(string) (string, error) { return "token", nil })
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithOptions(dataStore, &fakeScheduler{}, manager, ServerOptions{Auth: testAuthConfig()}).Routes()
	body := `{"enabled":true,"id":"corp","name":"Corp","baseUrl":"https://gitlab.example.test","credentialType":"service-account-pat","secretRef":"secret:gitlab/missing"}`
	response := doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/gitlab-provider", body, bearer("admin-token"))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "SECRET_REFERENCE_UNMANAGED") {
		t.Fatalf("expected unmanaged secret rejection, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/gitlab-provider", strings.TrimSuffix(body, "}")+`,"token":"raw"}`, bearer("admin-token"))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected raw token field rejection, got %d: %s", response.Code, response.Body.String())
	}
}
