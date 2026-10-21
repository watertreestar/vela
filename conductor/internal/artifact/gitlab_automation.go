package artifact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func (s *Store) ResolveGitLabProject(providerID string, project string) (domain.GitLabProject, error) {
	if err := s.validateGitLabProvider(providerID); err != nil {
		return domain.GitLabProject{}, err
	}
	project = strings.TrimSpace(project)
	if project == "" {
		return domain.GitLabProject{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "project is required").WithField("project")
	}
	var payload gitLabProjectPayload
	if _, err := s.gitLabCatalogJSON("/api/v4/projects/"+gitlabProjectPath(project), nil, &payload); err != nil {
		return domain.GitLabProject{}, err
	}
	if payload.ID <= 0 || !s.gitLabProjectPayloadAllowed(payload) {
		return domain.GitLabProject{}, apperr.Business("GITLAB_PROJECT_FORBIDDEN", "GitLab project is outside the provider allowlist")
	}
	return domain.GitLabProject{
		ID: payload.ID, Name: payload.Name, Path: payload.Path,
		PathWithNamespace: payload.PathWithNamespace, WebURL: payload.WebURL, Archived: payload.Archived,
	}, nil
}

func (s *Store) TriggerGitLabPipeline(providerID string, project string, ref string, variables map[string]string) (domain.GitLabPipeline, error) {
	resolved, err := s.ResolveGitLabProject(providerID, project)
	if err != nil {
		return domain.GitLabPipeline{}, err
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return domain.GitLabPipeline{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "ref is required").WithField("ref")
	}
	if len(variables) > 50 {
		return domain.GitLabPipeline{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "at most 50 pipeline variables are allowed").WithField("variables")
	}
	type pipelineVariable struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	keys := make([]string, 0, len(variables))
	for key := range variables {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pipelineVariables := make([]pipelineVariable, 0, len(keys))
	normalizedKeys := map[string]bool{}
	for _, rawKey := range keys {
		key := strings.TrimSpace(rawKey)
		value := variables[rawKey]
		if key == "" || len(key) > 255 || len(value) > 10_000 {
			return domain.GitLabPipeline{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "pipeline variable key or value is invalid").WithField("variables")
		}
		if normalizedKeys[key] {
			return domain.GitLabPipeline{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "pipeline variable keys must be unique after normalization").WithField("variables")
		}
		normalizedKeys[key] = true
		pipelineVariables = append(pipelineVariables, pipelineVariable{Key: key, Value: value})
	}
	payload := struct {
		Ref       string             `json:"ref"`
		Variables []pipelineVariable `json:"variables,omitempty"`
	}{Ref: ref, Variables: pipelineVariables}
	var response gitLabPipelinePayload
	endpoint := "/api/v4/projects/" + url.PathEscape(fmt.Sprintf("%d", resolved.ID)) + "/pipeline"
	if err := s.gitLabAutomationJSON(http.MethodPost, endpoint, payload, &response); err != nil {
		return domain.GitLabPipeline{}, err
	}
	return gitLabPipelineFromPayload(response), nil
}

func (s *Store) SetGitLabCommitStatus(providerID string, project string, commitSHA string, state string, name string, description string, targetURL string) error {
	resolved, err := s.ResolveGitLabProject(providerID, project)
	if err != nil {
		return err
	}
	commitSHA = strings.TrimSpace(commitSHA)
	if commitSHA == "" {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", "commitSha is required").WithField("commitSha")
	}
	state = strings.TrimSpace(state)
	switch state {
	case "pending", "running", "success", "failed", "canceled":
	default:
		return apperr.Validation("VALIDATION_INVALID_REQUEST", "GitLab commit status state is invalid").WithField("state")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", "GitLab commit status name is required").WithField("name")
	}
	payload := map[string]string{
		"state": state, "name": name,
		"description": strings.TrimSpace(description), "target_url": strings.TrimSpace(targetURL),
	}
	endpoint := "/api/v4/projects/" + url.PathEscape(fmt.Sprintf("%d", resolved.ID)) + "/statuses/" + url.PathEscape(commitSHA)
	return s.gitLabAutomationJSON(http.MethodPost, endpoint, payload, nil)
}

func (s *Store) gitLabAutomationJSON(method string, endpoint string, body any, target any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequest(method, s.gitlabPackageBaseURL+endpoint, bytes.NewReader(payload))
	if err != nil {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab provider request failed", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if err := s.applyGitLabAPIAuth(request); err != nil {
		return apperr.Dependency("GITLAB_CREDENTIAL_UNAVAILABLE", "GitLab provider credential could not be resolved", err)
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return gitLabDependencyError("GITLAB_API_FAILED", "GitLab provider request failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return apperr.Dependency("GITLAB_API_FAILED", fmt.Sprintf("GitLab provider returned HTTP %d", response.StatusCode), nil)
	}
	if target == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, gitLabCatalogResponseMaxBytes))
		s.gitlabCatalogCache.clear()
		return nil
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, gitLabCatalogResponseMaxBytes+1))
	if err != nil {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab provider response could not be read", err)
	}
	if int64(len(responseBody)) > gitLabCatalogResponseMaxBytes {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab provider response exceeded the size limit", nil)
	}
	if err := json.Unmarshal(responseBody, target); err != nil {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab provider returned invalid JSON", err)
	}
	s.gitlabCatalogCache.clear()
	return nil
}

func gitLabPipelineFromPayload(payload gitLabPipelinePayload) domain.GitLabPipeline {
	return domain.GitLabPipeline{
		ID: payload.ID, IID: payload.IID, ProjectID: payload.ProjectID,
		SHA: payload.SHA, Ref: payload.Ref, Status: payload.Status, Source: payload.Source,
		WebURL: payload.WebURL, CreatedAt: payload.CreatedAt, UpdatedAt: payload.UpdatedAt,
	}
}
