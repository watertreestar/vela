package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/domain"
	storepkg "vela/conductor/internal/store"
)

type fakeGitLabAutomation struct {
	failingArtifactStore
	project       domain.GitLabProject
	resolveErr    error
	resolveCalls  int
	triggered     bool
	triggerVars   map[string]string
	statusUpdates int
}

func (f *fakeGitLabAutomation) ResolveGitLabProject(string, string) (domain.GitLabProject, error) {
	f.resolveCalls++
	if f.resolveErr != nil {
		return domain.GitLabProject{}, f.resolveErr
	}
	return f.project, nil
}

func (f *fakeGitLabAutomation) TriggerGitLabPipeline(_ string, _ string, ref string, variables map[string]string) (domain.GitLabPipeline, error) {
	f.triggered = true
	f.triggerVars = variables
	return domain.GitLabPipeline{ID: 700, ProjectID: f.project.ID, Ref: ref, Status: "created", WebURL: "https://gitlab.test/pipelines/700"}, nil
}

func (f *fakeGitLabAutomation) SetGitLabCommitStatus(string, string, string, string, string, string, string) error {
	f.statusUpdates++
	return nil
}

func TestParseGitLabAutomationRulesFailClosed(t *testing.T) {
	rules, err := ParseGitLabAutomationRules("")
	if err != nil || len(rules) != 0 {
		t.Fatalf("expected empty configuration to disable automation, got %#v, %v", rules, err)
	}
	if _, err := ParseGitLabAutomationRules(`[{"providerId":"corp","project":"42","refs":["["],"allowTrigger":true}]`); err == nil {
		t.Fatal("expected invalid ref pattern to fail startup parsing")
	}
	if _, err := ParseGitLabAutomationRules(`[{"providerId":"corp","project":"42","refs":["main"],"autoPreview":true}]`); err == nil {
		t.Fatal("expected incomplete auto-preview rule to fail startup parsing")
	}
}

func TestGitLabWebhookAuthenticationAndDeliveryID(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	automation := &fakeGitLabAutomation{project: testGitLabProject()}
	body := testGitLabPipelineEvent("main", "success", false)

	server := NewServerWithOptions(dataStore, nil, automation, ServerOptions{}).Routes()
	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, gitLabHeaders("secret", "delivery-1"))
	assertStatus(t, response, http.StatusServiceUnavailable)

	server = testGitLabServer(dataStore, automation, false)
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, gitLabHeaders("wrong", "delivery-1"))
	assertStatus(t, response, http.StatusUnauthorized)
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, map[string]string{"X-Gitlab-Token": "secret"})
	assertStatus(t, response, http.StatusBadRequest)

	mac := hmac.New(sha256.New, []byte("secret"))
	_, _ = mac.Write([]byte(body))
	headers := map[string]string{"X-Vela-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil)), "X-Gitlab-Event-UUID": "delivery-hmac"}
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, headers)
	assertStatus(t, response, http.StatusAccepted)
}

func TestGitLabWebhookSecretResolverSupportsRotationWithoutRestart(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	automation := &fakeGitLabAutomation{project: testGitLabProject()}
	secretValue := "secret-v1"
	server := NewServerWithOptions(dataStore, nil, automation, ServerOptions{
		GitLabWebhookResolver: func() (string, error) { return secretValue, nil },
		GitLabAutomationRules: []GitLabAutomationRule{{ProviderID: "corp", Project: "42", Refs: []string{"main"}}},
	}).Routes()
	body := testGitLabPipelineEvent("main", "success", false)

	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, gitLabHeaders("secret-v1", "rotating-1"))
	assertStatus(t, response, http.StatusAccepted)
	secretValue = "secret-v2"
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, gitLabHeaders("secret-v1", "rotating-old"))
	assertStatus(t, response, http.StatusUnauthorized)
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, gitLabHeaders("secret-v2", "rotating-2"))
	assertStatus(t, response, http.StatusAccepted)
}

func TestGitLabWebhookRejectsProjectAndRefOutsideRules(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	automation := &fakeGitLabAutomation{project: testGitLabProject(), resolveErr: errors.New("not allowed")}
	server := testGitLabServer(dataStore, automation, false)
	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", testGitLabPipelineEvent("main", "success", false), gitLabHeaders("secret", "project-denied"))
	assertStatus(t, response, http.StatusForbidden)

	automation.resolveErr = nil
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", testGitLabPipelineEvent("feature/nope", "success", false), gitLabHeaders("secret", "ref-denied"))
	assertStatus(t, response, http.StatusForbidden)
	builds, err := dataStore.ListBuilds()
	if err != nil || len(builds) != 0 {
		t.Fatalf("rejected deliveries must not create builds: %#v, %v", builds, err)
	}
}

