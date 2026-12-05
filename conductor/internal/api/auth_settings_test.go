package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
)

func TestManagedAuthSettingsAndPublicConfiguration(t *testing.T) {
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"keys":[{"kty":"RSA","kid":"test","n":"AQAB","e":"AQAB"}]}`))
	}))
	t.Cleanup(jwks.Close)
	t.Setenv("VELA_AUTH_SESSION_KEY", strings.Repeat("k", 32))
	secretManager, err := secret.NewManager(config.Config{SecretBackend: "env", SecretEnvPrefix: "VELA_AUTH_"})
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := testAuthConfig()
	bootstrap.QAToken, bootstrap.ProductToken = "qa-token", "product-token"
	manager, err := NewAuthManager(bootstrap, secretManager.ResolveRef)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := newTestServerStore(t)
	now := time.Now().UTC()
	if err := st.CreateSecretReference(domain.SecretReference{ID: "session-key", Name: "Session key", SecretRef: "secret:session-key", Status: "enabled", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithOptions(st, nil, nil, ServerOptions{Auth: bootstrap, AuthManager: manager, RunnerExecutionHMACKey: "execution-key"}).Routes()
	body := `{"enabled":true,"authorizationUrl":"https://idp.example.test/authorize","issuer":"https://idp.example.test","audience":"vela","jwksUrl":"` + jwks.URL + `","tokenUrl":"https://idp.example.test/token","clientId":"vela-studio","scope":"openid profile","responseType":"code","roleClaim":"roles","subjectClaim":"sub","adminRole":"platform-admin","operatorRole":"platform-operator","qaRole":"platform-qa","productRole":"platform-product","viewerRole":"platform-viewer","sessionHmacSecretRef":"secret:session-key","sessionTtlSeconds":1800,"sessionStore":true}`

	response := doRequestWithHeaders(t, handler, http.MethodPost, "/api/settings/auth/test", body, bearer("admin-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("expected test success, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/auth", body, bearer("admin-token"))
	if response.Code != http.StatusOK {
		t.Fatalf("expected update success, got %d: %s", response.Code, response.Body.String())
	}
	persisted, found, err := st.ReadAuthSettings()
	if err != nil || !found || persisted.Origin != "managed" || persisted.SessionHMACSecretRef != "secret:session-key" {
		t.Fatalf("unexpected persisted settings: found=%v settings=%#v err=%v", found, persisted, err)
	}
	if persisted.QARole != "platform-qa" || persisted.ProductRole != "platform-product" {
		t.Fatalf("role mappings were not persisted: qa=%q product=%q", persisted.QARole, persisted.ProductRole)
	}
	reloaded, err := NewAuthManager(bootstrap, secretManager.ResolveRef)
	if err != nil {
		t.Fatal(err)
	}
	if err := reloaded.ApplySettings(persisted); err != nil {
		t.Fatal(err)
	}
	if snapshot := reloaded.Snapshot(); snapshot.OIDCQARole != "platform-qa" || snapshot.OIDCProductRole != "platform-product" {
		t.Error("persisted role mappings were not restored")
	}
	response = doRequestWithHeaders(t, handler, http.MethodGet, "/api/auth/config", "", nil)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "session-key") || !strings.Contains(response.Body.String(), `"clientId":"vela-studio"`) {
		t.Fatalf("unexpected public config: %d %s", response.Code, response.Body.String())
	}
	var public publicAuthConfiguration
	if err := json.Unmarshal(response.Body.Bytes(), &public); err != nil {
		t.Fatal(err)
	}
	if public.QARole != "platform-qa" || public.ProductRole != "platform-product" {
		t.Fatalf("unexpected public role mappings: qa=%q product=%q", public.QARole, public.ProductRole)
	}
	for _, value := range []string{bootstrap.AdminToken, bootstrap.OperatorToken, bootstrap.QAToken, bootstrap.ProductToken, bootstrap.ViewerToken, bootstrap.RunnerToken, strings.Repeat("k", 32)} {
		if strings.Contains(response.Body.String(), value) {
			t.Error("public configuration exposed a credential")
		}
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/auth", body, bearer("operator-token"))
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected admin-only update, got %d", response.Code)
	}
}

func TestAuthSettingsDiscoveryReturnsSafeProviderMetadata(t *testing.T) {
	var issuer string
	discovery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"` + issuer + `","authorization_endpoint":"` + issuer + `/authorize","token_endpoint":"` + issuer + `/token","jwks_uri":"` + issuer + `/jwks"}`))
	}))
	issuer = discovery.URL
	t.Cleanup(discovery.Close)
	st, _ := newTestServerStore(t)
	handler := NewServerWithAuth(st, nil, nil, testAuthConfig()).Routes()

	response := doRequestWithHeaders(t, handler, http.MethodPost, "/api/settings/auth/discover", `{"issuer":"`+issuer+`"}`, bearer("admin-token"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"jwksUrl":"`+issuer+`/jwks"`) {
		t.Fatalf("unexpected discovery response: %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "secret") {
		t.Fatalf("discovery response leaked secret material: %s", response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPost, "/api/settings/auth/discover", `{"issuer":"`+issuer+`"}`, bearer("operator-token"))
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected admin-only discovery, got %d", response.Code)
	}
}

func TestAuthSettingsDiscoveryRejectsIssuerMismatch(t *testing.T) {
	discovery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"issuer":"https://other.example.test","authorization_endpoint":"https://other.example.test/authorize","token_endpoint":"https://other.example.test/token","jwks_uri":"https://other.example.test/jwks"}`))
	}))
	t.Cleanup(discovery.Close)
	st, _ := newTestServerStore(t)
	handler := NewServerWithAuth(st, nil, nil, testAuthConfig()).Routes()
	response := doRequestWithHeaders(t, handler, http.MethodPost, "/api/settings/auth/discover", `{"issuer":"`+discovery.URL+`"}`, bearer("admin-token"))
	if response.Code != http.StatusBadGateway || !strings.Contains(response.Body.String(), "AUTH_DISCOVERY_ISSUER_MISMATCH") {
		t.Fatalf("expected issuer mismatch, got %d: %s", response.Code, response.Body.String())
	}
}

