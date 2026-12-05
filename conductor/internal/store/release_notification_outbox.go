package store

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"vela/conductor/internal/domain"
)

// EnsureNotificationOutbox captures notification-time route configuration in
// the same transaction as the notification. IDs make replay idempotent.
func (t *ReleaseTransaction) EnsureNotificationOutbox() {
	for index := range t.Notifications {
		notification := t.Notifications[index]
		if notification.Type != "product_release.published" && notification.Type != "product_release.pending_final_approval" {
			continue
		}
		if notification.Metadata != nil && notification.Metadata["releaseOutboxCaptured"] == "true" {
			continue
		}
		if t.Notifications[index].Metadata == nil {
			t.Notifications[index].Metadata = map[string]string{}
		}
		t.Notifications[index].Metadata["releaseOutboxCaptured"] = "true"
		for _, route := range t.Routing.Routes {
			if !t.Routing.Enabled || !route.Enabled || !releaseRouteFilter(route.EventTypes, notification.Type) || !releaseRouteFilter(route.Severities, notification.Severity) {
				continue
			}
			digest := sha256.Sum256([]byte(notification.ID + "\x00" + route.ID))
			id := "release_ntd_" + hex.EncodeToString(digest[:])
			found := false
			for _, entry := range t.Outbox {
				if entry.ID == id {
					found = true
					break
				}
			}
			if found {
				continue
			}
			t.Outbox = append(t.Outbox, ReleaseNotificationOutbox{ID: id, NotificationID: notification.ID, Route: route, Status: "pending", UpdatedAt: time.Now().UTC()})
			t.Deliveries = append(t.Deliveries, domain.NotificationDelivery{ID: id, NotificationID: notification.ID, BuildID: notification.BuildID, RouteID: route.ID, RouteName: route.Name, Kind: route.Kind, Status: "queued", CreatedAt: notification.CreatedAt, UpdatedAt: notification.CreatedAt})
		}
	}
}
func releaseRouteFilter(values []string, value string) bool {
	if len(values) == 0 {
		return true
	}
	for _, item := range values {
		if item == value || item == "*" {
			return true
		}
	}
	return false
}
