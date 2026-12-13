package store

import (
	"encoding/json"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

type Store interface {
	GitLabHubStore
	OCIRegistryStore
	LocalUserStore
	ProductConfigFileStore
	ReleaseTransaction(update func(*ReleaseTransaction) error) error
	ListProducts() ([]domain.Product, error)
	ReadProduct(id string) (domain.Product, error)
	CreateProduct(id string, raw json.RawMessage) (domain.Product, error)
	ReadProductManifest(id string) (json.RawMessage, error)
	ReadProductTemplate(productID string, name string) (string, error)
	WriteProductManifest(id string, raw json.RawMessage) (domain.Product, error)
	ListManifestRevisions(productID string) ([]domain.ManifestRevision, error)
	ReadManifestRevision(productID string, revisionID string) (domain.ManifestRevision, error)
	RestoreManifestRevision(productID string, revisionID string) (domain.Product, error)
	ListOverlays(productID string, kind string) ([]OverlayRecord, error)
	ReadOverlay(productID string, kind string, name string) (map[string]any, error)
	WriteOverlay(productID string, kind string, name string, raw json.RawMessage) (OverlayRecord, error)
	ListBuilds() ([]domain.Build, error)
	ReadBuild(id string) (domain.Build, error)
	SaveBuild(build domain.Build) error
	UpdateBuild(id string, update func(*domain.Build) error) (domain.Build, error)
	ClaimBuild(target string, runnerID string, requestID string, correlationID string) (domain.Build, bool, error)
	RetryBuild(id string) (domain.Build, error)
	CancelBuild(id string) (domain.Build, error)
	ListComponentVersions() ([]domain.ComponentVersion, error)
	RegisterComponentVersion(domain.ComponentVersion) (bool, error)
	CreateComponentBuildRequest(domain.ComponentBuildRequest) (domain.ComponentBuildRequest, bool, error)
	ReadComponentBuildRequest(id string) (domain.ComponentBuildRequest, error)
	ListComponentBuildRequests() ([]domain.ComponentBuildRequest, error)
	UpdateComponentBuildRequest(id string, expectedRevision int, update func(*domain.ComponentBuildRequest) error) (domain.ComponentBuildRequest, error)
	CommitComponentBuildOutputs(id string, expectedRevision int, versions []domain.ComponentVersion) (domain.ComponentBuildRequest, error)
	CreateProductRelease(release domain.ProductRelease) error
	ReadProductRelease(id string) (domain.ProductRelease, error)
	ListProductReleases(filter domain.ProductReleaseFilter) ([]domain.ProductRelease, error)
	UpdateProductRelease(id string, expectedRevision int, update func(*domain.ProductRelease) error) (domain.ProductRelease, error)
	PublishProductReleaseAtomic(id string, expectedRevision int, update func(*domain.ProductRelease) error, pointers []domain.ChannelPointer, permanentUploadIDs []string) (domain.ProductRelease, []domain.ChannelPointer, error)
	ReadChannelPointer(productID string, target string, channel string) (domain.ChannelPointer, error)
	ListChannelPointers(productID string, channel string) ([]domain.ChannelPointer, error)
	ListChannelAccessPolicies() ([]domain.ChannelAccessPolicy, error)
	RollbackChannelPointer(productID string, target string, channel string, update func(*domain.ChannelPointer) error) (domain.ChannelPointer, error)
	SetUploadRetentionHold(uploadIDs []string, releaseID string, buildID string, hold bool) error
	SaveUploadRecord(record domain.UploadRecord) error
	DeleteUploadRecord(id string) error
	ListUploads() ([]domain.UploadRecord, error)
	ReadUpload(id string) (domain.UploadRecord, error)
	SaveAuditEvent(event domain.AuditEvent) error
	ListAuditEvents(filter domain.AuditEventFilter) ([]domain.AuditEvent, error)
	SaveAuthSession(session domain.AuthSession) error
	ReadAuthSession(id string) (domain.AuthSession, error)
	RevokeAuthSession(id string, revokedAt time.Time) (domain.AuthSession, error)
	PruneAuthSessionsBefore(before time.Time, limit int) (int, error)
	SaveNotification(notification domain.Notification) error
	ReadNotification(id string) (domain.Notification, error)
	ListNotifications(filter domain.NotificationFilter) ([]domain.Notification, error)
	CountNotifications(filter domain.NotificationFilter) (int64, error)
	NotificationStorageStats() (domain.NotificationStorageStats, error)
	MarkNotificationRead(id string, reader domain.NotificationReader) (domain.Notification, error)
	MarkAllNotificationsRead(reader domain.NotificationReader) ([]domain.Notification, error)
	PruneReadNotificationsBefore(before time.Time) (int, error)
	CreateNotificationDelivery(delivery domain.NotificationDelivery) error
	ReadNotificationDelivery(id string) (domain.NotificationDelivery, error)
	UpdateNotificationDelivery(delivery domain.NotificationDelivery) error
	ListNotificationDeliveries(filter domain.NotificationDeliveryFilter) ([]domain.NotificationDelivery, error)
	ListSecretReferences() ([]domain.SecretReference, error)
	ReadSecretReference(id string) (domain.SecretReference, error)
	CreateSecretReference(reference domain.SecretReference) error
	UpdateSecretReference(reference domain.SecretReference, expectedUpdatedAt time.Time) error
	UpdateSecretReferenceVerification(id string, expectedUpdatedAt time.Time, result SecretReferenceVerification) (domain.SecretReference, error)
	DeleteSecretReference(id string, expectedUpdatedAt time.Time) error
	ReadStorageProviders() ([]domain.StorageProviderSnapshot, error)
	WriteStorageProviders([]domain.StorageProviderSnapshot) error
	ReadArtifactStorageSettings() (domain.ArtifactStorageSettings, bool, error)
	WriteArtifactStorageSettings(settings domain.ArtifactStorageSettings) error
	ReadComponentInputStorageSettings() (domain.ArtifactStorageSettings, bool, error)
	WriteComponentInputStorageSettings(domain.ArtifactStorageSettings) error
	ReadComponentBuildPolicySettings() (domain.ComponentBuildPolicySettings, bool, error)
	WriteComponentBuildPolicySettings(domain.ComponentBuildPolicySettings) error
	ReadSecretBackendSettings() (domain.SecretBackendSettings, bool, error)
	WriteSecretBackendSettings(settings domain.SecretBackendSettings) error
	ReadAuthSettings() (domain.AuthSettings, bool, error)
	WriteAuthSettings(settings domain.AuthSettings) error
	ReadGitLabProviderSettings() (domain.GitLabProviderSettings, bool, error)
	WriteGitLabProviderSettings(settings domain.GitLabProviderSettings) error
	ReadNotificationRoutingSettings() (domain.NotificationRoutingSettings, bool, error)
	WriteNotificationRoutingSettings(settings domain.NotificationRoutingSettings) error
	ReadAutomationWorkflow() (domain.AutomationWorkflow, bool, error)
	WriteAutomationWorkflow(workflow domain.AutomationWorkflow) error
}

// SecretReferenceVerification contains only the state a backend resolution is
// allowed to change. Keeping this separate from SecretReference prevents a
// slow verification from overwriting concurrent governance edits.
type SecretReferenceVerification struct {
	CheckedAt time.Time
	Succeeded bool
	LastError string
}

func ensureSecretReferenceUnchanged(current time.Time, expected time.Time, message string) error {
	if current.Equal(expected) {
		return nil
	}
	return apperr.Conflict("SECRET_REFERENCE_CHANGED", message)
}

type OverlayRecord struct {
	Name string         `json:"name"`
	Kind string         `json:"kind"`
	Data map[string]any `json:"data"`
}
