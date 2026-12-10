package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
	"vela/conductor/internal/store"
)

func (s Server) repackageProductRelease(w http.ResponseWriter, r *http.Request) {
	s.startReleaseRepackage(w, r, false)
}
func (s Server) repackagePublishedNotes(w http.ResponseWriter, r *http.Request) {
	s.startReleaseRepackage(w, r, true)
}
func (s Server) startReleaseRepackage(w http.ResponseWriter, r *http.Request, notes bool) {
	var input releaseActionRequest
	if !decodeReleaseRequest(w, r, &input) {
		return
	}
	var result domain.ProductRelease
	var created []domain.Build
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		release, err := t.Release(r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := t.CheckRevision(release, input.ExpectedRevision); err != nil {
			return err
		}
		if notes {
			if release.ReleaseStatus != domain.ReleaseStatusPublished && !(release.NotesRepackagePending && release.ReleaseStatus == domain.ReleaseStatusOpen) {
				return releaseState("document repackage requires a published release or its pending revision")
			}
			if !release.NotesRepackagePending {
				if len(release.NotesRevisions) == 0 {
					return releaseState("online notes must be revised before document repackage")
				}
				if err := noReleaseTasksRunning(release); err != nil {
					return err
				}
				snapshot, err := release.DocsSnapshot(time.Now().UTC())
				if err != nil {
					return releaseState(err.Error())
				}
				hash, err := snapshot.CanonicalSHA256()
				if err != nil {
					return err
				}
				changed := false
				for _, bound := range release.BoundBuilds {
					prior, err := t.Build(bound.RepackagedBuildID)
					if err != nil {
						return err
					}
					if prior.ReleaseDocsSHA256 != hash {
						changed = true
					}
				}
				if !changed {
					return releaseState("document contents have not changed since the last repackage")
				}
				for _, other := range t.Releases {
					if other.ID != release.ID && other.ProductID == release.ProductID && other.Version == release.Version && other.TargetChannel == release.TargetChannel && (other.ReleaseStatus == domain.ReleaseStatusOpen || other.ReleaseStatus == domain.ReleaseStatusPendingFinalApproval) {
						return apperr.Conflict("RELEASE_ALREADY_OPEN", "another release has this version and channel open")
					}
				}
				if err := invalidateReleasePackages(t, release); err != nil {
					return err
				}
				release.NotesRepackagePending = true
				release.ReleaseStatus = domain.ReleaseStatusOpen
			}
		} else if release.ReleaseStatus != domain.ReleaseStatusOpen {
			return releaseState("repackage requires an open release")
		}
		if !notes && release.PublishedAt != nil && !release.NotesRepackagePending {
			return releaseState("published document revisions must use repackage-notes")
		}
		release.RecomputeDerivedStates()
		if release.DocsStatus != domain.ReleaseDocsApproved || release.ArtifactsStatus != domain.ReleaseArtifactsReady {
			return releaseState("confirmed documents and all QA target bindings are required")
		}
		if release.HasUnacknowledgedDrift() {
			return apperr.Business("RELEASE_DRIFT_UNACKNOWLEDGED", "component drift must be acknowledged")
		}
		requested := map[string]bool{}
		for _, target := range input.Targets {
			if requested[target] || !containsString(release.TargetPlatforms, target) {
				return apperr.Validation("VALIDATION_INVALID_REQUEST", "retry targets must be unique release targets")
			}
			requested[target] = true
		}
		for i := range release.BoundBuilds {
			bound := &release.BoundBuilds[i]
			if len(requested) > 0 && !requested[bound.Target] {
				continue
			}
			if bound.RepackageStatus == domain.ReleaseRepackageRunning {
				return apperr.Conflict("REPACKAGE_ALREADY_RUNNING", "selected target already has a running repackage")
			}
			if bound.RepackageStatus == domain.ReleaseRepackageSucceeded {
				if len(requested) > 0 {
					return releaseState("only failed or not_started targets can be retried")
				}
				continue
			}
			if bound.RepackageStatus != domain.ReleaseRepackageFailed && bound.RepackageStatus != domain.ReleaseRepackageNotStarted {
				return releaseState("target cannot be repackaged")
			}
			source, err := t.Build(bound.SourceQABuildID)
			if err != nil {
				return err
			}
			if err := candidateQualificationGate(t, source, []string{release.TargetChannel}); err != nil {
				return err
			}
			if source.QAQualification == nil || source.QAQualification.Status != domain.QAQualificationReleaseEligible || !containsString(source.QAQualification.EligibleChannels, release.TargetChannel) {
				return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "source candidate is no longer QA eligible for this channel")
			}
			hash, err := domain.CanonicalBuildLockHash(source.BuildLock)
			if err != nil {
				return err
			}
			if hash != bound.BuildLockHash {
				return apperr.Business("REPACKAGE_INTEGRITY_MISMATCH", "QA build lock changed after binding")
			}
			signingChoice := input.WindowsSigning
			if signingChoice == nil {
				signingChoice = release.WindowsSigning
			}
			winSignReq, winSignStatus, signErr := s.resolveWindowsSigningOption(bound.Target, signingChoice)
			if signErr != nil {
				return signErr
			}
			build, err := newReleaseRepackageBuild(*source, *release, time.Now().UTC())
			if err != nil {
				return err
			}
			if bound.Target == "windows" {
				build.WindowsSigningRequested = winSignReq
				build.WindowsSigningApplied = false
				build.WindowsSigningStatus = winSignStatus
				bound.WindowsSigningRequested = winSignReq
				bound.WindowsSigningApplied = false
				bound.WindowsSigningStatus = winSignStatus
			}
			created = append(created, build)
			bound.RepackageStatus = domain.ReleaseRepackageRunning
			bound.RepackagedBuildID = build.ID
			bound.RepackageError = ""
		}
		if len(created) == 0 {
			return releaseState("no failed or not_started targets remain")
		}
		// Append only after all source pointers have been consumed; append can
		// relocate the backing array containing source records.
		t.Builds = append(t.Builds, created...)
		t.Touch(release)
		result = *release
		appendReleaseAudit(t, r, "product_release.repackage", release, "")
		return nil
	})
	if err != nil {
		releaseFailure(w, err)
		return
	}
	var dispatchErrors []error
	for _, build := range created {
		if err := s.dispatchReleaseRepackage(build.ID); err != nil {
			dispatchErrors = append(dispatchErrors, err)
		}
	}
	if len(dispatchErrors) > 0 {
		writeError(w, http.StatusBadGateway, errors.Join(dispatchErrors...))
		return
	}
	if current, err := s.store.ReadProductRelease(result.ID); err == nil {
		result = current
	} else {
		releaseFailure(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func newReleaseRepackageBuild(source domain.Build, release domain.ProductRelease, now time.Time) (domain.Build, error) {
	// JSON round-trip makes an ownership-isolated copy of the complete QA lock,
	// including future lock fields. Only BuildID is changed below.
	raw, err := json.Marshal(source)
	if err != nil {
		return domain.Build{}, err
	}
	var build domain.Build
	if err := json.Unmarshal(raw, &build); err != nil {
		return domain.Build{}, err
	}
	build.ID = "build_" + randomID()
	build.Kind = domain.BuildKindReleaseRepackage
	build.ParentBuildID = source.ID
	build.ProductReleaseID = release.ID
	build.Status = domain.BuildQueued
	build.ReleaseChannel = release.TargetChannel
	build.BuildLock.BuildID = build.ID
	build.Attempt = 0
	build.AttemptHistory = nil
	build.RunnerID = ""
	build.NomadJobID = ""
	build.ExecutionJTI = ""
	build.ExecutionExpiresAt = nil
	build.DispatchStartedAt = nil
	build.LastHeartbeatAt = nil
	build.ArtifactURI = ""
	build.DownloadURL = ""
	build.ArtifactUploadID = ""
	build.ArtifactSHA256 = ""
	build.ArtifactSize = 0
	build.ChecksumUploadID = ""
	build.ArtifactVerifiedAt = nil
	build.ArtifactVerificationStatus = ""
	build.Error = ""
	build.BuildLockHash, err = domain.CanonicalBuildLockHash(build.BuildLock)
	if err != nil {
		return domain.Build{}, err
	}
	build.SmokeVerified = false
	build.QAQualification = nil
	build.ReleaseRefs = nil
	build.ApprovedAt = nil
	build.ValidatedAt = nil
	build.PublishedAt = nil
	build.CanceledAt = nil
	build.ReleaseCheckSummary = nil
	build.CreatedAt = now
	build.UpdatedAt = now
	build.SchedulerLog = ""
	build.Logs = []domain.BuildLog{{Time: now, Source: "system", Message: "controlled repackage queued from QA build " + source.ID}}
	build.AutomationWorkflowSnapshot = nil
	build.AutomationWorkflowVersion = 0
	build.AutomationNodeRuns = nil
	snapshot, err := release.DocsSnapshot(now)
	if err != nil {
		return domain.Build{}, err
	}
	build.ReleaseDocs = &snapshot
	build.ReleaseDocsSHA256, err = snapshot.CanonicalSHA256()
	if err != nil {
		return domain.Build{}, err
	}
	build.FinalConfig = build.BuildLock.Config
	build.Components = build.BuildLock.Components
	build.Workloads = build.BuildLock.Workloads
	return build, nil
}

func (s Server) dispatchReleaseRepackage(id string) error {
	current, err := s.store.ReadBuild(id)
	if err != nil {
		return err
	}
	if current.Kind != domain.BuildKindReleaseRepackage || current.Status != domain.BuildQueued || current.NomadJobID != "" || current.Attempt != 0 {
		return nil
	}
	refs := secret.SecretRefs(current)
	if err := s.enforceSecretReferenceGovernance(refs, time.Now().UTC()); err != nil {
		return s.failQueuedReleaseRepackage(current, err)
	}
	prepared, capability, err := s.prepareDispatch(id, domain.BuildQueued)
	if err != nil {
		return s.failQueuedReleaseRepackage(current, err)
	}
	// Runner execution is entirely sourced from BuildLock and ReleaseDocs. The
	// scheduler receives only source identity metadata, never a live manifest.
	product := domain.Product{ID: current.ProductID, Name: current.ProductID}
	var jobID, schedulerLog string
	if s.scheduler == nil {
		err = fmt.Errorf("build scheduler is unavailable")
	} else {
		jobID, schedulerLog, err = s.scheduler.Submit(prepared, product, capability)
	}
	if err != nil {
		failed, persistErr := s.failDispatch(id, prepared, schedulerLog, err, "release repackage scheduling failed")
		if persistErr != nil {
			return persistErr
		}
		if completeErr := s.CompleteProductReleaseRepackage(failed); completeErr != nil {
			return completeErr
		}
		return apperr.Dependency("SCHEDULER_SUBMIT_FAILED", "release repackage could not be scheduled", err)
	}
	_, err = s.store.UpdateBuild(id, func(build *domain.Build) error {
		if build.Status != domain.BuildDispatching || build.Attempt != prepared.Attempt || build.ExecutionJTI != prepared.ExecutionJTI {
			return buildStateConflict("repackage dispatch was superseded")
		}
		build.Status = domain.BuildQueued
		build.NomadJobID = jobID
		build.SchedulerLog = schedulerLog
		build.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil && jobID != "" {
		if stopErr := s.scheduler.Stop(jobID); stopErr != nil {
			return errors.Join(err, stopErr)
		}
	}
	return err
}
func (s Server) failQueuedReleaseRepackage(current domain.Build, cause error) error {
	failed, err := s.store.UpdateBuild(current.ID, func(build *domain.Build) error {
		if build.Status != domain.BuildQueued || build.Attempt != 0 {
			return buildStateConflict("repackage dispatch was superseded")
		}
		build.Status = domain.BuildFailed
		build.Error = cause.Error()
		build.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.CompleteProductReleaseRepackage(failed); err != nil {
		return err
	}
	return cause
}

// ReconcileProductReleaseRepackages compensates a crash between transactional
// build creation and submission, and synchronizes failed/timed-out runner tasks.
// Invoke alongside the existing lifecycle reconciler, including once at startup.
func (s Server) ReconcileProductReleaseRepackages() error {
	builds, err := s.store.ListBuilds()
	if err != nil {
		return err
	}
	var failures []error
	for _, build := range builds {
		if build.Kind != domain.BuildKindReleaseRepackage {
			continue
		}
		if build.Status == domain.BuildQueued && build.Attempt == 0 && build.NomadJobID == "" {
			if err := s.dispatchReleaseRepackage(build.ID); err != nil {
				failures = append(failures, err)
			}
		}
		if build.Status == domain.BuildSucceeded || build.Status == domain.BuildFailed || build.Status == domain.BuildCanceled {
			if err := s.CompleteProductReleaseRepackage(build); err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

// CompleteProductReleaseRepackage adopts only the currently bound task and its
// server-verified, attempt-owned final/checksum pair. Late/superseded callbacks
// are harmless; a mismatched successful task becomes a visible target failure.
func (s Server) CompleteProductReleaseRepackage(build domain.Build) error {
	if build.Kind != domain.BuildKindReleaseRepackage {
		return nil
	}
	var integrityErr error
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		persisted, err := t.Build(build.ID)
		if err != nil {
			return err
		}
		build = *persisted
		release, err := t.Release(build.ProductReleaseID)
		if err != nil {
			return err
		}
		if release.ReleaseStatus == domain.ReleaseStatusCanceled {
			return nil
		}
		idx := -1
		for i, bound := range release.BoundBuilds {
			if bound.RepackagedBuildID == build.ID && bound.Target == build.Target {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil
		}
		bound := &release.BoundBuilds[idx]
		if bound.RepackageStatus != domain.ReleaseRepackageRunning {
			return nil
		}
		if build.Status != domain.BuildSucceeded && build.Status != domain.BuildFailed && build.Status != domain.BuildCanceled {
			return nil
		}
		now := time.Now().UTC()
		if build.Status == domain.BuildSucceeded {
			lockHash, err := domain.CanonicalBuildLockHash(build.BuildLock)
			if err != nil {
				return err
			}
			docsHash := ""
			if build.ReleaseDocs != nil {
				docsHash, err = build.ReleaseDocs.CanonicalSHA256()
				if err != nil {
					return err
				}
			}
			final, finalErr := t.Upload(build.ArtifactUploadID)
			checksum, checksumErr := t.Upload(build.ChecksumUploadID)
			if lockHash != bound.BuildLockHash || build.BuildLockHash != bound.BuildLockHash || docsHash == "" || docsHash != build.ReleaseDocsSHA256 || !build.SmokeVerified || build.ParentBuildID != bound.SourceQABuildID || build.ArtifactVerificationStatus != "verified" || build.ArtifactVerifiedAt == nil || finalErr != nil || checksumErr != nil || (final != nil && (final.BuildID != build.ID || final.Attempt != build.Attempt || final.Kind != "final" || final.SHA256 != build.ArtifactSHA256 || !uploadAvailable(final, now))) || (checksum != nil && (checksum.BuildID != build.ID || checksum.Attempt != build.Attempt || checksum.Kind != "checksum" || checksum.ParentUploadID != build.ArtifactUploadID || !uploadAvailable(checksum, now))) {
				integrityErr = apperr.Business("REPACKAGE_INTEGRITY_MISMATCH", "repackage lock, document, smoke or verified output evidence did not match")
				bound.RepackageStatus = domain.ReleaseRepackageFailed
				bound.RepackageError = "REPACKAGE_INTEGRITY_MISMATCH"
			} else {
				bound.RepackageStatus = domain.ReleaseRepackageSucceeded
				bound.FinalUploadID = final.ID
				bound.FinalChecksumUploadID = checksum.ID
				bound.FinalArtifactURI = final.URI
				bound.FinalSHA256 = final.SHA256
				bound.FinalSize = final.Size
				bound.DisplayFileName = final.FileName
				bound.SmokeVerifiedAt = &now
				bound.WindowsSigningRequested = build.WindowsSigningRequested
				bound.WindowsSigningApplied = build.WindowsSigningApplied
				bound.WindowsSigningStatus = build.WindowsSigningStatus
				bound.RepackageError = ""
				if err := t.Hold([]string{final.ID, checksum.ID}, release.ID, "", true); err != nil {
					return err
				}
			}
		} else {
			bound.RepackageStatus = domain.ReleaseRepackageFailed
			bound.RepackageError = firstNonEmpty(build.Error, build.Status)
		}
		release.RecomputeDerivedStates()
		if release.RepackageStatus == domain.ReleaseRepackageSucceeded {
			if release.TargetChannel == domain.ReleaseChannelStable {
				release.ReleaseStatus = domain.ReleaseStatusPendingFinalApproval
				t.Notifications = append(t.Notifications, domain.Notification{ID: "ntf_" + randomID(), CreatedAt: now, Type: "product_release.pending_final_approval", Severity: "info", Title: "发布单等待终审", Message: release.Version + " 全平台封包与冒烟已通过。", ResourceType: "product_release", ResourceID: release.ID, ProductID: release.ProductID, ActionURL: "/product-releases/" + release.ID})
			} else if release.NotesRepackagePending {
				if err := publishReleaseInTransaction(t, release, authPrincipal{ID: "system", Role: roleAdmin}, false, "document revision repackage", now); err != nil {
					return err
				}
			}
		} else if release.PublishedAt == nil {
			release.ReleaseStatus = domain.ReleaseStatusOpen
		}
		t.Touch(release)
		t.Audit = append(t.Audit, domain.AuditEvent{ID: "aud_" + randomID(), Time: now, Action: "product_release.repackage_complete", ActorID: build.RunnerID, ActorRole: roleRunner, ResourceType: "product_release", ResourceID: release.ID, ProductID: release.ProductID, BuildID: build.ID, Status: bound.RepackageStatus, Summary: firstNonEmpty(bound.RepackageError, "repackage completed")})
		return nil
	})
	if err != nil {
		return err
	}
	return integrityErr
}

func (s Server) publishProductRelease(w http.ResponseWriter, r *http.Request) {
	s.mutateReleaseAction(w, r, "product_release.publish", func(t *store.ReleaseTransaction, release *domain.ProductRelease, input releaseActionRequest) error {
		return publishReleaseInTransaction(t, release, authPrincipalFromRequest(r), s.authEnabled(), input.Comment, time.Now().UTC())
	})
}
func publishReleaseInTransaction(t *store.ReleaseTransaction, release *domain.ProductRelease, actor authPrincipal, authEnabled bool, comment string, now time.Time) error {
	release.RecomputeDerivedStates()
	stable := release.TargetChannel == domain.ReleaseChannelStable
	if stable {
		if release.ReleaseStatus != domain.ReleaseStatusPendingFinalApproval {
			return releaseState("stable requires pending final approval")
		}
		if actor.Role != roleAdmin {
			return apperr.New(apperr.KindForbidden, "AUTH_FORBIDDEN", "stable publication requires an administrator")
		}
	} else if release.ReleaseStatus != domain.ReleaseStatusOpen && !(release.ReleaseStatus == domain.ReleaseStatusPublished && release.NotesRepackagePending) {
		return releaseState("release cannot be published")
	}
	if ok, reason := release.CanEnterFinalSignoff(); !ok {
		return releaseState(reason)
	}
	if stable && authEnabled && actor.ID == release.CreatedBy {
		return apperr.New(apperr.KindForbidden, "RELEASE_APPROVAL_SOD_VIOLATION", "stable final approver must differ from release creator")
	}
	expectedDocs, err := release.DocsSnapshot(now)
	if err != nil {
		return releaseState(err.Error())
	}
	expectedDocsHash, err := expectedDocs.CanonicalSHA256()
	if err != nil {
		return err
	}
	for _, bound := range release.BoundBuilds {
		source, err := t.Build(bound.SourceQABuildID)
		if err != nil {
			return err
		}
		if err := candidateQualificationGate(t, source, []string{release.TargetChannel}); err != nil {
			return err
		}
		if source.QAQualification == nil || source.QAQualification.Status != domain.QAQualificationReleaseEligible || !containsString(source.QAQualification.EligibleChannels, release.TargetChannel) {
			return apperr.Business("BUILD_RELEASE_GATE_BLOCKED", "source candidate is no longer QA eligible")
		}
		if stable && authEnabled && source.QAQualification != nil && source.QAQualification.VerifiedBy == actor.ID {
			return apperr.New(apperr.KindForbidden, "RELEASE_APPROVAL_SOD_VIOLATION", "stable final approver must differ from QA verifier")
		}
		build, err := t.Build(bound.RepackagedBuildID)
		if err != nil {
			return err
		}
		if build.Status != domain.BuildSucceeded || !build.SmokeVerified || build.BuildLockHash != bound.BuildLockHash || bound.SmokeVerifiedAt == nil {
			return apperr.Business("REPACKAGE_INTEGRITY_MISMATCH", "every final build requires matching integrity and smoke evidence")
		}
		actualLock, err := domain.CanonicalBuildLockHash(build.BuildLock)
		if err != nil {
			return err
		}
		if actualLock != bound.BuildLockHash || build.ReleaseDocsSHA256 != expectedDocsHash || build.ParentBuildID != bound.SourceQABuildID || build.ProductReleaseID != release.ID {
			return apperr.Business("REPACKAGE_INTEGRITY_MISMATCH", "final lock and docs snapshot no longer match the release")
		}
		for _, id := range []string{bound.FinalUploadID, bound.FinalChecksumUploadID} {
			upload, err := t.Upload(id)
			if err != nil {
				return err
			}
			if !uploadAvailable(upload, now) {
				return apperr.Business("REPACKAGE_INTEGRITY_MISMATCH", "final outputs must remain downloadable")
			}
			if err := t.Hold([]string{id}, release.ID, "", true); err != nil {
				return err
			}
			if stable {
				upload.RetentionDays = 0
				upload.ExpiresAt = nil
				upload.RetentionStatus = "permanent"
			}
		}
		pointer := domain.ChannelPointer{ProductID: release.ProductID, Target: bound.Target, Channel: release.TargetChannel, CurrentProductReleaseID: release.ID, CurrentBuildID: bound.RepackagedBuildID, SourceQABuildID: bound.SourceQABuildID, CurrentVersion: release.Version, UploadID: bound.FinalUploadID, ChecksumUploadID: bound.FinalChecksumUploadID, ArtifactURI: bound.FinalArtifactURI, SHA256: bound.FinalSHA256, Size: bound.FinalSize, DisplayFileName: bound.DisplayFileName, UpdatedBy: actor.ID, UpdatedAt: now, ReleaseDocs: build.ReleaseDocs, ReleaseDocsSHA256: build.ReleaseDocsSHA256}
		if err := pointer.Validate(); err != nil {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error())
		}
		t.ActivatePointer(pointer)
	}
	if actor.ID == "system" {
		t.Audit = append(t.Audit, domain.AuditEvent{ID: "aud_" + randomID(), Time: now, Action: "product_release.publish", ActorID: actor.ID, ActorRole: actor.Role, ResourceType: "product_release", ResourceID: release.ID, ProductID: release.ProductID, Status: "success", Summary: "document revision automatically published"})
	}
	release.ReleaseStatus = domain.ReleaseStatusPublished
	release.NotesRepackagePending = false
	release.PublishedAt = &now
	release.FinalApproval = &domain.ProductReleaseApproval{DecidedBy: actor.ID, DecidedRole: actor.Role, DecidedAt: now, Decision: "approved", Comment: strings.TrimSpace(comment)}
	t.Notifications = append(t.Notifications, domain.Notification{ID: "ntf_" + randomID(), CreatedAt: now, Type: "product_release.published", Severity: "info", Title: "产品版本已发布", Message: release.Version + " " + release.TargetChannel + " 已更新全部平台通道。", ResourceType: "product_release", ResourceID: release.ID, ProductID: release.ProductID, ActionURL: "/product-releases/" + release.ID})
	return nil
}
