package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
	storepkg "vela/conductor/internal/store"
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
		writeError(w, http.StatusInternalServerError, err)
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
	now := time.Now().UTC()
	reference.CreatedAt, reference.UpdatedAt = now, now
	if err := s.store.CreateSecretReference(reference); err != nil {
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
		writeError(w, http.StatusInternalServerError, err)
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
	if secretReferenceVerificationStillApplies(existing, reference) {
		reference.LastCheckAt, reference.LastSuccessAt, reference.LastFailureAt, reference.LastError = existing.LastCheckAt, existing.LastSuccessAt, existing.LastFailureAt, existing.LastError
	}
	if err := s.store.UpdateSecretReference(reference, existing.UpdatedAt); err != nil {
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
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	usage, err := s.secretReferenceUsageCount(reference.SecretRef)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if usage > 0 {
		writeError(w, http.StatusConflict, apperr.Conflict("SECRET_REFERENCE_IN_USE", "secret reference is still in use"))
		return
	}
	if err := s.store.DeleteSecretReference(id, reference.UpdatedAt); err != nil {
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
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if reference.Status != "enabled" {
		writeError(w, http.StatusConflict, apperr.Conflict("SECRET_REFERENCE_DISABLED", "disabled secret references cannot be verified"))
		return
	}
	now := time.Now().UTC()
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
	verification := storepkg.SecretReferenceVerification{CheckedAt: now, Succeeded: err == nil}
	if err != nil {
		verification.LastError = "resolution failed"
		status, summary = "failure", "secret reference resolution failed"
	}
	reference, saveErr := s.store.UpdateSecretReferenceVerification(reference.ID, reference.UpdatedAt, verification)
	if saveErr != nil {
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
	inventory, inventoryComplete, _ := s.loadSecretReferenceInventory()
	writeJSON(w, http.StatusOK, summarizeSecretReferenceGovernance(references, inventory, s.secretResolver != nil, inventoryComplete, time.Now().UTC()))
}

func secretReferenceVerificationStillApplies(existing domain.SecretReference, updated domain.SecretReference) bool {
	if existing.SecretRef != updated.SecretRef || existing.Version != updated.Version {
		return false
	}
	if !equalOptionalTime(existing.RotatedAt, updated.RotatedAt) {
		return false
	}
	return existing.Status != "disabled" || updated.Status != "enabled"
}

func equalOptionalTime(left *time.Time, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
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

func (s Server) recordSecretReferenceAudit(r *http.Request, action string, reference domain.SecretReference, status string, summary string) {
	s.recordAudit(r, domain.AuditEvent{Action: action, ResourceType: "secret_reference", ResourceID: reference.ID, Status: status, Summary: summary, Metadata: map[string]string{"secretRef": reference.SecretRef, "owner": reference.Owner, "version": reference.Version}})
}
