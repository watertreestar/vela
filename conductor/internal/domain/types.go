package domain

import (
	"encoding/json"
	"time"
)

type Product struct {
	ID                        string                  `json:"id"`
	Name                      string                  `json:"name"`
	Description               string                  `json:"description"`
	Targets                   []string                `json:"targets"`
	TargetConfig              map[string]TargetConfig `json:"targetConfig"`
	Profiles                  []string                `json:"profiles"`
	Versions                  []string                `json:"versions"`
	Artifacts                 map[string]string       `json:"artifacts"`
	Components                []Component             `json:"components"`
	Workloads                 []Workload              `json:"workloads"`
	Config                    map[string]any          `json:"config"`
	CandidateApprovalRequired bool                    `json:"candidateApprovalRequired"`
}

type ManifestRevision struct {
	ID        string          `json:"id"`
	ProductID string          `json:"productId"`
	Hash      string          `json:"hash"`
	Summary   string          `json:"summary"`
	Manifest  json.RawMessage `json:"manifest,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
}

type TargetConfig struct {
	InstallDir        string                    `json:"installDir"`
	PackageName       string                    `json:"packageName"`
	Templates         map[string]string         `json:"templates"`
	Config            map[string]any            `json:"config"`
	PreservePaths     []string                  `json:"preservePaths,omitempty"`
	InstallerMetadata *WindowsInstallerMetadata `json:"installerMetadata,omitempty"`
}

type WindowsInstallerMetadata struct {
	AppName      string `json:"appName,omitempty"`
	AppID        string `json:"appId,omitempty"`
	Publisher    string `json:"publisher,omitempty"`
	PublisherURL string `json:"publisherUrl,omitempty"`
	SupportURL   string `json:"supportUrl,omitempty"`
	Description  string `json:"description,omitempty"`
	Copyright    string `json:"copyright,omitempty"`
	IconPath     string `json:"iconPath,omitempty"`
	IconUploadID string `json:"iconUploadId,omitempty"`
	LicenseFile  string `json:"licenseFile,omitempty"`
	Language     string `json:"language,omitempty"`
}

type LockedLinuxRuntime struct {
	PreservePaths []string `json:"preservePaths,omitempty"`
}

type LockedWindowsInstaller struct {
	Engine     string                    `json:"engine"`
	Metadata   *WindowsInstallerMetadata `json:"metadata,omitempty"`
	IconURI    string                    `json:"iconUri,omitempty"`
	IconSHA256 string                    `json:"iconSha256,omitempty"`
}

type Component struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Version    string          `json:"version,omitempty"`
	Targets    []string        `json:"targets,omitempty"`
	Required   bool            `json:"required"`
	TargetPath string          `json:"targetPath,omitempty"`
	Extract    bool            `json:"extract,omitempty"`
	Source     ComponentSource `json:"source"`
}

const (
	ConfigFileScopeDefault  = "default"
	ConfigFileScopeProfile  = "profile"
	ConfigFileScopeCustomer = "customer"
	ConfigFileScopeBuild    = "build"
)

type ProductConfigFile struct {
	ProductID      string    `json:"productId"`
	Scope          string    `json:"scope"`
	ScopeName      string    `json:"scopeName,omitempty"`
	Path           string    `json:"path"`
	Content        string    `json:"content"`
	RenderTemplate bool      `json:"renderTemplate"`
	SHA256         string    `json:"sha256"`
	Origin         string    `json:"origin,omitempty"`
	UpdatedBy      string    `json:"updatedBy,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt,omitempty"`
}

type ResolvedConfigFile struct {
	Path            string `json:"path"`
	Content         string `json:"content"`
	SHA256          string `json:"sha256"`
	SourceScope     string `json:"sourceScope"`
	SourceScopeName string `json:"sourceScopeName,omitempty"`
	RenderTemplate  bool   `json:"renderTemplate"`
}

type Workload struct {
	ID        string           `json:"id"`
	Runtime   string           `json:"runtime"`
	Component string           `json:"component"`
	Module    string           `json:"module"`
	Enabled   *bool            `json:"enabled,omitempty"`
	Docker    map[string]any   `json:"docker,omitempty"`
	Systemd   *SystemdWorkload `json:"systemd,omitempty"`
}

type SystemdWorkload struct {
	UnitName         string            `json:"unitName"`
	Description      string            `json:"description"`
	User             string            `json:"user"`
	Group            string            `json:"group"`
	WorkingDirectory string            `json:"workingDirectory"`
	ExecStart        string            `json:"execStart"`
	ExecStop         string            `json:"execStop"`
	Restart          string            `json:"restart"`
	After            []string          `json:"after"`
	WantedBy         string            `json:"wantedBy"`
	Environment      map[string]string `json:"environment"`
	EnvironmentFile  string            `json:"environmentFile"`
}

type ResolvedWorkload struct {
	ID        string           `json:"id"`
	Runtime   string           `json:"runtime"`
	Component string           `json:"component"`
	Module    string           `json:"module"`
	Enabled   bool             `json:"enabled"`
	Docker    map[string]any   `json:"docker,omitempty"`
	Systemd   *SystemdWorkload `json:"systemd,omitempty"`
}

type ComponentSource struct {
	Kind       string   `json:"kind"`
	SourceRef  string   `json:"sourceRef,omitempty"`
	Repository string   `json:"repository"`
	Path       string   `json:"path"`
	URL        string   `json:"url"`
	UploadID   string   `json:"uploadId"`
	URI        string   `json:"uri"`
	Accept     []string `json:"accept"`

	ProviderID     string `json:"providerId,omitempty"`
	Project        string `json:"project,omitempty"`
	PackageName    string `json:"packageName,omitempty"`
	PackageVersion string `json:"packageVersion,omitempty"`
	File           string `json:"file,omitempty"`
	Ref            string `json:"ref,omitempty"`
	CommitSHA      string `json:"commitSha,omitempty"`
	PipelineID     int64  `json:"pipelineId,omitempty"`
	JobID          int64  `json:"jobId,omitempty"`
	ArtifactPath   string `json:"artifactPath,omitempty"`

	RegistryRepositoryID int64  `json:"registryRepositoryId,omitempty"`
	ImageRepository      string `json:"imageRepository,omitempty"`
	Tag                  string `json:"tag,omitempty"`
	Digest               string `json:"digest,omitempty"`
	Platform             string `json:"platform,omitempty"`
	DeliveryMode         string `json:"deliveryMode,omitempty"`
	SBOMURI              string `json:"sbomUri,omitempty"`
	ProvenanceURI        string `json:"provenanceUri,omitempty"`
}

type ComponentSourceIdentity struct {
	S3ProviderID         string          `json:"s3ProviderId,omitempty"`
	ComponentVersionID   string          `json:"componentVersionId,omitempty"`
	ComponentID          string          `json:"componentId,omitempty"`
	ComponentSize        int64           `json:"componentSize,omitempty"`
	StorageLocation      *UploadLocation `json:"storageLocation,omitempty"`
	S3VersionID          string          `json:"s3VersionId,omitempty"`
	ProviderID           string          `json:"providerId,omitempty"`
	OCIRegistryEndpoint  string          `json:"ociRegistryEndpoint,omitempty"`
	ProjectID            string          `json:"projectId,omitempty"`
	ProjectPath          string          `json:"projectPath,omitempty"`
	PackageName          string          `json:"packageName,omitempty"`
	PackageVersion       string          `json:"packageVersion,omitempty"`
	File                 string          `json:"file,omitempty"`
	CommitSHA            string          `json:"commitSha,omitempty"`
	PipelineID           int64           `json:"pipelineId,omitempty"`
	JobID                int64           `json:"jobId,omitempty"`
	ArtifactPath         string          `json:"artifactPath,omitempty"`
	ExpiresAt            *time.Time      `json:"expiresAt,omitempty"`
	RegistryRepositoryID int64           `json:"registryRepositoryId,omitempty"`
	ImageRepository      string          `json:"imageRepository,omitempty"`
	ImageTag             string          `json:"imageTag,omitempty"`
	ImageDigest          string          `json:"imageDigest,omitempty"`
	Platform             string          `json:"platform,omitempty"`
	MediaType            string          `json:"mediaType,omitempty"`
	ImageSize            int64           `json:"imageSize,omitempty"`
	DeliveryMode         string          `json:"deliveryMode,omitempty"`
	SBOMURI              string          `json:"sbomUri,omitempty"`
	ProvenanceURI        string          `json:"provenanceUri,omitempty"`
	SignatureStatus      string          `json:"signatureStatus,omitempty"`
	VulnerabilityStatus  string          `json:"vulnerabilityStatus,omitempty"`
	PolicyStatus         string          `json:"policyStatus,omitempty"`
	ResolvedAt           time.Time       `json:"resolvedAt,omitempty"`
}

type ResolvedComponent struct {
	ID             string                   `json:"id"`
	Type           string                   `json:"type"`
	Version        string                   `json:"version"`
	Source         ComponentSource          `json:"source"`
	URI            string                   `json:"uri"`
	SHA256         string                   `json:"sha256"`
	Required       bool                     `json:"required"`
	TargetPath     string                   `json:"targetPath,omitempty"`
	Extract        bool                     `json:"extract,omitempty"`
	SourceIdentity *ComponentSourceIdentity `json:"sourceIdentity,omitempty"`
}

type ArtifactResolution struct {
	URI            string                   `json:"uri"`
	SHA256         string                   `json:"sha256"`
	Source         *ComponentSource         `json:"source,omitempty"`
	SourceIdentity *ComponentSourceIdentity `json:"sourceIdentity,omitempty"`
}

// ArtifactStorageSettings is the operator-managed storage configuration. It
// deliberately stores only secret references, never credential values.
// StorageProviderSnapshot contains references, never resolved credentials.
type StorageProviderSnapshot struct {
	ID       string                  `json:"id"`
	Purpose  string                  `json:"purpose,omitempty"`
	DataDir  string                  `json:"dataDir,omitempty"`
	Settings ArtifactStorageSettings `json:"settings"`
}

type ArtifactStorageSettings struct {
	Backend               string    `json:"backend"`
	Endpoint              string    `json:"endpoint,omitempty"`
	Bucket                string    `json:"bucket,omitempty"`
	Repository            string    `json:"repository,omitempty"`
	AuthMode              string    `json:"authMode,omitempty"`
	Username              string    `json:"username,omitempty"`
	SecretRef             string    `json:"secretRef,omitempty"`
	AllowedPrefix         string    `json:"allowedPrefix,omitempty"`
	PublicURL             string    `json:"publicUrl,omitempty"`
	Region                string    `json:"region,omitempty"`
	UseSSL                bool      `json:"useSSL"`
	ForcePathStyle        bool      `json:"forcePathStyle"`
	AutoCreateBucket      bool      `json:"autoCreateBucket"`
	CredentialMode        string    `json:"credentialMode,omitempty"`
	AccessKeySecretRef    string    `json:"accessKeySecretRef,omitempty"`
	SecretKeySecretRef    string    `json:"secretKeySecretRef,omitempty"`
	SessionTokenSecretRef string    `json:"sessionTokenSecretRef,omitempty"`
	ArchiveRetentionMode  string    `json:"archiveRetentionMode,omitempty"`
	ArchiveRetentionDays  int       `json:"archiveRetentionDays,omitempty"`
	ArchiveLegalHold      bool      `json:"archiveLegalHold"`
	Origin                string    `json:"origin,omitempty"`
	UpdatedAt             time.Time `json:"updatedAt,omitempty"`
}

// SecretBackendSettings contains only operator-safe backend metadata. Backend
// credentials remain bootstrap trust roots and are never persisted here.
type SecretBackendSettings struct {
	Backend                 string    `json:"backend"`
	SecretFile              string    `json:"secretFile,omitempty"`
	EnvPrefix               string    `json:"envPrefix,omitempty"`
	SOPSFile                string    `json:"sopsFile,omitempty"`
	SOPSCommand             string    `json:"sopsCommand,omitempty"`
	SOPSSecretField         string    `json:"sopsSecretField,omitempty"`
	VaultAddr               string    `json:"vaultAddr,omitempty"`
	VaultNamespace          string    `json:"vaultNamespace,omitempty"`
	VaultKVMount            string    `json:"vaultKVMount,omitempty"`
	VaultSecretField        string    `json:"vaultSecretField,omitempty"`
	VaultAuthMode           string    `json:"vaultAuthMode,omitempty"`
	NomadAddr               string    `json:"nomadAddr,omitempty"`
	NomadNamespace          string    `json:"nomadNamespace,omitempty"`
	NomadRegion             string    `json:"nomadRegion,omitempty"`
	NomadVariablePathPrefix string    `json:"nomadVariablePathPrefix,omitempty"`
	NomadVariableItemKey    string    `json:"nomadVariableItemKey,omitempty"`
	NomadAuthMode           string    `json:"nomadAuthMode,omitempty"`
	Origin                  string    `json:"origin,omitempty"`
	UpdatedAt               time.Time `json:"updatedAt,omitempty"`
}

// AuthSettings contains browser-safe authentication metadata and secret
// references. Static recovery tokens and resolved secret values are excluded.
type AuthSettings struct {
	Enabled              bool      `json:"enabled"`
	AuthorizationURL     string    `json:"authorizationUrl,omitempty"`
	Issuer               string    `json:"issuer,omitempty"`
	Audience             string    `json:"audience,omitempty"`
	JWKSURL              string    `json:"jwksUrl,omitempty"`
	TokenURL             string    `json:"tokenUrl,omitempty"`
	ClientID             string    `json:"clientId,omitempty"`
	ClientSecretRef      string    `json:"clientSecretRef,omitempty"`
	Scope                string    `json:"scope,omitempty"`
	ResponseType         string    `json:"responseType,omitempty"`
	RoleClaim            string    `json:"roleClaim,omitempty"`
	SubjectClaim         string    `json:"subjectClaim,omitempty"`
	AdminRole            string    `json:"adminRole,omitempty"`
	OperatorRole         string    `json:"operatorRole,omitempty"`
	QARole               string    `json:"qaRole,omitempty"`
	ProductRole          string    `json:"productRole,omitempty"`
	ViewerRole           string    `json:"viewerRole,omitempty"`
	SessionHMACSecretRef string    `json:"sessionHmacSecretRef,omitempty"`
	SessionTTLSeconds    int64     `json:"sessionTtlSeconds,omitempty"`
	SessionStore         bool      `json:"sessionStore"`
	BootstrapRecovery    bool      `json:"bootstrapRecovery"`
	Origin               string    `json:"origin,omitempty"`
	UpdatedAt            time.Time `json:"updatedAt,omitempty"`
}

type SourceProvider struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	BaseURL          string   `json:"baseUrl"`
	Enabled          bool     `json:"enabled"`
	AuthConfigured   bool     `json:"authConfigured"`
	AuthMode         string   `json:"authMode,omitempty"`
	LegacyCredential bool     `json:"legacyCredential"`
	AllowedProjects  []string `json:"allowedProjects,omitempty"`
}

// GitLabProviderSettings is the operator-managed, provider-level GitLab
// connection. Credential values never enter this structure; SecretRef points
// at a governed Secret Backend entry that is resolved only by Conductor.
type GitLabProviderSettings struct {
	Enabled                    bool      `json:"enabled"`
	ID                         string    `json:"id"`
	Name                       string    `json:"name"`
	BaseURL                    string    `json:"baseUrl"`
	CredentialType             string    `json:"credentialType"`
	Username                   string    `json:"username,omitempty"`
	SecretRef                  string    `json:"secretRef,omitempty"`
	AllowedProjects            []string  `json:"allowedProjects,omitempty"`
	ReadinessProject           string    `json:"readinessProject,omitempty"`
	RegistryUsername           string    `json:"registryUsername,omitempty"`
	RegistryScheme             string    `json:"registryScheme,omitempty"`
	WebhookURL                 string    `json:"webhookUrl,omitempty"`
	WebhookSecretRef           string    `json:"webhookSecretRef,omitempty"`
	WebhookManagementSecretRef string    `json:"webhookManagementSecretRef,omitempty"`
	Origin                     string    `json:"origin,omitempty"`
	UpdatedAt                  time.Time `json:"updatedAt,omitempty"`
}

type GitLabProviderReadiness struct {
	ProviderID         string     `json:"providerId"`
	Status             string     `json:"status"`
	Configured         bool       `json:"configured"`
	Reachable          bool       `json:"reachable"`
	Authenticated      bool       `json:"authenticated"`
	AuthConfigured     bool       `json:"authConfigured"`
	AuthMode           string     `json:"authMode"`
	LegacyCredential   bool       `json:"legacyCredential"`
	ReadinessProject   string     `json:"readinessProject,omitempty"`
	LatencyMillis      int64      `json:"latencyMillis"`
	CheckedAt          time.Time  `json:"checkedAt"`
	ErrorCode          string     `json:"errorCode,omitempty"`
	Message            string     `json:"message,omitempty"`
	CircuitState       string     `json:"circuitState"`
	CircuitOpenUntil   *time.Time `json:"circuitOpenUntil,omitempty"`
	InFlightRequests   int64      `json:"inFlightRequests"`
	RequestsTotal      uint64     `json:"requestsTotal"`
	FailuresTotal      uint64     `json:"failuresTotal"`
	RetriesTotal       uint64     `json:"retriesTotal"`
	RejectedTotal      uint64     `json:"rejectedTotal"`
	CatalogCacheHits   uint64     `json:"catalogCacheHits"`
	CatalogCacheMisses uint64     `json:"catalogCacheMisses"`
}

type SourceCatalogPage[T any] struct {
	Items    []T `json:"items"`
	Page     int `json:"page"`
	PerPage  int `json:"perPage"`
	NextPage int `json:"nextPage,omitempty"`
}

type GitLabProject struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	Path              string `json:"path"`
	PathWithNamespace string `json:"pathWithNamespace"`
	WebURL            string `json:"webUrl,omitempty"`
	Archived          bool   `json:"archived"`
}

// GitLabProjectWebhook is the safe subset of GitLab's project-hook response.
// GitLab never returns the hook token, and Vela never adds it to this model.
type GitLabProjectWebhook struct {
	ID                    int64  `json:"id"`
	ProjectID             int64  `json:"projectId"`
	URL                   string `json:"url"`
	PipelineEvents        bool   `json:"pipelineEvents"`
	PushEvents            bool   `json:"pushEvents"`
	EnableSSLVerification bool   `json:"enableSslVerification"`
	AlertStatus           string `json:"alertStatus,omitempty"`
	DisabledUntil         string `json:"disabledUntil,omitempty"`
	CreatedAt             string `json:"createdAt,omitempty"`
	Managed               bool   `json:"managed"`
}

type GitLabProjectWebhookStatus struct {
	Project        GitLabProject          `json:"project"`
	CallbackURL    string                 `json:"callbackUrl"`
	Configured     bool                   `json:"configured"`
	DuplicateCount int                    `json:"duplicateCount"`
	Items          []GitLabProjectWebhook `json:"items"`
}

type GitLabProjectWebhookResult struct {
	Webhook        GitLabProjectWebhook `json:"webhook"`
	Created        bool                 `json:"created"`
	DuplicateCount int                  `json:"duplicateCount"`
}

type GitLabPackage struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	PackageType string `json:"packageType"`
	Status      string `json:"status"`
	CreatedAt   string `json:"createdAt,omitempty"`
}

type GitLabPackageFile struct {
	ID         int64  `json:"id"`
	PackageID  int64  `json:"packageId"`
	FileName   string `json:"fileName"`
	Size       int64  `json:"size"`
	FileSHA256 string `json:"fileSha256,omitempty"`
	CreatedAt  string `json:"createdAt,omitempty"`
}

type GitLabPipeline struct {
	ID        int64  `json:"id"`
	IID       int64  `json:"iid"`
	ProjectID int64  `json:"projectId"`
	SHA       string `json:"sha"`
	Ref       string `json:"ref"`
	Status    string `json:"status"`
	Source    string `json:"source,omitempty"`
	WebURL    string `json:"webUrl,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type GitLabJob struct {
	ID                int64  `json:"id"`
	PipelineID        int64  `json:"pipelineId"`
	Name              string `json:"name"`
	Stage             string `json:"stage"`
	Status            string `json:"status"`
	Ref               string `json:"ref,omitempty"`
	CommitSHA         string `json:"commitSha,omitempty"`
	ArtifactFileName  string `json:"artifactFileName,omitempty"`
	ArtifactSize      int64  `json:"artifactSize,omitempty"`
	ArtifactsExpireAt string `json:"artifactsExpireAt,omitempty"`
	FinishedAt        string `json:"finishedAt,omitempty"`
	WebURL            string `json:"webUrl,omitempty"`
}

type GitLabJobArtifactFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type GitLabRegistryRepository struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Location  string `json:"location"`
	Status    string `json:"status,omitempty"`
	TagsCount int64  `json:"tagsCount,omitempty"`
}

type GitLabRegistryTag struct {
	Name        string `json:"name"`
	Path        string `json:"path,omitempty"`
	Location    string `json:"location,omitempty"`
	Digest      string `json:"digest,omitempty"`
	MediaType   string `json:"mediaType,omitempty"`
	TotalSize   int64  `json:"totalSize,omitempty"`
	CreatedAt   string `json:"createdAt,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
}

type GitLabReleaseManifest struct {
	CompatibilityID    string                     `json:"compatibilityId,omitempty"`
	ProductID          string                     `json:"productId"`
	Target             string                     `json:"target,omitempty"`
	Profile            string                     `json:"profile,omitempty"`
	Customer           string                     `json:"customer,omitempty"`
	Version            string                     `json:"version,omitempty"`
	AutoPreview        bool                       `json:"autoPreview,omitempty"`
	ComponentVersions  map[string]string          `json:"componentVersions,omitempty"`
	ComponentOverrides map[string]ComponentSource `json:"componentOverrides,omitempty"`
}

type GitLabPipelineIdentity struct {
	ProviderID      string `json:"providerId"`
	DeliveryID      string `json:"deliveryId"`
	ProjectID       int64  `json:"projectId"`
	ProjectPath     string `json:"projectPath,omitempty"`
	Ref             string `json:"ref"`
	CommitSHA       string `json:"commitSha"`
	PipelineID      int64  `json:"pipelineId"`
	PipelineURL     string `json:"pipelineUrl,omitempty"`
	CompatibilityID string `json:"compatibilityId,omitempty"`
}

type GitLabIntegrationEvent struct {
	ID              string                 `json:"id"`
	DeliveryID      string                 `json:"deliveryId"`
	ProviderID      string                 `json:"providerId"`
	EventType       string                 `json:"eventType"`
	ProjectID       int64                  `json:"projectId"`
	ProjectPath     string                 `json:"projectPath,omitempty"`
	Ref             string                 `json:"ref,omitempty"`
	CommitSHA       string                 `json:"commitSha,omitempty"`
	PipelineID      int64                  `json:"pipelineId,omitempty"`
	PipelineStatus  string                 `json:"pipelineStatus,omitempty"`
	PipelineURL     string                 `json:"pipelineUrl,omitempty"`
	State           string                 `json:"state"`
	BuildID         string                 `json:"buildId,omitempty"`
	ProductID       string                 `json:"productId,omitempty"`
	CompatibilityID string                 `json:"compatibilityId,omitempty"`
	FailureReason   string                 `json:"failureReason,omitempty"`
	Duplicate       bool                   `json:"duplicate,omitempty"`
	ReceivedAt      time.Time              `json:"receivedAt"`
	ReleaseManifest *GitLabReleaseManifest `json:"releaseManifest,omitempty"`
}

type GitLabPipelineTriggerRequest struct {
	Project   string            `json:"project"`
	Ref       string            `json:"ref"`
	Variables map[string]string `json:"variables,omitempty"`
}

type ComponentSourceResolveRequest struct {
	Source  ComponentSource `json:"source"`
	Version string          `json:"version,omitempty"`
}

type BuildLock struct {
	BuildID        string                  `json:"buildId"`
	ProductID      string                  `json:"productId"`
	Target         string                  `json:"target"`
	Profile        string                  `json:"profile"`
	Customer       string                  `json:"customer"`
	Version        string                  `json:"version"`
	ReleaseChannel string                  `json:"releaseChannel"`
	Config         map[string]any          `json:"config"`
	Components     []ResolvedComponent     `json:"components"`
	Workloads      []ResolvedWorkload      `json:"workloads"`
	Templates        map[string]string       `json:"templates,omitempty"`
	ConfigFiles      []ResolvedConfigFile    `json:"configFiles,omitempty"`
	LinuxRuntime     *LockedLinuxRuntime     `json:"linuxRuntime,omitempty"`
	WindowsInstaller *LockedWindowsInstaller `json:"windowsInstaller,omitempty"`
	GitLabPipeline   *GitLabPipelineIdentity `json:"gitlabPipeline,omitempty"`
}

type BuildRequest struct {
	Kind                string                     `json:"kind,omitempty"`
	ProductID           string                     `json:"productId"`
	Target              string                     `json:"target"`
	Profile             string                     `json:"profile"`
	Customer            string                     `json:"customer"`
	Version             string                     `json:"version"`
	ReleaseChannel      string                     `json:"releaseChannel"`
	WindowsSigning      *bool                      `json:"windowsSigning,omitempty"`
	Variables           map[string]any             `json:"variables"`
	ConfigOverrides     map[string]any             `json:"configOverrides"`
	ConfigFileOverrides map[string]string          `json:"configFileOverrides,omitempty"`
	ComponentOverrides  map[string]ComponentSource `json:"componentOverrides"`
	ComponentVersions   map[string]string          `json:"componentVersions,omitempty"`
}

type ServerCapabilities struct {
	WindowsSigningConfigured bool `json:"windowsSigningConfigured"`
}

type ManifestDryRunRequest struct {
	Manifest            json.RawMessage            `json:"manifest"`
	Target              string                     `json:"target"`
	Profile             string                     `json:"profile"`
	Customer            string                     `json:"customer"`
	Version             string                     `json:"version"`
	ReleaseChannel      string                     `json:"releaseChannel"`
	Variables           map[string]any             `json:"variables"`
	ConfigOverrides     map[string]any             `json:"configOverrides"`
	ConfigFileOverrides map[string]string          `json:"configFileOverrides,omitempty"`
	ComponentOverrides  map[string]ComponentSource `json:"componentOverrides"`
	ComponentVersions   map[string]string          `json:"componentVersions,omitempty"`
}

type ManifestDryRunResult struct {
	Valid       bool                 `json:"valid"`
	Errors      []string             `json:"errors"`
	BuildLock   BuildLock            `json:"buildLock,omitempty"`
	Config      map[string]any       `json:"config,omitempty"`
	Components  []ResolvedComponent  `json:"components,omitempty"`
	ConfigFiles []ResolvedConfigFile `json:"configFiles,omitempty"`
}

type ReleaseCheckResult struct {
	BuildID       string             `json:"buildId"`
	Stage         string             `json:"stage"`
	PreviewReady  bool               `json:"previewReady"`
	ReleaseReady  bool               `json:"releaseReady"`
	BlockingCount int                `json:"blockingCount"`
	Checks        []ReleaseCheckItem `json:"checks"`
}

type ReleaseCheckSummary struct {
	BuildID            string `json:"buildId"`
	Stage              string `json:"stage"`
	PreviewReady       bool   `json:"previewReady"`
	ReleaseReady       bool   `json:"releaseReady"`
	BlockingCount      int    `json:"blockingCount"`
	FirstBlockedID     string `json:"firstBlockedId,omitempty"`
	FirstBlockedStage  string `json:"firstBlockedStage,omitempty"`
	FirstBlockedTitle  string `json:"firstBlockedTitle,omitempty"`
	FirstBlockedReason string `json:"firstBlockedReason,omitempty"`
}

type ReleaseCheckItem struct {
	ID     string `json:"id"`
	Stage  string `json:"stage"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type ReproducibilityReport struct {
	GeneratedAt       time.Time                       `json:"generatedAt"`
	BuildID           string                          `json:"buildId"`
	ProductID         string                          `json:"productId"`
	Target            string                          `json:"target"`
	Profile           string                          `json:"profile"`
	Customer          string                          `json:"customer"`
	Version           string                          `json:"version"`
	ReleaseChannel    string                          `json:"releaseChannel"`
	Status            string                          `json:"status"`
	Reproducible      bool                            `json:"reproducible"`
	ReleaseCheck      ReleaseCheckResult              `json:"releaseCheck"`
	BuildLock         BuildLock                       `json:"buildLock"`
	SourceArtifacts   []ReproducibilitySourceArtifact `json:"sourceArtifacts"`
	OutputArtifact    ReproducibilityArtifact         `json:"outputArtifact"`
	Runner            ReproducibilityRunner           `json:"runner"`
	Lifecycle         ReproducibilityLifecycle        `json:"lifecycle"`
	ConfigFingerprint map[string]string               `json:"configFingerprint,omitempty"`
	Metadata          map[string]string               `json:"metadata,omitempty"`
	ReleaseLineage    *ReleaseLineageEvidence         `json:"releaseLineage,omitempty"`
}

type ReleaseEvidenceArchive struct {
	SchemaVersion          string                 `json:"schemaVersion"`
	GeneratedAt            time.Time              `json:"generatedAt"`
	ArchiveURI             string                 `json:"archiveUri,omitempty"`
	ArchiveStoredAt        *time.Time             `json:"archiveStoredAt,omitempty"`
	ArchiveRetentionMode   string                 `json:"archiveRetentionMode,omitempty"`
	ArchiveRetainUntil     *time.Time             `json:"archiveRetainUntil,omitempty"`
	ArchiveLegalHold       string                 `json:"archiveLegalHold,omitempty"`
	BuildID                string                 `json:"buildId"`
	ProductID              string                 `json:"productId"`
	Reproducible           bool                   `json:"reproducible"`
	Report                 ReproducibilityReport  `json:"report"`
	AutomationWorkflow     *AutomationWorkflow    `json:"automationWorkflow,omitempty"`
	AutomationNodeRuns     []AutomationNodeRun    `json:"automationNodeRuns,omitempty"`
	NotificationDeliveries []NotificationDelivery `json:"notificationDeliveries,omitempty"`
	DigestAlgorithm        string                 `json:"digestAlgorithm"`
	Digest                 string                 `json:"digest"`
	SignatureAlgorithm     string                 `json:"signatureAlgorithm,omitempty"`
	SignatureKeyID         string                 `json:"signatureKeyId,omitempty"`
	Signature              string                 `json:"signature,omitempty"`
}

type ReproducibilitySourceArtifact struct {
	ComponentID    string                   `json:"componentId"`
	Type           string                   `json:"type"`
	Version        string                   `json:"version"`
	SourceKind     string                   `json:"sourceKind"`
	URI            string                   `json:"uri"`
	SHA256         string                   `json:"sha256,omitempty"`
	Required       bool                     `json:"required"`
	SourceIdentity *ComponentSourceIdentity `json:"sourceIdentity,omitempty"`
}

type ReproducibilityArtifact struct {
	URI                     string          `json:"uri"`
	DownloadURL             string          `json:"downloadUrl"`
	UploadID                string          `json:"uploadId,omitempty"`
	SHA256                  string          `json:"sha256,omitempty"`
	Size                    int64           `json:"size,omitempty"`
	ContentType             string          `json:"contentType,omitempty"`
	DownloadPolicy          string          `json:"downloadPolicy,omitempty"`
	RetentionStatus         string          `json:"retentionStatus,omitempty"`
	VerificationStatus      string          `json:"verificationStatus"`
	WindowsSigningRequested bool            `json:"windowsSigningRequested,omitempty"`
	WindowsSigningApplied   bool            `json:"windowsSigningApplied,omitempty"`
	WindowsSigningStatus    string          `json:"windowsSigningStatus,omitempty"`
	CreatedAt               *time.Time      `json:"createdAt,omitempty"`
	Location                *UploadLocation `json:"location,omitempty"`
}

type ReproducibilityRunner struct {
	RunnerID   string `json:"runnerId,omitempty"`
	NomadJobID string `json:"nomadJobId,omitempty"`
}

type ReproducibilityLifecycle struct {
	CreatedAt   time.Time  `json:"createdAt"`
	ApprovedAt  *time.Time `json:"approvedAt,omitempty"`
	ValidatedAt *time.Time `json:"validatedAt,omitempty"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

type AuditEvent struct {
	ID            string            `json:"id"`
	Time          time.Time         `json:"time"`
	Action        string            `json:"action"`
	ActorID       string            `json:"actorId"`
	ActorRole     string            `json:"actorRole,omitempty"`
	ResourceType  string            `json:"resourceType"`
	ResourceID    string            `json:"resourceId"`
	ProductID     string            `json:"productId,omitempty"`
	BuildID       string            `json:"buildId,omitempty"`
	UploadID      string            `json:"uploadId,omitempty"`
	RequestID     string            `json:"requestId,omitempty"`
	CorrelationID string            `json:"correlationId,omitempty"`
	Status        string            `json:"status"`
	Summary       string            `json:"summary"`
	Metadata      map[string]string `json:"metadata,omitempty"`
}

type AuditEventFilter struct {
	ResourceType string `json:"resourceType,omitempty"`
	ResourceID   string `json:"resourceId,omitempty"`
	BuildID      string `json:"buildId,omitempty"`
	ProductID    string `json:"productId,omitempty"`
	UploadID     string `json:"uploadId,omitempty"`
	Action       string `json:"action,omitempty"`
	Limit        int    `json:"limit,omitempty"`
}

type AuditArchive struct {
	SchemaVersion        string           `json:"schemaVersion"`
	GeneratedAt          time.Time        `json:"generatedAt"`
	ArchiveURI           string           `json:"archiveUri,omitempty"`
	ArchiveStoredAt      *time.Time       `json:"archiveStoredAt,omitempty"`
	ArchiveRetentionMode string           `json:"archiveRetentionMode,omitempty"`
	ArchiveRetainUntil   *time.Time       `json:"archiveRetainUntil,omitempty"`
	ArchiveLegalHold     string           `json:"archiveLegalHold,omitempty"`
	EventCount           int              `json:"eventCount"`
	Filter               AuditEventFilter `json:"filter"`
	Events               []AuditEvent     `json:"events"`
	DigestAlgorithm      string           `json:"digestAlgorithm"`
	Digest               string           `json:"digest"`
	SignatureAlgorithm   string           `json:"signatureAlgorithm,omitempty"`
	SignatureKeyID       string           `json:"signatureKeyId,omitempty"`
	Signature            string           `json:"signature,omitempty"`
}

type AuditArchiveStoragePolicy struct {
	RetentionMode string
	RetainUntil   *time.Time
	LegalHold     string
}

type AuthSession struct {
	ID        string     `json:"id"`
	Subject   string     `json:"subject"`
	Role      string     `json:"role"`
	IssuedAt  time.Time  `json:"issuedAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
}

type Notification struct {
	ID           string            `json:"id"`
	CreatedAt    time.Time         `json:"createdAt"`
	ReadAt       *time.Time        `json:"readAt,omitempty"`
	Type         string            `json:"type"`
	Severity     string            `json:"severity"`
	Title        string            `json:"title"`
	Message      string            `json:"message"`
	ResourceType string            `json:"resourceType,omitempty"`
	ResourceID   string            `json:"resourceId,omitempty"`
	ProductID    string            `json:"productId,omitempty"`
	BuildID      string            `json:"buildId,omitempty"`
	UploadID     string            `json:"uploadId,omitempty"`
	RunnerID     string            `json:"runnerId,omitempty"`
	ActionURL    string            `json:"actionUrl,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

// NotificationRoute is a declarative outbound notification rule. Endpoint values
// are secret references and are never persisted as resolved URLs.
type NotificationRoute struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Kind              string    `json:"kind"`
	Enabled           bool      `json:"enabled"`
	EndpointSecretRef string    `json:"endpointSecretRef,omitempty"`
	SigningSecretRef  string    `json:"signingSecretRef,omitempty"`
	EventTypes        []string  `json:"eventTypes,omitempty"`
	Severities        []string  `json:"severities,omitempty"`
	UpdatedAt         time.Time `json:"updatedAt,omitempty"`
}

// NotificationRoutingSettings keeps the control-plane configuration for
// outbound routes. Delivery execution is intentionally separate from the
// persisted in-app Notification inbox.
type NotificationRoutingSettings struct {
	Enabled   bool                `json:"enabled"`
	Routes    []NotificationRoute `json:"routes"`
	Origin    string              `json:"origin,omitempty"`
	UpdatedAt time.Time           `json:"updatedAt,omitempty"`
}

// NotificationDelivery records one immutable external delivery attempt group for a notification route.
type NotificationDelivery struct {
	ID               string     `json:"id"`
	NotificationID   string     `json:"notificationId"`
	BuildID          string     `json:"buildId,omitempty"`
	AutomationNodeID string     `json:"automationNodeId,omitempty"`
	RouteID          string     `json:"routeId"`
	RouteName        string     `json:"routeName"`
	Kind             string     `json:"kind"`
	Status           string     `json:"status"`
	Attempt          int        `json:"attempt"`
	HTTPStatus       int        `json:"httpStatus,omitempty"`
	Error            string     `json:"error,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	LastAttemptAt    *time.Time `json:"lastAttemptAt,omitempty"`
	DeliveredAt      *time.Time `json:"deliveredAt,omitempty"`
}

type NotificationDeliveryFilter struct {
	NotificationID string
	BuildID        string
	RouteID        string
	Status         string
	Limit          int
}

// AutomationWorkflow is a versioned, declarative Phase C workflow definition.
// It is intentionally limited to Vela-governed node kinds and cannot carry scripts.
type AutomationWorkflow struct {
	Version   int                      `json:"version"`
	Nodes     []AutomationWorkflowNode `json:"nodes"`
	Edges     []AutomationWorkflowEdge `json:"edges"`
	Origin    string                   `json:"origin,omitempty"`
	UpdatedAt time.Time                `json:"updatedAt,omitempty"`
}

type AutomationWorkflowNode struct {
	ID     string         `json:"id"`
	Kind   string         `json:"kind"`
	Name   string         `json:"name"`
	Config map[string]any `json:"config,omitempty"`
}

type AutomationWorkflowEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
}

