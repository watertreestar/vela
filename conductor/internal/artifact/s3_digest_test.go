package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func TestS3DigestReadsContentAndRejectsUntrustedMetadata(t *testing.T) {
	payload := "actual component bytes"
	digest := sha256.Sum256([]byte(payload))
	expected := hex.EncodeToString(digest[:])
	for _, test := range []struct {
		name, declared string
		failure        bool
	}{
		{"no declaration", "", false}, {"correct metadata", expected, false}, {"wrong metadata", strings.Repeat("0", 64), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/components/engine.tar.gz" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					w.WriteHeader(500)
					return
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
				w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
				fmt.Fprint(w, payload)
			}))
			defer server.Close()
			client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{Creds: credentials.NewStaticV4("test", "test", ""), Region: "us-east-1", Secure: false})
			if err != nil {
				t.Fatal(err)
			}
			store := &Store{minioClient: client}
			metadata := map[string]string{}
			if test.declared != "" {
				metadata["sha256"] = test.declared
			}
			got, err := store.minioObjectSHA256("components", "engine.tar.gz", metadata)
			if (err != nil) != test.failure {
				t.Fatalf("digest=%q err=%v", got, err)
			}
			if !test.failure && got != expected {
				t.Fatalf("expected content digest %s got %q", expected, got)
			}
		})
	}
}
