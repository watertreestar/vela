package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"vela/conductor/internal/domain"
)

type inboxFixture struct {
	store     Store
	reopen    func() Store
	setReadAt func(string, string, time.Time)
}

func TestJSONNotificationReaders(t *testing.T) {
	runNotificationReaderTests(t, func(t *testing.T) inboxFixture {
		dir := t.TempDir()
		open := func() Store {
			s, err := NewJSONStore(dir, "")
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		st := open().(*JSONStore)
		return inboxFixture{store: st, reopen: open, setReadAt: func(id, key string, at time.Time) {
			st.mu.Lock()
			defer st.mu.Unlock()
			states, err := st.readNotificationReaderStatesLocked()
			if err != nil {
				t.Fatal(err)
			}
			states[id][key] = notificationReadState{ReadAt: &at}
			if err := writeJSONAtomic(st.notificationReaderStatesPath(), states); err != nil {
				t.Fatal(err)
			}
		}}
	})
}

func TestPostgresNotificationReaders(t *testing.T) {
	databaseURL := os.Getenv("VELA_TEST_POSTGRES_URL")
	if databaseURL == "" {
		t.Skip("set VELA_TEST_POSTGRES_URL for isolated PostgreSQL inbox tests")
	}
	config, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = admin.Close() })
	runNotificationReaderTests(t, func(t *testing.T) inboxFixture {
		schema := fmt.Sprintf("vela_inbox_%d", time.Now().UnixNano())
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
		return inboxFixture{store: st, reopen: open, setReadAt: func(id, key string, at time.Time) {
			if _, err := st.db.Exec(`update notification_reader_states set read_at=$3 where notification_id=$1 and reader_key=$2`, id, key, at); err != nil {
				t.Fatal(err)
			}
		}}
	})
}

