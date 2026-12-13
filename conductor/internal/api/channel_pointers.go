package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func (s Server) registerChannelPointerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/products/{id}/channels", s.withAuth(s.listProductChannels, roleAdmin, roleOperator, roleQA, roleProduct, roleViewer))
	mux.HandleFunc("PUT /api/products/{id}/channel-policies", s.withAuth(s.putProductChannelPolicies, roleAdmin))
	mux.HandleFunc("POST /api/products/{productId}/channels/{target}/{channel}/rollback", s.withAuth(s.rollbackProductChannel, roleAdmin))
	mux.HandleFunc("GET /api/releases/{productId}/{target}/{channel}/latest", s.getPublicChannelLatest)
	mux.HandleFunc("GET /api/releases/{productId}/{target}/{channel}/download", s.downloadPublicChannel)
}
func (s Server) listProductChannels(w http.ResponseWriter, r *http.Request) {
	product := r.PathValue("id")
	channel := r.URL.Query().Get("channel")
	if _, err := s.store.ReadProduct(product); err != nil {
		releaseFailure(w, err)
		return
	}
	if channel != "" {
		if err := domain.ValidateReleaseChannel(channel); err != nil {
			releaseFailure(w, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error()))
			return
		}
	}
	pointers, err := s.store.ListChannelPointers(product, channel)
	if err != nil {
		releaseFailure(w, err)
		return
	}
	allPolicies, err := s.store.ListChannelAccessPolicies()
	if err != nil {
		releaseFailure(w, err)
		return
	}
	policies := []domain.ChannelAccessPolicy{}
	for _, p := range allPolicies {
		if p.ProductID == product && (channel == "" || p.Channel == channel) {
			policies = append(policies, p)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pointers": pointers, "policies": policies})
}
func (s Server) putProductChannelPolicies(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Policies []domain.ChannelAccessPolicy `json:"policies"`
	}
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	product, err := s.store.ReadProduct(r.PathValue("id"))
	if err != nil {
		releaseFailure(w, err)
		return
	}
	seen := map[string]bool{}
	refs := []string{}
	for i := range input.Policies {
		p := &input.Policies[i]
		p.ProductID = product.ID
		p.UpdatedBy = authActor(r)
		p.UpdatedAt = time.Now().UTC()
		if err := p.Validate(); err != nil {
			releaseFailure(w, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error()))
			return
		}
		key := p.Channel + "/" + p.Target
		if seen[key] || (p.Target != "" && !containsString(product.Targets, p.Target)) {
			releaseFailure(w, apperr.Validation("VALIDATION_INVALID_REQUEST", "policies must be unique and target configured product platforms"))
			return
		}
		seen[key] = true
		if p.AccessMode == "token" {
			canonical, ok := canonicalSecretReference(p.TokenSecretRef)
			if !ok {
				releaseFailure(w, apperr.Validation("VALIDATION_INVALID_REQUEST", "tokenSecretRef must be a secret reference"))
				return
			}
			p.TokenSecretRef = canonical
			refs = append(refs, canonical)
		}
	}
	if err := s.enforceSecretReferenceGovernance(refs, time.Now().UTC()); err != nil {
		releaseFailure(w, err)
		return
	}
	err = s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		policies := make([]domain.ChannelAccessPolicy, 0, len(t.Policies)+len(input.Policies))
		for _, p := range t.Policies {
			if p.ProductID != product.ID {
				policies = append(policies, p)
			}
		}
		t.Policies = append(policies, input.Policies...)
		t.Audit = append(t.Audit, domain.AuditEvent{ID: "aud_" + randomID(), Time: time.Now().UTC(), Action: "channel.policy.update", ActorID: authActor(r), ActorRole: roleAdmin, ResourceType: "product", ResourceID: product.ID, ProductID: product.ID, Status: "success", Summary: "channel access policies updated"})
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policies": input.Policies})
}
func (s Server) rollbackProductChannel(w http.ResponseWriter, r *http.Request) {
	var input struct {
		TargetBuildID string `json:"targetBuildId"`
		Reason        string `json:"reason"`
	}
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	if n := len([]rune(strings.TrimSpace(input.Reason))); n < 2 || n > 500 || strings.TrimSpace(input.TargetBuildID) == "" {
		releaseFailure(w, apperr.Validation("VALIDATION_REQUIRED_FIELD", "rollback requires targetBuildId and a reason of 2..500 characters"))
		return
	}
	var result domain.ChannelPointer
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		pointer, err := t.Pointer(r.PathValue("productId"), r.PathValue("target"), r.PathValue("channel"))
		if err != nil {
			return err
		}
		var chosen *domain.ChannelPointerHistory
		for i := range pointer.History {
			history := &pointer.History[i]
			if history.BuildID == input.TargetBuildID && history.BuildID != pointer.CurrentBuildID {
				copy := *history
				chosen = &copy
				break
			}
		}
		if chosen == nil {
			return apperr.Business("CHANNEL_ROLLBACK_TARGET_INVALID", "target build must be an earlier channel history entry")
		}
		final, err := t.Upload(chosen.UploadID)
		if err != nil || !uploadAvailable(final, time.Now().UTC()) || final.SHA256 != chosen.SHA256 {
			return apperr.Business("CHANNEL_ROLLBACK_TARGET_INVALID", "historical final artifact is no longer downloadable")
		}
		checksum, err := t.Upload(chosen.ChecksumUploadID)
		if err != nil || !uploadAvailable(checksum, time.Now().UTC()) {
			return apperr.Business("CHANNEL_ROLLBACK_TARGET_INVALID", "historical checksum is no longer downloadable")
		}
		if err := t.Hold([]string{final.ID, checksum.ID}, chosen.ProductReleaseID, "", true); err != nil {
			return err
		}
		if pointer.Channel == domain.ReleaseChannelStable {
			for _, u := range []*domain.UploadRecord{final, checksum} {
				u.RetentionDays = 0
				u.ExpiresAt = nil
				u.RetentionStatus = "permanent"
			}
		}
		incoming := domain.ChannelPointer{ProductID: pointer.ProductID, Target: pointer.Target, Channel: pointer.Channel, CurrentProductReleaseID: chosen.ProductReleaseID, CurrentBuildID: chosen.BuildID, SourceQABuildID: chosen.SourceQABuildID, CurrentVersion: chosen.Version, UploadID: chosen.UploadID, ChecksumUploadID: chosen.ChecksumUploadID, ArtifactURI: chosen.ArtifactURI, SHA256: chosen.SHA256, Size: chosen.Size, DisplayFileName: chosen.DisplayFileName, ReleaseDocs: chosen.ReleaseDocs, ReleaseDocsSHA256: chosen.ReleaseDocsSHA256, UpdatedBy: authActor(r)}
		result = t.ActivatePointer(incoming)
		result.History[0].Action = "rollback"
		result.History[0].Reason = input.Reason
		// ActivatePointer writes a value copy, so persist the action metadata too.
		current, err := t.Pointer(result.ProductID, result.Target, result.Channel)
		if err != nil {
			return err
		}
		*current = result
		t.Audit = append(t.Audit, domain.AuditEvent{ID: "aud_" + randomID(), Time: time.Now().UTC(), Action: "channel.rollback", ActorID: authActor(r), ActorRole: roleAdmin, ResourceType: "channel_pointer", ResourceID: result.ProductID + "/" + result.Target + "/" + result.Channel, ProductID: result.ProductID, BuildID: result.CurrentBuildID, Status: "success", Summary: input.Reason})
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s Server) authorizedChannelPointer(w http.ResponseWriter, r *http.Request) (domain.ChannelPointer, bool) {
	product, target, channel := r.PathValue("productId"), r.PathValue("target"), r.PathValue("channel")
	if err := domain.ValidateReleaseChannel(channel); err != nil {
		releaseFailure(w, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error()))
		return domain.ChannelPointer{}, false
	}
	if principal, ok := s.authenticate(r); ok && principal.Role == roleRunner {
		writeAPIError(w, http.StatusForbidden, "AUTH_FORBIDDEN", "", nil)
		return domain.ChannelPointer{}, false
	}
	policies, err := s.store.ListChannelAccessPolicies()
	if err != nil {
		releaseFailure(w, err)
		return domain.ChannelPointer{}, false
	}
	policy := domain.ChannelAccessPolicy{ProductID: product, Target: target, Channel: channel, AccessMode: "platform"}
	for _, p := range policies {
		if p.ProductID == product && p.Channel == channel && p.Target == "" {
			policy = p
		}
	}
	for _, p := range policies {
		if p.ProductID == product && p.Channel == channel && p.Target == target {
			policy = p
		}
	}
	switch policy.AccessMode {
	case "public":
	case "token":
		if principal, ok := s.authenticate(r); ok && principal.Role != roleRunner {
			if principal.MustChangePassword {
				writePasswordChangeRequired(w)
				return domain.ChannelPointer{}, false
			}
			break
		}
		provided := r.Header.Get("X-Release-Token")
		if provided == "" {
			provided = bearerToken(r.Header.Get("Authorization"))
		}
		if s.secretResolver == nil {
			writeAPIError(w, http.StatusUnauthorized, "CHANNEL_TOKEN_INVALID", "", nil)
			return domain.ChannelPointer{}, false
		}
		if err := s.enforceSecretReferenceGovernance([]string{policy.TokenSecretRef}, time.Now().UTC()); err != nil {
			releaseFailure(w, err)
			return domain.ChannelPointer{}, false
		}
		expected, err := s.secretResolver(policy.TokenSecretRef)
		actualHash, wantedHash := sha256.Sum256([]byte(provided)), sha256.Sum256([]byte(expected))
		if err != nil || provided == "" || expected == "" || subtle.ConstantTimeCompare(actualHash[:], wantedHash[:]) != 1 {
			writeAPIError(w, http.StatusUnauthorized, "CHANNEL_TOKEN_INVALID", "", nil)
			return domain.ChannelPointer{}, false
		}
	default:
		if _, ok := s.requireAuth(w, r, roleAdmin, roleOperator, roleQA, roleProduct, roleViewer); !ok {
			return domain.ChannelPointer{}, false
		}
	}
	pointer, err := s.store.ReadChannelPointer(product, target, channel)
	if err != nil {
		releaseFailure(w, err)
		return domain.ChannelPointer{}, false
	}
	return pointer, true
}
func (s Server) getPublicChannelLatest(w http.ResponseWriter, r *http.Request) {
	pointer, ok := s.authorizedChannelPointer(w, r)
	if !ok {
		return
	}
	// This allowlist is deliberately independent of the management domain
	// representation: no lock, provider location, internal GitLab or SecretRef.
	payload := map[string]any{"productId": pointer.ProductID, "target": pointer.Target, "channel": pointer.Channel, "version": pointer.CurrentVersion, "fileName": pointer.DisplayFileName, "sha256": pointer.SHA256, "size": pointer.Size, "releaseDocsSha256": pointer.ReleaseDocsSHA256, "updatedAt": pointer.UpdatedAt}
	if pointer.ReleaseDocs != nil {
		docs := pointer.ReleaseDocs
		payload["releaseTitle"] = docs.ReleaseTitle
		payload["releaseNotesMarkdown"] = docs.ReleaseNotesMarkdown
		payload["migrationGuide"] = docs.MigrationGuide
		payload["noMigrationRequired"] = docs.NoMigrationRequired
		payload["breakingChanges"] = docs.BreakingChanges
		payload["noBreakingChanges"] = docs.NoBreakingChanges
		payload["rollbackGuide"] = docs.RollbackGuide
		payload["upgradeNotice"] = docs.UpgradeNotice
	}
	var online *domain.ProductRelease
	if strings.TrimSpace(pointer.CurrentProductReleaseID) != "" {
		release, err := s.store.ReadProductRelease(pointer.CurrentProductReleaseID)
		if err == nil {
			online = &release
		} else {
			var appErr *apperr.AppError
			if !errors.As(err, &appErr) || appErr.Kind != apperr.KindNotFound {
				releaseFailure(w, err)
				return
			}
		}
	}
	if online != nil && len(online.NotesRevisions) > 0 {
		if notes := online.ProductNotes; notes != nil {
			payload["releaseTitle"] = notes.ReleaseTitle
			payload["releaseNotesMarkdown"] = notes.ReleaseNotesMarkdown
			payload["upgradeNotice"] = notes.UpgradeNotice
		}
		if notes := online.EngineeringNotes; notes != nil {
			payload["migrationGuide"] = notes.MigrationGuide
			payload["noMigrationRequired"] = notes.NoMigrationRequired
			payload["breakingChanges"] = notes.BreakingChanges
			payload["noBreakingChanges"] = notes.NoBreakingChanges
			payload["rollbackGuide"] = notes.RollbackGuide
		}
		payload["productNotesRevision"] = online.ProductNotesRevision
		payload["engineeringNotesRevision"] = online.EngineeringNotesRevision
	}
	writeJSON(w, http.StatusOK, payload)
}
func (s Server) downloadPublicChannel(w http.ResponseWriter, r *http.Request) {
	pointer, ok := s.authorizedChannelPointer(w, r)
	if !ok {
		return
	}
	upload, err := s.store.ReadUpload(pointer.UploadID)
	if err != nil {
		releaseFailure(w, err)
		return
	}
	if !uploadAvailable(&upload, time.Now().UTC()) {
		writeAPIError(w, http.StatusGone, "ARTIFACT_EXPIRED", "", nil)
		return
	}
	if upload.SHA256 != pointer.SHA256 || upload.Size != pointer.Size {
		releaseFailure(w, apperr.Business("REPACKAGE_INTEGRITY_MISMATCH", "pinned channel artifact metadata no longer matches"))
		return
	}
	if s.artifacts == nil {
		releaseFailure(w, apperr.Dependency("ARTIFACT_STORAGE_UNAVAILABLE", "artifact storage is unavailable", nil))
		return
	}
	w.Header().Set("X-Artifact-Sha256", pointer.SHA256)
	if err := s.serveArtifactUpload(w, r, upload); err != nil {
		writeError(w, http.StatusBadGateway, err)
	}
}
