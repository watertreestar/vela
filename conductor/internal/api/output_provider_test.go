package api

import (
	"fmt"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

// Models a default switch while retaining configured historical stores.
type switchingOutputStore struct {
	*artifact.Store
	providers map[string]*artifact.Store
}

func (s *switchingOutputStore) SaveUploadToProvider(id string, f multipart.File, h *multipart.FileHeader) (domain.UploadRecord, error) {
	store := s.providers[id]
	if store == nil {
		return domain.UploadRecord{}, fmt.Errorf("provider unavailable")
	}
	return store.SaveUpload(f, h)
}
func (s *switchingOutputStore) ReadUploadRecord(record domain.UploadRecord) ([]byte, error) {
	store := s.providers[record.Location.ProviderID]
	if store == nil {
		return nil, fmt.Errorf("provider unavailable")
	}
	return store.ReadUploadRecord(record)
}

func TestAttemptPinsOutputBeforeDefaultSwitch(t *testing.T) {
	st, _ := newTestServerStore(t)
	old, err := artifact.NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := artifact.NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	artifacts := &switchingOutputStore{Store: old, providers: map[string]*artifact.Store{old.OutputProviderID(): old, next.OutputProviderID(): next}}
	server := NewServerWithAuth(st, &fakeScheduler{}, artifacts, testAuthConfig())
	now := time.Now().UTC()
	if err = st.SaveBuild(domain.Build{ID: "pin-output", Target: "linux", Status: domain.BuildPendingApproval, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	build, _, err := server.prepareDispatch("pin-output", domain.BuildPendingApproval)
	if err != nil {
		t.Fatal(err)
	}
	if build.OutputProviderID != old.OutputProviderID() {
		t.Fatal("dispatch did not pin provider")
	}
	if _, err = st.UpdateBuild(build.ID, func(b *domain.Build) error { b.Status = domain.BuildQueued; return nil }); err != nil {
		t.Fatal(err)
	}
	artifacts.Store = next // switch before even the first output
	routes := server.Routes()
	headers := runnerExecutionHeaders(t, build, now)
	response := doRequestWithHeaders(t, routes, http.MethodPost, "/api/runner/tasks/pin-output/claim", `{}`, headers)
	assertStatus(t, response, http.StatusOK)
	response = runnerMultipartRequest(t, routes, "/api/runner/tasks/pin-output/artifacts/final", "result.tar.gz", []byte("original"), headers)
	assertStatus(t, response, http.StatusCreated)
	var final domain.UploadRecord
	decodeJSON(t, response, &final)
	if final.Location.ProviderID != build.OutputProviderID {
		t.Fatal("final followed new default")
	}
	response = runnerMultipartRequest(t, routes, "/api/runner/tasks/pin-output/artifacts/checksum", "result.tar.gz.sha256", []byte(final.SHA256+"  result.tar.gz\n"), headers)
	assertStatus(t, response, http.StatusCreated)
	var checksum domain.UploadRecord
	decodeJSON(t, response, &checksum)
	if checksum.Location.ProviderID != build.OutputProviderID {
		t.Fatal("checksum followed new default")
	}
	response = doRequestWithHeaders(t, routes, http.MethodPost, "/api/runner/tasks/pin-output/complete", `{"status":"succeeded"}`, headers)
	assertStatus(t, response, http.StatusOK)
	// Unknown target must not create a file on the new default.
	delete(artifacts.providers, build.OutputProviderID)
	if _, err = server.saveRunnerOutput(build, nil, nil); err == nil {
		t.Fatal("unknown target silently fell back")
	}
	// A retry is a new attempt and may pin the new default, preserving old evidence.
	if _, err = st.UpdateBuild(build.ID, func(b *domain.Build) error { b.Status = domain.BuildFailed; return nil }); err != nil {
		t.Fatal(err)
	}
	retried, _, err := server.prepareDispatch(build.ID, domain.BuildFailed)
	if err != nil {
		t.Fatal(err)
	}
	if retried.OutputProviderID != next.OutputProviderID() || len(retried.AttemptHistory) != 1 || retried.AttemptHistory[0].OutputProviderID != old.OutputProviderID() {
		t.Fatal("retry target/history incorrect")
	}
}
