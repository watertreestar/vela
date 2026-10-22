package artifact

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"sort"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

const gitLabCatalogResponseMaxBytes int64 = 4 << 20

type gitLabProjectPayload struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	Path              string `json:"path"`
	PathWithNamespace string `json:"path_with_namespace"`
	WebURL            string `json:"web_url"`
	Archived          bool   `json:"archived"`
}

type gitLabPackagePayload struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	PackageType string `json:"package_type"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
}

type gitLabPackageFilePayload struct {
	ID         int64  `json:"id"`
	PackageID  int64  `json:"package_id"`
	FileName   string `json:"file_name"`
	Size       int64  `json:"size"`
	FileSHA256 string `json:"file_sha256"`
	CreatedAt  string `json:"created_at"`
}

type gitLabPipelinePayload struct {
	ID        int64  `json:"id"`
	IID       int64  `json:"iid"`
	ProjectID int64  `json:"project_id"`
	SHA       string `json:"sha"`
	Ref       string `json:"ref"`
	Status    string `json:"status"`
	Source    string `json:"source"`
	WebURL    string `json:"web_url"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type gitLabJobPayload struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Stage    string `json:"stage"`
	Status   string `json:"status"`
	Ref      string `json:"ref"`
	WebURL   string `json:"web_url"`
	ErasedAt string `json:"erased_at"`
	Finished string `json:"finished_at"`
	Expires  string `json:"artifacts_expire_at"`
	Pipeline struct {
		ID int64 `json:"id"`
	} `json:"pipeline"`
	Commit struct {
		ID string `json:"id"`
	} `json:"commit"`
	ArtifactsFile struct {
		Filename string `json:"filename"`
		Size     int64  `json:"size"`
	} `json:"artifacts_file"`
}

func (s *Store) SourceProviders() []domain.SourceProvider {
	return []domain.SourceProvider{{
		ID:               s.gitlabProviderID,
		Name:             s.gitlabProviderName,
		Kind:             "gitlab",
		BaseURL:          s.gitlabPackageBaseURL,
		Enabled:          s.gitlabPackageBaseURL != "",
		AuthConfigured:   s.gitlabAuthConfigured,
		AuthMode:         s.gitlabAuthMode,
		LegacyCredential: s.gitlabLegacyTokenConfigured,
		AllowedProjects:  append([]string(nil), s.gitlabAllowedProjects...),
	}}
}

func (s *Store) ListGitLabProjects(providerID string, search string, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabProject], error) {
	page, perPage = normalizeCatalogPagination(page, perPage)
	if err := s.validateGitLabProvider(providerID); err != nil {
		return domain.SourceCatalogPage[domain.GitLabProject]{}, err
	}
	query := url.Values{
		"membership": {"true"},
		"simple":     {"true"},
		"page":       {strconv.Itoa(page)},
		"per_page":   {strconv.Itoa(perPage)},
	}
	if search = strings.TrimSpace(search); search != "" {
		query.Set("search", search)
	}
	var payload []gitLabProjectPayload
	header, err := s.gitLabCatalogJSON("/api/v4/projects", query, &payload)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabProject]{}, err
	}
	items := make([]domain.GitLabProject, 0, len(payload))
	for _, project := range payload {
		if !s.gitLabProjectPayloadAllowed(project) {
			continue
		}
		items = append(items, domain.GitLabProject{
			ID:                project.ID,
			Name:              project.Name,
			Path:              project.Path,
			PathWithNamespace: project.PathWithNamespace,
			WebURL:            project.WebURL,
			Archived:          project.Archived,
		})
	}
	return domain.SourceCatalogPage[domain.GitLabProject]{
		Items:    items,
		Page:     page,
		PerPage:  perPage,
		NextPage: headerPage(header, "X-Next-Page"),
	}, nil
}

