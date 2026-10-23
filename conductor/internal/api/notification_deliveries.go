package api

import (
	"net/http"
	"strconv"

	"vela/conductor/internal/domain"
)

func (s Server) listNotificationDeliveries(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	deliveries, err := s.store.ListNotificationDeliveries(domain.NotificationDeliveryFilter{NotificationID: r.URL.Query().Get("notificationId"), RouteID: r.URL.Query().Get("routeId"), Status: r.URL.Query().Get("status"), Limit: limit})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, deliveries)
}
