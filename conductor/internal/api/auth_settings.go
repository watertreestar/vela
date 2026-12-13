package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

type publicAuthConfiguration struct {
	Enabled                 bool   `json:"enabled"`
	LocalLoginEnabled       bool   `json:"localLoginEnabled"`
	OIDCEnabled             bool   `json:"oidcEnabled"`
	StaticTokenLoginEnabled bool   `json:"staticTokenLoginEnabled"`
	AuthorizationURL        string `json:"authorizationUrl,omitempty"`
	BrokerURL        string `json:"brokerUrl,omitempty"`
	ClientID         string `json:"clientId,omitempty"`
	Scope            string `json:"scope,omitempty"`
	ResponseType     string `json:"responseType,omitempty"`
	RoleClaim        string `json:"roleClaim,omitempty"`
	AdminRole        string `json:"adminRole,omitempty"`
	OperatorRole     string `json:"operatorRole,omitempty"`
	QARole           string `json:"qaRole,omitempty"`
	ProductRole      string `json:"productRole,omitempty"`
	ViewerRole       string `json:"viewerRole,omitempty"`
}

type authDiscoveryRequest struct {
	Issuer string `json:"issuer"`
}

type authDiscoveryResponse struct {
	Issuer           string `json:"issuer"`
	AuthorizationURL string `json:"authorizationUrl"`
	TokenURL         string `json:"tokenUrl"`
	JWKSURL          string `json:"jwksUrl"`
}

func (s Server) publicAuthConfig(w http.ResponseWriter, _ *http.Request) {
	auth := s.authConfig()
	brokerURL := ""
	if s.oidcBrokerEnabled() {
		brokerURL = "/api/auth/oidc/token"
	}
	oidcEnabled := browserOIDCLoginConfigured(auth)
	staticEnabled := strings.TrimSpace(auth.AdminToken) != "" ||
		strings.TrimSpace(auth.OperatorToken) != "" ||
		strings.TrimSpace(auth.QAToken) != "" ||
		strings.TrimSpace(auth.ProductToken) != "" ||
		strings.TrimSpace(auth.ViewerToken) != ""
	writeJSON(w, http.StatusOK, publicAuthConfiguration{
		Enabled: auth.Enabled, LocalLoginEnabled: s.hasEnabledLocalUsers(), OIDCEnabled: oidcEnabled, StaticTokenLoginEnabled: staticEnabled,
		AuthorizationURL: auth.OIDCAuthorizationURL, BrokerURL: brokerURL,
		ClientID: auth.OIDCClientID, Scope: defaultString(auth.OIDCScope, "openid profile email"),
		ResponseType: defaultString(auth.OIDCResponseType, "code"), RoleClaim: defaultString(auth.OIDCRoleClaim, "roles"),
		AdminRole: defaultString(auth.OIDCAdminRole, roleAdmin), OperatorRole: defaultString(auth.OIDCOperatorRole, roleOperator),
		QARole: defaultString(auth.OIDCQARole, roleQA), ProductRole: defaultString(auth.OIDCProductRole, roleProduct),
		ViewerRole: defaultString(auth.OIDCViewerRole, roleViewer),
	})
}

func (s Server) getAuthSettings(w http.ResponseWriter, _ *http.Request) {
	if s.authManager == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "AUTH_SETTINGS_UNAVAILABLE", "Authentication settings are unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, s.authManager.Settings())
}

