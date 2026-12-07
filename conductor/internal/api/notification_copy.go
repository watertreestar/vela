package api

import (
	"net/url"
	"regexp"
	"strings"
)

var notificationBearer = regexp.MustCompile(`(?i)\bbearer\s+[^\s,;"'{}\[\]]+`)
var notificationSecret = regexp.MustCompile(`(?i)((?:["']?(?:password|token|secret|api[_-]?key|authorization|credential|signature)["']?)\s*[=:]\s*)("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^\s,;&}"'\]]+)`)
var notificationURL = regexp.MustCompile(`https?://[^\s<>"'{}]+`)

func notificationErrorText(text string) string {
	text = notificationURL.ReplaceAllStringFunc(text, func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			return "[链接已隐藏]"
		}
		if u.User != nil {
			u.User = url.User("REDACTED")
		}
		query := u.Query()
		for key := range query {
			lower := strings.ToLower(key)
			if strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "password") || strings.Contains(lower, "key") || strings.Contains(lower, "signature") || strings.Contains(lower, "credential") || strings.Contains(lower, "authorization") {
				query.Set(key, "REDACTED")
			}
		}
		u.RawQuery = query.Encode()
		return u.String()
	})
	// Redact the complete Bearer credential before matching Authorization's
	// unquoted value. Keep quotes so adjacent JSON context stays readable.
	text = notificationBearer.ReplaceAllString(text, "Bearer REDACTED")
	text = notificationSecret.ReplaceAllStringFunc(text, func(match string) string {
		parts := notificationSecret.FindStringSubmatch(match)
		value := "REDACTED"
		if parts[2][0] == '"' || parts[2][0] == '\'' {
			quote := parts[2][:1]
			value = quote + value + quote
		}
		return parts[1] + value
	})
	return text
}

func pipelineNotificationStatus(status string) string {
	switch status {
	case "success":
		return "成功"
	case "failed":
		return "失败"
	case "canceled":
		return "已取消"
	case "skipped":
		return "已跳过"
	default:
		return status
	}
}
