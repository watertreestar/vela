package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

func (s Server) executeAutomationNode(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if build.AutomationWorkflowSnapshot == nil {
		writeAPIError(w, http.StatusConflict, "AUTOMATION_WORKFLOW_UNAVAILABLE", "Build has no fixed automation workflow", nil)
		return
	}
	nodeID := r.PathValue("nodeId")
	var node *domain.AutomationWorkflowNode
	for index := range build.AutomationWorkflowSnapshot.Nodes {
		if build.AutomationWorkflowSnapshot.Nodes[index].ID == nodeID {
			node = &build.AutomationWorkflowSnapshot.Nodes[index]
			break
		}
	}
	if node == nil {
		writeAPIError(w, http.StatusNotFound, "AUTOMATION_NODE_NOT_FOUND", "Automation node was not found", nil)
		return
	}
	if node.Kind != "notify" && node.Kind != "webhook" && node.Kind != "dingtalk_notify" && node.Kind != "gitlab_pipeline_trigger" {
		writeAPIError(w, http.StatusBadRequest, "AUTOMATION_NODE_NOT_EXECUTABLE", "Only notification and GitLab trigger nodes can be manually executed", nil)
		return
	}
	if !automationNodeReady(build, nodeID) {
		writeAPIError(w, http.StatusConflict, "AUTOMATION_NODE_BLOCKED", "Automation node dependencies are not complete", nil)
		return
	}
	if node.Kind == "gitlab_pipeline_trigger" {
		s.executeAutomationGitLabNode(w, r, build, *node)
		return
	}
	settings, found, err := s.store.ReadNotificationRoutingSettings()
	if err != nil || !found || !settings.Enabled {
		writeAPIError(w, http.StatusConflict, "NOTIFICATION_ROUTING_DISABLED", "External notification routing is not enabled", nil)
		return
	}
	routeID, _ := node.Config["routeId"].(string)
	var route *domain.NotificationRoute
	for index := range settings.Routes {
		if settings.Routes[index].ID == routeID && settings.Routes[index].Enabled {
			route = &settings.Routes[index]
			break
		}
	}
	if route == nil || (node.Kind == "dingtalk_notify" && route.Kind != "dingtalk") {
		writeAPIError(w, http.StatusConflict, "AUTOMATION_ROUTE_UNAVAILABLE", "Automation node route is unavailable", nil)
		return
	}
	now := time.Now().UTC()
	_, err = s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
		for index := range current.AutomationNodeRuns {
			if current.AutomationNodeRuns[index].NodeID == nodeID {
				current.AutomationNodeRuns[index].Status = "running"
				current.AutomationNodeRuns[index].StartedAt = &now
				current.AutomationNodeRuns[index].Error = ""
			}
		}
		current.UpdatedAt = now
		return nil
	})
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	notification := domain.Notification{ID: "ntf_auto_" + randomID(), CreatedAt: now, Type: "automation.node.execute", Severity: "info", Title: node.Name, Message: "Automation notification node was manually executed.", ResourceType: "build", ResourceID: build.ID, ProductID: build.ProductID, BuildID: build.ID, ActionURL: "/builds/" + build.ID, Metadata: map[string]string{"nodeId": nodeID, "workflowVersion": fmt.Sprint(build.AutomationWorkflowVersion)}}
	if err := s.store.SaveNotification(notification); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	delivery, err := s.enqueueNotificationDelivery(*route, notification, nodeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "automation.node.execute", ResourceType: "automation_node", ResourceID: nodeID, BuildID: build.ID, ProductID: build.ProductID, Status: "accepted", Summary: "automation notification node accepted", Metadata: map[string]string{"deliveryId": delivery.ID, "routeId": route.ID}})
	writeJSON(w, http.StatusAccepted, delivery)
}

func automationNodeReady(build domain.Build, nodeID string) bool {
	predecessors := map[string]struct{}{}
	for _, edge := range build.AutomationWorkflowSnapshot.Edges {
		if edge.Target == nodeID {
			predecessors[edge.Source] = struct{}{}
		}
	}
	for predecessor := range predecessors {
		for _, run := range build.AutomationNodeRuns {
			if run.NodeID == predecessor && run.Status != "succeeded" {
				return false
			}
		}
	}
	return true
}

