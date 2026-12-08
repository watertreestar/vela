package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

type gitLabHubProvider interface {
	ResolveGitLabProject(string, string) (domain.GitLabProject, error)
	TriggerGitLabPipeline(string, string, string, map[string]string) (domain.GitLabPipeline, error)
	ListGitLabHubRefs(string, string) (domain.GitLabHubRefs, error)
	GetGitLabHubPipeline(string, string, int64) (domain.GitLabPipeline, error)
	ListGitLabHubJobs(string, string, int64) ([]domain.GitLabJob, error)
	MutateGitLabHubPipeline(string, string, int64, string) (domain.GitLabPipeline, error)
	GetGitLabHubJobLogTail(string, string, int64, int) (domain.GitLabHubLogTail, error)
}

type GitLabHubRuntime struct {
	interval time.Duration
	running  atomic.Bool
}

func NewGitLabHubRuntime(interval time.Duration) *GitLabHubRuntime {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	return &GitLabHubRuntime{interval: interval}
}

func (s Server) registerGitLabHubRoutes(mux *http.ServeMux) {
	read := []string{roleAdmin, roleOperator, roleQA, roleProduct, roleViewer}
	mutate := []string{roleAdmin, roleOperator, roleQA}
	mux.HandleFunc("GET /api/gitlab-projects", s.withAuth(s.listManagedGitLabProjects, read...))
	mux.HandleFunc("POST /api/gitlab-projects", s.withAuth(s.saveManagedGitLabProject, roleAdmin))
	mux.HandleFunc("GET /api/gitlab-projects/{id}", s.withAuth(s.getManagedGitLabProject, read...))
	mux.HandleFunc("PUT /api/gitlab-projects/{id}", s.withAuth(s.saveManagedGitLabProject, roleAdmin))
	mux.HandleFunc("DELETE /api/gitlab-projects/{id}", s.withAuth(s.deleteManagedGitLabProject, roleAdmin))
	mux.HandleFunc("GET /api/gitlab-projects/{id}/refs", s.withAuth(s.gitLabHubRefs, read...))
	mux.HandleFunc("GET /api/gitlab-projects/{id}/pipelines", s.withAuth(s.listGitLabHubPipelines, read...))
	mux.HandleFunc("POST /api/gitlab-projects/{id}/pipelines", s.withAuth(s.triggerGitLabHubPipeline, mutate...))
	mux.HandleFunc("POST /api/gitlab-projects/{id}/pipelines/{pipelineId}/cancel", s.withAuth(s.mutateGitLabHubPipeline, mutate...))
	mux.HandleFunc("POST /api/gitlab-projects/{id}/pipelines/{pipelineId}/retry", s.withAuth(s.mutateGitLabHubPipeline, mutate...))
	mux.HandleFunc("GET /api/gitlab-projects/{id}/pipelines/{pipelineId}/jobs", s.withAuth(s.gitLabHubJobs, read...))
	mux.HandleFunc("GET /api/gitlab-projects/{id}/jobs/{jobId}/log-tail", s.withAuth(s.gitLabHubLogTail, read...))
}

func hubDecode(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, 400, apperr.Validation("VALIDATION_INVALID_JSON", "Invalid project hub request"))
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, 400, apperr.Validation("VALIDATION_INVALID_JSON", "Request must contain one JSON value"))
		return false
	}
	return true
}

func (s Server) listManagedGitLabProjects(w http.ResponseWriter, _ *http.Request) {
	projects, err := s.store.ListManagedGitLabProjects()
	if err != nil {
		writeError(w, 500, err)
		return
	}
	writeJSON(w, 200, projects)
}
func (s Server) getManagedGitLabProject(w http.ResponseWriter, r *http.Request) {
	project, err := s.store.ReadManagedGitLabProject(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err)
		return
	}
	writeJSON(w, 200, project)
}

func (s Server) hubProvider() (gitLabHubProvider, error) {
	if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
		return nil, err
	}
	provider, ok := s.artifacts.(gitLabHubProvider)
	if !ok {
		return nil, apperr.Dependency("GITLAB_AUTOMATION_UNAVAILABLE", "GitLab hub provider is unavailable", nil)
	}
	return provider, nil
}

