package artifact

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
)

// ErrS3BucketMissing distinguishes a reachable S3 provider with a missing
// bucket from authentication, transport, and other readiness failures.
var ErrS3BucketMissing = errors.New("S3 bucket does not exist")

type Store struct {
	dataDir                        string
	baseURL                        string
	backend                        string
	providerID                     string
	allowedPrefix                  string
	astrum                         *astrumStore
	uploadMaxBytes                 int64
	bucket                         string
	publicURL                      string
	artifactRoot                   string
	gitlabPackageBaseURL           string
	gitlabCredential               func() (string, error)
	gitlabAuthConfigured           bool
	gitlabAuthMode                 string
	gitlabAuthUsername             string
	gitlabLegacyTokenConfigured    bool
	gitlabLegacyTokenPolicy        string
	gitlabAllowedProjects          []string
	gitlabRequireSHA256            bool
	gitlabMaxBytes                 int64
	gitlabProviderID               string
	gitlabProviderName             string
	gitlabRegistryUsername         string
	gitlabRegistryScheme           string
	gitlabRegistryMaxBytes         int64
	gitlabRegistryAllowedPlatforms []string
	gitlabReadinessProject         string
	gitlabReadinessCacheTTL        time.Duration
	gitlabReadinessMu              sync.Mutex
	gitlabReadinessCache           domain.GitLabProviderReadiness
	gitlabReadinessExpiresAt       time.Time
	gitlabResilience               *gitLabResilience
	gitlabCatalogCache             *gitLabCatalogCache
	componentSourceBindings        map[string]domain.ComponentSource
	auditArchiveRetentionMode      string
	auditArchiveRetentionDays      int
	auditArchiveLegalHold          bool
	disableAutoCreateBucket        bool
	minioClient                    *minio.Client
	componentInput                 *Store
	inputBudget                    *s3InputBudget
	s3InputMaxBytes                int64
	s3InputTimeout                 time.Duration
	httpClient                     *http.Client
	registryClient                 *http.Client
}

func NewStore(cfg config.Config) (*Store, error) {
	return newStore(cfg, nil)
}

