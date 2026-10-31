package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestS3InputLocksVersionForHashAndDownload(t *testing.T) {
	payload := "locked"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Query().Get("versionId") != "v1" {
			t.Error("read did not use locked version")
		}
		w.Header().Set("x-amz-version-id", "v1")
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
		if r.Method == "GET" {
			fmt.Fprint(w, payload)
		}
	}))
	defer server.Close()
	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{Creds: credentials.NewStaticV4("test", "test", ""), Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{backend: "s3", bucket: "components", minioClient: client, dataDir: t.TempDir()}
	resolution, _, err := store.resolveMinIOArtifact("components", "engine.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if resolution.SourceIdentity == nil || resolution.SourceIdentity.S3VersionID != "v1" {
		t.Fatal("missing locked version")
	}
	response := httptest.NewRecorder()
	if err = store.serveS3Component(response, httptest.NewRequest("GET", "/", nil), domain.ResolvedComponent{URI: resolution.URI, SHA256: resolution.SHA256, SourceIdentity: resolution.SourceIdentity}); err != nil {
		t.Fatal(err)
	}
	if response.Body.String() != payload {
		t.Fatal("wrong content")
	}
}

func TestS3InputLimitsRejectOversizeAndSlowRead(t *testing.T) {
	for _, mode := range []string{"oversize", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "timeout" {
					select {
					case <-r.Context().Done():
						return
					case <-time.After(time.Second):
						return
					}
				}
				w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
				w.Header().Set("Content-Length", "10")
				fmt.Fprint(w, "0123456789")
			}))
			defer server.Close()
			client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{Creds: credentials.NewStaticV4("test", "test", ""), Region: "us-east-1"})
			if err != nil {
				t.Fatal(err)
			}
			store := &Store{backend: "s3", bucket: "components", minioClient: client, dataDir: t.TempDir(), s3InputMaxBytes: 4, s3InputTimeout: 50 * time.Millisecond}
			store.inputBudget, err = newS3InputBudget(config.ComponentInputS3Config{TempMaxBytes: 100})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = store.minioObjectSHA256("components", "engine", nil); err == nil {
				t.Fatal("hash bypassed limit")
			}
			digest := sha256.Sum256([]byte("0123456789"))
			response := httptest.NewRecorder()
			if err = store.serveS3Component(response, httptest.NewRequest("GET", "/", nil), domain.ResolvedComponent{URI: "s3://components/engine", SHA256: hex.EncodeToString(digest[:])}); err == nil {
				t.Fatal("download bypassed limit")
			}
			if store.inputBudget.used != 0 || store.inputBudget.active != 0 {
				t.Fatal("failed download leaked quota")
			}
			if response.Body.Len() != 0 {
				t.Fatal("unverified bytes sent")
			}
		})
	}
}