func validateHubProject(project *domain.ManagedGitLabProject) error {
	project.ProviderID = strings.TrimSpace(project.ProviderID)
	project.Name = strings.TrimSpace(project.Name)
	if project.ProviderID == "" || project.ProjectID <= 0 || project.Name == "" {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", "providerId, positive projectId and name are required")
	}
	switch project.Stack {
	case "go", "node", "python", "java", "mixed":
	default:
		return apperr.Validation("VALIDATION_INVALID_REQUEST", "stack must be go, node, python, java or mixed").WithField("stack")
	}
	if len(project.AllowedTriggerRefs) > 100 || len(project.DefaultVariables) > 50 {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", "Too many ref patterns or variables")
	}
	for _, pattern := range project.AllowedTriggerRefs {
		if strings.TrimSpace(pattern) == "" {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", "Trigger ref patterns must not be empty")
		}
		if _, err := path.Match(pattern, "main"); err != nil {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", "Invalid trigger ref glob")
		}
	}
	if project.NotifyOn == nil {
		project.NotifyOn = []string{"success", "failed"}
	}
	for _, status := range project.NotifyOn {
		if status != "success" && status != "failed" && status != "canceled" {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", "notifyOn supports success, failed and canceled")
		}
	}
	for key, value := range project.DefaultVariables {
		if !validHubVariable(key, value) {
			return apperr.Validation("VALIDATION_INVALID_REQUEST", "Invalid or reserved default pipeline variable").WithField("defaultVariables")
		}
	}
	if project.AllowedTriggerRefs == nil {
		project.AllowedTriggerRefs = []string{}
	}
	if project.DefaultVariables == nil {
		project.DefaultVariables = map[string]string{}
	}
	if project.NotificationRouteIDs == nil {
		project.NotificationRouteIDs = []string{}
	}
	return nil
}