type NotificationFilter struct {
	// A nil Reader is reserved for internal delivery/diagnostic callers.
	Reader       *NotificationReader
	Before       *NotificationCursor
	Type         string
	Severity     string
	ResourceType string
	ResourceID   string
	BuildID      string
	ProductID    string
	UploadID     string
	RunnerID     string
	ReadStatus   string
	Limit        int
}

type NotificationCursor struct {
	CreatedAt time.Time `json:"createdAt"`
	ID        string    `json:"id"`
}

type NotificationStorageStats struct {
	Notifications int64
	Details       int64
	Tombstones    int64
	Bytes         int64
}

type APIErrorDetail struct {
	Code       string            `json:"code,omitempty"`
	Field      string            `json:"field,omitempty"`
	Stage      string            `json:"stage,omitempty"`
	Title      string            `json:"title,omitempty"`
	TitleKey   string            `json:"titleKey,omitempty"`
	MessageKey string            `json:"messageKey,omitempty"`
	Message    string            `json:"message"`
	Params     map[string]string `json:"params,omitempty"`
}

type APIError struct {
	Code          string           `json:"code"`
	Status        int              `json:"status"`
	MessageKey    string           `json:"messageKey,omitempty"`
	Message       string           `json:"message"`
	Severity      string           `json:"severity"`
	Category      string           `json:"category"`
	Retryable     bool             `json:"retryable"`
	UserActionKey string           `json:"userActionKey,omitempty"`
	UserAction    string           `json:"userAction,omitempty"`
	RequestID     string           `json:"requestId,omitempty"`
	CorrelationID string           `json:"correlationId,omitempty"`
	Details       []APIErrorDetail `json:"details,omitempty"`
}

