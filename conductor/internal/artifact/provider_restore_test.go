package artifact

import (
	"encoding/json"
	"testing"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestHistoricalProviderRestoresAfterDefaultChange(t *testing.T) {
	old, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	record := saveLocatedUpload(t, old.current)
	payload, err := json.Marshal(old.StorageProviders())
	if err != nil {
		t.Fatal(err)
	}
	var snapshots []domain.StorageProviderSnapshot
	if err = json.Unmarshal(payload, &snapshots); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	current := restarted.OutputProviderID()
	if err = restarted.RestoreStorageProviders(snapshots); err != nil {
		t.Fatal(err)
	}
	if restarted.OutputProviderID() != current {
		t.Fatal("restore changed default")
	}
	got, err := restarted.ReadUploadRecord(record)
	if err != nil || string(got) != "original" {
		t.Fatalf("%q %v", got, err)
	}
	if err = restarted.DeleteUploadRecord(record); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreProviderValidatesIdentityLazily(t *testing.T) {
	manager, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	record := saveLocatedUpload(t, other.current)
	snapshots := other.StorageProviders()
	snapshots[0].DataDir = t.TempDir() // tampered location cannot satisfy original ID
	if err = manager.RestoreStorageProviders(snapshots); err != nil {
		t.Fatal(err)
	}
	if _, err = manager.ReadUploadRecord(record); err == nil {
		t.Fatal("identity mismatch accepted")
	}
	if err = manager.RestoreStorageProviders(append(snapshots, snapshots...)); err == nil {
		t.Fatal("duplicate accepted")
	}
	snapshots[0].DataDir = "relative"
	if err = manager.RestoreStorageProviders(snapshots); err == nil {
		t.Fatal("relative historical root accepted")
	}
}
