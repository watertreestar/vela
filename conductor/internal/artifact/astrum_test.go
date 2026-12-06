package artifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func astrumTestSettings(endpoint string) domain.ArtifactStorageSettings {
	return domain.ArtifactStorageSettings{Backend: "astrum", Endpoint: endpoint, Repository: "components", AuthMode: "basic", Username: "reader", SecretRef: "secret:input", AllowedPrefix: "trusted"}
}
func assertStorageCode(t *testing.T, err error, code string) {
	t.Helper()
	var app *apperr.AppError
	if !errors.As(err, &app) || app.Code != code {
		t.Fatalf("error=%v; want %s", err, code)
	}
}
func rawRepositoryFixture(w http.ResponseWriter, r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, "/service/rest/v1/repositories/") {
		fmt.Fprint(w, `{"name":"components","format":"raw","type":"hosted","online":true,"storage":{"writePolicy":"ALLOW_ONCE"}}`)
		return true
	}
	return false
}
func TestAstrumAuthRotatesAndNeverFollowsRedirects(t *testing.T) {
	secret := "first"
	leaked := false
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "reader" || password != secret {
			t.Errorf("unexpected request authentication")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/repository/components/trusted/redirect" {
			http.Redirect(w, r, destination.URL, 302)
			return
		}
		fmt.Fprint(w, "bytes")
	}))
	defer server.Close()
	failure := false
	a, err := newAstrumStore(config.AstrumConfig{Endpoint: server.URL, Repository: "components", AuthMode: "basic", Username: "reader", SecretRef: "secret:input"}, func(string) (string, error) {
		if failure {
			return "", errors.New("do not expose sensitive resolver detail")
		}
		return secret, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"first", "rotated"} {
		secret = value
		body, err := a.open(context.Background(), "trusted/file name")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, body)
		body.Close()
	}
	_, err = a.open(context.Background(), "trusted/redirect")
	assertStorageCode(t, err, "COMPONENT_STORAGE_UNAVAILABLE")
	if leaked {
		t.Fatal("redirect reached another endpoint")
	}
	failure = true
	_, err = a.open(context.Background(), "trusted/file")
	assertStorageCode(t, err, "COMPONENT_STORAGE_UNAVAILABLE")
	if strings.Contains(err.Error(), "sensitive") {
		t.Fatal("credential resolver details leaked")
	}
}
func TestAstrumManifestBoundsPathsAndVerifiedDownload(t *testing.T) {
	payload := "complete"
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rawRepositoryFixture(w, r) {
			return
		}
		w.WriteHeader(status)
		fmt.Fprint(w, payload)
	}))
	defer server.Close()
	m, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", ComponentInputS3: config.ComponentInputS3Config{MaxBytes: 2 << 20}}, func(string) (string, error) { return "secret", nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := m.CommitInputStorageSettings(astrumTestSettings(server.URL), nil); err != nil {
		t.Fatal(err)
	}
	provider, _ := m.InputProviderID()
	for _, key := range []string{"/absolute", "trusted/../escape", "trusted//file", "trusted/%2e%2e/file", "trusted/%252e%252e/file", "trusted/a\\b", "trusted/a\x01", "trusted/*", "other/file"} {
		_, err := m.ReadComponentManifest(context.Background(), provider, key)
		assertStorageCode(t, err, "COMPONENT_STORAGE_PATH_INVALID")
	}
	payload = strings.Repeat("a", (1<<20)+1)
	_, err = m.ReadComponentManifest(context.Background(), provider, "trusted/outputs.json")
	assertStorageCode(t, err, "COMPONENT_STORAGE_LIMIT_EXCEEDED")
	payload = strings.Repeat("a", 1<<20)
	if body, err := m.ReadComponentManifest(context.Background(), provider, "trusted/outputs.json"); err != nil || len(body) != 1<<20 {
		t.Fatalf("exact cap failed: %d %v", len(body), err)
	}
	payload = "complete"
	digest := sha256.Sum256([]byte(payload))
	location := domain.UploadLocation{ProviderID: provider, Backend: "astrum", ObjectKey: "trusted/package.tar"}
	version := domain.ComponentVersion{Location: &location, Output: domain.ComponentOutput{SHA256: hex.EncodeToString(digest[:]), Size: int64(len(payload))}, Verification: &domain.ComponentVerification{Status: "verified"}}
	response := httptest.NewRecorder()
	if err := m.ServeComponentVersion(response, httptest.NewRequest("GET", "/", nil), version); err != nil {
		t.Fatal(err)
	}
	if response.Body.String() != payload || response.Header().Get("X-Artifact-Sha256") != version.Output.SHA256 {
		t.Fatal("verified download missing bytes or digest")
	}
	for _, changed := range []string{"corrupt!", "short", "complete-extra"} {
		payload = changed
		response = httptest.NewRecorder()
		err := m.ServeComponentVersion(response, httptest.NewRequest("GET", "/", nil), version)
		assertStorageCode(t, err, "COMPONENT_OUTPUT_INTEGRITY_MISMATCH")
		if response.Body.Len() != 0 || response.Header().Get("X-Artifact-Sha256") != "" {
			t.Fatal("unverified bytes escaped")
		}
	}
	status = 404
	_, err = m.ReadComponentManifest(context.Background(), provider, "trusted/missing")
	assertStorageCode(t, err, "COMPONENT_STORAGE_NOT_FOUND")
	status = 403
	_, err = m.ReadComponentManifest(context.Background(), provider, "trusted/denied")
	assertStorageCode(t, err, "COMPONENT_STORAGE_UNAVAILABLE")
}
func TestAstrumInputInventoryAndOutputSurviveRestart(t *testing.T) {
	objects := map[string][]byte{}
	reads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rawRepositoryFixture(w, r) {
			return
		}
		if r.Method == http.MethodPut {
			if r.Header.Get("If-None-Match") != "*" {
				t.Error("missing overwrite guard")
			}
			if _, exists := objects[r.URL.Path]; exists {
				w.WriteHeader(409)
				return
			}
			objects[r.URL.Path], _ = io.ReadAll(r.Body)
			w.WriteHeader(201)
			return
		}
		body, exists := objects[r.URL.Path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		reads++
		w.Write(body)
	}))
	defer server.Close()
	cfg := config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}
	resolve := func(string) (string, error) { return "secret", nil }
	m, err := NewManager(cfg, resolve)
	if err != nil {
		t.Fatal(err)
	}
	settings := astrumTestSettings(server.URL)
	if err := m.CommitInputStorageSettings(settings, nil); err != nil {
		t.Fatal(err)
	}
	inputID, _ := m.InputProviderID()
	settings.SecretRef = "secret:output"
	if err := m.CommitStorageSettings(settings, nil); err != nil {
		t.Fatal(err)
	}
	if inputID == m.OutputProviderID() {
		t.Fatal("independent credentials share a provider identity")
	}
	file, err := os.CreateTemp(t.TempDir(), "upload-*")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	file.WriteString("package")
	file.Seek(0, 0)
	record, err := m.SaveUploadToProvider(m.OutputProviderID(), file, &multipart.FileHeader{Filename: "final.tar", Size: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(record.Location.ObjectKey, "trusted/uploads/") {
		t.Fatal("output prefix not pinned")
	}
	inventoryBytes, _ := json.Marshal(m.StorageProviders())
	var inventory []domain.StorageProviderSnapshot
	json.Unmarshal(inventoryBytes, &inventory)
	restarted, err := NewManager(cfg, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.RestoreStorageProviders(inventory); err != nil {
		t.Fatal(err)
	}
	body, err := restarted.ReadUploadRecord(record)
	if err != nil || string(body) != "package" {
		t.Fatalf("historical read=%q error=%v", body, err)
	}
	objects["/repository/components/trusted/outputs.json"] = []byte("manifest")
	body, err = restarted.ReadComponentManifest(context.Background(), inputID, "trusted/outputs.json")
	if err != nil || string(body) != "manifest" {
		t.Fatalf("restored input=%q error=%v", body, err)
	}
	if reads < 2 {
		t.Fatal("historical endpoint was not read")
	}
	err = restarted.uploadStores[record.Location.ProviderID].astrum.put(context.Background(), record.Location.ObjectKey, bytes.NewReader([]byte("replacement")), 11)
	assertStorageCode(t, err, "ARTIFACT_STORAGE_CONFLICT")
	if string(objects["/repository/components/"+record.Location.ObjectKey]) != "package" {
		t.Fatal("output overwritten")
	}
}
func TestInputSettingsFailedPersistenceDoesNotPublish(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { rawRepositoryFixture(w, r) }))
	defer server.Close()
	m, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, func(string) (string, error) { return "secret", nil })
	if err != nil {
		t.Fatal(err)
	}
	settings := astrumTestSettings(server.URL)
	err = m.CommitInputStorageSettings(settings, func(inventory []domain.StorageProviderSnapshot, value domain.ArtifactStorageSettings) error {
		if len(inventory) != 2 || value.SecretRef != "secret:input" {
			t.Fatal("missing provider inventory or safe setting")
		}
		return errors.New("disk failure")
	})
	if err == nil || m.InputStorageSettings().Backend != "" {
		t.Fatal("failed persistence changed active settings")
	}
	if _, err := m.InputProviderID(); err == nil {
		t.Fatal("failed input publication remained enabled")
	}
	for _, mutate := range []func(*domain.ArtifactStorageSettings){
		func(s *domain.ArtifactStorageSettings) { s.ArchiveLegalHold = true },
		func(s *domain.ArtifactStorageSettings) { s.AutoCreateBucket = true },
		func(s *domain.ArtifactStorageSettings) { s.CredentialMode = "bootstrap" },
	} {
		bad := settings
		mutate(&bad)
		if err := m.TestInputStorageSettings(bad); err == nil {
			t.Fatal("invalid input settings accepted")
		}
	}
	settings.ArchiveRetentionMode, settings.ArchiveRetentionDays = "COMPLIANCE", 30
	if err := m.TestStorageSettings(settings); err == nil {
		t.Fatal("Astrum WORM configuration accepted")
	}
}

