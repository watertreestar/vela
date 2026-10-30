package artifact

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"vela/conductor/internal/domain"
)

func TestS3WildcardRejectsAmbiguousObjects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list-type") != "2" {
			t.Errorf("unexpected request: %s", r.URL)
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Name>components</Name><IsTruncated>false</IsTruncated><Contents><Key>engine/a.tar.gz</Key><LastModified>2026-01-01T00:00:00Z</LastModified><Size>1</Size></Contents><Contents><Key>engine/b.tar.gz</Key><LastModified>2026-01-02T00:00:00Z</LastModified><Size>1</Size></Contents></ListBucketResult>`)
	}))
	defer server.Close()
	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{Creds: credentials.NewStaticV4("test", "test", ""), Region: "us-east-1", Secure: false})
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{minioClient: client, bucket: "components"}
	_, handled, err := store.ResolveArtifactSource(domain.ComponentSource{Kind: "artifact-repository", Repository: "components", Path: "engine/*.tar.gz"}, "")
	if !handled || err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous source rejection, handled=%v err=%v", handled, err)
	}
}

func TestS3WildcardListingFailureIsNotNoMatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// A terminated listing must be reported, not converted to a selected object.
	items := make(chan minio.ObjectInfo, 1)
	items <- minio.ObjectInfo{Err: ctx.Err()}
	close(items)
	_, err := uniqueS3Match(items, "engine/*.tar.gz")
	if err != context.Canceled {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestUniqueS3Match(t *testing.T) {
	for _, test := range []struct {
		name    string
		keys    []string
		want    string
		failure bool
	}{
		{"one", []string{"engine/a.tar.gz", "engine/a.tar.gz.sha256"}, "engine/a.tar.gz", false},
		{"none", []string{"other/a.tar.gz"}, "", true},
		{"ambiguous", []string{"engine/a.tar.gz", "engine/b.tar.gz"}, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			items := make(chan minio.ObjectInfo, len(test.keys))
			for _, key := range test.keys {
				items <- minio.ObjectInfo{Key: key}
			}
			close(items)
			got, err := uniqueS3Match(items, "engine/*.tar.gz")
			if (err != nil) != test.failure || got.Key != test.want {
				t.Fatalf("got %q err=%v", got.Key, err)
			}
		})
	}
}