func validHubVariable(key, value string) bool {
	if key == "" || len(key) > 255 || len(value) > 10000 || strings.HasPrefix(key, "VELA_") || strings.HasPrefix(key, "CI_") {
		return false
	}
	for i, c := range key {
		if !(c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func (s Server) saveManagedGitLabProject(w http.ResponseWriter, r *http.Request) {
	var project domain.ManagedGitLabProject
	if !hubDecode(w, r, &project) {
		return
	}
	create := r.Method == http.MethodPost
	if create {
		project.ID = "glp_" + randomID()
	} else {
		project.ID = r.PathValue("id")
	}
	if err := validateHubProject(&project); err != nil {
		writeError(w, 422, err)
		return
	}
	var previous domain.ManagedGitLabProject
	if !create {
		var err error
		previous, err = s.store.ReadManagedGitLabProject(project.ID)
		if err != nil {
			writeError(w, 404, err)
			return
		}
		if previous.ProviderID != project.ProviderID || previous.ProjectID != project.ProjectID {
			writeError(w, 409, apperr.Conflict("GITLAB_PROJECT_IDENTITY_IMMUTABLE", "Managed project provider and projectId are immutable"))
			return
		}
	}
	provider, err := s.hubProvider()
	if err != nil {
		writeError(w, 503, err)
		return
	}
	resolved, err := provider.ResolveGitLabProject(project.ProviderID, strconv.FormatInt(project.ProjectID, 10))
	if err != nil {
		writeError(w, 403, err)
		return
	}
	if resolved.ID != project.ProjectID {
		writeError(w, 403, apperr.New(apperr.KindForbidden, "GITLAB_PROJECT_IDENTITY_MISMATCH", "Project identity does not match"))
		return
	}
	project.ProjectPath = resolved.PathWithNamespace
	settings, _, err := s.store.ReadNotificationRoutingSettings()
	if err != nil {
		writeError(w, 500, err)
		return
	}
	for _, id := range project.NotificationRouteIDs {
		found := false
		for _, route := range settings.Routes {
			if route.ID == id {
				found = true
				break
			}
		}
		if !found {
			writeError(w, 422, apperr.Validation("VALIDATION_INVALID_REQUEST", "Notification route does not exist").WithField("notificationRouteIds"))
			return
		}
	}
	for key := range project.DefaultVariables {
		allowed := false
		for _, rule := range s.gitLabAutomationRules {
			if rule.AllowTrigger && rule.ProviderID == project.ProviderID && (rule.Project == strconv.FormatInt(project.ProjectID, 10) || rule.Project == project.ProjectPath) && containsString(rule.VariableKeys, key) {
				allowed = true
				break
			}
		}
		if !allowed {
			writeError(w, 403, apperr.New(apperr.KindForbidden, "GITLAB_PIPELINE_VARIABLE_FORBIDDEN", "Default variable is outside the controlled automation whitelist"))
			return
		}
	}
	if project.WebhookManaged || previous.WebhookManaged {
		if !s.syncHubWebhook(w, r, project, project.WebhookManaged) {
			return
		}
	}
	project.UpdatedAt = time.Now().UTC()
	if err := s.store.SaveManagedGitLabProject(project, create); err != nil {
		writeError(w, 409, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "gitlab.project.save", ResourceType: "managed_gitlab_project", ResourceID: project.ID, Status: "success", Summary: "Managed GitLab project configuration saved"})
	status := 200
	if create {
		status = 201
	}
	writeJSON(w, status, project)
}

func (s Server) syncHubWebhook(w http.ResponseWriter, r *http.Request, project domain.ManagedGitLabProject, ensure bool) bool {
	manager, ok := s.artifacts.(gitLabProjectWebhookManager)
	if !ok {
		writeError(w, 503, apperr.Dependency("GITLAB_WEBHOOK_MANAGEMENT_UNAVAILABLE", "GitLab webhook manager is unavailable", nil))
		return false
	}
	if !s.enforceGitLabWebhookManagementRefs(w, r, project.ProviderID, ensure) {
		return false
	}
	key := strconv.FormatInt(project.ProjectID, 10)
	if ensure {
		if _, err := manager.EnsureGitLabProjectWebhook(project.ProviderID, key); err != nil {
			writeError(w, 502, err)
			return false
		}
		return true
	}
	status, err := manager.ListGitLabProjectWebhooks(project.ProviderID, key)
	if err != nil {
		writeError(w, 502, err)
		return false
	}
	for _, hook := range status.Items {
		if hook.Managed {
			if err := manager.DeleteGitLabProjectWebhook(project.ProviderID, key, hook.ID); err != nil {
				writeError(w, 502, err)
				return false
			}
		}
	}
	return true
}

func (s Server) deleteManagedGitLabProject(w http.ResponseWriter, r *http.Request) {
	project, err := s.store.ReadManagedGitLabProject(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, err)
		return
	}
	if project.WebhookManaged && !s.syncHubWebhook(w, r, project, false) {
		return
	}
	if err := s.store.DeleteManagedGitLabProject(project.ID); err != nil {
		writeError(w, 500, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "gitlab.project.delete", ResourceType: "managed_gitlab_project", ResourceID: project.ID, Status: "success", Summary: "GitLab project unmanaged; historical pipeline runs retained"})
	w.WriteHeader(204)
}

func (s Server) hubProjectProvider(r *http.Request, enabled bool) (domain.ManagedGitLabProject, gitLabHubProvider, error) {
	project, err := s.store.ReadManagedGitLabProject(r.PathValue("id"))
	if err != nil {
		return project, nil, err
	}
	if enabled && !project.Enabled {
		return project, nil, apperr.Conflict("GITLAB_PROJECT_DISABLED", "Managed project is disabled")
	}
	provider, err := s.hubProvider()
	return project, provider, err
}
func (s Server) gitLabHubRefs(w http.ResponseWriter, r *http.Request) {
	project, provider, err := s.hubProjectProvider(r, false)
	if err != nil {
		writeError(w, 400, err)
		return
	}
	refs, err := provider.ListGitLabHubRefs(project.ProviderID, strconv.FormatInt(project.ProjectID, 10))
	if err != nil {
		writeError(w, 502, err)
		return
	}
	writeJSON(w, 200, refs)
}
func (s Server) listGitLabHubPipelines(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.ReadManagedGitLabProject(r.PathValue("id")); err != nil {
		writeError(w, 404, err)
		return
	}
	runs, err := s.store.ListPipelineRuns(r.PathValue("id"))
	if err != nil {
		writeError(w, 500, err)
		return
	}
	writeJSON(w, 200, runs)
}
func (s Server) hubTriggerAllowed(project domain.ManagedGitLabProject, ref string, variables map[string]string) bool {
	if ref == "" {
		return false
	}
	matched := false
	for _, pattern := range project.AllowedTriggerRefs {
		if ok, _ := path.Match(pattern, ref); ok {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	for key, value := range variables {
		if !validHubVariable(key, value) {
			return false
		}
	}
	for _, rule := range s.gitLabAutomationRules {
		if !rule.AllowTrigger || rule.ProviderID != project.ProviderID || (rule.Project != strconv.FormatInt(project.ProjectID, 10) && rule.Project != project.ProjectPath) {
			continue
		}
		matched := false
		for _, pattern := range rule.Refs {
			if ok, _ := path.Match(pattern, ref); ok {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		allowed := true
		for key := range variables {
			if !containsString(rule.VariableKeys, key) {
				allowed = false
				break
			}
		}
		if allowed {
			return true
		}
	}
	return false
}
func (s Server) triggerGitLabHubPipeline(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Ref       string            `json:"ref"`
		Variables map[string]string `json:"variables"`
	}
	if !hubDecode(w, r, &input) {
		return
	}
	project, provider, err := s.hubProjectProvider(r, true)
	if err != nil {
		writeError(w, 400, err)
		return
	}
	variables := map[string]string{}
	for key, value := range project.DefaultVariables {
		variables[key] = value
	}
	for key, value := range input.Variables {
		variables[key] = value
	}
	input.Ref = strings.TrimSpace(input.Ref)
	if len(variables) > 50 || !s.hubTriggerAllowed(project, input.Ref, variables) {
		writeError(w, 403, apperr.New(apperr.KindForbidden, "GITLAB_PIPELINE_TRIGGER_FORBIDDEN", "Ref or variables are outside the managed project and automation whitelist"))
		return
	}
	pipeline, err := provider.TriggerGitLabPipeline(project.ProviderID, strconv.FormatInt(project.ProjectID, 10), input.Ref, variables)
	if err != nil {
		writeError(w, 502, err)
		return
	}
	if pipeline.Ref != input.Ref {
		writeError(w, 502, apperr.Dependency("GITLAB_PIPELINE_IDENTITY_MISMATCH", "Triggered pipeline ref does not match", nil))
		return
	}
	run, err := s.saveHubPipeline(project, pipeline, "vela_manual", authActor(r), nil, false)
	if err != nil {
		writeError(w, 500, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "gitlab.hub.pipeline.trigger", ResourceType: "gitlab_pipeline", ResourceID: strconv.FormatInt(run.PipelineID, 10), Status: "accepted", Summary: "Managed pipeline triggered without component verification", Metadata: map[string]string{"managedProjectId": project.ID, "ref": input.Ref}})
	writeJSON(w, 202, run)
}
func hubPositiveID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.Validation("VALIDATION_INVALID_REQUEST", name+" must be positive").WithField(name)
	}
	return id, nil
}
func (s Server) mutateGitLabHubPipeline(w http.ResponseWriter, r *http.Request) {
	project, provider, err := s.hubProjectProvider(r, true)
	if err != nil {
		writeError(w, 400, err)
		return
	}
	id, err := hubPositiveID(r, "pipelineId")
	if err != nil {
		writeError(w, 422, err)
		return
	}
	run, err := s.store.ReadPipelineRun(project.ProviderID, project.ProjectID, id)
	if err != nil {
		writeError(w, 404, err)
		return
	}
	if run.ManagedProjectID != project.ID || !s.hubTriggerAllowed(project, run.Ref, project.DefaultVariables) {
		writeError(w, 403, apperr.New(apperr.KindForbidden, "GITLAB_PIPELINE_TRIGGER_FORBIDDEN", "Pipeline ref is no longer allowed"))
		return
	}
	action := path.Base(r.URL.Path)
	pipeline, err := provider.MutateGitLabHubPipeline(project.ProviderID, strconv.FormatInt(project.ProjectID, 10), id, action)
	if err != nil {
		writeError(w, 502, err)
		return
	}
	if pipeline.ID != id || pipeline.Ref != run.Ref || pipeline.SHA != run.CommitSHA {
		writeError(w, 502, apperr.Dependency("GITLAB_PIPELINE_IDENTITY_MISMATCH", "Pipeline action changed the pipeline identity", nil))
		return
	}
	run, err = s.saveHubPipeline(project, pipeline, "", "", nil, action == "retry")
	if err != nil {
		writeError(w, 500, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "gitlab.hub.pipeline." + action, ResourceType: "gitlab_pipeline", ResourceID: strconv.FormatInt(id, 10), Status: "success", Summary: "Managed pipeline action accepted"})
	writeJSON(w, 200, run)
}
func (s Server) gitLabHubJobs(w http.ResponseWriter, r *http.Request) {
	project, provider, err := s.hubProjectProvider(r, false)
	if err != nil {
		writeError(w, 400, err)
		return
	}
	id, err := hubPositiveID(r, "pipelineId")
	if err != nil {
		writeError(w, 422, err)
		return
	}
	jobs, err := provider.ListGitLabHubJobs(project.ProviderID, strconv.FormatInt(project.ProjectID, 10), id)
	if err != nil {
		writeError(w, 502, err)
		return
	}
	writeJSON(w, 200, jobs)
}
func (s Server) gitLabHubLogTail(w http.ResponseWriter, r *http.Request) {
	project, provider, err := s.hubProjectProvider(r, false)
	if err != nil {
		writeError(w, 400, err)
		return
	}
	id, err := hubPositiveID(r, "jobId")
	if err != nil {
		writeError(w, 422, err)
		return
	}
	lines := 200
	if raw := r.URL.Query().Get("lines"); raw != "" {
		lines, err = strconv.Atoi(raw)
		if err != nil {
			writeError(w, 422, apperr.Validation("VALIDATION_INVALID_REQUEST", "lines must be an integer"))
			return
		}
	}
	tail, err := provider.GetGitLabHubJobLogTail(project.ProviderID, strconv.FormatInt(project.ProjectID, 10), id, lines)
	if err != nil {
		writeError(w, 502, err)
		return
	}
	writeJSON(w, 200, tail)
}

func (s Server) saveHubPipeline(project domain.ManagedGitLabProject, pipeline domain.GitLabPipeline, source, actor string, jobs []domain.GitLabJob, restart bool) (domain.PipelineRun, error) {
	if pipeline.ID <= 0 || pipeline.ProjectID != project.ProjectID || pipeline.Ref == "" || pipeline.SHA == "" || pipeline.Status == "" {
		return domain.PipelineRun{}, apperr.Dependency("GITLAB_PIPELINE_IDENTITY_MISMATCH", "GitLab returned an incomplete or mismatched pipeline", nil)
	}
	now := time.Now().UTC()
	created, err := time.Parse(time.RFC3339Nano, pipeline.CreatedAt)
	if err != nil {
		created = now
	}
	updated, err := time.Parse(time.RFC3339Nano, pipeline.UpdatedAt)
	if err != nil {
		updated = now
	}
	if source == "" {
		source = pipeline.Source
	}
	if source == "" {
		source = "gitlab"
	}
	run := domain.PipelineRun{ManagedProjectID: project.ID, ProviderID: project.ProviderID, ProjectID: project.ProjectID, PipelineID: pipeline.ID, ProjectPath: project.ProjectPath, Ref: pipeline.Ref, CommitSHA: pipeline.SHA, Status: pipeline.Status, WebURL: pipeline.WebURL, Source: source, TriggeredBy: actor, CreatedAt: created, UpdatedAt: updated, ObservedAt: now}
	if jobs != nil {
		run.JobsSummary = map[string]int{}
		run.FailedJobs = []domain.GitLabJob{}
		for _, job := range jobs {
			if job.PipelineID != pipeline.ID {
				return domain.PipelineRun{}, apperr.New(apperr.KindForbidden, "GITLAB_JOB_IDENTITY_MISMATCH", "Job pipeline identity does not match")
			}
			run.JobsSummary[job.Status]++
			if job.Status == "failed" {
				run.FailedJobs = append(run.FailedJobs, job)
			}
		}
	}
	if jobs != nil {
		run.JobsUpdatedAt = updated
	}
	return s.store.UpsertPipelineRun(run, restart)
}

func (s Server) claimHubTerminal(project domain.ManagedGitLabProject, run domain.PipelineRun) error {
	if !project.Enabled || !containsString(project.NotifyOn, run.Status) || !domain.GitLabPipelineTerminal(run.Status) || run.NotifiedTerminalStatus == run.Status {
		return nil
	}
	key := store.PipelineRunKey(run.ProviderID, run.ProjectID, run.PipelineID) + "_" + run.Status
	now := time.Now().UTC()
	severity := "info"
	if run.Status == "failed" {
		severity = "error"
	}
	notice := domain.Notification{ID: "ntf_gl_" + key, CreatedAt: now, Type: "gitlab.pipeline." + run.Status, Severity: severity, Title: project.Name + " 流水线" + pipelineNotificationStatus(run.Status), Message: fmt.Sprintf("%s / %s：流水线 %d %s（%s）。", project.ProjectPath, run.Ref, run.PipelineID, pipelineNotificationStatus(run.Status), run.Status), ResourceType: "gitlab_pipeline", ResourceID: strconv.FormatInt(run.PipelineID, 10), ActionURL: "/gitlab-projects", Metadata: map[string]string{"managedProjectId": project.ID, "providerId": run.ProviderID, "projectId": strconv.FormatInt(run.ProjectID, 10), "pipelineId": strconv.FormatInt(run.PipelineID, 10), "status": run.Status, "ref": run.Ref, "commitSha": run.CommitSHA}}
	event := domain.GitLabHubNotification{ID: key, ProviderID: run.ProviderID, ProjectID: run.ProjectID, PipelineID: run.PipelineID, Status: run.Status, Notification: notice, Routes: []domain.NotificationRoute{}, Deliveries: []domain.NotificationDelivery{}}
	settings, found, err := s.store.ReadNotificationRoutingSettings()
	if err != nil {
		return err
	}
	if found && settings.Enabled {
		for _, route := range settings.Routes {
			if !route.Enabled || !containsString(project.NotificationRouteIDs, route.ID) || !notificationRouteMatches(route, notice) {
				continue
			}
			event.Routes = append(event.Routes, route)
			event.Deliveries = append(event.Deliveries, domain.NotificationDelivery{ID: "ntd_gl_" + key + "_" + route.ID, NotificationID: notice.ID, RouteID: route.ID, RouteName: route.Name, Kind: route.Kind, Status: "queued", CreatedAt: now, UpdatedAt: now})
		}
	}
	_, err = s.store.ClaimGitLabHubTerminal(event)
	return err
}

// receiveHubPipeline observes canonical GitLab state rather than trusting event
// ordering. The existing authenticated webhook entry point calls it only after
// credential governance and the provider project boundary have succeeded.
func (s Server) receiveHubPipeline(providerID string, envelope gitLabEventEnvelope) (bool, error) {
	projects, err := s.store.ListManagedGitLabProjects()
	if err != nil {
		return false, err
	}
	for _, project := range projects {
		if !project.Enabled || project.ProviderID != providerID || project.ProjectID != envelope.Project.ID {
			continue
		}
		actor := envelope.User.Username
		if actor == "" && envelope.User.ID > 0 {
			actor = strconv.FormatInt(envelope.User.ID, 10)
		}
		now := time.Now().UTC()
		created, _ := time.Parse(time.RFC3339Nano, envelope.ObjectAttributes.CreatedAt)
		updated, _ := time.Parse(time.RFC3339Nano, envelope.ObjectAttributes.UpdatedAt)
		if created.IsZero() {
			created = now
		}
		source := envelope.ObjectAttributes.Source
		if source == "" {
			source = "gitlab_webhook"
		}
		observed := domain.PipelineRun{ManagedProjectID: project.ID, ProviderID: providerID, ProjectID: project.ProjectID, PipelineID: envelope.ObjectAttributes.ID, ProjectPath: project.ProjectPath, Ref: envelope.ObjectAttributes.Ref, CommitSHA: envelope.ObjectAttributes.SHA, Status: envelope.ObjectAttributes.Status, WebURL: envelope.ObjectAttributes.URL, Source: source, TriggeredBy: actor, CreatedAt: created, UpdatedAt: updated, ObservedAt: now}
		if _, err := s.store.UpsertPipelineRun(observed, false); err != nil {
			return true, err
		}
		provider, err := s.hubProvider()
		if err != nil {
			return true, err
		}
		pipeline, err := provider.GetGitLabHubPipeline(providerID, strconv.FormatInt(project.ProjectID, 10), envelope.ObjectAttributes.ID)
		if err != nil {
			return true, err
		}
		run, err := s.saveHubPipeline(project, pipeline, "", actor, nil, false)
		if err != nil {
			return true, err
		}
		jobs, err := provider.ListGitLabHubJobs(providerID, strconv.FormatInt(project.ProjectID, 10), pipeline.ID)
		if err != nil {
			return true, err
		}
		run, err = s.saveHubPipeline(project, pipeline, "", actor, jobs, false)
		if err != nil {
			return true, err
		}
		return true, s.claimHubTerminal(project, run)
	}
	return false, nil
}

// RunGitLabHub is the single-instance compensation coordinator. Durable state
// survives restarts; the process-local CAS prevents duplicate local pollers.
func (s Server) RunGitLabHub(ctx context.Context) error {
	if s.gitLabHub == nil {
		return errors.New("GitLab hub runtime is not initialized")
	}
	if !s.gitLabHub.running.CompareAndSwap(false, true) {
		return apperr.Conflict("GITLAB_HUB_ALREADY_RUNNING", "GitLab hub coordinator is already running")
	}
	defer s.gitLabHub.running.Store(false)
	ticker := time.NewTicker(s.gitLabHub.interval)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		if err := s.refreshGitLabHub(ctx); err != nil {
			slog.Warn("GitLab hub reconciliation failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
func (s Server) refreshGitLabHub(ctx context.Context) error {
	projects, err := s.store.ListManagedGitLabProjects()
	if err != nil {
		return err
	}
	runs, err := s.store.ListPipelineRuns("")
	if err != nil {
		return err
	}
	byID := map[string]domain.ManagedGitLabProject{}
	for _, project := range projects {
		byID[project.ID] = project
	}
	var failures []error
	for _, run := range runs {
		if ctx.Err() != nil {
			return nil
		}
		project, ok := byID[run.ManagedProjectID]
		if !ok {
			project = domain.ManagedGitLabProject{ID: run.ManagedProjectID, ProviderID: run.ProviderID, ProjectID: run.ProjectID, ProjectPath: run.ProjectPath}
		}
		if !domain.GitLabPipelineTerminal(run.Status) || run.JobsUpdatedAt.IsZero() || run.JobsUpdatedAt.Before(run.UpdatedAt) {
			provider, err := s.hubProvider()
			if err != nil {
				failures = append(failures, err)
				continue
			}
			pipeline, err := provider.GetGitLabHubPipeline(run.ProviderID, strconv.FormatInt(run.ProjectID, 10), run.PipelineID)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			run, err = s.saveHubPipeline(project, pipeline, "", "", nil, false)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			jobs, err := provider.ListGitLabHubJobs(run.ProviderID, strconv.FormatInt(run.ProjectID, 10), run.PipelineID)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			run, err = s.saveHubPipeline(project, pipeline, "", "", jobs, false)
			if err != nil {
				failures = append(failures, err)
				continue
			}
		}
		if err := s.claimHubTerminal(project, run); err != nil {
			failures = append(failures, err)
		}
	}
	pending, err := s.store.ListGitLabHubPendingNotifications()
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	for _, pendingEvent := range pending {
		event, claimed, err := s.store.ClaimGitLabHubDispatch(pendingEvent.ID)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !claimed {
			continue
		}
		for index, route := range event.Routes {
			s.dispatchNotificationRoute(route, event.Notification, event.Deliveries[index])
		}
	}
	return errors.Join(failures...)
}
