package artifact

import (
	"strings"
	"sync"
	"testing"

	"vela/conductor/internal/config"
)

func TestS3BudgetAdmissionAndIdempotentRelease(t *testing.T) {
	b, err := newS3InputBudget(config.ComponentInputS3Config{MaxConcurrent: 2, TempMaxBytes: 10})
	if err != nil {
		t.Fatal(err)
	}
	release, err := b.acquire(8)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.acquire(3); err == nil {
		t.Fatal("disk budget exceeded")
	}
	second, err := b.acquire(0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.acquire(0); err == nil {
		t.Fatal("concurrency exceeded")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(release)
	}
	wg.Wait()
	second()
	if b.active != 0 || b.used != 0 {
		t.Fatal("reservation leaked")
	}
}
func TestS3BudgetSharedAcrossReconfiguration(t *testing.T) {
	manager, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", ComponentInputS3: config.ComponentInputS3Config{MaxConcurrent: 1, TempMaxBytes: 10}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	old := manager.current
	if err = manager.ApplyStorageSettings(manager.StorageSettings()); err != nil {
		t.Fatal(err)
	}
	if old.inputBudget != manager.current.inputBudget {
		t.Fatal("reconfiguration reset quota")
	}
	release, err := manager.inputBudget.acquire(0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	// Admission must occur before accessing an unavailable S3 client.
	_, _, err = manager.current.resolveMinIOArtifact("components", "engine")
	if err == nil || !strings.Contains(err.Error(), "budget exhausted") {
		t.Fatalf("unexpected admission: %v", err)
	}
}
