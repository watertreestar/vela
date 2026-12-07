package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

type componentStorageManager interface {
	InputStorageSettings() domain.ArtifactStorageSettings
	InputProviderID() (string, error)
	TestInputStorageSettings(domain.ArtifactStorageSettings) error
	CommitInputStorageSettings(domain.ArtifactStorageSettings, func([]domain.StorageProviderSnapshot, domain.ArtifactStorageSettings) error) error
	StorageProviders() []domain.StorageProviderSnapshot
	ReadComponentManifest(context.Context, string, string) ([]byte, error)
	VerifyComponentObject(context.Context, domain.UploadLocation, string, int64) error
	ServeComponentVersion(http.ResponseWriter, *http.Request, domain.ComponentVersion) error
	ListComponentStorageObjects(context.Context, string) ([]domain.ComponentStorageObject, error)
	ServeComponentStorageObject(http.ResponseWriter, *http.Request, string) error
}

type componentGitLab interface {
	gitLabAutomationProvider
	GetGitLabCommit(string, string, string) (string, error)
	ReadGitLabPipeline(string, string, int64) (domain.GitLabPipeline, error)
	GitLabPipelineRequestID(string, string, int64) (string, error)
	FindGitLabRequestPipelines(string, string, string, string) ([]domain.GitLabPipeline, error)
	ReadGitLabJob(string, string, int64) (domain.GitLabJob, error)
	CancelGitLabPipeline(string, string, int64) error
}

type createComponentRequest struct {
	ProviderID string                           `json:"providerId"`
	Project    string                           `json:"project"`
	Ref        string                           `json:"ref"`
	Expected   []domain.ComponentExpectedOutput `json:"expected"`
	Variables  map[string]string                `json:"variables,omitempty"`
}

func decodeComponentJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid component request JSON", nil)
		return false
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "request must contain exactly one JSON value", nil)
		return false
	}
	return true
}

func (s Server) getComponentStorageSettings(w http.ResponseWriter, r *http.Request) {
	manager, ok := s.artifacts.(componentStorageManager)
	if !ok {
		writeAPIError(w, 503, "COMPONENT_STORAGE_UNAVAILABLE", "component storage is unavailable", nil)
		return
	}
	writeJSON(w, 200, manager.InputStorageSettings())
}

func (s Server) setComponentStorageSettings(w http.ResponseWriter, r *http.Request) {
	var settings domain.ArtifactStorageSettings
	if !decodeComponentJSON(w, r, &settings) {
		return
	}
	manager, ok := s.artifacts.(componentStorageManager)
	if !ok {
		writeAPIError(w, 503, "COMPONENT_STORAGE_UNAVAILABLE", "component storage is unavailable", nil)
		return
	}
	settings.Origin, settings.UpdatedAt = "managed", time.Now().UTC()
	var err error
	if strings.HasSuffix(r.URL.Path, "/test") {
		err = manager.TestInputStorageSettings(settings)
	} else {
		err = manager.CommitInputStorageSettings(settings, func(providers []domain.StorageProviderSnapshot, settings domain.ArtifactStorageSettings) error {
			if err := s.store.WriteStorageProviders(providers); err != nil {
				return err
			}
			return s.store.WriteComponentInputStorageSettings(settings)
		})
	}
	if err != nil {
		writeError(w, 400, err)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/test") {
		writeJSON(w, 200, map[string]string{"status": "ready"})
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "settings.component_storage.update", ResourceType: "system_setting", ResourceID: "component-storage", Status: "success", Summary: "component input storage updated", Metadata: map[string]string{"backend": settings.Backend}})
	writeJSON(w, 200, manager.InputStorageSettings())
}

func (s Server) effectiveComponentBuildPolicies() ([]domain.ComponentBuildPolicy, string, error) {
	if s.store != nil {
		settings, found, err := s.store.ReadComponentBuildPolicySettings()
		if err != nil {
			return nil, "", err
		}
		if found {
			items := settings.Policies
			if items == nil {
				items = []domain.ComponentBuildPolicy{}
			}
			return items, "managed", nil
		}
	}
	items := []domain.ComponentBuildPolicy{}
	for _, rule := range s.gitLabAutomationRules {
		if rule.AllowTrigger && len(rule.ComponentIDs) > 0 && len(rule.Platforms) > 0 {
			items = append(items, domain.ComponentBuildPolicy{
				ProviderID:   rule.ProviderID,
				Project:      rule.Project,
				Refs:         append([]string(nil), rule.Refs...),
				ComponentIDs: append([]string(nil), rule.ComponentIDs...),
				Platforms:    append([]string(nil), rule.Platforms...),
				VariableKeys: append([]string(nil), rule.VariableKeys...),
			})
		}
	}
	return items, "bootstrap", nil
}

