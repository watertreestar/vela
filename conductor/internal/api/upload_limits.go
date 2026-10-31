package api

import (
	"errors"
	"net/http"
)

// The limit includes multipart framing. MaxBytesReader also bounds chunked
// requests and bodies with no Content-Length; the header alone is not trusted.
func (s Server) parseBoundedUpload(w http.ResponseWriter, r *http.Request) bool {
	limit := s.uploadMaxBytes
	if limit <= 0 {
		limit = 8 << 30
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if r.ContentLength > limit {
		writeErrorText(w, http.StatusRequestEntityTooLarge, "upload request exceeds maximum size")
		return false
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErrorText(w, http.StatusRequestEntityTooLarge, "upload request exceeds maximum size")
		} else {
			writeError(w, http.StatusBadRequest, err)
		}
		return false
	}
	return true
}
