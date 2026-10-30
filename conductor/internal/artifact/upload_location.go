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
	"path"
	"path/filepath"
	"strings"

	"github.com/minio/minio-go/v7"
	"vela/conductor/internal/domain"
)

func (s *Store) OutputProviderID() string { return s.uploadProviderID() }

func (s *Store) SaveUploadToProvider(providerID string, file multipart.File, header *multipart.FileHeader) (domain.UploadRecord, error) {
	if providerID != s.uploadProviderID() {
		return domain.UploadRecord{}, fmt.Errorf("output storage provider unavailable")
	}
	return s.SaveUpload(file, header)
}

// Storage identity excludes credentials: rotations must not relocate uploads.
func (s *Store) uploadProviderID() string {
	coordinate := s.dataDir
	if s.backend == "s3" {
		coordinate = s.minioClient.EndpointURL().String() + "/" + s.bucket
	} else {
		coordinate, _ = filepath.Abs(coordinate)
		coordinate = filepath.Clean(coordinate)
	}
	digest := sha256.Sum256([]byte(s.backend + "\n" + coordinate))
	return "storage-" + hex.EncodeToString(digest[:])
}

func (s *Store) uploadLocation(id, filename, version string) *domain.UploadLocation {
	return &domain.UploadLocation{ProviderID: s.uploadProviderID(), Backend: s.backend, ObjectKey: minioObjectName(id, filename), VersionID: version}
}

func (s *Store) validateUploadLocation(record domain.UploadRecord) error {
	l := record.Location
	if l == nil {
		return fmt.Errorf("upload has no explicit storage location")
	}
	if l.ProviderID != s.uploadProviderID() || l.Backend != s.backend {
		return fmt.Errorf("upload storage location unavailable")
	}
	if record.ID == "" || strings.ContainsAny(record.ID, "/\\") || record.ID == "." || record.ID == ".." || record.FileName == "" || strings.ContainsAny(record.FileName, "/\\") || record.FileName == "." || record.FileName == ".." || l.ObjectKey != path.Join("uploads", record.ID, record.FileName) {
		return fmt.Errorf("invalid upload object key")
	}
	return nil
}

func (s *Store) ReadUploadRecord(record domain.UploadRecord) ([]byte, error) {
	if err := s.validateUploadLocation(record); err != nil {
		return nil, err
	}
	if s.backend != "s3" {
		return os.ReadFile(filepath.Join(s.dataDir, filepath.FromSlash(record.Location.ObjectKey)))
	}
	object, err := s.minioClient.GetObject(context.Background(), s.bucket, record.Location.ObjectKey, minio.GetObjectOptions{VersionID: record.Location.VersionID})
	if err != nil {
		return nil, err
	}
	defer object.Close()
	return io.ReadAll(object)
}

func (s *Store) DeleteUploadRecord(record domain.UploadRecord) error {
	if err := s.validateUploadLocation(record); err != nil {
		return err
	}
	if s.backend != "s3" {
		return os.Remove(filepath.Join(s.dataDir, filepath.FromSlash(record.Location.ObjectKey)))
	}
	return s.minioClient.RemoveObject(context.Background(), s.bucket, record.Location.ObjectKey, minio.RemoveObjectOptions{VersionID: record.Location.VersionID})
}

func (s *Store) ServeUploadRecord(w http.ResponseWriter, r *http.Request, record domain.UploadRecord) error {
	if err := s.validateUploadLocation(record); err != nil {
		return err
	}
	if s.backend != "s3" {
		file, err := os.Open(filepath.Join(s.dataDir, filepath.FromSlash(record.Location.ObjectKey)))
		if err != nil {
			return err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(record.FileName))
		http.ServeContent(w, r, record.FileName, info.ModTime(), file)
		return nil
	}
	object, err := s.minioClient.GetObject(r.Context(), s.bucket, record.Location.ObjectKey, minio.GetObjectOptions{VersionID: record.Location.VersionID})
	if err != nil {
		return err
	}
	defer object.Close()
	info, err := object.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(record.FileName))
	http.ServeContent(w, r, record.FileName, info.LastModified, object)
	return nil
}