func validateComponentBuildPolicies(items []domain.ComponentBuildPolicy) ([]domain.ComponentBuildPolicy, error) {
	if len(items) > 200 {
		return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", "at most 200 component build policies are allowed")
	}
	cleanList := func(raw []string, field string, minCount int, maxCount int, validateItem func(string) error) ([]string, error) {
		seen := map[string]bool{}
		out := make([]string, 0, len(raw))
		for _, value := range raw {
			trimmed := strings.TrimSpace(value)
			if trimmed == "" || len(trimmed) > 200 || strings.ContainsAny(trimmed, "\x00\r\n") {
				return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("invalid %s entry", field))
			}
			if validateItem != nil {
				if err := validateItem(trimmed); err != nil {
					return nil, err
				}
			}
			if !seen[trimmed] {
				seen[trimmed] = true
				out = append(out, trimmed)
			}
		}
		if len(out) < minCount || len(out) > maxCount {
			return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("%s must contain %d to %d items", field, minCount, maxCount))
		}
		return out, nil
	}
	cleaned := make([]domain.ComponentBuildPolicy, 0, len(items))
	for _, item := range items {
		providerID := strings.TrimSpace(item.ProviderID)
		project := strings.TrimSpace(item.Project)
		if providerID == "" || len(providerID) > 200 || strings.ContainsAny(providerID, "\x00\r\n") {
			return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", "providerId is required")
		}
		if project == "" || len(project) > 200 || strings.ContainsAny(project, "\x00\r\n") {
			return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", "project is required")
		}
		refs, err := cleanList(item.Refs, "refs", 1, 50, func(pattern string) error {
			if _, err := path.Match(pattern, ""); err != nil {
				return apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("invalid ref glob pattern %q", pattern))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		componentIDs, err := cleanList(item.ComponentIDs, "componentIds", 1, 100, nil)
		if err != nil {
			return nil, err
		}
		platforms, err := cleanList(item.Platforms, "platforms", 1, 20, nil)
		if err != nil {
			return nil, err
		}
		varKeys, err := cleanList(item.VariableKeys, "variableKeys", 0, 50, func(key string) error {
			if strings.HasPrefix(key, "VELA_") || strings.HasPrefix(key, "CI_") {
				return apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("reserved variable key prefix is not allowed: %q", key))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		cleaned = append(cleaned, domain.ComponentBuildPolicy{
			ProviderID:   providerID,
			Project:      project,
			Refs:         refs,
			ComponentIDs: componentIDs,
			Platforms:    platforms,
			VariableKeys: varKeys,
		})
	}
	return cleaned, nil
}

func (s Server) getComponentBuildPolicy(w http.ResponseWriter, r *http.Request) {
	items, origin, err := s.effectiveComponentBuildPolicies()
	if err != nil {
		writeError(w, 500, err)
		return
	}
	w.Header().Set("X-Vela-Policy-Origin", origin)
	writeJSON(w, 200, items)
}

func (s Server) setComponentBuildPolicy(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid component build policy payload", nil)
		return
	}
	trimmed := bytes.TrimSpace(body)
	var policies []domain.ComponentBuildPolicy
	if len(trimmed) > 0 && trimmed[0] == '[' {
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&policies); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid component build policy array", nil)
			return
		}
	} else {
		var wrapper struct {
			Policies []domain.ComponentBuildPolicy `json:"policies"`
		}
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&wrapper); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid component build policy JSON", nil)
			return
		}
		policies = wrapper.Policies
	}
	cleaned, err := validateComponentBuildPolicies(policies)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	settings := domain.ComponentBuildPolicySettings{
		Origin:    "managed",
		Policies:  cleaned,
		UpdatedAt: time.Now().UTC(),
	}
	if err := s.store.WriteComponentBuildPolicySettings(settings); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "settings.component_build_policy.update",
		ResourceType: "system_setting",
		ResourceID:   "component-build-policy",
		Status:       "success",
		Summary:      fmt.Sprintf("component build policies updated (%d rules)", len(cleaned)),
		Metadata:     map[string]string{"count": strconv.Itoa(len(cleaned))},
	})
	w.Header().Set("X-Vela-Policy-Origin", "managed")
	writeJSON(w, http.StatusOK, cleaned)
}

