package store

import (
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

func TestJSONStoreAuditEventIDIsIdempotent(t *testing.T) {
	dataStore, err := NewJSONStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	event := domain.AuditEvent{ID: "gld_delivery", Time: time.Now().UTC(), Action: "gitlab.pipeline.event", ResourceType: "gitlab_delivery", ResourceID: "gld_delivery"}
	if err := dataStore.SaveAuditEvent(event); err != nil {
		t.Fatal(err)
	}
	if err := dataStore.SaveAuditEvent(event); err != nil {
		t.Fatal(err)
	}
	events, err := dataStore.ListAuditEvents(domain.AuditEventFilter{ResourceType: "gitlab_delivery"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected duplicate delivery audit ID to be ignored, got %d events", len(events))
	}
}
