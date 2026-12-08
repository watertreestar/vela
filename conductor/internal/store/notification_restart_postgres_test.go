package store

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"vela/conductor/internal/domain"
)

// Run seed, restart the isolated PostgreSQL process, then run verify using the
// same explicit schema. This supplements connection reopen tests with a real
// service restart; it is never enabled by the ordinary test database URL alone.
func TestPostgresInboxProcessRestart(t *testing.T) {
	phase, schema := os.Getenv("VELA_INBOX_RESTART_PHASE"), os.Getenv("VELA_INBOX_RESTART_SCHEMA")
	if phase == "" {
		t.Skip("explicit seed/verify phases required around an isolated PostgreSQL restart")
	}
	if (phase != "seed" && phase != "verify") || !strings.HasPrefix(schema, "vela_inbox_restart_") {
		t.Fatal("invalid isolated restart test arguments")
	}
	config, err := pgx.ParseConfig(os.Getenv("VELA_TEST_POSTGRES_URL"))
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = admin.Close() })
	if phase == "seed" {
		if _, err := admin.Exec(`create schema ` + pgx.Identifier{schema}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	config.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = db.Close() })
	st := &PostgresStore{db: db}
	if err := st.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	alice := domain.NotificationReader{Key: "oidc:issuer-a", Role: "viewer"}
	bob := domain.NotificationReader{Key: "oidc:issuer-b", Role: "viewer"}
	if phase == "seed" {
		for _, id := range []string{"personal", "legacy", "unread"} {
			n := inboxNotice(id, "build.failed")
			if id == "legacy" {
				stamp := time.Now().UTC().Add(-180 * 24 * time.Hour)
				n.ReadAt = &stamp
			}
			if err := st.SaveNotification(n); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := st.MarkNotificationRead("personal", alice); err != nil {
			t.Fatal(err)
		}
		if n, err := st.PruneReadNotificationsBefore(time.Now().UTC().Add(time.Hour)); err != nil || n != 1 {
			t.Fatal(n, err)
		}
	} else {
		for _, test := range []struct {
			reader       domain.NotificationReader
			read, unread int
		}{{alice, 2, 1}, {bob, 1, 2}} {
			for status, want := range map[string]int{"read": test.read, "unread": test.unread} {
				got := inboxList(t, st, test.reader, status)
				if len(got) != want {
					t.Fatalf("%s %s: got %d want %d", test.reader.Key, status, len(got), want)
				}
			}
		}
		stats, err := st.NotificationStorageStats()
		if err != nil || stats.Notifications != 3 || stats.Tombstones != 1 || stats.Details != 0 {
			t.Fatal(stats, err)
		}
	}
	t.Log(fmt.Sprintf("isolated PostgreSQL process restart phase=%s verified", phase))
}
