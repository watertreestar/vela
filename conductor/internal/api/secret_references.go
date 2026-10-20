package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
)

var secretReferenceIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
var secretReferenceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,254}$`)

func (s Server) listSecretReferences(w http.ResponseWriter, r *http.Request) {
	references, err := s.store.ListSecretReferences()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, references)
}

func (s Server) getSecretReference(w http.ResponseWriter, r *http.Request) {
	reference, err := s.store.ReadSecretReference(strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, reference)
}

func (s Server) createSecretReference(w http.ResponseWriter, r *http.Request) {
	var input domain.SecretReferenceInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	reference, err := normalizeSecretReferenceInput(input, "")
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if reference.ID == "" {
		reference.ID = "sec_" + randomID()
	}
	if err := s.ensureUniqueSecretReference(reference); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	now := time.Now().UTC()
	reference.CreatedAt, reference.UpdatedAt = now, now
	if err := s.store.SaveSecretReference(reference); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordSecretReferenceAudit(r, "secret.reference.create", reference, "success", "secret reference created")
	writeJSON(w, http.StatusCreated, reference)
}

func (s Server) updateSecretReference(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	existing, err := s.store.ReadSecretReference(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	var input domain.SecretReferenceInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	reference, err := normalizeSecretReferenceInput(input, id)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	reference.CreatedAt = existing.CreatedAt
	reference.UpdatedAt = time.Now().UTC()
	if reference.SecretRef == existing.SecretRef {
		reference.LastCheckAt, reference.LastSuccessAt, reference.LastFailureAt, reference.LastError = existing.LastCheckAt, existing.LastSuccessAt, existing.LastFailureAt, existing.LastError
	}
	if err := s.ensureUniqueSecretReference(reference); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err := s.store.SaveSecretReference(reference); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordSecretReferenceAudit(r, "secret.reference.update", reference, "success", "secret reference updated")
	writeJSON(w, http.StatusOK, reference)
}

func (s Server) deleteSecretReference(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	reference, err := s.store.ReadSecretReference(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if err := s.store.DeleteSecretReference(id); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordSecretReferenceAudit(r, "secret.reference.delete", reference, "success", "secret reference metadata deleted")
	w.WriteHeader(http.StatusNoContent)
}

func (s Server) verifySecretReference(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	reference, err := s.store.ReadSecretReference(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if reference.Status != "enabled" {
		writeError(w, http.StatusConflict, apperr.Conflict("SECRET_REFERENCE_DISABLED", "disabled secret references cannot be verified"))
		return
	}
	now := time.Now().UTC()
	reference.LastCheckAt = &now
	status, summary := "success", "secret reference resolved successfully"
	if s.secretResolver == nil {
		err = fmt.Errorf("secret resolver is unavailable")
	} else {
		var value string
		value, err = s.secretResolver(reference.SecretRef)
		if err == nil && strings.TrimSpace(value) == "" {
			err = fmt.Errorf("resolved secret is empty")
		}
	}
	if err != nil {
		reference.LastFailureAt, reference.LastError = &now, "resolution failed"
		status, summary = "failure", "secret reference resolution failed"
	} else {
		reference.LastSuccessAt, reference.LastError = &now, ""
	}
	reference.UpdatedAt = now
	if saveErr := s.store.SaveSecretReference(reference); saveErr != nil {
		writeError(w, http.StatusInternalServerError, saveErr)
		return
	}
	s.recordSecretReferenceAudit(r, "secret.reference.verify", reference, status, summary)
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, "SECRET_REFERENCE_RESOLUTION_FAILED", summary, nil)
		return
	}
	writeJSON(w, http.StatusOK, reference)
}

func (s Server) secretReferenceReadiness(w http.ResponseWriter, r *http.Request) {
	references, err := s.store.ListSecretReferences()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, summarizeSecretReferenceReadiness(references, s.secretResolver != nil, time.Now().UTC()))
}

func normalizeSecretReferenceInput(input domain.SecretReferenceInput, pathID string) (domain.SecretReference, error) {
	id := strings.TrimSpace(input.ID)
	if pathID != "" {
		id = pathID
	}
	name := strings.TrimSpace(input.Name)
	ref := strings.TrimSpace(input.SecretRef)
	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status == "" {
		status = "enabled"
	}
	if id != "" && !secretReferenceIDPattern.MatchString(id) {
		return domain.SecretReference{}, apperr.Validation("SECRET_REFERENCE_INVALID", "invalid secret reference id").WithField("id")
	}
	if name == "" {
		return domain.SecretReference{}, apperr.Validation("SECRET_REFERENCE_INVALID", "name is required").WithField("name")
	}
	secretName, ok := secret.ParseRef(ref)
	if !ok || !secretReferenceNamePattern.MatchString(secretName) || strings.Contains(secretName, "..") || strings.Contains(secretName, "//") {
		return domain.SecretReference{}, apperr.Validation("SECRET_REFERENCE_INVALID", "secretRef must use secret:<name> or secret://<name>").WithField("secretRef")
	}
	if status != "enabled" && status != "disabled" {
		return domain.SecretReference{}, apperr.Validation("SECRET_REFERENCE_INVALID", "status must be enabled or disabled").WithField("status")
	}
	if input.ExpiresAt != nil && input.RotatedAt != nil && input.ExpiresAt.Before(*input.RotatedAt) {
		return domain.SecretReference{}, apperr.Validation("SECRET_REFERENCE_INVALID", "expiresAt cannot be before rotatedAt").WithField("expiresAt")
	}
	return domain.SecretReference{ID: id, Name: name, SecretRef: "secret:" + secretName, Purpose: strings.TrimSpace(input.Purpose), Owner: strings.TrimSpace(input.Owner), Status: status, Version: strings.TrimSpace(input.Version), RotatedAt: input.RotatedAt, ExpiresAt: input.ExpiresAt}, nil
}

func (s Server) ensureUniqueSecretReference(candidate domain.SecretReference) error {
	references, err := s.store.ListSecretReferences()
	if err != nil {
		return err
	}
	for _, reference := range references {
		if reference.ID != candidate.ID && reference.SecretRef == candidate.SecretRef {
			return apperr.Conflict("SECRET_REFERENCE_CONFLICT", "secret reference is already registered")
		}
		if reference.ID == candidate.ID && candidate.CreatedAt.IsZero() {
			return apperr.Conflict("SECRET_REFERENCE_CONFLICT", "secret reference id is already registered")
		}
	}
	return nil
}

func (s Server) recordSecretReferenceAudit(r *http.Request, action string, reference domain.SecretReference, status string, summary string) {
	s.recordAudit(r, domain.AuditEvent{Action: action, ResourceType: "secret_reference", ResourceID: reference.ID, Status: status, Summary: summary, Metadata: map[string]string{"secretRef": reference.SecretRef, "owner": reference.Owner, "version": reference.Version}})
}

func summarizeSecretReferenceReadiness(references []domain.SecretReference, backendEnabled bool, now time.Time) domain.SecretReferenceReadiness {
	result := domain.SecretReferenceReadiness{Status: "ready", Total: len(references), BackendEnabled: backendEnabled}
	for _, reference := range references {
		if reference.Status != "enabled" {
			continue
		}
		result.Enabled++
		if reference.ExpiresAt != nil {
			if !reference.ExpiresAt.After(now) {
				result.Expired++
			} else if reference.ExpiresAt.Before(now.Add(30 * 24 * time.Hour)) {
				result.Expiring++
			}
		}
		if reference.LastCheckAt == nil {
			result.Unchecked++
			continue
		}
		if reference.LastFailureAt != nil && (reference.LastSuccessAt == nil || reference.LastFailureAt.After(*reference.LastSuccessAt)) {
			result.Failing++
		} else {
			result.Healthy++
		}
	}
	if !backendEnabled || result.Failing > 0 || result.Expired > 0 {
		result.Status = "not_ready"
	} else if result.Unchecked > 0 || result.Expiring > 0 {
		result.Status = "degraded"
	}
	return result
}

func buildSecretReferenceMetrics(references []domain.SecretReference, now time.Time) string {
	readiness := summarizeSecretReferenceReadiness(references, true, now)
	values := map[string]int{"total": readiness.Total, "enabled": readiness.Enabled, "healthy": readiness.Healthy, "failing": readiness.Failing, "unchecked": readiness.Unchecked, "expiring": readiness.Expiring, "expired": readiness.Expired}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var result strings.Builder
	result.WriteString("# HELP vela_secret_references Secret reference governance counts by state.\n# TYPE vela_secret_references gauge\n")
	for _, key := range keys {
		fmt.Fprintf(&result, "vela_secret_references{state=%q} %d\n", key, values[key])
	}
	return result.String()
}