func (s Server) executeAutoAutomationNodes(buildID string) {
	build, err := s.store.ReadBuild(buildID)
	if err != nil || build.AutomationWorkflowSnapshot == nil {
		return
	}
	runs := projectAutomationNodeRuns(build)
	for _, node := range build.AutomationWorkflowSnapshot.Nodes {
		if node.Kind != "notify" && node.Kind != "webhook" && node.Kind != "dingtalk_notify" && node.Kind != "gitlab_pipeline_trigger" {
			continue
		}
		mode, _ := node.Config["executionMode"].(string)
		if mode != "auto" || !automationNodeReadyFromRuns(*build.AutomationWorkflowSnapshot, runs, node.ID) {
			continue
		}
		if node.Kind == "gitlab_pipeline_trigger" {
			s.queueAutoGitLabPipeline(build, node)
		} else {
			s.queueAutoAutomationNotification(build, node)
		}
	}
}

func (s Server) queueAutoAutomationNotification(build domain.Build, node domain.AutomationWorkflowNode) {
	settings, found, err := s.store.ReadNotificationRoutingSettings()
	if err != nil || !found || !settings.Enabled {
		return
	}
	routeID, _ := node.Config["routeId"].(string)
	var route *domain.NotificationRoute
	for index := range settings.Routes {
		if settings.Routes[index].ID == routeID && settings.Routes[index].Enabled {
			route = &settings.Routes[index]
			break
		}
	}
	if route == nil || (node.Kind == "dingtalk_notify" && route.Kind != "dingtalk") {
		return
	}
	now := time.Now().UTC()
	updated, err := s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
		for index := range current.AutomationNodeRuns {
			if current.AutomationNodeRuns[index].NodeID == node.ID && current.AutomationNodeRuns[index].Status == "pending" {
				current.AutomationNodeRuns[index].Status = "running"
				current.AutomationNodeRuns[index].StartedAt = &now
			}
		}
		current.UpdatedAt = now
		return nil
	})
	if err != nil {
		return
	}
	notification := domain.Notification{ID: "ntf_auto_" + randomID(), CreatedAt: now, Type: "automation.node.auto", Severity: "info", Title: node.Name, Message: "Automation notification node executed automatically after its dependencies completed.", ResourceType: "build", ResourceID: updated.ID, ProductID: updated.ProductID, BuildID: updated.ID, ActionURL: "/builds/" + updated.ID, Metadata: map[string]string{"nodeId": node.ID, "executionMode": "auto"}}
	if s.store.SaveNotification(notification) != nil {
		return
	}
	if _, err := s.enqueueNotificationDelivery(*route, notification, node.ID); err == nil {
		_ = s.store.SaveAuditEvent(domain.AuditEvent{ID: "aud_" + randomID(), Time: now, Action: "automation.node.auto_execute", ActorID: "system", ResourceType: "automation_node", ResourceID: node.ID, BuildID: updated.ID, ProductID: updated.ProductID, Status: "accepted", Summary: "automation notification node auto-executed", Metadata: map[string]string{"routeId": route.ID}})
	}
}

func automationNodeReadyFromRuns(workflow domain.AutomationWorkflow, runs []domain.AutomationNodeRun, nodeID string) bool {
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

func (s Server) executeAutomationGitLabNode(w http.ResponseWriter, r *http.Request, build domain.Build, node domain.AutomationWorkflowNode) {
	providerID, _ := node.Config["providerId"].(string)
	projectRef, _ := node.Config["project"].(string)
	ref, _ := node.Config["ref"].(string)
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	automation, ok := s.artifacts.(gitLabAutomationProvider)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_AUTOMATION_UNAVAILABLE", "GitLab automation provider is unavailable", nil)
		return
	}
	project, err := automation.ResolveGitLabProject(providerID, projectRef)
	if err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	if _, allowed := s.matchGitLabRule(providerID, project, ref, "", true); !allowed {
		writeAPIError(w, http.StatusForbidden, "GITLAB_PIPELINE_TRIGGER_FORBIDDEN", "No automation rule allows this pipeline trigger", nil)
		return
	}
	now := time.Now().UTC()
	_, err = s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
		for index := range current.AutomationNodeRuns {
			if current.AutomationNodeRuns[index].NodeID == node.ID {
				current.AutomationNodeRuns[index].Status = "running"
				current.AutomationNodeRuns[index].StartedAt = &now
				current.AutomationNodeRuns[index].Error = ""
			}
		}
		current.UpdatedAt = now
		return nil
	})
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	pipeline, err := automation.TriggerGitLabPipeline(providerID, strconv.FormatInt(project.ID, 10), ref, renderAutomationGitLabVariables(node.Config, build))
	if err != nil {
		_, _ = s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
			for index := range current.AutomationNodeRuns {
				if current.AutomationNodeRuns[index].NodeID == node.ID {
					current.AutomationNodeRuns[index].Status, current.AutomationNodeRuns[index].Error, current.AutomationNodeRuns[index].CompletedAt = "failed", err.Error(), &now
				}
			}
			return nil
		})
		writeError(w, http.StatusBadGateway, err)
		return
	}
	_, _ = s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
		for index := range current.AutomationNodeRuns {
			if current.AutomationNodeRuns[index].NodeID == node.ID {
				current.AutomationNodeRuns[index].Status = "running"
				current.AutomationNodeRuns[index].Metadata = map[string]string{"providerId": providerID, "projectId": strconv.FormatInt(project.ID, 10), "pipelineId": strconv.FormatInt(pipeline.ID, 10), "ref": ref, "pipelineStatus": pipeline.Status, "pipelineURL": pipeline.WebURL}
			}
		}
		return nil
	})
	s.recordAudit(r, domain.AuditEvent{Action: "automation.node.gitlab_trigger", ResourceType: "automation_node", ResourceID: node.ID, BuildID: build.ID, ProductID: build.ProductID, Status: "accepted", Summary: "automation GitLab pipeline trigger accepted", Metadata: map[string]string{"providerId": providerID, "projectId": strconv.FormatInt(project.ID, 10), "pipelineId": strconv.FormatInt(pipeline.ID, 10), "ref": ref}})
	writeJSON(w, http.StatusAccepted, pipeline)
}

