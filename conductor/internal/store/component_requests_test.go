package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

type componentStoreFixture struct {
	store      Store
	restart    func() Store
	seedLegacy func([]byte)
	readLegacy func() []byte
}

func jsonComponentFixture(t *testing.T) componentStoreFixture {
	t.Helper()
	dir := t.TempDir()
	open := func() Store {
		st, err := NewJSONStore(dir, filepath.Join(dir, "products"))
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	legacyFile := filepath.Join(dir, "component_versions.json")
	return componentStoreFixture{
		store: open(), restart: open,
		seedLegacy: func(raw []byte) {
			if err := os.WriteFile(legacyFile, raw, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		readLegacy: func() []byte {
			raw, err := os.ReadFile(legacyFile)
			if err != nil {
				t.Fatal(err)
			}
			return raw
		},
	}
}

var componentTestTime = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func componentTestRequest(id string) domain.ComponentBuildRequest {
	return domain.ComponentBuildRequest{
		ID: id, IdempotencyKey: "key-" + id, RequestHash: "hash-" + id,
		ProviderID: "gitlab-test", ProjectID: 42, ProjectPath: "org/components", Ref: "main", CommitSHA: strings.Repeat("c", 40),
		Expected:  []domain.ComponentExpectedOutput{{ComponentID: "engine", Version: "2", Platform: "linux-amd64"}, {ComponentID: "cli", Version: "2", Platform: "linux-amd64"}},
		Variables: map[string]string{"BUILD_MODE": "release"}, InputProviderID: "storage-input", OutputPrefix: "requests/" + id + "/",
		ManifestKey: "requests/" + id + "/outputs.json", PipelineID: 12, JobID: 34,
		Status: "verifying", CreatedBy: "operator", CreatedAt: componentTestTime, Deadline: componentTestTime.Add(time.Hour),
	}
}

func componentTestVersions(request domain.ComponentBuildRequest) []domain.ComponentVersion {
	versions := make([]domain.ComponentVersion, 0, len(request.Expected))
	for _, expected := range request.Expected {
		key := request.OutputPrefix + expected.ComponentID + ".tar"
		versions = append(versions, domain.ComponentVersion{
			ID: request.ID + "-" + expected.ComponentID, ProviderID: request.InputProviderID, Bucket: "components", RequestID: request.ID,
			Output:       domain.ComponentOutput{ComponentID: expected.ComponentID, Version: expected.Version, Platform: expected.Platform, ObjectKey: key, SHA256: strings.Repeat("a", 64), Size: 10},
			GitLab:       &domain.GitLabOutputClaim{ProjectID: request.ProjectID, Commit: request.CommitSHA, PipelineID: request.PipelineID, JobID: request.JobID},
			RegisteredAt: componentTestTime, Location: &domain.UploadLocation{ProviderID: request.InputProviderID, Backend: "s3", ObjectKey: key},
			Verification: &domain.ComponentVerification{Status: "verified", VerifiedAt: componentTestTime, ManifestKey: request.ManifestKey},
		})
	}
	return versions
}

func requireComponentCode(t *testing.T, err error, code string) {
	t.Helper()
	var app *apperr.AppError
	if !errors.As(err, &app) || app.Code != code || app.Kind != apperr.KindBusiness {
		t.Fatalf("want business %s, got %v", code, err)
	}
}

func runComponentStoreTests(t *testing.T, fixture func(*testing.T) componentStoreFixture) {
	t.Run("ExactIdempotencyAndRestart", func(t *testing.T) {
		f := fixture(t)
		request := componentTestRequest("original")
		stored, created, err := f.store.CreateComponentBuildRequest(request)
		if err != nil || !created || stored.Revision != 1 {
			t.Fatalf("create: %+v %v %v", stored, created, err)
		}
		replay := request
		replay.ID = "different-generated-id"
		replayed, created, err := f.restart().CreateComponentBuildRequest(replay)
		if err != nil || created || !reflect.DeepEqual(replayed, stored) {
			t.Fatalf("replay did not retain original: %+v %v %v", replayed, created, err)
		}
		replay.RequestHash += " "
		_, _, err = f.store.CreateComponentBuildRequest(replay)
		requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
		requests, err := f.restart().ListComponentBuildRequests()
		if err != nil || len(requests) != 1 || !reflect.DeepEqual(requests[0], stored) {
			t.Fatalf("restart requests: %+v %v", requests, err)
		}
		_, err = f.store.ReadComponentBuildRequest("missing")
		requireComponentCode(t, err, "COMPONENT_REQUEST_NOT_FOUND")
		_, err = f.store.UpdateComponentBuildRequest("missing", 1, func(*domain.ComponentBuildRequest) error { return nil })
		requireComponentCode(t, err, "COMPONENT_REQUEST_NOT_FOUND")
		_, err = f.store.CommitComponentBuildOutputs("missing", 1, nil)
		requireComponentCode(t, err, "COMPONENT_REQUEST_NOT_FOUND")
	})

	t.Run("CanceledRevisionDefeatsStaleAdoption", func(t *testing.T) {
		f := fixture(t)
		request, _, err := f.store.CreateComponentBuildRequest(componentTestRequest("cancel"))
		if err != nil {
			t.Fatal(err)
		}
		canceled, err := f.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(r *domain.ComponentBuildRequest) error { r.Status = "canceled"; return nil })
		if err != nil || canceled.Revision != request.Revision+1 {
			t.Fatalf("cancel: %+v %v", canceled, err)
		}
		for _, revision := range []int{request.Revision, canceled.Revision, 0} {
			_, err = f.store.CommitComponentBuildOutputs(request.ID, revision, componentTestVersions(request))
			requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
		}
		_, err = f.store.UpdateComponentBuildRequest(request.ID, canceled.Revision, func(r *domain.ComponentBuildRequest) error { r.Status = "verifying"; return nil })
		requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
		canceled, err = f.store.UpdateComponentBuildRequest(request.ID, canceled.Revision, func(r *domain.ComponentBuildRequest) error { r.CancellationError = "GitLab unavailable"; return nil })
		if err != nil || canceled.Status != "canceled" {
			t.Fatalf("cancel diagnostic: %+v %v", canceled, err)
		}
		rows, err := f.restart().ListComponentVersions()
		if err != nil || len(rows) != 0 {
			t.Fatalf("canceled outputs visible: %+v %v", rows, err)
		}
	})

	t.Run("AllExpectedOutputsOrNone", func(t *testing.T) {
		f := fixture(t)
		request, _, err := f.store.CreateComponentBuildRequest(componentTestRequest("adopt"))
		if err != nil {
			t.Fatal(err)
		}
		versions := componentTestVersions(request)
		for _, invalid := range [][]domain.ComponentVersion{versions[:1], {versions[0], versions[0]}, {versions[0], func() domain.ComponentVersion { v := versions[1]; v.Output.SHA256 = "invalid"; return v }()}} {
			if _, err := f.store.CommitComponentBuildOutputs(request.ID, request.Revision, invalid); err == nil {
				t.Fatal("invalid output set accepted")
			}
			rows, err := f.restart().ListComponentVersions()
			if err != nil || len(rows) != 0 {
				t.Fatalf("partial output set visible: %+v %v", rows, err)
			}
			current, err := f.store.ReadComponentBuildRequest(request.ID)
			if err != nil || current.Revision != request.Revision || current.Status != "verifying" {
				t.Fatalf("failed adoption changed request: %+v %v", current, err)
			}
		}
		completed, err := f.store.CommitComponentBuildOutputs(request.ID, request.Revision, versions)
		if err != nil || completed.Status != "succeeded" || completed.Revision != request.Revision+1 {
			t.Fatalf("adopt: %+v %v", completed, err)
		}
		restarted := f.restart()
		rows, err := restarted.ListComponentVersions()
		if err != nil || len(rows) != 2 {
			t.Fatalf("completed catalog: %+v %v", rows, err)
		}
		current, err := restarted.ReadComponentBuildRequest(request.ID)
		if err != nil || current.Status != "succeeded" {
			t.Fatalf("completed request lost: %+v %v", current, err)
		}
		_, err = restarted.UpdateComponentBuildRequest(request.ID, completed.Revision, func(r *domain.ComponentBuildRequest) error { r.Status = "canceled"; return nil })
		requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
	})

	t.Run("ImmutableLegacyAndCrossGenerationConflicts", func(t *testing.T) {
		f := fixture(t)
		request := componentTestRequest("legacy")
		versions := componentTestVersions(request)
		legacy := versions[1]
		legacy.ID, legacy.RequestID = "", ""
		legacy.Location, legacy.Verification, legacy.GitLab = nil, nil, nil
		raw, err := json.MarshalIndent([]domain.ComponentVersion{legacy}, "  ", "    ")
		if err != nil {
			t.Fatal(err)
		}
		f.seedLegacy(raw)
		original := f.readLegacy()
		stored, _, err := f.store.CreateComponentBuildRequest(request)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.store.CommitComponentBuildOutputs(stored.ID, stored.Revision, versions)
		requireComponentCode(t, err, "COMPONENT_VERSION_CONFLICT")
		if !errors.Is(err, ErrComponentVersionConflict) {
			t.Fatalf("legacy error compatibility lost: %v", err)
		}
		rows, err := f.store.ListComponentVersions()
		if err != nil || len(rows) != 1 || !reflect.DeepEqual(rows[0], legacy) {
			t.Fatalf("partial adoption or legacy mutation: %+v %v", rows, err)
		}
		created, err := f.store.RegisterComponentVersion(legacy)
		if err != nil || created {
			t.Fatalf("legacy replay: %v %v", created, err)
		}
		candidate := legacy
		candidate.Output.Version = "3"
		created, err = f.store.RegisterComponentVersion(candidate)
		if err != nil || !created {
			t.Fatalf("new internal registration: %v %v", created, err)
		}
		if !bytes.Equal(original, f.readLegacy()) {
			t.Fatal("historical catalog document was rewritten")
		}
		rows, err = f.restart().ListComponentVersions()
		if err != nil || len(rows) != 2 {
			t.Fatalf("merged catalog after restart: %+v %v", rows, err)
		}
	})

	t.Run("InternalRegistrationCannotBypassNewIdentity", func(t *testing.T) {
		f := fixture(t)
		request, _, err := f.store.CreateComponentBuildRequest(componentTestRequest("immutable"))
		if err != nil {
			t.Fatal(err)
		}
		versions := componentTestVersions(request)
		if _, err := f.store.CommitComponentBuildOutputs(request.ID, request.Revision, versions); err != nil {
			t.Fatal(err)
		}
		mutations := []func(*domain.ComponentVersion){
			func(v *domain.ComponentVersion) { v.Output.SHA256 = strings.Repeat("b", 64) },
			func(v *domain.ComponentVersion) { v.Output.Size++ },
			func(v *domain.ComponentVersion) {
				v.Output.ObjectKey += ".other"
				v.Location.ObjectKey = v.Output.ObjectKey
			},
			func(v *domain.ComponentVersion) { v.Output.VersionID = "other"; v.Location.VersionID = "other" },
			func(v *domain.ComponentVersion) { v.ProviderID = "storage-other"; v.Location.ProviderID = v.ProviderID },
			func(v *domain.ComponentVersion) { v.Location.Backend = "astrum" },
			func(v *domain.ComponentVersion) { v.GitLab.Commit = strings.Repeat("b", 40) },
			func(v *domain.ComponentVersion) { v.Output.Version = "another-identity-with-the-same-id" },
		}
		for _, mutate := range mutations {
			candidate := componentTestVersions(request)[0]
			mutate(&candidate)
			_, err := f.store.RegisterComponentVersion(candidate)
			requireComponentCode(t, err, "COMPONENT_VERSION_CONFLICT")
			if !errors.Is(err, ErrComponentVersionConflict) {
				t.Fatalf("lost conflict sentinel: %v", err)
			}
		}
		candidate := versions[0]
		candidate.RegisteredAt = candidate.RegisteredAt.Add(time.Hour)
		created, err := f.store.RegisterComponentVersion(candidate)
		if err != nil || created {
			t.Fatalf("verified replay: %v %v", created, err)
		}
	})

	t.Run("ConditionalImmutableAndCallbackRollback", func(t *testing.T) {
		f := fixture(t)
		request, _, err := f.store.CreateComponentBuildRequest(componentTestRequest("conditional"))
		if err != nil {
			t.Fatal(err)
		}
		for _, revision := range []int{0, request.Revision + 1} {
			_, err := f.store.UpdateComponentBuildRequest(request.ID, revision, func(r *domain.ComponentBuildRequest) error { r.Status = "failed"; return nil })
			requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
		}
		for _, update := range []func(*domain.ComponentBuildRequest) error{
			func(r *domain.ComponentBuildRequest) error { r.Expected[0].Version = "injected"; return nil },
			func(r *domain.ComponentBuildRequest) error { r.Variables["BUILD_MODE"] = "injected"; return nil },
			func(r *domain.ComponentBuildRequest) error { r.Status = "succeeded"; return nil },
		} {
			_, err := f.store.UpdateComponentBuildRequest(request.ID, request.Revision, update)
			requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
		}
		callbackError := errors.New("update rejected")
		_, err = f.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(r *domain.ComponentBuildRequest) error { r.Expected[0].Version = "injected"; return callbackError })
		if !errors.Is(err, callbackError) {
			t.Fatalf("callback error lost: %v", err)
		}
		current, err := f.restart().ReadComponentBuildRequest(request.ID)
		if err != nil || !reflect.DeepEqual(current, request) {
			t.Fatalf("failed updates changed stored request: %+v %v", current, err)
		}
	})

	t.Run("EvidenceMismatchAndFailedTerminalProtection", func(t *testing.T) {
		f := fixture(t)
		request, _, err := f.store.CreateComponentBuildRequest(componentTestRequest("evidence"))
		if err != nil {
			t.Fatal(err)
		}
		mutations := []func(*domain.ComponentVersion){
			func(v *domain.ComponentVersion) { v.RequestID = "another-request" },
			func(v *domain.ComponentVersion) { v.GitLab.ProjectID++ },
			func(v *domain.ComponentVersion) { v.GitLab.Commit = strings.Repeat("b", 40) },
			func(v *domain.ComponentVersion) { v.GitLab.PipelineID++ },
			func(v *domain.ComponentVersion) { v.GitLab.JobID++ },
			func(v *domain.ComponentVersion) { v.Verification.ManifestKey = "another/outputs.json" },
			func(v *domain.ComponentVersion) { v.ProviderID = "storage-other"; v.Location.ProviderID = v.ProviderID },
		}
		for _, mutate := range mutations {
			versions := componentTestVersions(request)
			mutate(&versions[1])
			_, err := f.store.CommitComponentBuildOutputs(request.ID, request.Revision, versions)
			requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
			rows, err := f.store.ListComponentVersions()
			if err != nil || len(rows) != 0 {
				t.Fatalf("mismatched evidence published a prefix: %+v %v", rows, err)
			}
		}
		failed, err := f.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(r *domain.ComponentBuildRequest) error {
			r.Status = "failed"
			r.ErrorCode = "MANIFEST_INVALID"
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.store.UpdateComponentBuildRequest(request.ID, failed.Revision, func(r *domain.ComponentBuildRequest) error { r.Status = "verifying"; return nil })
		requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
		_, err = f.store.CommitComponentBuildOutputs(request.ID, failed.Revision, componentTestVersions(request))
		requireComponentCode(t, err, "COMPONENT_REQUEST_CONFLICT")
	})

	t.Run("CancellationLockWinsConcurrentAdoption", func(t *testing.T) {
		f := fixture(t)
		request, _, err := f.store.CreateComponentBuildRequest(componentTestRequest("cancel-interleaving"))
		if err != nil {
			t.Fatal(err)
		}
		locked := make(chan struct{})
		release := make(chan struct{})
		cancellation := make(chan error, 1)
		go func() {
			_, err := f.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(r *domain.ComponentBuildRequest) error {
				close(locked)
				<-release
				r.Status = "canceled"
				return nil
			})
			cancellation <- err
		}()
		<-locked
		adoptionStarted := make(chan struct{})
		adoption := make(chan error, 1)
		go func() {
			close(adoptionStarted)
			_, err := f.store.CommitComponentBuildOutputs(request.ID, request.Revision, componentTestVersions(request))
			adoption <- err
		}()
		<-adoptionStarted
		close(release)
		if err := <-cancellation; err != nil {
			t.Fatal(err)
		}
		requireComponentCode(t, <-adoption, "COMPONENT_REQUEST_CONFLICT")
		rows, err := f.restart().ListComponentVersions()
		if err != nil || len(rows) != 0 {
			t.Fatalf("cancellation race published outputs: %+v %v", rows, err)
		}
		current, err := f.store.ReadComponentBuildRequest(request.ID)
		if err != nil || current.Status != "canceled" || current.Revision != request.Revision+1 {
			t.Fatalf("cancellation race lost terminal state: %+v %v", current, err)
		}
	})

	t.Run("InputAndOutputSettingsAreIndependent", func(t *testing.T) {
		f := fixture(t)
		if _, exists, err := f.store.ReadComponentInputStorageSettings(); err != nil || exists {
			t.Fatalf("initial input settings: %v %v", exists, err)
		}
		output := domain.ArtifactStorageSettings{Backend: "s3", Endpoint: "output.example.test", Bucket: "output", AccessKeySecretRef: "secret:output-access", SecretKeySecretRef: "secret:output-secret", UpdatedAt: componentTestTime}
		input := domain.ArtifactStorageSettings{Backend: "astrum", Endpoint: "https://input.example.test", Repository: "components", AuthMode: "bearer", SecretRef: "secret:input", UpdatedAt: componentTestTime}
		if err := f.store.WriteArtifactStorageSettings(output); err != nil {
			t.Fatal(err)
		}
		if err := f.store.WriteComponentInputStorageSettings(input); err != nil {
			t.Fatal(err)
		}
		restarted := f.restart()
		actual, exists, err := restarted.ReadComponentInputStorageSettings()
		if err != nil || !exists || !reflect.DeepEqual(actual, input) {
			t.Fatalf("input settings: %+v %v %v", actual, exists, err)
		}
		actual, exists, err = restarted.ReadArtifactStorageSettings()
		if err != nil || !exists || !reflect.DeepEqual(actual, output) {
			t.Fatalf("output settings changed: %+v %v %v", actual, exists, err)
		}
		if err := restarted.WriteComponentInputStorageSettings(domain.ArtifactStorageSettings{}); err != nil {
			t.Fatal(err)
		}
		actual, exists, err = restarted.ReadArtifactStorageSettings()
		if err != nil || !exists || !reflect.DeepEqual(actual, output) {
			t.Fatalf("disabling input changed output: %+v %v %v", actual, exists, err)
		}
	})
}

func TestJSONComponentDeliveryLedger(t *testing.T) {
	runComponentStoreTests(t, jsonComponentFixture)
}
