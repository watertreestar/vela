package artifact

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestStorageCommitFailureLeavesActiveStateUntouched(t *testing.T) {
	manager, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := manager.current
	settings := manager.StorageSettings()
	inventory := manager.StorageProviders()
	settings.PublicURL = "https://not-persisted.test"
	failure := errors.New("durable write failed")
	err = manager.CommitStorageSettings(settings, func(next []domain.StorageProviderSnapshot, _ domain.ArtifactStorageSettings) error {
		if manager.current != before {
			t.Error("published before persistence")
		}
		if len(next) == 0 {
			t.Error("inventory missing")
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if manager.current != before || !reflect.DeepEqual(manager.StorageProviders(), inventory) {
		t.Fatal("failed write changed runtime")
	}
}

func TestConcurrentStorageCommitsSerializeDurableAndRuntimeOrder(t *testing.T) {
	manager, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := manager.StorageSettings()
	first.PublicURL = "https://first.test"
	second := first
	second.PublicURL = "https://second.test"
	entered := make(chan struct{})
	release := make(chan struct{})
	secondStarted := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	var persisted []string
	go func() {
		defer wg.Done()
		if err := manager.CommitStorageSettings(first, func(_ []domain.StorageProviderSnapshot, s domain.ArtifactStorageSettings) error {
			close(entered)
			<-release
			persisted = append(persisted, s.PublicURL)
			return nil
		}); err != nil {
			t.Error(err)
		}
	}()
	<-entered
	go func() {
		defer wg.Done()
		close(secondStarted)
		if err := manager.CommitStorageSettings(second, func(_ []domain.StorageProviderSnapshot, s domain.ArtifactStorageSettings) error {
			persisted = append(persisted, s.PublicURL)
			return nil
		}); err != nil {
			t.Error(err)
		}
	}()
	<-secondStarted
	if manager.StorageSettings().PublicURL == first.PublicURL {
		t.Fatal("published while persistence blocked")
	}
	close(release)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("configuration deadlock")
	}
	if !reflect.DeepEqual(persisted, []string{first.PublicURL, second.PublicURL}) || manager.StorageSettings().PublicURL != second.PublicURL {
		t.Fatalf("durable/runtime order differs: %v", persisted)
	}
}
