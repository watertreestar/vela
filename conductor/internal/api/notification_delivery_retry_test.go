package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

func TestNotificationRetryPreservesReleaseAtMostOnceBoundary(t *testing.T) {
	for _, item := range []struct {
		id, status string
		allowed    bool
	}{
		{"release_ntd_failed", "failed", false},
		{"release_ntd_unknown", "delivery_unknown", false},
		{"ntd_failed", "failed", true},
	} {
		t.Run(item.id, func(t *testing.T) {
			st := releaseTestStore(t)
			sent := make(chan struct{}, 1)
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sent <- struct{}{}; w.WriteHeader(http.StatusNoContent) }))
			defer endpoint.Close()
			now := time.Now().UTC()
			if err := st.CreateSecretReference(domain.SecretReference{ID: "route", Name: "route", SecretRef: "secret:route", Status: "enabled", CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if err := st.WriteNotificationRoutingSettings(domain.NotificationRoutingSettings{Enabled: true, Routes: []domain.NotificationRoute{{ID: "route", Name: "route", Enabled: true, Kind: "webhook", EndpointSecretRef: "secret:route"}}}); err != nil {
				t.Fatal(err)
			}
			if err := st.SaveNotification(domain.Notification{ID: "notice", CreatedAt: now, Type: "build.failed", Severity: "error", Title: "Build failed"}); err != nil {
				t.Fatal(err)
			}
			if err := st.CreateNotificationDelivery(domain.NotificationDelivery{ID: item.id, NotificationID: "notice", RouteID: "route", Status: item.status, Attempt: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			s := NewServerWithOptions(st, nil, nil, ServerOptions{
				SecretResolver:                   func(string) (string, error) { return endpoint.URL, nil },
				NotificationAllowPrivateNetworks: true,
			})
			response := doRequest(t, s.Routes(), http.MethodPost, "/api/notification-deliveries/"+item.id+"/retry", `{}`)
			if item.allowed {
				assertStatus(t, response, http.StatusAccepted)
				select {
				case <-sent:
				case <-time.After(5 * time.Second):
					t.Fatal("ordinary failed delivery was not retried")
				}
				deadline := time.Now().Add(5 * time.Second)
				for {
					current, err := st.ReadNotificationDelivery(item.id)
					if err != nil {
						t.Fatal(err)
					}
					if current.Status == "sent" {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("ordinary retry did not persist result: %+v", current)
					}
					time.Sleep(time.Millisecond)
				}
			} else {
				assertStatus(t, response, http.StatusConflict)
				if !strings.Contains(response.Body.String(), "NOTIFICATION_DELIVERY_NOT_RETRYABLE") {
					t.Fatalf("unexpected rejection: %s", response.Body.String())
				}
				current, err := st.ReadNotificationDelivery(item.id)
				if err != nil || current.Status != item.status || current.Attempt != 1 {
					t.Fatalf("release attempt mutated: %+v %v", current, err)
				}
			}
		})
	}
}
