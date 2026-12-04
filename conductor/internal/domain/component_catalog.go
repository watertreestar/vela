package domain

import (
	"encoding/hex"
	"fmt"
	"path"
	"strings"
	"time"
)

const ComponentOutputManifestV1 = "vela.component-outputs/v1"

// ComponentOutputManifest is a CI declaration, not proof of GitLab execution.
// Provider configuration and credentials never come from this document.
type ComponentOutputManifest struct {
	SchemaVersion string            `json:"schemaVersion"`
	RequestID     string            `json:"requestId"`
	GitLab        GitLabOutputClaim `json:"gitlab"`
	Outputs       []ComponentOutput `json:"outputs"`
}
type GitLabOutputClaim struct {
	ProjectID  int64  `json:"projectId"`
	Commit     string `json:"commit"`
	PipelineID int64  `json:"pipelineId"`
	JobID      int64  `json:"jobId"`
}
type ComponentOutput struct {
	ComponentID string `json:"componentId"`
	Version     string `json:"version"`
	Platform    string `json:"platform"`
	ObjectKey   string `json:"objectKey"`
	VersionID   string `json:"versionId,omitempty"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
}

// ComponentVersion is an immutable declaration in the catalog. Verification is
// intentionally separate: registering a row never grants readiness or trust.
type ComponentVersion struct {
	Output       ComponentOutput        `json:"output"`
	ProviderID   string                 `json:"providerId"`
	Bucket       string                 `json:"bucket"`
	RequestID    string                 `json:"requestId,omitempty"`
	GitLab       *GitLabOutputClaim     `json:"gitlab,omitempty"`
	RegisteredAt time.Time              `json:"registeredAt"`
	ID           string                 `json:"id,omitempty"`
	Location     *UploadLocation        `json:"location,omitempty"`
	Verification *ComponentVerification `json:"verification,omitempty"`
}

func (o ComponentOutput) Validate() error {
	for _, v := range []string{o.ComponentID, o.Version, o.Platform} {
		if strings.TrimSpace(v) == "" || strings.TrimSpace(v) != v || strings.ContainsAny(v, "\x00\r\n") {
			return fmt.Errorf("component identity fields must be nonempty trimmed strings")
		}
	}
	if o.Size <= 0 {
		return fmt.Errorf("component size must be positive")
	}
	if len(o.SHA256) != 64 || o.SHA256 != strings.ToLower(o.SHA256) {
		return fmt.Errorf("component sha256 must be 64 lowercase hex characters")
	}
	if _, err := hex.DecodeString(o.SHA256); err != nil {
		return fmt.Errorf("invalid component sha256")
	}
	if o.ObjectKey == "" || o.ObjectKey == "." || path.Clean(o.ObjectKey) != o.ObjectKey || strings.HasPrefix(o.ObjectKey, "/") || o.ObjectKey == ".." || strings.HasPrefix(o.ObjectKey, "../") || strings.ContainsAny(o.ObjectKey, "\\\x00\r\n*?[") {
		return fmt.Errorf("component objectKey must be an exact relative key")
	}
	return nil
}
func (m ComponentOutputManifest) Validate() error {
	if m.SchemaVersion != ComponentOutputManifestV1 {
		return fmt.Errorf("unsupported component output manifest schemaVersion")
	}
	if strings.TrimSpace(m.RequestID) == "" {
		return fmt.Errorf("requestId is required")
	}
	if m.GitLab.ProjectID <= 0 || m.GitLab.PipelineID <= 0 || m.GitLab.JobID <= 0 {
		return fmt.Errorf("positive GitLab project/pipeline/job IDs are required")
	}
	if len(m.GitLab.Commit) != 40 && len(m.GitLab.Commit) != 64 {
		return fmt.Errorf("full Git commit is required")
	}
	if _, err := hex.DecodeString(m.GitLab.Commit); err != nil {
		return fmt.Errorf("invalid Git commit")
	}
	if len(m.Outputs) == 0 || len(m.Outputs) > 100 {
		return fmt.Errorf("manifest must contain 1 to 100 outputs")
	}
	seen := map[[3]string]bool{}
	for _, o := range m.Outputs {
		if err := o.Validate(); err != nil {
			return err
		}
		key := [3]string{o.ComponentID, o.Version, o.Platform}
		if seen[key] {
			return fmt.Errorf("duplicate component identity in manifest")
		}
		seen[key] = true
	}
	return nil
}
func (v ComponentVersion) Validate() error {
	if err := v.Output.Validate(); err != nil {
		return err
	}
	if !strings.HasPrefix(v.ProviderID, "storage-") || (v.Location == nil && (v.Bucket == "" || strings.ContainsAny(v.Bucket, "/\\\x00\r\n"))) {
		return fmt.Errorf("configured provider and storage location required")
	}
	if v.RegisteredAt.IsZero() {
		return fmt.Errorf("registeredAt is required")
	}
	if v.Location != nil {
		if v.ID == "" || v.Location.ProviderID != v.ProviderID || v.Location.ObjectKey != v.Output.ObjectKey || v.Location.VersionID != v.Output.VersionID || (v.Location.Backend != "s3" && v.Location.Backend != "astrum") {
			return fmt.Errorf("invalid verified component location")
		}
		if v.GitLab == nil || v.Verification == nil || v.Verification.Status != "verified" || v.Verification.VerifiedAt.IsZero() || v.Verification.ManifestKey == "" {
			return fmt.Errorf("verified component evidence required")
		}
	}
	if v.GitLab != nil {
		return (ComponentOutputManifest{SchemaVersion: ComponentOutputManifestV1, RequestID: v.RequestID, GitLab: *v.GitLab, Outputs: []ComponentOutput{v.Output}}).Validate()
	}
	if v.RequestID != "" {
		return fmt.Errorf("request provenance requires GitLab declaration")
	}
	return nil
}