func TestAuthSettingsRejectRawSecretFieldsAndLockout(t *testing.T) {
	st, _ := newTestServerStore(t)
	bootstrap := AuthConfig{Enabled: false}
	manager, err := NewAuthManager(bootstrap, nil)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithOptions(st, nil, nil, ServerOptions{Auth: bootstrap, AuthManager: manager, RunnerExecutionHMACKey: "execution-key"}).Routes()
	response := doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/auth", `{"enabled":true}`, nil)
	if response.Code != http.StatusConflict {
		t.Fatalf("expected lockout protection, got %d: %s", response.Code, response.Body.String())
	}
	missingBrowserLogin := `{"enabled":true,"issuer":"https://idp.example.test","audience":"vela","jwksUrl":"https://idp.example.test/jwks","clientId":"vela-studio","responseType":"token"}`
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/auth", missingBrowserLogin, nil)
	if response.Code != http.StatusConflict {
		t.Fatalf("expected missing authorization URL to be rejected, got %d: %s", response.Code, response.Body.String())
	}
	missingCodeBroker := `{"enabled":true,"authorizationUrl":"https://idp.example.test/authorize","issuer":"https://idp.example.test","audience":"vela","jwksUrl":"https://idp.example.test/jwks","tokenUrl":"https://idp.example.test/token","clientId":"vela-studio","responseType":"code"}`
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/auth", missingCodeBroker, nil)
	if response.Code != http.StatusConflict {
		t.Fatalf("expected missing session HMAC to be rejected, got %d: %s", response.Code, response.Body.String())
	}
	response = doRequestWithHeaders(t, handler, http.MethodPut, "/api/settings/auth", `{"enabled":false,"clientSecret":"raw-secret"}`, nil)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected raw secret rejection, got %d: %s", response.Code, response.Body.String())
	}
}

