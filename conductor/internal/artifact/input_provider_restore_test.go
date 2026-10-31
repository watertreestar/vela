package artifact

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestLockedInputRestoresOriginalEndpointAfterRestart(t *testing.T) {
	originalReads, decoyReads := 0, 0
	endpoint := func(reads *int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*reads++
			if r.Method != "HEAD" && r.Method != "GET" {
				t.Errorf("unexpected input mutation: %s", r.Method)
				w.WriteHeader(403)
				return
			}
			w.Header().Set("Content-Length", "8")
			w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
			w.Header().Set("x-amz-version-id", "v1")
			if r.Method == "GET" {
				fmt.Fprint(w, "original")
			}
		}))
	}
	old := endpoint(&originalReads)
	defer old.Close()
	decoy := endpoint(&decoyReads)
	defer decoy.Close()
	cfg := config.Config{DataDir: t.TempDir(), ArtifactStore: "local", ComponentInputS3: config.ComponentInputS3Config{Endpoint: old.URL, Bucket: "components", Region: "us-east-1", ForcePathStyle: true, AccessKeySecretRef: "secret:a", SecretKeySecretRef: "secret:b"}}
	resolve := func(string) (string, error) { return "test", nil }
	first, err := NewManager(cfg, resolve)
	if err != nil {
		t.Fatal(err)
	}
	locked, _, err := first.ResolveArtifactSource(domain.ComponentSource{Kind: "artifact-repository", Repository: "s3", Path: "engine.tar.gz"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if locked.SourceIdentity == nil || locked.SourceIdentity.S3ProviderID == "" {
		t.Fatal("missing provider lock")
	}
	payload, err := json.Marshal(first.StorageProviders())
	if err != nil {
		t.Fatal(err)
	}
	var snapshots []domain.StorageProviderSnapshot
	if err = json.Unmarshal(payload, &snapshots); err != nil {
		t.Fatal(err)
	}
	cfg.ComponentInputS3.Endpoint = decoy.URL
	second, err := NewManager(cfg, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if err = second.RestoreStorageProviders(snapshots); err != nil {
		t.Fatal(err)
	}
	component := domain.ResolvedComponent{URI: locked.URI, SHA256: locked.SHA256, SourceIdentity: locked.SourceIdentity}
	// Without Manager history, the changed current Store must reject the lock.
	if err = second.current.serveS3Component(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), component); err == nil {
		t.Fatal("current endpoint accepted old lock")
	}
	response := httptest.NewRecorder()
	if err = second.ServeResolvedComponent(response, httptest.NewRequest("GET", "/", nil), component); err != nil {
		t.Fatal(err)
	}
	if response.Body.String() != "original" || originalReads < 3 || decoyReads != 0 {
		t.Fatalf("wrong routing: original=%d decoy=%d body=%q", originalReads, decoyReads, response.Body.String())
	}
	copyIdentity := *component.SourceIdentity
	copyIdentity.S3ProviderID = "storage-unknown"
	component.SourceIdentity = &copyIdentity
	if err = second.ServeResolvedComponent(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), component); err == nil {
		t.Fatal("unknown input provider accepted")
	}
}
