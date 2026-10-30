package store

import (
	"path/filepath"
	"reflect"
	"testing"

	"vela/conductor/internal/domain"
)

func TestJSONStorageProvidersPersistAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	// Minimal store uses the same settings root as NewJSONStore without seeding products.
	first := &JSONStore{artifactStorageFile: filepath.Join(dir, "artifact_storage.json")}
	empty, err := first.ReadStorageProviders()
	if err != nil || len(empty) != 0 {
		t.Fatalf("%v %v", empty, err)
	}
	want := []domain.StorageProviderSnapshot{{ID: "storage-example", Settings: domain.ArtifactStorageSettings{Backend: "s3", Endpoint: "s3.example.test", Bucket: "outputs", CredentialMode: "secret-refs", AccessKeySecretRef: "secret:access", SecretKeySecretRef: "secret:key"}}}
	if err = first.WriteStorageProviders(want); err != nil {
		t.Fatal(err)
	}
	second := &JSONStore{artifactStorageFile: filepath.Join(dir, "artifact_storage.json")}
	got, err := second.ReadStorageProviders()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
}
