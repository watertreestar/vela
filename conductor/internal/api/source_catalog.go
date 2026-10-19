package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"vela/conductor/internal/domain"
)

type sourceCatalog interface {
	SourceProviders() []domain.SourceProvider
	ListGitLabProjects(providerID string, search string, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabProject], error)
	ListGitLabPackages(providerID string, project string, search string, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabPackage], error)
	ListGitLabPackageFiles(providerID string, project string, packageID int64, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabPackageFile], error)
}

func (s Server) listSourceProviders(w http.ResponseWriter, r *http.Request) {
	catalog, ok := s.artifacts.(sourceCatalog)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "SOURCE_PROVIDER_UNAVAILABLE", "Source provider catalog is unavailable", nil)
		return
	}
	providers := catalog.SourceProviders()
	s.recordSourceCatalogAudit(r, "source.providers.list", "source_provider", "all", map[string]string{
		"count": strconv.Itoa(len(providers)),
	})
	writeJSON(w, http.StatusOK, providers)
}

func (s Server) listSourceProviderProjects(w http.ResponseWriter, r *http.Request) {
	catalog, ok := s.sourceCatalog(w)
	if !ok {
		return
	}
	providerID := strings.TrimSpace(r.PathValue("id"))
	page, perPage := catalogPagination(r)
	result, err := catalog.ListGitLabProjects(providerID, r.URL.Query().Get("search"), page, perPage)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	s.recordSourceCatalogAudit(r, "source.provider.projects.list", "source_provider", providerID, map[string]string{
		"count": strconv.Itoa(len(result.Items)), "search": strings.TrimSpace(r.URL.Query().Get("search")),
	})
	writeJSON(w, http.StatusOK, result)
}

func (s Server) listSourceProviderPackages(w http.ResponseWriter, r *http.Request) {
	catalog, ok := s.sourceCatalog(w)
	if !ok {
		return
	}
	providerID := strings.TrimSpace(r.PathValue("id"))
	project := strings.TrimSpace(r.URL.Query().Get("project"))
	page, perPage := catalogPagination(r)
	result, err := catalog.ListGitLabPackages(providerID, project, r.URL.Query().Get("search"), page, perPage)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	s.recordSourceCatalogAudit(r, "source.provider.packages.list", "source_provider", providerID, map[string]string{
		"project": project, "count": strconv.Itoa(len(result.Items)),
	})
	writeJSON(w, http.StatusOK, result)
}

func (s Server) listSourceProviderPackageFiles(w http.ResponseWriter, r *http.Request) {
	catalog, ok := s.sourceCatalog(w)
	if !ok {
		return
	}
	providerID := strings.TrimSpace(r.PathValue("id"))
	project := strings.TrimSpace(r.URL.Query().Get("project"))
	packageID, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("packageId")), 10, 64)
	if err != nil || packageID <= 0 {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", "packageId must be a positive integer", []domain.APIErrorDetail{{
			Code: "VALIDATION_INVALID_REQUEST", Field: "packageId", Message: "packageId must be a positive integer",
		}})
		return
	}
	page, perPage := catalogPagination(r)
	result, err := catalog.ListGitLabPackageFiles(providerID, project, packageID, page, perPage)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	s.recordSourceCatalogAudit(r, "source.provider.package_files.list", "source_provider", providerID, map[string]string{
		"project": project, "packageId": strconv.FormatInt(packageID, 10), "count": strconv.Itoa(len(result.Items)),
	})
	writeJSON(w, http.StatusOK, result)
}

func (s Server) resolveComponentSource(w http.ResponseWriter, r *http.Request) {
	if s.artifacts == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "SOURCE_PROVIDER_UNAVAILABLE", "Component source resolver is unavailable", nil)
		return
	}
	var request domain.ComponentSourceResolveRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Request body must contain a valid component source", nil)
		return
	}
	if strings.TrimSpace(request.Source.Kind) == "" {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", "source.kind is required", []domain.APIErrorDetail{{
			Code: "VALIDATION_INVALID_REQUEST", Field: "source.kind", Message: "source.kind is required",
		}})
		return
	}
	resolution, handled, err := s.artifacts.ResolveArtifactSource(request.Source, strings.TrimSpace(request.Version))
	if err != nil {
		writeAPIErrorWithCause(w, http.StatusUnprocessableEntity, "COMPONENT_SOURCE_RESOLVE_FAILED", "Component source could not be resolved", nil, err)
		return
	}
	if !handled {
		writeAPIError(w, http.StatusUnprocessableEntity, "COMPONENT_SOURCE_UNSUPPORTED", "Component source is not supported by the configured providers", nil)
		return
	}
	providerID := ""
	if resolution.SourceIdentity != nil {
		providerID = resolution.SourceIdentity.ProviderID
	}
	s.recordSourceCatalogAudit(r, "component_source.resolve", "source_provider", providerID, map[string]string{
		"kind": request.Source.Kind, "project": request.Source.Project,
	})
	writeJSON(w, http.StatusOK, resolution)
}

func (s Server) sourceCatalog(w http.ResponseWriter) (sourceCatalog, bool) {
	catalog, ok := s.artifacts.(sourceCatalog)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "SOURCE_PROVIDER_UNAVAILABLE", "Source provider catalog is unavailable", nil)
		return nil, false
	}
	return catalog, true
}

func catalogPagination(r *http.Request) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	perPage, _ := strconv.Atoi(r.URL.Query().Get("perPage"))
	return page, perPage
}

func (s Server) recordSourceCatalogAudit(r *http.Request, action string, resourceType string, resourceID string, metadata map[string]string) {
	s.recordAudit(r, domain.AuditEvent{
		Action: action, ResourceType: resourceType, ResourceID: resourceID,
		Status: "success", Summary: "source catalog request completed", Metadata: metadata,
	})
}