func (s Server) createComponentBuildRequest(w http.ResponseWriter, r *http.Request) {
	var input createComponentRequest
	if !decodeComponentJSON(w, r, &input) {
		return
	}
	request, _, err := s.prepareComponentBuildRequest(r, input, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, 400, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "component_request.create", ResourceType: "component_build_request", ResourceID: request.ID, Status: request.Status, Summary: "component build intent persisted"})
	writeJSON(w, http.StatusAccepted, request)
}

func (s Server) prepareComponentBuildRequest(r *http.Request, input createComponentRequest, key string) (domain.ComponentBuildRequest, bool, error) {
	input.ProviderID, input.Project, input.Ref = strings.TrimSpace(input.ProviderID), strings.TrimSpace(input.Project), strings.TrimSpace(input.Ref)
	if len(key) > 200 || strings.ContainsAny(key, "\x00\r\n") {
		return domain.ComponentBuildRequest{}, false, apperr.Validation("VALIDATION_INVALID_REQUEST", "invalid idempotency key")
	}
	if input.ProviderID == "" || input.Project == "" || input.Ref == "" || len(input.Expected) == 0 || len(input.Expected) > 100 || len(input.Variables) > 47 {
		return domain.ComponentBuildRequest{}, false, apperr.Validation("VALIDATION_INVALID_REQUEST", "provider, project, ref and 1 to 100 expected outputs are required")
	}
	seen := map[[3]string]bool{}
	for _, output := range input.Expected {
		if output.ComponentID == "" || output.Version == "" || output.Platform == "" || strings.EqualFold(output.Version, "latest") {
			return domain.ComponentBuildRequest{}, false, apperr.Validation("VALIDATION_INVALID_REQUEST", "expected output identity and explicit version required")
		}
		for _, field := range []string{output.ComponentID, output.Version, output.Platform} {
			if len(field) > 200 || strings.TrimSpace(field) != field || strings.ContainsAny(field, "\x00\r\n") {
				return domain.ComponentBuildRequest{}, false, apperr.Validation("VALIDATION_INVALID_REQUEST", "invalid expected output identity")
			}
		}
		identity := [3]string{output.ComponentID, output.Version, output.Platform}
		if seen[identity] {
			return domain.ComponentBuildRequest{}, false, apperr.Validation("VALIDATION_INVALID_REQUEST", "duplicate expected output")
		}
		seen[identity] = true
	}
	sort.Slice(input.Expected, func(i, j int) bool {
		a, b := input.Expected[i], input.Expected[j]
		return a.ComponentID+"\x00"+a.Version+"\x00"+a.Platform < b.ComponentID+"\x00"+b.Version+"\x00"+b.Platform
	})
	payload, _ := json.Marshal(input)
	digest := sha256.Sum256(payload)
	hash := hex.EncodeToString(digest[:])
	if key != "" {
		key = authActor(r) + ":" + key
		requests, err := s.store.ListComponentBuildRequests()
		if err != nil {
			return domain.ComponentBuildRequest{}, false, err
		}
		for _, old := range requests {
			if old.IdempotencyKey != key {
				continue
			}
			if old.RequestHash != hash {
				return domain.ComponentBuildRequest{}, false, apperr.Conflict("COMPONENT_REQUEST_CONFLICT", "idempotency key is already used by a different request")
			}
			return old, false, nil
		}
	}
	gitlab, ok := s.artifacts.(componentGitLab)
	if !ok {
		return domain.ComponentBuildRequest{}, false, apperr.Dependency("GITLAB_AUTOMATION_UNAVAILABLE", "GitLab component execution is unavailable", nil)
	}
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	project, err := gitlab.ResolveGitLabProject(input.ProviderID, input.Project)
	if err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	if !s.componentRequestAllowed(input, project) {
		return domain.ComponentBuildRequest{}, false, apperr.New(apperr.KindForbidden, "COMPONENT_BUILD_FORBIDDEN", "no controlled component rule allows these outputs, ref and variables")
	}
	commit, err := gitlab.GetGitLabCommit(input.ProviderID, strconv.FormatInt(project.ID, 10), input.Ref)
	if err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	storage, ok := s.artifacts.(componentStorageManager)
	if !ok {
		return domain.ComponentBuildRequest{}, false, apperr.Dependency("COMPONENT_STORAGE_UNAVAILABLE", "component storage is unavailable", nil)
	}
	providerID, err := storage.InputProviderID()
	if err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	if err := s.componentProviderGovernance(providerID); err != nil {
		return domain.ComponentBuildRequest{}, false, err
	}
	now := time.Now().UTC()
	id := "cr-" + randomID()
	request := domain.ComponentBuildRequest{ID: id, Revision: 1, IdempotencyKey: key, RequestHash: hash, ProviderID: input.ProviderID, ProjectID: project.ID, ProjectPath: project.PathWithNamespace, Ref: input.Ref, CommitSHA: commit, Expected: input.Expected, Variables: input.Variables, InputProviderID: providerID, OutputPrefix: path.Join(storage.InputStorageSettings().AllowedPrefix, "requests", id) + "/", Status: "queued", CreatedBy: authActor(r), CreatedAt: now, UpdatedAt: now, Deadline: now.Add(24 * time.Hour)}
	return s.store.CreateComponentBuildRequest(request)
}

