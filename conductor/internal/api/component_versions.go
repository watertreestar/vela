package api

import (
	"net/http"
	"path"
	"reflect"
	"strconv"
	"strings"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func (s Server) registerComponentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/component-storage", s.withAuthExact(s.getComponentStorageSettings, roleViewer, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("PUT /api/settings/component-storage", s.withAuth(s.setComponentStorageSettings, roleAdmin))
	mux.HandleFunc("POST /api/settings/component-storage/test", s.withAuth(s.setComponentStorageSettings, roleAdmin))
	mux.HandleFunc("GET /api/component-build-policy", s.withAuthExact(s.getComponentBuildPolicy, roleViewer, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("PUT /api/component-build-policy", s.withAuthExact(s.setComponentBuildPolicy, roleAdmin))
	mux.HandleFunc("GET /api/component-build-requests", s.withAuthExact(s.listComponentBuildRequests, roleViewer, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/component-build-requests", s.withAuth(s.createComponentBuildRequest, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/component-build-requests/{id}", s.withAuthExact(s.getComponentBuildRequest, roleViewer, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/component-build-requests/{id}/cancel", s.withAuth(s.cancelComponentBuildRequest, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/component-build-requests/{id}/retry", s.withAuth(s.retryComponentBuildRequest, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/component-build-requests/{id}/bind-pipeline", s.withAuth(s.bindComponentBuildPipeline, roleAdmin))
	mux.HandleFunc("POST /api/component-build-requests/{id}/fail", s.withAuth(s.failComponentBuildRequest, roleAdmin))
	mux.HandleFunc("GET /api/component-versions", s.withAuthExact(s.listComponentVersions, roleViewer, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/component-versions/{id}/download", s.withAuthExact(s.downloadComponentVersion, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/component-storage/objects", s.withAuthExact(s.listComponentStorageObjects, roleViewer, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/component-storage/download", s.withAuthExact(s.downloadComponentStorageObject, roleQA, roleOperator, roleAdmin))
}

func (s Server) listComponentVersions(w http.ResponseWriter, r *http.Request) {
	limit, offset := 50, 0
	var err error
	if value := r.URL.Query().Get("limit"); value != "" {
		limit, err = strconv.Atoi(value)
	}
	if err != nil || limit < 1 || limit > 200 {
		writeAPIError(w, 400, "VALIDATION_INVALID_REQUEST", "limit must be between 1 and 200", nil)
		return
	}
	if value := r.URL.Query().Get("offset"); value != "" {
		offset, err = strconv.Atoi(value)
	}
	if err != nil || offset < 0 {
		writeAPIError(w, 400, "VALIDATION_INVALID_REQUEST", "offset must be nonnegative", nil)
		return
	}
	rows, err := s.store.ListComponentVersions()
	if err != nil {
		writeError(w, 500, err)
		return
	}
	filtered := make([]domain.ComponentVersion, 0, len(rows))
	componentID, platform, search := r.URL.Query().Get("componentId"), r.URL.Query().Get("platform"), strings.ToLower(r.URL.Query().Get("search"))
	for _, row := range rows {
		if componentID != "" && row.Output.ComponentID != componentID {
			continue
		}
		if platform != "" && row.Output.Platform != platform {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(row.Output.ComponentID+" "+row.Output.Version+" "+row.Output.ObjectKey), search) {
			continue
		}
		filtered = append(filtered, row)
	}
	total := len(filtered)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	writeJSON(w, 200, struct {
		Items []domain.ComponentVersion `json:"items"`
		Total int                       `json:"total"`
	}{filtered[offset:end], total})
}

func (s Server) componentVersion(id string) (domain.ComponentVersion, error) {
	rows, err := s.store.ListComponentVersions()
	if err != nil {
		return domain.ComponentVersion{}, err
	}
	for _, row := range rows {
		if row.ID == id && id != "" {
			return row, nil
		}
	}
	return domain.ComponentVersion{}, apperr.NotFound("component version", id)
}

func verifiedComponent(row domain.ComponentVersion) bool {
	return row.ID != "" && row.Location != nil && row.Verification != nil && row.Verification.Status == "verified" && row.GitLab != nil
}

func (s Server) downloadComponentVersion(w http.ResponseWriter, r *http.Request) {
	row, err := s.componentVersion(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err)
		return
	}
	if !verifiedComponent(row) {
		writeAPIError(w, 409, "COMPONENT_VERSION_NOT_VERIFIED", "legacy declarations are not verified deliverables", nil)
		return
	}
	if err = s.componentProviderGovernance(row.ProviderID); err != nil {
		writeError(w, 409, err)
		return
	}
	manager, ok := s.artifacts.(componentStorageManager)
	if !ok {
		writeAPIError(w, 503, "COMPONENT_STORAGE_UNAVAILABLE", "component storage is unavailable", nil)
		return
	}
	if err = manager.ServeComponentVersion(w, r, row); err != nil {
		writeError(w, 502, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "component_version.download", ResourceType: "component_version", ResourceID: row.ID, Status: "success", Summary: "verified component downloaded", Metadata: map[string]string{"sha256": row.Output.SHA256, "providerId": row.ProviderID}})
}

func (s Server) listComponentStorageObjects(w http.ResponseWriter, r *http.Request) {
	manager, ok := s.artifacts.(componentStorageManager)
	if !ok {
		writeAPIError(w, 503, "COMPONENT_STORAGE_UNAVAILABLE", "component storage is unavailable", nil)
		return
	}
	id, err := manager.InputProviderID()
	if err == nil {
		err = s.componentProviderGovernance(id)
	}
	if err != nil {
		writeError(w, 400, err)
		return
	}
	objects, err := manager.ListComponentStorageObjects(r.Context(), r.URL.Query().Get("prefix"))
	if err != nil {
		writeError(w, 502, err)
		return
	}
	if objects == nil {
		objects = []domain.ComponentStorageObject{}
	}
	writeJSON(w, 200, objects)
}

func (s Server) downloadComponentStorageObject(w http.ResponseWriter, r *http.Request) {
	manager, ok := s.artifacts.(componentStorageManager)
	if !ok {
		writeAPIError(w, 503, "COMPONENT_STORAGE_UNAVAILABLE", "component storage is unavailable", nil)
		return
	}
	id, err := manager.InputProviderID()
	if err == nil {
		err = s.componentProviderGovernance(id)
	}
	if err != nil {
		writeError(w, 400, err)
		return
	}
	if err = manager.ServeComponentStorageObject(w, r, r.URL.Query().Get("key")); err != nil {
		writeError(w, 502, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "component_storage.download", ResourceType: "component_object", ResourceID: r.URL.Query().Get("key"), Status: "success", Summary: "unverified component storage object downloaded; not catalog-ready"})
}

type componentCatalogReader interface {
	ListComponentVersions() ([]domain.ComponentVersion, error)
}

func resolveCatalogComponent(store componentCatalogReader, source domain.ComponentSource, version string) (domain.ArtifactResolution, bool, error) {
	if source.URI != "" || source.URL != "" || source.SourceRef == "" {
		return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", "component-version requires an immutable sourceRef and no direct URI")
	}
	rows, err := store.ListComponentVersions()
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	for _, row := range rows {
		if row.ID != source.SourceRef {
			continue
		}
		if !verifiedComponent(row) {
			return domain.ArtifactResolution{}, true, apperr.Business("COMPONENT_VERSION_NOT_VERIFIED", "component declaration is not verified")
		}
		if version != "" && version != row.Output.Version {
			return domain.ArtifactResolution{}, true, apperr.Business("COMPONENT_SOURCE_MISMATCH", "requested component version differs from catalog identity")
		}
		if source.Platform != "" && source.Platform != row.Output.Platform {
			return domain.ArtifactResolution{}, true, apperr.Business("COMPONENT_SOURCE_MISMATCH", "requested platform differs from catalog identity")
		}
		identity := &domain.ComponentSourceIdentity{ProviderID: row.ProviderID, ComponentVersionID: row.ID, ComponentID: row.Output.ComponentID, ComponentSize: row.Output.Size, StorageLocation: row.Location, ProjectID: strconv.FormatInt(row.GitLab.ProjectID, 10), CommitSHA: row.GitLab.Commit, PipelineID: row.GitLab.PipelineID, JobID: row.GitLab.JobID, Platform: row.Output.Platform, ResolvedAt: row.Verification.VerifiedAt}
		// No credential-bearing URL is stored or sent to Runner. Existing Runner
		// providerId routing already downloads this through its scoped proxy.
		return domain.ArtifactResolution{URI: "component-version://" + row.ID + "/" + path.Base(row.Output.ObjectKey), SHA256: row.Output.SHA256, Source: &source, SourceIdentity: identity}, true, nil
	}
	return domain.ArtifactResolution{}, true, apperr.NotFound("component version", source.SourceRef)
}

func (s Server) serveLockedCatalogComponent(w http.ResponseWriter, r *http.Request, locked domain.ResolvedComponent) {
	identity := locked.SourceIdentity
	if identity == nil {
		writeAPIError(w, 409, "COMPONENT_VERSION_NOT_VERIFIED", "component lock has no catalog identity", nil)
		return
	}
	row, err := s.componentVersion(identity.ComponentVersionID)
	if err != nil {
		writeError(w, 404, err)
		return
	}
	if !verifiedComponent(row) || row.Output.ComponentID != locked.ID || row.Output.Version != locked.Version || row.Output.SHA256 != locked.SHA256 || row.Output.Size != identity.ComponentSize || !reflect.DeepEqual(row.Location, identity.StorageLocation) {
		writeAPIError(w, 409, "COMPONENT_SOURCE_MISMATCH", "locked catalog source no longer matches", nil)
		return
	}
	if err = s.componentProviderGovernance(row.ProviderID); err != nil {
		writeError(w, 409, err)
		return
	}
	manager, ok := s.artifacts.(componentStorageManager)
	if !ok {
		writeAPIError(w, 503, "COMPONENT_STORAGE_UNAVAILABLE", "component storage is unavailable", nil)
		return
	}
	if err = manager.ServeComponentVersion(w, r, row); err != nil {
		writeError(w, 502, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "runner.component.download", ResourceType: "component_version", ResourceID: row.ID, BuildID: r.PathValue("id"), Status: "success", Summary: "runner downloaded its fixed verified component", Metadata: map[string]string{"sha256": row.Output.SHA256, "providerId": row.ProviderID}})
}

func containsString(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}
