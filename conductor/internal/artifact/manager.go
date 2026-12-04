package artifact

import (
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

// Manager keeps artifact storage hot-reconfigurable while presenting the same
// interfaces as Store. A read lock pins one configuration for each operation.
type Manager struct {
	mu                sync.RWMutex
	reconfigureMu     sync.Mutex
	inputBudget       *s3InputBudget
	base              config.Config
	resolve           func(string) (string, error)
	current           *Store
	uploadStores      map[string]*Store
	providerSnapshots map[string]domain.StorageProviderSnapshot
	settings          domain.ArtifactStorageSettings
	gitLabSettings    domain.GitLabProviderSettings
	inputSettings     domain.ArtifactStorageSettings
}

func NewManager(base config.Config, resolve func(string) (string, error)) (*Manager, error) {
	current, err := newStore(base, resolve)
	if err != nil {
		return nil, err
	}
	manager := &Manager{
		base: base, resolve: resolve, current: current, inputBudget: current.inputBudget,
		uploadStores:      map[string]*Store{current.uploadProviderID(): current},
		providerSnapshots: map[string]domain.StorageProviderSnapshot{current.uploadProviderID(): {ID: current.uploadProviderID(), DataDir: base.DataDir, Settings: BootstrapStorageSettings(base)}},
		settings:          BootstrapStorageSettings(base), gitLabSettings: BootstrapGitLabProviderSettings(base),
	}
	if current.componentInput != nil {
		input := base.ComponentInputS3
		mode := "secret-refs"
		if input.UseIAM {
			mode = "iam"
		}
		id := current.componentInput.uploadProviderID()
		manager.uploadStores[id] = current.componentInput
		manager.providerSnapshots[id] = domain.StorageProviderSnapshot{ID: id, Purpose: "component-input-legacy", Settings: domain.ArtifactStorageSettings{
			Backend: "s3", Endpoint: input.Endpoint, Bucket: input.Bucket, Region: input.Region,
			UseSSL: input.UseSSL, ForcePathStyle: input.ForcePathStyle, CredentialMode: mode,
			AccessKeySecretRef: input.AccessKeySecretRef, SecretKeySecretRef: input.SecretKeySecretRef, SessionTokenSecretRef: input.SessionTokenSecretRef,
		}}
		manager.inputSettings = manager.providerSnapshots[id].Settings
		manager.inputSettings.Origin = "bootstrap"
	}
	return manager, nil
}

func BootstrapGitLabProviderSettings(cfg config.Config) domain.GitLabProviderSettings {
	providerID := strings.TrimSpace(cfg.GitLabProviderID)
	if providerID == "" {
		providerID = "default"
	}
	providerName := strings.TrimSpace(cfg.GitLabProviderName)
	if providerName == "" {
		providerName = providerID
	}
	credentialType := "private-token"
	switch strings.ToLower(strings.TrimSpace(cfg.GitLabProviderAuthMode)) {
	case "deploy-token":
		credentialType = "deploy-token"
	case "job-token", "ci-job-token":
		credentialType = "ci-job-token"
	}
	return domain.GitLabProviderSettings{
		Enabled: strings.TrimSpace(cfg.GitLabPackageBaseURL) != "",
		ID:      providerID, Name: providerName,
		BaseURL:        strings.TrimRight(strings.TrimSpace(cfg.GitLabPackageBaseURL), "/"),
		CredentialType: credentialType, Username: strings.TrimSpace(cfg.GitLabProviderUsername),
		SecretRef:        strings.TrimSpace(cfg.GitLabProviderSecretRef),
		AllowedProjects:  append([]string(nil), cfg.GitLabPackageAllowedProjects...),
		ReadinessProject: strings.TrimSpace(cfg.GitLabReadinessProject),
		RegistryUsername: strings.TrimSpace(cfg.GitLabRegistryUsername), RegistryScheme: strings.TrimSpace(cfg.GitLabRegistryScheme),
		WebhookURL: strings.TrimSpace(cfg.GitLabWebhookURL), WebhookSecretRef: strings.TrimSpace(cfg.GitLabWebhookSecretRef),
		WebhookManagementSecretRef: strings.TrimSpace(cfg.GitLabWebhookManagementSecretRef),
		Origin:                     "bootstrap",
	}
}

func BootstrapStorageSettings(cfg config.Config) domain.ArtifactStorageSettings {
	backend, err := normalizeArtifactBackend(cfg.ArtifactStore)
	if err != nil {
		backend = "local"
	}
	mode := "bootstrap"
	if cfg.S3UseIAM {
		mode = "iam"
	}
	retentionMode := ""
	retentionDays := 0
	legalHold := false
	if backend == "s3" {
		retentionMode = strings.ToUpper(strings.TrimSpace(cfg.AuditArchiveRetentionMode))
		retentionDays = cfg.AuditArchiveRetentionDays
		legalHold = cfg.AuditArchiveLegalHold
	}
	if backend == "astrum" {
		return domain.ArtifactStorageSettings{Backend: backend, Endpoint: cfg.Astrum.Endpoint, Repository: cfg.Astrum.Repository, AuthMode: cfg.Astrum.AuthMode, Username: cfg.Astrum.Username, SecretRef: cfg.Astrum.SecretRef, AllowedPrefix: cfg.ArtifactAllowedPrefix, Origin: "bootstrap"}
	}
	return domain.ArtifactStorageSettings{
		Repository: cfg.Astrum.Repository, AuthMode: cfg.Astrum.AuthMode, Username: cfg.Astrum.Username, SecretRef: cfg.Astrum.SecretRef, AllowedPrefix: cfg.ArtifactAllowedPrefix,
		Backend: backend, Endpoint: cfg.EffectiveS3Endpoint(), Bucket: cfg.EffectiveS3Bucket(),
		PublicURL: cfg.EffectiveS3PublicURL(), Region: cfg.S3Region, UseSSL: cfg.EffectiveS3UseSSL(),
		ForcePathStyle: cfg.S3ForcePathStyle, AutoCreateBucket: !cfg.S3DisableAutoCreateBucket,
		CredentialMode: mode, ArchiveRetentionMode: retentionMode,
		ArchiveRetentionDays: retentionDays, ArchiveLegalHold: legalHold,
		Origin: "bootstrap",
	}
}

func (m *Manager) configFor(settings domain.ArtifactStorageSettings, testOnly bool) (config.Config, error) {
	cfg := m.base
	cfg.ComponentInputS3 = config.ComponentInputS3Config{MaxBytes: m.base.ComponentInputS3.MaxBytes, TimeoutSeconds: m.base.ComponentInputS3.TimeoutSeconds, MaxConcurrent: m.base.ComponentInputS3.MaxConcurrent, TempMaxBytes: m.base.ComponentInputS3.TempMaxBytes}
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	settings.ArchiveRetentionMode = strings.ToUpper(strings.TrimSpace(settings.ArchiveRetentionMode))
	if settings.Backend != "local" && settings.Backend != "s3" && settings.Backend != "astrum" {
		return cfg, fmt.Errorf("artifact storage backend must be local, s3, or astrum")
	}
	if settings.ArchiveRetentionMode != "" && settings.ArchiveRetentionMode != "GOVERNANCE" && settings.ArchiveRetentionMode != "COMPLIANCE" {
		return cfg, fmt.Errorf("archive retention mode must be GOVERNANCE or COMPLIANCE")
	}
	if settings.ArchiveRetentionDays < 0 || settings.ArchiveRetentionDays > 36500 {
		return cfg, fmt.Errorf("archive retention days must be between 0 and 36500")
	}
	if (settings.ArchiveRetentionMode == "") != (settings.ArchiveRetentionDays == 0) {
		return cfg, fmt.Errorf("archive retention mode and days must be configured together")
	}
	if settings.Backend != "s3" && (settings.ArchiveRetentionMode != "" || settings.ArchiveLegalHold) {
		return cfg, fmt.Errorf("archive retention and legal hold require the s3 backend")
	}
	cfg.ArtifactStore = settings.Backend
	if err := validateStoragePrefix(settings.AllowedPrefix); err != nil {
		return cfg, err
	}
	cfg.ArtifactAllowedPrefix = strings.TrimSuffix(settings.AllowedPrefix, "/")
	if settings.Backend == "astrum" {
		cfg.Astrum = config.AstrumConfig{Endpoint: settings.Endpoint, Repository: settings.Repository, AuthMode: settings.AuthMode, Username: settings.Username, SecretRef: settings.SecretRef}
		cfg.AuditArchiveRetentionMode, cfg.AuditArchiveRetentionDays, cfg.AuditArchiveLegalHold = "", 0, false
		if _, err := newAstrumStore(cfg.Astrum, m.resolve); err != nil {
			return cfg, err
		}
		return cfg, nil
	}
	if settings.Backend == "local" {
		if settings.AllowedPrefix != "" {
			return cfg, fmt.Errorf("local output does not support an allowed prefix")
		}
		return cfg, nil
	}
	cfg.S3Endpoint = strings.TrimSpace(settings.Endpoint)
	cfg.S3Bucket = strings.TrimSpace(settings.Bucket)
	cfg.S3PublicURL = strings.TrimRight(strings.TrimSpace(settings.PublicURL), "/")
	cfg.S3Region = strings.TrimSpace(settings.Region)
	cfg.S3UseSSL = settings.UseSSL
	cfg.S3ForcePathStyle = settings.ForcePathStyle
	cfg.S3DisableAutoCreateBucket = testOnly || !settings.AutoCreateBucket
	cfg.S3UseIAM = false
	cfg.AuditArchiveRetentionMode = settings.ArchiveRetentionMode
	cfg.AuditArchiveRetentionDays = settings.ArchiveRetentionDays
	cfg.AuditArchiveLegalHold = settings.ArchiveLegalHold
	cfg.MinIOEndpoint, cfg.MinIOBucket, cfg.MinIOPublicURL = "", "", ""
	cfg.MinIOAccessKey, cfg.MinIOSecretKey, cfg.MinIOUseSSL = "", "", false
	if cfg.S3Endpoint == "" || cfg.S3Bucket == "" {
		return cfg, fmt.Errorf("S3 endpoint and bucket are required")
	}
	cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3SessionToken = "", "", ""
	cfg.S3AccessKeySecretRef, cfg.S3SecretKeySecretRef, cfg.S3SessionTokenSecretRef = "", "", ""
	cfg.S3UseIAM = false
	switch strings.ToLower(strings.TrimSpace(settings.CredentialMode)) {
	case "iam":
		cfg.S3UseIAM = true
	case "secret-refs":
		if m.resolve == nil {
			return cfg, fmt.Errorf("Secret Backend is not enabled")
		}
		if strings.TrimSpace(settings.AccessKeySecretRef) == "" || strings.TrimSpace(settings.SecretKeySecretRef) == "" {
			return cfg, fmt.Errorf("S3 secret-reference mode requires access-key and secret-key references")
		}
		cfg.S3AccessKeySecretRef, cfg.S3SecretKeySecretRef, cfg.S3SessionTokenSecretRef = settings.AccessKeySecretRef, settings.SecretKeySecretRef, settings.SessionTokenSecretRef
	case "", "bootstrap":
		cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3SessionToken = m.base.EffectiveS3AccessKey(), m.base.EffectiveS3SecretKey(), m.base.S3SessionToken
		cfg.S3UseIAM = m.base.S3UseIAM
	default:
		return cfg, fmt.Errorf("S3 credential mode must be secret-refs, iam, or bootstrap")
	}
	return cfg, nil
}

func (m *Manager) TestStorageSettings(settings domain.ArtifactStorageSettings) error {
	cfg, err := m.configFor(settings, true)
	if err != nil {
		return err
	}
	m.mu.RLock()
	gitLabSettings := m.gitLabSettings
	m.mu.RUnlock()
	cfg, err = m.configForGitLab(cfg, gitLabSettings)
	if err != nil {
		return err
	}
	next, err := newStore(cfg, m.resolve)
	if err == nil && next.astrum != nil {
		err = next.astrum.test(context.Background(), true)
	}
	return err
}

func (m *Manager) ApplyStorageSettings(settings domain.ArtifactStorageSettings) error {
	return m.CommitStorageSettings(settings, nil)
}

// CommitStorageSettings serializes preparation and durable publication with other
// reconfiguration. The callback must persist inventory before the default.
// On failure the active Store remains untouched; created external buckets are not rolled back.
func (m *Manager) CommitStorageSettings(settings domain.ArtifactStorageSettings, persist func([]domain.StorageProviderSnapshot, domain.ArtifactStorageSettings) error) error {
	m.reconfigureMu.Lock()
	defer m.reconfigureMu.Unlock()
	cfg, err := m.configFor(settings, false)
	if err != nil {
		return err
	}
	m.mu.RLock()
	gitLabSettings := m.gitLabSettings
	m.mu.RUnlock()
	cfg, err = m.configForGitLab(cfg, gitLabSettings)
	if err != nil {
		return err
	}
	next, err := newStore(cfg, m.resolve)
	if err != nil {
		return err
	}
	if next.astrum != nil {
		if err := next.astrum.test(context.Background(), true); err != nil {
			return err
		}
	}
	settings = normalizedStorageSettings(next, settings)
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	settings.ArchiveRetentionMode = strings.ToUpper(strings.TrimSpace(settings.ArchiveRetentionMode))
	if strings.TrimSpace(settings.Origin) == "" {
		settings.Origin = "managed"
	}
	snapshot := domain.StorageProviderSnapshot{ID: next.uploadProviderID(), Settings: settings}
	if settings.Backend == "local" {
		snapshot.DataDir, err = filepath.Abs(cfg.DataDir)
		if err != nil {
			return err
		}
	}
	if persist != nil {
		inventory := m.StorageProviders()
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
		if err := persist(inventory, settings); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.uploadStores[next.uploadProviderID()] = next
	m.providerSnapshots[next.uploadProviderID()] = snapshot
	next.attachInputBudget(m.inputBudget)
	next.componentInput = m.current.componentInput
	m.current, m.settings = next, settings
	m.mu.Unlock()
	return nil
}

func (m *Manager) configForGitLab(cfg config.Config, settings domain.GitLabProviderSettings) (config.Config, error) {
	settings.ID = strings.TrimSpace(settings.ID)
	settings.Name = strings.TrimSpace(settings.Name)
	settings.BaseURL = strings.TrimRight(strings.TrimSpace(settings.BaseURL), "/")
	settings.CredentialType = strings.ToLower(strings.TrimSpace(settings.CredentialType))
	settings.Username = strings.TrimSpace(settings.Username)
	settings.SecretRef = strings.TrimSpace(settings.SecretRef)
	settings.ReadinessProject = strings.TrimSpace(settings.ReadinessProject)
	settings.RegistryUsername = strings.TrimSpace(settings.RegistryUsername)
	settings.RegistryScheme = strings.ToLower(strings.TrimSpace(settings.RegistryScheme))
	settings.WebhookURL = strings.TrimRight(strings.TrimSpace(settings.WebhookURL), "/")
	settings.WebhookSecretRef = strings.TrimSpace(settings.WebhookSecretRef)
	settings.WebhookManagementSecretRef = strings.TrimSpace(settings.WebhookManagementSecretRef)
	if settings.ID == "" {
		settings.ID = "default"
	}
	if settings.Name == "" {
		settings.Name = settings.ID
	}
	// Bootstrap settings retain the complete legacy/environment configuration
	// already present in cfg. Managed settings below deliberately require a
	// governed secret reference and clear any raw bootstrap token.
	if strings.EqualFold(strings.TrimSpace(settings.Origin), "bootstrap") {
		return cfg, nil
	}
	if !settings.Enabled {
		cfg.GitLabPackageBaseURL, cfg.GitLabPackageToken, cfg.GitLabProviderSecretRef = "", "", ""
		cfg.GitLabProviderID = settings.ID
		cfg.GitLabProviderName = settings.Name
		cfg.GitLabProviderUsername, cfg.GitLabRegistryUsername, cfg.GitLabReadinessProject = "", "", ""
		cfg.GitLabPackageAllowedProjects = nil
		return cfg, nil
	}
	if settings.BaseURL == "" || settings.SecretRef == "" {
		return cfg, fmt.Errorf("enabled GitLab provider requires base URL and secret reference")
	}
	switch settings.CredentialType {
	case "private-token", "service-account-pat", "group-access-token", "project-access-token":
		cfg.GitLabProviderAuthMode = "private-token"
	case "deploy-token":
		if settings.Username == "" {
			return cfg, fmt.Errorf("GitLab deploy token requires username")
		}
		cfg.GitLabProviderAuthMode = "deploy-token"
	case "ci-job-token", "job-token":
		cfg.GitLabProviderAuthMode = "job-token"
	default:
		return cfg, fmt.Errorf("unsupported GitLab credential type")
	}
	if settings.RegistryScheme != "" && settings.RegistryScheme != "http" && settings.RegistryScheme != "https" {
		return cfg, fmt.Errorf("GitLab registry scheme must be http or https")
	}
	cfg.GitLabPackageBaseURL = settings.BaseURL
	cfg.GitLabPackageToken = ""
	cfg.GitLabProviderID = settings.ID
	cfg.GitLabProviderName = settings.Name
	cfg.GitLabProviderUsername = settings.Username
	cfg.GitLabProviderSecretRef = settings.SecretRef
	cfg.GitLabPackageAllowedProjects = normalizeProjectAllowlist(settings.AllowedProjects)
	cfg.GitLabReadinessProject = settings.ReadinessProject
	cfg.GitLabRegistryUsername = settings.RegistryUsername
	cfg.GitLabRegistryScheme = settings.RegistryScheme
	cfg.GitLabRequireSecretRefs = true
	return cfg, nil
}

func normalizeProjectAllowlist(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func (m *Manager) TestGitLabProviderSettings(settings domain.GitLabProviderSettings) domain.GitLabProviderReadiness {
	// Provider testing must not depend on the current artifact bucket being
	// reachable. The draft Store uses local artifact storage and exercises only
	// the GitLab API/credential path.
	cfg := m.base
	cfg.ArtifactStore = "local"
	cfg, err := m.configForGitLab(cfg, settings)
	if err != nil {
		return domain.GitLabProviderReadiness{ProviderID: settings.ID, Status: "not_ready", ErrorCode: "GITLAB_PROVIDER_SETTINGS_INVALID", Message: err.Error(), CheckedAt: time.Now().UTC()}
	}
	next, err := newStore(cfg, m.resolve)
	if err != nil {
		return domain.GitLabProviderReadiness{ProviderID: settings.ID, Status: "not_ready", ErrorCode: "GITLAB_PROVIDER_SETTINGS_INVALID", Message: err.Error(), CheckedAt: time.Now().UTC()}
	}
	return next.GitLabProviderReadiness(context.Background(), true)
}

func (m *Manager) ApplyGitLabProviderSettings(settings domain.GitLabProviderSettings) error {
	m.reconfigureMu.Lock()
	defer m.reconfigureMu.Unlock()
	m.mu.RLock()
	storage := m.settings
	m.mu.RUnlock()
	cfg, err := m.configFor(storage, false)
	if err == nil {
		cfg, err = m.configForGitLab(cfg, settings)
	}
	if err != nil {
		return err
	}
	next, err := newStore(cfg, m.resolve)
	if err != nil {
		return err
	}
	settings.ID = strings.TrimSpace(settings.ID)
	if settings.ID == "" {
		settings.ID = "default"
	}
	settings.Name = strings.TrimSpace(settings.Name)
	if settings.Name == "" {
		settings.Name = settings.ID
	}
	settings.BaseURL = strings.TrimRight(strings.TrimSpace(settings.BaseURL), "/")
	settings.CredentialType = strings.ToLower(strings.TrimSpace(settings.CredentialType))
	settings.Username, settings.SecretRef = strings.TrimSpace(settings.Username), strings.TrimSpace(settings.SecretRef)
	settings.AllowedProjects = normalizeProjectAllowlist(settings.AllowedProjects)
	settings.ReadinessProject = strings.TrimSpace(settings.ReadinessProject)
	settings.RegistryUsername, settings.RegistryScheme = strings.TrimSpace(settings.RegistryUsername), strings.ToLower(strings.TrimSpace(settings.RegistryScheme))
	settings.WebhookURL = strings.TrimRight(strings.TrimSpace(settings.WebhookURL), "/")
	settings.WebhookSecretRef = strings.TrimSpace(settings.WebhookSecretRef)
	settings.WebhookManagementSecretRef = strings.TrimSpace(settings.WebhookManagementSecretRef)
	if strings.TrimSpace(settings.Origin) == "" {
		settings.Origin = "managed"
	}
	m.mu.Lock()
	m.uploadStores[next.uploadProviderID()] = next
	next.attachInputBudget(m.inputBudget)
	next.componentInput = m.current.componentInput
	m.current, m.gitLabSettings = next, settings
	m.mu.Unlock()
	return nil
}

func (m *Manager) GitLabProviderSettings() domain.GitLabProviderSettings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	settings := m.gitLabSettings
	settings.AllowedProjects = append([]string(nil), settings.AllowedProjects...)
	return settings
}

func (m *Manager) ResolveGitLabWebhookSecret() (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ref := strings.TrimSpace(m.gitLabSettings.WebhookSecretRef)
	if ref == "" {
		return "", nil
	}
	return m.resolveGitLabWebhookReference(ref, "webhook verification")
}

func (m *Manager) ListGitLabProjectWebhooks(providerID string, project string) (domain.GitLabProjectWebhookStatus, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	settings := m.gitLabSettings
	if err := validateGitLabWebhookManagementSettings(settings, false); err != nil {
		return domain.GitLabProjectWebhookStatus{}, err
	}
	managementToken, err := m.resolveGitLabWebhookReference(settings.WebhookManagementSecretRef, "webhook management")
	if err != nil {
		return domain.GitLabProjectWebhookStatus{}, err
	}
	return m.current.ListGitLabProjectWebhooks(providerID, project, settings.WebhookURL, managementToken)
}

func (m *Manager) EnsureGitLabProjectWebhook(providerID string, project string) (domain.GitLabProjectWebhookResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	settings := m.gitLabSettings
	if err := validateGitLabWebhookManagementSettings(settings, true); err != nil {
		return domain.GitLabProjectWebhookResult{}, err
	}
	managementToken, err := m.resolveGitLabWebhookReference(settings.WebhookManagementSecretRef, "webhook management")
	if err != nil {
		return domain.GitLabProjectWebhookResult{}, err
	}
	webhookSecret, err := m.resolveGitLabWebhookReference(settings.WebhookSecretRef, "webhook verification")
	if err != nil {
		return domain.GitLabProjectWebhookResult{}, err
	}
	return m.current.EnsureGitLabProjectWebhook(providerID, project, settings.WebhookURL, managementToken, webhookSecret)
}

func (m *Manager) DeleteGitLabProjectWebhook(providerID string, project string, hookID int64) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	settings := m.gitLabSettings
	if err := validateGitLabWebhookManagementSettings(settings, false); err != nil {
		return err
	}
	managementToken, err := m.resolveGitLabWebhookReference(settings.WebhookManagementSecretRef, "webhook management")
	if err != nil {
		return err
	}
	return m.current.DeleteGitLabProjectWebhook(providerID, project, hookID, settings.WebhookURL, managementToken)
}

func (m *Manager) resolveGitLabWebhookReference(reference string, purpose string) (string, error) {
	if m.resolve == nil {
		return "", fmt.Errorf("resolve GitLab %s secret: Secret Backend resolver is unavailable", purpose)
	}
	value, err := m.resolve(strings.TrimSpace(reference))
	if err != nil {
		return "", fmt.Errorf("resolve GitLab %s secret: %w", purpose, err)
	}
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("resolve GitLab %s secret: secret is empty", purpose)
	}
	return value, nil
}

