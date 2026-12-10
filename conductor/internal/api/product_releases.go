package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func (s Server) registerProductReleaseRoutes(mux *http.ServeMux) {
	read := []string{roleAdmin, roleOperator, roleQA, roleProduct, roleViewer}
	manage := []string{roleAdmin, roleOperator, roleQA}
	mux.HandleFunc("PUT /api/builds/{id}/qa-qualification", s.withAuth(s.qualifyCandidateBuild, roleAdmin, roleQA))
	mux.HandleFunc("GET /api/product-releases", s.withAuth(s.listProductReleases, read...))
	mux.HandleFunc("POST /api/product-releases", s.withAuth(s.createProductRelease, manage...))
	mux.HandleFunc("GET /api/product-releases/{id}", s.withAuth(s.getProductRelease, read...))
	mux.HandleFunc("PUT /api/product-releases/{id}/product-notes", s.withAuth(s.putProductReleaseProductNotes, roleAdmin, roleProduct))
	mux.HandleFunc("PUT /api/product-releases/{id}/engineering-notes", s.withAuth(s.putProductReleaseEngineeringNotes, roleAdmin, roleOperator))
	mux.HandleFunc("POST /api/product-releases/{id}/bind-build", s.withAuth(s.bindProductReleaseBuild, roleAdmin, roleQA))
	mux.HandleFunc("DELETE /api/product-releases/{id}/bind-build/{target}", s.withAuth(s.unbindProductReleaseBuild, roleAdmin, roleQA))
	mux.HandleFunc("POST /api/product-releases/{id}/acknowledge-drift", s.withAuth(s.acknowledgeProductReleaseDrift, roleAdmin, roleOperator))
	mux.HandleFunc("POST /api/product-releases/{id}/repackage", s.withAuth(s.repackageProductRelease, manage...))
	mux.HandleFunc("POST /api/product-releases/{id}/publish", s.withAuth(s.publishProductRelease, manage...))
	mux.HandleFunc("POST /api/product-releases/{id}/cancel", s.withAuth(s.cancelProductRelease, manage...))
	mux.HandleFunc("PATCH /api/product-releases/{id}/notes", s.withAuth(s.patchProductReleaseNotes, roleAdmin, roleOperator, roleProduct))
	mux.HandleFunc("POST /api/product-releases/{id}/repackage-notes", s.withAuth(s.repackagePublishedNotes, manage...))
	s.registerChannelPointerRoutes(mux)
}

