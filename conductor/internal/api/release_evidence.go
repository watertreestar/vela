package api

import (
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func (s Server) releaseLineageEvidence(build *domain.Build) (*domain.ReleaseLineageEvidence, error) {
	var evidence domain.ReleaseLineageEvidence
	err := s.store.ReleaseTransaction(func(transaction *store.ReleaseTransaction) error {
		current, err := transaction.Build(build.ID)
		if err != nil {
			return err
		}
		*build = *current
		evidence.Kind = current.Kind
		if evidence.Kind == "" {
			evidence.Kind = domain.BuildKindCandidate
		}
		evidence.ParentBuildID, evidence.ProductReleaseID = current.ParentBuildID, current.ProductReleaseID
		evidence.ReleaseDocsSHA256, evidence.SmokeVerified = current.ReleaseDocsSHA256, current.SmokeVerified
		evidence.QAQualification = current.QAQualification
		evidence.BuildLockHash, err = domain.CanonicalBuildLockHash(current.BuildLock)
		if err != nil {
			return err
		}
		buildIDs := map[string]bool{current.ID: true}
		releaseIDs := map[string]bool{}
		if current.ParentBuildID != "" {
			buildIDs[current.ParentBuildID] = true
		}
		for _, release := range transaction.Releases {
			linked := release.ID == current.ProductReleaseID
			for _, bound := range release.BoundBuilds {
				linked = linked || bound.SourceQABuildID == current.ID || bound.RepackagedBuildID == current.ID
			}
			if !linked {
				continue
			}
			releaseIDs[release.ID] = true
			evidence.Releases = append(evidence.Releases, release)
			for _, bound := range release.BoundBuilds {
				buildIDs[bound.SourceQABuildID] = true
				if bound.RepackagedBuildID != "" {
					buildIDs[bound.RepackagedBuildID] = true
				}
			}
		}
		uploadIDs := map[string]bool{}
		for _, candidate := range transaction.Builds {
			if !buildIDs[candidate.ID] {
				continue
			}
			hash, err := domain.CanonicalBuildLockHash(candidate.BuildLock)
			if err != nil {
				return err
			}
			evidence.Builds = append(evidence.Builds, domain.ReleaseBuildEvidence{
				BuildID: candidate.ID, Kind: candidate.Kind, ParentBuildID: candidate.ParentBuildID, Status: candidate.Status,
				BuildLock: candidate.BuildLock, BuildLockHash: hash, ReleaseDocsSHA256: candidate.ReleaseDocsSHA256,
				SmokeVerified: candidate.SmokeVerified, QAQualification: candidate.QAQualification,
				ArtifactUploadID: candidate.ArtifactUploadID, ChecksumUploadID: candidate.ChecksumUploadID,
				ArtifactSHA256: candidate.ArtifactSHA256, ArtifactVerifiedAt: candidate.ArtifactVerifiedAt,
			})
			uploadIDs[candidate.ArtifactUploadID], uploadIDs[candidate.ChecksumUploadID] = true, true
		}
		for _, pointer := range transaction.Pointers {
			linked := releaseIDs[pointer.CurrentProductReleaseID]
			for _, historical := range pointer.History {
				if releaseIDs[historical.ProductReleaseID] {
					linked = true
				}
			}
			if !linked {
				continue
			}
			evidence.ChannelPointers = append(evidence.ChannelPointers, pointer)
			uploadIDs[pointer.UploadID], uploadIDs[pointer.ChecksumUploadID] = true, true
			for _, historical := range pointer.History {
				uploadIDs[historical.UploadID], uploadIDs[historical.ChecksumUploadID] = true, true
			}
		}
		for _, upload := range transaction.Uploads {
			if uploadIDs[upload.ID] {
				evidence.Uploads = append(evidence.Uploads, upload)
			}
		}
		return nil
	})
	return &evidence, err
}
