package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

// Requests and newly registered versions share one atomic document. Historical
// component_versions.json / component-versions-v1 are read-only inputs.
type componentLedger struct {
	Requests []domain.ComponentBuildRequest `json:"requests"`
	Versions []domain.ComponentVersion      `json:"versions"`
}

func componentRequestConflict(message string) error {
	return apperr.Business("COMPONENT_REQUEST_CONFLICT", message)
}

func componentVersionConflict() error {
	return apperr.Wrap(ErrComponentVersionConflict, apperr.KindBusiness, "COMPONENT_VERSION_CONFLICT", ErrComponentVersionConflict.Error())
}

func componentRequestIndex(ledger componentLedger, id string) (int, error) {
	for i := range ledger.Requests {
		if ledger.Requests[i].ID == id {
			return i, nil
		}
	}
	return -1, apperr.Business("COMPONENT_REQUEST_NOT_FOUND", "component build request not found")
}

func createComponentRequest(ledger *componentLedger, request domain.ComponentBuildRequest) (domain.ComponentBuildRequest, bool, error) {
	if request.ID == "" || request.RequestHash == "" {
		return domain.ComponentBuildRequest{}, false, componentRequestConflict("request ID and exact request hash are required")
	}
	for _, old := range ledger.Requests {
		if request.IdempotencyKey != "" && old.IdempotencyKey == request.IdempotencyKey {
			if old.RequestHash != request.RequestHash {
				return domain.ComponentBuildRequest{}, false, componentRequestConflict("idempotency key was used with a different request hash")
			}
			return old, false, nil
		}
	}
	for _, old := range ledger.Requests {
		if old.ID == request.ID {
			return domain.ComponentBuildRequest{}, false, componentRequestConflict("component build request ID already exists")
		}
	}
	if request.Terminal() || len(request.Expected) == 0 {
		return domain.ComponentBuildRequest{}, false, componentRequestConflict("new requests must be nonterminal and declare expected outputs")
	}
	seen := make(map[domain.ComponentExpectedOutput]bool, len(request.Expected))
	for _, expected := range request.Expected {
		for _, field := range []string{expected.ComponentID, expected.Version, expected.Platform} {
			if field == "" || strings.TrimSpace(field) != field || strings.ContainsAny(field, "\x00\r\n") {
				return domain.ComponentBuildRequest{}, false, componentRequestConflict("expected output identities must be nonempty trimmed strings")
			}
		}
		if seen[expected] {
			return domain.ComponentBuildRequest{}, false, componentRequestConflict("duplicate expected output identity")
		}
		seen[expected] = true
	}
	request.Revision = 1
	if request.Status == "" {
		request.Status = "queued"
	}
	if request.CreatedAt.IsZero() {
		request.CreatedAt = time.Now().UTC()
	}
	request.UpdatedAt = request.CreatedAt
	ledger.Requests = append(ledger.Requests, request)
	return request, true, nil
}

func cloneComponentRequest(request domain.ComponentBuildRequest) domain.ComponentBuildRequest {
	request.Expected = append([]domain.ComponentExpectedOutput(nil), request.Expected...)
	if request.Variables != nil {
		variables := make(map[string]string, len(request.Variables))
		for key, value := range request.Variables {
			variables[key] = value
		}
		request.Variables = variables
	}
	return request
}

func updateComponentRequest(ledger *componentLedger, id string, revision int, update func(*domain.ComponentBuildRequest) error) (domain.ComponentBuildRequest, error) {
	index, err := componentRequestIndex(*ledger, id)
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	current := ledger.Requests[index]
	if revision != current.Revision {
		return domain.ComponentBuildRequest{}, componentRequestConflict("component build request revision changed")
	}
	candidate := cloneComponentRequest(current)
	if err := update(&candidate); err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	// Only coordinator progress fields may change. The immutable submission and
	// expected output identities also define the idempotency hash.
	identity := candidate
	identity.Revision = current.Revision
	identity.UpdatedAt = current.UpdatedAt
	identity.Status = current.Status
	identity.ManifestKey = current.ManifestKey
	identity.PipelineID = current.PipelineID
	identity.JobID = current.JobID
	identity.ErrorCode = current.ErrorCode
	identity.Message = current.Message
	identity.CancellationError = current.CancellationError
	if !reflect.DeepEqual(identity, current) {
		return domain.ComponentBuildRequest{}, componentRequestConflict("component build request identity is immutable")
	}
	if candidate.Status == "" || (candidate.Status == "succeeded" && current.Status != "succeeded") {
		return domain.ComponentBuildRequest{}, componentRequestConflict("success requires atomic verified output adoption")
	}
	if current.Terminal() {
		// A canceled request may acquire an external cancellation diagnostic,
		// but no terminal request can be resurrected or have its result changed.
		terminal := candidate
		terminal.CancellationError = current.CancellationError
		terminal.Revision = current.Revision
		terminal.UpdatedAt = current.UpdatedAt
		if !reflect.DeepEqual(terminal, current) || (current.Status != "canceled" && candidate.CancellationError != current.CancellationError) {
			return domain.ComponentBuildRequest{}, componentRequestConflict("terminal component build request cannot transition")
		}
	}
	candidate.Revision = current.Revision + 1
	candidate.UpdatedAt = time.Now().UTC()
	ledger.Requests[index] = candidate
	return candidate, nil
}