func validateGitLabWebhookManagementSettings(settings domain.GitLabProviderSettings, requireVerificationSecret bool) error {
	if strings.TrimSpace(settings.WebhookURL) == "" || strings.TrimSpace(settings.WebhookManagementSecretRef) == "" {
		return fmt.Errorf("GitLab webhook URL and management secret reference must be configured")
	}
	if requireVerificationSecret && strings.TrimSpace(settings.WebhookSecretRef) == "" {
		return fmt.Errorf("GitLab webhook verification secret reference must be configured")
	}
	return nil
}

func (m *Manager) StorageSettings() domain.ArtifactStorageSettings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.settings
}

func (m *Manager) ResolveArtifactSource(s domain.ComponentSource, v string) (domain.ArtifactResolution, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ResolveArtifactSource(s, v)
}
func (m *Manager) SaveUpload(f multipart.File, h *multipart.FileHeader) (domain.UploadRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.SaveUpload(f, h)
}
func (m *Manager) ServeUpload(w http.ResponseWriter, r *http.Request, id string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ServeUpload(w, r, id)
}
func (m *Manager) ReadUpload(id string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ReadUpload(id)
}
func (m *Manager) DeleteUpload(id string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.DeleteUpload(id)
}
func (m *Manager) AuditArchiveURI(d string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.AuditArchiveURI(d)
}
func (m *Manager) AuditArchiveStoragePolicy(t time.Time) domain.AuditArchiveStoragePolicy {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.AuditArchiveStoragePolicy(t)
}
func (m *Manager) SaveAuditArchive(d string, p []byte, policy domain.AuditArchiveStoragePolicy) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.SaveAuditArchive(d, p, policy)
}
func (m *Manager) ReleaseEvidenceArchiveURI(d string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ReleaseEvidenceArchiveURI(d)
}
func (m *Manager) SaveReleaseEvidenceArchive(d string, p []byte, policy domain.AuditArchiveStoragePolicy) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.SaveReleaseEvidenceArchive(d, p, policy)
}
func (m *Manager) ServeResolvedComponent(w http.ResponseWriter, r *http.Request, c domain.ResolvedComponent) error {
	if strings.HasPrefix(c.URI, "s3://") && c.SourceIdentity != nil && c.SourceIdentity.S3ProviderID != "" {
		store, err := m.loadUploadProvider(c.SourceIdentity.S3ProviderID)
		if err != nil {
			return err
		}
		// Route only to this Store's endpoint, never its nested default input.
		input := &Store{backend: store.backend, providerID: store.providerID, allowedPrefix: store.allowedPrefix, bucket: store.bucket, minioClient: store.minioClient, dataDir: store.dataDir, s3InputMaxBytes: m.base.ComponentInputS3.MaxBytes, s3InputTimeout: time.Duration(m.base.ComponentInputS3.TimeoutSeconds) * time.Second}
		input.attachInputBudget(m.inputBudget)
		return input.serveS3Component(w, r, c)
	}
	m.mu.RLock()
	store := m.current
	m.mu.RUnlock()
	return store.ServeResolvedComponent(w, r, c)
}
func (m *Manager) GitLabProviderReadiness(ctx context.Context, refresh bool) domain.GitLabProviderReadiness {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.GitLabProviderReadiness(ctx, refresh)
}
func (m *Manager) SourceProviders() []domain.SourceProvider {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.SourceProviders()
}
func (m *Manager) ListGitLabProjects(p, q string, page, perPage int) (domain.SourceCatalogPage[domain.GitLabProject], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ListGitLabProjects(p, q, page, perPage)
}
func (m *Manager) ListGitLabPackages(p, project, q string, page, perPage int) (domain.SourceCatalogPage[domain.GitLabPackage], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ListGitLabPackages(p, project, q, page, perPage)
}
func (m *Manager) ListGitLabPackageFiles(p, project string, id int64, page, perPage int) (domain.SourceCatalogPage[domain.GitLabPackageFile], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ListGitLabPackageFiles(p, project, id, page, perPage)
}
func (m *Manager) ListGitLabPipelines(p, project, ref, sha string, page, perPage int) (domain.SourceCatalogPage[domain.GitLabPipeline], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ListGitLabPipelines(p, project, ref, sha, page, perPage)
}
func (m *Manager) ListGitLabPipelineJobs(p, project string, id int64, page, perPage int) (domain.SourceCatalogPage[domain.GitLabJob], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ListGitLabPipelineJobs(p, project, id, page, perPage)
}
func (m *Manager) ListGitLabJobArtifactFiles(p, project string, id int64, page, perPage int) (domain.SourceCatalogPage[domain.GitLabJobArtifactFile], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ListGitLabJobArtifactFiles(p, project, id, page, perPage)
}
func (m *Manager) ListGitLabRegistryRepositories(p, project string, page, perPage int) (domain.SourceCatalogPage[domain.GitLabRegistryRepository], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ListGitLabRegistryRepositories(p, project, page, perPage)
}
func (m *Manager) ListGitLabRegistryTags(p, project string, id int64, page, perPage int) (domain.SourceCatalogPage[domain.GitLabRegistryTag], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ListGitLabRegistryTags(p, project, id, page, perPage)
}
func (m *Manager) ResolveGitLabProject(p, project string) (domain.GitLabProject, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ResolveGitLabProject(p, project)
}
func (m *Manager) TriggerGitLabPipeline(p, project, ref string, vars map[string]string) (domain.GitLabPipeline, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.TriggerGitLabPipeline(p, project, ref, vars)
}
func (m *Manager) SetGitLabCommitStatus(p, project, sha, state, name, desc, target string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.SetGitLabCommitStatus(p, project, sha, state, name, desc, target)
}
