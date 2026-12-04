package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func normalizedStorageSettings(s *Store, settings domain.ArtifactStorageSettings) domain.ArtifactStorageSettings {
	settings.Backend = s.backend
	settings.AllowedPrefix = s.allowedPrefix
	if s.astrum != nil {
		settings.Endpoint, settings.Repository = s.astrum.endpoint, s.astrum.repository
		settings.AuthMode, settings.Username, settings.SecretRef = s.astrum.authMode, s.astrum.username, s.astrum.secretRef
	} else if s.minioClient != nil {
		settings.Endpoint, settings.Bucket = s.minioClient.EndpointURL().String(), s.bucket
	}
	return settings
}
func managedInputID(s *Store) string {
	digest := sha256.Sum256([]byte("component-input\n" + s.uploadProviderID() + "\n" + s.allowedPrefix))
	return "storage-" + hex.EncodeToString(digest[:])
}
func (m *Manager) inputStoreFor(settings domain.ArtifactStorageSettings) (*Store, error) {
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	settings.CredentialMode = strings.ToLower(strings.TrimSpace(settings.CredentialMode))
	if settings.ArchiveRetentionMode != "" || settings.ArchiveRetentionDays != 0 || settings.ArchiveLegalHold || settings.AutoCreateBucket {
		return nil, fmt.Errorf("component input is read-only and cannot create buckets or configure archive retention")
	}
	if err := validateStoragePrefix(settings.AllowedPrefix); err != nil {
		return nil, err
	}
	if settings.PublicURL != "" {
		return nil, fmt.Errorf("component input cannot use a public output URL")
	}
	if settings.Backend == "astrum" && (settings.CredentialMode != "" || settings.AccessKeySecretRef != "" || settings.SecretKeySecretRef != "" || settings.SessionTokenSecretRef != "" || settings.Bucket != "") {
		return nil, fmt.Errorf("Astrum input cannot use output or S3 credential settings")
	}
	if settings.Backend == "s3" && (settings.SecretRef != "" || settings.Username != "" || settings.AuthMode != "" || settings.Repository != "") {
		return nil, fmt.Errorf("S3 input cannot use Astrum credentials")
	}
	if settings.Backend == "" {
		return nil, nil
	}
	var s *Store
	if settings.Backend == "astrum" {
		a, err := newAstrumStore(config.AstrumConfig{Endpoint: settings.Endpoint, Repository: settings.Repository, AuthMode: settings.AuthMode, Username: settings.Username, SecretRef: settings.SecretRef}, m.resolve)
		if err != nil {
			return nil, err
		}
		s = &Store{backend: "astrum", astrum: a, dataDir: m.base.DataDir, s3InputMaxBytes: m.base.ComponentInputS3.MaxBytes, s3InputTimeout: time.Duration(m.base.ComponentInputS3.TimeoutSeconds) * time.Second}
	} else if settings.Backend == "s3" {
		cfg := m.base
		input := cfg.ComponentInputS3
		input.Endpoint, input.Bucket, input.Region = strings.TrimSpace(settings.Endpoint), strings.TrimSpace(settings.Bucket), strings.TrimSpace(settings.Region)
		input.UseSSL, input.ForcePathStyle = settings.UseSSL, settings.ForcePathStyle
		input.AccessKeySecretRef, input.SecretKeySecretRef, input.SessionTokenSecretRef = settings.AccessKeySecretRef, settings.SecretKeySecretRef, settings.SessionTokenSecretRef
		switch settings.CredentialMode {
		case "iam":
			input.UseIAM = true
		case "secret-refs":
			input.UseIAM = false
		default:
			return nil, fmt.Errorf("component input S3 requires iam or independent secret-refs credentials")
		}
		cfg.ComponentInputS3 = input
		var err error
		s, err = newComponentInputStore(cfg, m.resolve)
		if err != nil {
			return nil, err
		}
		if s == nil {
			return nil, fmt.Errorf("component input S3 endpoint and bucket are required")
		}
	} else {
		return nil, fmt.Errorf("component input backend must be astrum or s3, or empty to disable")
	}
	s.allowedPrefix = strings.TrimSuffix(settings.AllowedPrefix, "/")
	s.providerID = managedInputID(s)
	s.attachInputBudget(m.inputBudget)
	return s, nil
}
func (m *Manager) InputStorageSettings() domain.ArtifactStorageSettings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.inputSettings
}
func testInputStore(s *Store) error {
	if s == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.inputTimeout())
	defer cancel()
	if s.astrum != nil {
		return s.astrum.test(ctx, false)
	}
	probe := ".vela-readiness-probe"
	if s.allowedPrefix != "" {
		probe = s.allowedPrefix + "/" + probe
	}
	_, err := s.minioClient.StatObject(ctx, s.bucket, probe, minio.StatObjectOptions{})
	if minio.ToErrorResponse(err).Code == "NoSuchKey" || minio.ToErrorResponse(err).Code == "NoSuchObject" {
		return nil
	}
	if err != nil {
		return storageUnavailable()
	}
	return nil
}
func (m *Manager) TestInputStorageSettings(settings domain.ArtifactStorageSettings) error {
	s, err := m.inputStoreFor(settings)
	if err != nil {
		return err
	}
	return testInputStore(s)
}
func (m *Manager) CommitInputStorageSettings(settings domain.ArtifactStorageSettings, persist func([]domain.StorageProviderSnapshot, domain.ArtifactStorageSettings) error) error {
	m.reconfigureMu.Lock()
	defer m.reconfigureMu.Unlock()
	next, err := m.inputStoreFor(settings)
	if err != nil {
		return err
	}
	if err := testInputStore(next); err != nil {
		return err
	}
	settings.Origin, settings.UpdatedAt = "managed", time.Now().UTC()
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	inventory := m.StorageProviders()
	var snapshot domain.StorageProviderSnapshot
	if next != nil {
		settings = normalizedStorageSettings(next, settings)
		snapshot = domain.StorageProviderSnapshot{ID: next.uploadProviderID(), Purpose: "component-input", Settings: settings}
		found := false
		for i := range inventory {
			if inventory[i].ID == snapshot.ID {
				inventory[i] = snapshot
				found = true
			}
		}
		if !found {
			inventory = append(inventory, snapshot)
		}
	}
	if persist != nil {
		if err := persist(inventory, settings); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if next != nil {
		m.uploadStores[snapshot.ID] = next
		m.providerSnapshots[snapshot.ID] = snapshot
	}
	m.current.componentInput, m.inputSettings = next, settings
	return nil
}
func (m *Manager) InputProviderID() (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.current.componentInput == nil {
		return "", storageUnavailable()
	}
	return m.current.componentInput.uploadProviderID(), nil
}
func (m *Manager) currentInput() (*Store, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.current.componentInput == nil {
		return nil, storageUnavailable()
	}
	return m.current.componentInput, nil
}