type APIErrorResponse struct {
	Error  APIError `json:"error"`
	Errors []string `json:"errors,omitempty"`
}

// SecretReference is governance metadata for a reference resolved by an
// external secret backend. It deliberately never contains the secret value.
type SecretReference struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	SecretRef     string     `json:"secretRef"`
	Purpose       string     `json:"purpose,omitempty"`
	Owner         string     `json:"owner,omitempty"`
	Status        string     `json:"status"`
	Version       string     `json:"version,omitempty"`
	RotatedAt     *time.Time `json:"rotatedAt,omitempty"`
	ExpiresAt     *time.Time `json:"expiresAt,omitempty"`
	LastCheckAt   *time.Time `json:"lastCheckAt,omitempty"`
	LastSuccessAt *time.Time `json:"lastSuccessAt,omitempty"`
	LastFailureAt *time.Time `json:"lastFailureAt,omitempty"`
	LastError     string     `json:"lastError,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type SecretReferenceInput struct {
	ID        string     `json:"id,omitempty"`
	Name      string     `json:"name"`
	SecretRef string     `json:"secretRef"`
	Purpose   string     `json:"purpose,omitempty"`
	Owner     string     `json:"owner,omitempty"`
	Status    string     `json:"status,omitempty"`
	Version   string     `json:"version,omitempty"`
	RotatedAt *time.Time `json:"rotatedAt,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

