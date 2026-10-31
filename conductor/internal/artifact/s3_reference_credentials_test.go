package artifact

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/minio/minio-go/v7"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func TestS3ReferenceRotationRefreshesCachedClientsAndFailsClosed(t *testing.T) {
	for _, mode := range []string{"input", "output", "historical"} {
		t.Run(mode, func(t *testing.T) {
			var mu sync.Mutex
			access, key, token := "access-v1", "key-v1", "token-v1"
			denied := false
			requests := 0
			resolve := func(ref string) (string, error) {
				mu.Lock()
				defer mu.Unlock()
				if denied {
					return "", errors.New("private backend failure")
				}
				switch ref {
				case "secret:a":
					return access, nil
				case "secret:b":
					return key, nil
				default:
					return token, nil
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				requests++
				if !strings.Contains(r.Header.Get("Authorization"), "Credential="+access+"/") || r.Header.Get("X-Amz-Security-Token") != token {
					t.Error("stale credentials used")
				}
				w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
				w.Header().Set("Content-Length", "1")
				if r.Method == "GET" {
					fmt.Fprint(w, "x")
				}
			}))
			defer server.Close()
			cfg := config.Config{DataDir: t.TempDir(), ArtifactStore: "local"}
			settings := domain.ArtifactStorageSettings{Backend: "s3", Endpoint: server.URL, Bucket: "components", Region: "us-east-1", ForcePathStyle: true, CredentialMode: "secret-refs", AccessKeySecretRef: "secret:a", SecretKeySecretRef: "secret:b", SessionTokenSecretRef: "secret:t"}
			var client *minio.Client
			if mode == "input" {
				cfg.ComponentInputS3 = config.ComponentInputS3Config{Endpoint: server.URL, Bucket: "components", Region: "us-east-1", ForcePathStyle: true, AccessKeySecretRef: "secret:a", SecretKeySecretRef: "secret:b", SessionTokenSecretRef: "secret:t"}
				store, err := newStore(cfg, resolve)
				if err != nil {
					t.Fatal(err)
				}
				client = store.componentInput.minioClient
			} else {
				manager, err := NewManager(cfg, resolve)
				if err != nil {
					t.Fatal(err)
				}
				if err = manager.ApplyStorageSettings(settings); err != nil {
					t.Fatal(err)
				}
				id := manager.OutputProviderID()
				if mode == "historical" {
					snapshots := manager.StorageProviders()
					manager, err = NewManager(cfg, resolve)
					if err != nil {
						t.Fatal(err)
					}
					if err = manager.RestoreStorageProviders(snapshots); err != nil {
						t.Fatal(err)
					}
					restored, err := manager.loadUploadProvider(id)
					if err != nil {
						t.Fatal(err)
					}
					client = restored.minioClient
				} else {
					client = manager.current.minioClient
				}
			}
			read := func() error {
				_, err := client.StatObject(t.Context(), "components", "engine", minio.StatObjectOptions{})
				return err
			}
			if err := read(); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			access, key, token = "access-v2", "key-v2", "token-v2"
			mu.Unlock()
			if err := read(); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			denied = true
			before := requests
			mu.Unlock()
			if err := read(); err == nil {
				t.Fatal("resolver failure reused old credentials")
			} else if strings.Contains(err.Error(), "private backend failure") {
				t.Fatal("backend error leaked")
			}
			mu.Lock()
			after := requests
			denied = false
			mu.Unlock()
			if after != before {
				t.Fatal("request sent after credential resolution failure")
			}
			if err := read(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
