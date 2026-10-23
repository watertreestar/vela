package api

import (
	"net/url"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

func TestNotificationRouteMatchesEventAndSeverity(t *testing.T) {
	route := domain.NotificationRoute{EventTypes: []string{"build.failed"}, Severities: []string{"critical", "error"}}
	if !notificationRouteMatches(route, domain.Notification{Type: "build.failed", Severity: "critical"}) {
		t.Fatal("matching event and severity should be delivered")
	}
	if notificationRouteMatches(route, domain.Notification{Type: "build.preview_ready", Severity: "critical"}) {
		t.Fatal("unmatched event should not be delivered")
	}
	if notificationRouteMatches(route, domain.Notification{Type: "build.failed", Severity: "info"}) {
		t.Fatal("unmatched severity should not be delivered")
	}
}

func TestDingTalkPayloadAndSignatureAvoidSecrets(t *testing.T) {
	notification := domain.Notification{Title: "构建失败", Message: "Runner exited", BuildID: "build-1", ProductID: "lsap"}
	payload, err := notificationRoutePayload(domain.NotificationRoute{Kind: "dingtalk"}, notification)
	if err != nil {
		t.Fatal(err)
	}
	body := payload.(map[string]any)
	if body["msgtype"] != "markdown" {
		t.Fatalf("unexpected DingTalk payload: %#v", body)
	}
	endpoint, err := signedDingTalkEndpoint("https://oapi.dingtalk.com/robot/send?access_token=opaque", "signing-secret", time.Unix(1_700_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Query().Get("timestamp") == "" || parsed.Query().Get("sign") == "" {
		t.Fatalf("missing DingTalk signature query: %q", endpoint)
	}
	if parsed.Query().Get("sign") == "signing-secret" {
		t.Fatal("DingTalk signature must not expose the signing secret")
	}
}