func (s *Store) ListGitLabPackages(providerID string, project string, search string, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabPackage], error) {
	page, perPage = normalizeCatalogPagination(page, perPage)
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabPackage]{}, err
	}
	query := url.Values{
		"package_type": {"generic"},
		"status":       {"default"},
		"order_by":     {"created_at"},
		"sort":         {"desc"},
		"page":         {strconv.Itoa(page)},
		"per_page":     {strconv.Itoa(perPage)},
	}
	if search = strings.TrimSpace(search); search != "" {
		query.Set("package_name", search)
	}
	var payload []gitLabPackagePayload
	header, err := s.gitLabCatalogJSON("/api/v4/projects/"+strconv.FormatInt(projectID, 10)+"/packages", query, &payload)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabPackage]{}, err
	}
	items := make([]domain.GitLabPackage, 0, len(payload))
	for _, pkg := range payload {
		if pkg.PackageType != "" && pkg.PackageType != "generic" {
			continue
		}
		items = append(items, domain.GitLabPackage{
			ID: pkg.ID, Name: pkg.Name, Version: pkg.Version, PackageType: pkg.PackageType,
			Status: pkg.Status, CreatedAt: pkg.CreatedAt,
		})
	}
	return domain.SourceCatalogPage[domain.GitLabPackage]{
		Items: items, Page: page, PerPage: perPage, NextPage: headerPage(header, "X-Next-Page"),
	}, nil
}

func (s *Store) ListGitLabPackageFiles(providerID string, project string, packageID int64, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabPackageFile], error) {
	page, perPage = normalizeCatalogPagination(page, perPage)
	if packageID <= 0 {
		return domain.SourceCatalogPage[domain.GitLabPackageFile]{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "packageId must be a positive integer").WithField("packageId")
	}
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabPackageFile]{}, err
	}
	query := url.Values{
		"order_by": {"created_at"},
		"sort":     {"desc"},
		"page":     {strconv.Itoa(page)},
		"per_page": {strconv.Itoa(perPage)},
	}
	var payload []gitLabPackageFilePayload
	endpoint := "/api/v4/projects/" + strconv.FormatInt(projectID, 10) + "/packages/" + strconv.FormatInt(packageID, 10) + "/package_files"
	header, err := s.gitLabCatalogJSON(endpoint, query, &payload)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabPackageFile]{}, err
	}
	items := make([]domain.GitLabPackageFile, 0, len(payload))
	for _, file := range payload {
		items = append(items, domain.GitLabPackageFile{
			ID: file.ID, PackageID: file.PackageID, FileName: file.FileName, Size: file.Size,
			FileSHA256: file.FileSHA256, CreatedAt: file.CreatedAt,
		})
	}
	return domain.SourceCatalogPage[domain.GitLabPackageFile]{
		Items: items, Page: page, PerPage: perPage, NextPage: headerPage(header, "X-Next-Page"),
	}, nil
}

func (s *Store) ListGitLabPipelines(providerID string, project string, ref string, sha string, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabPipeline], error) {
	page, perPage = normalizeCatalogPagination(page, perPage)
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabPipeline]{}, err
	}
	query := url.Values{
		"status":   {"success"},
		"order_by": {"updated_at"},
		"sort":     {"desc"},
		"page":     {strconv.Itoa(page)},
		"per_page": {strconv.Itoa(perPage)},
	}
	if ref = strings.TrimSpace(ref); ref != "" {
		query.Set("ref", ref)
	}
	if sha = strings.TrimSpace(sha); sha != "" {
		query.Set("sha", sha)
	}
	var payload []gitLabPipelinePayload
	header, err := s.gitLabCatalogJSON("/api/v4/projects/"+strconv.FormatInt(projectID, 10)+"/pipelines", query, &payload)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabPipeline]{}, err
	}
	items := make([]domain.GitLabPipeline, 0, len(payload))
	for _, pipeline := range payload {
		if pipeline.Status != "success" {
			continue
		}
		items = append(items, domain.GitLabPipeline{
			ID: pipeline.ID, IID: pipeline.IID, ProjectID: pipeline.ProjectID, SHA: pipeline.SHA,
			Ref: pipeline.Ref, Status: pipeline.Status, Source: pipeline.Source, WebURL: pipeline.WebURL,
			CreatedAt: pipeline.CreatedAt, UpdatedAt: pipeline.UpdatedAt,
		})
	}
	return domain.SourceCatalogPage[domain.GitLabPipeline]{
		Items: items, Page: page, PerPage: perPage, NextPage: headerPage(header, "X-Next-Page"),
	}, nil
}

