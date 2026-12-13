package api

import (
	"errors"
	"fmt"
	"time"

	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

type releaseNotificationAttempt struct {
	Entry        store.ReleaseNotificationOutbox
	Notification domain.Notification
	Delivery     domain.NotificationDelivery
}

// ReconcileProductReleaseNotifications claims pending attempts transactionally.
// A claim is never replayed: if the process dies after claiming, the next sweep
// records delivery_unknown instead of guessing whether an external POST landed.
func (s Server) ReconcileProductReleaseNotifications() error {
	ids := []string{}
	err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
		now := time.Now().UTC()
		for i := range t.Outbox {
			entry := &t.Outbox[i]
			if entry.Status == "pending" {
				ids = append(ids, entry.ID)
				continue
			}
			if entry.Status != "sending" || now.Sub(entry.UpdatedAt) <= time.Minute {
				continue
			}
			entry.Status = "delivery_unknown"
			entry.UpdatedAt = now
			for j := range t.Deliveries {
				delivery := &t.Deliveries[j]
				if delivery.ID != entry.ID {
					continue
				}
				delivery.Status = "delivery_unknown"
				delivery.Error = "process interrupted after the release notification send was claimed"
				delivery.UpdatedAt = now
				appendReleaseDeliveryFailure(t, *entry, *delivery)
				break
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		var attempt *releaseNotificationAttempt
		err := s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
			for i := range t.Outbox {
				entry := &t.Outbox[i]
				if entry.ID != id || entry.Status != "pending" {
					continue
				}
				var delivery *domain.NotificationDelivery
				for j := range t.Deliveries {
					if t.Deliveries[j].ID == id {
						delivery = &t.Deliveries[j]
						break
					}
				}
				if delivery == nil {
					return fmt.Errorf("release notification outbox delivery is missing")
				}
				var notification *domain.Notification
				for j := range t.Notifications {
					if t.Notifications[j].ID == entry.NotificationID {
						copy := t.Notifications[j]
						notification = &copy
						break
					}
				}
				if notification == nil {
					return fmt.Errorf("release notification outbox inbox record is missing")
				}
				now := time.Now().UTC()
				entry.Status = "sending"
				entry.UpdatedAt = now
				delivery.Status = "sending"
				delivery.Attempt = 1
				delivery.LastAttemptAt = &now
				delivery.UpdatedAt = now
				attempt = &releaseNotificationAttempt{Entry: *entry, Notification: *notification, Delivery: *delivery}
				return nil
			}
			return nil
		})
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if attempt == nil {
			continue
		}
		status, httpStatus, cause := s.sendReleaseNotification(attempt.Entry.Route, attempt.Notification)
		err = s.store.ReleaseTransaction(func(t *store.ReleaseTransaction) error {
			for i := range t.Outbox {
				entry := &t.Outbox[i]
				if entry.ID != attempt.Entry.ID || entry.Status != "sending" {
					continue
				}
				entry.Status = status
				entry.UpdatedAt = time.Now().UTC()
				for j := range t.Deliveries {
					delivery := &t.Deliveries[j]
					if delivery.ID != entry.ID {
						continue
					}
					delivery.Status = status
					delivery.HTTPStatus = httpStatus
					delivery.UpdatedAt = entry.UpdatedAt
					if cause != nil {
						delivery.Error = cause.Error()
					}
					if status == "sent" {
						delivery.DeliveredAt = &entry.UpdatedAt
						delivery.Error = ""
					} else {
						appendReleaseDeliveryFailure(t, *entry, *delivery)
					}
					break
				}
				return nil
			}
			return nil
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
func (s Server) sendReleaseNotification(route domain.NotificationRoute, notification domain.Notification) (string, int, error) {
	now := time.Now().UTC()
	for _, ref := range []string{route.EndpointSecretRef, route.SigningSecretRef} {
		if ref != "" {
			if err := s.enforceConfiguredSecretReferenceGovernance(ref, now); err != nil {
				return "failed", 0, err
			}
		}
	}
	if s.secretResolver == nil {
		return "failed", 0, fmt.Errorf("notification secret resolver is unavailable")
	}
	endpoint, err := s.secretResolver(route.EndpointSecretRef)
	if err != nil {
		return "failed", 0, err
	}
	payload, err := notificationRoutePayload(route, notification)
	if err != nil {
		return "failed", 0, err
	}
	if route.Kind == "dingtalk" && route.SigningSecretRef != "" {
		key, err := s.secretResolver(route.SigningSecretRef)
		if err != nil {
			return "failed", 0, err
		}
		endpoint, err = signedDingTalkEndpoint(endpoint, key, now)
		if err != nil {
			return "failed", 0, err
		}
	}
	status, err := s.postNotificationJSON(endpoint, payload)
	if err != nil {
		if status == 0 {
			return "delivery_unknown", status, err
		}
		return "failed", status, err
	}
	return "sent", status, nil
}
func appendReleaseDeliveryFailure(t *store.ReleaseTransaction, entry store.ReleaseNotificationOutbox, delivery domain.NotificationDelivery) {
	now := time.Now().UTC()
	t.Audit = append(t.Audit, domain.AuditEvent{ID: "aud_" + randomID(), Time: now, Action: "product_release.notification_delivery", ActorID: "system", ActorRole: roleAdmin, ResourceType: "notification_delivery", ResourceID: entry.ID, Status: entry.Status, Summary: delivery.Error, Metadata: map[string]string{"notificationId": entry.NotificationID, "routeId": entry.Route.ID}})
	t.Notifications = append(t.Notifications, domain.Notification{ID: "ntf_" + randomID(), CreatedAt: now, Type: "product_release.notification_delivery_failed", Severity: "warning", Title: "发布通知投递未完成", Message: "发布通知投递未完成（" + releaseDeliveryStatusLabel(entry.Status) + "）：" + notificationErrorText(delivery.Error), ResourceType: "notification_delivery", ResourceID: entry.ID, Metadata: map[string]string{"notificationId": entry.NotificationID, "routeId": entry.Route.ID, "status": entry.Status}})
}
