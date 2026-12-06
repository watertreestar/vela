package artifact

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

// Hub observation deliberately bypasses the catalog cache: stale running or
// terminal data must not win over a newer webhook or a successful retry.
func (s *Store) gitLabHubGet(endpoint string, query url.Values, target any) (http.Header, error) {
	requestURL := s.gitlabPackageBaseURL + endpoint
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	request, err := s.newGitLabRequest(requestURL)
	if err != nil {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab request could not be prepared", err)
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return nil, gitLabDependencyError("GITLAB_API_FAILED", "GitLab request failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, apperr.NotFound("GitLab resource", endpoint)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, apperr.Dependency("GITLAB_API_FAILED", fmt.Sprintf("GitLab returned HTTP %d", response.StatusCode), nil)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, gitLabCatalogResponseMaxBytes+1))
	if err != nil {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab response could not be read", err)
	}
	if int64(len(raw)) > gitLabCatalogResponseMaxBytes {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab response exceeded the size limit", nil)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab returned invalid JSON", err)
	}
	return response.Header, nil
}

func (s *Store) ListGitLabHubRefs(provider, project string) (domain.GitLabHubRefs, error) {
	resolved, err := s.allowedGitLabProject(provider, project)
	if err != nil {
		return domain.GitLabHubRefs{}, err
	}
	result := domain.GitLabHubRefs{Branches: []domain.GitLabHubRef{}, Tags: []domain.GitLabHubRef{}}
	for _, kind := range []string{"branches", "tags"} {
		for page := 1; ; {
			var refs []struct {
				Name   string `json:"name"`
				Commit struct {
					ID string `json:"id"`
				} `json:"commit"`
			}
			header, err := s.gitLabHubGet("/api/v4/projects/"+strconv.FormatInt(resolved.ID, 10)+"/repository/"+kind, url.Values{"page": {strconv.Itoa(page)}, "per_page": {"100"}}, &refs)
			if err != nil {
				return result, err
			}
			for _, ref := range refs {
				item := domain.GitLabHubRef{Name: ref.Name, CommitSHA: ref.Commit.ID}
				if kind == "branches" {
					result.Branches = append(result.Branches, item)
				} else {
					result.Tags = append(result.Tags, item)
				}
			}
			next := headerPage(header, "X-Next-Page")
			if next == 0 {
				break
			}
			if next <= page {
				return result, apperr.Dependency("GITLAB_API_FAILED", "GitLab returned invalid pagination", nil)
			}
			page = next
		}
	}
	return result, nil
}

func (s *Store) GetGitLabHubPipeline(provider, project string, pipelineID int64) (domain.GitLabPipeline, error) {
	resolved, err := s.allowedGitLabProject(provider, project)
	if err != nil {
		return domain.GitLabPipeline{}, err
	}
	return s.gitLabHubPipeline(resolved.ID, pipelineID)
}

func (s *Store) gitLabHubPipeline(projectID, pipelineID int64) (domain.GitLabPipeline, error) {
	if pipelineID <= 0 {
		return domain.GitLabPipeline{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "pipelineId must be positive")
	}
	var payload gitLabPipelinePayload
	_, err := s.gitLabHubGet("/api/v4/projects/"+strconv.FormatInt(projectID, 10)+"/pipelines/"+strconv.FormatInt(pipelineID, 10), nil, &payload)
	if err != nil {
		return domain.GitLabPipeline{}, err
	}
	if payload.ID != pipelineID || payload.ProjectID != projectID {
		return domain.GitLabPipeline{}, apperr.New(apperr.KindForbidden, "GITLAB_PIPELINE_IDENTITY_MISMATCH", "Pipeline does not belong to the managed project")
	}
	return gitLabPipelineFromPayload(payload), nil
}

func (s *Store) ListGitLabHubJobs(provider, project string, pipelineID int64) ([]domain.GitLabJob, error) {
	resolved, err := s.allowedGitLabProject(provider, project)
	if err != nil {
		return nil, err
	}
	if _, err := s.gitLabHubPipeline(resolved.ID, pipelineID); err != nil {
		return nil, err
	}
	result := []domain.GitLabJob{}
	for page := 1; ; {
		var jobs []gitLabJobPayload
		header, err := s.gitLabHubGet("/api/v4/projects/"+strconv.FormatInt(resolved.ID, 10)+"/pipelines/"+strconv.FormatInt(pipelineID, 10)+"/jobs", url.Values{"page": {strconv.Itoa(page)}, "per_page": {"100"}}, &jobs)
		if err != nil {
			return nil, err
		}
		for _, job := range jobs {
			if job.ID <= 0 || job.Pipeline.ID != pipelineID {
				return nil, apperr.New(apperr.KindForbidden, "GITLAB_JOB_IDENTITY_MISMATCH", "Job does not belong to the requested pipeline")
			}
			result = append(result, gitLabJobFromPayload(job, pipelineID))
		}
		next := headerPage(header, "X-Next-Page")
		if next == 0 {
			break
		}
		if next <= page {
			return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab returned invalid pagination", nil)
		}
		page = next
	}
	return result, nil
}

func (s *Store) MutateGitLabHubPipeline(provider, project string, pipelineID int64, action string) (domain.GitLabPipeline, error) {
	if action != "cancel" && action != "retry" {
		return domain.GitLabPipeline{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "Unsupported pipeline action")
	}
	resolved, err := s.allowedGitLabProject(provider, project)
	if err != nil {
		return domain.GitLabPipeline{}, err
	}
	if _, err := s.gitLabHubPipeline(resolved.ID, pipelineID); err != nil {
		return domain.GitLabPipeline{}, err
	}
	var payload gitLabPipelinePayload
	if err := s.gitLabAutomationJSON(http.MethodPost, "/api/v4/projects/"+strconv.FormatInt(resolved.ID, 10)+"/pipelines/"+strconv.FormatInt(pipelineID, 10)+"/"+action, struct{}{}, &payload); err != nil {
		return domain.GitLabPipeline{}, err
	}
	if payload.ID != pipelineID || payload.ProjectID != resolved.ID {
		return domain.GitLabPipeline{}, apperr.New(apperr.KindForbidden, "GITLAB_PIPELINE_IDENTITY_MISMATCH", "Pipeline response identity does not match")
	}
	return gitLabPipelineFromPayload(payload), nil
}

func (s *Store) GetGitLabHubJobLogTail(provider, project string, jobID int64, lines int) (domain.GitLabHubLogTail, error) {
	if jobID <= 0 || lines < 1 || lines > 2000 {
		return domain.GitLabHubLogTail{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "jobId must be positive and lines must be between 1 and 2000")
	}
	resolved, err := s.allowedGitLabProject(provider, project)
	if err != nil {
		return domain.GitLabHubLogTail{}, err
	}
	endpoint := "/api/v4/projects/" + strconv.FormatInt(resolved.ID, 10) + "/jobs/" + strconv.FormatInt(jobID, 10)
	var job gitLabJobPayload
	if _, err := s.gitLabHubGet(endpoint, nil, &job); err != nil {
		return domain.GitLabHubLogTail{}, err
	}
	if job.ID != jobID || job.Pipeline.ID <= 0 {
		return domain.GitLabHubLogTail{}, apperr.New(apperr.KindForbidden, "GITLAB_JOB_IDENTITY_MISMATCH", "Job identity does not match")
	}
	if _, err := s.gitLabHubPipeline(resolved.ID, job.Pipeline.ID); err != nil {
		return domain.GitLabHubLogTail{}, err
	}
	request, err := s.newGitLabRequest(s.gitlabPackageBaseURL + endpoint + "/trace")
	if err != nil {
		return domain.GitLabHubLogTail{}, err
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return domain.GitLabHubLogTail{}, gitLabDependencyError("GITLAB_API_FAILED", "GitLab job trace request failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return domain.GitLabHubLogTail{}, apperr.Dependency("GITLAB_API_FAILED", fmt.Sprintf("GitLab trace returned HTTP %d", response.StatusCode), nil)
	}
	// Ring storage bounds memory even when GitLab ignores HTTP byte ranges.
	const capacity = 256 << 10
	buffer := make([]byte, capacity)
	chunk := make([]byte, 32<<10)
	position, total := 0, int64(0)
	for {
		n, readErr := response.Body.Read(chunk)
		if n > 0 {
			first := min(n, capacity-position)
			copy(buffer[position:], chunk[:first])
			copy(buffer, chunk[first:n])
			position = (position + n) % capacity
			total += int64(n)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return domain.GitLabHubLogTail{}, apperr.Dependency("GITLAB_API_FAILED", "GitLab job trace could not be read", readErr)
		}
	}
	var raw string
	truncated := total > capacity
	if truncated {
		raw = string(buffer[position:]) + string(buffer[:position])
		if index := strings.IndexByte(raw, '\n'); index >= 0 {
			raw = raw[index+1:]
		}
	} else {
		raw = string(buffer[:int(total)])
	}
	trimmed := strings.TrimSuffix(raw, "\n")
	start := len(trimmed)
	for count := 0; start > 0; count++ {
		index := strings.LastIndexByte(trimmed[:start], '\n')
		if count == lines-1 {
			if index >= 0 {
				raw = raw[index+1:]
				truncated = true
			}
			break
		}
		if index < 0 {
			break
		}
		start = index
	}
	return domain.GitLabHubLogTail{JobID: jobID, PipelineID: job.Pipeline.ID, Lines: lines, Tail: raw, Truncated: truncated}, nil
}

func (m *Manager) currentStoreSnapshot() *Store {
	m.mu.RLock()
	current := m.current
	m.mu.RUnlock()
	return current
}

func (m *Manager) ListGitLabHubRefs(provider, project string) (domain.GitLabHubRefs, error) {
	return m.currentStoreSnapshot().ListGitLabHubRefs(provider, project)
}

func (m *Manager) GetGitLabHubPipeline(provider, project string, pipelineID int64) (domain.GitLabPipeline, error) {
	return m.currentStoreSnapshot().GetGitLabHubPipeline(provider, project, pipelineID)
}

func (m *Manager) ListGitLabHubJobs(provider, project string, pipelineID int64) ([]domain.GitLabJob, error) {
	return m.currentStoreSnapshot().ListGitLabHubJobs(provider, project, pipelineID)
}

func (m *Manager) MutateGitLabHubPipeline(provider, project string, pipelineID int64, action string) (domain.GitLabPipeline, error) {
	return m.currentStoreSnapshot().MutateGitLabHubPipeline(provider, project, pipelineID, action)
}

func (m *Manager) GetGitLabHubJobLogTail(provider, project string, jobID int64, lines int) (domain.GitLabHubLogTail, error) {
	return m.currentStoreSnapshot().GetGitLabHubJobLogTail(provider, project, jobID, lines)
}
