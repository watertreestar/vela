package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

var automationNodeKinds = map[string]struct{}{"build_trigger": {}, "approval": {}, "preview_validation": {}, "release_gate": {}, "notify": {}, "webhook": {}, "dingtalk_notify": {}, "gitlab_pipeline_trigger": {}}

func (s Server) getAutomationWorkflow(w http.ResponseWriter, _ *http.Request) {
	workflow, found, err := s.store.ReadAutomationWorkflow()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !found {
		workflow = domain.AutomationWorkflow{Version: 1, Nodes: []domain.AutomationWorkflowNode{}, Edges: []domain.AutomationWorkflowEdge{}, Origin: "bootstrap"}
	}
	writeJSON(w, http.StatusOK, workflow)
}

func (s Server) updateAutomationWorkflow(w http.ResponseWriter, r *http.Request) {
	var workflow domain.AutomationWorkflow
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&workflow); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Invalid automation workflow", nil)
		return
	}
	if err := s.validateAutomationWorkflow(workflow); err != nil {
		writeAPIError(w, http.StatusBadRequest, "AUTOMATION_WORKFLOW_INVALID", err.Error(), nil)
		return
	}
	workflow.Version++
	workflow.Origin, workflow.UpdatedAt = "managed", time.Now().UTC()
	if err := s.store.WriteAutomationWorkflow(workflow); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "automation.workflow.update", ResourceType: "automation_workflow", ResourceID: "default", Status: "success", Summary: "automation workflow updated", Metadata: map[string]string{"nodeCount": strconv.Itoa(len(workflow.Nodes)), "edgeCount": strconv.Itoa(len(workflow.Edges))}})
	writeJSON(w, http.StatusOK, workflow)
}

func (s Server) validateAutomationWorkflow(workflow domain.AutomationWorkflow) error {
	ids := map[string]struct{}{}
	triggers := 0
	for _, node := range workflow.Nodes {
		node.ID, node.Kind = strings.TrimSpace(node.ID), strings.TrimSpace(node.Kind)
		if node.ID == "" || node.Name == "" {
			return fmt.Errorf("every workflow node needs an id and name")
		}
		if _, exists := ids[node.ID]; exists {
			return fmt.Errorf("workflow node ids must be unique")
		}
		if _, allowed := automationNodeKinds[node.Kind]; !allowed {
			return fmt.Errorf("unsupported workflow node kind %q", node.Kind)
		}
		if node.Kind == "build_trigger" {
			triggers++
		}
		if node.Kind == "gitlab_pipeline_trigger" {
			providerID, _ := node.Config["providerId"].(string)
			project, _ := node.Config["project"].(string)
			ref, _ := node.Config["ref"].(string)
			if strings.TrimSpace(providerID) == "" || strings.TrimSpace(project) == "" || strings.TrimSpace(ref) == "" {
				return fmt.Errorf("gitlab_pipeline_trigger node %q requires providerId, project, and ref", node.ID)
			}
			if raw, exists := node.Config["variables"]; exists {
				if _, ok := raw.(map[string]any); !ok {
					return fmt.Errorf("gitlab_pipeline_trigger node %q variables must be an object", node.ID)
				}
			}
		}
		ids[node.ID] = struct{}{}
	}
	if len(workflow.Nodes) > 0 && triggers != 1 {
		return fmt.Errorf("workflow requires exactly one build_trigger node")
	}
	inbound := map[string]int{}
	adjacent := map[string][]string{}
	for _, edge := range workflow.Edges {
		if edge.ID == "" || edge.Source == "" || edge.Target == "" || edge.Source == edge.Target {
			return fmt.Errorf("workflow edges require distinct source and target nodes")
		}
		if _, ok := ids[edge.Source]; !ok {
			return fmt.Errorf("workflow edge references an unknown source")
		}
		if _, ok := ids[edge.Target]; !ok {
			return fmt.Errorf("workflow edge references an unknown target")
		}
		adjacent[edge.Source] = append(adjacent[edge.Source], edge.Target)
		inbound[edge.Target]++
	}
	queue := []string{}
	for id := range ids {
		if inbound[id] == 0 {
			queue = append(queue, id)
		}
	}
	visited := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		visited++
		for _, next := range adjacent[id] {
			inbound[next]--
			if inbound[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if visited != len(ids) {
		return fmt.Errorf("workflow graph must be acyclic")
	}
	if err := s.validateAutomationNotificationRoutes(workflow); err != nil {
		return err
	}
	return nil
}

func (s Server) validateAutomationNotificationRoutes(workflow domain.AutomationWorkflow) error {
	settings, found, err := s.store.ReadNotificationRoutingSettings()
	if err != nil {
		return fmt.Errorf("read notification routing settings: %w", err)
	}
	routes := map[string]domain.NotificationRoute{}
	if found && settings.Enabled {
		for _, route := range settings.Routes {
			if route.Enabled {
				routes[route.ID] = route
			}
		}
	}
	for _, node := range workflow.Nodes {
		if node.Kind != "notify" && node.Kind != "webhook" && node.Kind != "dingtalk_notify" {
			continue
		}
		routeID, _ := node.Config["routeId"].(string)
		routeID = strings.TrimSpace(routeID)
		if routeID == "" {
			return fmt.Errorf("notification node %q requires an enabled routeId", node.ID)
		}
		route, ok := routes[routeID]
		if !ok {
			return fmt.Errorf("notification node %q references unavailable route %q", node.ID, routeID)
		}
		if node.Kind == "dingtalk_notify" && route.Kind != "dingtalk" {
			return fmt.Errorf("dingtalk_notify node %q requires a dingtalk route", node.ID)
		}
	}
	return nil
}
