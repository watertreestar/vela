package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func integrityMismatch() error {
	return apperr.Business("COMPONENT_OUTPUT_INTEGRITY_MISMATCH", "storage bytes do not match the recorded sha256 or size")
}
func storageLimit() error {
	return apperr.Business("COMPONENT_STORAGE_LIMIT_EXCEEDED", "storage operation exceeds configured resource limits")
}
func mapStorageError(err error) error {
	if err == nil {
		return nil
	}
	response := minio.ToErrorResponse(err)
	if response.Code == "NoSuchKey" || response.Code == "NoSuchObject" || response.Code == "NoSuchVersion" || response.StatusCode == http.StatusNotFound {
		return apperr.Business("COMPONENT_STORAGE_NOT_FOUND", "storage object does not exist")
	}
	return storageUnavailable()
}
func (s *Store) validateObjectLocation(location domain.UploadLocation) error {
	if location.ProviderID != s.uploadProviderID() || location.Backend != s.backend {
		return storageUnavailable()
	}
	if err := validateStorageKey(location.ObjectKey); err != nil {
		return err
	}
	if !withinStoragePrefix(location.ObjectKey, s.allowedPrefix) {
		return storagePathError()
	}
	if s.backend == "astrum" && location.VersionID != "" {
		return storagePathError()
	}
	if s.backend != "astrum" && s.backend != "s3" {
		return storageUnavailable()
	}
	return nil
}
func (s *Store) openStorageObject(ctx context.Context, location domain.UploadLocation) (io.ReadCloser, error) {
	if err := s.validateObjectLocation(location); err != nil {
		return nil, err
	}
	if s.astrum != nil {
		return s.astrum.open(ctx, location.ObjectKey)
	}
	object, err := s.minioClient.GetObject(ctx, s.bucket, location.ObjectKey, minio.GetObjectOptions{VersionID: location.VersionID})
	if err != nil {
		return nil, mapStorageError(err)
	}
	if _, err := object.Stat(); err != nil {
		object.Close()
		return nil, mapStorageError(err)
	}
	return object, nil
}
func validObjectDigest(digest string) bool {
	if len(digest) != 64 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}