type SecretReferenceReadiness struct {
	Status            string `json:"status"`
	Total             int    `json:"total"`
	Enabled           int    `json:"enabled"`
	Healthy           int    `json:"healthy"`
	Failing           int    `json:"failing"`
	Unchecked         int    `json:"unchecked"`
	Expiring          int    `json:"expiring"`
	Expired           int    `json:"expired"`
	Stale             int    `json:"stale"`
	InUse             int    `json:"inUse"`
	Unmanaged         int    `json:"unmanaged"`
	DisabledInUse     int    `json:"disabledInUse"`
	BackendEnabled    bool   `json:"backendEnabled"`
	InventoryComplete bool   `json:"inventoryComplete"`
}

// BuildAttempt preserves the terminal identity and output evidence of a previous
// packaging attempt. Upload records remain independently addressable.
type BuildAttempt struct {
	OutputProviderID           string     `json:"outputProviderId,omitempty"`
	Attempt                    int        `json:"attempt"`
	Status                     string     `json:"status"`
	RunnerID                   string     `json:"runnerId"`
	NomadJobID                 string     `json:"nomadJobId"`
	ArtifactURI                string     `json:"artifactUri,omitempty"`
	DownloadURL                string     `json:"downloadUrl,omitempty"`
	ArtifactUploadID           string     `json:"artifactUploadId,omitempty"`
	ChecksumUploadID           string     `json:"checksumUploadId,omitempty"`
	ArtifactSHA256             string     `json:"artifactSha256,omitempty"`
	ArtifactSize               int64      `json:"artifactSize,omitempty"`
	ArtifactVerifiedAt         *time.Time `json:"artifactVerifiedAt,omitempty"`
	ArtifactVerificationStatus string     `json:"artifactVerificationStatus,omitempty"`
	ValidatedAt                *time.Time `json:"validatedAt,omitempty"`
	CanceledAt                 *time.Time `json:"canceledAt,omitempty"`
	Error                      string     `json:"error,omitempty"`
	ArchivedAt                 time.Time  `json:"archivedAt"`
}

