package api

import (
	"context"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func seedSecretRef(t *testing.T, st store.Store, id, ref, status string) {
	t.Helper()
	now := time.Now().UTC()
	if err := st.CreateSecretReference(domain.SecretReference{
		ID:        id,
		Name:      id,
		SecretRef: ref,
		Status:    status,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func seedQueuedDelivery(t *testing.T, st store.Store, id string, route domain.NotificationRoute, notification domain.Notification) domain.NotificationDelivery {
	t.Helper()
	created := time.Now().UTC().Add(-2 * time.Second)
	delivery := domain.NotificationDelivery{
		ID:             id,
		NotificationID: notification.ID,
		BuildID:        notification.BuildID,
		RouteID:        route.ID,
		RouteName:      route.Name,
		Kind:           route.Kind,
		Status:         "queued",
		CreatedAt:      created,
		UpdatedAt:      created,
	}
	if err := st.CreateNotificationDelivery(delivery); err != nil {
		t.Fatal(err)
	}
	return delivery
}

func assertDeliveryFailed(t *testing.T, st store.Store, id string, before time.Time, wantErrSubstr string) {
	t.Helper()
	got, err := st.ReadNotificationDelivery(id)
	if err != nil {
		t.Fatalf("read delivery %s: %v", id, err)
	}
	if got.Status != "failed" {
		t.Fatalf("expected delivery %s status=failed, got %q (error=%q)", id, got.Status, got.Error)
	}
	if strings.TrimSpace(got.Error) == "" {
		t.Fatalf("expected non-empty error summary on failed delivery %s", id)
	}
	if wantErrSubstr != "" && !strings.Contains(strings.ToLower(got.Error), strings.ToLower(wantErrSubstr)) {
		t.Fatalf("expected delivery %s error to contain %q, got %q", id, wantErrSubstr, got.Error)
	}
	if got.Attempt != 1 {
		t.Fatalf("expected delivery %s attempt=1, got %d", id, got.Attempt)
	}
	if got.LastAttemptAt == nil {
		t.Fatalf("expected delivery %s lastAttemptAt to be set", id)
	}
	if !got.UpdatedAt.After(before) {
		t.Fatalf("expected delivery %s updatedAt (%s) to advance after %s", id, got.UpdatedAt, before)
	}
}

func TestDispatchNotificationRouteNeverLeavesDeliveryStuckQueued(t *testing.T) {
	notification := domain.Notification{
		ID:        "ntf-dispatch-test",
		Type:      "build.failed",
		Severity:  "error",
		Title:     "Build failed",
		Message:   "Runner exited with code 1",
		BuildID:   "build-1",
		ProductID: "lsap",
		CreatedAt: time.Now().UTC(),
	}

	t.Run("endpoint_secret_governance_failure", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-disabled", "secret:notify/ep-disabled", "disabled")
		route := domain.NotificationRoute{
			ID:                "route-ep-gov",
			Name:              "Webhook",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-disabled",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-ep-gov", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver: func(ref string) (string, error) { return "https://example.test/hook", nil },
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "disabled")
	})

	t.Run("signing_secret_governance_failure", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		seedSecretRef(t, st, "sr-sign-disabled", "secret:notify/sign-disabled", "disabled")
		route := domain.NotificationRoute{
			ID:                "route-sign-gov",
			Name:              "DingTalk",
			Kind:              "dingtalk",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
			SigningSecretRef:  "secret:notify/sign-disabled",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-sign-gov", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver: func(ref string) (string, error) { return "https://example.test/hook", nil },
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "disabled")
	})

	t.Run("secret_resolver_unavailable", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		route := domain.NotificationRoute{
			ID:                "route-no-resolver",
			Name:              "Webhook",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-no-resolver", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{})

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "resolver")
	})

	t.Run("endpoint_secret_resolve_failure", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		route := domain.NotificationRoute{
			ID:                "route-ep-resolve",
			Name:              "Webhook",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-ep-resolve", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver: func(ref string) (string, error) {
				return "", errors.New("vault connection refused")
			},
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "vault connection refused")
	})

	t.Run("payload_creation_failure", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		route := domain.NotificationRoute{
			ID:                "route-payload-err",
			Name:              "Webhook",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-payload-err", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver: func(ref string) (string, error) { return "https://example.test/hook", nil },
		})

		orig := notificationPayloadBuilder
		notificationPayloadBuilder = func(domain.NotificationRoute, domain.Notification) (any, error) {
			return nil, errors.New("payload template render failed")
		}
		t.Cleanup(func() { notificationPayloadBuilder = orig })

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "payload template render failed")
	})

	t.Run("payload_json_marshal_failure", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		route := domain.NotificationRoute{
			ID:                "route-marshal-err",
			Name:              "Webhook",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-marshal-err", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver: func(ref string) (string, error) { return "https://example.test/hook", nil },
		})

		orig := notificationPayloadBuilder
		notificationPayloadBuilder = func(domain.NotificationRoute, domain.Notification) (any, error) {
			return map[string]any{"bad": make(chan int)}, nil
		}
		t.Cleanup(func() { notificationPayloadBuilder = orig })

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "json")
	})

	t.Run("signing_secret_resolve_failure", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		seedSecretRef(t, st, "sr-sign-ok", "secret:notify/sign-ok", "enabled")
		route := domain.NotificationRoute{
			ID:                "route-sign-resolve",
			Name:              "DingTalk",
			Kind:              "dingtalk",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
			SigningSecretRef:  "secret:notify/sign-ok",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-sign-resolve", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver: func(ref string) (string, error) {
				if ref == "secret:notify/sign-ok" {
					return "", errors.New("signing key missing")
				}
				return "https://oapi.dingtalk.com/robot/send?access_token=abc", nil
			},
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "signing key missing")
	})

	t.Run("signed_dingtalk_endpoint_invalid", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		seedSecretRef(t, st, "sr-sign-ok", "secret:notify/sign-ok", "enabled")
		route := domain.NotificationRoute{
			ID:                "route-dingtalk-bad-url",
			Name:              "DingTalk",
			Kind:              "dingtalk",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
			SigningSecretRef:  "secret:notify/sign-ok",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-dingtalk-bad-url", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver: func(ref string) (string, error) {
				if ref == "secret:notify/sign-ok" {
					return "SEC-secret", nil
				}
				return "ftp://invalid-scheme.example.test/hook", nil
			},
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "HTTP(S) URL")
	})

	t.Run("http_delivery_failure", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer downstream.Close()

		route := domain.NotificationRoute{
			ID:                "route-http-502",
			Name:              "Webhook",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-http-502", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver:                   func(ref string) (string, error) { return downstream.URL, nil },
			NotificationAllowPrivateNetworks: true,
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "502")
		got, err := st.ReadNotificationDelivery(delivery.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.HTTPStatus != http.StatusBadGateway {
			t.Fatalf("expected HTTPStatus=502, got %d", got.HTTPStatus)
		}
	})

	t.Run("http_delivery_success", func(t *testing.T) {
		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-ep-ok", "secret:notify/ep-ok", "enabled")
		downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer downstream.Close()

		route := domain.NotificationRoute{
			ID:                "route-http-200",
			Name:              "Webhook",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/ep-ok",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-http-200", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver:                   func(ref string) (string, error) { return downstream.URL, nil },
			NotificationAllowPrivateNetworks: true,
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		got, err := st.ReadNotificationDelivery(delivery.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != "sent" || got.HTTPStatus != http.StatusOK || got.DeliveredAt == nil || got.Error != "" {
			t.Fatalf("unexpected sent delivery state: %#v", got)
		}
	})
}

type failingDeleteArtifactStore struct {
	*artifact.Store
	failUploadIDs map[string]error
}

func (f *failingDeleteArtifactStore) DeleteUploadRecord(record domain.UploadRecord) error {
	if err, ok := f.failUploadIDs[record.ID]; ok {
		return err
	}
	return f.Store.DeleteUploadRecord(record)
}

func saveTestUploadRecord(t *testing.T, art *artifact.Store, st store.Store, name string, mutate func(*domain.UploadRecord)) domain.UploadRecord {
	t.Helper()
	tmp, err := os.CreateTemp(t.TempDir(), "upload-*")
	if err != nil {
		t.Fatal(err)
	}
	defer tmp.Close()
	if _, err := tmp.WriteString("artifact-bytes-" + name); err != nil {
		t.Fatal(err)
	}
	if _, err := tmp.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	rec, err := art.SaveUpload(tmp, &multipart.FileHeader{Filename: name})
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(&rec)
	}
	if err := st.SaveUploadRecord(rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestPruneExpiredUploadsRulesAndZeroOrphanGuarantee(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.NewJSONStore(dataDir, "")
	if err != nil {
		t.Fatal(err)
	}
	artStore, err := artifact.NewStore(config.Config{DataDir: dataDir, APIBaseURL: "http://api.test", ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	past := now.Add(-2 * time.Hour)
	future := now.Add(48 * time.Hour)

	activeRec := saveTestUploadRecord(t, artStore, st, "active.tar.gz", func(r *domain.UploadRecord) {
		r.RetentionDays = 7
		r.ExpiresAt = &future
	})
	permanentRec := saveTestUploadRecord(t, artStore, st, "permanent.tar.gz", func(r *domain.UploadRecord) {
		r.RetentionDays = 0
		r.ExpiresAt = &past // Even with a past timestamp, RetentionDays == 0 must never be pruned.
	})
	noExpiryRec := saveTestUploadRecord(t, artStore, st, "no-expiry.tar.gz", func(r *domain.UploadRecord) {
		r.RetentionDays = 7
		r.ExpiresAt = nil
	})
	holdFlagRec := saveTestUploadRecord(t, artStore, st, "hold-flag.tar.gz", func(r *domain.UploadRecord) {
		r.RetentionDays = 7
		r.ExpiresAt = &past
		r.RetentionHold = true
	})
	heldByReleaseRec := saveTestUploadRecord(t, artStore, st, "held-release.tar.gz", func(r *domain.UploadRecord) {
		r.RetentionDays = 7
		r.ExpiresAt = &past
		r.HeldByReleaseIDs = []string{"rel-1"}
	})
	heldByBuildRec := saveTestUploadRecord(t, artStore, st, "held-build.tar.gz", func(r *domain.UploadRecord) {
		r.RetentionDays = 7
		r.ExpiresAt = &past
		r.HeldByBuildIDs = []string{"build-1"}
	})
	storageFailRec := saveTestUploadRecord(t, artStore, st, "storage-fail.tar.gz", func(r *domain.UploadRecord) {
		r.RetentionDays = 7
		r.ExpiresAt = &past
	})
	expiredRec := saveTestUploadRecord(t, artStore, st, "expired.tar.gz", func(r *domain.UploadRecord) {
		r.RetentionDays = 7
		r.ExpiresAt = &past
		r.BuildID = "build-expired"
	})

	wrappedArtifacts := &failingDeleteArtifactStore{
		Store: artStore,
		failUploadIDs: map[string]error{
			storageFailRec.ID: errors.New("S3 Object Lock compliance retention active"),
		},
	}
	srv := NewServer(st, nil, wrappedArtifacts)

	pruned, err := srv.PruneExpiredUploads(now, 100)
	if err == nil {
		t.Fatal("expected error returned for storage deletion failure on storageFailRec")
	}
	if !strings.Contains(err.Error(), "Object Lock") {
		t.Fatalf("expected Object Lock error in returned error, got: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected exactly 1 pruned upload (expiredRec), got %d", pruned)
	}

	// Expired unprotected record: both physical file/dir AND DB metadata must be removed.
	if _, err := st.ReadUpload(expiredRec.ID); err == nil {
		t.Fatalf("expected expired upload %s DB record to be deleted", expiredRec.ID)
	}
	expiredFile := filepath.Join(dataDir, filepath.FromSlash(expiredRec.Location.ObjectKey))
	if _, err := os.Stat(expiredFile); !os.IsNotExist(err) {
		t.Fatalf("expected expired upload file %s to be deleted, stat err=%v", expiredFile, err)
	}
	if _, err := os.Stat(filepath.Dir(expiredFile)); !os.IsNotExist(err) {
		t.Fatalf("expected empty expired upload dir to be deleted, stat err=%v", err)
	}

	// Audit event must be recorded for expiredRec and NOT for storageFailRec.
	events, err := st.ListAuditEvents(domain.AuditEventFilter{Action: "upload.prune"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 upload.prune audit event, got %d: %#v", len(events), events)
	}
	ev := events[0]
	if ev.ResourceType != "upload" || ev.ResourceID != expiredRec.ID || ev.ActorID != "system" || ev.ActorRole != "system" {
		t.Fatalf("unexpected upload.prune audit event: %#v", ev)
	}

	// All protected, active, permanent, nil-expiry, and storage-failed uploads MUST remain in DB and on disk.
	preserved := []domain.UploadRecord{
		activeRec,
		permanentRec,
		noExpiryRec,
		holdFlagRec,
		heldByReleaseRec,
		heldByBuildRec,
		storageFailRec,
	}
	for _, rec := range preserved {
		if _, err := st.ReadUpload(rec.ID); err != nil {
			t.Errorf("expected upload %s (%s) DB record to remain, got err=%v", rec.ID, rec.FileName, err)
		}
		diskPath := filepath.Join(dataDir, filepath.FromSlash(rec.Location.ObjectKey))
		if _, err := os.Stat(diskPath); err != nil {
			t.Errorf("expected upload %s (%s) bytes to remain at %s, got err=%v", rec.ID, rec.FileName, diskPath, err)
		}
	}
}

func TestPruneExpiredUploadsRespectsBatchLimit(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.NewJSONStore(dataDir, "")
	if err != nil {
		t.Fatal(err)
	}
	artStore, err := artifact.NewStore(config.Config{DataDir: dataDir, APIBaseURL: "http://api.test", ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	past := now.Add(-1 * time.Hour)

	for _, name := range []string{"exp1.bin", "exp2.bin", "exp3.bin"} {
		saveTestUploadRecord(t, artStore, st, name, func(r *domain.UploadRecord) {
			r.RetentionDays = 7
			r.ExpiresAt = &past
		})
	}

	srv := NewServer(st, nil, artStore)
	pruned, err := srv.PruneExpiredUploads(now, 2)
	if err != nil {
		t.Fatal(err)
	}
	if pruned != 2 {
		t.Fatalf("expected batch limit 2 to prune 2 uploads, got %d", pruned)
	}
	remaining, err := st.ListUploads()
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 {
		t.Fatalf("expected 1 upload remaining after batch=2, got %d", len(remaining))
	}
}

func TestPrunerLoopsExitCleanlyOnContextCancel(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.NewJSONStore(dataDir, "")
	if err != nil {
		t.Fatal(err)
	}
	artStore, err := artifact.NewStore(config.Config{DataDir: dataDir, APIBaseURL: "http://api.test", ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}

	old := time.Now().UTC().Add(-48 * time.Hour)
	if err := st.SaveAuthSession(domain.AuthSession{
		ID:        "sess-loop-expired",
		Subject:   "user1",
		Role:      "viewer",
		IssuedAt:  old.Add(-time.Hour),
		ExpiresAt: old,
	}); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(st, nil, artStore)

	ctx, cancel := context.WithCancel(context.Background())
	sessionDone := make(chan struct{})
	uploadDone := make(chan struct{})
	go func() {
		srv.RunAuthSessionPruner(ctx, 50*time.Millisecond, 24*time.Hour)
		close(sessionDone)
	}()
	go func() {
		srv.RunUploadPruner(ctx, 50*time.Millisecond, 10)
		close(uploadDone)
	}()

	time.Sleep(80 * time.Millisecond)
	cancel()

	select {
	case <-sessionDone:
	case <-time.After(2 * time.Second):
		t.Fatal("RunAuthSessionPruner did not exit on context cancel")
	}
	select {
	case <-uploadDone:
	case <-time.After(2 * time.Second):
		t.Fatal("RunUploadPruner did not exit on context cancel")
	}

	if _, err := st.ReadAuthSession("sess-loop-expired"); err == nil {
		t.Fatal("expected RunAuthSessionPruner to prune expired session before exit")
	}
}
