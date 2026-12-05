package domain

import "time"

// ManagedGitLabProject narrows an existing governed provider to one observed project.
// It does not confer verified-component or release publication authority.
type ManagedGitLabProject struct {
	ID                   string            `json:"id"`
	ProviderID           string            `json:"providerId"`
	ProjectID            int64             `json:"projectId"`
	ProjectPath          string            `json:"projectPath"`
	Name                 string            `json:"name"`
	Stack                string            `json:"stack"`
	ComponentID          string            `json:"componentId,omitempty"`
	AllowedTriggerRefs   []string          `json:"allowedTriggerRefs"`
	DefaultVariables     map[string]string `json:"defaultVariables"`
	NotificationRouteIDs []string          `json:"notificationRouteIds"`
	NotifyOn             []string          `json:"notifyOn"`
	WebhookManaged       bool              `json:"webhookManaged"`
	Enabled              bool              `json:"enabled"`
	UpdatedAt            time.Time         `json:"updatedAt"`
}

type PipelineRun struct {
	ManagedProjectID       string         `json:"managedProjectId"`
	ProviderID             string         `json:"providerId"`
	ProjectID              int64          `json:"projectId"`
	PipelineID             int64          `json:"pipelineId"`
	ProjectPath            string         `json:"projectPath"`
	Ref                    string         `json:"ref"`
	CommitSHA              string         `json:"commitSha"`
	Status                 string         `json:"status"`
	WebURL                 string         `json:"webUrl"`
	Source                 string         `json:"source"`
	TriggeredBy            string         `json:"triggeredBy"`
	JobsSummary            map[string]int `json:"jobsSummary"`
	FailedJobs             []GitLabJob    `json:"failedJobs"`
	NotifiedTerminalStatus string         `json:"notifiedTerminalStatus"`
	CreatedAt              time.Time      `json:"createdAt"`
	UpdatedAt              time.Time      `json:"updatedAt"`
	ObservedAt             time.Time      `json:"observedAt"`
	JobsUpdatedAt          time.Time      `json:"jobsUpdatedAt"`
}

func GitLabPipelineTerminal(status string) bool {
	return status == "success" || status == "failed" || status == "canceled" || status == "skipped"
}

type GitLabHubRef struct {
	Name      string `json:"name"`
	CommitSHA string `json:"commitSha"`
}

type GitLabHubRefs struct {
	Branches []GitLabHubRef `json:"branches"`
	Tags     []GitLabHubRef `json:"tags"`
}

type GitLabHubLogTail struct {
	JobID      int64  `json:"jobId"`
	PipelineID int64  `json:"pipelineId"`
	Lines      int    `json:"lines"`
	Tail       string `json:"tail"`
	Truncated  bool   `json:"truncated"`
}

// GitLabHubNotification is a durable terminal-state claim and outbox snapshot.
// DispatchClaimed is persisted before using the existing notification dispatcher.
type GitLabHubNotification struct {
	ID              string                 `json:"id"`
	ProviderID      string                 `json:"providerId"`
	ProjectID       int64                  `json:"projectId"`
	PipelineID      int64                  `json:"pipelineId"`
	Status          string                 `json:"status"`
	Notification    Notification           `json:"notification"`
	Routes          []NotificationRoute    `json:"routes"`
	Deliveries      []NotificationDelivery `json:"deliveries"`
	DispatchClaimed bool                   `json:"dispatchClaimed"`
}