type Build struct {
	OutputProviderID           string                `json:"outputProviderId,omitempty"`
	ID                         string                `json:"id"`
	Kind                       string                `json:"kind,omitempty"` // candidate (default) | release_repackage
	ParentBuildID              string                `json:"parentBuildId,omitempty"`
	ProductReleaseID           string                `json:"productReleaseId,omitempty"`
	ProductID                  string                `json:"productId"`
	Target                     string                `json:"target"`
	Profile                    string                `json:"profile"`
	Customer                   string                `json:"customer"`
	Version                    string                `json:"version"`
	ReleaseChannel             string                `json:"releaseChannel"`
	Status                     string                `json:"status"`
	Attempt                    int                   `json:"attempt"`
	AttemptHistory             []BuildAttempt        `json:"attemptHistory,omitempty"`
	RunnerID                   string                `json:"runnerId"`
	NomadJobID                 string                `json:"nomadJobId"`
	ExecutionJTI               string                `json:"executionJti,omitempty"`
	ExecutionExpiresAt         *time.Time            `json:"executionExpiresAt,omitempty"`
	DispatchStartedAt          *time.Time            `json:"dispatchStartedAt,omitempty"`
	LastHeartbeatAt            *time.Time            `json:"lastHeartbeatAt,omitempty"`
	ArtifactURI                string                `json:"artifactUri"`
	DownloadURL                string                `json:"downloadUrl"`
	ArtifactUploadID           string                `json:"artifactUploadId,omitempty"`
	ArtifactSHA256             string                `json:"artifactSha256,omitempty"`
	ArtifactSize               int64                 `json:"artifactSize,omitempty"`
	ChecksumUploadID           string                `json:"checksumUploadId,omitempty"`
	ArtifactVerifiedAt         *time.Time            `json:"artifactVerifiedAt,omitempty"`
	ArtifactVerificationStatus string                `json:"artifactVerificationStatus,omitempty"`
	WindowsSigningRequested    bool                  `json:"windowsSigningRequested,omitempty"`
	WindowsSigningApplied      bool                  `json:"windowsSigningApplied,omitempty"`
	WindowsSigningStatus       string                `json:"windowsSigningStatus,omitempty"`
	Error                      string                `json:"error"`
	Variables                  map[string]any        `json:"variables"`
	ComponentVersions          map[string]string     `json:"componentVersions,omitempty"`
	FinalConfig                map[string]any        `json:"finalConfig"`
	Components                 []ResolvedComponent   `json:"components"`
	Workloads                  []ResolvedWorkload    `json:"workloads"`
	BuildLock                  BuildLock             `json:"buildLock"`
	ReleaseDocs                *ReleaseDocsSnapshot  `json:"releaseDocs,omitempty"`
	ReleaseDocsSHA256          string                `json:"releaseDocsSha256,omitempty"`
	BuildLockHash              string                `json:"buildLockHash,omitempty"`
	SmokeVerified              bool                  `json:"smokeVerified,omitempty"`
	QAQualification            *BuildQAQualification `json:"qaQualification,omitempty"`
	ReleaseRefs                []BuildReleaseRef     `json:"releaseRefs,omitempty"`
	CreatedAt                  time.Time             `json:"createdAt"`
	UpdatedAt                  time.Time             `json:"updatedAt"`
	SchedulerLog               string                `json:"schedulerLog"`
	Logs                       []BuildLog            `json:"logs"`
	ApprovedAt                 *time.Time            `json:"approvedAt,omitempty"`
	ValidatedAt                *time.Time            `json:"validatedAt,omitempty"`
	PublishedAt                *time.Time            `json:"publishedAt,omitempty"`
	CanceledAt                 *time.Time            `json:"canceledAt,omitempty"`
	ReleaseCheckSummary        *ReleaseCheckSummary  `json:"releaseCheckSummary,omitempty"`
	AutomationWorkflowVersion  int                   `json:"automationWorkflowVersion,omitempty"`
	AutomationWorkflowSnapshot *AutomationWorkflow   `json:"automationWorkflowSnapshot,omitempty"`
	AutomationNodeRuns         []AutomationNodeRun   `json:"automationNodeRuns,omitempty"`
}

