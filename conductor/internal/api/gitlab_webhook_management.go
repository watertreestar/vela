package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

type gitLabProjectWebhookManager interface {
	ListGitLabProjectWebhooks(providerID string, project string) (domain.GitLabProjectWebhookStatus, error)
	EnsureGitLabProjectWebhook(providerID string, project string) (domain.GitLabProjectWebhookResult, error)
	DeleteGitLabProjectWebhook(providerID string, project string, hookID int64) error
}

type gitLabProjectWebhookRequest struct {
	Project string `json:"project"`
}

func (s Server) listGitLabProjectWebhooks(w http.ResponseWriter, r *http.Request) {
	manager, ok := s.gitLabProjectWebhookManager(w)
	if !ok {
		return
	}
	providerID := strings.TrimSpace(r.PathValue("id"))
	project := strings.TrimSpace(r.URL.Query().Get("project"))
	if project == "" {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", "project is required", nil)
		return
	}
	if !s.enforceGitLabWebhookManagementRefs(w, r, providerID, false) {
		return
	}
	status, err := manager.ListGitLabProjectWebhooks(providerID, project)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action: "gitlab.webhook.list", ResourceType: "source_provider", ResourceID: providerID,
		Status: "success", Summary: "GitLab project webhook status listed",
		Metadata: map[string]string{"project": project, "configured": boolString(status.Configured)},
	})
	writeJSON(w, http.StatusOK, status)
}

func (s Server) ensureGitLabProjectWebhook(w http.ResponseWriter, r *http.Request) {
	manager, ok := s.gitLabProjectWebhookManager(w)
	if !ok {
		return
	}
	var input gitLabProjectWebhookRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || strings.TrimSpace(input.Project) == "" {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Request body must contain a project", nil)
		return
	}
	providerID := strings.TrimSpace(r.PathValue("id"))
	project := strings.TrimSpace(input.Project)
	if !s.enforceGitLabWebhookManagementRefs(w, r, providerID, true) {
		return
	}
	result, err := manager.EnsureGitLabProjectWebhook(providerID, project)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	statusCode, action := http.StatusOK, "updated"
	if result.Created {
		statusCode, action = http.StatusCreated, "created"
	}
	s.recordAudit(r, domain.AuditEvent{
		Action: "gitlab.webhook.ensure", ResourceType: "gitlab_project_webhook", ResourceID: strconv.FormatInt(result.Webhook.ID, 10),
		Status: "success", Summary: "GitLab project webhook " + action,
		Metadata: map[string]string{"providerId": providerID, "project": project, "operation": action, "duplicateCount": strconv.Itoa(result.DuplicateCount)},
	})
	writeJSON(w, statusCode, result)
}

func (s Server) deleteGitLabProjectWebhook(w http.ResponseWriter, r *http.Request) {
	manager, ok := s.gitLabProjectWebhookManager(w)
	if !ok {
		return
	}
	providerID := strings.TrimSpace(r.PathValue("id"))
	project := strings.TrimSpace(r.URL.Query().Get("project"))
	hookID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("hookId")), 10, 64)
	if project == "" || err != nil || hookID <= 0 {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", "project and a positive hookId are required", nil)
		return
	}
	if !s.enforceGitLabWebhookManagementRefs(w, r, providerID, false) {
		return
	}
	if err := manager.DeleteGitLabProjectWebhook(providerID, project, hookID); err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action: "gitlab.webhook.delete", ResourceType: "gitlab_project_webhook", ResourceID: strconv.FormatInt(hookID, 10),
		Status: "success", Summary: "Vela-managed GitLab project webhook deleted",
		Metadata: map[string]string{"providerId": providerID, "project": project},
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s Server) gitLabProjectWebhookManager(w http.ResponseWriter) (gitLabProjectWebhookManager, bool) {
	manager, ok := s.artifacts.(gitLabProjectWebhookManager)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_WEBHOOK_MANAGEMENT_UNAVAILABLE", "GitLab webhook management is unavailable", nil)
		return nil, false
	}
	return manager, true
}

func (s Server) enforceGitLabWebhookManagementRefs(w http.ResponseWriter, r *http.Request, providerID string, includeVerificationSecret bool) bool {
	settingsManager, ok := s.artifacts.(gitLabProviderSettingsManager)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_WEBHOOK_MANAGEMENT_UNAVAILABLE", "GitLab provider settings are unavailable", nil)
		return false
	}
	settings := settingsManager.GitLabProviderSettings()
	if strings.TrimSpace(settings.WebhookURL) == "" || strings.TrimSpace(settings.WebhookManagementSecretRef) == "" || (includeVerificationSecret && strings.TrimSpace(settings.WebhookSecretRef) == "") {
		writeAPIError(w, http.StatusConflict, "GITLAB_WEBHOOK_MANAGEMENT_NOT_CONFIGURED", "Configure the webhook URL and governed secret references in GitLab Provider settings first", nil)
		return false
	}
	references := []string{s.gitLabProviderCredentialRef(), settings.WebhookManagementSecretRef}
	if includeVerificationSecret {
		references = append(references, settings.WebhookSecretRef)
	}
	if err := s.enforceSecretReferenceGovernance(references, time.Now().UTC()); err != nil {
		s.recordRuntimeSecretGovernanceFailure(r, providerID, "gitlab_webhook_management", err)
		writeError(w, http.StatusConflict, err)
		return false
	}
	return true
}