func (s *Store) ListGitLabPipelineJobs(providerID string, project string, pipelineID int64, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabJob], error) {
	page, perPage = normalizeCatalogPagination(page, perPage)
	if pipelineID <= 0 {
		return domain.SourceCatalogPage[domain.GitLabJob]{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "pipelineId must be a positive integer").WithField("pipelineId")
	}
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabJob]{}, err
	}
	pipeline, err := s.gitLabPipeline(projectID, pipelineID)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabJob]{}, err
	}
	if pipeline.Status != "success" {
		return domain.SourceCatalogPage[domain.GitLabJob]{}, apperr.Business("GITLAB_PIPELINE_NOT_SUCCESSFUL", "GitLab pipeline must be successful before its jobs can be selected")
	}
	query := url.Values{
		"scope[]":  {"success"},
		"page":     {strconv.Itoa(page)},
		"per_page": {strconv.Itoa(perPage)},
	}
	var payload []gitLabJobPayload
	endpoint := "/api/v4/projects/" + strconv.FormatInt(projectID, 10) + "/pipelines/" + strconv.FormatInt(pipelineID, 10) + "/jobs"
	header, err := s.gitLabCatalogJSON(endpoint, query, &payload)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabJob]{}, err
	}
	items := make([]domain.GitLabJob, 0, len(payload))
	for _, job := range payload {
		if job.Status != "success" || job.ArtifactsFile.Filename == "" || gitLabJobArtifactsUnavailable(job, time.Now().UTC()) {
			continue
		}
		if job.Pipeline.ID != 0 && job.Pipeline.ID != pipelineID {
			continue
		}
		if strings.TrimSpace(pipeline.SHA) != "" && !strings.EqualFold(job.Commit.ID, pipeline.SHA) {
			continue
		}
		items = append(items, gitLabJobFromPayload(job, pipelineID))
	}
	return domain.SourceCatalogPage[domain.GitLabJob]{
		Items: items, Page: page, PerPage: perPage, NextPage: headerPage(header, "X-Next-Page"),
	}, nil
}

func (s *Store) ListGitLabJobArtifactFiles(providerID string, project string, jobID int64, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabJobArtifactFile], error) {
	page, perPage = normalizeCatalogPagination(page, perPage)
	if jobID <= 0 {
		return domain.SourceCatalogPage[domain.GitLabJobArtifactFile]{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "jobId must be a positive integer").WithField("jobId")
	}
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabJobArtifactFile]{}, err
	}
	job, err := s.gitLabJob(projectID, jobID)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabJobArtifactFile]{}, err
	}
	if err := validateGitLabJobArtifact(job, 0, "", time.Now().UTC()); err != nil {
		return domain.SourceCatalogPage[domain.GitLabJobArtifactFile]{}, err
	}
	archivePath, err := s.downloadGitLabJobArtifactArchive(projectID, jobID)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabJobArtifactFile]{}, err
	}
	defer os.Remove(archivePath)
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabJobArtifactFile]{}, apperr.Dependency("GITLAB_JOB_ARTIFACT_INVALID", "GitLab job artifact is not a readable ZIP archive", err)
	}
	defer archive.Close()
	all := make([]domain.GitLabJobArtifactFile, 0, len(archive.File))
	for _, file := range archive.File {
		if file.FileInfo().IsDir() {
			continue
		}
		clean, err := cleanArtifactPath(file.Name)
		if err != nil || clean != pathpkg.Clean(strings.ReplaceAll(file.Name, "\\", "/")) {
			continue
		}
		all = append(all, domain.GitLabJobArtifactFile{Path: clean, Size: int64(file.UncompressedSize64)})
	}
	sort.Slice(all, func(i int, j int) bool { return all[i].Path < all[j].Path })
	start := (page - 1) * perPage
	if start > len(all) {
		start = len(all)
	}
	end := start + perPage
	if end > len(all) {
		end = len(all)
	}
	nextPage := 0
	if end < len(all) {
		nextPage = page + 1
	}
	return domain.SourceCatalogPage[domain.GitLabJobArtifactFile]{
		Items: all[start:end], Page: page, PerPage: perPage, NextPage: nextPage,
	}, nil
}

func (s *Store) gitLabJob(projectID int64, jobID int64) (gitLabJobPayload, error) {
	var job gitLabJobPayload
	endpoint := "/api/v4/projects/" + strconv.FormatInt(projectID, 10) + "/jobs/" + strconv.FormatInt(jobID, 10)
	_, err := s.gitLabCatalogJSON(endpoint, nil, &job)
	return job, err
}

