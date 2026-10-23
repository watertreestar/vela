package api

import (
	"net/http"
	"testing"

	"vela/conductor/internal/domain"
)

func TestNotificationRoutingSettingsRoutes(t *testing.T) {
	store, _ := newTestServerStore(t)
	server := NewServer(store, nil, nil).Routes()

	response := doRequest(t, server, http.MethodGet, "/api/settings/notification-routing", "")
	assertStatus(t, response, http.StatusOK)
	var initial domain.NotificationRoutingSettings
	decodeJSON(t, response, &initial)
	if initial.Enabled || initial.Origin != "bootstrap" || initial.Routes == nil {
		t.Fatalf("unexpected bootstrap notification routing settings: %#v", initial)
	}

	response = doRequest(t, server, http.MethodPut, "/api/settings/notification-routing", `{"enabled":true,"routes":[]}`)
	assertStatus(t, response, http.StatusOK)
	var updated domain.NotificationRoutingSettings
	decodeJSON(t, response, &updated)
	if !updated.Enabled || updated.Origin != "managed" || updated.UpdatedAt.IsZero() {
		t.Fatalf("unexpected persisted notification routing settings: %#v", updated)
	}
}

func TestNotificationRoutingSettingsRejectsUnsafeEnabledRoute(t *testing.T) {
	store, _ := newTestServerStore(t)
	server := NewServer(store, nil, nil).Routes()
	response := doRequest(t, server, http.MethodPut, "/api/settings/notification-routing", `{"enabled":true,"routes":[{"id":"ops","name":"Ops","kind":"dingtalk","enabled":true,"endpointSecretRef":"https://example.test/webhook"}]}`)
	assertStatus(t, response, http.StatusBadRequest)
}