func TestAuthManagerQAAndProductRoleDefaultsAndBootstrap(t *testing.T) {
	for _, test := range []struct {
		name    string
		qa      string
		product string
		wantQA  string
		wantPM  string
	}{
		{"defaults", "", "", roleQA, roleProduct},
		{"custom", "corp-qa", "corp-product", "corp-qa", "corp-product"},
		{"trimmed", " corp-qa ", " corp-product ", "corp-qa", "corp-product"},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager, err := NewAuthManager(AuthConfig{
				Enabled: true, AdminToken: "admin-token", QAToken: "qa-token", ProductToken: "product-token",
				OIDCQARole: test.qa, OIDCProductRole: test.product,
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			settings, snapshot := manager.Settings(), manager.Snapshot()
			if settings.QARole != test.wantQA || settings.ProductRole != test.wantPM ||
				snapshot.OIDCQARole != test.wantQA || snapshot.OIDCProductRole != test.wantPM {
				t.Fatalf("unexpected role defaults: qa=%q product=%q", settings.QARole, settings.ProductRole)
			}
			legacy := settings
			legacy.QARole, legacy.ProductRole = "", ""
			if err := manager.ApplySettings(legacy); err != nil {
				t.Fatal(err)
			}
			if current := manager.Settings(); current.QARole != roleQA || current.ProductRole != roleProduct {
				t.Fatal("legacy settings without new roles did not receive safe defaults")
			}
			if current := manager.Snapshot(); current.QAToken != "qa-token" || current.ProductToken != "product-token" {
				t.Fatal("managed settings discarded static bootstrap role credentials")
			}
		})
	}
}

func TestAuthManagerHotUpdatesQAAndProductRoles(t *testing.T) {
	key := newTestRSAKey(t)
	jwks := newTestJWKSServer(t, key, "oidc-key")
	t.Cleanup(jwks.Close)
	bootstrap := testOIDCAuthConfig(jwks.URL)
	bootstrap.AdminToken = "admin-token"
	manager, err := NewAuthManager(bootstrap, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings := manager.Settings()
	settings.QARole, settings.ProductRole = "managed-qa", "managed-product"
	tested, err := manager.TestSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	if tested.OIDCQARole != settings.QARole || tested.OIDCProductRole != settings.ProductRole {
		t.Fatal("settings test did not use the requested role mappings")
	}
	if current := manager.Settings(); current.QARole != roleQA || current.ProductRole != roleProduct {
		t.Fatal("testing settings mutated active role mappings")
	}
	server := Server{authManager: manager}
	for _, role := range []string{roleQA, roleProduct} {
		t.Run(role, func(t *testing.T) {
			token := signTestJWT(t, key, "oidc-key", map[string]any{
				"iss": bootstrap.OIDCIssuer, "aud": bootstrap.OIDCAudience, "sub": "alice",
				"groups": []string{"managed-" + role}, "exp": time.Now().Add(time.Hour).Unix(),
			})
			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			request.Header.Set("Authorization", "Bearer "+token)
			if _, ok := server.authenticate(request); ok {
				t.Fatal("inactive managed role mapping was accepted")
			}
			if err := manager.ApplySettings(settings); err != nil {
				t.Fatal(err)
			}
			principal, ok := server.authenticate(request)
			if !ok || principal.Role != role {
				t.Fatalf("hot role mapping was not applied: %#v authenticated=%v", principal, ok)
			}
			if err := manager.ApplySettings(authSettingsFromConfig(bootstrap)); err != nil {
				t.Fatal(err)
			}
			if _, ok := server.authenticate(request); ok {
				t.Fatal("removed role mapping remained active")
			}
		})
	}
}
