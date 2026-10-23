package store

import (
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

func TestJSONStoreNotificationDeliveriesPersistAndFilter(t *testing.T) {
	store, err := NewJSONStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	delivery := domain.NotificationDelivery{ID: "delivery-1", NotificationID: "notice-1", RouteID: "ops", Status: "queued", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateNotificationDelivery(delivery); err != nil {
		t.Fatal(err)
	}
	delivery.Status, delivery.Attempt, delivery.UpdatedAt = "sent", 1, now.Add(time.Second)
	if err := store.UpdateNotificationDelivery(delivery); err != nil {
		t.Fatal(err)
	}
	items, err := store.ListNotificationDeliveries(domain.NotificationDeliveryFilter{NotificationID: "notice-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Status != "sent" || items[0].Attempt != 1 {
		t.Fatalf("unexpected deliveries: %#v", items)
	}
}