func decodeReleaseRequest(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		writeError(w, http.StatusBadRequest, apperr.Validation("VALIDATION_INVALID_REQUEST", "invalid release request"))
		return false
	}
	return true
}
func releaseFailure(w http.ResponseWriter, err error) { writeError(w, http.StatusBadRequest, err) }
func releaseState(message string) error               { return apperr.Conflict("RELEASE_STATE_CONFLICT", message) }
func noReleaseTasksRunning(r *domain.ProductRelease) error {
	for _, b := range r.BoundBuilds {
		if b.RepackageStatus == domain.ReleaseRepackageRunning {
			return apperr.Conflict("REPACKAGE_ALREADY_RUNNING", "a repackage task is running")
		}
	}
	return nil
}
func releaseEditable(r *domain.ProductRelease) error {
	if r.ReleaseStatus != domain.ReleaseStatusOpen && r.ReleaseStatus != domain.ReleaseStatusPendingFinalApproval {
		return releaseState("release is not editable")
	}
	if r.PublishedAt != nil {
		return releaseState("published notes must use the online notes revision workflow")
	}
	return noReleaseTasksRunning(r)
}
func appendReleaseAudit(t *store.ReleaseTransaction, r *http.Request, action string, release *domain.ProductRelease, buildID string) {
	p := authPrincipalFromRequest(r)
	e := domain.AuditEvent{ID: "aud_" + randomID(), Time: time.Now().UTC(), Action: action, ActorID: p.ID, ActorRole: p.Role, ResourceType: "product_release", BuildID: buildID, Status: "success", Summary: action, RequestID: r.Header.Get("X-Request-Id"), CorrelationID: r.Header.Get("X-Correlation-Id")}
	if release != nil {
		e.ResourceID = release.ID
		e.ProductID = release.ProductID
	} else {
		e.ResourceType = "build"
		e.ResourceID = buildID
	}
	t.Audit = append(t.Audit, e)
}
func uploadAvailable(u *domain.UploadRecord, now time.Time) bool {
	return u.RetentionHold || u.RetentionDays == 0 || u.ExpiresAt == nil || u.ExpiresAt.After(now)
}
func candidateQualificationGate(t *store.ReleaseTransaction, b *domain.Build, channels []string) error {
	if !candidateBuild(*b) {
		return apperr.Conflict("BUILD_KIND_NOT_ELIGIBLE", "only candidate builds can be QA qualified")
	}
	if b.Error != "" || b.ReleaseChannel != "preview" {
		return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "candidate must be an error-free preview build")
	}
	if b.Status != domain.BuildSucceeded {
		return buildStateConflict("only succeeded candidates can be QA qualified")
	}
	if len(channels) == 0 {
		return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "at least one eligible channel is required")
	}
	for _, id := range []string{b.ArtifactUploadID, b.ChecksumUploadID} {
		u, err := t.Upload(id)
		if err != nil || !uploadAvailable(u, time.Now().UTC()) {
			return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "verified candidate outputs must exist and remain downloadable")
		}
	}
	if b.ArtifactVerificationStatus != "verified" || b.ArtifactVerifiedAt == nil {
		return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "candidate output verification is required")
	}
	final, err := t.Upload(b.ArtifactUploadID)
	if err != nil {
		return err
	}
	checksum, err := t.Upload(b.ChecksumUploadID)
	if err != nil {
		return err
	}
	if !buildLockMatchesBuild(*b) || !requiredComponentsLocked(b.BuildLock.Components) || final.BuildID != b.ID || final.Attempt != b.Attempt || final.Kind != "final" || final.SHA256 != b.ArtifactSHA256 || checksum.BuildID != b.ID || checksum.Attempt != b.Attempt || checksum.Kind != "checksum" || checksum.ParentUploadID != final.ID {
		return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "candidate lock and attempt-owned output evidence must match")
	}
	for _, channel := range channels {
		if err := domain.ValidateReleaseChannel(channel); err != nil {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
		if channel == domain.ReleaseChannelStable {
			components := b.BuildLock.Components
			if strings.TrimSpace(b.Version) == "" || strings.EqualFold(strings.TrimSpace(b.Version), "latest") || !componentURIsExact(components) || !componentVersionsFixed(components) || !gitLabSourceIdentitiesLocked(components) || !gitLabJobArtifactsPromoted(components) || !gitLabContainerImagesDigestLocked(components) || !gitLabContainerImagePoliciesPassed(components) || !ociSourceIdentitiesLocked(components) {
				return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "stable requires fixed sources, complete provenance and promoted GitLab artifacts")
			}
		}
	}
	return nil
}
func (s Server) qualifyCandidateBuild(w http.ResponseWriter, r *http.Request) {
	var input domain.BuildQAQualification
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	var result domain.Build
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		b, err := t.Build(r.PathValue("id"))
		if err != nil {
			return err
		}
		if !candidateBuild(*b) {
			return apperr.Conflict("BUILD_KIND_NOT_ELIGIBLE", "repackage builds cannot be QA qualified")
		}
		if b.Status != domain.BuildSucceeded {
			return buildStateConflict("only succeeded candidates can be QA qualified")
		}
		if input.Status != domain.QAQualificationReleaseEligible && input.Status != domain.QAQualificationRejected {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", "QA status must be release_eligible or rejected")
		}
		action := "build.qa_qualify"
		if input.Status == domain.QAQualificationRejected {
			if strings.TrimSpace(input.Summary) == "" {
				return apperr.Validation("VALIDATION_REQUIRED_FIELD", "rejection summary is required")
			}
			for _, release := range t.Releases {
				if release.ReleaseStatus == domain.ReleaseStatusCanceled {
					continue
				}
				for _, bound := range release.BoundBuilds {
					if bound.SourceQABuildID == b.ID {
						return apperr.Conflict("BUILD_IN_USE_BY_RELEASE", "candidate is referenced by a release")
					}
				}
			}
			action = "build.qa_reject"
			if b.QAQualification != nil && b.QAQualification.Status == domain.QAQualificationReleaseEligible {
				action = "build.qa_revoke"
			}
			if b.QAQualification != nil && b.QAQualification.Status == domain.QAQualificationReleaseEligible {
				if err := t.Hold([]string{b.ArtifactUploadID, b.ChecksumUploadID}, "", b.ID, false); err != nil {
					return err
				}
			}
			input.EligibleChannels = nil
		} else {
			if err := candidateQualificationGate(t, b, input.EligibleChannels); err != nil {
				return err
			}
			for _, release := range t.Releases {
				if release.ReleaseStatus == domain.ReleaseStatusCanceled {
					continue
				}
				for _, bound := range release.BoundBuilds {
					if bound.SourceQABuildID == b.ID && !containsString(input.EligibleChannels, release.TargetChannel) {
						return apperr.Conflict("BUILD_IN_USE_BY_RELEASE", "eligible channels cannot remove a referencing release channel")
					}
				}
			}
			if err := t.Hold([]string{b.ArtifactUploadID, b.ChecksumUploadID}, "", b.ID, true); err != nil {
				return err
			}
		}
		p := authPrincipalFromRequest(r)
		input.VerifiedBy = p.ID
		input.VerifiedRole = p.Role
		input.VerifiedAt = time.Now().UTC()
		sort.Strings(input.EligibleChannels)
		b.QAQualification = &input
		b.UpdatedAt = input.VerifiedAt
		result = *b
		appendReleaseAudit(t, r, action, nil, b.ID)
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
func (s Server) listProductReleases(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListProductReleases(domain.ProductReleaseFilter{ProductID: r.URL.Query().Get("productId"), Channel: r.URL.Query().Get("channel"), ReleaseStatus: r.URL.Query().Get("releaseStatus"), DocsStatus: r.URL.Query().Get("docsStatus"), BuildID: r.URL.Query().Get("buildId")})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}
func (s Server) getProductRelease(w http.ResponseWriter, r *http.Request) {
	item, err := s.store.ReadProductRelease(r.PathValue("id"))
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}
func (s Server) createProductRelease(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ProductID          string   `json:"productId"`
		Version            string   `json:"version"`
		TargetChannel      string   `json:"targetChannel"`
		TargetPlatforms    []string `json:"targetPlatforms"`
		WindowsSigning     *bool    `json:"windowsSigning,omitempty"`
		CloneFromReleaseID string   `json:"cloneFromReleaseId,omitempty"`
	}
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	product, err := s.store.ReadProduct(input.ProductID)
	if err != nil {
		releaseFailure(w, err)
		return
	}
	seen := map[string]bool{}
	targets := []string{}
	for _, target := range input.TargetPlatforms {
		if !containsString(product.Targets, target) {
			releaseFailure(w, apperr.Validation("VALIDATION_INVALID_REQUEST", "target is not configured for product"))
			return
		}
		if !seen[target] {
			targets = append(targets, target)
			seen[target] = true
		}
	}
	if containsString(targets, "windows") && input.WindowsSigning != nil {
		if _, _, signErr := s.resolveWindowsSigningOption("windows", input.WindowsSigning); signErr != nil {
			releaseFailure(w, signErr)
			return
		}
	}
	now := time.Now().UTC()
	actor := authPrincipalFromRequest(r)
	result := domain.ProductRelease{ID: "rel_" + randomID(), ProductID: input.ProductID, Version: strings.TrimSpace(input.Version), TargetChannel: input.TargetChannel, TargetPlatforms: targets, WindowsSigning: input.WindowsSigning, CreatedBy: actor.ID, CreatedRole: actor.Role, ReleaseStatus: domain.ReleaseStatusOpen, Revision: 1, CreatedAt: now, UpdatedAt: now}
	err = s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		if input.CloneFromReleaseID != "" {
			source, err := t.Release(input.CloneFromReleaseID)
			if err != nil {
				return err
			}
			if source.ProductID != result.ProductID || source.Version != result.Version {
				return apperr.Validation("VALIDATION_INVALID_REQUEST", "clone must use the same product and version")
			}
			if result.WindowsSigning == nil && source.WindowsSigning != nil {
				val := *source.WindowsSigning
				result.WindowsSigning = &val
			}
			if source.ProductNotes != nil {
				copy := *source.ProductNotes
				copy.Confirmed = false
				result.ProductNotes = &copy
			}
			if source.EngineeringNotes != nil {
				copy := *source.EngineeringNotes
				copy.Confirmed = false
				result.EngineeringNotes = &copy
			}
			for _, prior := range source.BoundBuilds {
				if !containsString(result.TargetPlatforms, prior.Target) {
					continue
				}
				build, err := t.Build(prior.SourceQABuildID)
				if err != nil {
					return err
				}
				if build.QAQualification == nil || build.QAQualification.Status != domain.QAQualificationReleaseEligible || !containsString(build.QAQualification.EligibleChannels, result.TargetChannel) {
					return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "cloned QA builds must be qualified for the destination channel")
				}
				if err := candidateQualificationGate(t, build, []string{result.TargetChannel}); err != nil {
					return err
				}
				hash, err := domain.CanonicalBuildLockHash(build.BuildLock)
				if err != nil {
					return err
				}
				bound := domain.ProductReleaseBoundBuild{Target: prior.Target, SourceQABuildID: build.ID, SourceQASHA256: build.ArtifactSHA256, BuildLockHash: hash, BoundBy: actor.ID, BoundAt: now, RepackageStatus: domain.ReleaseRepackageNotStarted}
				var baseline map[string]string
				if result.EngineeringNotes != nil {
					baseline = result.EngineeringNotes.BaselineComponentCommits
				}
				bound.DriftStatus, bound.DriftDiffs = domain.ComputeComponentDrift(baseline, build.BuildLock.Components)
				result.BoundBuilds = append(result.BoundBuilds, bound)
				if err := t.Hold([]string{build.ArtifactUploadID, build.ChecksumUploadID}, result.ID, "", true); err != nil {
					return err
				}
			}
		}
		result.RecomputeDerivedStates()
		if err := result.Validate(); err != nil {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
		for _, existing := range t.Releases {
			if existing.ProductID == result.ProductID && existing.Version == result.Version && existing.TargetChannel == result.TargetChannel && (existing.ReleaseStatus == domain.ReleaseStatusOpen || existing.ReleaseStatus == domain.ReleaseStatusPendingFinalApproval) {
				return apperr.Conflict("RELEASE_ALREADY_OPEN", "an open release already exists")
			}
		}
		t.Releases = append(t.Releases, result)
		appendReleaseAudit(t, r, "product_release.create", &result, "")
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
func invalidateReleasePackages(t *store.ReleaseTransaction, release *domain.ProductRelease) error {
	if err := noReleaseTasksRunning(release); err != nil {
		return err
	}
	for i := range release.BoundBuilds {
		bound := &release.BoundBuilds[i]
		if !pointerReferencesUpload(t, bound.FinalUploadID) {
			if err := t.Hold([]string{bound.FinalUploadID, bound.FinalChecksumUploadID}, release.ID, "", false); err != nil {
				return err
			}
		}
		bound.RepackageStatus = domain.ReleaseRepackageNotStarted
		bound.RepackagedBuildID = ""
		bound.FinalUploadID = ""
		bound.FinalChecksumUploadID = ""
		bound.FinalArtifactURI = ""
		bound.FinalSHA256 = ""
		bound.FinalSize = 0
		bound.DisplayFileName = ""
		bound.SmokeVerifiedAt = nil
		bound.RepackageError = ""
	}
	if release.ReleaseStatus == domain.ReleaseStatusPendingFinalApproval {
		release.ReleaseStatus = domain.ReleaseStatusOpen
	}
	release.FinalApproval = nil
	return nil
}
func pointerReferencesUpload(t *store.ReleaseTransaction, id string) bool {
	if id == "" {
		return false
	}
	for _, p := range t.Pointers {
		if p.UploadID == id || p.ChecksumUploadID == id {
			return true
		}
		for _, h := range p.History {
			if h.UploadID == id || h.ChecksumUploadID == id {
				return true
			}
		}
	}
	return false
}
func (s Server) putProductReleaseProductNotes(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Expected int `json:"expectedProductNotesRevision"`
		domain.ProductReleaseProductNotes
	}
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	var result domain.ProductRelease
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		release, err := t.Release(r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := releaseEditable(release); err != nil {
			return err
		}
		if release.ProductNotesRevision != input.Expected {
			return apperr.Conflict("RELEASE_REVISION_CONFLICT", "product notes revision changed")
		}
		input.UpdatedBy = authActor(r)
		input.UpdatedAt = time.Now().UTC()
		if err := domain.ValidateReleaseNotes(&input.ProductReleaseProductNotes, nil); err != nil {
			return apperr.Validation("VALIDATION_REQUIRED_FIELD", err.Error())
		}
		if err := invalidateReleasePackages(t, release); err != nil {
			return err
		}
		release.ProductNotes = &input.ProductReleaseProductNotes
		release.ProductNotesRevision++
		t.Touch(release)
		result = *release
		appendReleaseAudit(t, r, "product_release.product_notes", release, "")
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
func recomputeReleaseDrift(t *store.ReleaseTransaction, release *domain.ProductRelease) error {
	var baseline map[string]string
	if release.EngineeringNotes != nil {
		baseline = release.EngineeringNotes.BaselineComponentCommits
	}
	for i := range release.BoundBuilds {
		bound := &release.BoundBuilds[i]
		source, err := t.Build(bound.SourceQABuildID)
		if err != nil {
			return err
		}
		bound.DriftStatus, bound.DriftDiffs = domain.ComputeComponentDrift(baseline, source.BuildLock.Components)
		bound.DriftAcknowledgedBy = ""
		bound.DriftAcknowledgedAt = nil
		bound.DriftAcknowledgementComment = ""
	}
	return nil
}
func (s Server) putProductReleaseEngineeringNotes(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Expected int `json:"expectedEngineeringNotesRevision"`
		domain.ProductReleaseEngineeringNotes
	}
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	var result domain.ProductRelease
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		release, err := t.Release(r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := releaseEditable(release); err != nil {
			return err
		}
		if release.EngineeringNotesRevision != input.Expected {
			return apperr.Conflict("RELEASE_REVISION_CONFLICT", "engineering notes revision changed")
		}
		input.UpdatedBy = authActor(r)
		input.UpdatedAt = time.Now().UTC()
		if err := domain.ValidateReleaseNotes(nil, &input.ProductReleaseEngineeringNotes); err != nil {
			return apperr.Business("RELEASE_ENGINEERING_NOTES_INCOMPLETE", err.Error())
		}
		if err := invalidateReleasePackages(t, release); err != nil {
			return err
		}
		release.EngineeringNotes = &input.ProductReleaseEngineeringNotes
		release.EngineeringNotesRevision++
		if err := recomputeReleaseDrift(t, release); err != nil {
			return err
		}
		t.Touch(release)
		result = *release
		appendReleaseAudit(t, r, "product_release.engineering_notes", release, "")
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type releaseActionRequest struct {
	ExpectedRevision int      `json:"expectedRevision"`
	BuildID          string   `json:"buildId,omitempty"`
	Target           string   `json:"target,omitempty"`
	Targets          []string `json:"targets,omitempty"`
	WindowsSigning   *bool    `json:"windowsSigning,omitempty"`
	Comment          string   `json:"comment,omitempty"`
}

func (s Server) mutateReleaseAction(w http.ResponseWriter, r *http.Request, action string, change func(*store.ReleaseTransaction, *domain.ProductRelease, releaseActionRequest) error) {
	var input releaseActionRequest
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	var result domain.ProductRelease
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		release, err := t.Release(r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := t.CheckRevision(release, input.ExpectedRevision); err != nil {
			return err
		}
		if err := change(t, release, input); err != nil {
			return err
		}
		t.Touch(release)
		result = *release
		appendReleaseAudit(t, r, action, release, "")
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
func boundBuildUploadIDs(t *store.ReleaseTransaction, b domain.ProductReleaseBoundBuild) ([]string, error) {
	source, err := t.Build(b.SourceQABuildID)
	if err != nil {
		return nil, err
	}
	return []string{source.ArtifactUploadID, source.ChecksumUploadID, b.FinalUploadID, b.FinalChecksumUploadID}, nil
}
func (s Server) bindProductReleaseBuild(w http.ResponseWriter, r *http.Request) {
	s.mutateReleaseAction(w, r, "product_release.bind", func(t *store.ReleaseTransaction, release *domain.ProductRelease, input releaseActionRequest) error {
		if release.ReleaseStatus != domain.ReleaseStatusOpen {
			return releaseState("build binding requires an open release")
		}
		if err := noReleaseTasksRunning(release); err != nil {
			return err
		}
		if release.PublishedAt != nil {
			return releaseState("published source QA bindings are immutable")
		}
		build, err := t.Build(input.BuildID)
		if err != nil {
			return err
		}
		if !candidateBuild(*build) {
			return apperr.Conflict("BUILD_KIND_NOT_ELIGIBLE", "only QA candidate builds can be bound")
		}
		if build.Status != domain.BuildSucceeded || build.ProductID != release.ProductID || build.Version != release.Version || !containsString(release.TargetPlatforms, build.Target) || build.QAQualification == nil || build.QAQualification.Status != domain.QAQualificationReleaseEligible || !containsString(build.QAQualification.EligibleChannels, release.TargetChannel) {
			return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "candidate product, target, version and QA channel must match release")
		}
		if err := candidateQualificationGate(t, build, []string{release.TargetChannel}); err != nil {
			return err
		}
		hash, err := domain.CanonicalBuildLockHash(build.BuildLock)
		if err != nil {
			return err
		}
		release.FinalApproval = nil
		bound := domain.ProductReleaseBoundBuild{Target: build.Target, SourceQABuildID: build.ID, SourceQASHA256: build.ArtifactSHA256, BuildLockHash: hash, BoundBy: authActor(r), BoundAt: time.Now().UTC(), RepackageStatus: domain.ReleaseRepackageNotStarted}
		var baseline map[string]string
		if release.EngineeringNotes != nil {
			baseline = release.EngineeringNotes.BaselineComponentCommits
		}
		bound.DriftStatus, bound.DriftDiffs = domain.ComputeComponentDrift(baseline, build.BuildLock.Components)
		replaced := false
		for i := range release.BoundBuilds {
			if release.BoundBuilds[i].Target == build.Target {
				ids, err := boundBuildUploadIDs(t, release.BoundBuilds[i])
				if err != nil {
					return err
				}
				if err := t.Hold(ids, release.ID, "", false); err != nil {
					return err
				}
				release.BoundBuilds[i] = bound
				replaced = true
				break
			}
		}
		if !replaced {
			release.BoundBuilds = append(release.BoundBuilds, bound)
		}
		return t.Hold([]string{build.ArtifactUploadID, build.ChecksumUploadID}, release.ID, "", true)
	})
}
func (s Server) unbindProductReleaseBuild(w http.ResponseWriter, r *http.Request) {
	s.mutateReleaseAction(w, r, "product_release.unbind", func(t *store.ReleaseTransaction, release *domain.ProductRelease, input releaseActionRequest) error {
		if release.ReleaseStatus != domain.ReleaseStatusOpen {
			return releaseState("unbinding requires an open release")
		}
		if err := noReleaseTasksRunning(release); err != nil {
			return err
		}
		if release.PublishedAt != nil {
			return releaseState("published source QA bindings are immutable")
		}
		release.FinalApproval = nil
		for i, bound := range release.BoundBuilds {
			if bound.Target == r.PathValue("target") {
				ids, err := boundBuildUploadIDs(t, bound)
				if err != nil {
					return err
				}
				if err := t.Hold(ids, release.ID, "", false); err != nil {
					return err
				}
				release.BoundBuilds = append(release.BoundBuilds[:i], release.BoundBuilds[i+1:]...)
				return nil
			}
		}
		return apperr.Validation("VALIDATION_INVALID_REQUEST", "target is not bound")
	})
}
func (s Server) acknowledgeProductReleaseDrift(w http.ResponseWriter, r *http.Request) {
	s.mutateReleaseAction(w, r, "product_release.acknowledge_drift", func(t *store.ReleaseTransaction, release *domain.ProductRelease, input releaseActionRequest) error {
		if err := releaseEditable(release); err != nil {
			return err
		}
		if strings.TrimSpace(input.Comment) == "" {
			return apperr.Validation("VALIDATION_REQUIRED_FIELD", "drift acknowledgement comment is required")
		}
		changed := false
		now := time.Now().UTC()
		for i := range release.BoundBuilds {
			bound := &release.BoundBuilds[i]
			if (input.Target == "" || input.Target == bound.Target) && bound.DriftStatus == domain.ReleaseDriftDetected {
				bound.DriftStatus = domain.ReleaseDriftAcknowledged
				bound.DriftAcknowledgedBy = authActor(r)
				bound.DriftAcknowledgedAt = &now
				bound.DriftAcknowledgementComment = input.Comment
				changed = true
			}
		}
		if !changed {
			return releaseState("there is no unacknowledged drift in the selected targets")
		}
		return nil
	})
}
func (s Server) cancelProductRelease(w http.ResponseWriter, r *http.Request) {
	s.mutateReleaseAction(w, r, "product_release.cancel", func(t *store.ReleaseTransaction, release *domain.ProductRelease, input releaseActionRequest) error {
		if release.ReleaseStatus != domain.ReleaseStatusOpen && release.ReleaseStatus != domain.ReleaseStatusPendingFinalApproval {
			return releaseState("only unpublished releases can be canceled")
		}
		if release.PublishedAt != nil {
			return releaseState("a published release revision cannot be canceled")
		}
		if err := noReleaseTasksRunning(release); err != nil {
			return err
		}
		for _, bound := range release.BoundBuilds {
			ids, err := boundBuildUploadIDs(t, bound)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if !pointerReferencesUpload(t, id) {
					if err := t.Hold([]string{id}, release.ID, "", false); err != nil {
						return err
					}
				}
			}
		}
		release.ReleaseStatus = domain.ReleaseStatusCanceled
		return nil
	})
}
func (s Server) patchProductReleaseNotes(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ExpectedRevision int                                    `json:"expectedRevision"`
		Reason           string                                 `json:"reason"`
		ProductNotes     *domain.ProductReleaseProductNotes     `json:"productNotes,omitempty"`
		EngineeringNotes *domain.ProductReleaseEngineeringNotes `json:"engineeringNotes,omitempty"`
	}
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	if n := len([]rune(strings.TrimSpace(input.Reason))); n < 2 || n > 500 {
		releaseFailure(w, apperr.Validation("VALIDATION_REQUIRED_FIELD", "reason must contain 2..500 characters"))
		return
	}
	actor := authPrincipalFromRequest(r)
	if (input.ProductNotes != nil && !principalCan(actor, roleProduct)) || (input.EngineeringNotes != nil && !principalCan(actor, roleOperator)) {
		writeAPIError(w, http.StatusForbidden, "AUTH_FORBIDDEN", "", nil)
		return
	}
	var result domain.ProductRelease
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		release, err := t.Release(r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := t.CheckRevision(release, input.ExpectedRevision); err != nil {
			return err
		}
		if release.ReleaseStatus != domain.ReleaseStatusPublished || release.NotesRepackagePending {
			return releaseState("only published releases without a pending repackage can update online notes")
		}
		if input.ProductNotes == nil && input.EngineeringNotes == nil {
			return apperr.Validation("VALIDATION_REQUIRED_FIELD", "at least one notes block is required")
		}
		if input.ProductNotes != nil {
			if err := domain.ValidateReleaseNotes(input.ProductNotes, nil); err != nil {
				return apperr.Validation("VALIDATION_REQUIRED_FIELD", err.Error())
			}
		}
		if input.EngineeringNotes != nil {
			if err := domain.ValidateReleaseNotes(nil, input.EngineeringNotes); err != nil {
				return apperr.Business("RELEASE_ENGINEERING_NOTES_INCOMPLETE", err.Error())
			}
		}
		now := time.Now().UTC()
		if input.ProductNotes != nil {
			input.ProductNotes.UpdatedBy = actor.ID
			input.ProductNotes.UpdatedAt = now
			release.ProductNotes = input.ProductNotes
			release.ProductNotesRevision++
		}
		if input.EngineeringNotes != nil {
			input.EngineeringNotes.UpdatedBy = actor.ID
			input.EngineeringNotes.UpdatedAt = now
			release.EngineeringNotes = input.EngineeringNotes
			release.EngineeringNotesRevision++
		}
		release.NotesRevisions = append(release.NotesRevisions, domain.ReleaseNotesRevision{Revision: release.Revision + 1, EditedBy: actor.ID, EditedAt: now, Reason: input.Reason, ProductNotes: release.ProductNotes, EngineeringNotes: release.EngineeringNotes})
		t.Touch(release)
		result = *release
		appendReleaseAudit(t, r, "product_release.notes_revision", release, "")
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