func (s *Store) gitLabPipeline(projectID int64, pipelineID int64) (gitLabPipelinePayload, error) {
	var pipeline gitLabPipelinePayload
	endpoint := "/api/v4/projects/" + strconv.FormatInt(projectID, 10) + "/pipelines/" + strconv.FormatInt(pipelineID, 10)
	_, err := s.gitLabCatalogJSON(endpoint, nil, &pipeline)
	return pipeline, err
}

func gitLabJobFromPayload(job gitLabJobPayload, pipelineID int64) domain.GitLabJob {
	if job.Pipeline.ID > 0 {
		pipelineID = job.Pipeline.ID
	}
	return domain.GitLabJob{
		ID: job.ID, PipelineID: pipelineID, Name: job.Name, Stage: job.Stage, Status: job.Status,
		Ref: job.Ref, CommitSHA: job.Commit.ID, ArtifactFileName: job.ArtifactsFile.Filename,
		ArtifactSize: job.ArtifactsFile.Size, ArtifactsExpireAt: job.Expires, FinishedAt: job.Finished, WebURL: job.WebURL,
	}
}

func gitLabJobArtifactsUnavailable(job gitLabJobPayload, now time.Time) bool {
	if strings.TrimSpace(job.ErasedAt) != "" {
		return true
	}
	expiresAt, err := parseGitLabTime(job.Expires)
	return err != nil || (expiresAt != nil && !expiresAt.After(now))
}

func validateGitLabJobArtifact(job gitLabJobPayload, pipelineID int64, commitSHA string, now time.Time) error {
	if job.Status != "success" {
		return apperr.Business("GITLAB_JOB_NOT_SUCCESSFUL", "GitLab job must be successful before its artifact can be used")
	}
	if job.ArtifactsFile.Filename == "" {
		return apperr.NotFound("GitLab job artifact", strconv.FormatInt(job.ID, 10))
	}
	if strings.TrimSpace(job.ErasedAt) != "" {
		return apperr.Business("GITLAB_JOB_ARTIFACT_EXPIRED", "GitLab job artifact has expired or was erased")
	}
	expiresAt, err := parseGitLabTime(job.Expires)
	if err != nil {
		return apperr.Dependency("GITLAB_API_FAILED", "GitLab job returned an invalid artifact expiry time", err)
	}
	if expiresAt != nil && !expiresAt.After(now) {
		return apperr.Business("GITLAB_JOB_ARTIFACT_EXPIRED", "GitLab job artifact has expired or was erased")
	}
	if pipelineID > 0 && job.Pipeline.ID != pipelineID {
		return apperr.Business("GITLAB_JOB_PIPELINE_MISMATCH", "GitLab job does not belong to the selected pipeline")
	}
	if commitSHA = strings.TrimSpace(commitSHA); commitSHA != "" && !strings.EqualFold(job.Commit.ID, commitSHA) {
		return apperr.Business("GITLAB_JOB_COMMIT_MISMATCH", "GitLab job commit does not match the selected commit")
	}
	return nil
}

func parseGitLabTime(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil, err
	}
	parsed = parsed.UTC()
	return &parsed, nil
}