func (m *Manager) ReadComponentManifest(ctx context.Context, providerID, key string) ([]byte, error) {
	s, err := m.loadUploadProvider(providerID)
	if err != nil {
		return nil, storageUnavailable()
	}
	location := domain.UploadLocation{ProviderID: providerID, Backend: s.backend, ObjectKey: key}
	if err := s.validateObjectLocation(location); err != nil {
		return nil, err
	}
	if s.inputBudget != nil {
		release, err := s.inputBudget.acquire((1 << 20) + 1)
		if err != nil {
			return nil, storageLimit()
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(ctx, s.inputTimeout())
	defer cancel()
	object, err := s.openStorageObject(ctx, location)
	if err != nil {
		return nil, err
	}
	defer object.Close()
	return readStorageBounded(object, 1<<20)
}
func (s *Store) verifyStorageObject(ctx context.Context, location domain.UploadLocation, digest string, size int64, destination io.Writer) (int64, string, error) {
	if err := s.validateObjectLocation(location); err != nil {
		return 0, "", err
	}
	if digest != "" && (!validObjectDigest(digest) || size < 0) {
		return 0, "", integrityMismatch()
	}
	if size > s.inputMaxBytes() {
		return 0, "", storageLimit()
	}
	object, err := s.openStorageObject(ctx, location)
	if err != nil {
		return 0, "", err
	}
	defer object.Close()
	limit := s.inputMaxBytes()
	if digest != "" && size < limit {
		limit = size
	}
	hash := sha256.New()
	writer := io.Writer(hash)
	if destination != nil {
		writer = io.MultiWriter(destination, hash)
	}
	written, err := io.Copy(writer, io.LimitReader(object, limit+1))
	if err != nil {
		return 0, "", storageUnavailable()
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if digest != "" && (written != size || actual != digest) {
		return 0, "", integrityMismatch()
	}
	if written > s.inputMaxBytes() {
		return 0, "", storageLimit()
	}
	return written, actual, nil
}
func (m *Manager) VerifyComponentObject(ctx context.Context, location domain.UploadLocation, digest string, size int64) error {
	if !validObjectDigest(digest) || size <= 0 {
		return integrityMismatch()
	}
	s, err := m.loadUploadProvider(location.ProviderID)
	if err != nil {
		return storageUnavailable()
	}
	if s.inputBudget != nil {
		release, err := s.inputBudget.acquire(0)
		if err != nil {
			return storageLimit()
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(ctx, s.inputTimeout())
	defer cancel()
	_, _, err = s.verifyStorageObject(ctx, location, digest, size, nil)
	return err
}
func (s *Store) serveVerifiedObject(w http.ResponseWriter, r *http.Request, location domain.UploadLocation, digest string, size int64, name string) error {
	if err := s.validateObjectLocation(location); err != nil {
		return err
	}
	if digest != "" && (!validObjectDigest(digest) || size < 0) {
		return integrityMismatch()
	}
	reserve := s.inputMaxBytes() + 1
	if digest != "" && size < s.inputMaxBytes() {
		reserve = size + 1
	}
	if s.inputBudget != nil {
		release, err := s.inputBudget.acquire(reserve)
		if err != nil {
			return storageLimit()
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.inputTimeout())
	defer cancel()
	file, err := os.CreateTemp(s.dataDir, "component-verified-*")
	if err != nil {
		return storageUnavailable()
	}
	defer os.Remove(file.Name())
	defer file.Close()
	_, actual, err := s.verifyStorageObject(ctx, location, digest, size, file)
	if err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return storageUnavailable()
	}
	w.Header().Set("X-Artifact-Sha256", actual)
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, name, time.Time{}, file)
	return nil
}
func (m *Manager) ServeComponentVersion(w http.ResponseWriter, r *http.Request, version domain.ComponentVersion) error {
	if version.Location == nil || version.Verification == nil || version.Verification.Status != "verified" {
		return integrityMismatch()
	}
	if !validObjectDigest(version.Output.SHA256) || version.Output.Size <= 0 {
		return integrityMismatch()
	}
	if version.ProviderID != "" && version.ProviderID != version.Location.ProviderID {
		return integrityMismatch()
	}
	if version.Output.ObjectKey != "" && version.Output.ObjectKey != version.Location.ObjectKey {
		return integrityMismatch()
	}
	if version.Output.VersionID != "" && version.Output.VersionID != version.Location.VersionID {
		return integrityMismatch()
	}
	s, err := m.loadUploadProvider(version.Location.ProviderID)
	if err != nil {
		return storageUnavailable()
	}
	return s.serveVerifiedObject(w, r, *version.Location, version.Output.SHA256, version.Output.Size, path.Base(version.Location.ObjectKey))
}
func (m *Manager) ServeComponentStorageObject(w http.ResponseWriter, r *http.Request, key string) error {
	s, err := m.currentInput()
	if err != nil {
		return err
	}
	return s.serveVerifiedObject(w, r, domain.UploadLocation{ProviderID: s.uploadProviderID(), Backend: s.backend, ObjectKey: key}, "", 0, path.Base(key))
}
func (m *Manager) ListComponentStorageObjects(ctx context.Context, prefix string) ([]domain.ComponentStorageObject, error) {
	s, err := m.currentInput()
	if err != nil {
		return nil, err
	}
	if err := validateStoragePrefix(prefix); err != nil {
		return nil, err
	}
	if prefix == "" {
		prefix = s.allowedPrefix
	}
	if !withinStoragePrefix(strings.TrimSuffix(prefix, "/"), s.allowedPrefix) {
		return nil, storagePathError()
	}
	if s.inputBudget != nil {
		release, err := s.inputBudget.acquire(1 << 20)
		if err != nil {
			return nil, storageLimit()
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(ctx, s.inputTimeout())
	defer cancel()
	items := make([]domain.ComponentStorageObject, 0)
	if s.astrum != nil {
		items, err = s.listAstrumObjects(ctx, prefix)
		if err != nil {
			return nil, err
		}
	} else {
		for item := range s.minioClient.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
			if item.Err != nil {
				return nil, mapStorageError(item.Err)
			}
			if validateStorageKey(item.Key) != nil {
				return nil, storagePathError()
			}
			if !withinStoragePrefix(item.Key, s.allowedPrefix) {
				continue
			}
			if item.Size < 0 {
				return nil, storageUnavailable()
			}
			items = append(items, domain.ComponentStorageObject{Key: item.Key, Size: item.Size, VersionID: item.VersionID})
			if len(items) > 1000 {
				return nil, storageLimit()
			}
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Key < items[j].Key })
	return items, nil
}
func (s *Store) listAstrumObjects(ctx context.Context, prefix string) ([]domain.ComponentStorageObject, error) {
	items := make([]domain.ComponentStorageObject, 0)
	token := ""
	seen := map[string]bool{}
	for range 1000 {
		query := url.Values{"repository": {s.astrum.repository}}
		if token != "" {
			query.Set("continuationToken", token)
		}
		var page struct {
			Items []struct {
				Path       string `json:"path"`
				Size       int64  `json:"fileSize"`
				Repository string `json:"repository"`
			} `json:"items"`
			Token string `json:"continuationToken"`
		}
		if err := s.astrum.readJSON(ctx, "/service/rest/v1/assets?"+query.Encode(), &page); err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			// Astrum's Nexus-compatible asset listing prefixes raw paths with a single leading slash.
			key := strings.TrimPrefix(item.Path, "/")
			if item.Repository != s.astrum.repository || validateStorageKey(key) != nil || item.Size < 0 {
				return nil, storageUnavailable()
			}
			if !withinStoragePrefix(key, s.allowedPrefix) || !strings.HasPrefix(key, prefix) {
				continue
			}
			items = append(items, domain.ComponentStorageObject{Key: key, Size: item.Size})
			if len(items) > 1000 {
				return nil, storageLimit()
			}
		}
		if page.Token == "" {
			return items, nil
		}
		if seen[page.Token] {
			return nil, storageUnavailable()
		}
		seen[page.Token], token = true, page.Token
	}
	return nil, storageLimit()
}
