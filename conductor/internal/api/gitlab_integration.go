package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/domain"
	"vela/conductor/internal/resolver"
)

const gitLabWebhookMaxBytes int64 = 1 << 20

type GitLabAutomationRule struct {
	ProviderID   string   `json:"providerId"`
	Project      string   `json:"project"`
	Refs         []string `json:"refs"`
	ProductID    string   `json:"productId,omitempty"`
	Target       string   `json:"target,omitempty"`
	Profile      string   `json:"profile,omitempty"`
	AutoPreview  bool     `json:"autoPreview,omitempty"`
	AllowTrigger bool     `json:"allowTrigger,omitempty"`
	ComponentIDs []string `json:"componentIds,omitempty"`
	Platforms    []string `json:"platforms,omitempty"`
	VariableKeys []string `json:"variableKeys,omitempty"`
}

type gitLabAutomationProvider interface {
	ResolveGitLabProject(providerID string, project string) (domain.GitLabProject, error)
	TriggerGitLabPipeline(providerID string, project string, ref string, variables map[string]string) (domain.GitLabPipeline, error)
	SetGitLabCommitStatus(providerID string, project string, commitSHA string, state string, name string, description string, targetURL string) error
}

type gitLabWebhookSecretProvider interface {
	ResolveGitLabWebhookSecret() (string, error)
}

