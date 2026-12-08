package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"vela/conductor/internal/domain"
)

func TestReleaseDeliveryStatusCopyIsChinese(t *testing.T) {
	for status, want := range map[string]string{"delivery_unknown": "投递结果待确认", "failed": "投递失败", "sending": "投递中", "pending": "待投递"} {
		if got := releaseDeliveryStatusLabel(status); got != want {
			t.Errorf("%s: got %q, want %q", status, got, want)
		}
	}
}

func TestNotificationCopyRedactionThroughWriters(t *testing.T) {
	cases := []struct {
		name, text string
		secrets    []string
	}{
		{"json", `ERR_JSON {"token":"synthetic-json-token","password":"synthetic json password","api_key":"synthetic-json-key","code":"ERR_KEEP"}`, []string{"synthetic-json-token", "synthetic json password", "synthetic-json-key"}},
		{"quoted", `ERR_QUOTED password="synthetic spaced password" secret='synthetic spaced secret' token="escaped \"synthetic token\" tail"`, []string{"synthetic spaced password", "synthetic spaced secret", "synthetic token", "tail"}},
		{"bearer", `ERR_BEARER Authorization: Bearer synthetic-bearer; {"authorization":"Bearer synthetic-json-bearer","code":"ERR_KEEP"}`, []string{"synthetic-bearer", "synthetic-json-bearer"}},
		{"escaped-bearer", `ERR {"password":"Bearer prefix\"tail-secret","code":"ERR_KEEP"}`, []string{"prefix", "tail-secret"}},
		{"single-quoted", `ERR password='Bearer prefix\'tail-secret' code=ERR_KEEP`, []string{"prefix", "tail-secret"}},
		{"url", `ERR_URL {"url":"https://synthetic-user:synthetic-pass@store.invalid/a?access_token=synthetic-url-token&password=synthetic-url-password&api_key=synthetic-url-key&authorization=synthetic-url-auth&trace=42","code":"ERR_KEEP"}`, []string{"synthetic-user", "synthetic-pass", "synthetic-url-token", "synthetic-url-password", "synthetic-url-key", "synthetic-url-auth"}},
	}
	for _, tc := range cases {
		for _, writer := range []string{"build", "storage"} {
			t.Run(tc.name+"/"+writer, func(t *testing.T) {
				st, _ := newTestServerStore(t)
				srv := NewServerWithAuth(st, nil, nil, AuthConfig{})
				text := tc.text + " ERR_CONTEXT version=1.2.3"
				if writer == "build" {
					srv.recordBuildNotification("build.failed", "critical", text, buildNotificationMessage(domain.Build{ID: "b", Version: "1.2.3"}, text), domain.Build{ID: "b", Version: "1.2.3"}, map[string]string{"error": text, "context": text})
				} else {
					srv.recordStorageNotification("read", "artifact", "p", text, text, errors.New(text))
				}
				notices, err := st.ListNotifications(domain.NotificationFilter{})
				if err != nil || len(notices) != 1 {
					t.Fatalf("notifications: %v, %v", notices, err)
				}
				n := notices[0]
				fields := map[string]string{"title": n.Title, "message": n.Message, "metadata.error": n.Metadata["error"]}
				if writer == "build" {
					fields["metadata.context"] = n.Metadata["context"]
				}
				for field, value := range fields {
					// Positive checks prove the writer actually persisted this payload.
					if !strings.Contains(value, strings.Fields(tc.text)[0]) || !strings.Contains(value, "ERR_CONTEXT") || !strings.Contains(value, "1.2.3") {
						t.Errorf("%s lost context: %s", field, value)
					}
					for _, secret := range tc.secrets {
						if !strings.Contains(text, secret) {
							t.Fatalf("invalid secret fixture: %s", secret)
						}
						if strings.Contains(value, secret) {
							t.Errorf("%s leaked %q: %s", field, secret, value)
						}
					}
					if tc.name == "url" && !strings.Contains(value, "trace=42") {
						t.Errorf("%s lost safe query context: %s", field, value)
					}
					if (tc.name == "json" || tc.name == "bearer" || tc.name == "url") && !strings.Contains(value, "ERR_KEEP") {
						t.Errorf("%s lost trailing error code: %s", field, value)
					}
				}
				raw, err := json.Marshal(n)
				if err != nil {
					t.Fatal(err)
				}
				for _, secret := range tc.secrets {
					if strings.Contains(string(raw), secret) {
						t.Errorf("persisted notification leaked %q", secret)
					}
				}
			})
		}
	}
}
