package api

import (
	"errors"
	"mime/multipart"
	"net/http"
	"vela/conductor/internal/domain"
)

func (s Server) saveRunnerOutput(build domain.Build, file multipart.File, header *multipart.FileHeader) (domain.UploadRecord, error) {
	providerID := build.OutputProviderID
	// Attempts dispatched before target pinning can follow an explicit final
	// location for checksum, but must not silently use a newly selected default.
	if providerID == "" && build.ArtifactUploadID != "" {
		final, err := s.store.ReadUpload(build.ArtifactUploadID)
		if err != nil {
			return domain.UploadRecord{}, err
		}
		if final.Location != nil {
			providerID = final.Location.ProviderID
		}
	}
	if providerID == "" {
		return s.artifacts.SaveUpload(file, header)
	}
	backend, ok := s.artifacts.(interface {
		SaveUploadToProvider(string, multipart.File, *multipart.FileHeader) (domain.UploadRecord, error)
	})
	if !ok {
		return domain.UploadRecord{}, errors.New("artifact store does not support pinned output providers")
	}
	return backend.SaveUploadToProvider(providerID, file, header)
}

func (s Server) serveArtifactUpload(w http.ResponseWriter, r *http.Request, record domain.UploadRecord) error {
	if record.Location != nil {
		backend, ok := s.artifacts.(interface {
			ServeUploadRecord(http.ResponseWriter, *http.Request, domain.UploadRecord) error
		})
		if !ok {
			return errors.New("artifact store does not support explicit upload locations")
		}
		return backend.ServeUploadRecord(w, r, record)
	}
	// Unmigrated legacy records retain their old behavior; no location is inferred
	// or persisted from the current default configuration.
	return s.artifacts.ServeUpload(w, r, record.ID)
}
func (s Server) deleteArtifactUpload(record domain.UploadRecord) error {
	if record.Location != nil {
		backend, ok := s.artifacts.(interface {
			DeleteUploadRecord(domain.UploadRecord) error
		})
		if !ok {
			return errors.New("artifact store does not support explicit upload locations")
		}
		return backend.DeleteUploadRecord(record)
	}
	return s.artifacts.DeleteUpload(record.ID)
}
