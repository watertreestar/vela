package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/nomad"
	"vela/conductor/internal/store"
)

func TestUploadRetentionHoldPreventsExpirationOnDownload(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewJSONStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	artifacts, err := artifact.NewStore(config.Config{DataDir: dir, ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(st, nomad.DryRunScheduler{}, artifacts)

	// Upload a real file through local artifact store so ServeUpload works
	now := time.Now().UTC()
	expiredAt := now.Add(-48 * time.Hour)
	rec := domain.UploadRecord{
		ID:              "upl_held_1",
		FileName:        "lsap-setup.exe",
		URI:             "local-upload://upl_held_1/lsap-setup.exe",
		DownloadURL:     "/api/uploads/upl_held_1/download",
		SHA256:          strings.Repeat("a", 64),
		Size:            12,
		DownloadPolicy:  "public",
		RetentionDays:   30,
		ExpiresAt:       &expiredAt,
		RetentionStatus: "active",
		CreatedAt:       now.Add(-40 * 24 * time.Hour),
	}
	if err := st.SaveUploadRecord(rec); err != nil {
		t.Fatal(err)
	}

	// Without hold -> 410 Gone (ARTIFACT_EXPIRED)
	req := httptest.NewRequest(http.MethodGet, "/api/uploads/upl_held_1/download", nil)
	res := httptest.NewRecorder()
	srv.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusGone {
		t.Fatalf("expected 410 for expired upload without hold, got %d", res.Code)
	}

	// With retention hold -> not expired (held); download proceeds past expiration gate
	if err := st.SetUploadRetentionHold([]string{"upl_held_1"}, "rel_240", "", true); err != nil {
		t.Fatal(err)
	}
	updated, err := st.ReadUpload("upl_held_1")
	if err != nil {
		t.Fatal(err)
	}
	if status := uploadRetentionStatus(updated, now); status != "held" {
		t.Fatalf("expected retention status held, got %s", status)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/uploads/upl_held_1/download", nil)
	res2 := httptest.NewRecorder()
	srv.Routes().ServeHTTP(res2, req2)
	if res2.Code == http.StatusGone {
		t.Fatalf("expected held upload not to return 410 Gone, got %d", res2.Code)
	}
}
