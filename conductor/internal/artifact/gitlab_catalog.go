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

func (s *Store) SourceProviders() []domain.SourceProvider {
	return []domain.SourceProvider{{
		ID:              s.gitlabProviderID,
		Name:            s.gitlabProviderID,
		Kind:            "gitlab",
		BaseURL:         s.gitlabPackageBaseURL,
		Enabled:         s.gitlabPackageBaseURL != "",
		AuthConfigured:  strings.TrimSpace(s.gitlabPackageToken) != "",
		AllowedProjects: append([]string(nil), s.gitlabAllowedProjects...),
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

func (s *Store) allowedGitLabProjectID(providerID string, project string) (int64, error) {
	if err := s.validateGitLabProvider(providerID); err != nil {
		return 0, err
	}
	project = strings.TrimSpace(project)
	if project == "" {
		return 0, apperr.Validation("VALIDATION_INVALID_REQUEST", "project is required").WithField("project")
	}
	var payload gitLabProjectPayload
	_, err := s.gitLabCatalogJSON("/api/v4/projects/"+gitlabProjectPath(project), nil, &payload)
	if err != nil {
		return 0, err
	}
	if payload.ID <= 0 || !s.gitLabProjectPayloadAllowed(payload) {
		return 0, apperr.Business("GITLAB_PROJECT_FORBIDDEN", "GitLab project is outside the provider allowlist")
	}
	return payload.ID, nil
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
	request, err := s.newGitLabRequest(requestURL)
	if err != nil {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab provider request failed", err)
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return nil, apperr.Dependency("GITLAB_API_FAILED", "GitLab provider request failed", err)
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
	return response.Header.Clone(), nil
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
