package api

import (
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

func (s Server) reconcileAutomationGitLabPipeline(providerID string, envelope gitLabEventEnvelope) {
	builds, err := s.store.ListBuilds()
	if err != nil {
		return
	}
	pipelineID := strconv.FormatInt(envelope.ObjectAttributes.ID, 10)
	state := strings.ToLower(strings.TrimSpace(envelope.ObjectAttributes.Status))
	for _, build := range builds {
		matched := false
		for _, run := range build.AutomationNodeRuns {
			if run.Kind == "gitlab_pipeline_trigger" && run.Metadata["providerId"] == providerID && run.Metadata["pipelineId"] == pipelineID {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		now := time.Now().UTC()
		_, _ = s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
			for index := range current.AutomationNodeRuns {
				run := &current.AutomationNodeRuns[index]
				if run.Kind != "gitlab_pipeline_trigger" || run.Metadata["providerId"] != providerID || run.Metadata["pipelineId"] != pipelineID {
					continue
				}
				switch state {
				case "success":
					run.Status, run.CompletedAt, run.Error = "succeeded", &now, ""
				case "failed", "canceled":
					run.Status, run.CompletedAt, run.Error = "failed", &now, "GitLab pipeline "+state
				}
			}
			current.UpdatedAt = now
			return nil
		})
	}
}
