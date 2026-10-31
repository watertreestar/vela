package artifact

import (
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

func TestIndependentS3InputWithLocalOutput(t *testing.T) {
	payload := "component bytes"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "HEAD" && r.Method != "GET" {
			t.Errorf("input attempted write: %s", r.Method)
			w.WriteHeader(403)
			return
		}
		if r.URL.Path != "/components/engine.tar.gz" {
			t.Errorf("unexpected path %s", r.URL)
			w.WriteHeader(404)
			return
		}
		if !strings.Contains(r.Header.Get("Authorization"), "input-access/") {
			t.Error("input did not use independent credentials")
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
		if r.Method == "GET" {
			fmt.Fprint(w, payload)
		}
	}))
	defer server.Close()
	cfg := config.Config{DataDir: t.TempDir(), ArtifactStore: "local", S3AccessKey: "output-access", S3SecretKey: "output-key", ComponentInputS3: config.ComponentInputS3Config{Endpoint: server.URL, Bucket: "components", Region: "us-east-1", ForcePathStyle: true, AccessKeySecretRef: "secret:input-access", SecretKeySecretRef: "secret:input-key"}}
	store, err := newStore(cfg, func(ref string) (string, error) { return strings.TrimPrefix(ref, "secret:"), nil })
	if err != nil {
		t.Fatal(err)
	}
	resolution, handled, err := store.ResolveArtifactSource(domain.ComponentSource{Kind: "artifact-repository", Repository: "s3", Path: "engine.tar.gz"}, "")
	if err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	digest := sha256.Sum256([]byte(payload))
	if resolution.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatal("incorrect content lock")
	}
	response := httptest.NewRecorder()
	if err = store.serveS3Component(response, httptest.NewRequest("GET", "/", nil), domain.ResolvedComponent{URI: resolution.URI, SHA256: resolution.SHA256}); err != nil {
		t.Fatal(err)
	}
	if response.Body.String() != payload {
		t.Fatal("wrong input")
	}
	record := saveLocatedUpload(t, store)
	if record.Location.Backend != "local" {
		t.Fatal("output followed input backend")
	}
	if _, _, err = store.ResolveArtifactSource(domain.ComponentSource{Kind: "artifact-repository", Repository: "other-bucket", Path: "engine.tar.gz"}, ""); err == nil {
		t.Fatal("input bucket boundary bypassed")
	}
}

func TestInputS3CannotFallBackToOutputCredentials(t *testing.T) {
	for _, input := range []config.ComponentInputS3Config{
		{Endpoint: "localhost:9000", Bucket: "components"},
		{Bucket: "components"},
		{Endpoint: "localhost:9000", UseIAM: true},
		{Endpoint: "localhost:9000", Bucket: "components", UseIAM: true, AccessKeySecretRef: "secret:access"},
	} {
		_, err := newStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", S3AccessKey: "output", S3SecretKey: "output", ComponentInputS3: input}, nil)
		if err == nil {
			t.Fatal("incomplete/ambiguous input configuration accepted")
		}
	}
}
