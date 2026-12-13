package api

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func TestReleaseNotificationOutboxRecoversOnceAcrossConcurrentSweeps(t *testing.T) {
	st := releaseTestStore(t)
	var sends atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sends.Add(1); w.WriteHeader(http.StatusNoContent) }))
	defer endpoint.Close()
	now := time.Now().UTC()
	if err := st.CreateSecretReference(domain.SecretReference{ID: "route-ref", Name: "route", SecretRef: "secret:route", Status: "enabled", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteNotificationRoutingSettings(domain.NotificationRoutingSettings{Enabled: true, Routes: []domain.NotificationRoute{{ID: "route", Name: "route", Enabled: true, Kind: "webhook", EndpointSecretRef: "secret:route", EventTypes: []string{"product_release.published"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseTransaction(func(tx *store.ReleaseTransaction) error {
		tx.Notifications = append(tx.Notifications, domain.Notification{ID: "published", CreatedAt: now, Type: "product_release.published", Severity: "info", Title: "Published"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// No API callback ran after the committed release notification. A recovery
	// sweep must consume the persisted intent, not create a duplicate intent.
	s := NewServerWithOptions(st, nil, nil, ServerOptions{
		SecretResolver:                   func(string) (string, error) { return endpoint.URL, nil },
		NotificationAllowPrivateNetworks: true,
	})
	var wg sync.WaitGroup
	wg.Add(2)
	for range 2 {
		go func() {
			defer wg.Done()
			if err := s.ReconcileProductReleaseNotifications(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if err := s.ReconcileProductReleaseNotifications(); err != nil {
		t.Fatal(err)
	}
	if sends.Load() != 1 {
		t.Fatalf("recovery duplicated external send: %d", sends.Load())
	}
	deliveries, err := st.ListNotificationDeliveries(domain.NotificationDeliveryFilter{NotificationID: "published"})
	if err != nil || len(deliveries) != 1 || deliveries[0].Status != "sent" || deliveries[0].Attempt != 1 {
		t.Fatalf("nonunique routed delivery: %+v %v", deliveries, err)
	}
}

func TestReleaseNotificationAbandonedClaimIsVisibleAndNeverResent(t *testing.T) {
	st := releaseTestStore(t)
	now := time.Now().UTC()
	route := domain.NotificationRoute{ID: "route", Name: "route", Enabled: true, Kind: "webhook", EndpointSecretRef: "secret:route"}
	if err := st.WriteNotificationRoutingSettings(domain.NotificationRoutingSettings{Enabled: true, Routes: []domain.NotificationRoute{route}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseTransaction(func(tx *store.ReleaseTransaction) error {
		tx.Notifications = append(tx.Notifications, domain.Notification{ID: "published", CreatedAt: now, Type: "product_release.published", Severity: "info"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseTransaction(func(tx *store.ReleaseTransaction) error {
		tx.Outbox[0].Status = "sending"
		tx.Outbox[0].UpdatedAt = now.Add(-2 * time.Minute)
		tx.Deliveries[0].Status = "sending"
		tx.Deliveries[0].Attempt = 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s := NewServer(st, nil, nil)
	s.secretResolver = func(string) (string, error) { t.Fatal("uncertain sends must not be retried"); return "", nil }
	for range 2 {
		if err := s.ReconcileProductReleaseNotifications(); err != nil {
			t.Fatal(err)
		}
	}
	deliveries, err := st.ListNotificationDeliveries(domain.NotificationDeliveryFilter{NotificationID: "published"})
	if err != nil || len(deliveries) != 1 || deliveries[0].Status != "delivery_unknown" {
		t.Fatalf("uncertain state lost: %+v %v", deliveries, err)
	}
	notifications, err := st.ListNotifications(domain.NotificationFilter{})
	if err != nil {
		t.Fatal(err)
	}
	failureCount := 0
	for _, n := range notifications {
		if n.Type == "product_release.notification_delivery_failed" {
			failureCount++
		}
	}
	if failureCount != 1 {
		t.Fatalf("unknown result not recorded exactly once: %d", failureCount)
	}
}