func TestAstrumBearerAssetsAndTruncatedDownload(t *testing.T) {
	truncated := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer bearer-value" {
			t.Error("missing bearer authentication")
			w.WriteHeader(401)
			return
		}
		if rawRepositoryFixture(w, r) {
			return
		}
		if r.URL.Path == "/service/rest/v1/assets" {
			if r.URL.Query().Get("repository") != "components" {
				t.Error("asset repository boundary missing")
			}
			fmt.Fprint(w, `{"items":[{"path":"trusted/file.tar","fileSize":8,"repository":"components","downloadUrl":"https://untrusted.invalid/never-use"},{"path":"private/hidden","fileSize":1,"repository":"components"}],"continuationToken":null}`)
			return
		}
		if truncated {
			w.Header().Set("Content-Length", "100")
		}
		fmt.Fprint(w, "complete")
	}))
	defer server.Close()
	m, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", ComponentInputS3: config.ComponentInputS3Config{MaxBytes: 100}}, func(string) (string, error) { return "bearer-value", nil })
	if err != nil {
		t.Fatal(err)
	}
	settings := astrumTestSettings(server.URL)
	settings.AuthMode, settings.Username = "bearer", ""
	if err := m.CommitInputStorageSettings(settings, nil); err != nil {
		t.Fatal(err)
	}
	items, err := m.ListComponentStorageObjects(context.Background(), "")
	if err != nil || len(items) != 1 || items[0].Verified || items[0].Key != "trusted/file.tar" {
		t.Fatalf("raw inventory=%+v err=%v", items, err)
	}
	response := httptest.NewRecorder()
	if err := m.ServeComponentStorageObject(response, httptest.NewRequest("GET", "/", nil), items[0].Key); err != nil {
		t.Fatal(err)
	}
	if response.Body.String() != "complete" || response.Header().Get("X-Artifact-Sha256") == "" {
		t.Fatal("raw proxy did not hash actual bytes")
	}
	truncated = true
	response = httptest.NewRecorder()
	err = m.ServeComponentStorageObject(response, httptest.NewRequest("GET", "/", nil), items[0].Key)
	assertStorageCode(t, err, "COMPONENT_STORAGE_UNAVAILABLE")
	if response.Body.Len() != 0 {
		t.Fatal("truncated bytes were sent")
	}
}

