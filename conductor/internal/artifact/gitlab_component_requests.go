package artifact

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func (m *Manager) GetGitLabCommit(providerID, project, ref string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.current
	id, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return "", err
	}
	var payload struct {
		ID string `json:"id"`
	}
	_, err = s.gitLabCatalogJSON(fmt.Sprintf("/api/v4/projects/%d/repository/commits/%s", id, url.PathEscape(ref)), nil, &payload)
	if err != nil {
		return "", err
	}
	if len(payload.ID) != 40 && len(payload.ID) != 64 {
		return "", apperr.Business("COMPONENT_SOURCE_MISMATCH", "GitLab did not resolve a full commit")
	}
	if _, err := hex.DecodeString(payload.ID); err != nil {
		return "", apperr.Business("COMPONENT_SOURCE_MISMATCH", "GitLab returned an invalid commit")
	}
	return strings.ToLower(payload.ID), nil
}

func (m *Manager) ReadGitLabPipeline(providerID, project string, id int64) (domain.GitLabPipeline, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.current
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.GitLabPipeline{}, err
	}
	if id <= 0 {
		return domain.GitLabPipeline{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "positive pipeline ID required")
	}
	var payload gitLabPipelinePayload
	_, err = s.gitLabCatalogJSON(fmt.Sprintf("/api/v4/projects/%d/pipelines/%d", projectID, id), nil, &payload)
	if err != nil {
		return domain.GitLabPipeline{}, err
	}
	if payload.ID != id || payload.ProjectID != projectID {
		return domain.GitLabPipeline{}, apperr.Business("COMPONENT_SOURCE_MISMATCH", "GitLab pipeline identity does not match")
	}
	return gitLabPipelineFromPayload(payload), nil
}

func (m *Manager) GitLabPipelineRequestID(providerID, project string, id int64) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.current
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return "", err
	}
	// Bound pagination instead of assuming that the request marker is on page 1.
	marker := ""
	for page := 1; page <= 20; page++ {
		var values []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		header, err := s.gitLabCatalogJSON(fmt.Sprintf("/api/v4/projects/%d/pipelines/%d/variables", projectID, id), url.Values{"per_page": {"100"}, "page": {strconv.Itoa(page)}}, &values)
		if err != nil {
			return "", err
		}
		for _, v := range values {
			if v.Key != "VELA_COMPONENT_REQUEST_ID" {
				continue
			}
			if marker != "" {
				return "", apperr.Business("COMPONENT_SOURCE_MISMATCH", "duplicate GitLab request marker")
			}
			marker = v.Value
		}
		if headerPage(header, "X-Next-Page") == 0 && len(values) < 100 {
			return marker, nil
		}
	}
	return "", apperr.Dependency("GITLAB_API_FAILED", "pipeline variables exceed reconciliation limit", nil)
}

func (m *Manager) FindGitLabRequestPipelines(providerID, project, sha, requestID string) ([]domain.GitLabPipeline, error) {
	result := []domain.GitLabPipeline{}
	for page := 1; page <= 20; page++ {
		m.mu.RLock()
		s := m.current
		projectID, err := s.allowedGitLabProjectID(providerID, project)
		var values []gitLabPipelinePayload
		var header http.Header
		if err == nil {
			header, err = s.gitLabCatalogJSON(fmt.Sprintf("/api/v4/projects/%d/pipelines", projectID), url.Values{"sha": {sha}, "per_page": {"100"}, "page": {strconv.Itoa(page)}}, &values)
		}
		m.mu.RUnlock()
		if err != nil {
			return nil, err
		}
		for _, value := range values {
			pipeline := gitLabPipelineFromPayload(value)
			if pipeline.ProjectID != projectID || pipeline.SHA != sha {
				return nil, apperr.Business("COMPONENT_SOURCE_MISMATCH", "pipeline search returned another project or commit")
			}
			marker, err := m.GitLabPipelineRequestID(providerID, project, pipeline.ID)
			if err != nil {
				return nil, err
			}
			if marker == requestID {
				result = append(result, pipeline)
			}
		}
		if headerPage(header, "X-Next-Page") == 0 && len(values) < 100 {
			return result, nil
		}
	}
	return nil, apperr.Dependency("GITLAB_API_FAILED", "pipeline search exceeds reconciliation limit; explicit administrator resolution required", nil)
}

func (m *Manager) ReadGitLabJob(providerID, project string, id int64) (domain.GitLabJob, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.current
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.GitLabJob{}, err
	}
	var payload gitLabJobPayload
	_, err = s.gitLabCatalogJSON(fmt.Sprintf("/api/v4/projects/%d/jobs/%d", projectID, id), nil, &payload)
	if err != nil {
		return domain.GitLabJob{}, err
	}
	if payload.ID != id {
		return domain.GitLabJob{}, apperr.Business("COMPONENT_SOURCE_MISMATCH", "GitLab job identity does not match")
	}
	return gitLabJobFromPayload(payload, payload.Pipeline.ID), nil
}

func (m *Manager) CancelGitLabPipeline(providerID, project string, id int64) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.current
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return err
	}
	return s.gitLabAutomationJSON(http.MethodPost, fmt.Sprintf("/api/v4/projects/%d/pipelines/%d/cancel", projectID, id), struct{}{}, nil)
}
