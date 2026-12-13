package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

const notificationDispatchSchema = "packaging.notification.dispatch/v1"

var notificationPayloadBuilder = notificationRoutePayload

func (s Server) dispatchNotification(notification domain.Notification) {
	settings, found, err := s.store.ReadNotificationRoutingSettings()
	if err != nil || !found || !settings.Enabled {
		return
	}
	for _, route := range settings.Routes {
		if !route.Enabled || !notificationRouteMatches(route, notification) {
			continue
		}
		if _, err := s.enqueueNotificationDelivery(route, notification, ""); err != nil {
			s.recordNotificationDispatchAudit(notification, route, "failure", "notification delivery could not enter outbox", map[string]string{"routeId": route.ID, "kind": route.Kind}, err)
		}
	}
}

func (s Server) enqueueNotificationDelivery(route domain.NotificationRoute, notification domain.Notification, automationNodeID string) (domain.NotificationDelivery, error) {
	now := time.Now().UTC()
	delivery := domain.NotificationDelivery{ID: "ntd_" + randomID(), NotificationID: notification.ID, BuildID: notification.BuildID, AutomationNodeID: automationNodeID, RouteID: route.ID, RouteName: route.Name, Kind: route.Kind, Status: "queued", CreatedAt: now, UpdatedAt: now}
	if err := s.store.CreateNotificationDelivery(delivery); err != nil {
		return domain.NotificationDelivery{}, err
	}
	go s.dispatchNotificationRoute(route, notification, delivery)
	return delivery, nil
}

func notificationRouteMatches(route domain.NotificationRoute, notification domain.Notification) bool {
	return notificationRouteFilterMatches(route.EventTypes, notification.Type) && notificationRouteFilterMatches(route.Severities, notification.Severity)
}

func notificationRouteFilterMatches(values []string, current string) bool {
	if len(values) == 0 {
		return true
	}
	for _, value := range values {
		if value == current || value == "*" {
			return true
		}
	}
	return false
}

func (s Server) dispatchNotificationRoute(route domain.NotificationRoute, notification domain.Notification, delivery domain.NotificationDelivery) {
	now := time.Now().UTC()
	metadata := map[string]string{"routeId": route.ID, "kind": route.Kind, "notificationType": notification.Type, "severity": notification.Severity}
	if err := s.enforceConfiguredSecretReferenceGovernance(route.EndpointSecretRef, now); err != nil {
		s.finishNotificationDelivery(&delivery, "failed", 0, err)
		s.recordNotificationDispatchAudit(notification, route, "failure", "notification route secret is not usable", metadata, err)
		return
	}
	if route.SigningSecretRef != "" {
		if err := s.enforceConfiguredSecretReferenceGovernance(route.SigningSecretRef, now); err != nil {
			s.finishNotificationDelivery(&delivery, "failed", 0, err)
			s.recordNotificationDispatchAudit(notification, route, "failure", "notification signing secret is not usable", metadata, err)
			return
		}
	}
	if s.secretResolver == nil {
		s.finishNotificationDelivery(&delivery, "failed", 0, fmt.Errorf("notification secret resolver is unavailable"))
		s.recordNotificationDispatchAudit(notification, route, "failure", "notification secret resolver is unavailable", metadata, nil)
		return
	}
	endpoint, err := s.secretResolver(route.EndpointSecretRef)
	if err != nil {
		s.finishNotificationDelivery(&delivery, "failed", 0, err)
		s.recordNotificationDispatchAudit(notification, route, "failure", "notification endpoint secret could not be resolved", metadata, err)
		return
	}
	payload, err := notificationPayloadBuilder(route, notification)
	if err != nil {
		s.finishNotificationDelivery(&delivery, "failed", 0, err)
		s.recordNotificationDispatchAudit(notification, route, "failure", "notification payload could not be created", metadata, err)
		return
	}
	if route.Kind == "dingtalk" && route.SigningSecretRef != "" {
		secret, resolveErr := s.secretResolver(route.SigningSecretRef)
		if resolveErr != nil {
			s.finishNotificationDelivery(&delivery, "failed", 0, resolveErr)
			s.recordNotificationDispatchAudit(notification, route, "failure", "notification signing secret could not be resolved", metadata, resolveErr)
			return
		}
		endpoint, err = signedDingTalkEndpoint(endpoint, secret, now)
		if err != nil {
			s.finishNotificationDelivery(&delivery, "failed", 0, err)
			s.recordNotificationDispatchAudit(notification, route, "failure", "notification endpoint is invalid", metadata, err)
			return
		}
	}
	status, err := postNotificationJSON(endpoint, payload)
	metadata["httpStatus"] = strconv.Itoa(status)
	if err != nil {
		s.finishNotificationDelivery(&delivery, "failed", status, err)
		s.recordNotificationDispatchAudit(notification, route, "failure", "notification delivery failed", metadata, err)
		return
	}
	s.finishNotificationDelivery(&delivery, "sent", status, nil)
	s.recordNotificationDispatchAudit(notification, route, "success", "notification delivered", metadata, nil)
}

