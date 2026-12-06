package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

func (s *Store) saveAstrumUpload(file multipart.File, header *multipart.FileHeader) (domain.UploadRecord, error) {
	id := randomID()
	name := filepath.Base(header.Filename)
	key := minioObjectName(id, name)
	if s.allowedPrefix != "" {
		key = s.allowedPrefix + "/" + key
	}
	location := domain.UploadLocation{ProviderID: s.uploadProviderID(), Backend: "astrum", ObjectKey: key}
	if err := s.validateObjectLocation(location); err != nil {
		return domain.UploadRecord{}, err
	}
	maxBytes := s.uploadMaxBytes
	if maxBytes <= 0 {
		maxBytes = 8 << 30
	}
	if header.Size > maxBytes {
		return domain.UploadRecord{}, storageLimit()
	}
	reserve := maxBytes + 1
	if header.Size >= 0 && header.Size < maxBytes {
		reserve = header.Size + 1
	}
	if s.inputBudget != nil {
		release, err := s.inputBudget.acquire(reserve)
		if err != nil {
			return domain.UploadRecord{}, storageLimit()
		}
		defer release()
	}
	temporary, err := os.CreateTemp(s.dataDir, "astrum-upload-*")
	if err != nil {
		return domain.UploadRecord{}, storageUnavailable()
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	hash := sha256.New()
	limit := maxBytes
	if header.Size >= 0 && header.Size < limit {
		limit = header.Size
	}
	size, err := io.Copy(io.MultiWriter(temporary, hash), io.LimitReader(file, limit+1))
	if err != nil {
		return domain.UploadRecord{}, storageUnavailable()
	}
	if size > maxBytes {
		return domain.UploadRecord{}, storageLimit()
	}
	if header.Size >= 0 && size != header.Size {
		return domain.UploadRecord{}, integrityMismatch()
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		return domain.UploadRecord{}, storageUnavailable()
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.inputTimeout())
	defer cancel()
	if err := s.astrum.put(ctx, key, temporary, size); err != nil {
		return domain.UploadRecord{}, err
	}
	return domain.UploadRecord{ID: id, FileName: name, Location: &location,
		URI: "astrum://" + s.astrum.repository + "/" + key, DownloadURL: fmt.Sprintf("%s/api/uploads/%s/download", s.baseURL, id),
		SHA256: hex.EncodeToString(hash.Sum(nil)), Size: size, ContentType: header.Header.Get("Content-Type"), DownloadPolicy: "platform", RetentionDays: 30, CreatedAt: time.Now().UTC()}, nil
}
func (s *Store) readAstrumUpload(record domain.UploadRecord) ([]byte, error) {
	if !validObjectDigest(record.SHA256) || record.Size < 0 {
		return nil, integrityMismatch()
	}
	maxBytes := s.inputMaxBytes()
	if record.Size > maxBytes {
		return nil, storageLimit()
	}
	if s.inputBudget != nil {
		release, err := s.inputBudget.acquire(record.Size + 1)
		if err != nil {
			return nil, storageLimit()
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.inputTimeout())
	defer cancel()
	body, err := s.openStorageObject(ctx, *record.Location)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	payload, err := readStorageBounded(body, record.Size)
	if err != nil {
		return nil, integrityMismatch()
	}
	digest := sha256.Sum256(payload)
	if int64(len(payload)) != record.Size || hex.EncodeToString(digest[:]) != record.SHA256 {
		return nil, integrityMismatch()
	}
	return payload, nil
}
func (s *Store) deleteAstrumUpload(record domain.UploadRecord) error {
	ctx, cancel := context.WithTimeout(context.Background(), s.inputTimeout())
	defer cancel()
	// Astrum exposes deletion through its public asset API, not raw PUT/GET or
	// the implementation's private blob paths. Match the complete pinned key.
	token := ""
	seen := map[string]bool{}
	for range 1000 {
		query := url.Values{"repository": {s.astrum.repository}}
		if token != "" {
			query.Set("continuationToken", token)
		}
		var page struct {
			Items []struct {
				ID         string `json:"id"`
				Path       string `json:"path"`
				Repository string `json:"repository"`
			} `json:"items"`
			Token string `json:"continuationToken"`
		}
		if err := s.astrum.readJSON(ctx, "/service/rest/v1/assets?"+query.Encode(), &page); err != nil {
			return err
		}
		for _, item := range page.Items {
			key := strings.TrimPrefix(item.Path, "/")
			if key != record.Location.ObjectKey || item.Repository != s.astrum.repository {
				continue
			}
			if item.ID == "" || strings.ContainsAny(item.ID, "/\\%\r\n") {
				return storageUnavailable()
			}
			resp, err := s.astrum.request(ctx, http.MethodDelete, "/service/rest/v1/assets/"+url.PathEscape(item.ID), nil, 0)
			if err != nil {
				return err
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
				return storageResponseError(resp.StatusCode)
			}
			return nil
		}
		if page.Token == "" {
			return nil
		}
		if seen[page.Token] {
			return storageUnavailable()
		}
		seen[page.Token], token = true, page.Token
	}
	return storageLimit()
}
