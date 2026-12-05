package domain

import "time"

// ReleaseLineageEvidence is an immutable export snapshot, not another source of
// release authority. The containing report is covered by the archive digest.
type ReleaseLineageEvidence struct {
	Kind              string                 `json:"kind"`
	ParentBuildID     string                 `json:"parentBuildId,omitempty"`
	ProductReleaseID  string                 `json:"productReleaseId,omitempty"`
	BuildLockHash     string                 `json:"buildLockHash,omitempty"`
	ReleaseDocsSHA256 string                 `json:"releaseDocsSha256,omitempty"`
	SmokeVerified     bool                   `json:"smokeVerified"`
	QAQualification   *BuildQAQualification  `json:"qaQualification,omitempty"`
	Releases          []ProductRelease       `json:"releases,omitempty"`
	ChannelPointers   []ChannelPointer       `json:"channelPointers,omitempty"`
	Builds            []ReleaseBuildEvidence `json:"builds,omitempty"`
	Uploads           []UploadRecord         `json:"uploads,omitempty"`
}

type ReleaseBuildEvidence struct {
	BuildID            string                `json:"buildId"`
	Kind               string                `json:"kind"`
	ParentBuildID      string                `json:"parentBuildId,omitempty"`
	Status             string                `json:"status"`
	BuildLock          BuildLock             `json:"buildLock"`
	BuildLockHash      string                `json:"buildLockHash"`
	ReleaseDocsSHA256  string                `json:"releaseDocsSha256,omitempty"`
	SmokeVerified      bool                  `json:"smokeVerified"`
	QAQualification    *BuildQAQualification `json:"qaQualification,omitempty"`
	ArtifactUploadID   string                `json:"artifactUploadId,omitempty"`
	ChecksumUploadID   string                `json:"checksumUploadId,omitempty"`
	ArtifactSHA256     string                `json:"artifactSha256,omitempty"`
	ArtifactVerifiedAt *time.Time            `json:"artifactVerifiedAt,omitempty"`
}
