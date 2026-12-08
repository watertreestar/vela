package api

import (
	"net/url"
	"regexp"
	"strings"
)

var notificationBearer = regexp.MustCompile(`(?i)\bbearer\s+[^\s,;"'{}\[\]]+`)
var notificationSecret = regexp.MustCompile(`(?i)((?:["']?(?:password|token|secret|api[_-]?key|authorization|credential|signature)["']?)\s*[=:]\s*)("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^\s,;&}"'\]]+)`)
var notificationQuotedSecret = regexp.MustCompile(`(?i)((?:["']?(?:password|token|secret|api[_-]?key|authorization|credential|signature)["']?)\s*[=:]\s*)("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*')`)
var notificationURL = regexp.MustCompile(`https?://[^\s<>"'{}]+`)

func notificationErrorText(text string) string {
	// Match whole quoted values before scanning for Bearer or URLs: either
	// scanner could otherwise replace only a prefix inside an escaped value.
	text = notificationQuotedSecret.ReplaceAllStringFunc(text, func(match string) string {
		parts := notificationQuotedSecret.FindStringSubmatch(match)
		value := "REDACTED"
		if parts[2][0] == '"' || parts[2][0] == '\'' {
			quote := parts[2][:1]
			value = quote + value + quote
		}
		return parts[1] + value
	})
	text = notificationBearer.ReplaceAllString(text, "Bearer REDACTED")
	text = notificationSecret.ReplaceAllStringFunc(text, func(match string) string {
		parts := notificationSecret.FindStringSubmatch(match)
		return parts[1] + "REDACTED"
	})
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
	return text
}

func releaseDeliveryStatusLabel(status string) string {
	switch status {
	case "delivery_unknown":
		return "投递结果待确认"
	case "failed":
		return "投递失败"
	case "sending":
		return "投递中"
	case "pending":
		return "待投递"
	default:
		return "投递异常"
	}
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
