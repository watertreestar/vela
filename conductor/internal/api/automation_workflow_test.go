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
	response = doRequest(t, server, http.MethodPut, "/api/automation-workflow", `{"nodes":[{"id":"start","kind":"build_trigger","name":"Build Trigger"},{"id":"notify","kind":"dingtalk_notify","name":"通知","config":{"routeId":"ops"}}],"edges":[{"id":"start-notify","source":"start","target":"notify"}]}`)
	assertStatus(t, response, http.StatusOK)
	response = doRequest(t, server, http.MethodPut, "/api/automation-workflow", `{"nodes":[{"id":"a","kind":"build_trigger","name":"A"},{"id":"b","kind":"notify","name":"B"}],"edges":[{"id":"a-b","source":"a","target":"b"},{"id":"b-a","source":"b","target":"a"}]}`)
	assertStatus(t, response, http.StatusBadRequest)
}