// ExecutionGraph is a read-only, server-derived view of the observed build lifecycle.
// It does not schedule work or replace BuildLock/release-gate authority.
type ExecutionGraph struct {
	SchemaVersion string               `json:"schemaVersion"`
	BuildID       string               `json:"buildId"`
	UpdatedAt     time.Time            `json:"updatedAt"`
	Nodes         []ExecutionGraphNode `json:"nodes"`
	Edges         []ExecutionGraphEdge `json:"edges"`
}

// ExecutionGraphNode represents a stable lifecycle stage. Status is one of
// pending, running, succeeded, failed, blocked, skipped, or canceled.
type ExecutionGraphNode struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	Title       string            `json:"title"`
	Status      string            `json:"status"`
	Summary     string            `json:"summary"`
	StartedAt   *time.Time        `json:"startedAt,omitempty"`
	CompletedAt *time.Time        `json:"completedAt,omitempty"`
	Error       string            `json:"error,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// ExecutionGraphEdge defines the fixed, directed relation between lifecycle stages.
type ExecutionGraphEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
}

type AutomationNodeRun struct {
	NodeID      string            `json:"nodeId"`
	Kind        string            `json:"kind"`
	Name        string            `json:"name"`
	Status      string            `json:"status"`
	StartedAt   *time.Time        `json:"startedAt,omitempty"`
	CompletedAt *time.Time        `json:"completedAt,omitempty"`
	Error       string            `json:"error,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