func (s Server) componentRequestAllowed(input createComponentRequest, project domain.GitLabProject) bool {
	policies, _, err := s.effectiveComponentBuildPolicies()
	if err != nil {
		return false
	}
	for _, rule := range policies {
		if rule.ProviderID != input.ProviderID || (rule.Project != strconv.FormatInt(project.ID, 10) && rule.Project != project.PathWithNamespace) {
			continue
		}
		matched := false
		for _, pattern := range rule.Refs {
			if match, _ := path.Match(pattern, input.Ref); match {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		allowed := true
		for _, output := range input.Expected {
			if !containsString(rule.ComponentIDs, output.ComponentID) || !containsString(rule.Platforms, output.Platform) {
				allowed = false
			}
		}
		for key, value := range input.Variables {
			if !containsString(rule.VariableKeys, key) || strings.HasPrefix(key, "VELA_") || strings.HasPrefix(key, "CI_") || len(value) > 10_000 {
				allowed = false
			}
		}
		if allowed {
			return true
		}
	}
	return false
}

func (s Server) listComponentBuildRequests(w http.ResponseWriter, r *http.Request) {
	requests, err := s.store.ListComponentBuildRequests()
	if err != nil {
		writeError(w, 500, err)
		return
	}
	if requests == nil {
		requests = []domain.ComponentBuildRequest{}
	}
	writeJSON(w, 200, requests)
}

func (s Server) getComponentBuildRequest(w http.ResponseWriter, r *http.Request) {
	request, err := s.store.ReadComponentBuildRequest(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err)
		return
	}
	writeJSON(w, 200, request)
}

func (s Server) cancelComponentBuildRequest(w http.ResponseWriter, r *http.Request) {
	request, err := s.store.ReadComponentBuildRequest(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err)
		return
	}
	if request.Terminal() {
		writeAPIError(w, 409, "COMPONENT_REQUEST_CONFLICT", "request is already terminal", nil)
		return
	}
	request, err = s.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(next *domain.ComponentBuildRequest) error {
		next.Status = "canceled"
		next.Message = "canceled by " + authActor(r)
		if next.PipelineID == 0 && (request.Status == "submitting" || request.Status == "submission_unknown") {
			next.CancellationError = "pipeline identity is unconfirmed; external cancellation could not be attempted"
		}
		return nil
	})
	if err != nil {
		writeError(w, 409, err)
		return
	}
	// Persist cancellation before contacting GitLab; adoption can no longer win.
	if request.PipelineID > 0 {
		request = s.cancelExternalComponentPipeline(request)
	}
	s.recordAudit(r, domain.AuditEvent{Action: "component_request.cancel", ResourceType: "component_build_request", ResourceID: request.ID, Status: request.Status, Summary: "component cancellation persisted before external cancellation"})
	writeJSON(w, 200, request)
}

func (s Server) cancelExternalComponentPipeline(request domain.ComponentBuildRequest) domain.ComponentBuildRequest {
	gitlab, ok := s.artifacts.(componentGitLab)
	if !ok {
		return request
	}
	err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC())
	if err == nil {
		err = gitlab.CancelGitLabPipeline(request.ProviderID, strconv.FormatInt(request.ProjectID, 10), request.PipelineID)
	}
	if err != nil {
		diagnostic := fmt.Sprintf("Pipeline %d cancellation failed; request remains canceled", request.PipelineID)
		updated, updateErr := s.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(next *domain.ComponentBuildRequest) error { next.CancellationError = diagnostic; return nil })
		if updateErr == nil {
			return updated
		}
		request.CancellationError = diagnostic
	}
	return request
}

