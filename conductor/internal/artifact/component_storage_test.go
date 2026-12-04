package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestManagedS3InputKeepsIndependentHistoricalCredentials(t *testing.T) {
	payload := "component"
	access := "input-access"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead && r.Method != http.MethodGet {
			t.Errorf("input mutation %s", r.Method)
			w.WriteHeader(403)
			return
		}
		if !strings.Contains(r.Header.Get("Authorization"), access+"/") {
			t.Error("wrong input credential")
			w.WriteHeader(403)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".vela-readiness-probe") {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(404)
			fmt.Fprint(w, `<Error><Code>NoSuchKey</Code></Error>`)
			return
		}
		if r.URL.Path != "/components/trusted/engine.tar" {
			t.Errorf("wrong fixed key %s", r.URL)
			w.WriteHeader(404)
			return
		}
		if r.URL.Query().Get("versionId") != "v1" {
			t.Error("lost S3 object version")
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
		w.Header().Set("X-Amz-Version-Id", "v1")
		if r.Method == http.MethodGet {
			fmt.Fprint(w, payload)
		}
	}))
	defer server.Close()
	cfg := config.Config{DataDir: t.TempDir(), ArtifactStore: "local", S3AccessKey: "output-access", S3SecretKey: "output-secret"}
	resolve := func(ref string) (string, error) {
		if ref == "secret:input-access" {
			return access, nil
		}
		return "input-secret", nil
	}
	manager, err := NewManager(cfg, resolve)
	if err != nil {
		t.Fatal(err)
	}
	settings := domain.ArtifactStorageSettings{Backend: "s3", Endpoint: server.URL, Bucket: "components", Region: "us-east-1", ForcePathStyle: true, CredentialMode: "secret-refs", AccessKeySecretRef: "secret:input-access", SecretKeySecretRef: "secret:input-secret", AllowedPrefix: "trusted"}
	if err := manager.CommitInputStorageSettings(settings, nil); err != nil {
		t.Fatal(err)
	}
	provider, _ := manager.InputProviderID()
	location := domain.UploadLocation{ProviderID: provider, Backend: "s3", ObjectKey: "trusted/engine.tar", VersionID: "v1"}
	digest := sha256.Sum256([]byte(payload))
	if err := manager.VerifyComponentObject(context.Background(), location, hex.EncodeToString(digest[:]), int64(len(payload))); err != nil {
		t.Fatal(err)
	}
	inventory := manager.StorageProviders()
	restarted, err := NewManager(cfg, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.RestoreStorageProviders(inventory); err != nil {
		t.Fatal(err)
	}
	access = "rotated-input"
	version := domain.ComponentVersion{Location: &location, Output: domain.ComponentOutput{SHA256: hex.EncodeToString(digest[:]), Size: int64(len(payload))}, Verification: &domain.ComponentVerification{Status: "verified"}}
	response := httptest.NewRecorder()
	if err := restarted.ServeComponentVersion(response, httptest.NewRequest("GET", "/", nil), version); err != nil {
		t.Fatal(err)
	}
	if response.Body.String() != payload {
		t.Fatal("historical input changed provider")
	}
	payload = "corrupted"
	response = httptest.NewRecorder()
	err = restarted.ServeComponentVersion(response, httptest.NewRequest("GET", "/", nil), version)
	assertStorageCode(t, err, "COMPONENT_OUTPUT_INTEGRITY_MISMATCH")
	if response.Body.Len() != 0 {
		t.Fatal("unverified S3 bytes escaped")
	}
}
