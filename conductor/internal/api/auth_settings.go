package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

type publicAuthConfiguration struct {
	Enabled          bool   `json:"enabled"`
	AuthorizationURL string `json:"authorizationUrl,omitempty"`
	BrokerURL        string `json:"brokerUrl,omitempty"`
	ClientID         string `json:"clientId,omitempty"`
	Scope            string `json:"scope,omitempty"`
	ResponseType     string `json:"responseType,omitempty"`
	RoleClaim        string `json:"roleClaim,omitempty"`
	AdminRole        string `json:"adminRole,omitempty"`
	OperatorRole     string `json:"operatorRole,omitempty"`
	ViewerRole       string `json:"viewerRole,omitempty"`
}

func (s Server) publicAuthConfig(w http.ResponseWriter, _ *http.Request) {
	auth := s.authConfig()
	brokerURL := ""
	if s.oidcBrokerEnabled() {
		brokerURL = "/api/auth/oidc/token"
	}
	writeJSON(w, http.StatusOK, publicAuthConfiguration{
		Enabled: auth.Enabled, AuthorizationURL: auth.OIDCAuthorizationURL, BrokerURL: brokerURL,
		ClientID: auth.OIDCClientID, Scope: defaultString(auth.OIDCScope, "openid profile email"),
		ResponseType: defaultString(auth.OIDCResponseType, "code"), RoleClaim: defaultString(auth.OIDCRoleClaim, "roles"),
		AdminRole: defaultString(auth.OIDCAdminRole, roleAdmin), OperatorRole: defaultString(auth.OIDCOperatorRole, roleOperator), ViewerRole: defaultString(auth.OIDCViewerRole, roleViewer),
	})
}

func (s Server) getAuthSettings(w http.ResponseWriter, _ *http.Request) {
	if s.authManager == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "AUTH_SETTINGS_UNAVAILABLE", "Authentication settings are unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, s.authManager.Settings())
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
