package api

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/artifact"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func (s Server) registerOCIRoutes(mux *http.ServeMux) {
	read := func(handler http.HandlerFunc) http.HandlerFunc {
		return s.withAuthExact(handler, roleAdmin, roleOperator, roleQA, roleProduct, roleViewer)
	}
	mux.HandleFunc("GET /api/oci-registries", read(s.listOCIRegistries))
	mux.HandleFunc("GET /api/oci-registries/{id}", read(s.getOCIRegistry))
	mux.HandleFunc("POST /api/oci-registries", s.withAuthExact(s.createOCIRegistry, roleAdmin))
	mux.HandleFunc("PUT /api/oci-registries/{id}", s.withAuthExact(s.updateOCIRegistry, roleAdmin))
	mux.HandleFunc("DELETE /api/oci-registries/{id}", s.withAuthExact(s.deleteOCIRegistry, roleAdmin))
	mux.HandleFunc("POST /api/oci-registries/{id}/test", s.withAuthExact(s.testOCIRegistry, roleAdmin))
	mux.HandleFunc("GET /api/oci-registries/{id}/tags", read(s.listOCITags))
}

func (s Server) ociRegistryStore() store.OCIRegistryStore {
	return s.store
}

func (s Server) ociService() *artifact.OCIService {
	return artifact.NewOCIService(s.ociRegistryStore(), func(reference string) (string, error) {
		if err := s.enforceConfiguredSecretReferenceGovernance(reference, time.Now().UTC()); err != nil {
			return "", err
		}
		if s.secretResolver == nil {
			return "", apperr.Dependency("OCI_REGISTRY_AUTH_FAILED", "OCI credential resolver is unavailable", nil)
		}
		return s.secretResolver(reference)
	}, artifact.OCIServiceOptions{})
}

func (s Server) listOCIRegistries(w http.ResponseWriter, _ *http.Request) {
	providers, err := s.ociRegistryStore().ListOCIRegistries()
	if err != nil {
		writeError(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": providers})
}

func (s Server) getOCIRegistry(w http.ResponseWriter, r *http.Request) {
	provider, err := s.ociRegistryStore().ReadOCIRegistry(r.PathValue("id"))
	if err != nil {
		writeError(w, 500, err)
		return
	}
	writeJSON(w, 200, provider)
}

func decodeOCIProvider(w http.ResponseWriter, r *http.Request) (domain.OCIRegistryProvider, bool) {
	var provider domain.OCIRegistryProvider
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&provider); err != nil {
		writeAPIError(w, 400, "OCI_REGISTRY_INVALID", "OCI provider payload is invalid; only secret references are accepted", nil)
		return provider, false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeAPIError(w, 400, "OCI_REGISTRY_INVALID", "OCI provider payload must contain one JSON object", nil)
		return provider, false
	}
	if id := r.PathValue("id"); id != "" {
		if provider.ID != "" && provider.ID != id {
			writeAPIError(w, 400, "OCI_REGISTRY_INVALID", "OCI provider id cannot change", nil)
			return provider, false
		}
		provider.ID = id
	}
	normalized, err := provider.Normalize()
	if err != nil {
		writeAPIError(w, 400, "OCI_REGISTRY_INVALID", err.Error(), nil)
		return provider, false
	}
	return normalized, true
}

func (s Server) createOCIRegistry(w http.ResponseWriter, r *http.Request) {
	provider, ok := decodeOCIProvider(w, r)
	if !ok {
		return
	}
	provider.UpdatedAt = time.Now().UTC()
	if err := s.ociRegistryStore().CreateOCIRegistry(provider); err != nil {
		writeError(w, 500, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "oci_registry.create", ResourceType: "oci_registry", ResourceID: provider.ID, Status: "success", Summary: "OCI registry provider created"})
	writeJSON(w, 201, provider)
}

func (s Server) updateOCIRegistry(w http.ResponseWriter, r *http.Request) {
	provider, ok := decodeOCIProvider(w, r)
	if !ok {
		return
	}
	previous, err := s.ociRegistryStore().ReadOCIRegistry(provider.ID)
	if err != nil {
		writeError(w, 500, err)
		return
	}
	expected := provider.UpdatedAt
	if expected.IsZero() {
		expected = previous.UpdatedAt
	}
	provider.UpdatedAt = time.Now().UTC()
	if err := s.ociRegistryStore().UpdateOCIRegistry(provider, expected); err != nil {
		writeError(w, 500, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "oci_registry.update", ResourceType: "oci_registry", ResourceID: provider.ID, Status: "success", Summary: "OCI registry provider updated"})
	writeJSON(w, 200, provider)
}

func (s Server) deleteOCIRegistry(w http.ResponseWriter, r *http.Request) {
	if err := s.ociRegistryStore().DeleteOCIRegistry(r.PathValue("id")); err != nil {
		writeError(w, 500, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "oci_registry.delete", ResourceType: "oci_registry", ResourceID: r.PathValue("id"), Status: "success", Summary: "OCI registry provider deleted"})
	writeJSON(w, 204, nil)
}

func (s Server) testOCIRegistry(w http.ResponseWriter, r *http.Request) {
	if err := s.ociService().Test(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ready", "checkedAt": time.Now().UTC()})
}

func (s Server) listOCITags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.ociService().Tags(r.Context(), r.PathValue("id"), r.URL.Query().Get("repository"), r.URL.Query().Get("last"))
	if err != nil {
		writeError(w, 500, err)
		return
	}
	writeJSON(w, 200, tags)
}
