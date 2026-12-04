package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// The same consumer-visible contract runs against an isolated real PostgreSQL
// schema when VELA_TEST_POSTGRES_URL is supplied; no service is started by tests.
func TestPostgresComponentDeliveryLedger(t *testing.T) {
	databaseURL := os.Getenv("VELA_TEST_POSTGRES_URL")
	if databaseURL == "" {
		t.Skip("set VELA_TEST_POSTGRES_URL to run PostgreSQL persistence integration tests")
	}
	config, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = admin.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := admin.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	runComponentStoreTests(t, func(t *testing.T) componentStoreFixture {
		schema := fmt.Sprintf("vela_components_%d", time.Now().UnixNano())
		if _, err := admin.Exec(`create schema ` + schema); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := admin.Exec(`drop schema ` + schema + ` cascade`); err != nil {
				t.Error(err)
			}
		})
		scoped := config.Copy()
		scoped.RuntimeParams["search_path"] = schema
		open := func() Store {
			db := stdlib.OpenDB(*scoped)
			t.Cleanup(func() { _ = db.Close() })
			st := &PostgresStore{db: db}
			if err := st.migrate(context.Background()); err != nil {
				t.Fatal(err)
			}
			return st
		}
		st := open().(*PostgresStore)
		return componentStoreFixture{
			store: st, restart: open,
			seedLegacy: func(raw []byte) {
				if _, err := st.db.Exec(`insert into system_settings (key,payload,updated_at) values ('component-versions-v1',$1::jsonb,$2)`, string(raw), componentTestTime); err != nil {
					t.Fatal(err)
				}
			},
			readLegacy: func() []byte {
				var raw json.RawMessage
				var updatedAt time.Time
				if err := st.db.QueryRow(`select payload,updated_at from system_settings where key='component-versions-v1'`).Scan(&raw, &updatedAt); err != nil {
					t.Fatal(err)
				}
				if !updatedAt.Equal(componentTestTime) {
					t.Fatal("historical catalog document timestamp was changed")
				}
				return raw
			},
		}
	})
}
