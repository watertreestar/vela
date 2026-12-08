package domain

import "regexp"

// NotificationReader is supplied by verified server authentication, never JSON
// or query parameters. Key identifies the reader; Role controls current access.
type NotificationReader struct {
	Key  string
	Role string
}

const commonNotificationTypes = `build[.].*|gitlab[.]pipeline[.].*|automation[.]node[.].*|product_release[.]published`

var commonNotificationPattern = regexp.MustCompile("^(" + commonNotificationTypes + ")$")

// TypePattern uses the common subset of Go and PostgreSQL regular expressions.
// Keep exact privileged events outside the broad, reviewed event prefixes.
func (r NotificationReader) TypePattern() string {
	if r.Key == "" {
		return "a^"
	}
	switch r.Role {
	case "admin":
		return ".*"
	case "operator":
		return "^(" + commonNotificationTypes + "|runner[.]offline|storage[.]unavailable)$"
	case "viewer", "qa", "product":
		return "^(" + commonNotificationTypes + ")$"
	default:
		return "a^"
	}
}

func (r NotificationReader) CanSee(notificationType string) bool {
	if r.Key == "" {
		return false
	}
	if r.Role == "admin" {
		return true
	}
	switch notificationType {
	case "product_release.pending_final_approval", "product_release.notification_delivery_failed", "notification.test":
		return false
	case "runner.offline", "storage.unavailable":
		return r.Role == "operator"
	}
	switch r.Role {
	case "viewer", "product", "qa", "operator":
		return commonNotificationPattern.MatchString(notificationType)
	default:
		return false
	}
}
