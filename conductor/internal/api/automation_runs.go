package api

import (
	"net/http"
	"time"

	"vela/conductor/internal/domain"
)

func cloneAutomationWorkflow(workflow domain.AutomationWorkflow) domain.AutomationWorkflow {
	copy := workflow
	copy.Nodes = make([]domain.AutomationWorkflowNode, len(workflow.Nodes))
	for index, node := range workflow.Nodes {
		copy.Nodes[index] = node
		if node.Config != nil {
			copy.Nodes[index].Config = map[string]any{}
			for key, value := range node.Config {
				copy.Nodes[index].Config[key] = value
			}
		}
	}
	copy.Edges = append([]domain.AutomationWorkflowEdge(nil), workflow.Edges...)
	return copy
}

func initialAutomationNodeRuns(workflow domain.AutomationWorkflow, now time.Time) []domain.AutomationNodeRun {
	runs := make([]domain.AutomationNodeRun, 0, len(workflow.Nodes))
	for _, node := range workflow.Nodes {
		run := domain.AutomationNodeRun{NodeID: node.ID, Kind: node.Kind, Name: node.Name, Status: "pending"}
		if node.Kind == "build_trigger" {
			run.Status, run.StartedAt, run.CompletedAt = "succeeded", &now, &now
		}
		runs = append(runs, run)
	}
	return runs
}

func (s Server) getBuildAutomationRuns(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if build.AutomationNodeRuns == nil {
		build.AutomationNodeRuns = []domain.AutomationNodeRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"buildId": build.ID, "workflowVersion": build.AutomationWorkflowVersion, "workflow": build.AutomationWorkflowSnapshot, "nodes": projectAutomationNodeRuns(build)})
}

func projectAutomationNodeRuns(build domain.Build) []domain.AutomationNodeRun {
	runs := append([]domain.AutomationNodeRun(nil), build.AutomationNodeRuns...)
	for index := range runs {
		run := &runs[index]
		switch run.Kind {
		case "approval":
			if build.ApprovedAt != nil {
				run.Status, run.CompletedAt = "succeeded", build.ApprovedAt
			} else if run.Status == "pending" {
				run.Status = "running"
			}
		case "preview_validation":
			if build.QAQualification != nil && build.QAQualification.Status == domain.QAQualificationReleaseEligible {
				run.Status, run.CompletedAt = "succeeded", timeRef(build.QAQualification.VerifiedAt)
			} else if build.Status == domain.BuildSucceeded && run.Status == "pending" {
				run.Status = "running"
			}
		case "release_gate":
			if buildReleaseCheck(build).ReleaseReady {
				run.Status = "succeeded"
			} else if build.QAQualification != nil && build.QAQualification.Status == domain.QAQualificationReleaseEligible {
				run.Status = "blocked"
			}
		}
		if build.Status == domain.BuildFailed || build.Status == domain.BuildCanceled || build.Status == domain.BuildRejected {
			if run.Status == "pending" || run.Status == "running" {
				run.Status, run.Error = "skipped", build.Error
			}
		}
	}
	if build.AutomationWorkflowSnapshot != nil && build.Status != domain.BuildFailed && build.Status != domain.BuildCanceled && build.Status != domain.BuildRejected {
		for index := range runs {
			run := &runs[index]
			if run.Status != "pending" || (run.Kind != "notify" && run.Kind != "webhook" && run.Kind != "dingtalk_notify") {
				continue
			}
			if automationRunDependenciesSucceeded(*build.AutomationWorkflowSnapshot, runs, run.NodeID) {
				run.Status = "ready"
			}
		}
	}
	return runs
}

func automationRunDependenciesSucceeded(workflow domain.AutomationWorkflow, runs []domain.AutomationNodeRun, nodeID string) bool {
	predecessors := map[string]struct{}{}
	for _, edge := range workflow.Edges {
		if edge.Target == nodeID {
			predecessors[edge.Source] = struct{}{}
		}
	}
	if len(predecessors) == 0 {
		return false
	}
	for predecessor := range predecessors {
		found := false
		for _, run := range runs {
			if run.NodeID == predecessor {
				found = true
				if run.Status != "succeeded" {
					return false
				}
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
