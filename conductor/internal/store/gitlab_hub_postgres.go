package store

import (
	"database/sql"
	"encoding/json"
	"sort"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

// GitLabHubDDL is appended to the existing migration statements. The single
// ledger row serializes project identity, observations and notification claims.
const GitLabHubDDL = `create table if not exists gitlab_hub_state (
  id integer primary key check (id = 1),
  payload jsonb not null
);`

func (s *PostgresStore) readGitLabHub() (gitLabHubState, error) {
	var state gitLabHubState
	var raw []byte
	err := s.db.QueryRow(`select payload from gitlab_hub_state where id=1`).Scan(&raw)
	if err == sql.ErrNoRows {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(raw, &state)
	return state, err
}

func (s *PostgresStore) updateGitLabHub(fn func(*gitLabHubState, *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`insert into gitlab_hub_state (id,payload) values (1,'{}'::jsonb) on conflict (id) do nothing`); err != nil {
		return err
	}
	var raw []byte
	if err := tx.QueryRow(`select payload from gitlab_hub_state where id=1 for update`).Scan(&raw); err != nil {
		return err
	}
	var state gitLabHubState
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	if err := fn(&state, tx); err != nil {
		return err
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`update gitlab_hub_state set payload=$1::jsonb where id=1`, string(payload)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) ListManagedGitLabProjects() ([]domain.ManagedGitLabProject, error) {
	state, err := s.readGitLabHub()
	if state.Projects == nil {
		state.Projects = []domain.ManagedGitLabProject{}
	}
	return state.Projects, err
}

func (s *PostgresStore) ReadManagedGitLabProject(id string) (domain.ManagedGitLabProject, error) {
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

func (s *PostgresStore) SaveManagedGitLabProject(project domain.ManagedGitLabProject, create bool) error {
	return s.updateGitLabHub(func(state *gitLabHubState, _ *sql.Tx) error {
		index, err := validateManagedProjectWrite(project, state.Projects, create)
		if err != nil {
			return err
		}
		if index < 0 {
			state.Projects = append(state.Projects, project)
		} else {
			state.Projects[index] = project
		}
		return nil
	})
}

func (s *PostgresStore) DeleteManagedGitLabProject(id string) error {
	return s.updateGitLabHub(func(state *gitLabHubState, _ *sql.Tx) error {
		for i, project := range state.Projects {
			if project.ID == id {
				state.Projects = append(state.Projects[:i], state.Projects[i+1:]...)
				return nil
			}
		}
		return apperr.NotFound("managed GitLab project", id)
	})
}

func (s *PostgresStore) UpsertPipelineRun(run domain.PipelineRun, restart bool) (domain.PipelineRun, error) {
	err := s.updateGitLabHub(func(state *gitLabHubState, _ *sql.Tx) error {
		for i, existing := range state.Runs {
			if samePipelineRun(existing, run) {
				run = mergePipelineRun(existing, run, restart)
				state.Runs[i] = run
				return nil
			}
		}
		run = mergePipelineRun(domain.PipelineRun{}, run, false)
		state.Runs = append(state.Runs, run)
		return nil
	})
	return run, err
}

func (s *PostgresStore) ReadPipelineRun(provider string, project, pipeline int64) (domain.PipelineRun, error) {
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

func (s *PostgresStore) ListPipelineRuns(projectID string) ([]domain.PipelineRun, error) {
	state, err := s.readGitLabHub()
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

func (s *PostgresStore) ClaimGitLabHubTerminal(event domain.GitLabHubNotification) (bool, error) {
	claimed := false
	err := s.updateGitLabHub(func(state *gitLabHubState, _ *sql.Tx) error {
		for i := range state.Runs {
			run := &state.Runs[i]
			if run.ProviderID != event.ProviderID || run.ProjectID != event.ProjectID || run.PipelineID != event.PipelineID {
				continue
			}
			if !domain.GitLabPipelineTerminal(run.Status) || run.Status != event.Status || run.NotifiedTerminalStatus == event.Status {
				return nil
			}
			for _, existing := range state.Notifications {
				if existing.ID == event.ID {
					return nil
				}
			}
			run.NotifiedTerminalStatus = event.Status
			state.Notifications = append(state.Notifications, event)
			claimed = true
			return nil
		}
		return apperr.NotFound("pipeline run", event.ID)
	})
	return claimed && err == nil, err
}

func (s *PostgresStore) ListGitLabHubPendingNotifications() ([]domain.GitLabHubNotification, error) {
	state, err := s.readGitLabHub()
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

func (s *PostgresStore) ClaimGitLabHubDispatch(id string) (domain.GitLabHubNotification, bool, error) {
	var event domain.GitLabHubNotification
	claimed := false
	err := s.updateGitLabHub(func(state *gitLabHubState, tx *sql.Tx) error {
		for i := range state.Notifications {
			if state.Notifications[i].ID != id {
				continue
			}
			event = state.Notifications[i]
			if event.DispatchClaimed {
				return nil
			}
			n := event.Notification
			payload, err := json.Marshal(n)
			if err != nil {
				return err
			}
			metadata, err := json.Marshal(n.Metadata)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`insert into notifications (id,type,severity,resource_type,resource_id,product_id,build_id,upload_id,runner_id,read_at,metadata,payload,created_at) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12::jsonb,$13) on conflict (id) do nothing`, n.ID, n.Type, n.Severity, n.ResourceType, n.ResourceID, n.ProductID, n.BuildID, n.UploadID, n.RunnerID, n.ReadAt, string(metadata), string(payload), n.CreatedAt); err != nil {
				return err
			}
			for _, delivery := range event.Deliveries {
				payload, err := json.Marshal(delivery)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(`insert into notification_deliveries (id,notification_id,route_id,status,created_at,updated_at,payload) values ($1,$2,$3,$4,$5,$6,$7::jsonb) on conflict (id) do nothing`, delivery.ID, delivery.NotificationID, delivery.RouteID, delivery.Status, delivery.CreatedAt, delivery.UpdatedAt, string(payload)); err != nil {
					return err
				}
			}
			event.DispatchClaimed = true
			state.Notifications[i] = event
			claimed = true
			return nil
		}
		return apperr.NotFound("GitLab terminal notification", id)
	})
	return event, claimed && err == nil, err
}