func (s Server) retryComponentBuildRequest(w http.ResponseWriter, r *http.Request) {
	old, err := s.store.ReadComponentBuildRequest(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err)
		return
	}
	if old.Status != "failed" && old.Status != "canceled" {
		writeAPIError(w, 409, "COMPONENT_REQUEST_CONFLICT", "only failed or canceled requests may be retried", nil)
		return
	}
	request, _, err := s.prepareComponentBuildRequest(r, createComponentRequest{old.ProviderID, strconv.FormatInt(old.ProjectID, 10), old.Ref, old.Expected, old.Variables}, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, 400, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "component_request.retry", ResourceType: "component_build_request", ResourceID: request.ID, Status: request.Status, Summary: "new component execution created", Metadata: map[string]string{"previousRequestId": old.ID}})
	writeJSON(w, 202, request)
}

func (s Server) failComponentBuildRequest(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Reason string `json:"reason"`
	}
	if !decodeComponentJSON(w, r, &input) {
		return
	}
	if len(strings.TrimSpace(input.Reason)) < 2 || len(input.Reason) > 500 {
		writeAPIError(w, 400, "VALIDATION_INVALID_REQUEST", "a reason of 2 to 500 characters is required", nil)
		return
	}
	request, err := s.store.ReadComponentBuildRequest(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err)
		return
	}
	if request.Status != "submission_unknown" {
		writeAPIError(w, 409, "COMPONENT_REQUEST_CONFLICT", "only unknown submissions can be resolved", nil)
		return
	}
	request, err = s.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(next *domain.ComponentBuildRequest) error {
		next.Status = "failed"
		next.ErrorCode = "COMPONENT_SUBMISSION_FAILED"
		next.Message = strings.TrimSpace(input.Reason)
		return nil
	})
	if err != nil {
		writeError(w, 409, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "component_request.fail", ResourceType: "component_build_request", ResourceID: request.ID, Status: request.Status, Summary: request.Message})
	writeJSON(w, 200, request)
}

func (s Server) bindComponentBuildPipeline(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PipelineID int64 `json:"pipelineId"`
	}
	if !decodeComponentJSON(w, r, &input) {
		return
	}
	request, err := s.store.ReadComponentBuildRequest(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err)
		return
	}
	if request.Status != "submission_unknown" || input.PipelineID <= 0 {
		writeAPIError(w, 409, "COMPONENT_REQUEST_CONFLICT", "unknown submission and positive pipeline ID required", nil)
		return
	}
	gitlab, ok := s.artifacts.(componentGitLab)
	if !ok {
		writeAPIError(w, 503, "GITLAB_AUTOMATION_UNAVAILABLE", "GitLab component execution is unavailable", nil)
		return
	}
	if err = s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		writeError(w, 409, err)
		return
	}
	pipelines, err := gitlab.FindGitLabRequestPipelines(request.ProviderID, strconv.FormatInt(request.ProjectID, 10), request.CommitSHA, request.ID)
	if err != nil {
		writeError(w, 502, err)
		return
	}
	if len(pipelines) != 1 || pipelines[0].ID != input.PipelineID {
		writeAPIError(w, 409, "COMPONENT_SUBMISSION_AMBIGUOUS", "pipeline must be the unique matching request execution", nil)
		return
	}
	request, err = s.bindComponentPipeline(request, pipelines[0])
	if err != nil {
		writeError(w, 409, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "component_request.bind_pipeline", ResourceType: "component_build_request", ResourceID: request.ID, Status: request.Status, Summary: "administrator resolved component pipeline identity"})
	writeJSON(w, 200, request)
}

func (s Server) componentProviderGovernance(id string) error {
	manager, ok := s.artifacts.(componentStorageManager)
	if !ok {
		return apperr.Dependency("COMPONENT_STORAGE_UNAVAILABLE", "component storage is unavailable", nil)
	}
	for _, provider := range manager.StorageProviders() {
		if provider.ID != id {
			continue
		}
		for _, ref := range []string{provider.Settings.SecretRef, provider.Settings.AccessKeySecretRef, provider.Settings.SecretKeySecretRef, provider.Settings.SessionTokenSecretRef} {
			if err := s.enforceConfiguredSecretReferenceGovernance(ref, time.Now().UTC()); err != nil {
				return err
			}
		}
		return nil
	}
	return apperr.Dependency("COMPONENT_STORAGE_UNAVAILABLE", "fixed component provider is unknown", nil)
}

