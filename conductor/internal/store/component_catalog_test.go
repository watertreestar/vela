package store

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

func TestComponentCatalogReplayConflictAndRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "artifact_storage.json")
	st := &JSONStore{artifactStorageFile: file}
	v := domain.ComponentVersion{ProviderID: "storage-input", Bucket: "components", RegisteredAt: time.Now().UTC(), Output: domain.ComponentOutput{ComponentID: "engine", Version: "1", Platform: "linux-amd64", ObjectKey: "engine/v1.tar", SHA256: strings.Repeat("a", 64), Size: 10}}
	created, err := st.RegisterComponentVersion(v)
	if err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	v.RegisteredAt = v.RegisteredAt.Add(time.Hour)
	created, err = st.RegisterComponentVersion(v)
	if err != nil || created {
		t.Fatalf("replay: %v %v", created, err)
	}
	for _, mutate := range []func(*domain.ComponentVersion){func(c *domain.ComponentVersion) { c.Output.SHA256 = strings.Repeat("b", 64) }, func(c *domain.ComponentVersion) { c.Output.ObjectKey = "other.tar" }, func(c *domain.ComponentVersion) { c.ProviderID = "storage-other" }} {
		c := v
		mutate(&c)
		if _, err = st.RegisterComponentVersion(c); !errors.Is(err, ErrComponentVersionConflict) {
			t.Fatalf("expected conflict: %v", err)
		}
	}
	restarted := &JSONStore{artifactStorageFile: file}
	rows, err := restarted.ListComponentVersions()
	if err != nil || len(rows) != 1 {
		t.Fatalf("restart: %v %v", rows, err)
	}
	if rows[0].RegisteredAt.Equal(v.RegisteredAt) {
		t.Fatal("replay replaced original registration time")
	}
	// No fixture data constitutes object/GitLab verification.
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := restarted.RegisterComponentVersion(v); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	rows, err = restarted.ListComponentVersions()
	if err != nil || len(rows) != 1 {
		t.Fatal("concurrent replay duplicated catalog")
	}
}
