package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresGitLabHubLedger(t *testing.T) {
	url := os.Getenv("VELA_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("set VELA_TEST_POSTGRES_URL to run PostgreSQL hub persistence tests")
	}
	config, err := pgx.ParseConfig(url)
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
	runGitLabHubStoreTests(t, func(t *testing.T) hubStoreFixture {
		schema := fmt.Sprintf("vela_gitlab_hub_%d", time.Now().UnixNano())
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
		open := func() hubTestStore {
			db := stdlib.OpenDB(*scoped)
			t.Cleanup(func() { _ = db.Close() })
			st := &PostgresStore{db: db}
			if err := st.migrate(context.Background()); err != nil {
				t.Fatal(err)
			}
			return st
		}
		return hubStoreFixture{store: open(), reopen: open}
	})
}
