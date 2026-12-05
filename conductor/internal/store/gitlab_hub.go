package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

// GitLabHubStore is embedded in Store by the integration owner.
type GitLabHubStore interface {
	ListManagedGitLabProjects() ([]domain.ManagedGitLabProject, error)
	ReadManagedGitLabProject(string) (domain.ManagedGitLabProject, error)
	SaveManagedGitLabProject(domain.ManagedGitLabProject, bool) error
	DeleteManagedGitLabProject(string) error
	UpsertPipelineRun(domain.PipelineRun, bool) (domain.PipelineRun, error)
	ReadPipelineRun(string, int64, int64) (domain.PipelineRun, error)
	ListPipelineRuns(string) ([]domain.PipelineRun, error)
	ClaimGitLabHubTerminal(domain.GitLabHubNotification) (bool, error)
	ListGitLabHubPendingNotifications() ([]domain.GitLabHubNotification, error)
	ClaimGitLabHubDispatch(string) (domain.GitLabHubNotification, bool, error)
}

type gitLabHubState struct {
	Projects      []domain.ManagedGitLabProject  `json:"projects"`
	Runs          []domain.PipelineRun           `json:"runs"`
	Notifications []domain.GitLabHubNotification `json:"notifications"`
}

func PipelineRunKey(provider string, project, pipeline int64) string {
	raw, _ := json.Marshal([]any{provider, project, pipeline})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func mergePipelineRun(current, incoming domain.PipelineRun, restart bool) domain.PipelineRun {
	if current.ProviderID == "" {
		incoming.NotifiedTerminalStatus = ""
		if incoming.JobsSummary == nil {
			incoming.JobsSummary = map[string]int{}
		}
		if incoming.FailedJobs == nil {
			incoming.FailedJobs = []domain.GitLabJob{}
		}
		return incoming
	}
	if incoming.UpdatedAt.Before(current.UpdatedAt) || (incoming.UpdatedAt.Equal(current.UpdatedAt) && domain.GitLabPipelineTerminal(current.Status) && !domain.GitLabPipelineTerminal(incoming.Status) && !restart) {
		return current
	}
	// Equal-version webhook deliveries may arrive in either order. Never roll a
	// terminal observation back or replace it with a different equal-version end.
	if incoming.UpdatedAt.Equal(current.UpdatedAt) && domain.GitLabPipelineTerminal(current.Status) && !restart && incoming.Status != current.Status {
		return current
	}
	if incoming.CreatedAt.IsZero() || current.CreatedAt.Before(incoming.CreatedAt) {
		incoming.CreatedAt = current.CreatedAt
	}
	if current.Source == "vela_manual" {
		incoming.Source, incoming.TriggeredBy = current.Source, current.TriggeredBy
	}
	if incoming.Source == "" {
		incoming.Source = current.Source
	}
	if incoming.TriggeredBy == "" {
		incoming.TriggeredBy = current.TriggeredBy
	}
	incoming.NotifiedTerminalStatus = current.NotifiedTerminalStatus
	if incoming.JobsSummary == nil {
		incoming.JobsSummary = current.JobsSummary
		incoming.FailedJobs = current.FailedJobs
		incoming.JobsUpdatedAt = current.JobsUpdatedAt
	}
	if restart {
		incoming.JobsSummary = map[string]int{}
		incoming.FailedJobs = []domain.GitLabJob{}
		incoming.JobsUpdatedAt = time.Time{}
	}
	return incoming
}

func (s *JSONStore) readGitLabHubLocked() (gitLabHubState, error) {
	var state gitLabHubState
	raw, err := os.ReadFile(filepath.Join(s.dataDir, "gitlab_hub.json"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(raw, &state)
	return state, err
}

func (s *JSONStore) writeGitLabHubLocked(state gitLabHubState) error {
	return writeJSONAtomic(filepath.Join(s.dataDir, "gitlab_hub.json"), state)
}

func (s *JSONStore) ListManagedGitLabProjects() ([]domain.ManagedGitLabProject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readGitLabHubLocked()
	if state.Projects == nil {
		state.Projects = []domain.ManagedGitLabProject{}
	}
	return state.Projects, err
}

func (s *JSONStore) ReadManagedGitLabProject(id string) (domain.ManagedGitLabProject, error) {
	projects, err := s.ListManagedGitLabProjects()
	if err != nil {
		return domain.ManagedGitLabProject{}, err
	}
	for _, project := range projects {
		if project.ID == id {
			return project, nil
		}
	}
	return domain.ManagedGitLabProject{}, apperr.NotFound("managed GitLab project", id)
}

func validateManagedProjectWrite(project domain.ManagedGitLabProject, projects []domain.ManagedGitLabProject, create bool) (int, error) {
	index := -1
	for i, existing := range projects {
		if existing.ID == project.ID {
			index = i
			continue
		}
		if existing.ProviderID == project.ProviderID && existing.ProjectID == project.ProjectID {
			return -1, apperr.Conflict("GITLAB_PROJECT_ALREADY_MANAGED", "GitLab project is already managed")
		}
	}
	if create && index >= 0 {
		return -1, apperr.Conflict("GITLAB_PROJECT_ALREADY_MANAGED", "Managed project already exists")
	}
	if !create && index < 0 {
		return -1, apperr.NotFound("managed GitLab project", project.ID)
	}
	if index >= 0 && (projects[index].ProviderID != project.ProviderID || projects[index].ProjectID != project.ProjectID) {
		return -1, apperr.Conflict("GITLAB_PROJECT_IDENTITY_IMMUTABLE", "Managed project identity cannot be changed")
	}
	return index, nil
}

func (s *JSONStore) SaveManagedGitLabProject(project domain.ManagedGitLabProject, create bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readGitLabHubLocked()
	if err != nil {
		return err
	}
	index, err := validateManagedProjectWrite(project, state.Projects, create)
	if err != nil {
		return err
	}
	if index < 0 {
		state.Projects = append(state.Projects, project)
	} else {
		state.Projects[index] = project
	}
	return s.writeGitLabHubLocked(state)
}

func (s *JSONStore) DeleteManagedGitLabProject(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readGitLabHubLocked()
	if err != nil {
		return err
	}
	for i, project := range state.Projects {
		if project.ID == id {
			state.Projects = append(state.Projects[:i], state.Projects[i+1:]...)
			return s.writeGitLabHubLocked(state)
		}
	}
	return apperr.NotFound("managed GitLab project", id)
}

func samePipelineRun(a, b domain.PipelineRun) bool {
	return a.ProviderID == b.ProviderID && a.ProjectID == b.ProjectID && a.PipelineID == b.PipelineID
}

func (s *JSONStore) UpsertPipelineRun(run domain.PipelineRun, restart bool) (domain.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readGitLabHubLocked()
	if err != nil {
		return domain.PipelineRun{}, err
	}
	for i, existing := range state.Runs {
		if samePipelineRun(existing, run) {
			run = mergePipelineRun(existing, run, restart)
			state.Runs[i] = run
			return run, s.writeGitLabHubLocked(state)
		}
	}
	run = mergePipelineRun(domain.PipelineRun{}, run, false)
	state.Runs = append(state.Runs, run)
	return run, s.writeGitLabHubLocked(state)
}

func (s *JSONStore) ReadPipelineRun(provider string, project, pipeline int64) (domain.PipelineRun, error) {
	runs, err := s.ListPipelineRuns("")
	if err != nil {
		return domain.PipelineRun{}, err
	}
	for _, run := range runs {
		if run.ProviderID == provider && run.ProjectID == project && run.PipelineID == pipeline {
			return run, nil
		}
	}
	return domain.PipelineRun{}, apperr.NotFound("pipeline run", PipelineRunKey(provider, project, pipeline))
}

func (s *JSONStore) ListPipelineRuns(projectID string) ([]domain.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readGitLabHubLocked()
	if err != nil {
		return nil, err
	}
	result := []domain.PipelineRun{}
	for _, run := range state.Runs {
		if projectID == "" || run.ManagedProjectID == projectID {
			result = append(result, run)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	return result, nil
}

func (s *JSONStore) ClaimGitLabHubTerminal(event domain.GitLabHubNotification) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readGitLabHubLocked()
	if err != nil {
		return false, err
	}
	for i := range state.Runs {
		run := &state.Runs[i]
		if run.ProviderID != event.ProviderID || run.ProjectID != event.ProjectID || run.PipelineID != event.PipelineID {
			continue
		}
		if !domain.GitLabPipelineTerminal(run.Status) || run.Status != event.Status || run.NotifiedTerminalStatus == event.Status {
			return false, nil
		}
		for _, existing := range state.Notifications {
			if existing.ID == event.ID {
				return false, nil
			}
		}
		run.NotifiedTerminalStatus = event.Status
		state.Notifications = append(state.Notifications, event)
		return true, s.writeGitLabHubLocked(state)
	}
	return false, apperr.NotFound("pipeline run", event.ID)
}

func (s *JSONStore) ListGitLabHubPendingNotifications() ([]domain.GitLabHubNotification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readGitLabHubLocked()
	if err != nil {
		return nil, err
	}
	result := []domain.GitLabHubNotification{}
	for _, event := range state.Notifications {
		if !event.DispatchClaimed {
			result = append(result, event)
		}
	}
	return result, nil
}

// Each materialization step is restart-idempotent. A crash before the final
// claim resumes staging; a crash after it never repeats an external send.
func (s *JSONStore) ClaimGitLabHubDispatch(id string) (domain.GitLabHubNotification, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readGitLabHubLocked()
	if err != nil {
		return domain.GitLabHubNotification{}, false, err
	}
	for i := range state.Notifications {
		event := &state.Notifications[i]
		if event.ID != id {
			continue
		}
		if event.DispatchClaimed {
			return *event, false, nil
		}
		notices, err := s.readNotificationsLocked()
		if err != nil {
			return *event, false, err
		}
		found := false
		for _, notice := range notices {
			if notice.ID == event.Notification.ID {
				found = true
				break
			}
		}
		if !found {
			notices = append(notices, event.Notification)
			if err := s.writeNotificationsLocked(notices); err != nil {
				return *event, false, err
			}
		}
		deliveries, err := s.readNotificationDeliveriesLocked()
		if err != nil {
			return *event, false, err
		}
		for _, delivery := range event.Deliveries {
			found := false
			for _, existing := range deliveries {
				if existing.ID == delivery.ID {
					found = true
					break
				}
			}
			if !found {
				deliveries = append(deliveries, delivery)
			}
		}
		if err := writeJSONAtomic(s.notificationDeliveriesFile, deliveries); err != nil {
			return *event, false, err
		}
		event.DispatchClaimed = true
		err = s.writeGitLabHubLocked(state)
		return *event, err == nil, err
	}
	return domain.GitLabHubNotification{}, false, apperr.NotFound("GitLab terminal notification", id)
}
