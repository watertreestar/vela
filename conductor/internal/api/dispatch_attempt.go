package api

import (
	"time"

	"vela/conductor/internal/domain"
)

// resetAttemptOutput runs inside the same store transaction as the attempt
// increment. It preserves old evidence without retaining release authority.
func resetAttemptOutput(build *domain.Build, now time.Time) {
	if build.Attempt > 0 || build.ArtifactUploadID != "" || build.ArtifactURI != "" {
		build.AttemptHistory = append(build.AttemptHistory, domain.BuildAttempt{
			Attempt: build.Attempt, Status: build.Status, RunnerID: build.RunnerID, NomadJobID: build.NomadJobID,
			OutputProviderID: build.OutputProviderID,
			ArtifactURI:      build.ArtifactURI, DownloadURL: build.DownloadURL,
			ArtifactUploadID: build.ArtifactUploadID, ChecksumUploadID: build.ChecksumUploadID,
			ArtifactSHA256: build.ArtifactSHA256, ArtifactSize: build.ArtifactSize,
			ArtifactVerifiedAt: build.ArtifactVerifiedAt, ArtifactVerificationStatus: build.ArtifactVerificationStatus,
			ValidatedAt: build.ValidatedAt, CanceledAt: build.CanceledAt, Error: build.Error, ArchivedAt: now,
		})
	}
	build.OutputProviderID = ""
	build.ArtifactURI, build.DownloadURL = "", ""
	build.ArtifactUploadID, build.ChecksumUploadID = "", ""
	build.ArtifactSHA256, build.ArtifactVerificationStatus = "", ""
	build.ArtifactSize = 0
	build.ArtifactVerifiedAt, build.ValidatedAt, build.PublishedAt, build.CanceledAt = nil, nil, nil, nil
	build.ReleaseCheckSummary = nil
	build.Error, build.SchedulerLog = "", ""
}
