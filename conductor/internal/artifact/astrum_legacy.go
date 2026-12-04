package artifact

import (
	"context"
	"net/http"
	"path"
	"strings"

	"vela/conductor/internal/domain"
)

// ID-only operations retain the existing current-provider semantics. New callers
// use UploadRecord so the persisted digest, size and provider remain authoritative.
func (s *Store) astrumUploadByID(ctx context.Context, id string) (domain.UploadRecord, error) {
	if id == "" || strings.ContainsAny(id, "/\\") || id == "." || id == ".." {
		return domain.UploadRecord{}, storagePathError()
	}
	prefix := "uploads/" + id + "/"
	if s.allowedPrefix != "" {
		prefix = s.allowedPrefix + "/" + prefix
	}
	items, err := s.listAstrumObjects(ctx, prefix)
	if err != nil {
		return domain.UploadRecord{}, err
	}
	if len(items) == 0 {
		return domain.UploadRecord{}, storageResponseError(http.StatusNotFound)
	}
	if len(items) != 1 {
		return domain.UploadRecord{}, storageUnavailable()
	}
	key := items[0].Key
	if strings.Contains(strings.TrimPrefix(key, prefix), "/") {
		return domain.UploadRecord{}, storagePathError()
	}
	return domain.UploadRecord{ID: id, FileName: path.Base(key), Size: items[0].Size, Location: &domain.UploadLocation{ProviderID: s.uploadProviderID(), Backend: s.backend, ObjectKey: key}}, nil
}
func (s *Store) readAstrumUploadID(id string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.inputTimeout())
	defer cancel()
	record, err := s.astrumUploadByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.inputBudget != nil {
		release, err := s.inputBudget.acquire(s.inputMaxBytes() + 1)
		if err != nil {
			return nil, storageLimit()
		}
		defer release()
	}
	body, err := s.openStorageObject(ctx, *record.Location)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return readStorageBounded(body, s.inputMaxBytes())
}
func (s *Store) serveAstrumUploadID(w http.ResponseWriter, r *http.Request, id string) error {
	ctx, cancel := context.WithTimeout(r.Context(), s.inputTimeout())
	defer cancel()
	record, err := s.astrumUploadByID(ctx, id)
	if err != nil {
		return err
	}
	return s.serveVerifiedObject(w, r, *record.Location, "", 0, record.FileName)
}
func (s *Store) deleteAstrumUploadID(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), s.inputTimeout())
	defer cancel()
	record, err := s.astrumUploadByID(ctx, id)
	if err != nil {
		return err
	}
	return s.deleteAstrumUpload(record)
}