func TestGitLabWebhookRegistersCandidateWithoutPromotingRelease(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	automation := &fakeGitLabAutomation{project: testGitLabProject()}
	server := testGitLabServer(dataStore, automation, false)

	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", testGitLabPipelineEvent("main", "failed", false), gitLabHeaders("secret", "failed-pipeline"))
	assertStatus(t, response, http.StatusAccepted)
	var ignored domain.GitLabIntegrationEvent
	if err := json.NewDecoder(response.Body).Decode(&ignored); err != nil || ignored.State != "ignored" {
		t.Fatalf("unexpected ignored event: %#v, %v", ignored, err)
	}

	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", testGitLabPipelineEvent("main", "success", false), gitLabHeaders("secret", "candidate"))
	assertStatus(t, response, http.StatusAccepted)
	var candidate domain.GitLabIntegrationEvent
	if err := json.NewDecoder(response.Body).Decode(&candidate); err != nil || candidate.State != "candidate_registered" {
		t.Fatalf("unexpected candidate event: %#v, %v", candidate, err)
	}
	builds, _ := dataStore.ListBuilds()
	if len(builds) != 0 {
		t.Fatalf("pipeline success alone must not create a release or preview: %#v", builds)
	}
}

func TestGitLabWebhookAutoPreviewIsIdempotentAndPendingApproval(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	automation := &fakeGitLabAutomation{project: testGitLabProject()}
	server := testGitLabServer(dataStore, automation, true)
	body := testGitLabPipelineEvent("main", "success", true)
	headers := gitLabHeaders("secret", "preview-delivery")

	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, headers)
	assertStatus(t, response, http.StatusAccepted)
	var created domain.GitLabIntegrationEvent
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.State != "preview_pending_approval" || created.BuildID == "" || automation.statusUpdates != 1 {
		t.Fatalf("unexpected created event: %#v, status updates=%d", created, automation.statusUpdates)
	}
	build, err := dataStore.ReadBuild(created.BuildID)
	if err != nil {
		t.Fatal(err)
	}
	if build.Status != domain.BuildPendingApproval || build.ReleaseChannel != "preview" || build.PublishedAt != nil {
		t.Fatalf("GitLab automation bypassed the release gate: %#v", build)
	}
	identity := build.BuildLock.GitLabPipeline
	if identity == nil || identity.CommitSHA != "abc123" || identity.PipelineID != 101 || identity.DeliveryID != "preview-delivery" || identity.CompatibilityID != "compat-2026-10" {
		t.Fatalf("missing GitLab release evidence identity: %#v", identity)
	}

	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, headers)
	assertStatus(t, response, http.StatusOK)
	var duplicate domain.GitLabIntegrationEvent
	if err := json.NewDecoder(response.Body).Decode(&duplicate); err != nil || !duplicate.Duplicate || duplicate.BuildID != created.BuildID {
		t.Fatalf("unexpected duplicate response: %#v, %v", duplicate, err)
	}
	builds, _ := dataStore.ListBuilds()
	if len(builds) != 1 || automation.statusUpdates != 1 {
		t.Fatalf("duplicate delivery caused side effects: builds=%d status updates=%d", len(builds), automation.statusUpdates)
	}
}

func TestGitLabWebhookRejectsMismatchedJobArtifactEvidence(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	automation := &fakeGitLabAutomation{project: testGitLabProject()}
	server := testGitLabServer(dataStore, automation, false)
	body := strings.Replace(testGitLabPipelineEvent("main", "success", true), `"componentOverrides":{}`, `"componentOverrides":{"ui":{"kind":"gitlab-job-artifact","commitSha":"other","pipelineId":101}}`, 1)
	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", body, gitLabHeaders("secret", "bad-evidence"))
	assertStatus(t, response, http.StatusUnprocessableEntity)
	builds, _ := dataStore.ListBuilds()
	if len(builds) != 0 {
		t.Fatal("mismatched source evidence created a build")
	}
}

func TestGitLabPipelineTriggerIsAuthorizedAndAsynchronous(t *testing.T) {
	dataStore, _ := newTestServerStore(t)
	automation := &fakeGitLabAutomation{project: testGitLabProject()}
	server := testGitLabServer(dataStore, automation, false)
	body := `{"project":"42","ref":"main","variables":{"VELA_PRODUCT":"lsap","TOKEN_VALUE":"must-not-be-audited"}}`

	response := doRequestWithHeaders(t, server, http.MethodPost, "/api/source-providers/corp/pipeline-triggers", body, bearer("viewer-token"))
	assertStatus(t, response, http.StatusForbidden)
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/source-providers/corp/pipeline-triggers", strings.Replace(body, `"main"`, `"feature/nope"`, 1), bearer("operator-token"))
	assertStatus(t, response, http.StatusForbidden)
	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/source-providers/corp/pipeline-triggers", body, bearer("operator-token"))
	assertStatus(t, response, http.StatusAccepted)
	if !automation.triggered || automation.triggerVars["VELA_PRODUCT"] != "lsap" {
		t.Fatalf("pipeline was not triggered: %#v", automation.triggerVars)
	}
	events, err := dataStore.ListAuditEvents(domain.AuditEventFilter{Action: "gitlab.pipeline.trigger"})
	if err != nil || len(events) != 1 {
		t.Fatalf("missing trigger audit event: %#v, %v", events, err)
	}
	encoded, _ := json.Marshal(events[0])
	if strings.Contains(string(encoded), "must-not-be-audited") || events[0].Metadata["variableKeys"] != "TOKEN_VALUE,VELA_PRODUCT" {
		t.Fatalf("trigger audit leaked values or omitted keys: %s", encoded)
	}
}

