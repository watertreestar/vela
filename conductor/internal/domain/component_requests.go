package domain

import "time"

// ComponentExpectedOutput identifies one controlled product of a CI request.
type ComponentExpectedOutput struct {
	ComponentID string `json:"componentId"`
	Version     string `json:"version"`
	Platform    string `json:"platform"`
}

// ComponentBuildRequest is persisted before any external pipeline submission.
// Revision guards every transition, including cancellation versus adoption.
type ComponentBuildRequest struct {
	ID                string                    `json:"id"`
	Revision          int                       `json:"revision"`
	IdempotencyKey    string                    `json:"idempotencyKey,omitempty"`
	RequestHash       string                    `json:"requestHash"`
	ProviderID        string                    `json:"providerId"`
	ProjectID         int64                     `json:"projectId"`
	ProjectPath       string                    `json:"projectPath"`
	Ref               string                    `json:"ref"`
	CommitSHA         string                    `json:"commitSha"`
	Expected          []ComponentExpectedOutput `json:"expected"`
	Variables         map[string]string         `json:"variables,omitempty"`
	InputProviderID   string                    `json:"inputProviderId"`
	OutputPrefix      string                    `json:"outputPrefix"`
	ManifestKey       string                    `json:"manifestKey,omitempty"`
	PipelineID        int64                     `json:"pipelineId,omitempty"`
	JobID             int64                     `json:"jobId,omitempty"`
	Status            string                    `json:"status"`
	ErrorCode         string                    `json:"errorCode,omitempty"`
	Message           string                    `json:"message,omitempty"`
	CancellationError string                    `json:"cancellationError,omitempty"`
	CreatedBy         string                    `json:"createdBy"`
	CreatedAt         time.Time                 `json:"createdAt"`
	UpdatedAt         time.Time                 `json:"updatedAt"`
	Deadline          time.Time                 `json:"deadline"`
}

func (r ComponentBuildRequest) Terminal() bool {
	return r.Status == "succeeded" || r.Status == "failed" || r.Status == "canceled"
}

// Verification evidence is written only by the pull coordinator after validating
// GitLab execution and the complete set of actual bytes.
type ComponentVerification struct {
	Status      string    `json:"status"`
	VerifiedAt  time.Time `json:"verifiedAt"`
	ManifestKey string    `json:"manifestKey"`
}

type ComponentStorageObject struct {
	Key       string `json:"key"`
	Size      int64  `json:"size"`
	VersionID string `json:"versionId,omitempty"`
	Verified  bool   `json:"verified"`
}

// ComponentBuildPolicy governs which GitLab projects, refs, components, platforms,
// and user variables are allowed when creating controlled component build requests.
type ComponentBuildPolicy struct {
	ProviderID   string   `json:"providerId"`
	Project      string   `json:"project"`
	Refs         []string `json:"refs"`
	ComponentIDs []string `json:"componentIds"`
	Platforms    []string `json:"platforms"`
	VariableKeys []string `json:"variableKeys,omitempty"`
}

// ComponentBuildPolicySettings stores control-plane managed component build policies.
type ComponentBuildPolicySettings struct {
	Origin    string                 `json:"origin,omitempty"`
	Policies  []ComponentBuildPolicy `json:"policies"`
	UpdatedAt time.Time              `json:"updatedAt,omitempty"`
}
