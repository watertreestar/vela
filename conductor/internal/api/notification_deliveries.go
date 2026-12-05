package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

func (s Server) listNotificationDeliveries(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	deliveries, err := s.store.ListNotificationDeliveries(domain.NotificationDeliveryFilter{NotificationID: r.URL.Query().Get("notificationId"), BuildID: r.URL.Query().Get("buildId"), RouteID: r.URL.Query().Get("routeId"), Status: r.URL.Query().Get("status"), Limit: limit})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, deliveries)
}

func (s Server) retryNotificationDelivery(w http.ResponseWriter, r *http.Request) {
	delivery, err := s.store.ReadNotificationDelivery(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if strings.HasPrefix(delivery.ID, "release_ntd_") || delivery.Status != "failed" {
		writeAPIError(w, http.StatusConflict, "NOTIFICATION_DELIVERY_NOT_RETRYABLE", "Only failed non-release notification deliveries can be retried", nil)
		return
	}
	notification, err := s.store.ReadNotification(delivery.NotificationID)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	settings, found, err := s.store.ReadNotificationRoutingSettings()
	if err != nil || !found || !settings.Enabled {
		writeAPIError(w, http.StatusConflict, "NOTIFICATION_ROUTING_DISABLED", "External notification routing is not enabled", nil)
		return
	}
	var route *domain.NotificationRoute
	for index := range settings.Routes {
		if settings.Routes[index].ID == delivery.RouteID && settings.Routes[index].Enabled {
			route = &settings.Routes[index]
			break
		}
	}
	if route == nil {
		writeAPIError(w, http.StatusConflict, "NOTIFICATION_ROUTE_UNAVAILABLE", "Notification route is unavailable", nil)
		return
	}
	now := time.Now().UTC()
	delivery.Status, delivery.UpdatedAt, delivery.Error = "retrying", now, ""
	if err := s.store.UpdateNotificationDelivery(delivery); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	go s.dispatchNotificationRoute(*route, notification, delivery)
	s.recordAudit(r, domain.AuditEvent{Action: "notification.delivery.retry", ResourceType: "notification_delivery", ResourceID: delivery.ID, BuildID: delivery.BuildID, Status: "accepted", Summary: "notification delivery retry accepted", Metadata: map[string]string{"routeId": route.ID}})
	writeJSON(w, http.StatusAccepted, delivery)
}