func (s Server) finishNotificationDelivery(delivery *domain.NotificationDelivery, status string, httpStatus int, cause error) {
	now := time.Now().UTC()
	delivery.Status, delivery.HTTPStatus, delivery.Attempt, delivery.UpdatedAt, delivery.LastAttemptAt = status, httpStatus, delivery.Attempt+1, now, &now
	if status == "sent" {
		delivery.DeliveredAt, delivery.Error = &now, ""
	} else if cause != nil {
		delivery.Error = cause.Error()
	}
	_ = s.store.UpdateNotificationDelivery(*delivery)
	if delivery.BuildID != "" && delivery.AutomationNodeID != "" {
		_, _ = s.store.UpdateBuild(delivery.BuildID, func(build *domain.Build) error {
			for index := range build.AutomationNodeRuns {
				if build.AutomationNodeRuns[index].NodeID != delivery.AutomationNodeID {
					continue
				}
				build.AutomationNodeRuns[index].Status = status
				build.AutomationNodeRuns[index].CompletedAt = &now
				build.AutomationNodeRuns[index].Error = delivery.Error
			}
			build.UpdatedAt = now
			return nil
		})
	}
}

func notificationRoutePayload(route domain.NotificationRoute, notification domain.Notification) (any, error) {
	if route.Kind != "dingtalk" {
		return map[string]any{"schema": notificationDispatchSchema, "generatedAt": time.Now().UTC(), "notification": notification}, nil
	}
	lines := []string{fmt.Sprintf("### %s", notification.Title), notification.Message}
	if notification.BuildID != "" {
		lines = append(lines, fmt.Sprintf("\n> Build: `%s`", notification.BuildID))
	}
	if notification.ProductID != "" {
		lines = append(lines, fmt.Sprintf("\n> Product: `%s`", notification.ProductID))
	}
	return map[string]any{"msgtype": "markdown", "markdown": map[string]string{"title": notification.Title, "text": strings.Join(lines, "\n\n")}}, nil
}

func signedDingTalkEndpoint(raw string, secret string, now time.Time) (string, error) {
	parsed, err := url.ParseRequestURI(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", fmt.Errorf("DingTalk endpoint must be an HTTP(S) URL")
	}
	timestamp := strconv.FormatInt(now.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "\n" + secret))
	query := parsed.Query()
	query.Set("timestamp", timestamp)
	query.Set("sign", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func postNotificationJSON(endpoint string, payload any) (int, error) {
	parsed, err := url.ParseRequestURI(strings.TrimSpace(endpoint))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return 0, fmt.Errorf("notification endpoint must be an HTTP(S) URL")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	request, err := http.NewRequest(http.MethodPost, parsed.String(), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return response.StatusCode, fmt.Errorf("notification endpoint returned HTTP %d", response.StatusCode)
	}
	return response.StatusCode, nil
}

func (s Server) recordNotificationDispatchAudit(notification domain.Notification, route domain.NotificationRoute, status string, summary string, metadata map[string]string, cause error) {
	if cause != nil {
		metadata["cause"] = cause.Error()
	}
	if err := s.store.SaveAuditEvent(domain.AuditEvent{ID: "aud_" + randomID(), Time: time.Now().UTC(), Action: "notification.dispatch", ActorID: "system", ResourceType: "notification_route", ResourceID: route.ID, ProductID: notification.ProductID, BuildID: notification.BuildID, Status: status, Summary: summary, Metadata: metadata}); err != nil {
		return
	}
}
