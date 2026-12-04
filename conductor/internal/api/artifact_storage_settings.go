package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/domain"
)

type artifactStorageManager interface {
	StorageSettings() domain.ArtifactStorageSettings
	TestStorageSettings(domain.ArtifactStorageSettings) error
	ApplyStorageSettings(domain.ArtifactStorageSettings) error
}

func (s Server) getArtifactStorageSettings(w http.ResponseWriter, _ *http.Request) {
	manager, ok := s.artifacts.(artifactStorageManager)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "ARTIFACT_STORAGE_SETTINGS_UNAVAILABLE", "Artifact storage settings are unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, manager.StorageSettings())
}

func (s Server) testArtifactStorageSettings(w http.ResponseWriter, r *http.Request) {
	settings, ok := s.decodeArtifactStorageSettings(w, r)
	if !ok {
		return
	}
	manager, ok := s.artifacts.(artifactStorageManager)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "ARTIFACT_STORAGE_SETTINGS_UNAVAILABLE", "Artifact storage settings are unavailable", nil)
		return
	}
	if err := manager.TestStorageSettings(settings); err != nil {
		if settings.Backend == "s3" && settings.AutoCreateBucket && errors.Is(err, artifact.ErrS3BucketMissing) {
			writeJSON(w, http.StatusOK, map[string]any{"status": "bucket_missing", "bucketExists": false, "canCreateOnApply": true, "checkedAt": time.Now().UTC()})
			return
		}
		writeAPIErrorWithCause(w, http.StatusBadGateway, "ARTIFACT_STORAGE_TEST_FAILED", "Artifact storage connection test failed", nil, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "checkedAt": time.Now().UTC()})
}

func (s Server) updateArtifactStorageSettings(w http.ResponseWriter, r *http.Request) {
	settings, ok := s.decodeArtifactStorageSettings(w, r)
	if !ok {
		return
	}
	manager, ok := s.artifacts.(artifactStorageManager)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "ARTIFACT_STORAGE_SETTINGS_UNAVAILABLE", "Artifact storage settings are unavailable", nil)
		return
	}
	if committer, ok := manager.(interface {
		CommitStorageSettings(domain.ArtifactStorageSettings, func([]domain.StorageProviderSnapshot, domain.ArtifactStorageSettings) error) error
	}); ok {
		settings.Origin = "managed"
		settings.UpdatedAt = time.Now().UTC()
		persistenceFailed := false
		err := committer.CommitStorageSettings(settings, func(providers []domain.StorageProviderSnapshot, next domain.ArtifactStorageSettings) error {
			if err := s.store.WriteStorageProviders(providers); err != nil {
				persistenceFailed = true
				return err
			}
			if err := s.store.WriteArtifactStorageSettings(next); err != nil {
				persistenceFailed = true
				return err
			}
			return nil
		})
		if err != nil {
			if persistenceFailed {
				writeError(w, http.StatusInternalServerError, err)
			} else {
				writeAPIErrorWithCause(w, http.StatusBadGateway, "ARTIFACT_STORAGE_APPLY_FAILED", "Artifact storage configuration could not be applied", nil, err)
			}
			return
		}
		s.recordAudit(r, domain.AuditEvent{Action: "settings.artifact_storage.update", ResourceType: "system_setting", ResourceID: "artifact-storage", Status: "success", Summary: "artifact storage settings updated", Metadata: map[string]string{"backend": settings.Backend, "credentialMode": settings.CredentialMode}})
		writeJSON(w, http.StatusOK, manager.StorageSettings())
		return
	}
	previous := manager.StorageSettings()
	if registry, ok := manager.(interface {
		StorageProviders() []domain.StorageProviderSnapshot
	}); ok {
		// Save the old/bootstrap location before switching so a crash cannot
		// discard the only configuration for already-pinned attempts.
		if err := s.store.WriteStorageProviders(registry.StorageProviders()); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	if err := manager.TestStorageSettings(settings); err != nil {
		if !(settings.Backend == "s3" && settings.AutoCreateBucket && errors.Is(err, artifact.ErrS3BucketMissing)) {
			writeAPIErrorWithCause(w, http.StatusBadGateway, "ARTIFACT_STORAGE_TEST_FAILED", "Artifact storage connection test failed", nil, err)
			return
		}
	}
	settings.Origin = "managed"
	settings.UpdatedAt = time.Now().UTC()
	if err := manager.ApplyStorageSettings(settings); err != nil {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "ARTIFACT_STORAGE_APPLY_FAILED", "Artifact storage configuration could not be applied", nil, err)
		return
	}
	if registry, ok := manager.(interface {
		StorageProviders() []domain.StorageProviderSnapshot
	}); ok {
		if err := s.store.WriteStorageProviders(registry.StorageProviders()); err != nil {
			_ = manager.ApplyStorageSettings(previous)
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	if err := s.store.WriteArtifactStorageSettings(settings); err != nil {
		_ = manager.ApplyStorageSettings(previous)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "settings.artifact_storage.update", ResourceType: "system_setting", ResourceID: "artifact-storage", Status: "success", Summary: "artifact storage settings updated", Metadata: map[string]string{"backend": settings.Backend, "credentialMode": settings.CredentialMode}})
	writeJSON(w, http.StatusOK, manager.StorageSettings())
}

func (s Server) decodeArtifactStorageSettings(w http.ResponseWriter, r *http.Request) (domain.ArtifactStorageSettings, bool) {
	var settings domain.ArtifactStorageSettings
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&settings); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "", nil)
		return settings, false
	}
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	settings.CredentialMode = strings.ToLower(strings.TrimSpace(settings.CredentialMode))
	refs := []string{settings.SecretRef, settings.AccessKeySecretRef, settings.SecretKeySecretRef, settings.SessionTokenSecretRef}
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" {
			continue
		}
		if err := s.enforceConfiguredSecretReferenceGovernance(ref, time.Now().UTC()); err != nil {
			writeError(w, http.StatusConflict, err)
			return settings, false
		}
	}
	return settings, true
}