func TestAstrumHistoricalDownloadsShareInputBudget(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rawRepositoryFixture(w, r) {
			fmt.Fprint(w, "complete")
		}
	}))
	defer server.Close()
	m, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", ComponentInputS3: config.ComponentInputS3Config{MaxConcurrent: 1, TempMaxBytes: 128, MaxBytes: 64}}, func(string) (string, error) { return "secret", nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := m.CommitInputStorageSettings(astrumTestSettings(server.URL), nil); err != nil {
		t.Fatal(err)
	}
	id, _ := m.InputProviderID()
	release, err := m.inputBudget.acquire(1)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = m.ReadComponentManifest(context.Background(), id, "trusted/outputs.json")
	assertStorageCode(t, err, "COMPONENT_STORAGE_LIMIT_EXCEEDED")
	digest := sha256.Sum256([]byte("complete"))
	err = m.VerifyComponentObject(context.Background(), domain.UploadLocation{ProviderID: id, Backend: "astrum", ObjectKey: "trusted/file"}, hex.EncodeToString(digest[:]), 8)
	assertStorageCode(t, err, "COMPONENT_STORAGE_LIMIT_EXCEEDED")
}

func TestAstrumAssetsLeadingSlashListingAndDeletion(t *testing.T) {
	deletedID := ""
	assetPath := "/trusted/uploads/upl-1/app-1.0.tar.gz"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rawRepositoryFixture(w, r) {
			return
		}
		if r.URL.Path == "/service/rest/v1/assets" {
			json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": "asset-42", "path": assetPath, "fileSize": 12, "repository": "components"}},
			})
			return
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/service/rest/v1/assets/asset-42" {
			deletedID = "asset-42"
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	m, err := NewManager(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}, func(string) (string, error) { return "secret", nil })
	if err != nil {
		t.Fatal(err)
	}
	settings := astrumTestSettings(server.URL)
	if err := m.CommitInputStorageSettings(settings, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.CommitStorageSettings(settings, nil); err != nil {
		t.Fatal(err)
	}
	items, err := m.ListComponentStorageObjects(context.Background(), "trusted")
	if err != nil || len(items) != 1 || items[0].Key != "trusted/uploads/upl-1/app-1.0.tar.gz" || items[0].Size != 12 {
		t.Fatalf("leading slash list items=%+v err=%v", items, err)
	}
	if err := m.DeleteUploadRecord(domain.UploadRecord{ID: "upl-1", FileName: "app-1.0.tar.gz", Location: &domain.UploadLocation{ProviderID: m.OutputProviderID(), Backend: "astrum", ObjectKey: "trusted/uploads/upl-1/app-1.0.tar.gz"}}); err != nil {
		t.Fatalf("leading slash delete err=%v", err)
	}
	if deletedID != "asset-42" {
		t.Fatalf("expected asset-42 deleted, got %q", deletedID)
	}
	// Double leading slash or traversal must still be rejected.
	for _, bad := range []string{"//trusted/bad.tar", "/../escape.tar"} {
		assetPath = bad
		if _, err := m.ListComponentStorageObjects(context.Background(), "trusted"); err == nil {
			t.Fatalf("expected invalid asset path %q to be rejected", bad)
		}
	}
}