func runNotificationReaderTests(t *testing.T, create func(*testing.T) inboxFixture) {
	alice := domain.NotificationReader{Key: "local:alice", Role: "viewer"}
	bob := domain.NotificationReader{Key: "local:bob", Role: "viewer"}
	t.Run("isolation-idempotence-concurrency-restart", func(t *testing.T) {
		f := create(t)
		n := inboxNotice("notice", "build.failed")
		if err := f.store.SaveNotification(n); err != nil {
			t.Fatal(err)
		}
		first, err := f.store.MarkNotificationRead(n.ID, alice)
		if err != nil || first.ReadAt == nil {
			t.Fatalf("mark: %+v %v", first, err)
		}
		var wg sync.WaitGroup
		for i := 0; i < 24; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				reader := alice
				if i%3 == 0 {
					reader = domain.NotificationReader{Key: fmt.Sprintf("token:%d", i), Role: "qa"}
				}
				got, err := f.store.MarkNotificationRead(n.ID, reader)
				if err != nil || got.ReadAt == nil {
					t.Errorf("concurrent mark: %+v %v", got, err)
					return
				}
				if reader == alice && !got.ReadAt.Equal(*first.ReadAt) {
					t.Error("first readAt changed")
				}
				if _, err := f.store.MarkAllNotificationsRead(reader); err != nil {
					t.Error(err)
				}
			}(i)
		}
		wg.Wait()
		st := f.reopen()
		if got := inboxList(t, st, alice, "read"); len(got) != 1 || !got[0].ReadAt.Equal(*first.ReadAt) {
			t.Fatalf("restart lost read: %+v", got)
		}
		if got := inboxList(t, st, bob, "unread"); len(got) != 1 {
			t.Fatalf("other reader changed: %+v", got)
		}
		raw, err := st.ReadNotification(n.ID)
		if err != nil || raw.ReadAt != nil {
			t.Fatal("personal mark mutated legacy notification", err)
		}
		stats, err := st.NotificationStorageStats()
		if err != nil || stats.Notifications != 1 || stats.Details != 9 || stats.Tombstones != 0 || stats.Bytes <= 0 {
			t.Fatalf("stats: %+v %v", stats, err)
		}
	})
	t.Run("legacy-baseline-future-readers-and-migration", func(t *testing.T) {
		f := create(t)
		old := inboxNotice("legacy-read", "build.preview_ready")
		stamp := old.CreatedAt.Add(-100 * 24 * time.Hour)
		old.ReadAt = &stamp
		if err := f.store.SaveNotification(old); err != nil {
			t.Fatal(err)
		}
		if err := f.store.SaveNotification(inboxNotice("legacy-unread", "build.failed")); err != nil {
			t.Fatal(err)
		}
		// Exercise the old schema/array with real legacy rows before re-migration.
		if pg, ok := f.store.(*PostgresStore); ok {
			if _, err := pg.db.Exec(`drop table notification_reader_states`); err != nil {
				t.Fatal(err)
			}
		}
		st := f.reopen()
		for _, reader := range []domain.NotificationReader{alice, bob, {Key: "oidc:future", Role: "admin"}} {
			if got := inboxList(t, st, reader, "read"); len(got) != 1 || got[0].ID != old.ID || !got[0].ReadAt.Equal(stamp) {
				t.Fatalf("legacy read lost: %+v", got)
			}
			if got := inboxList(t, st, reader, "unread"); len(got) != 1 || got[0].ID != "legacy-unread" {
				t.Fatalf("legacy unread changed: %+v", got)
			}
		}
		if count, err := st.PruneReadNotificationsBefore(time.Now().UTC()); err != nil || count != 0 {
			t.Fatalf("legacy baseline pruned: %d %v", count, err)
		}
		st = f.reopen()
		got, err := st.ReadNotification(old.ID)
		before, _ := json.Marshal(old)
		after, _ := json.Marshal(got)
		if err != nil || string(before) != string(after) {
			t.Fatalf("migration changed body: %s %s %v", before, after, err)
		}
		if got := inboxList(t, st, domain.NotificationReader{Key: "future:unknown", Role: "viewer"}, "read"); len(got) != 1 {
			t.Fatal("future reader lost baseline")
		}
	})
	t.Run("retention-boundary-tombstone-retry-restart", func(t *testing.T) {
		f := create(t)
		for _, id := range []string{"expired", "boundary", "recent", "long-unread"} {
			n := inboxNotice(id, "build.failed")
			n.CreatedAt = n.CreatedAt.Add(-365 * 24 * time.Hour)
			if err := f.store.SaveNotification(n); err != nil {
				t.Fatal(err)
			}
			if id != "long-unread" {
				if _, err := f.store.MarkNotificationRead(id, alice); err != nil {
					t.Fatal(err)
				}
			}
		}
		cutoff := time.Now().UTC().Truncate(time.Microsecond).Add(-90 * 24 * time.Hour)
		f.setReadAt("expired", alice.Key, cutoff.Add(-time.Microsecond))
		f.setReadAt("boundary", alice.Key, cutoff)
		f.setReadAt("recent", alice.Key, cutoff.Add(time.Microsecond))
		if n, err := f.store.PruneReadNotificationsBefore(cutoff); err != nil || n != 2 {
			t.Fatalf("prune boundary: %d %v", n, err)
		}
		if n, err := f.store.PruneReadNotificationsBefore(cutoff); err != nil || n != 0 {
			t.Fatalf("repeat prune: %d %v", n, err)
		}
		st := f.reopen()
		if got := inboxList(t, st, alice, "read"); len(got) != 3 {
			t.Fatalf("reads resurrected after restart: %+v", got)
		}
		if got := inboxList(t, st, alice, "unread"); len(got) != 1 {
			t.Fatalf("long unread: %+v", got)
		}
		if got := inboxList(t, st, bob, "unread"); len(got) != 4 {
			t.Fatalf("notification bodies removed: %+v", got)
		}
		marked, err := st.MarkNotificationRead("expired", alice)
		if err != nil || marked.ReadAt == nil || !marked.ReadAt.Equal(compactedNotificationReadAt) {
			t.Fatalf("tombstone replaced: %+v %v", marked, err)
		}
		if changed, err := st.MarkAllNotificationsRead(alice); err != nil || len(changed) != 1 {
			t.Fatalf("mark all resurrected tombstones: %+v %v", changed, err)
		}
		stats, err := st.NotificationStorageStats()
		if err != nil || stats.Tombstones != 2 || stats.Details != 2 || stats.Notifications != 4 {
			t.Fatalf("compaction stats: %+v %v", stats, err)
		}
	})
	t.Run("five-role-visibility-filter-limit-and-mark-all", func(t *testing.T) {
		f := create(t)
		types := []string{"build.scheduler_failed", "build.preview_ready", "build.failed", "gitlab.pipeline.failed", "automation.node.auto", "product_release.published", "product_release.pending_final_approval", "product_release.notification_delivery_failed", "runner.offline", "storage.unavailable", "notification.test", "unknown", "buildx.failed"}
		for i, event := range types {
			n := inboxNotice(fmt.Sprintf("n%02d", i), event)
			n.ResourceType, n.ResourceID = "build", "pretend-public" // never an ACL fallback
			if err := f.store.SaveNotification(n); err != nil {
				t.Fatal(err)
			}
		}
		for _, test := range []struct {
			role    string
			visible int
		}{{"viewer", 6}, {"product", 6}, {"qa", 6}, {"operator", 8}, {"admin", 13}, {"runner", 0}, {"unknown", 0}} {
			reader := domain.NotificationReader{Key: "token:" + test.role, Role: test.role}
			got := inboxList(t, f.store, reader, "unread")
			if len(got) != test.visible {
				t.Fatalf("%s visibility: %+v", test.role, got)
			}
			limited, err := f.store.ListNotifications(domain.NotificationFilter{Reader: &reader, Limit: 1, ReadStatus: "unread", ResourceID: "pretend-public"})
			if err != nil || (test.visible > 0 && len(limited) != 1) {
				t.Fatalf("visibility applied after limit: %+v %v", limited, err)
			}
			count, err := f.store.CountNotifications(domain.NotificationFilter{Reader: &reader, ReadStatus: "unread", Limit: 1})
			if err != nil || count != int64(test.visible) {
				t.Fatalf("count truncated: %d %v", count, err)
			}
			for i, event := range types {
				_, err := f.store.MarkNotificationRead(fmt.Sprintf("n%02d", i), reader)
				if (err == nil) != reader.CanSee(event) {
					t.Fatalf("%s marks %s: %v", test.role, event, err)
				}
			}
			if _, err := f.store.MarkNotificationRead("missing", reader); err == nil {
				t.Error("missing ID accepted")
			}
		}
		reader := domain.NotificationReader{Key: "local:batch", Role: "viewer"}
		changed, err := f.store.MarkAllNotificationsRead(reader)
		if err != nil || len(changed) != 6 {
			t.Fatalf("batch escaped visibility: %+v %v", changed, err)
		}
		reader.Role = "admin"
		if got := inboxList(t, f.store, reader, "unread"); len(got) != 7 {
			t.Fatalf("role change lost identity: %+v", got)
		}
	})
	t.Run("pagination-over-50-with-identical-timestamps", func(t *testing.T) {
		f := create(t)
		stamp := time.Now().UTC().Truncate(time.Microsecond)
		for i := 0; i < 61; i++ {
			n := inboxNotice(fmt.Sprintf("n%03d", i), "build.failed")
			n.CreatedAt = stamp
			if err := f.store.SaveNotification(n); err != nil {
				t.Fatal(err)
			}
		}
		filter := domain.NotificationFilter{Reader: &alice, Limit: 17}
		seen := map[string]bool{}
		for {
			page, err := f.store.ListNotifications(filter)
			if err != nil {
				t.Fatal(err)
			}
			if len(page) == 0 {
				break
			}
			for _, n := range page {
				if seen[n.ID] {
					t.Fatal("duplicate page item", n.ID)
				}
				seen[n.ID] = true
			}
			last := page[len(page)-1]
			filter.Before = &domain.NotificationCursor{CreatedAt: last.CreatedAt, ID: last.ID}
		}
		if len(seen) != 61 {
			t.Fatalf("pagination lost notifications: %d", len(seen))
		}
	})
	t.Run("transaction-rollback", func(t *testing.T) {
		f := create(t)
		pg, ok := f.store.(*PostgresStore)
		if !ok {
			t.Skip("PostgreSQL transaction fault injection; JSON atomic failures covered separately")
		}
		for _, id := range []string{"a", "z"} {
			if err := pg.SaveNotification(inboxNotice(id, "build.failed")); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pg.db.Exec(`create function inbox_abort() returns trigger language plpgsql as $$
 begin if NEW.notification_id = 'z' then raise exception 'injected inbox failure'; end if; return NEW; end $$;
 create trigger inbox_abort before insert or update on notification_reader_states
 for each row execute function inbox_abort()`); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.MarkAllNotificationsRead(alice); err == nil {
			t.Fatal("batch unexpectedly succeeded")
		}
		if got := inboxList(t, pg, alice, "unread"); len(got) != 2 {
			t.Fatal("partial batch committed")
		}
		var count int
		if err := pg.db.QueryRow(`select count(*) from notification_reader_states`).Scan(&count); err != nil || count != 0 {
			t.Fatal("transaction leaked rows", count, err)
		}
		if _, err := pg.db.Exec(`drop trigger inbox_abort on notification_reader_states`); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.MarkAllNotificationsRead(alice); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.db.Exec(`create trigger inbox_abort before update on notification_reader_states for each row execute function inbox_abort()`); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.PruneReadNotificationsBefore(time.Now().UTC().Add(time.Hour)); err == nil {
			t.Fatal("failed compaction reported success")
		}
		stats, err := pg.NotificationStorageStats()
		if err != nil || stats.Details != 2 || stats.Tombstones != 0 {
			t.Fatal("failed compaction partially committed", stats, err)
		}
		if _, err := pg.db.Exec(`drop trigger inbox_abort on notification_reader_states`); err != nil {
			t.Fatal(err)
		}
		if n, err := pg.PruneReadNotificationsBefore(time.Now().UTC().Add(time.Hour)); err != nil || n != 2 {
			t.Fatal("compaction retry failed", n, err)
		}
	})
}

