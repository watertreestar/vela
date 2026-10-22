package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

var gitLabProviderIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

type gitLabProviderSettingsManager interface {
	GitLabProviderSettings() domain.GitLabProviderSettings
	TestGitLabProviderSettings(domain.GitLabProviderSettings) domain.GitLabProviderReadiness
	ApplyGitLabProviderSettings(domain.GitLabProviderSettings) error
}

func (s Server) getGitLabProviderSettings(w http.ResponseWriter, _ *http.Request) {
	manager, ok := s.artifacts.(gitLabProviderSettingsManager)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_PROVIDER_SETTINGS_UNAVAILABLE", "GitLab provider settings are unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, manager.GitLabProviderSettings())
}

func (s Server) testGitLabProviderSettings(w http.ResponseWriter, r *http.Request) {
	settings, ok := s.decodeGitLabProviderSettings(w, r)
	if !ok {
		return
	}
	manager, ok := s.artifacts.(gitLabProviderSettingsManager)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_PROVIDER_SETTINGS_UNAVAILABLE", "GitLab provider settings are unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, manager.TestGitLabProviderSettings(settings))
}

func (s Server) updateGitLabProviderSettings(w http.ResponseWriter, r *http.Request) {
	settings, ok := s.decodeGitLabProviderSettings(w, r)
	if !ok {
		return
	}
	manager, ok := s.artifacts.(gitLabProviderSettingsManager)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_PROVIDER_SETTINGS_UNAVAILABLE", "GitLab provider settings are unavailable", nil)
		return
	}
	if settings.Enabled {
		readiness := manager.TestGitLabProviderSettings(settings)
		if readiness.Status != "ready" && readiness.Status != "degraded" {
			code := readiness.ErrorCode
			if code == "" {
				code = "GITLAB_PROVIDER_NOT_READY"
			}
			message := readiness.Message
			if message == "" {
				message = "GitLab provider did not pass readiness validation"
			}
			writeAPIError(w, http.StatusBadGateway, code, message, nil)
			return
		}
	}
	previous := manager.GitLabProviderSettings()
	settings.Origin = "managed"
	settings.UpdatedAt = time.Now().UTC()
	if err := manager.ApplyGitLabProviderSettings(settings); err != nil {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "GITLAB_PROVIDER_APPLY_FAILED", "GitLab provider configuration could not be applied", nil, err)
		return
	}
	if err := s.store.WriteGitLabProviderSettings(settings); err != nil {
		_ = manager.ApplyGitLabProviderSettings(previous)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action: "settings.gitlab_provider.update", ResourceType: "system_setting", ResourceID: "gitlab-provider",
		Status: "success", Summary: "GitLab provider settings updated",
		Metadata: map[string]string{"providerId": settings.ID, "credentialType": settings.CredentialType, "enabled": boolString(settings.Enabled)},
	})
	writeJSON(w, http.StatusOK, manager.GitLabProviderSettings())
}

