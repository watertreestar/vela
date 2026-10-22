package artifact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

type gitLabProjectWebhookPayload struct {
	ID                    int64  `json:"id"`
	ProjectID             int64  `json:"project_id"`
	URL                   string `json:"url"`
	PipelineEvents        bool   `json:"pipeline_events"`
	PushEvents            bool   `json:"push_events"`
	EnableSSLVerification bool   `json:"enable_ssl_verification"`
	AlertStatus           string `json:"alert_status"`
	DisabledUntil         string `json:"disabled_until"`
	CreatedAt             string `json:"created_at"`
}

func (s *Store) ListGitLabProjectWebhooks(providerID string, project string, callbackURL string, managementToken string) (domain.GitLabProjectWebhookStatus, error) {
	resolved, err := s.ResolveGitLabProject(providerID, project)
	if err != nil {
		return domain.GitLabProjectWebhookStatus{}, err
	}
	callbackURL = strings.TrimSpace(callbackURL)
	if callbackURL == "" || strings.TrimSpace(managementToken) == "" {
		return domain.GitLabProjectWebhookStatus{}, apperr.Conflict("GITLAB_WEBHOOK_MANAGEMENT_NOT_CONFIGURED", "GitLab webhook URL and management credential are required")
	}
	var payload []gitLabProjectWebhookPayload
	endpoint := "/api/v4/projects/" + strconv.FormatInt(resolved.ID, 10) + "/hooks?per_page=100"
	if err := s.gitLabWebhookManagementJSON(http.MethodGet, endpoint, nil, managementToken, &payload); err != nil {
		return domain.GitLabProjectWebhookStatus{}, err
	}
	items := make([]domain.GitLabProjectWebhook, 0, len(payload))
	for _, hook := range payload {
		if strings.TrimSpace(hook.URL) != callbackURL {
			continue
		}
		items = append(items, gitLabProjectWebhookFromPayload(hook, true))
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	duplicates := 0
	if len(items) > 1 {
		duplicates = len(items) - 1
	}
	return domain.GitLabProjectWebhookStatus{
		Project: resolved, CallbackURL: callbackURL, Configured: len(items) > 0,
		DuplicateCount: duplicates, Items: items,
	}, nil
}

func (s *Store) EnsureGitLabProjectWebhook(providerID string, project string, callbackURL string, managementToken string, webhookSecret string) (domain.GitLabProjectWebhookResult, error) {
	status, err := s.ListGitLabProjectWebhooks(providerID, project, callbackURL, managementToken)
	if err != nil {
		return domain.GitLabProjectWebhookResult{}, err
	}
	if strings.TrimSpace(webhookSecret) == "" {
		return domain.GitLabProjectWebhookResult{}, apperr.Conflict("GITLAB_WEBHOOK_SECRET_UNAVAILABLE", "GitLab webhook verification secret is unavailable")
	}
	payload := map[string]any{
		"url": callbackURL, "token": webhookSecret,
		"pipeline_events": true, "push_events": false, "job_events": false,
		"tag_push_events": false, "merge_requests_events": false,
		"issues_events": false, "wiki_page_events": false,
		"enable_ssl_verification": true,
	}
	created := len(status.Items) == 0
	endpoint := "/api/v4/projects/" + strconv.FormatInt(status.Project.ID, 10) + "/hooks"
	method := http.MethodPost
	if !created {
		method = http.MethodPut
		endpoint += "/" + strconv.FormatInt(status.Items[0].ID, 10)
	}
	var response gitLabProjectWebhookPayload
	if err := s.gitLabWebhookManagementJSON(method, endpoint, payload, managementToken, &response); err != nil {
		return domain.GitLabProjectWebhookResult{}, err
	}
	s.gitlabCatalogCache.clear()
	return domain.GitLabProjectWebhookResult{
		Webhook: gitLabProjectWebhookFromPayload(response, true), Created: created,
		DuplicateCount: status.DuplicateCount,
	}, nil
}

func (s *Store) DeleteGitLabProjectWebhook(providerID string, project string, hookID int64, callbackURL string, managementToken string) error {
	if hookID <= 0 {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", "hookId must be a positive integer").WithField("hookId")
	}
	status, err := s.ListGitLabProjectWebhooks(providerID, project, callbackURL, managementToken)
	if err != nil {
		return err
	}
	found := false
	for _, hook := range status.Items {
		if hook.ID == hookID {
			found = true
			break
		}
	}
	if !found {
		return apperr.NotFound("managed GitLab project webhook", strconv.FormatInt(hookID, 10))
	}
	endpoint := "/api/v4/projects/" + strconv.FormatInt(status.Project.ID, 10) + "/hooks/" + strconv.FormatInt(hookID, 10)
	if err := s.gitLabWebhookManagementJSON(http.MethodDelete, endpoint, nil, managementToken, nil); err != nil {
		return err
	}
	s.gitlabCatalogCache.clear()
	return nil
}

func (s *Store) gitLabWebhookManagementJSON(method string, endpoint string, body any, managementToken string, target any) error {
	var requestBody io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		requestBody = bytes.NewReader(payload)
	}
	requestURL := s.gitlabPackageBaseURL + endpoint
	parsed, err := url.Parse(requestURL)
	if err != nil || !sameURLOrigin(requestURL, s.gitlabPackageBaseURL) {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab webhook management URL is invalid", err)
	}
	request, err := http.NewRequest(method, parsed.String(), requestBody)
	if err != nil {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab webhook management request failed", err)
	}
	request.Header.Set("PRIVATE-TOKEN", strings.TrimSpace(managementToken))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return gitLabDependencyError("GITLAB_API_FAILED", "GitLab webhook management request failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return apperr.Dependency("GITLAB_WEBHOOK_MANAGEMENT_FAILED", fmt.Sprintf("GitLab webhook API returned HTTP %d", response.StatusCode), nil)
	}
	if target == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, gitLabCatalogResponseMaxBytes))
		return nil
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, gitLabCatalogResponseMaxBytes+1))
	if err != nil {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab webhook response could not be read", err)
	}
	if int64(len(responseBody)) > gitLabCatalogResponseMaxBytes {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab webhook response exceeded the size limit", nil)
	}
	if err := json.Unmarshal(responseBody, target); err != nil {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab webhook API returned invalid JSON", err)
	}
	return nil
}

func gitLabProjectWebhookFromPayload(payload gitLabProjectWebhookPayload, managed bool) domain.GitLabProjectWebhook {
	return domain.GitLabProjectWebhook{
		ID: payload.ID, ProjectID: payload.ProjectID, URL: payload.URL,
		PipelineEvents: payload.PipelineEvents, PushEvents: payload.PushEvents,
		EnableSSLVerification: payload.EnableSSLVerification, AlertStatus: payload.AlertStatus,
		DisabledUntil: payload.DisabledUntil, CreatedAt: payload.CreatedAt, Managed: managed,
	}
}