func TestGitLabRuntimeCredentialGovernanceGatesResolution(t *testing.T) {
	t.Run("webhook", func(t *testing.T) {
		dataStore, _ := newTestServerStore(t)
		now := time.Now().UTC()
		if err := dataStore.CreateSecretReference(domain.SecretReference{
			ID: "webhook-disabled", Name: "Webhook", SecretRef: "secret:gitlab/webhook", Status: "disabled", CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		resolverCalls := 0
		server := NewServerWithOptions(dataStore, nil, &fakeGitLabAutomation{project: testGitLabProject()}, ServerOptions{
			GitLabWebhookSecretRef: "secret:gitlab/webhook",
			GitLabWebhookResolver: func() (string, error) {
				resolverCalls++
				return "must-not-be-resolved", nil
			},
		}).Routes()
		response := doRequestWithHeaders(t, server, http.MethodPost, "/api/integrations/gitlab/events/corp", `{}`, gitLabHeaders("unused", "governance-webhook"))
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("webhook gate status = %d: %s", response.Code, response.Body.String())
		}
		if resolverCalls != 0 {
			t.Fatalf("webhook resolver called %d times despite governance gate", resolverCalls)
		}
	})

	t.Run("provider", func(t *testing.T) {
		dataStore, _ := newTestServerStore(t)
		now := time.Now().UTC()
		if err := dataStore.CreateSecretReference(domain.SecretReference{
			ID: "provider-expired", Name: "Provider", SecretRef: "secret:gitlab/provider", Status: "enabled", CreatedAt: now, UpdatedAt: now,
			ExpiresAt: func() *time.Time { expired := now.Add(-time.Minute); return &expired }(),
		}); err != nil {
			t.Fatal(err)
		}
		automation := &fakeGitLabAutomation{project: testGitLabProject()}
		server := NewServerWithOptions(dataStore, nil, automation, ServerOptions{
			Auth:                    testAuthConfig(),
			GitLabProviderSecretRef: "secret://gitlab/provider",
			GitLabAutomationRules: []GitLabAutomationRule{{
				ProviderID: "corp", Project: "42", Refs: []string{"main"}, AllowTrigger: true,
			}},
		}).Routes()
		response := doRequestWithHeaders(t, server, http.MethodPost, "/api/source-providers/corp/pipeline-triggers", `{"project":"42","ref":"main"}`, bearer("operator-token"))
		if response.Code != http.StatusConflict {
			t.Fatalf("provider gate status = %d: %s", response.Code, response.Body.String())
		}
		if automation.resolveCalls != 0 || automation.triggered {
			t.Fatalf("GitLab provider was called despite expired credential governance: resolves=%d triggered=%t", automation.resolveCalls, automation.triggered)
		}
		var apiResponse domain.APIErrorResponse
		if err := json.NewDecoder(response.Body).Decode(&apiResponse); err != nil {
			t.Fatal(err)
		}
		if apiResponse.Error.Code != "SECRET_REFERENCE_EXPIRED" {
			t.Fatalf("provider gate code = %s", apiResponse.Error.Code)
		}
	})
}

func testGitLabServer(dataStore *storepkg.JSONStore, automation *fakeGitLabAutomation, writeback bool) http.Handler {
	return NewServerWithOptions(dataStore, nil, automation, ServerOptions{
		Auth:                  testAuthConfig(),
		GitLabWebhookSecret:   "secret",
		GitLabStatusWriteback: writeback,
		GitLabAutomationRules: []GitLabAutomationRule{{
			ProviderID: "corp", Project: "42", Refs: []string{"main", "release/*"},
			ProductID: "lsap", Target: "linux", Profile: "qa", AutoPreview: true, AllowTrigger: true,
		}},
	}).Routes()
}

func testGitLabProject() domain.GitLabProject {
	return domain.GitLabProject{ID: 42, Name: "workloads", Path: "workloads", PathWithNamespace: "platform/workloads", WebURL: "https://gitlab.test/platform/workloads"}
}

func gitLabHeaders(secret string, deliveryID string) map[string]string {
	return map[string]string{"X-Gitlab-Token": secret, "X-Gitlab-Event-UUID": deliveryID, "X-Gitlab-Event": "Pipeline Hook"}
}

func testGitLabPipelineEvent(ref string, status string, releaseManifest bool) string {
	manifest := "null"
	if releaseManifest {
		manifest = `{"compatibilityId":"compat-2026-10","productId":"lsap","target":"linux","profile":"qa","version":"1.0.0","autoPreview":true,"componentOverrides":{}}`
	}
	return `{"object_kind":"pipeline","project":{"id":42,"path_with_namespace":"platform/workloads","web_url":"https://gitlab.test/platform/workloads"},"object_attributes":{"id":101,"status":"` + status + `","ref":"` + ref + `","sha":"abc123","url":"https://gitlab.test/pipelines/101","extra_native_field":true},"releaseManifest":` + manifest + `,"native_gitlab_field":{"ignored":true}}`
}
