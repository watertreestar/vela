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
	if err := validateAutomationWorkflow(workflow); err != nil {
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

func validateAutomationWorkflow(workflow domain.AutomationWorkflow) error {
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
	return nil
}