func newStore(cfg config.Config, credentialResolver func(string) (string, error)) (*Store, error) {
	uploadDir := filepath.Join(cfg.DataDir, "uploads")
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		return nil, err
	}
	gitlabAuthMode, err := normalizeGitLabAuthMode(cfg.GitLabProviderAuthMode)
	if err != nil {
		return nil, err
	}
	legacyTokenPolicy, err := normalizeGitLabLegacyTokenPolicy(cfg.GitLabLegacyTokenPolicy)
	if err != nil {
		return nil, err
	}
	legacyTokenConfigured := strings.TrimSpace(cfg.GitLabPackageToken) != ""
	if legacyTokenConfigured && legacyTokenPolicy == "deny" {
		return nil, fmt.Errorf("GITLAB_LEGACY_TOKEN_POLICY=deny rejects GITLAB_PACKAGE_TOKEN; remove it and configure GITLAB_PROVIDER_SECRET_REF")
	}
	gitlabCredential := func() (string, error) { return cfg.GitLabPackageToken, nil }
	gitlabAuthConfigured := legacyTokenConfigured
	if secretRef := strings.TrimSpace(cfg.GitLabProviderSecretRef); secretRef != "" {
		gitlabAuthConfigured = true
		gitlabCredential = func() (string, error) {
			resolve := credentialResolver
			if resolve == nil {
				resolver, err := secret.NewResolver(cfg)
				if err != nil {
					return "", fmt.Errorf("configure GitLab provider secret: %w", err)
				}
				resolve = resolver.ResolveRef
			}
			value, err := resolve(secretRef)
			if err != nil {
				return "", fmt.Errorf("resolve GitLab provider secret: %w", err)
			}
			if strings.TrimSpace(value) == "" {
				return "", fmt.Errorf("resolve GitLab provider secret: secret is empty")
			}
			return value, nil
		}
		if _, err := gitlabCredential(); err != nil {
			return nil, err
		}
	} else if cfg.GitLabRequireSecretRefs && strings.TrimSpace(cfg.GitLabPackageBaseURL) != "" {
		return nil, fmt.Errorf("GITLAB_REQUIRE_SECRET_REFS=true requires GITLAB_PROVIDER_SECRET_REF")
	}
	gitlabAuthUsername := strings.TrimSpace(cfg.GitLabProviderUsername)
	if gitlabAuthMode == "deploy-token" && strings.TrimSpace(cfg.GitLabPackageBaseURL) != "" && gitlabAuthUsername == "" {
		return nil, fmt.Errorf("GITLAB_PROVIDER_AUTH_MODE=deploy-token requires GITLAB_PROVIDER_USERNAME")
	}
	if gitlabAuthMode == "job-token" && gitlabAuthUsername == "" {
		gitlabAuthUsername = "gitlab-ci-token"
	}
	artifactBackend, err := normalizeArtifactBackend(cfg.ArtifactStore)
	if err != nil {
		return nil, err
	}
	if err := validateStoragePrefix(cfg.ArtifactAllowedPrefix); err != nil {
		return nil, err
	}
	if artifactBackend == "local" && cfg.ArtifactAllowedPrefix != "" {
		return nil, fmt.Errorf("local output does not support an allowed prefix")
	}
	store := &Store{
		dataDir:                        cfg.DataDir,
		baseURL:                        cfg.APIBaseURL,
		backend:                        artifactBackend,
		allowedPrefix:                  strings.TrimSuffix(cfg.ArtifactAllowedPrefix, "/"),
		uploadMaxBytes:                 cfg.UploadMaxBytes,
		s3InputMaxBytes:                cfg.ComponentInputS3.MaxBytes,
		s3InputTimeout:                 time.Duration(cfg.ComponentInputS3.TimeoutSeconds) * time.Second,
		bucket:                         cfg.EffectiveS3Bucket(),
		publicURL:                      cfg.EffectiveS3PublicURL(),
		artifactRoot:                   cfg.ArtifactRoot,
		gitlabPackageBaseURL:           strings.TrimRight(strings.TrimSpace(cfg.GitLabPackageBaseURL), "/"),
		gitlabCredential:               gitlabCredential,
		gitlabAuthConfigured:           gitlabAuthConfigured,
		gitlabAuthMode:                 gitlabAuthMode,
		gitlabAuthUsername:             gitlabAuthUsername,
		gitlabLegacyTokenConfigured:    legacyTokenConfigured,
		gitlabLegacyTokenPolicy:        legacyTokenPolicy,
		gitlabAllowedProjects:          append([]string(nil), cfg.GitLabPackageAllowedProjects...),
		gitlabRequireSHA256:            cfg.GitLabPackageRequireSHA256,
		gitlabMaxBytes:                 cfg.GitLabPackageMaxBytes,
		gitlabProviderID:               strings.TrimSpace(cfg.GitLabProviderID),
		gitlabProviderName:             strings.TrimSpace(cfg.GitLabProviderName),
		gitlabRegistryUsername:         strings.TrimSpace(cfg.GitLabRegistryUsername),
		gitlabRegistryScheme:           strings.TrimSpace(cfg.GitLabRegistryScheme),
		gitlabRegistryMaxBytes:         cfg.GitLabRegistryMaxBytes,
		gitlabRegistryAllowedPlatforms: append([]string(nil), cfg.GitLabRegistryAllowedPlatforms...),
		gitlabReadinessProject:         strings.TrimSpace(cfg.GitLabReadinessProject),
		gitlabReadinessCacheTTL:        cfg.GitLabReadinessCacheTTL,
		auditArchiveRetentionMode:      strings.ToUpper(strings.TrimSpace(cfg.AuditArchiveRetentionMode)),
		auditArchiveRetentionDays:      cfg.AuditArchiveRetentionDays,
		auditArchiveLegalHold:          cfg.AuditArchiveLegalHold,
		disableAutoCreateBucket:        cfg.S3DisableAutoCreateBucket,
	}
	store.gitlabResilience = newGitLabResilience(http.DefaultTransport, gitLabResilienceConfig{
		MaxConcurrent: cfg.GitLabMaxConcurrentRequests, RequestsPerSecond: cfg.GitLabRequestsPerSecond,
		MaxAttempts: cfg.GitLabRetryMaxAttempts, FailureThreshold: cfg.GitLabCircuitFailureThreshold,
		OpenDuration: cfg.GitLabCircuitOpenDuration,
	})
	store.gitlabCatalogCache = newGitLabCatalogCache(cfg.GitLabCatalogCacheTTL)
	store.httpClient = &http.Client{Timeout: cfg.GitLabPackageTimeout, Transport: store.gitlabResilience}
	store.registryClient = &http.Client{Timeout: cfg.GitLabPackageTimeout, Transport: store.gitlabResilience}
	store.httpClient.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if !sameURLOrigin(request.URL.String(), store.gitlabPackageBaseURL) {
			return fmt.Errorf("gitlab redirect changed origin")
		}
		if len(via) >= 10 {
			return fmt.Errorf("too many gitlab redirects")
		}
		return nil
	}
	store.registryClient.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) == 0 || !sameURLOrigin(request.URL.String(), via[0].URL.String()) {
			return fmt.Errorf("registry redirect changed origin")
		}
		if len(via) >= 10 {
			return fmt.Errorf("too many registry redirects")
		}
		return nil
	}
	if store.gitlabMaxBytes <= 0 {
		store.gitlabMaxBytes = 1 << 30
	}
	if store.gitlabRegistryMaxBytes <= 0 {
		store.gitlabRegistryMaxBytes = 8 << 30
	}
	if store.gitlabReadinessCacheTTL <= 0 {
		store.gitlabReadinessCacheTTL = 30 * time.Second
	}
	if store.gitlabRegistryUsername == "" {
		store.gitlabRegistryUsername = store.gitlabAuthUsername
		if store.gitlabRegistryUsername == "" {
			store.gitlabRegistryUsername = "oauth2"
		}
	}
	if store.gitlabProviderName == "" {
		store.gitlabProviderName = store.gitlabProviderID
	}
	if len(store.gitlabRegistryAllowedPlatforms) == 0 {
		store.gitlabRegistryAllowedPlatforms = []string{"linux/amd64", "linux/arm64"}
	}
	if store.gitlabProviderID == "" {
		store.gitlabProviderID = "default"
	}
	if store.httpClient.Timeout <= 0 {
		store.httpClient.Timeout = 30 * time.Second
	}
	bindings, err := loadComponentSourceBindings(cfg.ComponentSourceBindingsFile)
	if err != nil {
		return nil, err
	}
	store.componentSourceBindings = bindings
	if store.backend == "s3" {
		endpoint, secure, err := normalizeS3Endpoint(cfg.EffectiveS3Endpoint(), cfg.EffectiveS3UseSSL())
		if err != nil {
			return nil, err
		}
		accessKey, secretKey := cfg.EffectiveS3AccessKey(), cfg.EffectiveS3SecretKey()
		var providerCredentials *credentials.Credentials
		switch {
		case cfg.S3AccessKeySecretRef != "" || cfg.S3SecretKeySecretRef != "" || cfg.S3SessionTokenSecretRef != "":
			if cfg.S3UseIAM || accessKey != "" || secretKey != "" {
				return nil, fmt.Errorf("S3 credential modes are mutually exclusive")
			}
			providerCredentials, err = newS3ReferenceCredentials(credentialResolver, cfg.S3AccessKeySecretRef, cfg.S3SecretKeySecretRef, cfg.S3SessionTokenSecretRef)
			if err != nil {
				return nil, err
			}
		case accessKey != "" || secretKey != "":
			if accessKey == "" || secretKey == "" {
				return nil, fmt.Errorf("ARTIFACT_STORE=s3 requires both S3_ACCESS_KEY and S3_SECRET_KEY when static credentials are used")
			}
			providerCredentials = credentials.NewStaticV4(accessKey, secretKey, cfg.S3SessionToken)
		case cfg.S3UseIAM:
			providerCredentials = credentials.NewIAM("")
		default:
			return nil, fmt.Errorf("ARTIFACT_STORE=s3 requires S3_ACCESS_KEY/S3_SECRET_KEY or S3_USE_IAM=true")
		}
		lookup := minio.BucketLookupAuto
		if cfg.S3ForcePathStyle {
			lookup = minio.BucketLookupPath
		}
		client, err := minio.New(endpoint, &minio.Options{
			Creds:        providerCredentials,
			Secure:       secure,
			Region:       strings.TrimSpace(cfg.S3Region),
			BucketLookup: lookup,
		})
		if err != nil {
			return nil, err
		}
		store.minioClient = client
		if err := store.ensureBucket(context.Background()); err != nil {
			return nil, err
		}
		if store.auditArchiveRetentionModeValue() != "" || store.auditArchiveLegalHold {
			if err := store.verifyBucketObjectLock(context.Background()); err != nil {
				return nil, err
			}
		}
	}
	if store.backend == "astrum" {
		if store.auditArchiveRetentionMode != "" || store.auditArchiveRetentionDays != 0 || store.auditArchiveLegalHold {
			return nil, fmt.Errorf("Astrum does not support archive Object Lock or WORM")
		}
		store.astrum, err = newAstrumStore(cfg.Astrum, credentialResolver)
		if err != nil {
			return nil, err
		}
	}
	input, err := newComponentInputStore(cfg, credentialResolver)
	if err != nil {
		return nil, err
	}
	store.componentInput = input
	budget, err := newS3InputBudget(cfg.ComponentInputS3)
	if err != nil {
		return nil, err
	}
	store.attachInputBudget(budget)
	return store, nil
}

func (s *Store) ResolveArtifactSource(source domain.ComponentSource, version string) (domain.ArtifactResolution, bool, error) {
	if source.Kind == "managed" {
		sourceRef := strings.TrimSpace(source.SourceRef)
		if sourceRef == "" {
			return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_REQUIRED_FIELD", "managed component source requires sourceRef").WithField("sourceRef")
		}
		bound, ok := s.componentSourceBindings[sourceRef]
		if !ok {
			return domain.ArtifactResolution{}, true, apperr.Business("COMPONENT_SOURCE_BINDING_NOT_FOUND", fmt.Sprintf("component source binding %q is not configured", sourceRef))
		}
		bound = resolveComponentSourceTemplates(bound, version)
		resolution, handled, err := s.ResolveArtifactSource(bound, version)
		if err != nil {
			return domain.ArtifactResolution{}, true, err
		}
		if !handled {
			return domain.ArtifactResolution{}, true, apperr.Validation("COMPONENT_SOURCE_BINDING_UNSUPPORTED", fmt.Sprintf("component source binding %q uses unsupported kind %q", sourceRef, bound.Kind)).WithField("sourceRef")
		}
		resolution.Source = &bound
		return resolution, true, nil
	}
	if source.Kind == "gitlab-package" {
		return s.resolveFirstClassGitLabPackage(source, version)
	}
	if source.Kind == "gitlab-job-artifact" {
		return s.resolveGitLabJobArtifact(source)
	}
	if source.Kind == "gitlab-container-image" {
		return s.resolveGitLabContainerImage(source)
	}
	if source.Kind != "" && source.Kind != "artifact-repository" {
		return domain.ArtifactResolution{}, false, nil
	}
	objectPath, err := cleanArtifactPath(strings.ReplaceAll(source.Path, "{{version}}", version))
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	repository := source.Repository
	if repository == "" {
		repository = "s3"
	}
	if isGitLabRepository(repository) {
		if s.gitlabPackageBaseURL == "" {
			return domain.ArtifactResolution{}, false, nil
		}
		return s.resolveGitLabPackage(repository, objectPath, s.gitlabProviderID)
	}
	if s.componentInput != nil {
		if s.componentInput.backend != "s3" {
			return domain.ArtifactResolution{}, true, fmt.Errorf("Astrum inputs require a verified component version")
		}
		if repository != "s3" && repository != "minio" && repository != s.componentInput.bucket {
			return domain.ArtifactResolution{}, true, fmt.Errorf("component input S3 bucket is not allowed")
		}
		return s.componentInput.resolveMinIOArtifact(s.componentInput.bucket, objectPath)
	}
	if s.artifactRoot != "" {
		return s.resolveLocalArtifact(repository, objectPath)
	}
	if s.minioClient != nil {
		return s.resolveMinIOArtifact(repository, objectPath)
	}
	return domain.ArtifactResolution{}, false, nil
}