type gitLabEventEnvelope struct {
	ObjectKind string `json:"object_kind"`
	EventID    string `json:"eventId,omitempty"`
	Project    struct {
		ID                int64  `json:"id"`
		PathWithNamespace string `json:"path_with_namespace"`
	} `json:"project"`
	ObjectAttributes struct {
		ID        int64  `json:"id"`
		Status    string `json:"status"`
		Ref       string `json:"ref"`
		SHA       string `json:"sha"`
		URL       string `json:"url"`
		Source    string `json:"source"`
		CreatedAt string `json:"created_at"`
		UpdatedAt string `json:"updated_at"`
	} `json:"object_attributes"`
	ReleaseManifest *domain.GitLabReleaseManifest `json:"releaseManifest,omitempty"`
	User            struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"user"`
}

func ParseGitLabAutomationRules(raw string) ([]GitLabAutomationRule, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var rules []GitLabAutomationRule
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rules); err != nil {
		return nil, fmt.Errorf("parse GITLAB_AUTOMATION_RULES_JSON: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return nil, fmt.Errorf("parse GITLAB_AUTOMATION_RULES_JSON: trailing JSON data")
	}
	for index := range rules {
		rule := &rules[index]
		rule.ProviderID = strings.TrimSpace(rule.ProviderID)
		rule.Project = strings.TrimSpace(rule.Project)
		rule.ProductID = strings.TrimSpace(rule.ProductID)
		rule.Target = strings.TrimSpace(rule.Target)
		rule.Profile = strings.TrimSpace(rule.Profile)
		if rule.ProviderID == "" || rule.Project == "" || len(rule.Refs) == 0 {
			return nil, fmt.Errorf("parse GITLAB_AUTOMATION_RULES_JSON: rule %d requires providerId, project, and refs", index)
		}
		if len(rule.ComponentIDs) > 0 && (len(rule.Platforms) == 0 || !rule.AllowTrigger) {
			return nil, fmt.Errorf("parse GITLAB_AUTOMATION_RULES_JSON: component rule %d requires platforms and allowTrigger", index)
		}
		for _, key := range rule.VariableKeys {
			if strings.TrimSpace(key) != key || key == "" || strings.HasPrefix(key, "VELA_") || strings.HasPrefix(key, "CI_") {
				return nil, fmt.Errorf("parse GITLAB_AUTOMATION_RULES_JSON: component rule %d contains an invalid or reserved variable", index)
			}
		}
		for refIndex := range rule.Refs {
			rule.Refs[refIndex] = strings.TrimSpace(rule.Refs[refIndex])
			if rule.Refs[refIndex] == "" {
				return nil, fmt.Errorf("parse GITLAB_AUTOMATION_RULES_JSON: rule %d contains an empty ref", index)
			}
			if _, err := path.Match(rule.Refs[refIndex], "validation"); err != nil {
				return nil, fmt.Errorf("parse GITLAB_AUTOMATION_RULES_JSON: rule %d has invalid ref pattern: %w", index, err)
			}
		}
		if rule.AutoPreview && (rule.ProductID == "" || rule.Target == "") {
			return nil, fmt.Errorf("parse GITLAB_AUTOMATION_RULES_JSON: auto-preview rule %d requires productId and target", index)
		}
	}
	return rules, nil
}

func (s Server) receiveGitLabEvent(w http.ResponseWriter, r *http.Request) {
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabWebhookCredentialRef(), time.Now().UTC()); err != nil {
		// The webhook caller is not authenticated until after the secret is
		// resolved and the signature is checked. Do not let an untrusted caller
		// create durable audit records while governance is unavailable.
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_WEBHOOK_SECRET_UNAVAILABLE", "GitLab webhook credential is unavailable", nil)
		return
	}
	webhookSecret, err := s.resolveGitLabWebhookSecret()
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_WEBHOOK_SECRET_UNAVAILABLE", "GitLab webhook credential could not be resolved", nil)
		return
	}
	if strings.TrimSpace(webhookSecret) == "" {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_WEBHOOK_NOT_CONFIGURED", "GitLab webhook authentication is not configured", nil)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, gitLabWebhookMaxBytes+1))
	if err != nil || int64(len(body)) > gitLabWebhookMaxBytes {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "GITLAB_WEBHOOK_BODY_INVALID", "GitLab webhook payload exceeds the size limit", nil)
		return
	}
	if !validGitLabWebhookSignature(r, body, webhookSecret) {
		writeAPIError(w, http.StatusUnauthorized, "GITLAB_WEBHOOK_UNAUTHORIZED", "GitLab webhook authentication failed", nil)
		return
	}
	deliveryID := strings.TrimSpace(r.Header.Get("X-Gitlab-Event-UUID"))
	if deliveryID == "" || len(deliveryID) > 255 {
		writeAPIError(w, http.StatusBadRequest, "GITLAB_DELIVERY_ID_REQUIRED", "X-Gitlab-Event-UUID is required", nil)
		return
	}
	eventID, buildID := gitLabDeterministicIDs(providerID, deliveryID)
	if existing, ok := s.gitLabIntegrationEvent(eventID); ok {
		existing.Duplicate = true
		writeJSON(w, http.StatusOK, existing)
		return
	}

	var envelope gitLabEventEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		writeAPIError(w, http.StatusBadRequest, "GITLAB_WEBHOOK_INVALID_JSON", "GitLab webhook payload is invalid", nil)
		return
	}
	if strings.TrimSpace(envelope.ObjectKind) != "pipeline" || envelope.Project.ID <= 0 || envelope.ObjectAttributes.ID <= 0 ||
		strings.TrimSpace(envelope.ObjectAttributes.Ref) == "" || strings.TrimSpace(envelope.ObjectAttributes.SHA) == "" || strings.TrimSpace(envelope.ObjectAttributes.Status) == "" {
		writeAPIError(w, http.StatusUnprocessableEntity, "GITLAB_PIPELINE_EVENT_INVALID", "Only complete GitLab pipeline events are supported", nil)
		return
	}

	automation, ok := s.artifacts.(gitLabAutomationProvider)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_AUTOMATION_UNAVAILABLE", "GitLab automation provider is unavailable", nil)
		return
	}
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		s.recordRuntimeSecretGovernanceFailure(r, providerID, "gitlab_provider", err)
		writeError(w, http.StatusConflict, err)
		return
	}
	projectKey := strconv.FormatInt(envelope.Project.ID, 10)
	resolvedProject, err := automation.ResolveGitLabProject(providerID, projectKey)
	if err != nil {
		s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, "rejected", "GitLab project is not allowed", "")
		writeAPIError(w, http.StatusForbidden, "GITLAB_PROJECT_FORBIDDEN", "GitLab project is not allowed", nil)
		return
	}
	if envelope.Project.PathWithNamespace != "" && envelope.Project.PathWithNamespace != resolvedProject.PathWithNamespace {
		s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, "rejected", "GitLab project identity does not match", "")
		writeAPIError(w, http.StatusForbidden, "GITLAB_PROJECT_IDENTITY_MISMATCH", "GitLab project identity does not match", nil)
		return
	}
	envelope.Project.PathWithNamespace = resolvedProject.PathWithNamespace
	hubManaged, err := s.receiveHubPipeline(providerID, envelope)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	s.reconcileAutomationGitLabPipeline(providerID, envelope)
	expectedProductID := ""
	if envelope.ReleaseManifest != nil {
		expectedProductID = envelope.ReleaseManifest.ProductID
	}
	rule, matched := s.matchGitLabRule(providerID, resolvedProject, envelope.ObjectAttributes.Ref, expectedProductID, false)
	if !matched {
		if hubManaged {
			s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, "pipeline_observed", "", "")
			event, _ := s.gitLabIntegrationEvent(eventID)
			writeJSON(w, http.StatusAccepted, event)
			return
		}
		s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, "rejected", "No automation rule allows this project and ref", "")
		writeAPIError(w, http.StatusForbidden, "GITLAB_AUTOMATION_RULE_FORBIDDEN", "No automation rule allows this project and ref", nil)
		return
	}

	if strings.ToLower(strings.TrimSpace(envelope.ObjectAttributes.Status)) != "success" {
		s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, "ignored", "Pipeline has not completed successfully", "")
		event, _ := s.gitLabIntegrationEvent(eventID)
		writeJSON(w, http.StatusAccepted, event)
		return
	}
	if envelope.ReleaseManifest == nil || !envelope.ReleaseManifest.AutoPreview || !rule.AutoPreview {
		s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, "candidate_registered", "", "")
		event, _ := s.gitLabIntegrationEvent(eventID)
		writeJSON(w, http.StatusAccepted, event)
		return
	}

	request, err := normalizeGitLabReleaseManifest(*envelope.ReleaseManifest, rule, providerID, resolvedProject, envelope)
	if err != nil {
		s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, "rejected", err.Error(), "")
		writeAPIError(w, http.StatusUnprocessableEntity, "GITLAB_RELEASE_MANIFEST_INVALID", err.Error(), nil)
		return
	}
	build, err := s.createGitLabPreview(r, buildID, request, domain.GitLabPipelineIdentity{
		ProviderID: providerID, DeliveryID: deliveryID, ProjectID: resolvedProject.ID,
		ProjectPath: resolvedProject.PathWithNamespace, Ref: envelope.ObjectAttributes.Ref,
		CommitSHA: envelope.ObjectAttributes.SHA, PipelineID: envelope.ObjectAttributes.ID,
		PipelineURL: envelope.ObjectAttributes.URL, CompatibilityID: envelope.ReleaseManifest.CompatibilityID,
	})
	if err != nil {
		s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, "failed", err.Error(), "")
		writeError(w, http.StatusBadRequest, err)
		return
	}
	failureReason := ""
	state, description := "preview_pending_approval", "Vela preview is waiting for approval"
	if build.Status != domain.BuildPendingApproval {
		state, description = "preview_queued", "Vela candidate is queued"
	}
	if s.gitLabStatusWriteback {
		if err := automation.SetGitLabCommitStatus(providerID, projectKey, envelope.ObjectAttributes.SHA, "pending", "vela/preview", description, ""); err != nil {
			failureReason = "GitLab status writeback failed"
		}
	}
	s.recordGitLabDelivery(r, eventID, deliveryID, providerID, envelope, state, failureReason, build.ID)
	event, _ := s.gitLabIntegrationEvent(eventID)
	writeJSON(w, http.StatusAccepted, event)
}

func (s Server) resolveGitLabWebhookSecret() (string, error) {
	if manager, ok := s.artifacts.(gitLabProviderSettingsManager); ok && manager.GitLabProviderSettings().Origin == "managed" {
		provider, ok := s.artifacts.(gitLabWebhookSecretProvider)
		if !ok {
			return "", fmt.Errorf("managed GitLab webhook secret resolver is unavailable")
		}
		return provider.ResolveGitLabWebhookSecret()
	}
	if s.gitLabWebhookResolver != nil {
		return s.gitLabWebhookResolver()
	}
	return s.gitLabWebhookSecret, nil
}

func (s Server) createGitLabPreview(r *http.Request, buildID string, request domain.BuildRequest, identity domain.GitLabPipelineIdentity) (domain.Build, error) {
	product, err := s.store.ReadProduct(request.ProductID)
	if err != nil {
		return domain.Build{}, err
	}
	now := time.Now().UTC()
	build := domain.Build{
		ID: buildID, ProductID: request.ProductID, Target: request.Target, Profile: request.Profile,
		Customer: request.Customer, Version: request.Version, ReleaseChannel: "preview",
		Status: domain.BuildPendingApproval, Kind: "candidate", Variables: request.Variables,
		ComponentVersions: request.ComponentVersions, CreatedAt: now, UpdatedAt: now,
		Logs: []domain.BuildLog{{Time: now, Source: "gitlab", Message: "GitLab pipeline candidate created"}},
	}
	if !product.CandidateApprovalRequired {
		build.Status = domain.BuildDispatching
	}
	if build.Profile == "" && len(product.Profiles) > 0 {
		build.Profile = product.Profiles[0]
	}
	if build.Version == "" && len(product.Versions) > 0 {
		build.Version = product.Versions[0]
	}
	request.Profile, request.Version, request.ReleaseChannel = build.Profile, build.Version, build.ReleaseChannel
	finalConfig, components, lock, err := resolver.ResolveBuild(product, request, build.ID, s.resolveDependencies())
	if err != nil {
		return domain.Build{}, err
	}
	lock.GitLabPipeline = &identity
	build.FinalConfig, build.Components, build.BuildLock, build.Workloads = finalConfig, components, lock, lock.Workloads
	build.Logs = append(build.Logs, domain.BuildLog{Time: now, Source: "resolver", Message: "final config and GitLab release evidence lock generated"})
	if err := s.store.SaveBuild(build); err != nil {
		return domain.Build{}, err
	}
	s.recordAudit(r, domain.AuditEvent{
		Action: "build.create.gitlab", ResourceType: "build", ResourceID: build.ID,
		BuildID: build.ID, ProductID: build.ProductID, Status: "success",
		Summary:  "GitLab pipeline created a candidate preview request",
		Metadata: map[string]string{"providerId": identity.ProviderID, "projectId": strconv.FormatInt(identity.ProjectID, 10), "pipelineId": strconv.FormatInt(identity.PipelineID, 10), "commitSha": identity.CommitSHA},
	})
	if !product.CandidateApprovalRequired {
		return s.queueCandidateBuild(r, build, product, domain.BuildDispatching, false)
	}
	return build, nil
}

func normalizeGitLabReleaseManifest(manifest domain.GitLabReleaseManifest, rule GitLabAutomationRule, providerID string, project domain.GitLabProject, envelope gitLabEventEnvelope) (domain.BuildRequest, error) {
	if manifest.ProductID == "" || manifest.ProductID != rule.ProductID {
		return domain.BuildRequest{}, fmt.Errorf("release manifest productId is not allowed by the automation rule")
	}
	if manifest.Target != "" && manifest.Target != rule.Target {
		return domain.BuildRequest{}, fmt.Errorf("release manifest target is not allowed by the automation rule")
	}
	if manifest.Profile != "" && rule.Profile != "" && manifest.Profile != rule.Profile {
		return domain.BuildRequest{}, fmt.Errorf("release manifest profile is not allowed by the automation rule")
	}
	manifest.Target = rule.Target
	if manifest.Profile == "" {
		manifest.Profile = rule.Profile
	}
	overrides := make(map[string]domain.ComponentSource, len(manifest.ComponentOverrides))
	for componentID, source := range manifest.ComponentOverrides {
		switch source.Kind {
		case "gitlab-package", "gitlab-job-artifact", "gitlab-container-image":
		default:
			return domain.BuildRequest{}, fmt.Errorf("component %q uses a source kind that is not allowed in a GitLab release manifest", componentID)
		}
		if source.ProviderID == "" {
			source.ProviderID = providerID
		} else if source.ProviderID != providerID {
			return domain.BuildRequest{}, fmt.Errorf("component %q providerId does not match the webhook provider", componentID)
		}
		if source.Project == "" {
			source.Project = strconv.FormatInt(project.ID, 10)
		} else if source.Project != strconv.FormatInt(project.ID, 10) && source.Project != project.PathWithNamespace {
			return domain.BuildRequest{}, fmt.Errorf("component %q project does not match the webhook project", componentID)
		}
		if source.Kind == "gitlab-job-artifact" && (source.CommitSHA != envelope.ObjectAttributes.SHA || source.PipelineID != envelope.ObjectAttributes.ID) {
			return domain.BuildRequest{}, fmt.Errorf("component %q job artifact does not match the webhook commit and pipeline", componentID)
		}
		overrides[componentID] = source
	}
	return domain.BuildRequest{
		ProductID: manifest.ProductID, Target: manifest.Target, Profile: manifest.Profile,
		Customer: manifest.Customer, Version: manifest.Version, ReleaseChannel: "preview",
		ComponentVersions: manifest.ComponentVersions, ComponentOverrides: overrides,
	}, nil
}

func validGitLabWebhookSignature(r *http.Request, body []byte, secret string) bool {
	if signature := strings.TrimSpace(r.Header.Get("X-Vela-Signature")); signature != "" {
		provided, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
		if err != nil || !strings.HasPrefix(signature, "sha256=") {
			return false
		}
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(body)
		return hmac.Equal(provided, mac.Sum(nil))
	}
	providedHash := sha256.Sum256([]byte(r.Header.Get("X-Gitlab-Token")))
	expectedHash := sha256.Sum256([]byte(secret))
	return hmac.Equal(providedHash[:], expectedHash[:])
}

func gitLabDeterministicIDs(providerID string, deliveryID string) (string, string) {
	sum := sha256.Sum256([]byte(providerID + "\x00" + deliveryID))
	return "gld_" + hex.EncodeToString(sum[:12]), "gitlab-" + hex.EncodeToString(sum[:10])
}

func (s Server) matchGitLabRule(providerID string, project domain.GitLabProject, ref string, productID string, requireTrigger bool) (GitLabAutomationRule, bool) {
	projectID := strconv.FormatInt(project.ID, 10)
	for _, rule := range s.gitLabAutomationRules {
		if rule.ProviderID != providerID || (rule.Project != projectID && rule.Project != project.PathWithNamespace) || (productID != "" && rule.ProductID != productID) || (requireTrigger && !rule.AllowTrigger) {
			continue
		}
		for _, pattern := range rule.Refs {
			if matched, _ := path.Match(pattern, ref); matched {
				return rule, true
			}
		}
	}
	return GitLabAutomationRule{}, false
}

func (s Server) recordGitLabDelivery(r *http.Request, eventID string, deliveryID string, providerID string, envelope gitLabEventEnvelope, state string, failureReason string, buildID string) {
	metadata := map[string]string{
		"deliveryId": deliveryID, "providerId": providerID, "eventType": envelope.ObjectKind,
		"projectId": strconv.FormatInt(envelope.Project.ID, 10), "projectPath": envelope.Project.PathWithNamespace,
		"ref": envelope.ObjectAttributes.Ref, "commitSha": envelope.ObjectAttributes.SHA,
		"pipelineId": strconv.FormatInt(envelope.ObjectAttributes.ID, 10), "pipelineStatus": envelope.ObjectAttributes.Status,
		"pipelineUrl": envelope.ObjectAttributes.URL, "state": state, "failureReason": failureReason, "buildId": buildID,
	}
	productID := ""
	if envelope.ReleaseManifest != nil {
		productID = envelope.ReleaseManifest.ProductID
		metadata["productId"] = productID
		metadata["compatibilityId"] = envelope.ReleaseManifest.CompatibilityID
	}
	s.recordAudit(r, domain.AuditEvent{
		ID: eventID, Action: "gitlab.pipeline.event", ResourceType: "gitlab_delivery", ResourceID: eventID,
		BuildID: buildID, ProductID: productID, Status: state, Summary: "GitLab pipeline delivery processed", Metadata: metadata,
	})
}

func (s Server) gitLabIntegrationEvent(eventID string) (domain.GitLabIntegrationEvent, bool) {
	events, err := s.store.ListAuditEvents(domain.AuditEventFilter{ResourceType: "gitlab_delivery", ResourceID: eventID, Limit: 1})
	if err != nil || len(events) == 0 {
		return domain.GitLabIntegrationEvent{}, false
	}
	return gitLabEventFromAudit(events[0]), true
}

func gitLabEventFromAudit(event domain.AuditEvent) domain.GitLabIntegrationEvent {
	projectID, _ := strconv.ParseInt(event.Metadata["projectId"], 10, 64)
	pipelineID, _ := strconv.ParseInt(event.Metadata["pipelineId"], 10, 64)
	return domain.GitLabIntegrationEvent{
		ID: event.ID, DeliveryID: event.Metadata["deliveryId"], ProviderID: event.Metadata["providerId"],
		EventType: event.Metadata["eventType"], ProjectID: projectID, ProjectPath: event.Metadata["projectPath"],
		Ref: event.Metadata["ref"], CommitSHA: event.Metadata["commitSha"], PipelineID: pipelineID,
		PipelineStatus: event.Metadata["pipelineStatus"], PipelineURL: event.Metadata["pipelineUrl"],
		State: event.Metadata["state"], BuildID: event.Metadata["buildId"], ProductID: event.Metadata["productId"],
		CompatibilityID: event.Metadata["compatibilityId"], FailureReason: event.Metadata["failureReason"], ReceivedAt: event.Time,
	}
}

func (s Server) listGitLabIntegrationEvents(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	events, err := s.store.ListAuditEvents(domain.AuditEventFilter{ResourceType: "gitlab_delivery", Limit: limit})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	result := make([]domain.GitLabIntegrationEvent, 0, len(events))
	for _, event := range events {
		result = append(result, gitLabEventFromAudit(event))
	}
	writeJSON(w, http.StatusOK, result)
}

func (s Server) triggerGitLabPipeline(w http.ResponseWriter, r *http.Request) {
	providerID := strings.TrimSpace(r.PathValue("id"))
	var request domain.GitLabPipelineTriggerRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 256<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "Pipeline trigger request is invalid", nil)
		return
	}
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		s.recordRuntimeSecretGovernanceFailure(r, providerID, "gitlab_pipeline_trigger", err)
		writeError(w, http.StatusConflict, err)
		return
	}
	automation, ok := s.artifacts.(gitLabAutomationProvider)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "GITLAB_AUTOMATION_UNAVAILABLE", "GitLab automation provider is unavailable", nil)
		return
	}
	project, err := automation.ResolveGitLabProject(providerID, request.Project)
	if err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	if _, allowed := s.matchGitLabRule(providerID, project, strings.TrimSpace(request.Ref), "", true); !allowed {
		writeAPIError(w, http.StatusForbidden, "GITLAB_PIPELINE_TRIGGER_FORBIDDEN", "No automation rule allows this pipeline trigger", nil)
		return
	}
	pipeline, err := automation.TriggerGitLabPipeline(providerID, strconv.FormatInt(project.ID, 10), request.Ref, request.Variables)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	keys := make([]string, 0, len(request.Variables))
	for key := range request.Variables {
		keys = append(keys, strings.TrimSpace(key))
	}
	sort.Strings(keys)
	s.recordAudit(r, domain.AuditEvent{
		Action: "gitlab.pipeline.trigger", ResourceType: "gitlab_pipeline", ResourceID: strconv.FormatInt(pipeline.ID, 10), Status: "accepted",
		Summary:  "GitLab pipeline trigger accepted without waiting for completion",
		Metadata: map[string]string{"providerId": providerID, "projectId": strconv.FormatInt(project.ID, 10), "projectPath": project.PathWithNamespace, "ref": request.Ref, "pipelineId": strconv.FormatInt(pipeline.ID, 10), "variableKeys": strings.Join(keys, ",")},
	})
	writeJSON(w, http.StatusAccepted, pipeline)
}

func (s Server) writeGitLabBuildStatus(r *http.Request, build domain.Build, state string, name string, description string) {
	identity := build.BuildLock.GitLabPipeline
	if !s.gitLabStatusWriteback || identity == nil || strings.TrimSpace(identity.CommitSHA) == "" {
		return
	}
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		s.recordRuntimeSecretGovernanceFailure(r, identity.ProviderID, "gitlab_status_writeback", err)
		return
	}
	automation, ok := s.artifacts.(gitLabAutomationProvider)
	if !ok {
		return
	}
	err := automation.SetGitLabCommitStatus(identity.ProviderID, strconv.FormatInt(identity.ProjectID, 10), identity.CommitSHA, state, name, description, "")
	status := "success"
	failureReason := ""
	if err != nil {
		status = "warning"
		failureReason = "GitLab status writeback failed"
	}
	s.recordAudit(r, domain.AuditEvent{
		Action: "gitlab.status.writeback", ResourceType: "gitlab_pipeline", ResourceID: strconv.FormatInt(identity.PipelineID, 10),
		BuildID: build.ID, ProductID: build.ProductID, Status: status, Summary: "Vela build status written back to GitLab",
		Metadata: map[string]string{
			"providerId": identity.ProviderID, "projectId": strconv.FormatInt(identity.ProjectID, 10),
			"pipelineId": strconv.FormatInt(identity.PipelineID, 10), "commitSha": identity.CommitSHA,
			"state": state, "name": name, "failureReason": failureReason,
		},
	})
}