func (s Server) decodeGitLabProviderSettings(w http.ResponseWriter, r *http.Request) (domain.GitLabProviderSettings, bool) {
	var settings domain.GitLabProviderSettings
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&settings); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Invalid GitLab provider settings", nil)
		return settings, false
	}
	settings.ID = strings.TrimSpace(settings.ID)
	settings.Name = strings.TrimSpace(settings.Name)
	settings.BaseURL = strings.TrimRight(strings.TrimSpace(settings.BaseURL), "/")
	settings.CredentialType = strings.ToLower(strings.TrimSpace(settings.CredentialType))
	settings.Username = strings.TrimSpace(settings.Username)
	settings.SecretRef = strings.TrimSpace(settings.SecretRef)
	settings.ReadinessProject = strings.TrimSpace(settings.ReadinessProject)
	settings.RegistryUsername = strings.TrimSpace(settings.RegistryUsername)
	settings.RegistryScheme = strings.ToLower(strings.TrimSpace(settings.RegistryScheme))
	settings.WebhookURL = strings.TrimRight(strings.TrimSpace(settings.WebhookURL), "/")
	settings.WebhookSecretRef = strings.TrimSpace(settings.WebhookSecretRef)
	settings.WebhookManagementSecretRef = strings.TrimSpace(settings.WebhookManagementSecretRef)
	if settings.ID == "" {
		settings.ID = "default"
	}
	if settings.Name == "" {
		settings.Name = settings.ID
	}
	if !gitLabProviderIDPattern.MatchString(settings.ID) {
		writeAPIError(w, http.StatusBadRequest, "GITLAB_PROVIDER_ID_INVALID", "GitLab provider ID must use letters, numbers, dot, underscore, or dash", nil)
		return settings, false
	}
	if !settings.Enabled {
		return settings, true
	}
	parsed, err := url.Parse(settings.BaseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		writeAPIError(w, http.StatusBadRequest, "GITLAB_PROVIDER_URL_INVALID", "GitLab base URL must be an HTTP(S) origin without credentials, query, or fragment", nil)
		return settings, false
	}
	if parsed.Scheme == "http" && !gitLabLoopbackHost(parsed.Hostname()) {
		writeAPIError(w, http.StatusBadRequest, "GITLAB_PROVIDER_TLS_REQUIRED", "GitLab base URL must use HTTPS outside loopback development", nil)
		return settings, false
	}
	supported := map[string]bool{"private-token": true, "service-account-pat": true, "group-access-token": true, "project-access-token": true, "deploy-token": true, "ci-job-token": true}
	if !supported[settings.CredentialType] {
		writeAPIError(w, http.StatusBadRequest, "GITLAB_CREDENTIAL_TYPE_INVALID", "Unsupported GitLab credential type", nil)
		return settings, false
	}
	if settings.CredentialType == "deploy-token" && settings.Username == "" {
		writeAPIError(w, http.StatusBadRequest, "GITLAB_PROVIDER_USERNAME_REQUIRED", "Deploy Token requires its GitLab username", nil)
		return settings, false
	}
	if settings.SecretRef == "" {
		writeAPIError(w, http.StatusBadRequest, "GITLAB_PROVIDER_SECRET_REF_REQUIRED", "GitLab provider requires a Secret Backend reference", nil)
		return settings, false
	}
	if err := s.enforceConfiguredSecretReferenceGovernance(settings.SecretRef, time.Now().UTC()); err != nil {
		writeError(w, http.StatusConflict, err)
		return settings, false
	}
	webhookConfigured := settings.WebhookURL != "" || settings.WebhookSecretRef != "" || settings.WebhookManagementSecretRef != ""
	if webhookConfigured {
		if settings.WebhookURL == "" || settings.WebhookSecretRef == "" || settings.WebhookManagementSecretRef == "" {
			writeAPIError(w, http.StatusBadRequest, "GITLAB_WEBHOOK_SETTINGS_INCOMPLETE", "Webhook URL, verification secret reference, and management secret reference must be configured together", nil)
			return settings, false
		}
		parsedWebhook, err := url.Parse(settings.WebhookURL)
		expectedPath := "/api/integrations/gitlab/events/" + settings.ID
		if err != nil || parsedWebhook.Host == "" || (parsedWebhook.Scheme != "http" && parsedWebhook.Scheme != "https") || parsedWebhook.User != nil || parsedWebhook.RawQuery != "" || parsedWebhook.Fragment != "" || parsedWebhook.Path != expectedPath {
			writeAPIError(w, http.StatusBadRequest, "GITLAB_WEBHOOK_URL_INVALID", "Webhook URL must be an HTTP(S) URL whose path matches the Provider ID callback endpoint", nil)
			return settings, false
		}
		if parsedWebhook.Scheme == "http" && !gitLabLoopbackHost(parsedWebhook.Hostname()) {
			writeAPIError(w, http.StatusBadRequest, "GITLAB_WEBHOOK_TLS_REQUIRED", "Webhook URL must use HTTPS outside loopback development", nil)
			return settings, false
		}
		if settings.WebhookSecretRef == settings.SecretRef || settings.WebhookSecretRef == settings.WebhookManagementSecretRef {
			writeAPIError(w, http.StatusBadRequest, "GITLAB_WEBHOOK_SECRET_REUSE_FORBIDDEN", "Webhook verification secret must not reuse a GitLab API credential", nil)
			return settings, false
		}
		for _, reference := range []string{settings.WebhookSecretRef, settings.WebhookManagementSecretRef} {
			if err := s.enforceConfiguredSecretReferenceGovernance(reference, time.Now().UTC()); err != nil {
				writeError(w, http.StatusConflict, err)
				return settings, false
			}
		}
	}
	return settings, true
}

func gitLabLoopbackHost(host string) bool {
	if strings.EqualFold(strings.TrimSpace(host), "localhost") {
		return true
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsLoopback()
}

func boolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
