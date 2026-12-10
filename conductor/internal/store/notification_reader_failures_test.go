package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

type failingNotificationFile struct {
	*os.File
	stage string
	fault error
	hits  *int
}

func (f *failingNotificationFile) Write(p []byte) (int, error) {
	if f.stage == "write" {
		*f.hits++
		// Exercise a partial temporary write, not just a failure before I/O.
		n, err := f.File.Write(p[:len(p)/2])
		if err != nil {
			return n, err
		}
		return n, f.fault
	}
	return f.File.Write(p)
}

func (f *failingNotificationFile) Sync() error {
	if f.stage == "sync" {
		*f.hits++
		return f.fault
	}
	return f.File.Sync()
}

func TestJSONNotificationReaderAtomicFailures(t *testing.T) {
	for _, operation := range []string{"single", "all", "prune"} {
		for _, stage := range []string{"write", "sync", "rename"} {
			t.Run(operation+"/"+stage, func(t *testing.T) {
				dir := t.TempDir()
				st, err := NewJSONStore(dir, "")
				if err != nil {
					t.Fatal(err)
				}
				reader := domain.NotificationReader{Key: "local:a", Role: "admin"}
				other := domain.NotificationReader{Key: "local:b", Role: "admin"}
				for _, id := range []string{"old", "a", "b"} {
					if err := st.SaveNotification(inboxNotice(id, "build.failed")); err != nil {
						t.Fatal(err)
					}
				}
				old, err := st.MarkNotificationRead("old", reader)
				if err != nil {
					t.Fatal(err)
				}
				path := st.notificationReaderStatesPath()
				original, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				body, err := os.ReadFile(st.notificationsFile)
				if err != nil {
					t.Fatal(err)
				}
				fault := errors.New("injected notification state " + stage + " failure")
				hits := 0
				st.notificationReaderAtomicOps = &jsonAtomicOps{
					createTemp: func(dir, pattern string) (jsonAtomicFile, error) {
						file, err := os.CreateTemp(dir, pattern)
						if err != nil {
							return nil, err
						}
						return &failingNotificationFile{File: file, stage: stage, fault: fault, hits: &hits}, nil
					},
					rename: func(from, to string) error {
						if stage == "rename" {
							hits++
							return fault
						}
						return os.Rename(from, to)
					},
				}
				mutate := func() error {
					switch operation {
					case "single":
						_, err := st.MarkNotificationRead("a", reader)
						return err
					case "all":
						_, err := st.MarkAllNotificationsRead(reader)
						return err
					default:
						count, err := st.PruneReadNotificationsBefore(time.Now().UTC().Add(time.Hour))
						if err != nil && count != 0 {
							t.Error("failed prune reported committed changes", count)
						}
						return err
					}
				}
				if err := mutate(); !errors.Is(err, fault) || hits != 1 {
					t.Fatalf("injected %s: hits=%d err=%v", stage, hits, err)
				}
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(after, original) {
					t.Fatal("failed operation changed committed bytes", err)
				}
				leftovers, err := filepath.Glob(filepath.Join(dir, ".settings-*.tmp"))
				if err != nil || len(leftovers) != 0 {
					t.Fatal("temporary file not closed/removed", leftovers, err)
				}
				reopened, err := NewJSONStore(dir, "")
				if err != nil {
					t.Fatal(err)
				}
				for _, current := range []Store{st, reopened} {
					read := inboxList(t, current, reader, "read")
					if len(read) != 1 || read[0].ID != "old" || !read[0].ReadAt.Equal(*old.ReadAt) {
						t.Fatal("failure changed reader state", read)
					}
					if len(inboxList(t, current, reader, "unread")) != 2 || len(inboxList(t, current, other, "unread")) != 3 {
						t.Fatal("failure changed unread visibility")
					}
				}
				st.notificationReaderAtomicOps = nil
				if err := mutate(); err != nil {
					t.Fatal("retry failed", err)
				}
				reopened, err = NewJSONStore(dir, "")
				if err != nil {
					t.Fatal(err)
				}
				wantRead := map[string]int{"single": 2, "all": 3, "prune": 1}[operation]
				if len(inboxList(t, reopened, reader, "read")) != wantRead || len(inboxList(t, reopened, other, "unread")) != 3 {
					t.Fatal("retry did not persist isolated read states")
				}
				stats, err := reopened.NotificationStorageStats()
				if err != nil {
					t.Fatal(err)
				}
				if operation == "prune" {
					if stats.Details != 0 || stats.Tombstones != 1 {
						t.Fatal("compaction retry did not persist tombstone", stats)
					}
					if n, err := reopened.PruneReadNotificationsBefore(time.Now().Add(time.Hour)); err != nil || n != 0 {
						t.Fatal("compaction retry not idempotent", n, err)
					}
				}
				finalBody, err := os.ReadFile(st.notificationsFile)
				if err != nil || !bytes.Equal(body, finalBody) {
					t.Fatal("reader operation changed notification bodies", err)
				}
			})
		}
	}
}
