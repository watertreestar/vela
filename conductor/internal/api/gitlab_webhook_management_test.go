package api

import (
	"encoding/json"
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

func TestVelaManagesGitLabProjectWebhookWithSeparateCredentials(t *testing.T) {
	const callbackURL = "https://vela.example.test/api/integrations/gitlab/events/corp-gitlab"
	var hook *map[string]any
	var createPayload map[string]any
	var updateCount, deleteCount int
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v4/projects" && r.URL.Query().Get("membership") == "true":
			if r.Header.Get("PRIVATE-TOKEN") != "provider-read-token" {
				t.Fatalf("readiness used the wrong credential")
			}
			_, _ = w.Write([]byte(`[{"id":42,"name":"engine","path":"engine","path_with_namespace":"platform/engine"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v4/projects/42":
			if r.Header.Get("PRIVATE-TOKEN") != "provider-read-token" {
				t.Fatalf("project validation used the wrong credential")
			}
			_, _ = w.Write([]byte(`{"id":42,"name":"engine","path":"engine","path_with_namespace":"platform/engine"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v4/projects/42/hooks":
			assertWebhookManagementToken(t, r)
			if hook == nil {
				_, _ = w.Write([]byte(`[]`))
			} else {
				_ = json.NewEncoder(w).Encode([]map[string]any{*hook})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/v4/projects/42/hooks":
			assertWebhookManagementToken(t, r)
			if err := json.NewDecoder(r.Body).Decode(&createPayload); err != nil {
				t.Fatal(err)
			}
			if createPayload["token"] != "incoming-webhook-secret" || createPayload["url"] != callbackURL || createPayload["pipeline_events"] != true || createPayload["push_events"] != false || createPayload["enable_ssl_verification"] != true {
				t.Fatalf("unsafe webhook create payload: %#v", createPayload)
			}
			created := map[string]any{"id": float64(9), "project_id": float64(42), "url": callbackURL, "pipeline_events": true, "push_events": false, "enable_ssl_verification": true, "alert_status": "executable"}
			hook = &created
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(created)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v4/projects/42/hooks/9":
			assertWebhookManagementToken(t, r)
			updateCount++
			_ = json.NewEncoder(w).Encode(*hook)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v4/projects/42/hooks/9":
			assertWebhookManagementToken(t, r)
			deleteCount++
			hook = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected GitLab request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer gitlab.Close()

	dataStore, _ := newTestServerStore(t)
	now := time.Now().UTC()
	for _, reference := range []domain.SecretReference{
		{ID: "provider", Name: "Provider reader", SecretRef: "secret:gitlab/provider", Status: "enabled", CreatedAt: now, UpdatedAt: now},
		{ID: "webhook", Name: "Webhook verification", SecretRef: "secret:gitlab/webhook", Status: "enabled", CreatedAt: now, UpdatedAt: now},
		{ID: "manager", Name: "Webhook manager", SecretRef: "secret:gitlab/webhook-manager", Status: "enabled", CreatedAt: now, UpdatedAt: now},
	} {
		if err := dataStore.CreateSecretReference(reference); err != nil {
			t.Fatal(err)
		}
	}
	manager, err := artifact.NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageTimeout: time.Second}, func(reference string) (string, error) {
		switch reference {
		case "secret:gitlab/provider":
			return "provider-read-token", nil
		case "secret:gitlab/webhook":
			return "incoming-webhook-secret", nil
		case "secret:gitlab/webhook-manager":
			return "maintainer-api-token", nil
		default:
			return "", fmt.Errorf("unexpected secret reference %s", reference)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithOptions(dataStore, &fakeScheduler{}, manager, ServerOptions{
		Auth:                  testAuthConfig(),
		GitLabAutomationRules: []GitLabAutomationRule{{ProviderID: "corp-gitlab", Project: "42", Refs: []string{"main"}}},
	}).Routes()
	settings := fmt.Sprintf(`{"enabled":true,"id":"corp-gitlab","name":"Company GitLab","baseUrl":%q,"credentialType":"service-account-pat","secretRef":"secret:gitlab/provider","webhookUrl":%q,"webhookSecretRef":"secret:gitlab/webhook","webhookManagementSecretRef":"secret:gitlab/webhook-manager"}`, gitlab.URL, callbackURL)
	response := doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/gitlab-provider", settings, bearer("admin-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("configure provider: %d %s", response.Code, response.Body.String())
	}

	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/source-providers/corp-gitlab/project-webhooks?project=42", "", bearer("admin-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"configured":false`) {
		t.Fatalf("list unconfigured webhook: %d %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/source-providers/corp-gitlab/project-webhooks", `{"project":"42"}`, bearer("operator-token"))
	if response.Code != http.StatusForbidden {
		t.Fatalf("operator must not manage external hooks: %d", response.Code)
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/source-providers/corp-gitlab/project-webhooks", `{"project":"42"}`, bearer("admin-token"))
	if response.Code != http.StatusCreated || strings.Contains(response.Body.String(), "incoming-webhook-secret") || strings.Contains(response.Body.String(), "maintainer-api-token") {
		t.Fatalf("create webhook failed or leaked a secret: %d %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/source-providers/corp-gitlab/project-webhooks", `{"project":"42"}`, bearer("admin-token"))
	if response.Code != http.StatusOK || updateCount != 1 {
		t.Fatalf("ensure webhook was not idempotent: %d updates=%d body=%s", response.Code, updateCount, response.Body.String())
	}
	event := `{"object_kind":"pipeline","project":{"id":42,"path_with_namespace":"platform/engine"},"object_attributes":{"id":101,"status":"success","ref":"main","sha":"abcdef123456","url":"https://gitlab.example/pipelines/101"}}`
	response = doRequestWithHeaders(t, handler, http.MethodPost, "/api/integrations/gitlab/events/corp-gitlab", event, map[string]string{
		"X-Gitlab-Event-UUID": "delivery-managed-secret", "X-Gitlab-Token": "incoming-webhook-secret",
	})
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"state":"candidate_registered"`) {
		t.Fatalf("managed webhook secret was not active for incoming delivery: %d %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodDelete, "/api/source-providers/corp-gitlab/project-webhooks/9?project=42", "", bearer("admin-token"))
	if response.Code != http.StatusNoContent || deleteCount != 1 {
		t.Fatalf("delete managed webhook failed: %d deletes=%d %s", response.Code, deleteCount, response.Body.String())
	}
}

func assertWebhookManagementToken(t *testing.T, request *http.Request) {
	t.Helper()
	if request.Header.Get("PRIVATE-TOKEN") != "maintainer-api-token" {
		t.Fatalf("webhook API did not use the separate management credential")
	}
}

func TestManagedGitLabProviderRejectsIncompleteOrReusedWebhookSecrets(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	now := time.Now().UTC()
	for _, reference := range []domain.SecretReference{
		{ID: "provider", Name: "Provider", SecretRef: "secret:gitlab/provider", Status: "enabled", CreatedAt: now, UpdatedAt: now},
		{ID: "manager", Name: "Manager", SecretRef: "secret:gitlab/manager", Status: "enabled", CreatedAt: now, UpdatedAt: now},
	} {
		if err := dataStore.CreateSecretReference(reference); err != nil {
			t.Fatal(err)
		}
	}
	manager, err := artifact.NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, func(string) (string, error) { return "token", nil })
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithOptions(dataStore, &fakeScheduler{}, manager, ServerOptions{Auth: testAuthConfig()}).Routes()
	base := `{"enabled":true,"id":"corp","name":"Corp","baseUrl":"https://gitlab.example.test","credentialType":"service-account-pat","secretRef":"secret:gitlab/provider"`
	response := doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/gitlab-provider", base+`,"webhookUrl":"https://vela.example.test/api/integrations/gitlab/events/corp"}`, bearer("admin-token"))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "GITLAB_WEBHOOK_SETTINGS_INCOMPLETE") {
		t.Fatalf("expected incomplete webhook settings rejection, got %d %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/gitlab-provider", base+`,"webhookUrl":"https://vela.example.test/api/integrations/gitlab/events/corp","webhookSecretRef":"secret:gitlab/provider","webhookManagementSecretRef":"secret:gitlab/manager"}`, bearer("admin-token"))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "GITLAB_WEBHOOK_SECRET_REUSE_FORBIDDEN") {
		t.Fatalf("expected API token reuse rejection, got %d %s", response.Code, response.Body.String())
	}
}
