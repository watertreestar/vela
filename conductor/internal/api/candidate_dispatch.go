package api

import (
	"errors"
	"net/http"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
)

func candidateBuild(build domain.Build) bool {
	return build.Kind == "" || build.Kind == domain.BuildKindCandidate
}

func requireCandidateBuild(build domain.Build) error {
	if !candidateBuild(build) {
		return apperr.Conflict("BUILD_KIND_NOT_ELIGIBLE", "release repackage tasks must be managed through their product release")
	}
	return nil
}

func (s Server) queueCandidateBuild(r *http.Request, current domain.Build, product domain.Product, expectedState string, approved bool) (domain.Build, error) {
	if err := requireCandidateBuild(current); err != nil {
		return domain.Build{}, err
	}
	stage := "auto_queue"
	if approved {
		stage = "approve"
	}
	refs := secret.SecretRefs(current)
	if err := s.enforceSecretReferenceGovernance(refs, time.Now().UTC()); err != nil {
		s.recordBuildSecretGovernanceAudit(r, current, refs, stage, err)
		return domain.Build{}, err
	}
	s.recordBuildSecretGovernanceAudit(r, current, refs, stage, nil)
	prepared, capability, err := s.prepareDispatch(current.ID, expectedState)
	if err != nil {
		return domain.Build{}, err
	}
	jobID, schedulerLog := "", ""
	if s.scheduler == nil {
		err = errors.New("build scheduler is unavailable")
	} else {
		jobID, schedulerLog, err = s.scheduler.Submit(prepared, product, capability)
	}
	if err != nil {
		s.recordSecretResolutionAudit(r, current, refs, stage, "failed")
		failed, persistErr := s.failDispatch(current.ID, prepared, schedulerLog, err, "candidate scheduling failed")
		if persistErr != nil {
			return domain.Build{}, persistErr
		}
		s.recordBuildNotification("build.scheduler_failed", "critical", "构建调度失败", buildNotificationMessage(failed, "候选构建无法提交 Runner 调度。"), failed, nil)
		return failed, apperr.New(apperr.KindDependency, "SCHEDULER_SUBMIT_FAILED", "candidate could not be scheduled")
	}
	s.recordSecretResolutionAudit(r, current, refs, stage, "success")
	now := time.Now().UTC()
	updated, err := s.store.UpdateBuild(current.ID, func(build *domain.Build) error {
		if build.Status != domain.BuildDispatching || build.Attempt != prepared.Attempt || build.ExecutionJTI != prepared.ExecutionJTI {
			return buildStateConflict("dispatch was superseded")
		}
		build.Status = domain.BuildQueued
		build.NomadJobID = jobID
		build.SchedulerLog = schedulerLog
		if approved {
			build.ApprovedAt = &now
		}
		build.UpdatedAt = now
		build.Logs = append(build.Logs, logEntryForRequest(r, "system", "candidate queued for runner"))
		return nil
	})
	if err != nil {
		if s.scheduler != nil && jobID != "" {
			if stopErr := s.scheduler.Stop(jobID); stopErr != nil {
				return domain.Build{}, errors.Join(err, stopErr)
			}
		}
		return domain.Build{}, err
	}
	action := "build.auto_queued"
	if approved {
		action = "build.approve"
	}
	s.recordAudit(r, domain.AuditEvent{Action: action, ResourceType: "build", ResourceID: updated.ID, BuildID: updated.ID, ProductID: updated.ProductID, Status: "success", Summary: "candidate queued for runner", Metadata: map[string]string{"nomadJobId": jobID, "target": updated.Target}})
	s.writeGitLabBuildStatus(r, updated, "pending", "vela/candidate", "Vela candidate is queued")
	go s.executeAutoAutomationNodes(updated.ID)
	return updated, nil
}