type BuildLog struct {
	Time          time.Time `json:"time"`
	Source        string    `json:"source"`
	Message       string    `json:"message"`
	Sequence      int       `json:"sequence,omitempty"`
	RequestID     string    `json:"requestId,omitempty"`
	CorrelationID string    `json:"correlationId,omitempty"`
}

type RunnerClaimRequest struct {
	RunnerID string `json:"runnerId"`
	Target   string `json:"target"`
}

type ExecutionClaims struct {
	Type      string
	Audience  string
	BuildID   string
	Attempt   int
	Target    string
	RunnerID  string
	JTI       string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type RunnerCompleteRequest struct {
	Status            string `json:"status"`
	ArtifactURI       string `json:"artifactUri"`
	DownloadURL       string `json:"downloadUrl"`
	Error             string `json:"error"`
	BuildLockHash     string `json:"buildLockHash"`
	ReleaseDocsSHA256 string `json:"releaseDocsSha256"`
	SmokeVerified     bool   `json:"smokeVerified"`
	WindowsSigned     *bool  `json:"windowsSigned,omitempty"`
}

type RunnerHeartbeatRequest struct {
	RunnerID string `json:"runnerId"`
	BuildID  string `json:"buildId"`
	Target   string `json:"target"`
	Message  string `json:"message"`
}

// RunnerE2EEvidence is a deliberately narrow, protected projection used by
// production readiness gates. Credentials, execution JTI/expiry, logs, and
// artifact URLs are intentionally excluded.
type RunnerE2EEvidence struct {
	BuildID              string     `json:"buildId"`
	Status               string     `json:"status"`
	AuthEnabled          bool       `json:"authEnabled"`
	Attempt              int        `json:"attempt"`
	Target               string     `json:"target"`
	RunnerID             string     `json:"runnerId"`
	NomadJobID           string     `json:"nomadJobId"`
	DispatchStartedAt    *time.Time `json:"dispatchStartedAt,omitempty"`
	ArtifactUploadID     string     `json:"artifactUploadId,omitempty"`
	ChecksumUploadID     string     `json:"checksumUploadId,omitempty"`
	ArtifactSHA256       string     `json:"artifactSha256,omitempty"`
	ArtifactVerifiedAt   *time.Time `json:"artifactVerifiedAt,omitempty"`
	VerificationStatus   string     `json:"verificationStatus,omitempty"`
	FinalBuildID         string     `json:"finalBuildId,omitempty"`
	FinalAttempt         int        `json:"finalAttempt,omitempty"`
	FinalRunnerID        string     `json:"finalRunnerId,omitempty"`
	FinalKind            string     `json:"finalKind,omitempty"`
	ChecksumBuildID      string     `json:"checksumBuildId,omitempty"`
	ChecksumAttempt      int        `json:"checksumAttempt,omitempty"`
	ChecksumRunnerID     string     `json:"checksumRunnerId,omitempty"`
	ChecksumKind         string     `json:"checksumKind,omitempty"`
	ChecksumParentUpload string     `json:"checksumParentUploadId,omitempty"`
}

type BuildLogRequest struct {
	Source  string `json:"source"`
	Message string `json:"message"`
}

// UploadLocation is a non-secret physical locator. ProviderID identifies the
// configured storage location, not its credentials or public download URL.
type UploadLocation struct {
	ProviderID string `json:"providerId"`
	Backend    string `json:"backend"`
	ObjectKey  string `json:"objectKey"`
	VersionID  string `json:"versionId,omitempty"`
}

type UploadRecord struct {
	Location         *UploadLocation   `json:"location,omitempty"`
	ID               string            `json:"id"`
	BuildID          string            `json:"buildId,omitempty"`
	Attempt          int               `json:"attempt,omitempty"`
	RunnerID         string            `json:"runnerId,omitempty"`
	Kind             string            `json:"kind,omitempty"`
	ParentUploadID   string            `json:"parentUploadId,omitempty"`
	FileName         string            `json:"fileName"`
	URI              string            `json:"uri"`
	DownloadURL      string            `json:"downloadUrl"`
	SHA256           string            `json:"sha256"`
	Size             int64             `json:"size"`
	ContentType      string            `json:"contentType,omitempty"`
	DownloadPolicy   string            `json:"downloadPolicy"`
	RetentionDays    int               `json:"retentionDays"`
	ExpiresAt        *time.Time        `json:"expiresAt,omitempty"`
	RetentionStatus  string            `json:"retentionStatus"`
	RetentionHold    bool              `json:"retentionHold,omitempty"`
	HeldByReleaseIDs []string          `json:"heldByReleaseIds,omitempty"`
	HeldByBuildIDs   []string          `json:"heldByBuildIds,omitempty"`
	RequestID        string            `json:"requestId,omitempty"`
	CorrelationID    string            `json:"correlationId,omitempty"`
	Metadata         map[string]string `json:"metadata,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
}

type RunnerStatus struct {
	RunnerID          string     `json:"runnerId"`
	Target            string     `json:"target,omitempty"`
	Status            string     `json:"status"`
	CurrentBuildID    string     `json:"currentBuildId,omitempty"`
	CurrentBuildState string     `json:"currentBuildState,omitempty"`
	LastHeartbeatAt   *time.Time `json:"lastHeartbeatAt,omitempty"`
	LastClaimAt       *time.Time `json:"lastClaimAt,omitempty"`
	LastLogAt         *time.Time `json:"lastLogAt,omitempty"`
	RunningBuilds     int        `json:"runningBuilds"`
	CompletedBuilds   int        `json:"completedBuilds"`
	FailedBuilds      int        `json:"failedBuilds"`
	RecentMessages    []BuildLog `json:"recentMessages"`
}

const (
	BuildPendingApproval = "pending_approval"
	BuildDispatching     = "dispatching"
	BuildQueued          = "queued"
	BuildRunning         = "running"
	BuildSucceeded       = "succeeded"
	BuildFailed          = "failed"
	BuildRejected        = "rejected"
	BuildCanceled        = "canceled"
)
