package artifact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func saveLocatedUpload(t *testing.T, store *Store) domain.UploadRecord {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "source-*")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err = file.WriteString("original"); err != nil {
		t.Fatal(err)
	}
	if _, err = file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	record, err := store.SaveUpload(file, &multipart.FileHeader{Filename: "result.tar.gz"})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestLocatedUploadSurvivesDefaultSwitchAndRestart(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}
	manager, err := NewManager(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	record := saveLocatedUpload(t, manager.current)
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(encoded, &record); err != nil {
		t.Fatal(err)
	}
	other, err := NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	// Identical ID/key on a different root must not redirect historical reads.
	decoy := filepath.Join(other.dataDir, filepath.FromSlash(record.Location.ObjectKey))
	if err = os.MkdirAll(filepath.Dir(decoy), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(decoy, []byte("decoy"), 0600); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	manager.uploadStores[other.uploadProviderID()] = other
	manager.current = other
	manager.mu.Unlock()
	got, err := manager.ReadUploadRecord(record)
	if err != nil || string(got) != "original" {
		t.Fatalf("got %q err=%v", got, err)
	}
	response := httptest.NewRecorder()
	if err = manager.ServeUploadRecord(response, httptest.NewRequest("GET", "/", nil), record); err != nil {
		t.Fatal(err)
	}
	if response.Body.String() != "original" {
		t.Fatal("download followed current default")
	}
	restarted, err := NewManager(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err = restarted.ReadUploadRecord(record)
	if err != nil || string(got) != "original" {
		t.Fatalf("restart: %q %v", got, err)
	}
	unknown, err := NewManager(config.Config{DataDir: other.dataDir, ArtifactStore: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = unknown.ReadUploadRecord(record); err == nil {
		t.Fatal("unknown provider silently used default")
	}
	// Delete only the exact recorded object, not other objects under its prefix.
	sibling := filepath.Join(cfg.DataDir, "uploads", record.ID, "keep.txt")
	if err = os.WriteFile(sibling, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = manager.DeleteUploadRecord(record); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(sibling); err != nil {
		t.Fatal("deleted sibling")
	}
	if got, err = os.ReadFile(decoy); err != nil || string(got) != "decoy" {
		t.Fatal("deleted default store object")
	}
}

func TestUploadLocationRejectsTraversalAndMismatchedProvider(t *testing.T) {
	store, err := NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	record := saveLocatedUpload(t, store)
	for _, mutate := range []func(*domain.UploadRecord){
		func(r *domain.UploadRecord) { r.Location = nil },
		func(r *domain.UploadRecord) { r.Location.ProviderID = "unknown" },
		func(r *domain.UploadRecord) { r.Location.ObjectKey = "uploads/other/result.tar.gz" },
		func(r *domain.UploadRecord) { r.FileName = "../result.tar.gz" },
		func(r *domain.UploadRecord) { r.ID = ".." },
	} {
		copy := record
		l := *record.Location
		copy.Location = &l
		mutate(&copy)
		if _, err = store.ReadUploadRecord(copy); err == nil {
			t.Fatal("unsafe read accepted")
		}
		if err = store.DeleteUploadRecord(copy); err == nil {
			t.Fatal("unsafe delete accepted")
		}
	}
}

func TestLocatedS3UploadUsesExactKeyAndVersion(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method)
		if r.URL.Path != "/artifacts/uploads/test/result.tar.gz" || r.URL.Query().Get("versionId") != "version-1" || r.URL.Query().Has("list-type") {
			t.Errorf("unexpected object request: %s", r.URL)
		}
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		w.Header().Set("Content-Length", "8")
		w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
		fmt.Fprint(w, "original")
	}))
	defer server.Close()
	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{Creds: credentials.NewStaticV4("test", "test", ""), Region: "us-east-1", Secure: false})
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{backend: "s3", bucket: "artifacts", minioClient: client}
	record := domain.UploadRecord{ID: "test", FileName: "result.tar.gz", Location: store.uploadLocation("test", "result.tar.gz", "version-1")}
	payload, err := store.ReadUploadRecord(record)
	if err != nil || !bytes.Equal(payload, []byte("original")) {
		t.Fatalf("%q %v", payload, err)
	}
	if err = store.DeleteUploadRecord(record); err != nil {
		t.Fatal(err)
	}
	if strings.Join(requests, ",") != "GET,DELETE" {
		t.Fatalf("unexpected requests: %v", requests)
	}
}

func TestLocalDeleteUploadRecordIdempotentAndRemovesEmptyDir(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(config.Config{DataDir: dataDir, ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	record := saveLocatedUpload(t, store)
	uploadDir := filepath.Join(dataDir, "uploads", record.ID)
	if _, err := os.Stat(uploadDir); err != nil {
		t.Fatalf("expected upload dir to exist: %v", err)
	}

	// First delete removes the file and its now-empty uploads/<id> directory.
	if err := store.DeleteUploadRecord(record); err != nil {
		t.Fatalf("first delete failed: %v", err)
	}
	if _, err := os.Stat(uploadDir); !os.IsNotExist(err) {
		t.Fatalf("expected empty upload dir %q to be removed, stat err=%v", uploadDir, err)
	}

	// Second delete on already-missing file must be idempotent (nil error).
	if err := store.DeleteUploadRecord(record); err != nil {
		t.Fatalf("second delete must be idempotent on os.ErrNotExist, got: %v", err)
	}
}
