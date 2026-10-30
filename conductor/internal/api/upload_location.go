package api

import (
	"errors"
	"net/http"
	"vela/conductor/internal/domain"
)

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
