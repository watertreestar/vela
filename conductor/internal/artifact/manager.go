package artifact

import (
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"time"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

// Manager keeps artifact storage hot-reconfigurable while presenting the same
// interfaces as Store. A read lock pins one configuration for each operation.
type Manager struct {
	mu       sync.RWMutex
	base     config.Config
	resolve  func(string) (string, error)
	current  *Store
	settings domain.ArtifactStorageSettings
}

func NewManager(base config.Config, resolve func(string) (string, error)) (*Manager, error) {
	current, err := NewStore(base)
	if err != nil {
		return nil, err
	}
	return &Manager{base: base, resolve: resolve, current: current, settings: BootstrapStorageSettings(base)}, nil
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
	return domain.ArtifactStorageSettings{
		Backend: backend, Endpoint: cfg.EffectiveS3Endpoint(), Bucket: cfg.EffectiveS3Bucket(),
		PublicURL: cfg.EffectiveS3PublicURL(), Region: cfg.S3Region, UseSSL: cfg.EffectiveS3UseSSL(),
		ForcePathStyle: cfg.S3ForcePathStyle, AutoCreateBucket: !cfg.S3DisableAutoCreateBucket,
		CredentialMode: mode, Origin: "bootstrap",
	}
}

func (m *Manager) configFor(settings domain.ArtifactStorageSettings, testOnly bool) (config.Config, error) {
	cfg := m.base
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	if settings.Backend != "local" && settings.Backend != "s3" {
		return cfg, fmt.Errorf("artifact storage backend must be local or s3")
	}
	cfg.ArtifactStore = settings.Backend
	if settings.Backend == "local" {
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
	cfg.MinIOEndpoint, cfg.MinIOBucket, cfg.MinIOPublicURL = "", "", ""
	cfg.MinIOAccessKey, cfg.MinIOSecretKey, cfg.MinIOUseSSL = "", "", false
	if cfg.S3Endpoint == "" || cfg.S3Bucket == "" {
		return cfg, fmt.Errorf("S3 endpoint and bucket are required")
	}
	cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3SessionToken = "", "", ""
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
		var err error
		if cfg.S3AccessKey, err = m.resolve(settings.AccessKeySecretRef); err != nil {
			return cfg, fmt.Errorf("resolve S3 access-key reference: %w", err)
		}
		if cfg.S3SecretKey, err = m.resolve(settings.SecretKeySecretRef); err != nil {
			return cfg, fmt.Errorf("resolve S3 secret-key reference: %w", err)
		}
		if strings.TrimSpace(settings.SessionTokenSecretRef) != "" {
			if cfg.S3SessionToken, err = m.resolve(settings.SessionTokenSecretRef); err != nil {
				return cfg, fmt.Errorf("resolve S3 session-token reference: %w", err)
			}
		}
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
	_, err = NewStore(cfg)
	return err
}

func (m *Manager) ApplyStorageSettings(settings domain.ArtifactStorageSettings) error {
	cfg, err := m.configFor(settings, false)
	if err != nil {
		return err
	}
	next, err := NewStore(cfg)
	if err != nil {
		return err
	}
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	settings.Origin = "managed"
	m.mu.Lock()
	m.current, m.settings = next, settings
	m.mu.Unlock()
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
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.ServeResolvedComponent(w, r, c)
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