func commitComponentOutputs(ledger *componentLedger, legacy []domain.ComponentVersion, id string, revision int, versions []domain.ComponentVersion) (domain.ComponentBuildRequest, error) {
	index, err := componentRequestIndex(*ledger, id)
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	request := ledger.Requests[index]
	if request.Revision != revision || request.Status != "verifying" {
		return domain.ComponentBuildRequest{}, componentRequestConflict("only the current verifying request can adopt outputs")
	}
	if len(versions) != len(request.Expected) {
		return domain.ComponentBuildRequest{}, componentRequestConflict("verified outputs must match the entire expected set")
	}
	expected := make(map[domain.ComponentExpectedOutput]bool, len(request.Expected))
	for _, output := range request.Expected {
		expected[output] = true
	}
	// Stage all rows locally: validation/conflicts must never publish a prefix.
	rows := append(append([]domain.ComponentVersion(nil), legacy...), ledger.Versions...)
	additions := make([]domain.ComponentVersion, 0, len(versions))
	for _, version := range versions {
		key := domain.ComponentExpectedOutput{ComponentID: version.Output.ComponentID, Version: version.Output.Version, Platform: version.Output.Platform}
		if !expected[key] {
			return domain.ComponentBuildRequest{}, componentRequestConflict("verified outputs contain an unexpected or duplicate identity")
		}
		delete(expected, key)
		if version.RequestID != request.ID || version.ProviderID != request.InputProviderID || version.Location == nil || version.Verification == nil || version.GitLab == nil || request.ManifestKey == "" || version.Verification.ManifestKey != request.ManifestKey || version.GitLab.ProjectID != request.ProjectID || version.GitLab.Commit != request.CommitSHA || version.GitLab.PipelineID != request.PipelineID || version.GitLab.JobID != request.JobID {
			return domain.ComponentBuildRequest{}, componentRequestConflict("verified output evidence does not match the request")
		}
		var created bool
		rows, created, err = registerComponent(rows, version)
		if err != nil {
			return domain.ComponentBuildRequest{}, err
		}
		if created {
			additions = append(additions, version)
		}
	}
	request.Status = "succeeded"
	request.ErrorCode = ""
	request.Message = ""
	request.Revision++
	request.UpdatedAt = time.Now().UTC()
	ledger.Versions = append(ledger.Versions, additions...)
	ledger.Requests[index] = request
	return request, nil
}

func sortComponentRequests(requests []domain.ComponentBuildRequest) {
	sort.Slice(requests, func(i, j int) bool {
		if !requests[i].CreatedAt.Equal(requests[j].CreatedAt) {
			return requests[i].CreatedAt.After(requests[j].CreatedAt)
		}
		return requests[i].ID < requests[j].ID
	})
}

func (s *JSONStore) componentLedgerFile() string {
	return filepath.Join(filepath.Dir(s.artifactStorageFile), "component_delivery_ledger.json")
}

func (s *JSONStore) readComponentLedger() (componentLedger, error) {
	payload, err := os.ReadFile(s.componentLedgerFile())
	if errors.Is(err, os.ErrNotExist) {
		return componentLedger{Requests: []domain.ComponentBuildRequest{}, Versions: []domain.ComponentVersion{}}, nil
	}
	if err != nil {
		return componentLedger{}, err
	}
	var ledger componentLedger
	err = json.Unmarshal(payload, &ledger)
	return ledger, err
}

func (s *JSONStore) CreateComponentBuildRequest(request domain.ComponentBuildRequest) (domain.ComponentBuildRequest, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ledger, err := s.readComponentLedger()
	if err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	request, created, err := createComponentRequest(&ledger, request)
	if err != nil || !created {
		return request, false, err
	}
	if err := writeJSONAtomic(s.componentLedgerFile(), ledger); err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	return request, true, nil
}

func (s *JSONStore) ReadComponentBuildRequest(id string) (domain.ComponentBuildRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ledger, err := s.readComponentLedger()
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	index, err := componentRequestIndex(ledger, id)
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	return ledger.Requests[index], nil
}

func (s *JSONStore) ListComponentBuildRequests() ([]domain.ComponentBuildRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ledger, err := s.readComponentLedger()
	sortComponentRequests(ledger.Requests)
	return ledger.Requests, err
}

func (s *JSONStore) UpdateComponentBuildRequest(id string, revision int, update func(*domain.ComponentBuildRequest) error) (domain.ComponentBuildRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ledger, err := s.readComponentLedger()
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	request, err := updateComponentRequest(&ledger, id, revision, update)
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	if err := writeJSONAtomic(s.componentLedgerFile(), ledger); err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	return request, nil
}

func (s *JSONStore) CommitComponentBuildOutputs(id string, revision int, versions []domain.ComponentVersion) (domain.ComponentBuildRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ledger, err := s.readComponentLedger()
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	legacy, err := s.readComponentVersions()
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	request, err := commitComponentOutputs(&ledger, legacy, id, revision, versions)
	if err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	if err := writeJSONAtomic(s.componentLedgerFile(), ledger); err != nil {
		return domain.ComponentBuildRequest{}, err
	}
	return request, nil
}
