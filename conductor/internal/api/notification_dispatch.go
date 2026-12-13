package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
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
	status, err := s.postNotificationJSON(endpoint, payload)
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

var notificationBlockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

func validateNotificationTargetIP(ip net.IP) error {
	if ip == nil {
		return fmt.Errorf("notification target IP is empty")
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return fmt.Errorf("notification target IP %q is invalid", ip.String())
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsLoopback() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() ||
		addr.IsInterfaceLocalMulticast() {
		return fmt.Errorf("notification endpoint resolves to blocked address %s", addr.String())
	}
	for _, prefix := range notificationBlockedPrefixes {
		if prefix.Contains(addr) {
			return fmt.Errorf("notification endpoint resolves to blocked address %s", addr.String())
		}
	}
	return nil
}

func notificationHostAllowed(host, port string, allowedHosts []string) bool {
	if len(allowedHosts) == 0 {
		return false
	}
	cleanHost := strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]")))
	if cleanHost == "" {
		return false
	}
	hostPort := strings.ToLower(net.JoinHostPort(cleanHost, strings.TrimSpace(port)))
	for _, entry := range allowedHosts {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		if entry == hostPort || strings.Trim(entry, "[]") == cleanHost {
			return true
		}
	}
	return false
}

func (s Server) postNotificationJSON(endpoint string, payload any) (int, error) {
	return postNotificationJSONWithPolicy(endpoint, payload, s.notificationAllowPrivateNetworks, s.notificationAllowedHosts)
}

func postNotificationJSON(endpoint string, payload any) (int, error) {
	return postNotificationJSONWithPolicy(endpoint, payload, false, nil)
}

func postNotificationJSONWithPolicy(endpoint string, payload any, allowPrivate bool, allowedHosts []string) (int, error) {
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

	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, splitErr := net.SplitHostPort(addr)
			if splitErr != nil {
				return nil, fmt.Errorf("invalid notification target address %q: %w", addr, splitErr)
			}
			if allowPrivate || notificationHostAllowed(host, port, allowedHosts) {
				return dialer.DialContext(ctx, network, addr)
			}
			if ip := net.ParseIP(host); ip != nil {
				if ipErr := validateNotificationTargetIP(ip); ipErr != nil {
					return nil, ipErr
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			ips, lookupErr := net.DefaultResolver.LookupIPAddr(ctx, host)
			if lookupErr != nil {
				return nil, lookupErr
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("notification endpoint %q did not resolve to any IP address", host)
			}
			for _, ipAddr := range ips {
				if ipErr := validateNotificationTargetIP(ipAddr.IP); ipErr != nil {
					return nil, ipErr
				}
			}
			var lastErr error
			for _, ipAddr := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("failed to connect to notification endpoint %q", host)
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("notification endpoint redirects are not allowed")
		},
	}
	response, err := client.Do(request)
	if err != nil {
		if response != nil {
			status := response.StatusCode
			_ = response.Body.Close()
			return status, err
		}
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
