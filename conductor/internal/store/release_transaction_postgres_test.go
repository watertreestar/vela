package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"vela/conductor/internal/domain"
)

func TestPostgresReleaseTransactionRollbackCASAndOutbox(t *testing.T) {
	url := os.Getenv("VELA_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("set VELA_TEST_POSTGRES_URL for isolated PostgreSQL release ledger tests")
	}
	config, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = admin.Close() })
	schema := fmt.Sprintf("vela_release_%d", time.Now().UnixNano())
	if _, err := admin.Exec(`create schema ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(`drop schema ` + schema + ` cascade`); err != nil {
			t.Error(err)
		}
	})
	config.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = db.Close() })
	st := &PostgresStore{db: db}
	if err := st.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	release := sampleProductRelease("release", "1.0.0", "beta", now)
	if err := st.CreateProductRelease(release); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveUploadRecord(domain.UploadRecord{ID: "source", FileName: "source", URI: "local://source", SHA256: "sha", RetentionDays: 30, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	err = st.ReleaseTransaction(func(tx *ReleaseTransaction) error {
		r, err := tx.Release(release.ID)
		if err != nil {
			return err
		}
		r.ReleaseStatus = domain.ReleaseStatusPublished
		tx.Pointers = append(tx.Pointers, domain.ChannelPointer{ProductID: release.ProductID, Target: "linux", Channel: "beta", CurrentProductReleaseID: r.ID, CurrentBuildID: "final", CurrentVersion: r.Version, UploadID: "source", SHA256: "sha"})
		if err := tx.Hold([]string{"source"}, r.ID, "", true); err != nil {
			return err
		}
		return errors.New("abort")
	})
	if err == nil {
		t.Fatal("expected abort")
	}
	u, err := st.ReadUpload("source")
	if err != nil || u.RetentionHold {
		t.Fatalf("hold escaped PostgreSQL rollback: %+v %v", u, err)
	}
	pointers, err := st.ListChannelPointers(release.ProductID, "")
	if err != nil || len(pointers) != 0 {
		t.Fatalf("pointer escaped rollback: %+v %v", pointers, err)
	}
	var wg sync.WaitGroup
	for _, block := range []string{"product", "engineering"} {
		wg.Add(1)
		go func(block string) {
			defer wg.Done()
			if err := st.ReleaseTransaction(func(tx *ReleaseTransaction) error {
				r, err := tx.Release(release.ID)
				if err != nil {
					return err
				}
				if block == "product" {
					if r.ProductNotesRevision != 0 {
						return errors.New("product conflict")
					}
					r.ProductNotesRevision++
				} else {
					if r.EngineeringNotesRevision != 0 {
						return errors.New("engineering conflict")
					}
					r.EngineeringNotesRevision++
				}
				tx.Touch(r)
				return nil
			}); err != nil {
				t.Error(err)
			}
		}(block)
	}
	wg.Wait()
	if err := st.WriteNotificationRoutingSettings(domain.NotificationRoutingSettings{Enabled: true, Routes: []domain.NotificationRoute{{ID: "route", Name: "route", Enabled: true, Kind: "webhook", EndpointSecretRef: "secret:route"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseTransaction(func(tx *ReleaseTransaction) error {
		tx.Notifications = append(tx.Notifications, domain.Notification{ID: "notice", CreatedAt: now, Type: "product_release.published", Severity: "info"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := st.ReleaseTransaction(func(*ReleaseTransaction) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	deliveries, err := st.ListNotificationDeliveries(domain.NotificationDeliveryFilter{NotificationID: "notice"})
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("PostgreSQL outbox not idempotent: %+v %v", deliveries, err)
	}
}