func (s *Store) downloadGitLabJobArtifactArchive(projectID int64, jobID int64) (string, error) {
	endpoint := "/api/v4/projects/" + strconv.FormatInt(projectID, 10) + "/jobs/" + strconv.FormatInt(jobID, 10) + "/artifacts"
	request, err := s.newGitLabRequest(s.gitlabPackageBaseURL + endpoint)
	if err != nil {
		return "", err
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return "", gitLabDependencyError("GITLAB_API_FAILED", "GitLab job artifact download failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return "", apperr.Business("GITLAB_JOB_ARTIFACT_EXPIRED", "GitLab job artifact has expired or was erased")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", apperr.Dependency("GITLAB_API_FAILED", fmt.Sprintf("GitLab provider returned HTTP %d", response.StatusCode), nil)
	}
	if response.ContentLength > s.gitlabMaxBytes {
		return "", apperr.Business("GITLAB_JOB_ARTIFACT_TOO_LARGE", fmt.Sprintf("GitLab job artifact exceeds maximum size of %d bytes", s.gitlabMaxBytes))
	}
	temporary, err := os.CreateTemp(s.dataDir, "gitlab-job-artifact-*.zip")
	if err != nil {
		return "", err
	}
	name := temporary.Name()
	written, copyErr := io.Copy(temporary, io.LimitReader(response.Body, s.gitlabMaxBytes+1))
	closeErr := temporary.Close()
	if copyErr != nil || closeErr != nil || written > s.gitlabMaxBytes {
		_ = os.Remove(name)
		if written > s.gitlabMaxBytes {
			return "", apperr.Business("GITLAB_JOB_ARTIFACT_TOO_LARGE", fmt.Sprintf("GitLab job artifact exceeds maximum size of %d bytes", s.gitlabMaxBytes))
		}
		if copyErr != nil {
			return "", copyErr
		}
		return "", closeErr
	}
	return name, nil
}

func (s *Store) allowedGitLabProjectID(providerID string, project string) (int64, error) {
	payload, err := s.allowedGitLabProject(providerID, project)
	return payload.ID, err
}

func (s *Store) allowedGitLabProject(providerID string, project string) (gitLabProjectPayload, error) {
	if err := s.validateGitLabProvider(providerID); err != nil {
		return gitLabProjectPayload{}, err
	}
	project = strings.TrimSpace(project)
	if project == "" {
		return gitLabProjectPayload{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "project is required").WithField("project")
	}
	var payload gitLabProjectPayload
	_, err := s.gitLabCatalogJSON("/api/v4/projects/"+gitlabProjectPath(project), nil, &payload)
	if err != nil {
		return gitLabProjectPayload{}, err
	}
	if payload.ID <= 0 || !s.gitLabProjectPayloadAllowed(payload) {
		return gitLabProjectPayload{}, apperr.Business("GITLAB_PROJECT_FORBIDDEN", "GitLab project is outside the provider allowlist")
	}
	return payload, nil
}

func (s *Store) gitLabProjectPayloadAllowed(project gitLabProjectPayload) bool {
	return gitLabProjectAllowed(strconv.FormatInt(project.ID, 10), s.gitlabAllowedProjects) ||
		gitLabProjectAllowed(project.PathWithNamespace, s.gitlabAllowedProjects)
}

func (s *Store) validateGitLabProvider(providerID string) error {
	providerID = strings.TrimSpace(providerID)
	if providerID != s.gitlabProviderID {
		return apperr.NotFound("source provider", providerID)
	}
	if s.gitlabPackageBaseURL == "" {
		return apperr.Dependency("GITLAB_PROVIDER_UNAVAILABLE", "GitLab provider is not configured", nil)
	}
	return nil
}

func (s *Store) gitLabCatalogJSON(endpoint string, query url.Values, target any) (http.Header, error) {
	requestURL := s.gitlabPackageBaseURL + endpoint
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	if payload, header, ok := s.gitlabCatalogCache.get(requestURL, time.Now()); ok {
		if err := json.Unmarshal(payload, target); err == nil {
			return header, nil
		}
	}
	request, err := s.newGitLabRequest(requestURL)
	if err != nil {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab provider request failed", err)
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return nil, gitLabDependencyError("GITLAB_API_FAILED", "GitLab provider request failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, apperr.NotFound("GitLab resource", endpoint)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, apperr.Dependency("GITLAB_API_FAILED", fmt.Sprintf("GitLab provider returned HTTP %d", response.StatusCode), nil)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, gitLabCatalogResponseMaxBytes+1))
	if err != nil {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab provider response could not be read", err)
	}
	if int64(len(payload)) > gitLabCatalogResponseMaxBytes {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab provider response exceeded the size limit", nil)
	}
	if err := json.Unmarshal(payload, target); err != nil {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab provider returned invalid JSON", err)
	}
	header := response.Header.Clone()
	s.gitlabCatalogCache.set(requestURL, payload, header, time.Now())
	return header, nil
}

func normalizeCatalogPagination(page int, perPage int) (int, int) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	return page, perPage
}

func headerPage(header http.Header, name string) int {
	page, _ := strconv.Atoi(strings.TrimSpace(header.Get(name)))
	return page
}
