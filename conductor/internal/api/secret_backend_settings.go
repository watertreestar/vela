package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

type secretBackendManager interface {
	Settings() domain.SecretBackendSettings
	TestSettings(domain.SecretBackendSettings, string) error
	ApplySettings(domain.SecretBackendSettings) error
}

type secretBackendSettingsRequest struct {
	domain.SecretBackendSettings
	TestSecretRef string `json:"testSecretRef,omitempty"`
}

func (s Server) getSecretBackendSettings(w http.ResponseWriter, _ *http.Request) {
	if s.secretBackend == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "SECRET_BACKEND_SETTINGS_UNAVAILABLE", "Secret backend settings are unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, s.secretBackend.Settings())
}

func (s Server) testSecretBackendSettings(w http.ResponseWriter, r *http.Request) {
	input, ok := s.decodeSecretBackendSettings(w, r)
	if !ok {
		return
	}
	if err := s.secretBackend.TestSettings(input.SecretBackendSettings, input.TestSecretRef); err != nil {
		if s.writeSecretBackendValidationError(w, err) {
			return
		}
		writeAPIErrorWithCause(w, http.StatusBadGateway, "SECRET_BACKEND_TEST_FAILED", "Secret backend connection test failed", nil, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "backendVerified": true, "referenceVerified": strings.TrimSpace(input.TestSecretRef) != "", "checkedAt": time.Now().UTC()})
}

func (s Server) updateSecretBackendSettings(w http.ResponseWriter, r *http.Request) {
	input, ok := s.decodeSecretBackendSettings(w, r)
	if !ok {
		return
	}
	previous := s.secretBackend.Settings()
	if err := s.secretBackend.TestSettings(input.SecretBackendSettings, input.TestSecretRef); err != nil {
		if s.writeSecretBackendValidationError(w, err) {
			return
		}
		writeAPIErrorWithCause(w, http.StatusBadGateway, "SECRET_BACKEND_TEST_FAILED", "Secret backend connection test failed", nil, err)
		return
	}
	references, err := s.store.ListSecretReferences()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, reference := range references {
		if reference.Status != "enabled" {
			continue
		}
		if err := s.secretBackend.TestSettings(input.SecretBackendSettings, reference.SecretRef); err != nil {
			if s.writeSecretBackendValidationError(w, err) {
				return
			}
			writeAPIErrorWithCause(w, http.StatusConflict, "SECRET_BACKEND_REFERENCE_FAILED", "An enabled secret reference could not be resolved by the proposed backend", []domain.APIErrorDetail{{Field: "secretReferenceId", Message: reference.ID}}, err)
			return
		}
	}
	settings := input.SecretBackendSettings
	settings.Origin = "managed"
	settings.UpdatedAt = time.Now().UTC()
	if err := s.secretBackend.ApplySettings(settings); err != nil {
		if s.writeSecretBackendValidationError(w, err) {
			return
		}
		writeAPIErrorWithCause(w, http.StatusBadGateway, "SECRET_BACKEND_APPLY_FAILED", "Secret backend configuration could not be applied", nil, err)
		return
	}
	applied := s.secretBackend.Settings()
	if err := s.store.WriteSecretBackendSettings(applied); err != nil {
		_ = s.secretBackend.ApplySettings(previous)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "settings.secret_backend.update", ResourceType: "system_setting", ResourceID: "secret-backend", Status: "success", Summary: "secret backend settings updated", Metadata: map[string]string{"backend": applied.Backend}})
	writeJSON(w, http.StatusOK, applied)
}

func (s Server) writeSecretBackendValidationError(w http.ResponseWriter, err error) bool {
	var appErr *apperr.AppError
	if errors.As(err, &appErr) && appErr.Kind == apperr.KindValidation {
		code := firstNonEmpty(appErr.Code, "SECRET_BACKEND_POLICY_VIOLATION")
		writeAPIError(w, http.StatusBadRequest, code, appErr.Message, appErrorDetails(appErr))
		return true
	}
	return false
}

func (s Server) decodeSecretBackendSettings(w http.ResponseWriter, r *http.Request) (secretBackendSettingsRequest, bool) {
	var input secretBackendSettingsRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Invalid secret backend settings", nil)
		return input, false
	}
	if s.secretBackend == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "SECRET_BACKEND_SETTINGS_UNAVAILABLE", "Secret backend settings are unavailable", nil)
		return input, false
	}
	return input, true
}