func (s Server) discoverAuthSettings(w http.ResponseWriter, r *http.Request) {
	var input authDiscoveryRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Invalid OIDC discovery request", nil)
		return
	}
	issuer := strings.TrimRight(strings.TrimSpace(input.Issuer), "/")
	parsed, err := url.ParseRequestURI(issuer)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		writeAPIError(w, http.StatusBadRequest, "AUTH_DISCOVERY_ISSUER_INVALID", "OIDC issuer must be an HTTP(S) origin or path without credentials, query, or fragment", nil)
		return
	}
	discoveryURL := issuer + "/.well-known/openid-configuration"
	requestCtx, cancel := context.WithTimeout(r.Context(), oidcHTTPTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		writeAPIErrorWithCause(w, http.StatusBadRequest, "AUTH_DISCOVERY_FAILED", "OIDC discovery request could not be created", nil, err)
		return
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "AUTH_DISCOVERY_FAILED", "OIDC discovery endpoint could not be reached", nil, err)
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "AUTH_DISCOVERY_FAILED", "OIDC discovery endpoint rejected the request", nil, fmt.Errorf("discovery endpoint returned HTTP %d", response.StatusCode))
		return
	}
	var document struct {
		Issuer                string `json:"issuer"`
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
		JWKSURI               string `json:"jwks_uri"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&document); err != nil {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "AUTH_DISCOVERY_FAILED", "OIDC discovery document is invalid", nil, err)
		return
	}
	if strings.TrimRight(strings.TrimSpace(document.Issuer), "/") != issuer {
		writeAPIError(w, http.StatusBadGateway, "AUTH_DISCOVERY_ISSUER_MISMATCH", "OIDC discovery issuer does not match the requested issuer", nil)
		return
	}
	for label, raw := range map[string]string{"authorization_endpoint": document.AuthorizationEndpoint, "token_endpoint": document.TokenEndpoint, "jwks_uri": document.JWKSURI} {
		endpoint, parseErr := url.ParseRequestURI(strings.TrimSpace(raw))
		if parseErr != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" || endpoint.User != nil || endpoint.Fragment != "" {
			writeAPIError(w, http.StatusBadGateway, "AUTH_DISCOVERY_DOCUMENT_INVALID", fmt.Sprintf("OIDC discovery field %s must be an HTTP(S) URL", label), nil)
			return
		}
	}
	writeJSON(w, http.StatusOK, authDiscoveryResponse{Issuer: document.Issuer, AuthorizationURL: document.AuthorizationEndpoint, TokenURL: document.TokenEndpoint, JWKSURL: document.JWKSURI})
}

func (s Server) testAuthSettings(w http.ResponseWriter, r *http.Request) {
	settings, config, ok := s.decodeAndTestAuthSettings(w, r)
	if !ok {
		return
	}
	if err := testAuthConnectivity(r.Context(), settings, config); err != nil {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "AUTH_SETTINGS_TEST_FAILED", "Authentication provider test failed", nil, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "oidcVerified": config.oidcConfig().enabled(), "checkedAt": time.Now().UTC()})
}

func (s Server) updateAuthSettings(w http.ResponseWriter, r *http.Request) {
	settings, config, ok := s.decodeAndTestAuthSettings(w, r)
	if !ok {
		return
	}
	if err := testAuthConnectivity(r.Context(), settings, config); err != nil {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "AUTH_SETTINGS_TEST_FAILED", "Authentication provider test failed", nil, err)
		return
	}
	previous := s.authManager.Settings()
	settings.Origin = "managed"
	settings.UpdatedAt = time.Now().UTC()
	settings.BootstrapRecovery = previous.BootstrapRecovery
	if err := s.authManager.ApplySettings(settings); err != nil {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "AUTH_SETTINGS_APPLY_FAILED", "Authentication settings could not be applied", nil, err)
		return
	}
	if err := s.store.WriteAuthSettings(settings); err != nil {
		_ = s.authManager.ApplySettings(previous)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "settings.auth.update", ResourceType: "system_setting", ResourceID: "auth", Status: "success", Summary: "authentication settings updated", Metadata: map[string]string{"enabled": fmt.Sprint(settings.Enabled), "issuer": settings.Issuer}})
	writeJSON(w, http.StatusOK, s.authManager.Settings())
}

func (s Server) decodeAndTestAuthSettings(w http.ResponseWriter, r *http.Request) (domain.AuthSettings, AuthConfig, bool) {
	var settings domain.AuthSettings
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&settings); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Invalid authentication settings", nil)
		return settings, AuthConfig{}, false
	}
	if s.authManager == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "AUTH_SETTINGS_UNAVAILABLE", "Authentication settings are unavailable", nil)
		return settings, AuthConfig{}, false
	}
	settings.BootstrapRecovery = s.authManager.Settings().BootstrapRecovery
	if settings.Enabled && strings.TrimSpace(s.executionHMACKey) == "" {
		writeAPIError(w, http.StatusConflict, "AUTH_SETTINGS_INVALID", "Runner execution HMAC key is required before authentication can be enabled", nil)
		return settings, AuthConfig{}, false
	}
	for _, ref := range []string{settings.ClientSecretRef, settings.SessionHMACSecretRef} {
		if strings.TrimSpace(ref) == "" {
			continue
		}
		if err := s.enforceConfiguredSecretReferenceGovernance(ref, time.Now().UTC()); err != nil {
			writeError(w, http.StatusConflict, err)
			return settings, AuthConfig{}, false
		}
	}
	if settings.ResponseType != "" && settings.ResponseType != "code" && settings.ResponseType != "token" {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_VALUE", "responseType must be code or token", nil)
		return settings, AuthConfig{}, false
	}
	config, err := s.authManager.TestSettings(settings)
	if err != nil {
		writeAPIErrorWithCause(w, http.StatusConflict, "AUTH_SETTINGS_INVALID", "Authentication settings are not safe to apply", nil, err)
		return settings, AuthConfig{}, false
	}
	if settings.Enabled && !s.dryRun && strings.TrimSpace(config.RunnerToken) == "" {
		writeAPIError(w, http.StatusBadRequest, "AUTH_SETTINGS_INVALID", "AUTH_RUNNER_TOKEN is required before enabling authentication when DRY_RUN=false", nil)
		return settings, AuthConfig{}, false
	}
	return settings, config, true
}

func testAuthConnectivity(ctx context.Context, settings domain.AuthSettings, config AuthConfig) error {
	if !settings.Enabled || !config.oidcConfig().enabled() {
		return nil
	}
	for label, raw := range map[string]string{"issuer": settings.Issuer, "jwksUrl": settings.JWKSURL, "authorizationUrl": settings.AuthorizationURL} {
		if strings.TrimSpace(raw) == "" && label == "authorizationUrl" {
			continue
		}
		parsed, err := url.ParseRequestURI(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("%s must be an HTTP(S) URL", label)
		}
	}
	requestCtx, cancel := context.WithTimeout(ctx, oidcHTTPTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, settings.JWKSURL, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("JWKS endpoint returned HTTP %d", response.StatusCode)
	}
	var jwks oidcJWKS
	if err := json.NewDecoder(response.Body).Decode(&jwks); err != nil {
		return err
	}
	if len(jwks.Keys) == 0 {
		return fmt.Errorf("JWKS endpoint returned no keys")
	}
	return nil
}