func renderAutomationGitLabVariables(config map[string]any, build domain.Build) map[string]string {
	raw, _ := config["variables"].(map[string]any)
	if len(raw) == 0 {
		return nil
	}
	replacer := strings.NewReplacer("{{build.id}}", build.ID, "{{product.id}}", build.ProductID, "{{version}}", build.Version, "{{target}}", build.Target, "{{profile}}", build.Profile, "{{customer}}", build.Customer)
	result := map[string]string{}
	for key, value := range raw {
		if text, ok := value.(string); ok && strings.TrimSpace(key) != "" {
			result[strings.TrimSpace(key)] = replacer.Replace(text)
		}
	}
	return result
}

func (s Server) queueAutoGitLabPipeline(build domain.Build, node domain.AutomationWorkflowNode) {
	providerID, _ := node.Config["providerId"].(string)
	projectRef, _ := node.Config["project"].(string)
	ref, _ := node.Config["ref"].(string)
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		return
	}
	automation, ok := s.artifacts.(gitLabAutomationProvider)
	if !ok {
		return
	}
	project, err := automation.ResolveGitLabProject(providerID, projectRef)
	if err != nil {
		return
	}
	if _, allowed := s.matchGitLabRule(providerID, project, ref, "", true); !allowed {
		return
	}
	now := time.Now().UTC()
	updated, err := s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
		for index := range current.AutomationNodeRuns {
			if current.AutomationNodeRuns[index].NodeID == node.ID && current.AutomationNodeRuns[index].Status == "pending" {
				current.AutomationNodeRuns[index].Status, current.AutomationNodeRuns[index].StartedAt, current.AutomationNodeRuns[index].Error = "running", &now, ""
			}
		}
		current.UpdatedAt = now
		return nil
	})
	if err != nil {
		return
	}
	pipeline, err := automation.TriggerGitLabPipeline(providerID, strconv.FormatInt(project.ID, 10), ref, renderAutomationGitLabVariables(node.Config, updated))
	if err != nil {
		_, _ = s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
			for index := range current.AutomationNodeRuns {
				if current.AutomationNodeRuns[index].NodeID == node.ID {
					current.AutomationNodeRuns[index].Status, current.AutomationNodeRuns[index].CompletedAt, current.AutomationNodeRuns[index].Error = "failed", &now, err.Error()
				}
			}
			return nil
		})
		return
	}
	_, _ = s.store.UpdateBuild(build.ID, func(current *domain.Build) error {
		for index := range current.AutomationNodeRuns {
			if current.AutomationNodeRuns[index].NodeID == node.ID {
				current.AutomationNodeRuns[index].Metadata = map[string]string{"providerId": providerID, "projectId": strconv.FormatInt(project.ID, 10), "pipelineId": strconv.FormatInt(pipeline.ID, 10), "ref": ref, "pipelineStatus": pipeline.Status, "pipelineURL": pipeline.WebURL}
			}
		}
		return nil
	})
	_ = s.store.SaveAuditEvent(domain.AuditEvent{ID: "aud_" + randomID(), Time: now, Action: "automation.node.gitlab_auto_trigger", ActorID: "system", ResourceType: "automation_node", ResourceID: node.ID, BuildID: build.ID, ProductID: build.ProductID, Status: "accepted", Summary: "automation GitLab pipeline auto-triggered", Metadata: map[string]string{"providerId": providerID, "projectId": strconv.FormatInt(project.ID, 10), "pipelineId": strconv.FormatInt(pipeline.ID, 10), "ref": ref}})
}
