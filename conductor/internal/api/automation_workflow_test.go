package api

import (
	"net/http"
	"testing"

	"vela/conductor/internal/domain"
)

func TestAutomationWorkflowRoutesValidateGovernedGraph(t *testing.T) {
	store, _ := newTestServerStore(t)
	server := NewServer(store, nil, nil).Routes()
	response := doRequest(t, server, http.MethodGet, "/api/automation-workflow", "")
	assertStatus(t, response, http.StatusOK)
	var initial domain.AutomationWorkflow
	decodeJSON(t, response, &initial)
	if initial.Origin != "bootstrap" || initial.Version != 1 {
		t.Fatalf("unexpected bootstrap workflow: %#v", initial)
	}
	response = doRequest(t, server, http.MethodPut, "/api/automation-workflow", `{"nodes":[{"id":"start","kind":"build_trigger","name":"Build Trigger"},{"id":"gate","kind":"release_gate","name":"门禁"}],"edges":[{"id":"start-gate","source":"start","target":"gate"}]}`)
	assertStatus(t, response, http.StatusOK)
	response = doRequest(t, server, http.MethodPut, "/api/automation-workflow", `{"nodes":[{"id":"a","kind":"build_trigger","name":"A"},{"id":"b","kind":"notify","name":"B"}],"edges":[{"id":"a-b","source":"a","target":"b"},{"id":"b-a","source":"b","target":"a"}]}`)
	assertStatus(t, response, http.StatusBadRequest)
}

func TestAutomationWorkflowRequiresEnabledDingTalkRoute(t *testing.T) {
	store, _ := newTestServerStore(t)
	server := NewServer(store, nil, nil)
	workflow := domain.AutomationWorkflow{Nodes: []domain.AutomationWorkflowNode{{ID: "start", Kind: "build_trigger", Name: "Start"}, {ID: "notify", Kind: "dingtalk_notify", Name: "Notify", Config: map[string]any{"routeId": "ops"}}}, Edges: []domain.AutomationWorkflowEdge{{ID: "edge", Source: "start", Target: "notify"}}}
	if err := server.validateAutomationWorkflow(workflow); err == nil {
		t.Fatal("expected missing DingTalk route to fail")
	}
}