func inboxNotice(id, event string) domain.Notification {
	return domain.Notification{ID: id, Type: event, Severity: "info", Title: "通知", Message: "测试上下文", CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
}

func inboxList(t *testing.T, st Store, reader domain.NotificationReader, status string) []domain.Notification {
	t.Helper()
	got, err := st.ListNotifications(domain.NotificationFilter{Reader: &reader, ReadStatus: status, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestJSONNotificationReaderReadFailure(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	reader := domain.NotificationReader{Key: "local:a", Role: "admin"}
	if err := st.SaveNotification(inboxNotice("n", "build.failed")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MarkNotificationRead("n", reader); err != nil {
		t.Fatal(err)
	}
	path := st.notificationReaderStatesPath()
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// A failed state read must preserve existing bytes for a later retry.
	if err := os.Rename(path, path+".backup"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MarkAllNotificationsRead(reader); err == nil {
		t.Fatal("read failure hidden")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".backup", path); err != nil {
		t.Fatal(err)
	}
	if got := inboxList(t, st, reader, "read"); len(got) != 1 {
		t.Fatal("failed operation lost state")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(original) != string(after) {
		t.Fatal("failed operation rewrote state", err)
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, ".settings-*.tmp"))
	if err != nil || len(leftovers) != 0 {
		t.Fatal("atomic writes left temporary files", err)
	}
}
