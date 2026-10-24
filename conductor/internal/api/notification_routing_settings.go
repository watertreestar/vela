package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

var notificationRouteKinds = map[string]struct{}{"webhook": {}, "dingtalk": {}}
var notificationSeverities = map[string]struct{}{"critical": {}, "error": {}, "warning": {}, "info": {}, "success": {}}

func (s Server) getNotificationRoutingSettings(w http.ResponseWriter, _ *http.Request) {
	settings, found, err := s.store.ReadNotificationRoutingSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !found {
		settings = domain.NotificationRoutingSettings{Enabled: false, Routes: []domain.NotificationRoute{}, Origin: "bootstrap"}
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s Server) updateNotificationRoutingSettings(w http.ResponseWriter, r *http.Request) {
	settings, ok := s.decodeNotificationRoutingSettings(w, r)
	if !ok {
		return
	}
	settings.Origin = "managed"
	settings.UpdatedAt = time.Now().UTC()
	for index := range settings.Routes {
		settings.Routes[index].UpdatedAt = settings.UpdatedAt
	}
	if err := s.store.WriteNotificationRoutingSettings(settings); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "settings.notification_routing.update", ResourceType: "system_setting", ResourceID: "notification-routing", Status: "success", Summary: "notification routing settings updated", Metadata: map[string]string{"routeCount": strconv.Itoa(len(settings.Routes)), "enabled": strconv.FormatBool(settings.Enabled)}})
	writeJSON(w, http.StatusOK, settings)
}

func (s Server) decodeNotificationRoutingSettings(w http.ResponseWriter, r *http.Request) (domain.NotificationRoutingSettings, bool) {
	var settings domain.NotificationRoutingSettings
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&settings); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Invalid notification routing settings", nil)
		return settings, false
	}
	if settings.Routes == nil {
		settings.Routes = []domain.NotificationRoute{}
	}
	seen := map[string]struct{}{}
	for index := range settings.Routes {
		route := &settings.Routes[index]
		route.ID = strings.TrimSpace(route.ID)
		route.Name = strings.TrimSpace(route.Name)
		route.Kind = strings.ToLower(strings.TrimSpace(route.Kind))
		if route.ID == "" || route.Name == "" {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_REQUIRED", "Notification route id and name are required", nil)
			return settings, false
		}
		if _, duplicate := seen[route.ID]; duplicate {
			writeAPIError(w, http.StatusConflict, "NOTIFICATION_ROUTE_DUPLICATE", "Notification route ids must be unique", nil)
			return settings, false
		}
		seen[route.ID] = struct{}{}
		if _, supported := notificationRouteKinds[route.Kind]; !supported {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_VALUE", "Notification route kind must be webhook or dingtalk", nil)
			return settings, false
		}
		if route.Enabled {
			if _, valid := canonicalSecretReference(route.EndpointSecretRef); !valid {
				writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_VALUE", "Enabled notification routes require an endpoint secret reference", nil)
				return settings, false
			}
			if err := s.enforceConfiguredSecretReferenceGovernance(route.EndpointSecretRef, time.Now().UTC()); err != nil {
				writeError(w, http.StatusConflict, err)
				return settings, false
			}
			if route.SigningSecretRef != "" {
				if _, valid := canonicalSecretReference(route.SigningSecretRef); !valid {
					writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_VALUE", "Notification signing secret must be a secret reference", nil)
					return settings, false
				}
				if err := s.enforceConfiguredSecretReferenceGovernance(route.SigningSecretRef, time.Now().UTC()); err != nil {
					writeError(w, http.StatusConflict, err)
					return settings, false
				}
			}
		}
		route.EventTypes = normalizedNotificationValues(route.EventTypes, nil)
		route.Severities = normalizedNotificationValues(route.Severities, notificationSeverities)
	}
	return settings, true
}

func normalizedNotificationValues(values []string, allowed map[string]struct{}) []string {
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			continue
		}
		if allowed != nil {
			if _, ok := allowed[value]; !ok {
				continue
			}
		}
		seen[value] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for value := range seen {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func (s Server) testNotificationRoute(w http.ResponseWriter, r *http.Request) {
	settings, found, err := s.store.ReadNotificationRoutingSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !found || !settings.Enabled {
		writeAPIError(w, http.StatusConflict, "NOTIFICATION_ROUTING_DISABLED", "External notification routing is not enabled", nil)
		return
	}
	id := r.PathValue("id")
	for _, route := range settings.Routes {
		if route.ID != id {
			continue
		}
		if !route.Enabled {
			writeAPIError(w, http.StatusConflict, "NOTIFICATION_ROUTE_DISABLED", "Notification route is disabled", nil)
			return
		}
		now := time.Now().UTC()
		notification := domain.Notification{ID: "ntf_test_" + randomID(), CreatedAt: now, Type: "notification.test", Severity: "info", Title: "Vela 通知路由测试", Message: "这是一条由管理员手动发起的测试通知，不代表实际构建状态。", ResourceType: "notification_route", ResourceID: route.ID, Metadata: map[string]string{"test": "true"}}
		delivery, err := s.enqueueNotificationDelivery(route, notification, "")
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		s.recordAudit(r, domain.AuditEvent{Action: "notification.test", ResourceType: "notification_route", ResourceID: route.ID, Status: "accepted", Summary: "notification route test accepted", Metadata: map[string]string{"deliveryId": delivery.ID, "kind": route.Kind}})
		writeJSON(w, http.StatusAccepted, delivery)
		return
	}
	writeAPIError(w, http.StatusNotFound, "NOTIFICATION_ROUTE_NOT_FOUND", "Notification route was not found", nil)
}
