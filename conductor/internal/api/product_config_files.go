package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"vela/conductor/internal/domain"
	manifestvalidator "vela/conductor/internal/manifest"
	"vela/conductor/internal/resolver"
)

type saveProductConfigFileRequest struct {
	Scope          string `json:"scope"`
	ScopeName      string `json:"scopeName,omitempty"`
	Path           string `json:"path"`
	Content        string `json:"content"`
	RenderTemplate *bool  `json:"renderTemplate,omitempty"`
}

type productConfigFilesResponse struct {
	Items    []domain.ProductConfigFile  `json:"items"`
	Resolved []domain.ResolvedConfigFile `json:"resolved,omitempty"`
}

func (s Server) listProductConfigFiles(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("id")
	product, err := s.store.ReadProduct(productID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	managed, err := s.store.ListProductConfigFiles(productID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	scopeFilter := strings.TrimSpace(r.URL.Query().Get("scope"))
	scopeNameFilter := strings.TrimSpace(r.URL.Query().Get("scopeName"))
	target := firstNonEmpty(strings.TrimSpace(r.URL.Query().Get("target")), firstString(product.Targets, "linux"))
	profile := strings.TrimSpace(r.URL.Query().Get("profile"))
	customer := strings.TrimSpace(r.URL.Query().Get("customer"))
	wantResolve := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("resolve")), "true")

	// Collect read-only disk templates as fallback metadata when viewing all or default scope.
	managedDefaults := map[string]bool{}
	items := make([]domain.ProductConfigFile, 0, len(managed))
	for _, item := range managed {
		if item.Scope == domain.ConfigFileScopeDefault {
			managedDefaults[item.Path] = true
		}
		if scopeFilter != "" && item.Scope != scopeFilter {
			continue
		}
		if scopeNameFilter != "" && item.ScopeName != scopeNameFilter {
			continue
		}
		items = append(items, item)
	}

	if scopeFilter == "" || scopeFilter == domain.ConfigFileScopeDefault {
		seenDisk := map[string]bool{}
		for _, cfg := range product.TargetConfig {
			outNames := make([]string, 0, len(cfg.Templates))
			for outName := range cfg.Templates {
				outNames = append(outNames, outName)
			}
			sort.Strings(outNames)
			for _, outName := range outNames {
				if managedDefaults[outName] || seenDisk[outName] {
					continue
				}
				tplPath := cfg.Templates[outName]
				content, readErr := s.store.ReadProductTemplate(productID, tplPath)
				if readErr != nil {
					continue
				}
				seenDisk[outName] = true
				sum := sha256.Sum256([]byte(content))
				items = append(items, domain.ProductConfigFile{
					ProductID:      productID,
					Scope:          domain.ConfigFileScopeDefault,
					Path:           outName,
					Content:        content,
					RenderTemplate: true,
					SHA256:         hex.EncodeToString(sum[:]),
					Origin:         "disk",
				})
			}
		}
	}

	resp := productConfigFilesResponse{Items: items}
	if wantResolve {
		buildReq := domain.BuildRequest{
			ProductID:      productID,
			Target:         target,
			Profile:        profile,
			Customer:       customer,
			Version:        firstString(product.Versions, "latest"),
			ReleaseChannel: "preview",
		}
		_, _, lock, resolveErr := resolver.ResolveBuild(product, buildReq, "config-preview", s.resolveDependencies())
		if resolveErr == nil {
			resp.Resolved = lock.ConfigFiles
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s Server) saveProductConfigFile(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("id")
	if _, err := s.store.ReadProduct(productID); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	var req saveProductConfigFileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "", nil)
		return
	}
	scope := strings.TrimSpace(req.Scope)
	scopeName := strings.TrimSpace(req.ScopeName)
	path := strings.TrimSpace(req.Path)
	if err := manifestvalidator.ValidateConfigFileScope(scope, scopeName); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := manifestvalidator.ValidateConfigFileContent(path, req.Content); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	renderTemplate := true
	if req.RenderTemplate != nil {
		renderTemplate = *req.RenderTemplate
	}
	actor := authActor(r)
	saved, err := s.store.SaveProductConfigFile(domain.ProductConfigFile{
		ProductID:      productID,
		Scope:          scope,
		ScopeName:      scopeName,
		Path:           path,
		Content:        req.Content,
		RenderTemplate: renderTemplate,
		UpdatedBy:      actor,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "product.config_file.save",
		ResourceType: "product_config_file",
		ResourceID:   productID + ":" + scope + ":" + scopeName + ":" + path,
		ProductID:    productID,
		Status:       "success",
		Summary:      "product config file saved",
		Metadata: map[string]string{
			"scope":     scope,
			"scopeName": scopeName,
			"path":      path,
			"sha256":    saved.SHA256,
		},
	})
	writeJSON(w, http.StatusOK, saved)
}

func (s Server) deleteProductConfigFile(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("id")
	if _, err := s.store.ReadProduct(productID); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	scopeName := strings.TrimSpace(r.URL.Query().Get("scopeName"))
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if err := manifestvalidator.ValidateConfigFileScope(scope, scopeName); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !manifestvalidator.ValidConfigFilePath(path) {
		writeAPIError(w, http.StatusBadRequest, "CONFIG_FILE_PATH_INVALID", "invalid config file path", nil)
		return
	}
	if err := s.store.DeleteProductConfigFile(productID, scope, scopeName, path); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "product.config_file.delete",
		ResourceType: "product_config_file",
		ResourceID:   productID + ":" + scope + ":" + scopeName + ":" + path,
		ProductID:    productID,
		Status:       "success",
		Summary:      "product config file deleted",
		Metadata: map[string]string{
			"scope":     scope,
			"scopeName": scopeName,
			"path":      path,
		},
	})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "path": path, "scope": scope, "scopeName": scopeName})
}