func loadComponentSourceBindings(file string) (map[string]domain.ComponentSource, error) {
	bindings := map[string]domain.ComponentSource{}
	file = strings.TrimSpace(file)
	if file == "" {
		return bindings, nil
	}
	payload, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("component source bindings file does not exist: %s", file)
	}
	if err != nil {
		return nil, fmt.Errorf("read component source bindings: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bindings); err != nil {
		return nil, fmt.Errorf("parse component source bindings: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("parse component source bindings: trailing JSON data")
	}
	for sourceRef, source := range bindings {
		if strings.TrimSpace(sourceRef) == "" {
			return nil, fmt.Errorf("component source binding has an empty sourceRef")
		}
		if source.Kind != "artifact-repository" && source.Kind != "gitlab-package" && source.Kind != "gitlab-job-artifact" && source.Kind != "gitlab-container-image" {
			return nil, fmt.Errorf("component source binding %q must use a supported concrete source kind", sourceRef)
		}
		if err := validateComponentSourceBinding(source); err != nil {
			return nil, fmt.Errorf("component source binding %q is invalid: %w", sourceRef, err)
		}
	}
	return bindings, nil
}

func validateComponentSourceBinding(source domain.ComponentSource) error {
	switch source.Kind {
	case "artifact-repository":
		if strings.TrimSpace(source.Path) == "" {
			return fmt.Errorf("artifact-repository requires path")
		}
	case "gitlab-package":
		if strings.TrimSpace(source.ProviderID) == "" || strings.TrimSpace(source.Project) == "" || strings.TrimSpace(source.PackageName) == "" || strings.TrimSpace(source.File) == "" {
			return fmt.Errorf("gitlab-package requires providerId, project, packageName, and file")
		}
		if hasWildcard(source.File) {
			return fmt.Errorf("gitlab-package requires an exact file")
		}
	case "gitlab-job-artifact":
		if strings.TrimSpace(source.ProviderID) == "" || strings.TrimSpace(source.Project) == "" || strings.TrimSpace(source.CommitSHA) == "" || source.PipelineID <= 0 || source.JobID <= 0 || strings.TrimSpace(source.ArtifactPath) == "" {
			return fmt.Errorf("gitlab-job-artifact requires providerId, project, commitSha, pipelineId, jobId, and artifactPath")
		}
		if hasWildcard(source.ArtifactPath) {
			return fmt.Errorf("gitlab-job-artifact requires an exact artifactPath")
		}
	case "gitlab-container-image":
		if strings.TrimSpace(source.ProviderID) == "" || strings.TrimSpace(source.Project) == "" || source.RegistryRepositoryID <= 0 || strings.TrimSpace(source.ImageRepository) == "" || (strings.TrimSpace(source.Tag) == "" && strings.TrimSpace(source.Digest) == "") || strings.TrimSpace(source.Platform) == "" || strings.TrimSpace(source.DeliveryMode) == "" {
			return fmt.Errorf("gitlab-container-image requires providerId, project, registryRepositoryId, imageRepository, tag or digest, platform, and deliveryMode")
		}
	}
	return nil
}

func resolveComponentSourceTemplates(source domain.ComponentSource, version string) domain.ComponentSource {
	replace := func(value string) string { return strings.ReplaceAll(value, "{{version}}", version) }
	source.Path = replace(source.Path)
	source.PackageVersion = replace(source.PackageVersion)
	source.File = replace(source.File)
	source.ArtifactPath = replace(source.ArtifactPath)
	source.Tag = replace(source.Tag)
	return source
}

func (s *Store) resolveGitLabJobArtifact(source domain.ComponentSource) (domain.ArtifactResolution, bool, error) {
	if s.gitlabPackageBaseURL == "" {
		return domain.ArtifactResolution{}, false, nil
	}
	providerID := strings.TrimSpace(source.ProviderID)
	if providerID == "" {
		providerID = s.gitlabProviderID
	}
	if err := s.validateGitLabProvider(providerID); err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	project := strings.TrimSpace(source.Project)
	commitSHA := strings.TrimSpace(source.CommitSHA)
	artifactPath, err := cleanArtifactPath(source.ArtifactPath)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	if artifactPath != strings.TrimSpace(source.ArtifactPath) {
		return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", "gitlab-job-artifact artifactPath must be an exact normalized archive path").WithField("artifactPath")
	}
	if project == "" || commitSHA == "" || source.PipelineID <= 0 || source.JobID <= 0 || artifactPath == "" {
		return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", "gitlab-job-artifact requires project, commitSha, pipelineId, jobId, and artifactPath")
	}
	if hasWildcard(artifactPath) {
		return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", "gitlab-job-artifact requires an exact artifactPath").WithField("artifactPath")
	}
	projectMetadata, err := s.allowedGitLabProject(providerID, project)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	projectID := projectMetadata.ID
	pipeline, err := s.gitLabPipeline(projectID, source.PipelineID)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	if pipeline.Status != "success" {
		return domain.ArtifactResolution{}, true, apperr.Business("GITLAB_PIPELINE_NOT_SUCCESSFUL", "GitLab pipeline must be successful before its artifact can be used")
	}
	if !strings.EqualFold(pipeline.SHA, commitSHA) {
		return domain.ArtifactResolution{}, true, apperr.Business("GITLAB_PIPELINE_COMMIT_MISMATCH", "GitLab pipeline commit does not match the selected commit")
	}
	if ref := strings.TrimSpace(source.Ref); ref != "" && pipeline.Ref != ref {
		return domain.ArtifactResolution{}, true, apperr.Business("GITLAB_PIPELINE_REF_MISMATCH", "GitLab pipeline ref does not match the selected ref")
	}
	job, err := s.gitLabJob(projectID, source.JobID)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	if err := validateGitLabJobArtifact(job, source.PipelineID, commitSHA, time.Now().UTC()); err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	expiresAt, err := parseGitLabTime(job.Expires)
	if err != nil {
		return domain.ArtifactResolution{}, true, apperr.Dependency("GITLAB_API_FAILED", "GitLab job returned an invalid artifact expiry time", err)
	}
	downloadURL := s.gitLabJobArtifactDownloadURL(projectID, source.JobID, artifactPath)
	digest, err := s.hashGitLabJobArtifact(downloadURL)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	identity := &domain.ComponentSourceIdentity{
		ProviderID: providerID, ProjectID: strconv.FormatInt(projectID, 10), CommitSHA: pipeline.SHA,
		ProjectPath: projectMetadata.PathWithNamespace,
		PipelineID:  source.PipelineID, JobID: source.JobID, File: artifactPath, ArtifactPath: artifactPath,
		ExpiresAt: expiresAt, ResolvedAt: time.Now().UTC(),
	}
	return domain.ArtifactResolution{URI: downloadURL, SHA256: digest, SourceIdentity: identity}, true, nil
}

func (s *Store) gitLabJobArtifactDownloadURL(projectID int64, jobID int64, artifactPath string) string {
	parts := strings.Split(strings.TrimSpace(artifactPath), "/")
	return s.gitlabPackageBaseURL + "/api/v4/projects/" + strconv.FormatInt(projectID, 10) +
		"/jobs/" + strconv.FormatInt(jobID, 10) + "/artifacts/" + escapePathParts(parts)
}

func (s *Store) resolveFirstClassGitLabPackage(source domain.ComponentSource, version string) (domain.ArtifactResolution, bool, error) {
	if s.gitlabPackageBaseURL == "" {
		return domain.ArtifactResolution{}, false, nil
	}
	providerID := strings.TrimSpace(source.ProviderID)
	if providerID == "" {
		providerID = s.gitlabProviderID
	}
	if providerID != s.gitlabProviderID {
		return domain.ArtifactResolution{}, true, fmt.Errorf("gitlab provider is not configured: %s", providerID)
	}
	project := strings.TrimSpace(source.Project)
	packageName := strings.TrimSpace(source.PackageName)
	packageVersion := strings.TrimSpace(strings.ReplaceAll(source.PackageVersion, "{{version}}", version))
	file := strings.TrimSpace(strings.ReplaceAll(source.File, "{{version}}", version))
	if packageVersion == "" {
		packageVersion = version
	}
	if project == "" || packageName == "" || packageVersion == "" || file == "" {
		return domain.ArtifactResolution{}, true, fmt.Errorf("gitlab-package requires project, packageName, packageVersion, and file")
	}
	objectPath, err := cleanArtifactPath(strings.Join([]string{packageName, packageVersion, file}, "/"))
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	projectMetadata, err := s.allowedGitLabProject(providerID, project)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	resolution, handled, err := s.resolveGitLabPackage("gitlab:"+strconv.FormatInt(projectMetadata.ID, 10), objectPath, providerID)
	if resolution.SourceIdentity != nil {
		resolution.SourceIdentity.ProjectID = strconv.FormatInt(projectMetadata.ID, 10)
		resolution.SourceIdentity.ProjectPath = projectMetadata.PathWithNamespace
	}
	return resolution, handled, err
}

func (s *Store) resolveGitLabPackage(repository string, objectPath string, providerID string) (domain.ArtifactResolution, bool, error) {
	if hasWildcard(objectPath) {
		return domain.ArtifactResolution{}, true, fmt.Errorf("gitlab package resolver requires exact file path: %s", objectPath)
	}
	coordinates, err := parseGitLabPackageCoordinates(repository, objectPath)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	if !gitLabProjectAllowed(coordinates.project, s.gitlabAllowedProjects) {
		return domain.ArtifactResolution{}, true, fmt.Errorf("gitlab project is not allowed: %s", coordinates.project)
	}
	downloadURL := s.gitlabPackageDownloadURL(coordinates)
	digest, err := s.hashGitLabPackage(downloadURL)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	if s.gitlabRequireSHA256 {
		expected, err := s.readGitLabSHA256(downloadURL + ".sha256")
		if err != nil {
			return domain.ArtifactResolution{}, true, err
		}
		if expected != digest {
			return domain.ArtifactResolution{}, true, fmt.Errorf("gitlab package sha256 mismatch: expected %s, got %s", expected, digest)
		}
	}
	return domain.ArtifactResolution{
		URI:            downloadURL,
		SHA256:         digest,
		SourceIdentity: gitLabPackageSourceIdentity(providerID, coordinates),
	}, true, nil
}

func gitLabPackageSourceIdentity(providerID string, coordinates gitLabPackageCoordinates) *domain.ComponentSourceIdentity {
	identity := &domain.ComponentSourceIdentity{
		ProviderID:     providerID,
		PackageName:    coordinates.packageName,
		PackageVersion: coordinates.packageVersion,
		File:           strings.Join(coordinates.fileParts, "/"),
		ResolvedAt:     time.Now().UTC(),
	}
	project := strings.TrimSpace(coordinates.project)
	if decoded, err := url.PathUnescape(project); err == nil {
		project = decoded
	}
	if _, err := strconv.ParseInt(project, 10, 64); err == nil {
		identity.ProjectID = project
	} else {
		identity.ProjectPath = project
	}
	return identity
}

func (s *Store) newGitLabRequest(downloadURL string) (*http.Request, error) {
	request, err := http.NewRequest(http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, err
	}
	if err := s.applyGitLabAPIAuth(request); err != nil {
		return nil, err
	}
	return request, nil
}

func (s *Store) hashGitLabPackage(downloadURL string) (string, error) {
	request, err := s.newGitLabRequest(downloadURL)
	if err != nil {
		return "", err
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return "", gitLabDependencyError("GITLAB_API_FAILED", "GitLab package download failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("gitlab package download failed: %d", response.StatusCode)
	}
	if response.ContentLength > s.gitlabMaxBytes {
		return "", fmt.Errorf("gitlab package exceeds maximum size of %d bytes", s.gitlabMaxBytes)
	}
	hash := sha256.New()
	written, err := io.Copy(hash, io.LimitReader(response.Body, s.gitlabMaxBytes+1))
	if err != nil {
		return "", err
	}
	if written > s.gitlabMaxBytes {
		return "", fmt.Errorf("gitlab package exceeds maximum size of %d bytes", s.gitlabMaxBytes)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (s *Store) hashGitLabJobArtifact(downloadURL string) (string, error) {
	request, err := s.newGitLabRequest(downloadURL)
	if err != nil {
		return "", err
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return "", gitLabDependencyError("GITLAB_API_FAILED", "GitLab job artifact download failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone {
		return "", apperr.Business("GITLAB_JOB_ARTIFACT_EXPIRED", "GitLab job artifact file is missing, expired, or erased")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", apperr.Dependency("GITLAB_API_FAILED", fmt.Sprintf("GitLab job artifact download returned HTTP %d", response.StatusCode), nil)
	}
	if response.ContentLength > s.gitlabMaxBytes {
		return "", apperr.Business("GITLAB_JOB_ARTIFACT_TOO_LARGE", fmt.Sprintf("GitLab job artifact file exceeds maximum size of %d bytes", s.gitlabMaxBytes))
	}
	hash := sha256.New()
	written, err := io.Copy(hash, io.LimitReader(response.Body, s.gitlabMaxBytes+1))
	if err != nil {
		return "", err
	}
	if written > s.gitlabMaxBytes {
		return "", apperr.Business("GITLAB_JOB_ARTIFACT_TOO_LARGE", fmt.Sprintf("GitLab job artifact file exceeds maximum size of %d bytes", s.gitlabMaxBytes))
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (s *Store) ServeResolvedComponent(w http.ResponseWriter, r *http.Request, component domain.ResolvedComponent) error {
	if isS3URI(component.URI) {
		return s.serveS3Component(w, r, component)
	}
	if component.SourceIdentity == nil || component.SourceIdentity.ProviderID != s.gitlabProviderID {
		return fmt.Errorf("component is not owned by the configured GitLab provider")
	}
	if component.SourceIdentity.ExpiresAt != nil && !component.SourceIdentity.ExpiresAt.After(time.Now().UTC()) {
		return fmt.Errorf("locked GitLab component has expired")
	}
	if component.Source.Kind == "gitlab-container-image" {
		return s.serveGitLabContainerImage(w, r, component)
	}
	if strings.TrimSpace(component.SHA256) == "" || !sameURLOrigin(component.URI, s.gitlabPackageBaseURL) {
		return fmt.Errorf("component does not have a valid locked GitLab source")
	}
	request, err := s.newGitLabRequest(component.URI)
	if err != nil {
		return err
	}
	request = request.WithContext(r.Context())
	response, err := s.httpClient.Do(request)
	if err != nil {
		return gitLabDependencyError("GITLAB_API_FAILED", "GitLab component download failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("gitlab component download failed: %d", response.StatusCode)
	}
	if response.ContentLength > s.gitlabMaxBytes {
		return fmt.Errorf("gitlab component exceeds maximum size of %d bytes", s.gitlabMaxBytes)
	}
	temporary, err := os.CreateTemp(s.dataDir, "gitlab-component-*")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	defer temporary.Close()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(temporary, hash), io.LimitReader(response.Body, s.gitlabMaxBytes+1))
	if err != nil {
		return err
	}
	if written > s.gitlabMaxBytes {
		return fmt.Errorf("gitlab component exceeds maximum size of %d bytes", s.gitlabMaxBytes)
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(digest, component.SHA256) {
		return fmt.Errorf("gitlab component sha256 mismatch")
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		return err
	}
	fileName := pathpkg.Base(strings.TrimSpace(component.SourceIdentity.File))
	if fileName == "." || fileName == "/" || fileName == "" {
		fileName = component.ID + ".artifact"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", strings.ReplaceAll(fileName, `"`, "")))
	http.ServeContent(w, r, fileName, time.Time{}, temporary)
	return nil
}

func (s *Store) serveS3Component(w http.ResponseWriter, r *http.Request, component domain.ResolvedComponent) error {
	if component.SourceIdentity != nil && component.SourceIdentity.S3ProviderID != "" {
		active := s
		if s.componentInput != nil {
			active = s.componentInput
		}
		if active.minioClient == nil || component.SourceIdentity.S3ProviderID != active.uploadProviderID() {
			return fmt.Errorf("locked S3 input provider unavailable")
		}
	}
	if s.componentInput != nil {
		bucket, _, err := parseS3URI(component.URI)
		if err != nil || bucket != s.componentInput.bucket {
			return fmt.Errorf("component input S3 bucket is not allowed")
		}
		return s.componentInput.serveS3Component(w, r, component)
	}
	if s.backend != "s3" || s.minioClient == nil {
		return fmt.Errorf("S3 component store is not configured")
	}
	if strings.TrimSpace(component.SHA256) == "" {
		return fmt.Errorf("S3 component does not have a locked sha256")
	}
	bucket, objectName, err := parseS3URI(component.URI)
	if err != nil {
		return err
	}
	if s.allowedPrefix != "" && !withinStoragePrefix(objectName, s.allowedPrefix) {
		return storagePathError()
	}
	if s.inputBudget != nil {
		// Reserve worst-case temporary bytes before creating a file. This is
		// intentionally conservative and independent of untrusted Content-Length.
		release, err := s.inputBudget.acquire(s.inputMaxBytes() + 1)
		if err != nil {
			return err
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.inputTimeout())
	defer cancel()
	versionID := ""
	if component.SourceIdentity != nil {
		versionID = component.SourceIdentity.S3VersionID
	}
	object, err := s.minioClient.GetObject(ctx, bucket, objectName, minio.GetObjectOptions{VersionID: versionID})
	if err != nil {
		return err
	}
	defer object.Close()
	temporary, err := os.CreateTemp(s.dataDir, "s3-component-*")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	defer temporary.Close()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(temporary, hash), io.LimitReader(object, s.inputMaxBytes()+1))
	if err != nil {
		return err
	}
	if written > s.inputMaxBytes() {
		return fmt.Errorf("S3 component exceeds maximum size of %d bytes", s.inputMaxBytes())
	}
	if digest := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(digest, component.SHA256) {
		return fmt.Errorf("S3 component sha256 mismatch")
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		return err
	}
	fileName := pathpkg.Base(objectName)
	if fileName == "." || fileName == "/" || fileName == "" {
		fileName = component.ID + ".artifact"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", strings.ReplaceAll(fileName, `"`, "")))
	http.ServeContent(w, r, fileName, time.Time{}, temporary)
	return nil
}

func (s *Store) readGitLabSHA256(sidecarURL string) (string, error) {
	request, err := s.newGitLabRequest(sidecarURL)
	if err != nil {
		return "", err
	}
	response, err := s.httpClient.Do(request)
	if err != nil {
		return "", gitLabDependencyError("GITLAB_API_FAILED", "GitLab package checksum download failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("gitlab package sha256 sidecar download failed: %d", response.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, 16*1024+1))
	if err != nil {
		return "", err
	}
	if len(payload) > 16*1024 {
		return "", fmt.Errorf("gitlab package sha256 sidecar exceeds maximum size")
	}
	digest := parseSHA256Sidecar(string(payload))
	if digest == "" {
		return "", fmt.Errorf("gitlab package sha256 sidecar is invalid")
	}
	return digest, nil
}

type gitLabPackageCoordinates struct {
	project        string
	packageName    string
	packageVersion string
	fileParts      []string
}

func parseGitLabPackageCoordinates(repository string, objectPath string) (gitLabPackageCoordinates, error) {
	project := ""
	if _, value, ok := strings.Cut(repository, ":"); ok {
		project = strings.TrimSpace(value)
	}
	parts := strings.Split(objectPath, "/")
	var packageName string
	var packageVersion string
	var fileParts []string
	switch {
	case project != "":
		if len(parts) < 3 {
			return gitLabPackageCoordinates{}, fmt.Errorf("gitlab path requires package/version/file when repository contains project: %s", objectPath)
		}
		packageName, packageVersion, fileParts = parts[0], parts[1], parts[2:]
	case len(parts) >= 7 && parts[0] == "projects" && parts[2] == "packages" && parts[3] == "generic":
		project, packageName, packageVersion, fileParts = parts[1], parts[4], parts[5], parts[6:]
	case len(parts) >= 6 && parts[1] == "packages" && parts[2] == "generic":
		project, packageName, packageVersion, fileParts = parts[0], parts[3], parts[4], parts[5:]
	case len(parts) >= 4:
		project, packageName, packageVersion, fileParts = parts[0], parts[1], parts[2], parts[3:]
	default:
		return gitLabPackageCoordinates{}, fmt.Errorf("gitlab path requires project/package/version/file: %s", objectPath)
	}
	if project == "" || packageName == "" || packageVersion == "" || len(fileParts) == 0 {
		return gitLabPackageCoordinates{}, fmt.Errorf("gitlab path requires project/package/version/file: %s", objectPath)
	}
	return gitLabPackageCoordinates{project: project, packageName: packageName, packageVersion: packageVersion, fileParts: fileParts}, nil
}

func (s *Store) gitlabPackageDownloadURL(coordinates gitLabPackageCoordinates) string {
	return strings.TrimRight(s.gitlabPackageBaseURL, "/") +
		"/api/v4/projects/" + gitlabProjectPath(coordinates.project) +
		"/packages/generic/" + pathEscape(coordinates.packageName) +
		"/" + pathEscape(coordinates.packageVersion) +
		"/" + escapePathParts(coordinates.fileParts)
}

func gitLabProjectAllowed(project string, allowedProjects []string) bool {
	if len(allowedProjects) == 0 {
		return true
	}
	normalizedProject, err := url.PathUnescape(strings.TrimSpace(project))
	if err != nil {
		normalizedProject = strings.TrimSpace(project)
	}
	for _, allowed := range allowedProjects {
		allowed = strings.TrimSpace(allowed)
		if decoded, err := url.PathUnescape(allowed); err == nil {
			allowed = decoded
		}
		if strings.HasSuffix(allowed, "/*") {
			prefix := strings.TrimSuffix(allowed, "*")
			if strings.HasPrefix(normalizedProject, prefix) {
				return true
			}
			continue
		}
		if normalizedProject == allowed {
			return true
		}
	}
	return false
}

func (s *Store) SaveUpload(file multipart.File, header *multipart.FileHeader) (domain.UploadRecord, error) {
	if s.backend == "astrum" {
		return s.saveAstrumUpload(file, header)
	}
	if s.backend == "s3" {
		return s.saveMinIOUpload(file, header)
	}
	return s.saveLocalUpload(file, header)
}

func (s *Store) SaveAuditArchive(digest string, payload []byte, policy domain.AuditArchiveStoragePolicy) (string, error) {
	return s.saveArchive(digest, payload, policy, "audit", "audit-archives", auditArchiveObjectName, s.AuditArchiveURI, "local-audit-archive")
}

func (s *Store) SaveReleaseEvidenceArchive(digest string, payload []byte, policy domain.AuditArchiveStoragePolicy) (string, error) {
	return s.saveArchive(digest, payload, policy, "release-evidence", "release-evidence", releaseEvidenceArchiveObjectName, s.ReleaseEvidenceArchiveURI, "local-release-evidence")
}

func (s *Store) saveArchive(
	digest string,
	payload []byte,
	policy domain.AuditArchiveStoragePolicy,
	kind string,
	localDirName string,
	objectNameFor func(string) string,
	uriFor func(string) (string, error),
	localScheme string,
) (string, error) {
	if s.backend == "astrum" {
		return "", fmt.Errorf("Astrum raw storage is not an archive retention backend")
	}
	uri, err := uriFor(digest)
	if err != nil {
		return "", err
	}
	digest = strings.TrimSpace(strings.ToLower(digest))
	if s.backend == "s3" {
		objectName := objectNameFor(digest)
		if _, err := s.minioClient.StatObject(context.Background(), s.bucket, objectName, minio.StatObjectOptions{}); err == nil {
			return uri, nil
		}
		_, err := s.minioClient.PutObject(
			context.Background(),
			s.bucket,
			objectName,
			bytes.NewReader(payload),
			int64(len(payload)),
			s.archivePutOptions(digest, kind, policy),
		)
		if err != nil {
			return "", err
		}
		return uri, nil
	}
	dir := filepath.Join(s.dataDir, localDirName, "sha256")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(dir, digest+".json")
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return localScheme + "://sha256/" + digest + ".json", nil
		}
		return "", err
	}
	if _, err := file.Write(payload); err != nil {
		_ = file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	return localScheme + "://sha256/" + digest + ".json", nil
}

func (s *Store) AuditArchiveStoragePolicy(now time.Time) domain.AuditArchiveStoragePolicy {
	if s.backend != "s3" {
		return domain.AuditArchiveStoragePolicy{}
	}
	policy := domain.AuditArchiveStoragePolicy{}
	if retentionMode := s.auditArchiveRetentionModeValue(); retentionMode != "" && s.auditArchiveRetentionDays > 0 {
		retainUntil := now.Add(time.Duration(s.auditArchiveRetentionDays) * 24 * time.Hour).UTC()
		policy.RetentionMode = string(retentionMode)
		policy.RetainUntil = &retainUntil
	}
	if s.auditArchiveLegalHold {
		policy.LegalHold = string(minio.LegalHoldEnabled)
	}
	return policy
}

func (s *Store) auditArchivePutOptions(digest string, policy domain.AuditArchiveStoragePolicy) minio.PutObjectOptions {
	return s.archivePutOptions(digest, "audit", policy)
}

func (s *Store) archivePutOptions(digest string, kind string, policy domain.AuditArchiveStoragePolicy) minio.PutObjectOptions {
	options := minio.PutObjectOptions{
		ContentType:  "application/json",
		UserMetadata: map[string]string{"sha256": digest, "archive-kind": kind},
	}
	if mode := minio.RetentionMode(policy.RetentionMode); mode.IsValid() && policy.RetainUntil != nil {
		options.Mode = mode
		options.RetainUntilDate = *policy.RetainUntil
	}
	if policy.LegalHold == string(minio.LegalHoldEnabled) {
		options.LegalHold = minio.LegalHoldEnabled
	}
	return options
}

func (s *Store) auditArchiveRetentionModeValue() minio.RetentionMode {
	switch s.auditArchiveRetentionMode {
	case "GOVERNANCE":
		return minio.Governance
	case "COMPLIANCE":
		return minio.Compliance
	default:
		return ""
	}
}

func (s *Store) AuditArchiveURI(digest string) (string, error) {
	if s.backend == "astrum" {
		return "", fmt.Errorf("Astrum raw storage does not support audit archive retention")
	}
	digest = strings.TrimSpace(strings.ToLower(digest))
	if len(digest) != 64 {
		return "", fmt.Errorf("invalid audit archive digest: %s", digest)
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", fmt.Errorf("invalid audit archive digest: %s", digest)
	}
	if s.backend == "s3" {
		return fmt.Sprintf("s3://%s/%s", s.bucket, auditArchiveObjectName(digest)), nil
	}
	return "local-audit-archive://sha256/" + digest + ".json", nil
}

func (s *Store) ReleaseEvidenceArchiveURI(digest string) (string, error) {
	if s.backend == "astrum" {
		return "", fmt.Errorf("Astrum raw storage does not support release evidence archive retention")
	}
	digest = strings.TrimSpace(strings.ToLower(digest))
	if len(digest) != 64 {
		return "", fmt.Errorf("invalid release evidence archive digest: %s", digest)
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", fmt.Errorf("invalid release evidence archive digest: %s", digest)
	}
	if s.backend == "s3" {
		return fmt.Sprintf("s3://%s/%s", s.bucket, releaseEvidenceArchiveObjectName(digest)), nil
	}
	return "local-release-evidence://sha256/" + digest + ".json", nil
}

func (s *Store) DeleteUpload(id string) error {
	if s.backend == "astrum" {
		return s.deleteAstrumUploadID(id)
	}
	if s.backend == "s3" {
		prefix := "uploads/" + id + "/"
		objects := s.minioClient.ListObjects(context.Background(), s.bucket, minio.ListObjectsOptions{Prefix: prefix})
		for item := range objects {
			if item.Err != nil {
				return item.Err
			}
			if err := s.minioClient.RemoveObject(context.Background(), s.bucket, item.Key, minio.RemoveObjectOptions{}); err != nil {
				return err
			}
		}
		return nil
	}
	return os.RemoveAll(filepath.Join(s.dataDir, "uploads", id))
}

func (s *Store) ReadUpload(id string) ([]byte, error) {
	if s.backend == "astrum" {
		return s.readAstrumUploadID(id)
	}
	if s.backend == "s3" {
		prefix := "uploads/" + id + "/"
		for item := range s.minioClient.ListObjects(context.Background(), s.bucket, minio.ListObjectsOptions{Prefix: prefix}) {
			if item.Err != nil {
				return nil, item.Err
			}
			object, err := s.minioClient.GetObject(context.Background(), s.bucket, item.Key, minio.GetObjectOptions{})
			if err != nil {
				return nil, err
			}
			defer object.Close()
			return io.ReadAll(object)
		}
		return nil, os.ErrNotExist
	}
	file, _, err := s.UploadPath(id)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

func (s *Store) ServeUpload(w http.ResponseWriter, r *http.Request, id string) error {
	if s.backend == "astrum" {
		return s.serveAstrumUploadID(w, r, id)
	}
	if s.backend == "s3" {
		return s.serveMinIOUpload(w, r, id)
	}
	file, name, err := s.UploadPath(id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	http.ServeFile(w, r, file)
	return nil
}

func (s *Store) saveLocalUpload(file multipart.File, header *multipart.FileHeader) (domain.UploadRecord, error) {
	id := randomID()
	dir := filepath.Join(s.dataDir, "uploads", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return domain.UploadRecord{}, err
	}
	target := filepath.Join(dir, filepath.Base(header.Filename))
	out, err := os.Create(target)
	if err != nil {
		return domain.UploadRecord{}, err
	}
	defer out.Close()

	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(out, hash), file)
	if err != nil {
		return domain.UploadRecord{}, err
	}

	return domain.UploadRecord{
		ID:             id,
		FileName:       filepath.Base(header.Filename),
		Location:       s.uploadLocation(id, filepath.Base(header.Filename), ""),
		URI:            fmt.Sprintf("local-upload://%s/%s", id, header.Filename),
		DownloadURL:    fmt.Sprintf("%s/api/uploads/%s/download", s.baseURL, id),
		SHA256:         hex.EncodeToString(hash.Sum(nil)),
		Size:           size,
		ContentType:    header.Header.Get("Content-Type"),
		DownloadPolicy: "platform",
		RetentionDays:  30,
		CreatedAt:      time.Now().UTC(),
	}, nil
}

func (s *Store) saveMinIOUpload(file multipart.File, header *multipart.FileHeader) (domain.UploadRecord, error) {
	id := randomID()
	filename := filepath.Base(header.Filename)
	tmp, err := os.CreateTemp("", "packaging-upload-*")
	if err != nil {
		return domain.UploadRecord{}, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, hash), file)
	if err != nil {
		return domain.UploadRecord{}, err
	}
	if _, err := tmp.Seek(0, 0); err != nil {
		return domain.UploadRecord{}, err
	}

	digest := hex.EncodeToString(hash.Sum(nil))
	objectName := minioObjectName(id, filename)
	if s.allowedPrefix != "" {
		objectName = s.allowedPrefix + "/" + objectName
	}
	info, err := s.minioClient.PutObject(
		context.Background(),
		s.bucket,
		objectName,
		tmp,
		size,
		minio.PutObjectOptions{
			ContentType:  header.Header.Get("Content-Type"),
			UserMetadata: map[string]string{"sha256": digest},
		},
	)
	if err != nil {
		return domain.UploadRecord{}, err
	}

	return domain.UploadRecord{
		ID:             id,
		FileName:       filename,
		Location:       s.uploadLocation(id, filename, info.VersionID),
		URI:            fmt.Sprintf("s3://%s/%s", s.bucket, objectName),
		DownloadURL:    fmt.Sprintf("%s/api/uploads/%s/download", s.baseURL, id),
		SHA256:         digest,
		Size:           size,
		ContentType:    header.Header.Get("Content-Type"),
		DownloadPolicy: "platform",
		RetentionDays:  30,
		CreatedAt:      time.Now().UTC(),
	}, nil
}

func (s *Store) serveMinIOUpload(w http.ResponseWriter, r *http.Request, id string) error {
	ctx := r.Context()
	prefix := "uploads/" + id + "/"
	for item := range s.minioClient.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: prefix}) {
		if item.Err != nil {
			return item.Err
		}
		object, err := s.minioClient.GetObject(ctx, s.bucket, item.Key, minio.GetObjectOptions{})
		if err != nil {
			return err
		}
		defer object.Close()
		name := filepath.Base(item.Key)
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
		w.Header().Set("Content-Type", "application/octet-stream")
		_, err = io.Copy(w, object)
		return err
	}
	return os.ErrNotExist
}

func (s *Store) UploadPath(id string) (string, string, error) {
	dir := filepath.Join(s.dataDir, "uploads", id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		return filepath.Join(dir, entry.Name()), entry.Name(), nil
	}
	return "", "", os.ErrNotExist
}

func (s *Store) resolveLocalArtifact(repository string, objectPath string) (domain.ArtifactResolution, bool, error) {
	pattern := filepath.Join(s.artifactRoot, filepath.FromSlash(objectPath))
	if !hasWildcard(objectPath) {
		info, err := os.Stat(pattern)
		if err != nil {
			return domain.ArtifactResolution{}, true, err
		}
		if info.IsDir() {
			return domain.ArtifactResolution{}, true, fmt.Errorf("artifact path is a directory: %s", objectPath)
		}
		sha, err := fileSHA256(pattern)
		if err != nil {
			return domain.ArtifactResolution{}, true, err
		}
		return domain.ArtifactResolution{URI: repositoryURI(repository, objectPath), SHA256: sha}, true, nil
	}

	matches, err := filepath.Glob(pattern)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	files := make([]string, 0, len(matches))
	for _, match := range matches {
		info, err := os.Stat(match)
		if err != nil || info.IsDir() {
			continue
		}
		files = append(files, match)
	}
	if len(files) == 0 {
		return domain.ArtifactResolution{}, true, fmt.Errorf("artifact wildcard did not match: %s", objectPath)
	}
	sort.Slice(files, func(i, j int) bool {
		left, _ := os.Stat(files[i])
		right, _ := os.Stat(files[j])
		if left.ModTime().Equal(right.ModTime()) {
			return files[i] > files[j]
		}
		return left.ModTime().After(right.ModTime())
	})
	relative, err := filepath.Rel(s.artifactRoot, files[0])
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	resolvedPath := filepath.ToSlash(relative)
	sha, err := fileSHA256(files[0])
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	return domain.ArtifactResolution{URI: repositoryURI(repository, resolvedPath), SHA256: sha}, true, nil
}

func (s *Store) resolveMinIOArtifact(repository string, objectPath string) (domain.ArtifactResolution, bool, error) {
	if s.inputBudget != nil {
		release, err := s.inputBudget.acquire(0)
		if err != nil {
			return domain.ArtifactResolution{}, true, err
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.inputTimeout())
	defer cancel()
	bucket, objectName := s.minioBucketObject(repository, objectPath)
	if s.allowedPrefix != "" && !withinStoragePrefix(objectName, s.allowedPrefix) {
		return domain.ArtifactResolution{}, true, storagePathError()
	}
	if !hasWildcard(objectPath) {
		info, err := s.minioClient.StatObject(ctx, bucket, objectName, minio.StatObjectOptions{})
		if err != nil {
			return domain.ArtifactResolution{}, true, err
		}
		sha, err := s.minioVersionSHA256(ctx, bucket, objectName, info)
		if err != nil {
			return domain.ArtifactResolution{}, true, err
		}
		return domain.ArtifactResolution{
			URI:            fmt.Sprintf("s3://%s/%s", bucket, objectName),
			SHA256:         sha,
			SourceIdentity: &domain.ComponentSourceIdentity{S3VersionID: info.VersionID, S3ProviderID: s.uploadProviderID()},
		}, true, nil
	}

	prefix := objectName[:firstWildcardIndex(objectName)]
	if slash := strings.LastIndex(prefix, "/"); slash >= 0 {
		prefix = prefix[:slash+1]
	} else {
		prefix = ""
	}
	best, err := uniqueS3Match(s.minioClient.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}), objectName)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	info, err := s.minioClient.StatObject(ctx, bucket, best.Key, minio.StatObjectOptions{})
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	sha, err := s.minioVersionSHA256(ctx, bucket, best.Key, info)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	return domain.ArtifactResolution{
		URI:            fmt.Sprintf("s3://%s/%s", bucket, best.Key),
		SHA256:         sha,
		SourceIdentity: &domain.ComponentSourceIdentity{S3VersionID: info.VersionID, S3ProviderID: s.uploadProviderID()},
	}, true, nil
}

func (s *Store) minioObjectSHA256(bucket string, objectName string, metadata map[string]string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.inputTimeout())
	defer cancel()
	return s.minioVersionSHA256(ctx, bucket, objectName, minio.ObjectInfo{UserMetadata: metadata})
}

func (s *Store) minioVersionSHA256(ctx context.Context, bucket, objectName string, info minio.ObjectInfo) (string, error) {
	if info.Size > s.inputMaxBytes() {
		return "", fmt.Errorf("S3 component exceeds maximum size of %d bytes", s.inputMaxBytes())
	}
	object, err := s.minioClient.GetObject(ctx, bucket, objectName, minio.GetObjectOptions{VersionID: info.VersionID})
	if err != nil {
		return "", err
	}
	defer object.Close()
	hash := sha256.New()
	written, err := io.Copy(hash, io.LimitReader(object, s.inputMaxBytes()+1))
	if err != nil {
		return "", err
	}
	if written > s.inputMaxBytes() {
		return "", fmt.Errorf("S3 component exceeds maximum size of %d bytes", s.inputMaxBytes())
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if declared := metadataSHA256(info.UserMetadata); declared != "" && !strings.EqualFold(declared, digest) {
		return "", fmt.Errorf("S3 component sha256 metadata does not match object content")
	}
	return digest, nil
}

func (s *Store) minioBucketObject(repository string, objectPath string) (string, string) {
	if repository != "" && repository != "s3" && repository != "minio" {
		return repository, objectPath
	}
	if bucket, objectName, ok := strings.Cut(objectPath, "/"); ok && bucket != "" && objectName != "" {
		return bucket, objectName
	}
	return s.bucket, objectPath
}

func cleanArtifactPath(value string) (string, error) {
	clean := pathpkg.Clean(strings.TrimLeft(strings.ReplaceAll(value, "\\", "/"), "/"))
	if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." {
		return "", fmt.Errorf("invalid artifact path: %s", value)
	}
	return clean, nil
}

func repositoryURI(repository string, objectPath string) string {
	if repository == "" {
		repository = "s3"
	}
	return fmt.Sprintf("%s://%s", repository, objectPath)
}

func normalizeArtifactBackend(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "local":
		return "local", nil
	case "s3", "minio":
		return "s3", nil
	case "astrum":
		return "astrum", nil
	default:
		return "", fmt.Errorf("ARTIFACT_STORE must be local, s3, or astrum")
	}
}

func normalizeS3Endpoint(value string, secure bool) (string, bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false, fmt.Errorf("ARTIFACT_STORE=s3 requires S3_ENDPOINT")
	}
	if !strings.Contains(value, "://") {
		return strings.TrimRight(value, "/"), secure, nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false, fmt.Errorf("S3_ENDPOINT must be a valid HTTP(S) endpoint")
	}
	if (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", false, fmt.Errorf("S3_ENDPOINT must not contain credentials, a path, query, or fragment")
	}
	return parsed.Host, parsed.Scheme == "https", nil
}

func isS3URI(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(normalized, "s3://") || strings.HasPrefix(normalized, "minio://")
}

func parseS3URI(value string) (string, string, error) {
	value = strings.TrimSpace(value)
	if !isS3URI(value) {
		return "", "", fmt.Errorf("component URI is not an S3 URI")
	}
	parts := strings.SplitN(value, "://", 2)
	remainder := strings.TrimLeft(parts[1], "/")
	bucket, objectName, ok := strings.Cut(remainder, "/")
	if !ok || strings.TrimSpace(bucket) == "" || strings.TrimSpace(objectName) == "" || hasWildcard(objectName) {
		return "", "", fmt.Errorf("S3 component URI must contain an exact bucket and object key")
	}
	return bucket, objectName, nil
}

func isGitLabRepository(repository string) bool {
	normalized := strings.ToLower(strings.TrimSpace(repository))
	return normalized == "gitlab" || normalized == "gitlab-generic" || strings.HasPrefix(normalized, "gitlab:")
}

func gitlabProjectPath(project string) string {
	project = strings.TrimSpace(project)
	if strings.Contains(project, "%2F") || strings.Contains(project, "%2f") {
		return project
	}
	return pathEscape(project)
}

func escapePathParts(parts []string) string {
	escaped := make([]string, 0, len(parts))
	for _, part := range parts {
		escaped = append(escaped, pathEscape(part))
	}
	return strings.Join(escaped, "/")
}

func pathEscape(value string) string {
	return url.PathEscape(strings.TrimSpace(value))
}

func sameURLOrigin(candidate string, base string) bool {
	candidateURL, candidateErr := url.Parse(strings.TrimSpace(candidate))
	baseURL, baseErr := url.Parse(strings.TrimSpace(base))
	if candidateErr != nil || baseErr != nil || candidateURL.Scheme == "" || candidateURL.Host == "" {
		return false
	}
	return strings.EqualFold(candidateURL.Scheme, baseURL.Scheme) && strings.EqualFold(candidateURL.Host, baseURL.Host)
}

func hasWildcard(value string) bool {
	return strings.ContainsAny(value, "*?[")
}

func firstWildcardIndex(value string) int {
	index := len(value)
	for _, marker := range []string{"*", "?", "["} {
		if current := strings.Index(value, marker); current >= 0 && current < index {
			index = current
		}
	}
	return index
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func metadataSHA256(metadata map[string]string) string {
	for key, value := range metadata {
		normalized := strings.ToLower(strings.TrimSpace(key))
		if normalized == "sha256" || normalized == "x-amz-meta-sha256" {
			if value = strings.TrimSpace(value); value != "" {
				return value
			}
		}
	}
	return ""
}

func parseSHA256Sidecar(payload string) string {
	fields := strings.Fields(payload)
	if len(fields) == 0 {
		return ""
	}
	value := strings.TrimSpace(fields[0])
	if len(value) == 64 {
		return value
	}
	return ""
}

func randomID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func (s *Store) ensureBucket(ctx context.Context) error {
	exists, err := s.minioClient.BucketExists(ctx, s.bucket)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	if s.disableAutoCreateBucket {
		return fmt.Errorf("%w: %q and automatic creation is disabled", ErrS3BucketMissing, s.bucket)
	}
	return s.minioClient.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{ObjectLocking: s.auditArchiveRetentionModeValue() != "" || s.auditArchiveLegalHold})
}

func (s *Store) verifyBucketObjectLock(ctx context.Context) error {
	status, _, _, _, err := s.minioClient.GetObjectLockConfig(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("verify S3 bucket Object Lock: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(status), "Enabled") {
		return fmt.Errorf("S3 bucket %q does not have Object Lock enabled", s.bucket)
	}
	return nil
}

func minioObjectName(id string, filename string) string {
	return "uploads/" + id + "/" + filepath.Base(filename)
}

func auditArchiveObjectName(digest string) string {
	return "audit-archives/sha256/" + digest + ".json"
}

func releaseEvidenceArchiveObjectName(digest string) string {
	return "release-evidence/sha256/" + digest + ".json"
}