func componentErrorCode(err error, fallback string) string {
	var app *apperr.AppError
	if errors.As(err, &app) && app.Code != "" {
		return app.Code
	}
	return fallback
}

// RunComponentBuildRequests is the single-instance restart coordinator. Every
// external submission is preceded by a durable submitting transition.
func (s Server) RunComponentBuildRequests(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	timer := time.NewTicker(interval)
	defer timer.Stop()
	for {
		if err := s.ReconcileComponentBuildRequests(ctx); err != nil {
			slog.Error("component request reconciliation failed", "code", componentErrorCode(err, "COMPONENT_RECONCILE_FAILED"))
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func (s Server) ReconcileComponentBuildRequests(ctx context.Context) error {
	if s.componentRequestMu != nil {
		s.componentRequestMu.Lock()
		defer s.componentRequestMu.Unlock()
	}
	requests, err := s.store.ListComponentBuildRequests()
	if err != nil {
		return err
	}
	var failures []error
	for _, request := range requests {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if request.Terminal() {
			continue
		}
		if err := s.reconcileComponentRequest(ctx, request); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s Server) componentTransition(request domain.ComponentBuildRequest, status, code, message string) (domain.ComponentBuildRequest, error) {
	return s.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(next *domain.ComponentBuildRequest) error {
		next.Status = status
		next.ErrorCode = code
		next.Message = message
		return nil
	})
}

func (s Server) componentFailure(request domain.ComponentBuildRequest, err error) error {
	_, updateErr := s.componentTransition(request, "failed", componentErrorCode(err, "COMPONENT_OUTPUT_VERIFICATION_FAILED"), safeComponentError(err))
	return updateErr
}

func safeComponentError(err error) string {
	var app *apperr.AppError
	if errors.As(err, &app) {
		return app.Message
	}
	return "component operation failed; no output was adopted"
}

func (s Server) bindComponentPipeline(request domain.ComponentBuildRequest, pipeline domain.GitLabPipeline) (domain.ComponentBuildRequest, error) {
	if pipeline.ID <= 0 || pipeline.ProjectID != request.ProjectID || !strings.EqualFold(pipeline.SHA, request.CommitSHA) {
		return domain.ComponentBuildRequest{}, apperr.Business("COMPONENT_SOURCE_MISMATCH", "pipeline does not match the fixed project and commit")
	}
	return s.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(next *domain.ComponentBuildRequest) error {
		next.PipelineID = pipeline.ID
		next.ManifestKey = request.OutputPrefix + strconv.FormatInt(pipeline.ID, 10) + "/outputs.json"
		next.Status = "running"
		next.ErrorCode = ""
		next.Message = ""
		return nil
	})
}

func (s Server) reconcileComponentRequest(ctx context.Context, request domain.ComponentBuildRequest) error {
	gitlab, ok := s.artifacts.(componentGitLab)
	storage, storageOK := s.artifacts.(componentStorageManager)
	if !ok || !storageOK {
		return nil
	}
	if !time.Now().Before(request.Deadline) && request.Status != "submission_unknown" && request.Status != "submitting" {
		return s.componentFailure(request, apperr.Business("COMPONENT_OUTPUTS_TIMEOUT", "component request deadline expired"))
	}
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		return s.componentFailure(request, err)
	}
	project := strconv.FormatInt(request.ProjectID, 10)
	switch request.Status {
	case "queued":
		commit, err := gitlab.GetGitLabCommit(request.ProviderID, project, request.Ref)
		if err != nil {
			return s.componentFailure(request, err)
		}
		if commit != request.CommitSHA {
			return s.componentFailure(request, apperr.Business("COMPONENT_SOURCE_MISMATCH", "controlled ref changed before submission; create a new request"))
		}
		request, err = s.componentTransition(request, "submitting", "", "")
		if err != nil {
			return err
		}
		variables := make(map[string]string, len(request.Variables)+3)
		for key, value := range request.Variables {
			variables[key] = value
		}
		expected, _ := json.Marshal(request.Expected)
		variables["VELA_COMPONENT_REQUEST_ID"] = request.ID
		variables["VELA_COMPONENT_OUTPUT_PREFIX"] = request.OutputPrefix
		variables["VELA_COMPONENT_OUTPUTS"] = string(expected)
		// GitLab supports branch/tag refs; validate the resulting exact SHA. A
		// moving branch is never silently accepted as the previously locked SHA.
		pipeline, err := gitlab.TriggerGitLabPipeline(request.ProviderID, project, request.Ref, variables)
		if err != nil {
			_, err = s.componentTransition(request, "submission_unknown", "COMPONENT_SUBMISSION_UNKNOWN", "submission result is unknown; automatic resubmission is disabled")
			return err
		}
		if pipeline.ProjectID != request.ProjectID || pipeline.SHA != request.CommitSHA {
			return s.componentFailure(request, apperr.Business("COMPONENT_SOURCE_MISMATCH", "submitted pipeline commit changed; outputs will not be adopted"))
		}
		_, err = s.bindComponentPipeline(request, pipeline)
		if err != nil {
			latest, readErr := s.store.ReadComponentBuildRequest(request.ID)
			if readErr == nil && latest.Status == "canceled" {
				// A cancellation during submission must also attempt external cancel.
				latest.PipelineID = pipeline.ID
				s.cancelExternalComponentPipeline(latest)
			}
		}
		return err
	case "submitting":
		_, err := s.componentTransition(request, "submission_unknown", "COMPONENT_SUBMISSION_UNKNOWN", "server restarted during pipeline submission; reconciling exact request marker")
		return err
	case "submission_unknown":
		pipelines, err := gitlab.FindGitLabRequestPipelines(request.ProviderID, project, request.CommitSHA, request.ID)
		if err != nil {
			return s.recordComponentWaitingError(request, err)
		}
		if len(pipelines) != 1 {
			return nil
		}
		_, err = s.bindComponentPipeline(request, pipelines[0])
		return err
	case "running", "awaiting_outputs", "verifying":
		pipeline, err := gitlab.ReadGitLabPipeline(request.ProviderID, project, request.PipelineID)
		if err != nil {
			return s.recordComponentWaitingError(request, err)
		}
		if pipeline.ProjectID != request.ProjectID || pipeline.SHA != request.CommitSHA {
			return s.componentFailure(request, apperr.Business("COMPONENT_SOURCE_MISMATCH", "bound pipeline no longer matches request provenance"))
		}
		if pipeline.Status == "failed" || pipeline.Status == "canceled" || pipeline.Status == "skipped" {
			return s.componentFailure(request, apperr.Business("COMPONENT_PIPELINE_FAILED", "bound pipeline did not succeed"))
		}
		if pipeline.Status != "success" {
			return nil
		}
		marker, err := gitlab.GitLabPipelineRequestID(request.ProviderID, project, request.PipelineID)
		if err != nil {
			return s.recordComponentWaitingError(request, err)
		}
		if marker != request.ID {
			return s.componentFailure(request, apperr.Business("COMPONENT_SOURCE_MISMATCH", "pipeline request marker does not match"))
		}
		if request.Status == "running" {
			request, err = s.componentTransition(request, "awaiting_outputs", "", "")
			if err != nil {
				return err
			}
		}
		if err := s.componentProviderGovernance(request.InputProviderID); err != nil {
			return s.componentFailure(request, err)
		}
		payload, err := storage.ReadComponentManifest(ctx, request.InputProviderID, request.ManifestKey)
		if err != nil {
			if componentErrorCode(err, "") == "COMPONENT_STORAGE_NOT_FOUND" {
				return nil
			}
			return s.componentFailure(request, err)
		}
		manifest, err := validateRequestManifest(payload, request, storage.StorageProviders())
		if err != nil {
			return s.componentFailure(request, err)
		}
		job, err := gitlab.ReadGitLabJob(request.ProviderID, project, manifest.GitLab.JobID)
		if err != nil {
			return s.recordComponentWaitingError(request, err)
		}
		if job.PipelineID != request.PipelineID || job.CommitSHA != request.CommitSHA || job.Status != "success" {
			return s.componentFailure(request, apperr.Business("COMPONENT_SOURCE_MISMATCH", "manifest job is not a successful job of the bound execution"))
		}
		if request.Status == "verifying" && request.JobID != manifest.GitLab.JobID {
			return s.componentFailure(request, apperr.Business("COMPONENT_SOURCE_MISMATCH", "manifest job changed during verification"))
		}
		if request.Status != "verifying" {
			request, err = s.store.UpdateComponentBuildRequest(request.ID, request.Revision, func(next *domain.ComponentBuildRequest) error {
				next.Status = "verifying"
				next.JobID = manifest.GitLab.JobID
				next.ErrorCode = ""
				next.Message = ""
				return nil
			})
			if err != nil {
				return err
			}
		}
		versions := make([]domain.ComponentVersion, 0, len(manifest.Outputs))
		backend, bucket := "", ""
		for _, p := range storage.StorageProviders() {
			if p.ID == request.InputProviderID {
				backend = p.Settings.Backend
				bucket = p.Settings.Bucket
				break
			}
		}
		for _, output := range manifest.Outputs {
			location := domain.UploadLocation{ProviderID: request.InputProviderID, Backend: backend, ObjectKey: output.ObjectKey, VersionID: output.VersionID}
			if err := storage.VerifyComponentObject(ctx, location, output.SHA256, output.Size); err != nil {
				if componentErrorCode(err, "") == "COMPONENT_STORAGE_NOT_FOUND" {
					return nil
				}
				return s.componentFailure(request, err)
			}
			identity := sha256.Sum256([]byte(output.ComponentID + "\x00" + output.Version + "\x00" + output.Platform))
			now := time.Now().UTC()
			claim := manifest.GitLab
			versions = append(versions, domain.ComponentVersion{ID: "cv-" + hex.EncodeToString(identity[:]), Output: output, ProviderID: request.InputProviderID, Bucket: bucket, RequestID: request.ID, GitLab: &claim, RegisteredAt: now, Location: &location, Verification: &domain.ComponentVerification{Status: "verified", VerifiedAt: now, ManifestKey: request.ManifestKey}})
		}
		_, err = s.store.CommitComponentBuildOutputs(request.ID, request.Revision, versions)
		if err != nil && componentErrorCode(err, "") == "COMPONENT_VERSION_CONFLICT" {
			return s.componentFailure(request, err)
		}
		return err
	}
	return fmt.Errorf("unsupported component request status %q", request.Status)
}

func (s Server) recordComponentWaitingError(request domain.ComponentBuildRequest, err error) error {
	code, message := componentErrorCode(err, "GITLAB_API_FAILED"), safeComponentError(err)
	if request.ErrorCode == code && request.Message == message {
		return nil
	}
	_, updateErr := s.componentTransition(request, request.Status, code, message)
	return updateErr
}

func validateRequestManifest(payload []byte, request domain.ComponentBuildRequest, providers []domain.StorageProviderSnapshot) (domain.ComponentOutputManifest, error) {
	var manifest domain.ComponentOutputManifest
	invalid := func(message string) (domain.ComponentOutputManifest, error) {
		return domain.ComponentOutputManifest{}, apperr.Business("COMPONENT_MANIFEST_INVALID", message)
	}
	if len(payload) > 1<<20 {
		return invalid("component manifest exceeds 1 MiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return invalid("component manifest is invalid JSON")
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return invalid("component manifest has trailing JSON")
	}
	if err := manifest.Validate(); err != nil {
		return invalid(err.Error())
	}
	if manifest.RequestID != request.ID || manifest.GitLab.ProjectID != request.ProjectID || manifest.GitLab.Commit != request.CommitSHA || manifest.GitLab.PipelineID != request.PipelineID {
		return domain.ComponentOutputManifest{}, apperr.Business("COMPONENT_SOURCE_MISMATCH", "manifest execution does not match the persisted request")
	}
	if len(manifest.Outputs) != len(request.Expected) {
		return invalid("manifest does not contain the complete expected output set")
	}
	expected := map[[3]string]bool{}
	for _, output := range request.Expected {
		expected[[3]string{output.ComponentID, output.Version, output.Platform}] = true
	}
	backend := ""
	for _, p := range providers {
		if p.ID == request.InputProviderID {
			backend = p.Settings.Backend
			break
		}
	}
	root := request.OutputPrefix + strconv.FormatInt(request.PipelineID, 10) + "/"
	for _, output := range manifest.Outputs {
		if !expected[[3]string{output.ComponentID, output.Version, output.Platform}] {
			return invalid("manifest declares an unexpected component identity")
		}
		if !strings.HasPrefix(output.ObjectKey, root) || output.ObjectKey == request.ManifestKey {
			return invalid("component object is outside the execution prefix")
		}
		if backend == "astrum" && output.VersionID != "" {
			return invalid("Astrum does not support S3 version IDs")
		}
	}
	return manifest, nil
}
