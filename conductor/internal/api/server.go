package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/artifact"
	"vela/conductor/internal/domain"
	manifestvalidator "vela/conductor/internal/manifest"
	"vela/conductor/internal/nomad"
	"vela/conductor/internal/resolver"
	"vela/conductor/internal/secret"
	"vela/conductor/internal/store"
)

type Server struct {
	store                   store.Store
	scheduler               nomad.Scheduler
	artifacts               artifactStore
	auth                    AuthConfig
	authManager             *AuthManager
	auditKey                string
	auditKeyID              string
	executionHMACKey        string
	executionCapabilityTTL  time.Duration
	uploadMaxBytes          int64
	gitLabWebhookSecret     string
	gitLabWebhookResolver   func() (string, error)
	gitLabAutomationRules   []GitLabAutomationRule
	gitLabStatusWriteback   bool
	secretResolver          func(string) (string, error)
	secretBackend           secretBackendManager
	configuredSecretRefs    []string
	gitLabProviderSecretRef string
	gitLabWebhookSecretRef  string
	componentRequestMu      *sync.Mutex
	gitLabHub               *GitLabHubRuntime
	loginLimiter             *loginRateLimiter
	ephemeralSessionKey              string
	windowsSigningConfigured         bool
	dryRun                           bool
	corsAllowedOrigins               []string
	maxJSONBodyBytes                 int64
	notificationAllowPrivateNetworks bool
	notificationAllowedHosts         []string
}

type resolveDependencies struct {
	store                 store.Store
	artifacts             artifactResolver
	oci                   *artifact.OCIService
	beforeResolveArtifact func(domain.ComponentSource) error
}

type artifactResolver interface {
	ResolveArtifactSource(source domain.ComponentSource, version string) (domain.ArtifactResolution, bool, error)
}

type artifactStore interface {
	artifactResolver
	SaveUpload(file multipart.File, header *multipart.FileHeader) (domain.UploadRecord, error)
	ServeUpload(w http.ResponseWriter, r *http.Request, id string) error
	DeleteUpload(id string) error
	AuditArchiveURI(digest string) (string, error)
	AuditArchiveStoragePolicy(now time.Time) domain.AuditArchiveStoragePolicy
	SaveAuditArchive(digest string, payload []byte, policy domain.AuditArchiveStoragePolicy) (string, error)
	ReleaseEvidenceArchiveURI(digest string) (string, error)
	SaveReleaseEvidenceArchive(digest string, payload []byte, policy domain.AuditArchiveStoragePolicy) (string, error)
}

type ServerOptions struct {
	Auth                   AuthConfig
	AuthManager            *AuthManager
	AuditArchiveHMACKey    string
	AuditArchiveHMACKeyID  string
	RunnerExecutionHMACKey string
	RunnerCapabilityTTL    time.Duration
	UploadMaxBytes         int64
	GitLabWebhookSecret    string
	GitLabWebhookResolver  func() (string, error)
	GitLabAutomationRules  []GitLabAutomationRule
	GitLabStatusWriteback  bool
	GitLabHubPollInterval  time.Duration
	SecretResolver         func(string) (string, error)
	SecretBackend          secretBackendManager
	// ConfiguredSecretRefs lists secret references consumed outside product
	// manifests (for example GitLab provider and webhook credentials). Values
	// are normalized and used only for aggregate governance/usage checks.
	ConfiguredSecretRefs []string
	// These role-specific references enforce governance immediately before a
	// GitLab provider or webhook credential is resolved or used.
	GitLabProviderSecretRef          string
	GitLabWebhookSecretRef           string
	WindowsSigningConfigured         bool
	DryRun                           bool
	CORSAllowedOrigins               []string
	MaxJSONBodyBytes                 int64
	NotificationAllowPrivateNetworks bool
	NotificationAllowedHosts         []string
}

func NewServer(store store.Store, scheduler nomad.Scheduler, artifacts artifactStore) Server {
	return Server{store: store, scheduler: scheduler, artifacts: artifacts, componentRequestMu: &sync.Mutex{}, gitLabHub: NewGitLabHubRuntime(0), loginLimiter: newLoginRateLimiter(), ephemeralSessionKey: generateEphemeralSessionKey()}
}

func NewServerWithAuth(store store.Store, scheduler nomad.Scheduler, artifacts artifactStore, auth AuthConfig) Server {
	return NewServerWithOptions(store, scheduler, artifacts, ServerOptions{
		Auth:                   auth,
		RunnerExecutionHMACKey: "test-runner-execution-key",
		RunnerCapabilityTTL:    15 * time.Minute,
	})
}

func NewServerWithOptions(store store.Store, scheduler nomad.Scheduler, artifacts artifactStore, options ServerOptions) Server {
	providerSecretRef := normalizeConfiguredSecretRef(options.GitLabProviderSecretRef)
	webhookSecretRef := normalizeConfiguredSecretRef(options.GitLabWebhookSecretRef)
	configuredSecretRefs := append([]string(nil), options.ConfiguredSecretRefs...)
	configuredSecretRefs = append(configuredSecretRefs, providerSecretRef, webhookSecretRef)
	return Server{
		store:                   store,
		scheduler:               scheduler,
		componentRequestMu:      &sync.Mutex{},
		gitLabHub:               NewGitLabHubRuntime(options.GitLabHubPollInterval),
		loginLimiter:            newLoginRateLimiter(),
		ephemeralSessionKey:     generateEphemeralSessionKey(),
		artifacts:               artifacts,
		auth:                    options.Auth,
		authManager:             options.AuthManager,
		auditKey:                options.AuditArchiveHMACKey,
		auditKeyID:              options.AuditArchiveHMACKeyID,
		executionHMACKey:        options.RunnerExecutionHMACKey,
		executionCapabilityTTL:  options.RunnerCapabilityTTL,
		uploadMaxBytes:          options.UploadMaxBytes,
		gitLabWebhookSecret:     options.GitLabWebhookSecret,
		gitLabWebhookResolver:   options.GitLabWebhookResolver,
		gitLabAutomationRules:   append([]GitLabAutomationRule(nil), options.GitLabAutomationRules...),
		gitLabStatusWriteback:   options.GitLabStatusWriteback,
		secretResolver:          options.SecretResolver,
		secretBackend:           options.SecretBackend,
		configuredSecretRefs:    normalizeConfiguredSecretRefs(configuredSecretRefs),
		gitLabProviderSecretRef:          providerSecretRef,
		gitLabWebhookSecretRef:           webhookSecretRef,
		windowsSigningConfigured:         options.WindowsSigningConfigured,
		dryRun:                           options.DryRun,
		corsAllowedOrigins:               normalizeCORSAllowedOrigins(options.CORSAllowedOrigins),
		maxJSONBodyBytes:                 options.MaxJSONBodyBytes,
		notificationAllowPrivateNetworks: options.NotificationAllowPrivateNetworks,
		notificationAllowedHosts:         normalizeNotificationAllowedHosts(options.NotificationAllowedHosts),
	}
}

func (s Server) resolveDependencies() resolveDependencies {
	return resolveDependencies{
		store:     s.store,
		artifacts: s.artifacts,
		oci:       s.ociService(),
		beforeResolveArtifact: func(source domain.ComponentSource) error {
			if isGitLabComponentSource(source.Kind) {
				return s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC())
			}
			return nil
		},
	}
}

func (d resolveDependencies) ReadOverlay(productID string, kind string, name string) (map[string]any, error) {
	return d.store.ReadOverlay(productID, kind, name)
}

func (d resolveDependencies) ReadProductTemplate(productID string, name string) (string, error) {
	return d.store.ReadProductTemplate(productID, name)
}

func (d resolveDependencies) ListProductConfigFiles(productID string) ([]domain.ProductConfigFile, error) {
	return d.store.ListProductConfigFiles(productID)
}

func (d resolveDependencies) ReadUpload(id string) (domain.UploadRecord, error) {
	return d.store.ReadUpload(id)
}

func (d resolveDependencies) ResolveArtifactSource(source domain.ComponentSource, version string) (domain.ArtifactResolution, bool, error) {
	if source.Kind == "component-version" {
		return resolveCatalogComponent(d.store, source, version)
	}
	if source.Kind == "oci-image" {
		return d.oci.ResolveArtifactSource(source, version)
	}
	if d.artifacts == nil {
		return domain.ArtifactResolution{}, false, nil
	}
	if d.beforeResolveArtifact != nil {
		if err := d.beforeResolveArtifact(source); err != nil {
			return domain.ArtifactResolution{}, true, err
		}
	}
	return d.artifacts.ResolveArtifactSource(source, version)
}

func (s Server) Routes() http.Handler {
	mux := http.NewServeMux()
	s.registerComponentRoutes(mux)
	s.registerOCIRoutes(mux)
	s.registerGitLabHubRoutes(mux)
	s.registerProductReleaseRoutes(mux)
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/capabilities", s.withAuth(s.capabilities, roleViewer, roleProduct, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/auth/config", s.publicAuthConfig)
	mux.HandleFunc("POST /api/auth/login", s.localLoginEndpoint)
	mux.HandleFunc("GET /api/auth/me", s.withAuth(s.currentAuthMe, roleViewer, roleProduct, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/auth/change-password", s.withAuth(s.changeOwnPassword, roleViewer, roleProduct, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/auth/oidc/token", s.oidcTokenBroker)
	mux.HandleFunc("POST /api/auth/logout", s.withAuth(s.logout, roleViewer, roleProduct, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/users", s.withAuth(s.listLocalUsers, roleAdmin))
	mux.HandleFunc("POST /api/users", s.withAuth(s.createLocalUser, roleAdmin))
	mux.HandleFunc("PUT /api/users/{id}", s.withAuth(s.updateLocalUser, roleAdmin))
	mux.HandleFunc("POST /api/users/{id}/reset-password", s.withAuth(s.resetLocalUserPassword, roleAdmin))
	mux.HandleFunc("DELETE /api/users/{id}", s.withAuth(s.deleteLocalUser, roleAdmin))
	mux.HandleFunc("GET /metrics", s.withAuth(s.metrics, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/secret-references", s.withAuth(s.listSecretReferences, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/secret-references", s.withAuth(s.createSecretReference, roleAdmin))
	mux.HandleFunc("GET /api/secret-references/readiness", s.withAuth(s.secretReferenceReadiness, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/secret-references/{id}", s.withAuth(s.getSecretReference, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("PUT /api/secret-references/{id}", s.withAuth(s.updateSecretReference, roleAdmin))
	mux.HandleFunc("DELETE /api/secret-references/{id}", s.withAuth(s.deleteSecretReference, roleAdmin))
	mux.HandleFunc("POST /api/secret-references/{id}/verify", s.withAuth(s.verifySecretReference, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/settings/artifact-storage", s.withAuthExact(s.getArtifactStorageSettings, roleViewer, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/settings/artifact-storage/test", s.withAuth(s.testArtifactStorageSettings, roleAdmin))
	mux.HandleFunc("PUT /api/settings/artifact-storage", s.withAuth(s.updateArtifactStorageSettings, roleAdmin))
	mux.HandleFunc("GET /api/settings/secret-backend", s.withAuth(s.getSecretBackendSettings, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/settings/secret-backend/test", s.withAuth(s.testSecretBackendSettings, roleAdmin))
	mux.HandleFunc("PUT /api/settings/secret-backend", s.withAuth(s.updateSecretBackendSettings, roleAdmin))
	mux.HandleFunc("GET /api/automation-workflow", s.withAuth(s.getAutomationWorkflow, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("PUT /api/automation-workflow", s.withAuth(s.updateAutomationWorkflow, roleAdmin))
	mux.HandleFunc("GET /api/settings/notification-routing", s.withAuth(s.getNotificationRoutingSettings, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("PUT /api/settings/notification-routing", s.withAuth(s.updateNotificationRoutingSettings, roleAdmin))
	mux.HandleFunc("POST /api/settings/notification-routing/{id}/test", s.withAuth(s.testNotificationRoute, roleAdmin))
	mux.HandleFunc("GET /api/settings/auth", s.withAuth(s.getAuthSettings, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/settings/auth/discover", s.withAuth(s.discoverAuthSettings, roleAdmin))
	mux.HandleFunc("POST /api/settings/auth/test", s.withAuth(s.testAuthSettings, roleAdmin))
	mux.HandleFunc("PUT /api/settings/auth", s.withAuth(s.updateAuthSettings, roleAdmin))
	mux.HandleFunc("GET /api/settings/gitlab-provider", s.withAuth(s.getGitLabProviderSettings, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/settings/gitlab-provider/test", s.withAuth(s.testGitLabProviderSettings, roleAdmin))
	mux.HandleFunc("PUT /api/settings/gitlab-provider", s.withAuth(s.updateGitLabProviderSettings, roleAdmin))
	mux.HandleFunc("GET /api/source-providers", s.withAuth(s.listSourceProviders, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/projects", s.withAuth(s.listSourceProviderProjects, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/packages", s.withAuth(s.listSourceProviderPackages, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/package-files", s.withAuth(s.listSourceProviderPackageFiles, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/pipelines", s.withAuth(s.listSourceProviderPipelines, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/jobs", s.withAuth(s.listSourceProviderJobs, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/job-artifact-files", s.withAuth(s.listSourceProviderJobArtifactFiles, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/registry-repositories", s.withAuth(s.listSourceProviderRegistryRepositories, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/registry-tags", s.withAuth(s.listSourceProviderRegistryTags, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/readiness", s.withAuth(s.getSourceProviderReadiness, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/source-providers/{id}/pipeline-triggers", s.withAuth(s.triggerGitLabPipeline, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/source-providers/{id}/project-webhooks", s.withAuth(s.listGitLabProjectWebhooks, roleAdmin))
	mux.HandleFunc("PUT /api/source-providers/{id}/project-webhooks", s.withAuth(s.ensureGitLabProjectWebhook, roleAdmin))
	mux.HandleFunc("DELETE /api/source-providers/{id}/project-webhooks/{hookId}", s.withAuth(s.deleteGitLabProjectWebhook, roleAdmin))
	mux.HandleFunc("POST /api/component-sources/resolve", s.withAuth(s.resolveComponentSource, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/integrations/gitlab/events/{providerId}", s.receiveGitLabEvent)
	mux.HandleFunc("GET /api/integrations/gitlab/events", s.withAuth(s.listGitLabIntegrationEvents, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/products", s.withAuth(s.listProducts, roleViewer))
	mux.HandleFunc("POST /api/products", s.withAuth(s.createProduct, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/products/{id}", s.withAuth(s.getProduct, roleViewer))
	mux.HandleFunc("GET /api/products/{id}/manifest", s.withAuth(s.getProductManifest, roleViewer))
	mux.HandleFunc("PUT /api/products/{id}/manifest", s.withAuth(s.updateProductManifest, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/products/{id}/manifest/dry-run", s.withAuth(s.dryRunProductManifest, roleViewer))
	mux.HandleFunc("GET /api/products/{id}/manifest/revisions", s.withAuth(s.listProductManifestRevisions, roleViewer))
	mux.HandleFunc("POST /api/products/{id}/manifest/revisions/{revision}/restore", s.withAuth(s.restoreProductManifestRevision, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/products/{id}/overlays/{kind}", s.withAuth(s.listProductOverlays, roleViewer))
	mux.HandleFunc("GET /api/products/{id}/overlays/{kind}/{name}", s.withAuth(s.getProductOverlay, roleViewer))
	mux.HandleFunc("PUT /api/products/{id}/overlays/{kind}/{name}", s.withAuth(s.updateProductOverlay, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/products/{id}/config-files", s.withAuth(s.listProductConfigFiles, roleViewer, roleProduct, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("PUT /api/products/{id}/config-files", s.withAuth(s.saveProductConfigFile, roleOperator, roleAdmin))
	mux.HandleFunc("DELETE /api/products/{id}/config-files", s.withAuth(s.deleteProductConfigFile, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/products/{id}/versions", s.withAuth(s.getProductVersions, roleViewer))
	mux.HandleFunc("GET /api/builds", s.withAuth(s.listBuilds, roleViewer))
	mux.HandleFunc("POST /api/builds", s.withAuth(s.createBuild, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/builds/{id}", s.withAuth(s.getBuild, roleViewer))
	mux.HandleFunc("GET /api/builds/{id}/execution-graph", s.withAuth(s.getBuildExecutionGraph, roleViewer))
	mux.HandleFunc("GET /api/builds/{id}/automation-runs", s.withAuth(s.getBuildAutomationRuns, roleViewer))
	mux.HandleFunc("POST /api/builds/{id}/automation-runs/{nodeId}/execute", s.withAuth(s.executeAutomationNode, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/builds/{id}/lock", s.withAuth(s.getBuildLock, roleViewer))
	mux.HandleFunc("GET /api/builds/{id}/release-check", s.withAuth(s.getBuildReleaseCheck, roleViewer))
	mux.HandleFunc("GET /api/builds/{id}/reproducibility-report", s.withAuth(s.getBuildReproducibilityReport, roleViewer))
	mux.HandleFunc("GET /api/builds/{id}/runner-e2e-evidence", s.withAuth(s.getRunnerE2EEvidence, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/builds/{id}/release-evidence/archive", s.withAuth(s.exportBuildReleaseEvidenceArchive, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/builds/{id}/download", s.downloadBuild)
	mux.HandleFunc("POST /api/builds/{id}/approve", s.withAuth(s.approveBuild, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/builds/{id}/reject", s.withAuth(s.rejectBuild, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/builds/{id}/retry", s.withAuth(s.retryBuild, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/builds/{id}/cancel", s.withAuth(s.cancelBuild, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/builds/{id}/logs", s.withAuth(s.getBuildLogs, roleViewer))
	mux.HandleFunc("GET /api/builds/{id}/logs/stream", s.withAuth(s.streamBuildLogs, roleViewer))
	mux.HandleFunc("POST /api/builds/{id}/logs", s.withAuth(s.appendBuildLog, roleRunner, roleAdmin))
	mux.HandleFunc("POST /api/runner/tasks/claim", s.withAuth(s.claimRunnerTask, roleRunner, roleAdmin)) // auth-disabled compatibility only
	mux.HandleFunc("POST /api/runner/tasks/{id}/claim", s.withAuth(s.claimRunnerTask, roleRunner, roleAdmin))
	mux.HandleFunc("POST /api/runner/tasks/{id}/complete", s.withAuth(s.completeRunnerTask, roleRunner, roleAdmin))
	mux.HandleFunc("POST /api/runner/tasks/{id}/artifacts/final", s.withAuth(s.uploadRunnerFinal, roleRunner, roleAdmin))
	mux.HandleFunc("POST /api/runner/tasks/{id}/artifacts/checksum", s.withAuth(s.uploadRunnerChecksum, roleRunner, roleAdmin))
	mux.HandleFunc("POST /api/runner/tasks/{id}/heartbeat", s.withAuth(s.runnerHeartbeat, roleRunner, roleAdmin))
	mux.HandleFunc("GET /api/runner/tasks/{id}/inputs/{uploadId}/download", s.withAuth(s.downloadRunnerInput, roleRunner, roleAdmin))
	mux.HandleFunc("GET /api/runner/tasks/{id}/components/{componentId}/download", s.withAuth(s.downloadRunnerComponent, roleRunner, roleAdmin))
	mux.HandleFunc("POST /api/runner/heartbeat", s.withAuth(s.runnerHeartbeat, roleRunner, roleAdmin)) // auth-disabled compatibility only
	mux.HandleFunc("GET /api/runners", s.withAuth(s.listRunners, roleViewer))
	mux.HandleFunc("POST /api/uploads", s.withAuth(s.uploadArtifact, roleQA, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/uploads", s.withAuth(s.listUploads, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/uploads/{id}/download", s.downloadUpload)
	mux.HandleFunc("GET /api/audit-events", s.withAuth(s.listAuditEvents, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/audit-events/archive", s.withAuth(s.exportAuditArchive, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/notifications", s.withAuth(s.listNotifications, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("GET /api/notification-deliveries", s.withAuth(s.listNotificationDeliveries, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/notification-deliveries/{id}/retry", s.withAuth(s.retryNotificationDelivery, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/notifications/{id}/read", s.withAuth(s.markNotificationRead, roleViewer, roleOperator, roleAdmin))
	mux.HandleFunc("POST /api/notifications/read-all", s.withAuth(s.markAllNotificationsRead, roleViewer, roleOperator, roleAdmin))
	return requestContext(securityHeaders(s.cors(s.defaultBodyLimit(mux))))
}

func (s Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s Server) capabilities(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, domain.ServerCapabilities{
		WindowsSigningConfigured: s.windowsSigningConfigured,
	})
}

func (s Server) resolveWindowsSigningOption(target string, requested *bool) (bool, string, error) {
	if target != "windows" {
		return false, "", nil
	}
	if requested != nil {
		if *requested {
			if !s.windowsSigningConfigured {
				return false, "", apperr.Validation("WINDOWS_SIGNING_NOT_CONFIGURED", "Windows code signing is not configured on this server").WithField("windowsSigning")
			}
			return true, "pending", nil
		}
		return false, "skipped", nil
	}
	if s.windowsSigningConfigured {
		return true, "pending", nil
	}
	return false, "skipped", nil
}

func (s Server) metrics(w http.ResponseWriter, r *http.Request) {
	builds, err := s.store.ListBuilds()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	uploads, err := s.store.ListUploads()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	now := time.Now().UTC()
	body := buildMetrics(builds, uploads, now)
	body += s.notificationMetrics()
	references, err := s.store.ListSecretReferences()
	if err != nil {
		// Secret-reference governance is an independent subsystem. Keep the
		// existing build/runner/upload telemetry scrapeable when its store is
		// unavailable and surface the failure explicitly instead.
		body += buildSecretReferenceOperationalMetrics(nil, secretReferenceInventory{}, false, false, s.secretResolver != nil, now)
	} else {
		inventory, inventoryComplete := s.secretReferenceInventoryFromBuilds(builds)
		body += buildSecretReferenceOperationalMetrics(references, inventory, true, inventoryComplete, s.secretResolver != nil, now)
	}
	if provider, ok := s.artifacts.(gitLabReadinessProvider); ok {
		readiness := provider.GitLabProviderReadiness(r.Context(), false)
		if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), now); err != nil {
			readiness.Status = "not_ready"
			readiness.Authenticated = false
			readiness.ErrorCode = secretGovernanceErrorCode(err)
			readiness.Message = "GitLab provider credential is blocked by secret-reference governance"
		}
		body += buildGitLabProviderMetrics(readiness)
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (s Server) listProducts(w http.ResponseWriter, r *http.Request) {
	products, err := s.store.ListProducts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, products)
}

type createProductRequest struct {
	ID                        string            `json:"id"`
	Name                      string            `json:"name"`
	Description               string            `json:"description,omitempty"`
	Targets                   []string          `json:"targets,omitempty"`
	Profiles                  []string          `json:"profiles,omitempty"`
	Versions                  []string          `json:"versions,omitempty"`
	InstallDirs               map[string]string `json:"installDirs,omitempty"`
	CandidateApprovalRequired *bool             `json:"candidateApprovalRequired,omitempty"`
	CloneFromProductID        string            `json:"cloneFromProductId,omitempty"`
	Manifest                  json.RawMessage   `json:"manifest,omitempty"`
}

func validProductID(id string) bool {
	if len(id) < 2 || len(id) > 64 {
		return false
	}
	if strings.Contains(id, "..") {
		return false
	}
	for i, ch := range id {
		isLower := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		isPunct := ch == '.' || ch == '_' || ch == '-'
		if i == 0 && !(isLower || isDigit) {
			return false
		}
		if !(isLower || isDigit || isPunct) {
			return false
		}
	}
	return true
}

func (s Server) createProduct(w http.ResponseWriter, r *http.Request) {
	var req createProductRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid product creation JSON", nil)
		return
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "request must contain exactly one JSON value", nil)
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.CloneFromProductID = strings.TrimSpace(req.CloneFromProductID)
	if !validProductID(req.ID) {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", "product id must be 2 to 64 lowercase letters, digits, '.', '_' or '-'", nil)
		return
	}
	if req.Name == "" || len(req.Name) > 120 {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", "product name is required (1 to 120 characters)", nil)
		return
	}

	var manifestRaw json.RawMessage
	switch {
	case len(req.Manifest) > 0:
		var custom domain.Product
		if err := json.Unmarshal(req.Manifest, &custom); err != nil {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "invalid manifest JSON", nil)
			return
		}
		custom.ID = req.ID
		if strings.TrimSpace(custom.Name) == "" {
			custom.Name = req.Name
		}
		encoded, err := json.Marshal(custom)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		manifestRaw = encoded
	case req.CloneFromProductID != "":
		sourceRaw, err := s.store.ReadProductManifest(req.CloneFromProductID)
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		var cloned domain.Product
		if err := json.Unmarshal(sourceRaw, &cloned); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		cloned.ID = req.ID
		cloned.Name = req.Name
		if req.Description != "" {
			cloned.Description = req.Description
		}
		if req.CandidateApprovalRequired != nil {
			cloned.CandidateApprovalRequired = *req.CandidateApprovalRequired
		}
		encoded, err := json.Marshal(cloned)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		manifestRaw = encoded
	default:
		targets := req.Targets
		if len(targets) == 0 {
			targets = []string{"linux"}
		}
		profiles := req.Profiles
		if len(profiles) == 0 {
			profiles = []string{"qa", "prod"}
		}
		versions := req.Versions
		if len(versions) == 0 {
			versions = []string{"1.0.0"}
		}
		targetConfig := map[string]domain.TargetConfig{}
		for _, target := range targets {
			installDir := strings.TrimSpace(req.InstallDirs[target])
			switch target {
			case "linux":
				if installDir == "" {
					installDir = "/opt/" + req.ID
				}
				targetConfig["linux"] = domain.TargetConfig{
					InstallDir:  installDir,
					PackageName: req.ID + "-linux-x86_64",
					Templates:   map[string]string{},
					Config:      map[string]any{"runtime": "docker"},
				}
			case "windows":
				if installDir == "" {
					installDir = `C:\Program Files\` + req.ID
				}
				targetConfig["windows"] = domain.TargetConfig{
					InstallDir:  installDir,
					PackageName: req.ID + "-windows-x64-setup",
					Templates:   map[string]string{},
					Config:      map[string]any{"installer": "inno"},
				}
			default:
				writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_REQUEST", fmt.Sprintf("unsupported target %q", target), nil)
				return
			}
		}
		approvalRequired := false
		if req.CandidateApprovalRequired != nil {
			approvalRequired = *req.CandidateApprovalRequired
		}
		product := domain.Product{
			ID:                        req.ID,
			Name:                      req.Name,
			Description:               req.Description,
			Targets:                   targets,
			TargetConfig:              targetConfig,
			Profiles:                  profiles,
			Versions:                  versions,
			Components: []domain.Component{
				{
					ID:       "app",
					Type:     "archive",
					Required: true,
					Source: domain.ComponentSource{
						Kind:   "manual-upload",
						Accept: []string{".tar.gz", ".zip"},
					},
				},
			},
			Workloads:                 []domain.Workload{},
			Config: map[string]any{
				"ports":    map[string]any{"web": 8080},
				"customer": map[string]any{"name": req.Name, "license": "community"},
				"database": map[string]any{"passwordPolicy": "strong"},
				"modules":  map[string]any{},
			},
			CandidateApprovalRequired: approvalRequired,
		}
		encoded, err := json.Marshal(product)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		manifestRaw = encoded
	}

	if _, errs := manifestvalidator.ValidateProduct(manifestRaw); len(errs) > 0 {
		writeAPIError(w, http.StatusBadRequest, "MANIFEST_SCHEMA_INVALID", "", errorDetails(errs))
		return
	}
	created, err := s.store.CreateProduct(req.ID, manifestRaw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.CloneFromProductID != "" {
		if cloner, ok := s.store.(interface {
			CloneProductTemplates(string, string, []string) error
		}); ok {
			tplSet := map[string]bool{}
			tpls := []string{}
			for _, cfg := range created.TargetConfig {
				for _, tpl := range cfg.Templates {
					if tpl != "" && !tplSet[tpl] {
						tplSet[tpl] = true
						tpls = append(tpls, tpl)
					}
				}
			}
			if len(tpls) > 0 {
				if err := cloner.CloneProductTemplates(req.CloneFromProductID, created.ID, tpls); err != nil {
					writeError(w, http.StatusInternalServerError, err)
					return
				}
			}
		}
		if err := s.store.CloneProductConfigFiles(req.CloneFromProductID, created.ID); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "product.create",
		ResourceType: "product",
		ResourceID:   created.ID,
		ProductID:    created.ID,
		Status:       "success",
		Summary:      "product created",
		Metadata: map[string]string{
			"clonedFrom": req.CloneFromProductID,
		},
	})
	writeJSON(w, http.StatusCreated, created)
}

func (s Server) getProduct(w http.ResponseWriter, r *http.Request) {
	product, err := s.store.ReadProduct(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, product)
}

func (s Server) getProductManifest(w http.ResponseWriter, r *http.Request) {
	manifest, err := s.store.ReadProductManifest(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeRawJSON(w, http.StatusOK, manifest)
}

func (s Server) updateProductManifest(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "", nil)
		return
	}
	if _, errors := manifestvalidator.ValidateProduct(raw); len(errors) > 0 {
		writeAPIError(w, http.StatusBadRequest, "MANIFEST_SCHEMA_INVALID", "", errorDetails(errors))
		return
	}
	product, err := s.store.WriteProductManifest(r.PathValue("id"), raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "manifest.update",
		ResourceType: "product",
		ResourceID:   product.ID,
		ProductID:    product.ID,
		Status:       "success",
		Summary:      "product manifest updated",
	})
	writeJSON(w, http.StatusOK, product)
}

func (s Server) dryRunProductManifest(w http.ResponseWriter, r *http.Request) {
	var request domain.ManifestDryRunRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "", nil)
		return
	}
	if len(request.Manifest) == 0 {
		raw, err := s.store.ReadProductManifest(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		request.Manifest = raw
	}
	product, errors := manifestvalidator.ValidateProduct(request.Manifest)
	if len(errors) > 0 {
		writeJSON(w, http.StatusOK, domain.ManifestDryRunResult{Valid: false, Errors: errors})
		return
	}
	if product.ID == "" {
		product.ID = r.PathValue("id")
	}
	buildRequest := domain.BuildRequest{
		ProductID:           product.ID,
		Target:              firstNonEmpty(request.Target, firstString(product.Targets, "linux")),
		Profile:             firstNonEmpty(request.Profile, firstString(product.Profiles, "")),
		Customer:            request.Customer,
		Version:             firstNonEmpty(request.Version, firstString(product.Versions, "latest")),
		ReleaseChannel:      firstNonEmpty(request.ReleaseChannel, "preview"),
		Variables:           request.Variables,
		ConfigOverrides:     request.ConfigOverrides,
		ConfigFileOverrides: request.ConfigFileOverrides,
		ComponentOverrides:  request.ComponentOverrides,
		ComponentVersions:   request.ComponentVersions,
	}
	config, components, lock, err := resolver.ResolveBuild(product, buildRequest, "dry-run", s.resolveDependencies())
	if err != nil {
		writeJSON(w, http.StatusOK, domain.ManifestDryRunResult{Valid: false, Errors: []string{err.Error()}})
		return
	}
	writeJSON(w, http.StatusOK, domain.ManifestDryRunResult{
		Valid:       true,
		Errors:      []string{},
		BuildLock:   lock,
		Config:      config,
		Components:  components,
		ConfigFiles: lock.ConfigFiles,
	})
}

func (s Server) listProductManifestRevisions(w http.ResponseWriter, r *http.Request) {
	revisions, err := s.store.ListManifestRevisions(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, revisions)
}

func (s Server) restoreProductManifestRevision(w http.ResponseWriter, r *http.Request) {
	product, err := s.store.RestoreManifestRevision(r.PathValue("id"), r.PathValue("revision"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "manifest.restore",
		ResourceType: "product",
		ResourceID:   product.ID,
		ProductID:    product.ID,
		Status:       "success",
		Summary:      "product manifest revision restored",
		Metadata: map[string]string{
			"revision": r.PathValue("revision"),
		},
	})
	writeJSON(w, http.StatusOK, product)
}

func (s Server) listProductOverlays(w http.ResponseWriter, r *http.Request) {
	records, err := s.store.ListOverlays(r.PathValue("id"), r.PathValue("kind"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, records)
}

func (s Server) getProductOverlay(w http.ResponseWriter, r *http.Request) {
	overlay, err := s.store.ReadOverlay(r.PathValue("id"), r.PathValue("kind"), r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, store.OverlayRecord{
		Name: r.PathValue("name"),
		Kind: r.PathValue("kind"),
		Data: overlay,
	})
}

func (s Server) updateProductOverlay(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	record, err := s.store.WriteOverlay(r.PathValue("id"), r.PathValue("kind"), r.PathValue("name"), raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "overlay.update",
		ResourceType: "overlay",
		ResourceID:   r.PathValue("id") + "/" + record.Kind + "/" + record.Name,
		ProductID:    r.PathValue("id"),
		Status:       "success",
		Summary:      "product overlay updated",
		Metadata: map[string]string{
			"kind": record.Kind,
			"name": record.Name,
		},
	})
	writeJSON(w, http.StatusOK, record)
}

func (s Server) getProductVersions(w http.ResponseWriter, r *http.Request) {
	product, err := s.store.ReadProduct(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	versions := product.Versions
	if len(versions) == 0 {
		versions = []string{"latest"}
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

func (s Server) listBuilds(w http.ResponseWriter, r *http.Request) {
	builds, err := s.store.ListBuilds()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, withReleaseCheckSummaries(builds))
}

func (s Server) getBuild(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, withReleaseCheckSummary(build))
}

func (s Server) downloadBuild(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	var linkedUpload domain.UploadRecord
	if uploadID := build.ArtifactUploadID; uploadID != "" {
		linkedUpload, err = s.store.ReadUpload(uploadID)
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		now := time.Now().UTC()
		linkedUpload = normalizeUploadRecord(linkedUpload, now)
		if uploadRetentionStatus(linkedUpload, now) == "expired" {
			writeAPIError(w, http.StatusGone, "ARTIFACT_EXPIRED", "", nil)
			return
		}
		if !s.authorizeUploadDownload(w, r, linkedUpload) {
			return
		}
	} else if s.authEnabled() {
		if _, ok := s.requireAuth(w, r, roleViewer, roleOperator, roleAdmin); !ok {
			return
		}
	}
	if build.DownloadURL != "" {
		s.recordBuildDownloadAudit(r, build, linkedUpload)
		http.Redirect(w, r, build.DownloadURL, http.StatusFound)
		return
	}
	if build.ArtifactURI == "" {
		writeAPIError(w, http.StatusNotFound, "BUILD_ARTIFACT_NOT_AVAILABLE", "", nil)
		return
	}
	s.recordBuildDownloadAudit(r, build, linkedUpload)
	writeJSON(w, http.StatusOK, map[string]string{"artifactUri": build.ArtifactURI})
}

func (s Server) recordBuildDownloadAudit(r *http.Request, build domain.Build, linkedUpload domain.UploadRecord) {
	metadata := map[string]string{
		"artifactUri":  build.ArtifactURI,
		"downloadUrl":  build.DownloadURL,
		"uploadPolicy": linkedUpload.DownloadPolicy,
		"retention":    linkedUpload.RetentionStatus,
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "build.download",
		ResourceType: "build",
		ResourceID:   build.ID,
		BuildID:      build.ID,
		ProductID:    firstNonEmpty(build.ProductID, linkedUpload.Metadata["productId"]),
		UploadID:     linkedUpload.ID,
		Status:       "success",
		Summary:      "build artifact download requested",
		Metadata:     metadata,
	})
}

func (s Server) createBuild(w http.ResponseWriter, r *http.Request) {
	var request domain.BuildRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_INVALID_JSON", "", nil)
		return
	}
	if strings.TrimSpace(request.ProductID) == "" || strings.TrimSpace(request.Target) == "" {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_REQUIRED_FIELD", "productId and target are required", []domain.APIErrorDetail{
			{Field: "productId", Message: "productId is required"},
			{Field: "target", Message: "target is required"},
		})
		return
	}
	if request.Kind != "" && request.Kind != domain.BuildKindCandidate {
		writeAPIError(w, http.StatusConflict, "BUILD_KIND_NOT_ELIGIBLE", "only candidate builds can be created directly", nil)
		return
	}

	product, err := s.store.ReadProduct(request.ProductID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}

	windowsSigningRequested, windowsSigningStatus, signingErr := s.resolveWindowsSigningOption(request.Target, request.WindowsSigning)
	if signingErr != nil {
		writeError(w, http.StatusBadRequest, signingErr)
		return
	}

	now := time.Now().UTC()
	build := domain.Build{
		ID:                      randomID(),
		Kind:                    domain.BuildKindCandidate,
		ProductID:               request.ProductID,
		Target:                  request.Target,
		Profile:                 request.Profile,
		Customer:                request.Customer,
		Version:                 request.Version,
		ReleaseChannel:          request.ReleaseChannel,
		Status:                  domain.BuildPendingApproval,
		WindowsSigningRequested: windowsSigningRequested,
		WindowsSigningStatus:    windowsSigningStatus,
		Variables:               request.Variables,
		ComponentVersions:       request.ComponentVersions,
		CreatedAt:               now,
		UpdatedAt:               now,
		Logs:                    []domain.BuildLog{logEntryForRequest(r, "system", "candidate build request created")},
	}
	if !product.CandidateApprovalRequired {
		build.Status = domain.BuildDispatching
	}
	build.Logs[0].Time = now
	if workflow, found, workflowErr := s.store.ReadAutomationWorkflow(); workflowErr != nil {
		writeError(w, http.StatusInternalServerError, workflowErr)
		return
	} else if found && len(workflow.Nodes) > 0 {
		snapshot := cloneAutomationWorkflow(workflow)
		build.AutomationWorkflowVersion = snapshot.Version
		build.AutomationWorkflowSnapshot = &snapshot
		build.AutomationNodeRuns = initialAutomationNodeRuns(snapshot, now)
	}
	if build.Profile == "" && len(product.Profiles) > 0 {
		build.Profile = product.Profiles[0]
	}
	if build.Version == "" && len(product.Versions) > 0 {
		build.Version = product.Versions[0]
	}
	if build.ReleaseChannel == "" {
		build.ReleaseChannel = "preview"
	}
	if build.ReleaseChannel == "release" {
		writeAPIError(w, http.StatusBadRequest, "BUILD_CREATE_INVALID_RELEASE_CHANNEL", "", nil)
		return
	}
	request.Profile = build.Profile
	request.Version = build.Version
	request.ReleaseChannel = build.ReleaseChannel

	finalConfig, components, lock, err := resolver.ResolveBuild(product, request, build.ID, s.resolveDependencies())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	build.FinalConfig = finalConfig
	build.Components = components
	build.BuildLock = lock
	build.Workloads = lock.Workloads
	build.Logs = append(build.Logs, logEntryForRequest(r, "resolver", "final config and component lock generated"))

	if err := s.store.SaveBuild(build); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "build.create",
		ResourceType: "build",
		ResourceID:   build.ID,
		BuildID:      build.ID,
		ProductID:    build.ProductID,
		Status:       "success",
		Summary:      "build request created",
		Metadata: map[string]string{
			"target":         build.Target,
			"profile":        build.Profile,
			"version":        build.Version,
			"releaseChannel": build.ReleaseChannel,
		},
	})

	if !product.CandidateApprovalRequired {
		build, err = s.queueCandidateBuild(r, build, product, domain.BuildDispatching, false)
		if err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
	}
	writeJSON(w, http.StatusAccepted, withReleaseCheckSummary(build))
}

func (s Server) getBuildLock(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, build.BuildLock)
}

func (s Server) getBuildReleaseCheck(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	channel := firstNonEmpty(strings.TrimSpace(r.URL.Query().Get("channel")), domain.ReleaseChannelStable)
	if err := domain.ValidateReleaseChannel(channel); err != nil {
		writeError(w, http.StatusBadRequest, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error()))
		return
	}
	check := buildReleaseCheckForChannel(build, channel)
	for _, id := range []string{build.ArtifactUploadID, build.ChecksumUploadID} {
		upload, err := s.store.ReadUpload(id)
		if err != nil || !uploadAvailable(&upload, time.Now().UTC()) {
			check.Checks = append(check.Checks, releaseCheckItem("preview.output-available", "preview", "候选输出未过期且可下载", false, "candidate output is missing or expired"))
			check.PreviewReady, check.ReleaseReady = false, false
			check.BlockingCount++
			break
		}
	}
	writeJSON(w, http.StatusOK, check)
}

func (s Server) getBuildReproducibilityReport(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	report, err := s.reproducibilityReport(build, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// getRunnerE2EEvidence exposes the minimum, non-secret control-plane evidence
// required by the auth-enabled Runner live gate. It deliberately does not expose
// execution credentials, scheduler logs, or raw runner logs.
func (s Server) getRunnerE2EEvidence(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	final, checksum := domain.UploadRecord{}, domain.UploadRecord{}
	if build.ArtifactUploadID != "" {
		final, err = s.store.ReadUpload(build.ArtifactUploadID)
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
	}
	if build.ChecksumUploadID != "" {
		checksum, err = s.store.ReadUpload(build.ChecksumUploadID)
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, runnerE2EEvidence(build, final, checksum, s.authEnabled()))
}

func (s Server) exportBuildReleaseEvidenceArchive(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	generatedAt := time.Now().UTC()
	report, err := s.reproducibilityReport(build, generatedAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	deliveries, err := s.store.ListNotificationDeliveries(domain.NotificationDeliveryFilter{BuildID: build.ID, Limit: 200})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	archive, err := buildReleaseEvidenceArchive(report, build.AutomationWorkflowSnapshot, build.AutomationNodeRuns, deliveries, s.auditKey, s.auditKeyID, generatedAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if s.artifacts != nil {
		archiveURI, err := s.artifacts.ReleaseEvidenceArchiveURI(archive.Digest)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		storedAt := time.Now().UTC()
		policy := s.artifacts.AuditArchiveStoragePolicy(storedAt)
		archive.ArchiveURI = archiveURI
		archive.ArchiveStoredAt = &storedAt
		archive.ArchiveRetentionMode = policy.RetentionMode
		archive.ArchiveRetainUntil = policy.RetainUntil
		archive.ArchiveLegalHold = policy.LegalHold
		payload, err := json.Marshal(archive)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if _, err := s.artifacts.SaveReleaseEvidenceArchive(archive.Digest, payload, policy); err != nil {
			s.recordStorageNotification("release_evidence_archive", build.ID, build.ProductID, "Release 证据归档存储失败", "Release 可复现证据无法写入制品存储，需要检查本地磁盘或对象存储。", err)
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "release.evidence.archive.export",
		ResourceType: "release_evidence",
		ResourceID:   archive.Digest,
		BuildID:      build.ID,
		ProductID:    build.ProductID,
		Status:       "success",
		Summary:      "release evidence archive exported",
		Metadata: map[string]string{
			"digest":          archive.Digest,
			"digestAlgorithm": archive.DigestAlgorithm,
			"archiveUri":      archive.ArchiveURI,
			"retentionMode":   archive.ArchiveRetentionMode,
			"legalHold":       archive.ArchiveLegalHold,
			"reproducible":    strconv.FormatBool(archive.Reproducible),
		},
	})
	w.Header().Set("Content-Disposition", `attachment; filename="packaging-release-evidence.json"`)
	writeJSON(w, http.StatusOK, archive)
}

func (s Server) approveBuild(w http.ResponseWriter, r *http.Request) {
	current, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if err := requireCandidateBuild(current); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if current.Status != domain.BuildPendingApproval && current.Status != domain.BuildRejected {
		writeAPIError(w, http.StatusConflict, "BUILD_STATE_CONFLICT", "only pending or rejected candidates can be approved", nil)
		return
	}
	product, err := s.store.ReadProduct(current.ProductID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	updated, err := s.queueCandidateBuild(r, current, product, current.Status, true)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, withReleaseCheckSummary(updated))
}

func (s Server) rejectBuild(w http.ResponseWriter, r *http.Request) {
	updated, err := s.store.UpdateBuild(r.PathValue("id"), func(build *domain.Build) error {
		if err := requireCandidateBuild(*build); err != nil {
			return err
		}
		if build.Status != domain.BuildPendingApproval {
			return buildStateConflict("only pending builds can be rejected")
		}
		build.Status = domain.BuildRejected
		build.UpdatedAt = time.Now().UTC()
		build.Logs = append(build.Logs, logEntryForRequest(r, "system", "build rejected"))
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "build.reject",
		ResourceType: "build",
		ResourceID:   updated.ID,
		BuildID:      updated.ID,
		ProductID:    updated.ProductID,
		Status:       "success",
		Summary:      "build rejected",
	})
	s.writeGitLabBuildStatus(r, updated, "failed", "vela/preview", "Vela preview was rejected")
	writeJSON(w, http.StatusOK, withReleaseCheckSummary(updated))
}

func (s Server) retryBuild(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current, err := s.store.ReadBuild(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if err := requireCandidateBuild(current); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if current.Status != domain.BuildFailed && current.Status != domain.BuildCanceled {
		writeAPIError(w, http.StatusConflict, "BUILD_STATE_CONFLICT", "only failed or canceled builds can be retried", nil)
		return
	}
	product, err := s.store.ReadProduct(current.ProductID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	secretRefs := secret.SecretRefs(current)
	if err := s.enforceSecretReferenceGovernance(secretRefs, time.Now().UTC()); err != nil {
		s.recordBuildSecretGovernanceAudit(r, current, secretRefs, "retry", err)
		writeError(w, http.StatusConflict, err)
		return
	}
	s.recordBuildSecretGovernanceAudit(r, current, secretRefs, "retry", nil)
	prepared, capability, err := s.prepareDispatch(id, current.Status)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	jobID, schedulerLog, err := s.scheduler.Submit(prepared, product, capability)
	if err != nil {
		s.recordSecretResolutionAudit(r, current, secretRefs, "retry", "failed")
		_, _ = s.failDispatch(id, prepared, schedulerLog, err, "retry submission failed")
		writeAPIErrorWithCause(w, http.StatusBadGateway, "SCHEDULER_SUBMIT_FAILED", "", []domain.APIErrorDetail{
			{Message: "scheduler failed to submit build"},
		}, err)
		return
	}
	s.recordSecretResolutionAudit(r, current, secretRefs, "retry", "success")
	updated, err := s.store.UpdateBuild(id, func(build *domain.Build) error {
		if build.Status != domain.BuildDispatching || build.Attempt != prepared.Attempt || build.ExecutionJTI != prepared.ExecutionJTI {
			return buildStateConflict("dispatch was superseded")
		}
		build.Status = domain.BuildQueued
		build.Error = ""
		build.NomadJobID = jobID
		build.SchedulerLog = schedulerLog
		build.UpdatedAt = time.Now().UTC()
		build.Logs = append(build.Logs, logEntryForRequest(r, "system", "build queued for retry"))
		return nil
	})
	if err != nil {
		if s.scheduler != nil && jobID != "" {
			if stopErr := s.scheduler.Stop(jobID); stopErr != nil {
				slog.Warn("rollback nomad job after retry update failure failed", "build_id", id, "nomad_job_id", jobID, "error", stopErr)
			}
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "build.retry",
		ResourceType: "build",
		ResourceID:   updated.ID,
		BuildID:      updated.ID,
		ProductID:    updated.ProductID,
		Status:       "success",
		Summary:      "build queued for retry",
	})
	s.writeGitLabBuildStatus(r, updated, "pending", "vela/preview", "Vela preview retry is queued")
	writeJSON(w, http.StatusOK, withReleaseCheckSummary(updated))
}

func (s Server) cancelBuild(w http.ResponseWriter, r *http.Request) {
	current, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if err := requireCandidateBuild(current); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if current.NomadJobID != "" && (current.Status == domain.BuildQueued || current.Status == domain.BuildRunning) {
		if err := s.scheduler.Stop(current.NomadJobID); err != nil {
			writeAPIErrorWithCause(w, http.StatusBadGateway, "SCHEDULER_STOP_FAILED", "", []domain.APIErrorDetail{
				{Message: "scheduler failed to stop build"},
			}, err)
			return
		}
	}
	now := time.Now().UTC()
	updated, err := s.store.UpdateBuild(r.PathValue("id"), func(build *domain.Build) error {
		switch build.Status {
		case domain.BuildDispatching, domain.BuildQueued, domain.BuildRunning, domain.BuildPendingApproval:
			build.Status = domain.BuildCanceled
			build.CanceledAt = &now
			build.ExecutionJTI = ""
			build.ExecutionExpiresAt = nil
			build.LastHeartbeatAt = nil
			build.UpdatedAt = now
			build.Logs = appendBuildLogForRequest(build.Logs, r, "system", "build canceled")
			return nil
		default:
			return buildStateConflict("only pending, dispatching, queued, or running builds can be canceled")
		}
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "build.cancel",
		ResourceType: "build",
		ResourceID:   updated.ID,
		BuildID:      updated.ID,
		ProductID:    updated.ProductID,
		Status:       "success",
		Summary:      "build canceled",
	})
	s.writeGitLabBuildStatus(r, updated, "canceled", "vela/preview", "Vela preview was canceled")
	writeJSON(w, http.StatusOK, withReleaseCheckSummary(updated))
}

func (s Server) getBuildLogs(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, logsWithSequence(build.Logs))
}

func (s Server) appendBuildLog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	claims := domain.ExecutionClaims{}
	if s.authEnabled() {
		var err error
		claims, err = s.authorizeExecution(r, id, domain.BuildRunning)
		if err != nil {
			writeErrorText(w, http.StatusForbidden, err.Error())
			return
		}
	}
	var request domain.BuildLogRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if request.Source == "" {
		request.Source = "runner"
	}
	if s.authEnabled() {
		request.Source = claims.RunnerID
	}
	updated, err := s.store.UpdateBuild(r.PathValue("id"), func(build *domain.Build) error {
		build.Logs = appendBuildLogForRequest(build.Logs, r, request.Source, request.Message)
		build.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, updated.Logs)
}

func (s Server) streamBuildLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErrorText(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}

	sent := 0
	sendNew := func() error {
		build, err := s.store.ReadBuild(id)
		if err != nil {
			return err
		}
		logs := logsWithSequence(build.Logs)
		for sent < len(logs) {
			payload, err := json.Marshal(logs[sent])
			if err != nil {
				return err
			}
			_, _ = w.Write([]byte("event: log\n"))
			_, _ = w.Write([]byte("data: "))
			_, _ = w.Write(payload)
			_, _ = w.Write([]byte("\n\n"))
			sent++
		}
		flusher.Flush()
		return nil
	}

	if err := sendNew(); err != nil {
		writeSSEError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", err.Error())
		flusher.Flush()
		return
	}
	if r.URL.Query().Get("follow") != "true" {
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if err := sendNew(); err != nil {
				writeSSEError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", err.Error())
				flusher.Flush()
				return
			}
		}
	}
}

func (s Server) prepareDispatch(id, expectedState string) (domain.Build, string, error) {
	if s.authEnabled() && strings.TrimSpace(s.executionHMACKey) == "" {
		return domain.Build{}, "", errors.New("RUNNER_EXECUTION_HMAC_KEY is required when AUTH_ENABLED=true")
	}
	outputProviderID := ""
	if provider, ok := s.artifacts.(interface{ OutputProviderID() string }); ok {
		outputProviderID = provider.OutputProviderID()
	}
	var prepared domain.Build
	now := time.Now().UTC()
	ttl := s.executionCapabilityTTL
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	jti, err := newExecutionJTI()
	if err != nil {
		return domain.Build{}, "", err
	}
	prepared, err = s.store.UpdateBuild(id, func(build *domain.Build) error {
		if build.Status != expectedState {
			return buildStateConflict("build is no longer dispatchable")
		}
		if build.Kind == domain.BuildKindReleaseRepackage && build.Attempt != 0 {
			return buildStateConflict("repackage task has already been dispatched")
		}
		resetAttemptOutput(build, now)
		build.OutputProviderID = outputProviderID
		build.Attempt++
		build.Status = domain.BuildDispatching
		build.RunnerID = fmt.Sprintf("nomad-%s-a%d", build.ID, build.Attempt)
		build.NomadJobID = ""
		build.DispatchStartedAt = &now
		build.ExecutionJTI = jti
		expiry := now.Add(ttl)
		build.ExecutionExpiresAt = &expiry
		build.LastHeartbeatAt = nil
		build.UpdatedAt = now
		build.Logs = append(build.Logs, domain.BuildLog{Time: now, Source: "system", Message: "dispatch prepared"})
		return nil
	})
	if err != nil {
		return domain.Build{}, "", err
	}
	if !s.authEnabled() {
		return prepared, "", nil
	}
	capability, err := issueExecutionCapability(s.executionHMACKey, domain.ExecutionClaims{BuildID: prepared.ID, Attempt: prepared.Attempt, Target: prepared.Target, RunnerID: prepared.RunnerID, JTI: prepared.ExecutionJTI, IssuedAt: now, ExpiresAt: *prepared.ExecutionExpiresAt})
	return prepared, capability, err
}

func (s Server) failDispatch(id string, prepared domain.Build, schedulerLog string, submitErr error, message string) (domain.Build, error) {
	return s.store.UpdateBuild(id, func(build *domain.Build) error {
		if build.Status != domain.BuildDispatching || build.Attempt != prepared.Attempt || build.ExecutionJTI != prepared.ExecutionJTI {
			return buildStateConflict("dispatch was superseded")
		}
		build.Status = domain.BuildFailed
		build.Error = submitErr.Error()
		build.SchedulerLog = schedulerLog
		build.NomadJobID = ""
		build.DispatchStartedAt = nil
		build.ExecutionJTI = ""
		build.ExecutionExpiresAt = nil
		build.LastHeartbeatAt = nil
		build.UpdatedAt = time.Now().UTC()
		build.Logs = append(build.Logs, domain.BuildLog{Time: build.UpdatedAt, Source: "system", Message: message + ": " + submitErr.Error()})
		return nil
	})
}

func (s Server) authorizeExecution(r *http.Request, id, requiredState string) (domain.ExecutionClaims, error) {
	if !s.authEnabled() {
		return domain.ExecutionClaims{}, nil
	}
	claims, err := verifyExecutionCapability(s.executionHMACKey, r.Header.Get("X-Runner-Execution"), time.Now().UTC())
	if err != nil {
		return domain.ExecutionClaims{}, err
	}
	if claims.BuildID != id {
		return domain.ExecutionClaims{}, errors.New("execution capability build mismatch")
	}
	build, err := s.store.ReadBuild(id)
	if err != nil {
		return domain.ExecutionClaims{}, err
	}
	if build.Status != requiredState || build.Attempt != claims.Attempt || build.Target != claims.Target || build.RunnerID != claims.RunnerID || build.ExecutionJTI != claims.JTI || build.ExecutionExpiresAt == nil || build.ExecutionExpiresAt.Unix() != claims.ExpiresAt.Unix() {
		return domain.ExecutionClaims{}, errors.New("execution capability is fenced")
	}
	return claims, nil
}

func (s Server) claimRunnerTask(w http.ResponseWriter, r *http.Request) {
	var request domain.RunnerClaimRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	if id == "" { // The target-wide endpoint remains only for auth-disabled local acceptance.
		if request.RunnerID == "" {
			writeErrorText(w, http.StatusBadRequest, "runnerId is required")
			return
		}
		if s.authEnabled() {
			writeErrorText(w, http.StatusNotFound, "build-scoped claim is required")
			return
		}
		requestID, correlationID := requestIDs(r)
		build, ok, err := s.store.ClaimBuild(request.Target, request.RunnerID, requestID, correlationID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if !ok {
			writeJSON(w, http.StatusNoContent, nil)
			return
		}
		writeJSON(w, http.StatusOK, withReleaseCheckSummary(build))
		return
	}
	claims, err := s.authorizeExecution(r, id, domain.BuildQueued)
	if err != nil {
		writeErrorText(w, http.StatusForbidden, err.Error())
		return
	}
	updated, err := s.store.UpdateBuild(id, func(build *domain.Build) error {
		if build.RunnerID != claims.RunnerID || build.Status != domain.BuildQueued {
			return buildStateConflict("execution no longer claimable")
		}
		now := time.Now().UTC()
		build.Status = domain.BuildRunning
		build.LastHeartbeatAt = &now
		build.UpdatedAt = now
		build.Logs = append(build.Logs, logEntryForRequest(r, claims.RunnerID, "claimed by runner"))
		return nil
	})
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, withReleaseCheckSummary(updated))
}

func (s Server) uploadRunnerFinal(w http.ResponseWriter, r *http.Request) {
	s.uploadRunnerOutput(w, r, "final")
}

func (s Server) uploadRunnerChecksum(w http.ResponseWriter, r *http.Request) {
	s.uploadRunnerOutput(w, r, "checksum")
}

func (s Server) uploadRunnerOutput(w http.ResponseWriter, r *http.Request, kind string) {
	id := r.PathValue("id")
	claims, err := s.authorizeExecution(r, id, domain.BuildRunning)
	if err != nil {
		writeErrorText(w, http.StatusForbidden, err.Error())
		return
	}
	if !s.parseBoundedUpload(w, r) {
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	defer file.Close()
	if kind == "checksum" && header.Size > 4096 {
		writeErrorText(w, http.StatusBadRequest, "checksum exceeds 4 KiB")
		return
	}
	if s.artifacts == nil {
		writeErrorText(w, http.StatusInternalServerError, "artifact store is not configured")
		return
	}
	build, err := s.store.ReadBuild(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	attempt := build.Attempt
	runnerID := build.RunnerID
	if s.authEnabled() {
		attempt = claims.Attempt
		runnerID = claims.RunnerID
	}
	if build.Status != domain.BuildRunning || build.Attempt != attempt {
		writeErrorText(w, http.StatusConflict, "execution no longer accepts output")
		return
	}
	if (kind == "final" && build.ArtifactUploadID != "") || (kind == "checksum" && build.ChecksumUploadID != "") {
		writeErrorText(w, http.StatusConflict, kind+" artifact already uploaded")
		return
	}
	var final domain.UploadRecord
	if kind == "checksum" {
		if build.ArtifactUploadID == "" {
			writeErrorText(w, http.StatusConflict, "final artifact must be uploaded first")
			return
		}
		final, err = s.store.ReadUpload(build.ArtifactUploadID)
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
	}
	record, err := s.saveRunnerOutput(build, file, header)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	cleanup := func(cause error, recordSaved bool) {
		if recordSaved {
			if deleteErr := s.store.DeleteUploadRecord(record.ID); deleteErr != nil {
				s.recordAudit(r, domain.AuditEvent{Action: "runner.output.orphaned", ResourceType: "upload", ResourceID: record.ID, BuildID: id, UploadID: record.ID, Status: "failure", Summary: "runner output rejected but binding record cleanup failed", Metadata: map[string]string{"kind": kind, "cause": cause.Error(), "cleanupError": deleteErr.Error()}})
				return
			}
		}
		if deleteErr := s.deleteArtifactUpload(record); deleteErr != nil {
			s.recordAudit(r, domain.AuditEvent{Action: "runner.output.orphaned", ResourceType: "upload", ResourceID: record.ID, BuildID: id, UploadID: record.ID, Status: "failure", Summary: "runner output rejected and object cleanup failed", Metadata: map[string]string{"kind": kind, "cause": cause.Error(), "cleanupError": deleteErr.Error()}})
			return
		}
		s.recordAudit(r, domain.AuditEvent{Action: "runner.output.rejected", ResourceType: "upload", ResourceID: record.ID, BuildID: id, UploadID: record.ID, Status: "failure", Summary: "runner output rejected and object removed", Metadata: map[string]string{"kind": kind, "cause": cause.Error()}})
	}
	record.BuildID, record.Attempt, record.RunnerID, record.Kind = id, attempt, runnerID, kind
	if kind == "checksum" {
		content, readErr := s.readArtifactUploadRecord(record)
		if readErr != nil || !validChecksum(content, final) {
			cause := errors.New("checksum must exactly match final artifact sha256 and filename")
			cleanup(cause, false)
			writeErrorText(w, http.StatusBadRequest, cause.Error())
			return
		}
		record.ParentUploadID = final.ID
	}
	if err := s.store.SaveUploadRecord(record); err != nil {
		cleanup(err, false)
		writeError(w, http.StatusConflict, err)
		return
	}
	_, err = s.store.UpdateBuild(id, func(build *domain.Build) error {
		if build.Status != domain.BuildRunning || build.Attempt != attempt {
			return buildStateConflict("execution no longer accepts output")
		}
		if kind == "final" {
			if build.ArtifactUploadID != "" {
				return buildStateConflict("final artifact already uploaded")
			}
			build.ArtifactUploadID = record.ID
		} else {
			if build.ChecksumUploadID != "" {
				return buildStateConflict("checksum already uploaded")
			}
			build.ChecksumUploadID = record.ID
		}
		build.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		cleanup(err, true)
		writeError(w, http.StatusConflict, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{Action: "runner.output.bind", ResourceType: "upload", ResourceID: record.ID, BuildID: id, UploadID: record.ID, Status: "success", Summary: "runner output bound to build attempt", Metadata: map[string]string{"kind": kind, "attempt": strconv.Itoa(claims.Attempt)}})
	writeJSON(w, http.StatusCreated, record)
}

func validChecksum(content []byte, final domain.UploadRecord) bool {
	line := strings.TrimSuffix(string(content), "\n")
	return line == final.SHA256+"  "+final.FileName
}

func (s Server) readArtifactUpload(id string) ([]byte, error) {
	record, err := s.store.ReadUpload(id)
	if err != nil {
		return nil, err
	}
	return s.readArtifactUploadRecord(record)
}

func (s Server) readArtifactUploadRecord(record domain.UploadRecord) ([]byte, error) {
	if record.Location != nil {
		reader, ok := s.artifacts.(interface {
			ReadUploadRecord(domain.UploadRecord) ([]byte, error)
		})
		if !ok {
			return nil, errors.New("artifact store does not support explicit upload locations")
		}
		return reader.ReadUploadRecord(record)
	}
	if reader, ok := s.artifacts.(interface{ ReadUpload(string) ([]byte, error) }); ok {
		return reader.ReadUpload(record.ID)
	}
	return nil, errors.New("artifact store does not support readback verification")
}

func (s Server) verifyRunnerOutputs(buildID string) error {
	build, err := s.store.ReadBuild(buildID)
	if err != nil {
		return err
	}
	if build.ArtifactUploadID == "" || build.ChecksumUploadID == "" {
		return errors.New("successful completion requires final artifact and checksum")
	}
	final, err := s.store.ReadUpload(build.ArtifactUploadID)
	if err != nil {
		return err
	}
	checksum, err := s.store.ReadUpload(build.ChecksumUploadID)
	if err != nil {
		return err
	}
	if final.BuildID != build.ID || final.Attempt != build.Attempt || final.RunnerID != build.RunnerID || final.Kind != "final" || checksum.BuildID != build.ID || checksum.Attempt != build.Attempt || checksum.RunnerID != build.RunnerID || checksum.Kind != "checksum" || checksum.ParentUploadID != final.ID {
		return errors.New("output ownership does not match current build attempt")
	}
	if build.OutputProviderID != "" && (final.Location == nil || checksum.Location == nil || final.Location.ProviderID != build.OutputProviderID || checksum.Location.ProviderID != build.OutputProviderID) {
		return errors.New("output storage does not match pinned attempt provider")
	}
	payload, err := s.readArtifactUpload(final.ID)
	if err != nil {
		return errors.New("cannot read final artifact from artifact store")
	}
	digest := sha256.Sum256(payload)
	if int64(len(payload)) != final.Size || !strings.EqualFold(hex.EncodeToString(digest[:]), final.SHA256) {
		return errors.New("final artifact readback integrity mismatch")
	}
	checksumPayload, err := s.readArtifactUpload(checksum.ID)
	if err != nil {
		return errors.New("cannot read checksum from artifact store")
	}
	if !validChecksum(checksumPayload, final) {
		return errors.New("checksum readback does not match final artifact")
	}
	return nil
}

func (s Server) completeRunnerTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.authEnabled() {
		if _, err := s.authorizeExecution(r, id, domain.BuildRunning); err != nil {
			writeErrorText(w, http.StatusForbidden, err.Error())
			return
		}
	}
	var request domain.RunnerCompleteRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	status := domain.BuildSucceeded
	if request.Status == domain.BuildFailed {
		status = domain.BuildFailed
	}
	var verifiedAt time.Time
	var verifiedFinal domain.UploadRecord
	var integrityErr error
	if status == domain.BuildSucceeded {
		build, err := s.store.ReadBuild(id)
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		if s.authEnabled() || build.Kind == domain.BuildKindReleaseRepackage || build.ArtifactUploadID != "" || build.ChecksumUploadID != "" {
			if err := s.verifyRunnerOutputs(id); err != nil {
				writeErrorText(w, http.StatusConflict, err.Error())
				return
			}
			verifiedFinal, err = s.store.ReadUpload(build.ArtifactUploadID)
			if err != nil {
				writeError(w, http.StatusConflict, err)
				return
			}
			verifiedAt = time.Now().UTC()
		}
	}

	updated, err := s.store.UpdateBuild(id, func(build *domain.Build) error {
		if build.Status != domain.BuildRunning {
			return buildStateConflict("only running builds can be completed")
		}
		if status == domain.BuildSucceeded && build.Kind == domain.BuildKindReleaseRepackage {
			lockHash, err := domain.CanonicalBuildLockHash(build.BuildLock)
			if err != nil {
				return err
			}
			docsHash := ""
			if build.ReleaseDocs != nil {
				docsHash, err = build.ReleaseDocs.CanonicalSHA256()
				if err != nil {
					return err
				}
			}
			if request.BuildLockHash != lockHash || docsHash == "" || request.ReleaseDocsSHA256 != docsHash || docsHash != build.ReleaseDocsSHA256 || !request.SmokeVerified || verifiedFinal.ID == "" {
				integrityErr = apperr.Business("REPACKAGE_INTEGRITY_MISMATCH", "repackage lock, document, smoke or verified output evidence did not match")
				status = domain.BuildFailed
				request.Error = "REPACKAGE_INTEGRITY_MISMATCH"
			}
			if integrityErr == nil {
				build.BuildLockHash = request.BuildLockHash
				build.SmokeVerified = true
			}
		}
		if status == domain.BuildSucceeded && build.Target == "windows" {
			if request.WindowsSigned != nil {
				if build.WindowsSigningRequested && !*request.WindowsSigned {
					integrityErr = apperr.Business("WINDOWS_SIGNING_REQUIRED_BUT_NOT_APPLIED", "Windows code signing was requested for this build but was not applied by the runner")
					status = domain.BuildFailed
					request.Error = "WINDOWS_SIGNING_REQUIRED_BUT_NOT_APPLIED"
					build.WindowsSigningApplied = false
					build.WindowsSigningStatus = "unsigned"
				} else if *request.WindowsSigned {
					build.WindowsSigningApplied = true
					build.WindowsSigningStatus = "signed"
				} else {
					build.WindowsSigningApplied = false
					build.WindowsSigningStatus = "skipped"
				}
			} else if !build.WindowsSigningRequested {
				build.WindowsSigningApplied = false
				build.WindowsSigningStatus = "skipped"
			} else {
				build.WindowsSigningApplied = false
				build.WindowsSigningStatus = "unsigned"
			}
		}
		build.Status = status
		build.Error = request.Error
		build.UpdatedAt = time.Now().UTC()
		if status == domain.BuildSucceeded {
			if verifiedFinal.ID != "" {
				// verifyRunnerOutputs and the final record were read before this store
				// update, avoiding nested JSONStore locking in the mutation callback.
				build.ArtifactURI = verifiedFinal.URI
				build.DownloadURL = verifiedFinal.DownloadURL
				build.ArtifactSHA256 = verifiedFinal.SHA256
				build.ArtifactSize = verifiedFinal.Size
				build.ArtifactVerifiedAt = &verifiedAt
				build.ArtifactVerificationStatus = "verified"
				build.Logs = append(build.Logs, logEntryForRequest(r, build.RunnerID, "build completed successfully"))
			} else {
				// Legacy development compatibility only; release gates remain verified-binding only.
				build.ArtifactURI, build.DownloadURL = request.ArtifactURI, request.DownloadURL
				build.ArtifactVerificationStatus = "legacy-unverified"
				build.Logs = append(build.Logs, logEntryForRequest(r, "runner", "build completed successfully"))
			}
		} else {
			build.Logs = append(build.Logs, logEntryForRequest(r, firstNonEmpty(build.RunnerID, "runner"), "build failed: "+request.Error))
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if s.scheduler != nil && updated.NomadJobID != "" && (updated.Status == domain.BuildSucceeded || updated.Status == domain.BuildFailed) {
		if cleanupErr := s.scheduler.CleanupJobVariable(updated.NomadJobID); cleanupErr != nil {
			slog.Warn("cleanup nomad job variable failed", "build_id", updated.ID, "nomad_job_id", updated.NomadJobID, "error", cleanupErr)
		}
	}
	if err := s.CompleteProductReleaseRepackage(updated); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if updated.Status == domain.BuildSucceeded && candidateBuild(updated) {
		s.recordBuildNotification("build.preview_ready", "info", "候选构建已完成",
			buildNotificationMessage(updated, "构建器已产出候选安装包，可前往核验或发起发布。"),
			updated, map[string]string{"artifactUri": updated.ArtifactURI, "downloadUrl": updated.DownloadURL})
	}
	if updated.Status == domain.BuildFailed {
		s.recordBuildNotification("build.failed", "critical", "构建失败",
			buildNotificationMessage(updated, "构建失败："+firstNonEmpty(updated.Error, "构建器未提供错误详情。")),
			updated, map[string]string{"error": updated.Error})
	}
	if updated.Status == domain.BuildSucceeded {
		s.writeGitLabBuildStatus(r, updated, "success", "vela/preview", "Vela preview artifact is ready for validation")
	} else {
		s.writeGitLabBuildStatus(r, updated, "failed", "vela/preview", "Vela preview build failed")
	}
	if integrityErr != nil {
		writeError(w, http.StatusUnprocessableEntity, integrityErr)
		return
	}
	writeJSON(w, http.StatusOK, withReleaseCheckSummary(updated))
}

func (s Server) downloadRunnerInput(w http.ResponseWriter, r *http.Request) {
	id, uploadID := r.PathValue("id"), r.PathValue("uploadId")
	if s.authEnabled() {
		if _, err := s.authorizeExecution(r, id, domain.BuildRunning); err != nil {
			writeErrorText(w, http.StatusForbidden, err.Error())
			return
		}
	}
	build, err := s.store.ReadBuild(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	var lockedURI, lockedSHA string
	for index := range build.BuildLock.Components {
		component := &build.BuildLock.Components[index]
		if component.Source.UploadID == uploadID && (strings.HasPrefix(component.URI, "local-upload://"+uploadID+"/") || component.Source.Kind == "manual-upload") && strings.TrimSpace(component.SHA256) != "" {
			lockedURI = component.URI
			lockedSHA = component.SHA256
			break
		}
	}
	if lockedURI == "" && build.BuildLock.WindowsInstaller != nil && build.BuildLock.WindowsInstaller.Metadata != nil &&
		build.BuildLock.WindowsInstaller.Metadata.IconUploadID == uploadID &&
		strings.TrimSpace(build.BuildLock.WindowsInstaller.IconURI) != "" &&
		strings.TrimSpace(build.BuildLock.WindowsInstaller.IconSHA256) != "" {
		lockedURI = build.BuildLock.WindowsInstaller.IconURI
		lockedSHA = build.BuildLock.WindowsInstaller.IconSHA256
	}
	if lockedURI == "" {
		writeErrorText(w, http.StatusForbidden, "upload is not locked for this build")
		return
	}
	upload, err := s.store.ReadUpload(uploadID)
	if err != nil || upload.URI != lockedURI || !strings.EqualFold(upload.SHA256, lockedSHA) {
		writeErrorText(w, http.StatusForbidden, "locked upload integrity mismatch")
		return
	}
	if s.artifacts == nil {
		writeErrorText(w, http.StatusNotFound, "artifact store unavailable")
		return
	}
	if err := s.serveArtifactUpload(w, r, upload); err != nil {
		writeError(w, http.StatusNotFound, err)
	}
}

type resolvedComponentStore interface {
	ServeResolvedComponent(w http.ResponseWriter, r *http.Request, component domain.ResolvedComponent) error
}

func (s Server) downloadRunnerComponent(w http.ResponseWriter, r *http.Request) {
	buildID, componentID := r.PathValue("id"), r.PathValue("componentId")
	if s.authEnabled() {
		if _, err := s.authorizeExecution(r, buildID, domain.BuildRunning); err != nil {
			writeErrorText(w, http.StatusForbidden, err.Error())
			return
		}
	}
	build, err := s.store.ReadBuild(buildID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if build.Status != domain.BuildRunning {
		writeAPIError(w, http.StatusConflict, "BUILD_STATE_CONFLICT", "component inputs are available only while the build is running", nil)
		return
	}
	var locked *domain.ResolvedComponent
	for index := range build.BuildLock.Components {
		component := &build.BuildLock.Components[index]
		uri := strings.ToLower(strings.TrimSpace(component.URI))
		isS3Component := strings.HasPrefix(uri, "s3://") || strings.HasPrefix(uri, "minio://")
		if component.ID == componentID && (component.SourceIdentity != nil || isS3Component) && strings.TrimSpace(component.SHA256) != "" {
			locked = component
			break
		}
	}
	if locked == nil {
		writeErrorText(w, http.StatusForbidden, "component is not locked for this build")
		return
	}
	if isGitLabComponentSource(locked.Source.Kind) {
		if err := s.enforceConfiguredSecretReferenceGovernance(s.gitLabProviderCredentialRef(), time.Now().UTC()); err != nil {
			s.recordRuntimeSecretGovernanceFailure(r, locked.SourceIdentity.ProviderID, "runner_component_download", err)
			writeError(w, http.StatusConflict, err)
			return
		}
	}
	if locked.Source.Kind == "manual-upload" && strings.TrimSpace(locked.Source.UploadID) != "" {
		upload, err := s.store.ReadUpload(locked.Source.UploadID)
		if err != nil || upload.URI != locked.URI || !strings.EqualFold(upload.SHA256, locked.SHA256) {
			writeErrorText(w, http.StatusForbidden, "locked upload integrity mismatch")
			return
		}
		if s.artifacts == nil {
			writeErrorText(w, http.StatusNotFound, "artifact store unavailable")
			return
		}
		if err := s.serveArtifactUpload(w, r, upload); err != nil {
			writeError(w, http.StatusNotFound, err)
		}
		return
	}
	if locked.Source.Kind == "component-version" {
		s.serveLockedCatalogComponent(w, r, *locked)
		return
	}
	if locked.Source.Kind == "oci-image" {
		if err := s.ociService().ServeComponent(w, r, *locked); err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
		s.recordAudit(r, domain.AuditEvent{
			Action: "runner.component.download", ResourceType: "component", ResourceID: locked.ID,
			BuildID: build.ID, Status: "success", Summary: "runner downloaded digest-locked OCI component through conductor",
			Metadata: map[string]string{"providerId": locked.SourceIdentity.ProviderID, "sha256": locked.SHA256},
		})
		return
	}
	componentStore, ok := s.artifacts.(resolvedComponentStore)
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "SOURCE_PROVIDER_UNAVAILABLE", "Component input proxy is unavailable", nil)
		return
	}
	if err := componentStore.ServeResolvedComponent(w, r, *locked); err != nil {
		writeAPIErrorWithCause(w, http.StatusBadGateway, "COMPONENT_INPUT_DOWNLOAD_FAILED", "Locked component could not be downloaded", nil, err)
		return
	}
	providerID := ""
	if locked.SourceIdentity != nil {
		providerID = locked.SourceIdentity.ProviderID
	}
	s.recordAudit(r, domain.AuditEvent{
		Action: "runner.component.download", ResourceType: "component", ResourceID: locked.ID,
		BuildID: build.ID, Status: "success", Summary: "runner downloaded locked component through conductor",
		Metadata: map[string]string{"providerId": providerID, "sha256": locked.SHA256},
	})
}

func (s Server) runnerHeartbeat(w http.ResponseWriter, r *http.Request) {
	var request domain.RunnerHeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	if id == "" {
		if s.authEnabled() {
			writeErrorText(w, http.StatusNotFound, "build-scoped heartbeat is required")
			return
		}
		id = request.BuildID
	}
	if id == "" {
		writeErrorText(w, http.StatusBadRequest, "build id is required")
		return
	}
	claims := domain.ExecutionClaims{}
	if s.authEnabled() {
		var err error
		claims, err = s.authorizeExecution(r, id, domain.BuildRunning)
		if err != nil {
			writeErrorText(w, http.StatusForbidden, err.Error())
			return
		}
	}
	message := "heartbeat"
	if request.Message != "" {
		message += ": " + request.Message
	}
	_, err := s.store.UpdateBuild(id, func(build *domain.Build) error {
		now := time.Now().UTC()
		build.LastHeartbeatAt = &now
		build.Logs = appendBuildLogForRequest(build.Logs, r, firstNonEmpty(claims.RunnerID, request.RunnerID), message)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s Server) listRunners(w http.ResponseWriter, r *http.Request) {
	builds, err := s.store.ListBuilds()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, runnerStatuses(builds, time.Now().UTC()))
}

func (s Server) listUploads(w http.ResponseWriter, r *http.Request) {
	records, err := s.store.ListUploads()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	now := time.Now().UTC()
	for index := range records {
		records[index] = normalizeUploadRecord(records[index], now)
	}
	writeJSON(w, http.StatusOK, records)
}

func (s Server) listAuditEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.store.ListAuditEvents(auditEventFilterFromRequest(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (s Server) exportAuditArchive(w http.ResponseWriter, r *http.Request) {
	filter := auditEventFilterFromRequest(r)
	events, err := s.store.ListAuditEvents(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	archive, err := buildAuditArchive(filter, events, s.auditKey, s.auditKeyID, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if s.artifacts != nil {
		archiveURI, err := s.artifacts.AuditArchiveURI(archive.Digest)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		storedAt := time.Now().UTC()
		policy := s.artifacts.AuditArchiveStoragePolicy(storedAt)
		archive.ArchiveURI = archiveURI
		archive.ArchiveStoredAt = &storedAt
		archive.ArchiveRetentionMode = policy.RetentionMode
		archive.ArchiveRetainUntil = policy.RetainUntil
		archive.ArchiveLegalHold = policy.LegalHold
		payload, err := json.Marshal(archive)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if _, err := s.artifacts.SaveAuditArchive(archive.Digest, payload, policy); err != nil {
			s.recordStorageNotification("audit_archive", "", "", "审计归档存储失败", "审计归档无法写入制品存储，需要检查本地磁盘或对象存储。", err)
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "audit.archive.export",
		ResourceType: "audit_archive",
		ResourceID:   archive.Digest,
		Status:       "success",
		Summary:      "audit archive exported",
		Metadata: map[string]string{
			"digest":          archive.Digest,
			"eventCount":      strconv.Itoa(archive.EventCount),
			"digestAlgorithm": archive.DigestAlgorithm,
			"archiveUri":      archive.ArchiveURI,
			"retentionMode":   archive.ArchiveRetentionMode,
			"legalHold":       archive.ArchiveLegalHold,
		},
	})
	w.Header().Set("Content-Disposition", `attachment; filename="packaging-audit-archive.json"`)
	writeJSON(w, http.StatusOK, archive)
}

func auditEventFilterFromRequest(r *http.Request) domain.AuditEventFilter {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	return domain.AuditEventFilter{
		ResourceType: r.URL.Query().Get("resourceType"),
		ResourceID:   r.URL.Query().Get("resourceId"),
		BuildID:      r.URL.Query().Get("buildId"),
		ProductID:    r.URL.Query().Get("productId"),
		UploadID:     r.URL.Query().Get("uploadId"),
		Action:       r.URL.Query().Get("action"),
		Limit:        limit,
	}
}

func buildAuditArchive(filter domain.AuditEventFilter, events []domain.AuditEvent, hmacKey string, hmacKeyID string, generatedAt time.Time) (domain.AuditArchive, error) {
	payload := struct {
		SchemaVersion string                  `json:"schemaVersion"`
		GeneratedAt   time.Time               `json:"generatedAt"`
		EventCount    int                     `json:"eventCount"`
		Filter        domain.AuditEventFilter `json:"filter"`
		Events        []domain.AuditEvent     `json:"events"`
	}{
		SchemaVersion: "packaging.audit.archive/v1",
		GeneratedAt:   generatedAt,
		EventCount:    len(events),
		Filter:        filter,
		Events:        events,
	}
	canonical, err := json.Marshal(payload)
	if err != nil {
		return domain.AuditArchive{}, err
	}
	sum := sha256.Sum256(canonical)
	digest := hex.EncodeToString(sum[:])
	archive := domain.AuditArchive{
		SchemaVersion:   payload.SchemaVersion,
		GeneratedAt:     payload.GeneratedAt,
		EventCount:      payload.EventCount,
		Filter:          payload.Filter,
		Events:          payload.Events,
		DigestAlgorithm: "sha256",
		Digest:          digest,
	}
	if hmacKey != "" {
		mac := hmac.New(sha256.New, []byte(hmacKey))
		_, _ = mac.Write(canonical)
		archive.SignatureAlgorithm = "hmac-sha256"
		archive.SignatureKeyID = strings.TrimSpace(hmacKeyID)
		archive.Signature = hex.EncodeToString(mac.Sum(nil))
	}
	return archive, nil
}

func buildReleaseEvidenceArchive(report domain.ReproducibilityReport, workflow *domain.AutomationWorkflow, runs []domain.AutomationNodeRun, deliveries []domain.NotificationDelivery, hmacKey string, hmacKeyID string, generatedAt time.Time) (domain.ReleaseEvidenceArchive, error) {
	payload := struct {
		SchemaVersion          string                        `json:"schemaVersion"`
		GeneratedAt            time.Time                     `json:"generatedAt"`
		BuildID                string                        `json:"buildId"`
		ProductID              string                        `json:"productId"`
		Reproducible           bool                          `json:"reproducible"`
		Report                 domain.ReproducibilityReport  `json:"report"`
		AutomationWorkflow     *domain.AutomationWorkflow    `json:"automationWorkflow,omitempty"`
		AutomationNodeRuns     []domain.AutomationNodeRun    `json:"automationNodeRuns,omitempty"`
		NotificationDeliveries []domain.NotificationDelivery `json:"notificationDeliveries,omitempty"`
	}{
		SchemaVersion:          "packaging.release.evidence/v1",
		GeneratedAt:            generatedAt,
		BuildID:                report.BuildID,
		ProductID:              report.ProductID,
		Reproducible:           report.Reproducible,
		Report:                 report,
		AutomationWorkflow:     workflow,
		AutomationNodeRuns:     runs,
		NotificationDeliveries: deliveries,
	}
	canonical, err := json.Marshal(payload)
	if err != nil {
		return domain.ReleaseEvidenceArchive{}, err
	}
	sum := sha256.Sum256(canonical)
	digest := hex.EncodeToString(sum[:])
	archive := domain.ReleaseEvidenceArchive{
		SchemaVersion:          payload.SchemaVersion,
		GeneratedAt:            payload.GeneratedAt,
		BuildID:                payload.BuildID,
		ProductID:              payload.ProductID,
		Reproducible:           payload.Reproducible,
		Report:                 payload.Report,
		AutomationWorkflow:     payload.AutomationWorkflow,
		AutomationNodeRuns:     payload.AutomationNodeRuns,
		NotificationDeliveries: payload.NotificationDeliveries,
		DigestAlgorithm:        "sha256",
		Digest:                 digest,
	}
	if hmacKey != "" {
		mac := hmac.New(sha256.New, []byte(hmacKey))
		_, _ = mac.Write(canonical)
		archive.SignatureAlgorithm = "hmac-sha256"
		archive.SignatureKeyID = strings.TrimSpace(hmacKeyID)
		archive.Signature = hex.EncodeToString(mac.Sum(nil))
	}
	return archive, nil
}

func (s Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	cursor, err := decodeNotificationCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid notification cursor", nil)
		return
	}
	reader := notificationReader(r)
	notifications, err := s.store.ListNotifications(domain.NotificationFilter{
		Reader:       &reader,
		Before:       cursor,
		Type:         r.URL.Query().Get("type"),
		Severity:     r.URL.Query().Get("severity"),
		ResourceType: r.URL.Query().Get("resourceType"),
		ResourceID:   r.URL.Query().Get("resourceId"),
		BuildID:      r.URL.Query().Get("buildId"),
		ProductID:    r.URL.Query().Get("productId"),
		UploadID:     r.URL.Query().Get("uploadId"),
		RunnerID:     r.URL.Query().Get("runnerId"),
		ReadStatus:   normalizedReadStatus(r.URL.Query().Get("read")),
		Limit:        limit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	unread, err := s.store.CountNotifications(domain.NotificationFilter{Reader: &reader, ReadStatus: "unread"})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("X-Vela-Unread-Count", strconv.FormatInt(unread, 10))
	if len(notifications) == limit {
		w.Header().Set("X-Vela-Next-Cursor", encodeNotificationCursor(notifications[len(notifications)-1]))
	}
	writeJSON(w, http.StatusOK, notifications)
}

func (s Server) markNotificationRead(w http.ResponseWriter, r *http.Request) {
	notification, err := s.store.MarkNotificationRead(r.PathValue("id"), notificationReader(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, notification)
}

func (s Server) markAllNotificationsRead(w http.ResponseWriter, r *http.Request) {
	notifications, err := s.store.MarkAllNotificationsRead(notificationReader(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, notifications)
}

func (s Server) uploadArtifact(w http.ResponseWriter, r *http.Request) {
	if !s.parseBoundedUpload(w, r) {
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	defer file.Close()

	if s.artifacts == nil {
		err := errors.New("artifact store is not configured")
		s.recordStorageNotification("upload", "", "", "制品存储未配置", "上传制品前需要配置可用的制品存储。", err)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	record, err := s.artifacts.SaveUpload(file, header)
	if err != nil {
		s.recordStorageNotification("upload", "", "", "制品上传失败", "制品无法写入存储，需要检查本地磁盘或对象存储。", err)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	record = applyUploadMetadata(record, r)
	if err := s.store.SaveUploadRecord(record); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "upload.create",
		ResourceType: "upload",
		ResourceID:   record.ID,
		UploadID:     record.ID,
		ProductID:    record.Metadata["productId"],
		Status:       "success",
		Summary:      "artifact uploaded",
		Metadata: map[string]string{
			"fileName":       record.FileName,
			"sha256":         record.SHA256,
			"downloadPolicy": record.DownloadPolicy,
		},
	})
	writeJSON(w, http.StatusCreated, record)
}

func (s Server) downloadUpload(w http.ResponseWriter, r *http.Request) {
	record, err := s.store.ReadUpload(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	now := time.Now().UTC()
	record = normalizeUploadRecord(record, now)
	if uploadRetentionStatus(record, now) == "expired" {
		writeAPIError(w, http.StatusGone, "ARTIFACT_EXPIRED", "", nil)
		return
	}
	if !s.authorizeUploadDownload(w, r, record) {
		return
	}
	if s.artifacts == nil {
		err := errors.New("artifact store is not configured")
		s.recordStorageNotification("download", r.PathValue("id"), record.Metadata["productId"], "制品存储未配置", "下载制品前需要配置可用的制品存储。", err)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "upload.download",
		ResourceType: "upload",
		ResourceID:   record.ID,
		UploadID:     record.ID,
		ProductID:    record.Metadata["productId"],
		Status:       "success",
		Summary:      "artifact downloaded",
		Metadata: map[string]string{
			"fileName":       record.FileName,
			"downloadPolicy": record.DownloadPolicy,
			"retention":      record.RetentionStatus,
		},
	})
	if err := s.serveArtifactUpload(w, r, record); err != nil {
		s.recordStorageNotification("download", r.PathValue("id"), record.Metadata["productId"], "制品下载失败", "制品无法从存储读取，需要检查本地磁盘或对象存储。", err)
		writeError(w, http.StatusNotFound, err)
	}
}

func (s Server) authorizeUploadDownload(w http.ResponseWriter, r *http.Request, record domain.UploadRecord) bool {
	if !s.authEnabled() {
		return true
	}
	switch normalizedDownloadPolicy(record.DownloadPolicy) {
	case "public":
		if principal, ok := s.authenticate(r); ok && principal.MustChangePassword {
			writePasswordChangeRequired(w)
			return false
		}
		return true
	case "restricted":
		_, ok := s.requireAuth(w, r, roleOperator, roleAdmin)
		return ok
	default:
		_, ok := s.requireAuth(w, r, roleViewer, roleOperator, roleAdmin)
		return ok
	}
}

func (s Server) recordAudit(r *http.Request, event domain.AuditEvent) {
	if s.store == nil {
		return
	}
	if event.ID == "" {
		event.ID = "aud_" + randomID()
	}
	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	}
	principal := s.auditPrincipal(r)
	if event.ActorID == "" {
		event.ActorID = principal.ID
	}
	if event.ActorRole == "" {
		event.ActorRole = principal.Role
	}
	if event.Status == "" {
		event.Status = "success"
	}
	if event.RequestID == "" {
		event.RequestID = r.Header.Get("X-Request-Id")
	}
	if event.CorrelationID == "" {
		event.CorrelationID = r.Header.Get("X-Correlation-Id")
	}
	if event.Metadata == nil {
		event.Metadata = map[string]string{}
	}
	if err := s.store.SaveAuditEvent(event); err != nil {
		slog.Warn("audit event write failed",
			"error", err,
			"action", event.Action,
			"resource_type", event.ResourceType,
			"resource_id", event.ResourceID,
			"request_id", event.RequestID,
			"correlation_id", event.CorrelationID,
		)
	}
}

func (s Server) recordSecretResolutionAudit(r *http.Request, build domain.Build, refs []string, stage string, status string) {
	if len(refs) == 0 {
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "secret.resolve",
		ResourceType: "secret_resolution",
		ResourceID:   build.ID,
		BuildID:      build.ID,
		ProductID:    build.ProductID,
		Status:       status,
		Summary:      "build secret references resolved for runner submission",
		Metadata: map[string]string{
			"secretCount": strconv.Itoa(len(refs)),
			"secretRefs":  strings.Join(refs, ","),
			"stage":       stage,
			"target":      build.Target,
		},
	})
}

func (s Server) recordBuildNotification(notificationType string, severity string, title string, message string, build domain.Build, metadata map[string]string) {
	notification := domain.Notification{
		ID:           "ntf_" + randomID(),
		CreatedAt:    time.Now().UTC(),
		Type:         notificationType,
		Severity:     severity,
		Title:        notificationErrorText(title),
		Message:      notificationErrorText(message),
		ResourceType: "build",
		ResourceID:   build.ID,
		ProductID:    build.ProductID,
		BuildID:      build.ID,
		ActionURL:    "/builds/" + build.ID,
		Metadata: map[string]string{
			"target":         build.Target,
			"profile":        build.Profile,
			"version":        build.Version,
			"releaseChannel": build.ReleaseChannel,
			"status":         build.Status,
		},
	}
	for key, value := range metadata {
		if value != "" {
			notification.Metadata[key] = notificationErrorText(value)
		}
	}
	if err := s.store.SaveNotification(notification); err != nil {
		slog.Warn("notification write failed",
			"error", err,
			"type", notification.Type,
			"severity", notification.Severity,
			"resource_type", notification.ResourceType,
			"resource_id", notification.ResourceID,
		)
		return
	}
	go s.dispatchNotification(notification)
}

func (s Server) recordStorageNotification(operation string, resourceID string, productID string, title string, message string, cause error) {
	notification := domain.Notification{
		ID:           "ntf_" + randomID(),
		CreatedAt:    time.Now().UTC(),
		Type:         "storage.unavailable",
		Severity:     "critical",
		Title:        notificationErrorText(title),
		Message:      notificationErrorText(message),
		ResourceType: "artifact_store",
		ResourceID:   resourceID,
		ProductID:    productID,
		UploadID:     resourceID,
		ActionURL:    "/uploads",
		Metadata: map[string]string{
			"operation": operation,
			"error":     notificationErrorText(cause.Error()),
		},
	}
	if err := s.store.SaveNotification(notification); err != nil {
		slog.Warn("storage notification write failed",
			"error", err,
			"operation", operation,
			"resource_id", resourceID,
		)
	}
}

func buildNotificationMessage(build domain.Build, suffix string) string {
	parts := []string{build.ProductID, build.Target, build.Profile, build.Version}
	compact := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			compact = append(compact, part)
		}
	}
	if len(compact) == 0 {
		return suffix
	}
	return strings.Join(compact, " / ") + "：" + suffix
}

func normalizedReadStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "read", "true":
		return "read"
	case "unread", "false":
		return "unread"
	default:
		return ""
	}
}

func (s Server) auditPrincipal(r *http.Request) authPrincipal {
	if principal, ok := r.Context().Value(authPrincipalContextKey{}).(authPrincipal); ok && principal.ID != "" {
		return principal
	}
	if !s.authEnabled() {
		return authPrincipal{ID: "system", Role: roleAdmin}
	}
	if principal, ok := s.authenticate(r); ok {
		return principal
	}
	return authPrincipal{ID: "anonymous", Role: ""}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status == http.StatusNoContent {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func writeRawJSON(w http.ResponseWriter, status int, payload json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		logAPIError(w, http.StatusRequestEntityTooLarge, "REQUEST_BODY_TOO_LARGE", err)
		writeAPIError(w, http.StatusRequestEntityTooLarge, "REQUEST_BODY_TOO_LARGE", fmt.Sprintf("request body exceeds maximum allowed size of %d bytes", maxErr.Limit), nil)
		return
	}
	var appErr *apperr.AppError
	if errors.As(err, &appErr) {
		status = appErrorStatus(appErr, status)
		code := firstNonEmpty(appErr.Code, defaultErrorCode(status))
		logAPIError(w, status, code, err)
		writeAPIError(w, status, code, appErr.Message, appErrorDetails(appErr))
		return
	}
	code := defaultErrorCode(status)
	logAPIError(w, status, code, err)
	writeAPIError(w, status, code, "", nil)
}

func writeErrorText(w http.ResponseWriter, status int, message string) {
	writeAPIError(w, status, defaultErrorCode(status), message, nil)
}

func writeAPIErrorWithCause(w http.ResponseWriter, status int, code string, message string, details []domain.APIErrorDetail, cause error) {
	logAPIError(w, status, code, cause)
	writeAPIError(w, status, code, message, details)
}

func writeAPIError(w http.ResponseWriter, status int, code string, message string, details []domain.APIErrorDetail) {
	spec := errorSpecFor(code, status)
	if strings.TrimSpace(message) == "" {
		message = spec.Message
	}
	if code == "" {
		code = spec.Code
	}
	details = enrichErrorDetails(details)
	requestID := w.Header().Get("X-Request-Id")
	if requestID == "" {
		requestID = "req_" + randomID()
		w.Header().Set("X-Request-Id", requestID)
	}
	correlationID := w.Header().Get("X-Correlation-Id")
	if correlationID == "" {
		correlationID = "corr_" + randomID()
		w.Header().Set("X-Correlation-Id", correlationID)
	}
	response := domain.APIErrorResponse{
		Error: domain.APIError{
			Code:          code,
			Status:        status,
			MessageKey:    spec.MessageKey,
			Message:       message,
			Severity:      spec.Severity,
			Category:      spec.Category,
			Retryable:     spec.Retryable,
			UserActionKey: spec.UserActionKey,
			UserAction:    spec.UserAction,
			RequestID:     requestID,
			CorrelationID: correlationID,
			Details:       details,
		},
	}
	for _, detail := range details {
		response.Errors = append(response.Errors, detail.Message)
	}
	writeJSON(w, status, response)
}

func logAPIError(w http.ResponseWriter, status int, code string, err error) {
	if err == nil || !shouldLogAPIError(status) {
		return
	}
	slog.Error("api request failed",
		"error", err,
		"status", status,
		"error_code", code,
		"request_id", w.Header().Get("X-Request-Id"),
		"correlation_id", w.Header().Get("X-Correlation-Id"),
	)
}

func shouldLogAPIError(status int) bool {
	return status >= http.StatusInternalServerError ||
		status == http.StatusBadGateway ||
		status == http.StatusServiceUnavailable ||
		status == http.StatusGatewayTimeout
}

func writeSSEError(w http.ResponseWriter, status int, code string, message string) {
	spec := errorSpecFor(code, status)
	requestID := w.Header().Get("X-Request-Id")
	if requestID == "" {
		requestID = "req_" + randomID()
	}
	correlationID := w.Header().Get("X-Correlation-Id")
	if correlationID == "" {
		correlationID = "corr_" + strings.TrimPrefix(requestID, "req_")
	}
	payload := domain.APIErrorResponse{
		Error: domain.APIError{
			Code:          spec.Code,
			Status:        status,
			MessageKey:    spec.MessageKey,
			Message:       firstNonEmpty(message, spec.Message),
			Severity:      spec.Severity,
			Category:      spec.Category,
			Retryable:     spec.Retryable,
			RequestID:     requestID,
			CorrelationID: correlationID,
		},
	}
	data, _ := json.Marshal(payload)
	_, _ = w.Write([]byte("event: error\n"))
	_, _ = w.Write([]byte("data: "))
	_, _ = w.Write(data)
	_, _ = w.Write([]byte("\n\n"))
}

type errorSpec struct {
	Code          string
	MessageKey    string
	Message       string
	Severity      string
	Category      string
	Retryable     bool
	UserActionKey string
	UserAction    string
}

var errorSpecs = map[string]errorSpec{
	"GITLAB_PROJECT_ALREADY_MANAGED":       {Code: "GITLAB_PROJECT_ALREADY_MANAGED", MessageKey: "errors.gitlab.projectAlreadyManaged", Message: "GitLab project is already managed", Severity: "warning", Category: "business"},
	"GITLAB_PROJECT_IDENTITY_IMMUTABLE":    {Code: "GITLAB_PROJECT_IDENTITY_IMMUTABLE", MessageKey: "errors.gitlab.projectIdentityImmutable", Message: "managed project identity cannot be changed", Severity: "warning", Category: "validation"},
	"GITLAB_PROJECT_DISABLED":              {Code: "GITLAB_PROJECT_DISABLED", MessageKey: "errors.gitlab.projectDisabled", Message: "managed project is disabled", Severity: "warning", Category: "business"},
	"GITLAB_PIPELINE_VARIABLE_FORBIDDEN":   {Code: "GITLAB_PIPELINE_VARIABLE_FORBIDDEN", MessageKey: "errors.gitlab.pipelineVariableForbidden", Message: "pipeline variable is not permitted", Severity: "warning", Category: "security"},
	"GITLAB_PIPELINE_IDENTITY_MISMATCH":    {Code: "GITLAB_PIPELINE_IDENTITY_MISMATCH", MessageKey: "errors.gitlab.pipelineIdentityMismatch", Message: "pipeline does not belong to the managed project", Severity: "error", Category: "security"},
	"GITLAB_JOB_IDENTITY_MISMATCH":         {Code: "GITLAB_JOB_IDENTITY_MISMATCH", MessageKey: "errors.gitlab.jobIdentityMismatch", Message: "job does not belong to the managed pipeline", Severity: "error", Category: "security"},
	"GITLAB_HUB_ALREADY_RUNNING":           {Code: "GITLAB_HUB_ALREADY_RUNNING", MessageKey: "errors.gitlab.hubAlreadyRunning", Message: "GitLab project coordinator is already running", Severity: "warning", Category: "business"},
	"RELEASE_NOT_FOUND":                    {Code: "RELEASE_NOT_FOUND", MessageKey: "errors.release.notFound", Message: "product release was not found", Severity: "warning", Category: "resource"},
	"RELEASE_ALREADY_OPEN":                 {Code: "RELEASE_ALREADY_OPEN", MessageKey: "errors.release.alreadyOpen", Message: "an unfinished release already exists for this version and channel", Severity: "warning", Category: "business"},
	"RELEASE_STATE_CONFLICT":               {Code: "RELEASE_STATE_CONFLICT", MessageKey: "errors.release.stateConflict", Message: "release state does not allow this action", Severity: "warning", Category: "business"},
	"RELEASE_REVISION_CONFLICT":            {Code: "RELEASE_REVISION_CONFLICT", MessageKey: "errors.release.revisionConflict", Message: "release changed; reload before editing", Severity: "warning", Category: "business"},
	"RELEASE_ENGINEERING_NOTES_INCOMPLETE": {Code: "RELEASE_ENGINEERING_NOTES_INCOMPLETE", MessageKey: "errors.release.engineeringNotesIncomplete", Message: "engineering notes require migration and compatibility declarations", Severity: "warning", Category: "validation"},
	"RELEASE_DRIFT_UNACKNOWLEDGED":         {Code: "RELEASE_DRIFT_UNACKNOWLEDGED", MessageKey: "errors.release.driftUnacknowledged", Message: "component drift requires engineering acknowledgement", Severity: "warning", Category: "business"},
	"RELEASE_APPROVAL_SOD_VIOLATION":       {Code: "RELEASE_APPROVAL_SOD_VIOLATION", MessageKey: "errors.release.sodViolation", Message: "stable approval must be independent of creator and QA verifier", Severity: "warning", Category: "security"},
	"REPACKAGE_ALREADY_RUNNING":            {Code: "REPACKAGE_ALREADY_RUNNING", MessageKey: "errors.release.repackageRunning", Message: "a repackage task is already running", Severity: "warning", Category: "business"},
	"REPACKAGE_INTEGRITY_MISMATCH":         {Code: "REPACKAGE_INTEGRITY_MISMATCH", MessageKey: "errors.release.integrityMismatch", Message: "repackage lock, documents, smoke or output evidence did not match", Severity: "error", Category: "business"},
	"BUILD_IN_USE_BY_RELEASE":              {Code: "BUILD_IN_USE_BY_RELEASE", MessageKey: "errors.release.buildInUse", Message: "candidate is referenced by a release", Severity: "warning", Category: "business"},
	"BUILD_KIND_NOT_ELIGIBLE":              {Code: "BUILD_KIND_NOT_ELIGIBLE", MessageKey: "errors.release.buildKindNotEligible", Message: "only candidate builds permit this action", Severity: "warning", Category: "business"},
	"CHANNEL_POINTER_NOT_FOUND":            {Code: "CHANNEL_POINTER_NOT_FOUND", MessageKey: "errors.release.channelNotFound", Message: "channel has no published artifact", Severity: "warning", Category: "resource"},
	"CHANNEL_ROLLBACK_TARGET_INVALID":      {Code: "CHANNEL_ROLLBACK_TARGET_INVALID", MessageKey: "errors.release.rollbackInvalid", Message: "rollback target must be an available historical channel artifact", Severity: "warning", Category: "business"},
	"CHANNEL_TOKEN_INVALID":                {Code: "CHANNEL_TOKEN_INVALID", MessageKey: "errors.release.channelTokenInvalid", Message: "release distribution token is missing or invalid", Severity: "warning", Category: "security"},
	"OCI_REGISTRY_NOT_FOUND":               {Code: "OCI_REGISTRY_NOT_FOUND", MessageKey: "errors.oci.notFound", Message: "OCI registry was not found", Severity: "warning", Category: "resource"},
	"OCI_REGISTRY_INVALID":                 {Code: "OCI_REGISTRY_INVALID", MessageKey: "errors.oci.invalid", Message: "OCI registry configuration is invalid", Severity: "warning", Category: "validation"},
	"OCI_SOURCE_INVALID":                   {Code: "OCI_SOURCE_INVALID", MessageKey: "errors.oci.sourceInvalid", Message: "OCI source is invalid", Severity: "warning", Category: "validation"},
	"OCI_LOCK_INVALID":                     {Code: "OCI_LOCK_INVALID", MessageKey: "errors.oci.lockInvalid", Message: "locked OCI source identity is invalid or changed", Severity: "error", Category: "business"},
	"OCI_REGISTRY_CONFLICT":                {Code: "OCI_REGISTRY_CONFLICT", MessageKey: "errors.oci.conflict", Message: "OCI registry changed concurrently", Severity: "warning", Category: "business"},
	"OCI_REGISTRY_DISABLED":                {Code: "OCI_REGISTRY_DISABLED", MessageKey: "errors.oci.disabled", Message: "OCI registry is disabled", Severity: "warning", Category: "business"},
	"OCI_REPOSITORY_NOT_ALLOWED":           {Code: "OCI_REPOSITORY_NOT_ALLOWED", MessageKey: "errors.oci.repositoryNotAllowed", Message: "OCI repository is outside the allowlist", Severity: "warning", Category: "security"},
	"OCI_REGISTRY_AUTH_FAILED":             {Code: "OCI_REGISTRY_AUTH_FAILED", MessageKey: "errors.oci.authFailed", Message: "OCI registry authentication failed", Severity: "error", Category: "dependency"},
	"OCI_REGISTRY_FAILED":                  {Code: "OCI_REGISTRY_FAILED", MessageKey: "errors.oci.failed", Message: "OCI registry request failed", Severity: "error", Category: "dependency"},
	"OCI_MANIFEST_INVALID":                 {Code: "OCI_MANIFEST_INVALID", MessageKey: "errors.oci.manifestInvalid", Message: "OCI manifest is invalid", Severity: "error", Category: "dependency"},
	"OCI_DIGEST_MISMATCH":                  {Code: "OCI_DIGEST_MISMATCH", MessageKey: "errors.oci.digestMismatch", Message: "OCI content digest or size does not match", Severity: "error", Category: "dependency"},
	"OCI_PLATFORM_MISMATCH":                {Code: "OCI_PLATFORM_MISMATCH", MessageKey: "errors.oci.platformMismatch", Message: "OCI image does not match the requested platform", Severity: "warning", Category: "business"},
	"OCI_IMAGE_TOO_LARGE":                  {Code: "OCI_IMAGE_TOO_LARGE", MessageKey: "errors.oci.imageTooLarge", Message: "OCI image exceeds the configured limit", Severity: "warning", Category: "business"},
	"COMPONENT_REQUEST_CONFLICT":           {Code: "COMPONENT_REQUEST_CONFLICT", MessageKey: "errors.component.requestConflict", Message: "component request revision or state changed", Severity: "warning", Category: "business"},
	"COMPONENT_VERSION_CONFLICT":           {Code: "COMPONENT_VERSION_CONFLICT", MessageKey: "errors.component.versionConflict", Message: "component version has different content, location or provenance", Severity: "error", Category: "business"},
	"COMPONENT_VERSION_NOT_VERIFIED":       {Code: "COMPONENT_VERSION_NOT_VERIFIED", MessageKey: "errors.component.notVerified", Message: "component version is not verified", Severity: "error", Category: "business"},
	"COMPONENT_STORAGE_PATH_INVALID":       {Code: "COMPONENT_STORAGE_PATH_INVALID", MessageKey: "errors.component.pathInvalid", Message: "component path is outside the configured scope", Severity: "error", Category: "validation"},
	"COMPONENT_STORAGE_UNAVAILABLE":        {Code: "COMPONENT_STORAGE_UNAVAILABLE", MessageKey: "errors.component.storageUnavailable", Message: "fixed component storage is unavailable", Severity: "error", Category: "dependency"},
	"COMPONENT_STORAGE_NOT_FOUND":          {Code: "COMPONENT_STORAGE_NOT_FOUND", MessageKey: "errors.component.objectMissing", Message: "component object has not arrived", Severity: "warning", Category: "resource"},
	"COMPONENT_OUTPUT_INTEGRITY_MISMATCH":  {Code: "COMPONENT_OUTPUT_INTEGRITY_MISMATCH", MessageKey: "errors.component.integrityMismatch", Message: "component size or SHA-256 does not match", Severity: "error", Category: "business"},
	"COMPONENT_STORAGE_LIMIT_EXCEEDED":     {Code: "COMPONENT_STORAGE_LIMIT_EXCEEDED", MessageKey: "errors.component.limitExceeded", Message: "component storage resource limit exceeded", Severity: "error", Category: "resource"},
	"COMPONENT_MANIFEST_INVALID":           {Code: "COMPONENT_MANIFEST_INVALID", MessageKey: "errors.component.manifestInvalid", Message: "component manifest does not match the expected output contract", Severity: "error", Category: "validation"},
	"COMPONENT_SOURCE_MISMATCH":            {Code: "COMPONENT_SOURCE_MISMATCH", MessageKey: "errors.component.sourceMismatch", Message: "component execution differs from the fixed source", Severity: "error", Category: "business"},
	"COMPONENT_OUTPUTS_TIMEOUT":            {Code: "COMPONENT_OUTPUTS_TIMEOUT", MessageKey: "errors.component.outputsTimeout", Message: "component request expired before complete verification", Severity: "error", Category: "business"},
	"COMPONENT_SUBMISSION_UNKNOWN":         {Code: "COMPONENT_SUBMISSION_UNKNOWN", MessageKey: "errors.component.submissionUnknown", Message: "pipeline submission result is unknown; automatic resubmission is disabled", Severity: "warning", Category: "business"},
	"COMPONENT_SUBMISSION_AMBIGUOUS":       {Code: "COMPONENT_SUBMISSION_AMBIGUOUS", MessageKey: "errors.component.submissionAmbiguous", Message: "no unique matching pipeline could be confirmed", Severity: "warning", Category: "business"},
	"COMPONENT_SUBMISSION_FAILED":          {Code: "COMPONENT_SUBMISSION_FAILED", MessageKey: "errors.component.submissionFailed", Message: "administrator closed an unresolved pipeline submission", Severity: "error", Category: "business"},
	"COMPONENT_PIPELINE_FAILED":            {Code: "COMPONENT_PIPELINE_FAILED", MessageKey: "errors.component.pipelineFailed", Message: "component pipeline did not succeed", Severity: "error", Category: "business"},
	"COMPONENT_BUILD_FORBIDDEN":            {Code: "COMPONENT_BUILD_FORBIDDEN", MessageKey: "errors.component.buildForbidden", Message: "component build is not allowed by the configured policy", Severity: "warning", Category: "security"},
	"AUTH_REQUIRED": {
		Code:          "AUTH_REQUIRED",
		MessageKey:    "errors.auth.required",
		Message:       "authentication is required",
		Severity:      "error",
		Category:      "security",
		UserActionKey: "actions.signIn",
		UserAction:    "sign in before continuing",
	},
	"AUTH_FORBIDDEN": {
		Code:          "AUTH_FORBIDDEN",
		MessageKey:    "errors.auth.forbidden",
		Message:       "permission denied",
		Severity:      "warning",
		Category:      "security",
		UserActionKey: "actions.requestPermission",
		UserAction:    "request the required permission before continuing",
	},
	"VALIDATION_INVALID_JSON": {
		Code:       "VALIDATION_INVALID_JSON",
		MessageKey: "errors.validation.invalidJson",
		Message:    "request JSON cannot be parsed",
		Severity:   "error",
		Category:   "validation",
	},
	"VALIDATION_REQUIRED_FIELD": {
		Code:       "VALIDATION_REQUIRED_FIELD",
		MessageKey: "errors.validation.requiredField",
		Message:    "required fields are missing",
		Severity:   "error",
		Category:   "validation",
	},
	"VALIDATION_INVALID_REQUEST": {
		Code:       "VALIDATION_INVALID_REQUEST",
		MessageKey: "errors.validation.invalidRequest",
		Message:    "request is invalid",
		Severity:   "error",
		Category:   "validation",
	},
	"MANIFEST_SCHEMA_INVALID": {
		Code:          "MANIFEST_SCHEMA_INVALID",
		MessageKey:    "errors.manifest.schemaInvalid",
		Message:       "manifest validation failed",
		Severity:      "error",
		Category:      "validation",
		UserActionKey: "actions.fixManifestSchema",
		UserAction:    "fix manifest validation errors before saving",
	},
	"BUILD_STATE_CONFLICT": {
		Code:       "BUILD_STATE_CONFLICT",
		MessageKey: "errors.build.stateConflict",
		Message:    "build state does not allow this action",
		Severity:   "warning",
		Category:   "business",
	},
	"SECRET_REFERENCE_UNMANAGED": {
		Code:          "SECRET_REFERENCE_UNMANAGED",
		MessageKey:    "errors.secretReference.unmanaged",
		Message:       "a required secret reference is not registered",
		Severity:      "error",
		Category:      "secret_governance",
		UserActionKey: "actions.registerSecretReference",
		UserAction:    "register and verify the required secret reference before retrying",
	},
	"SECRET_REFERENCE_DISABLED": {
		Code:          "SECRET_REFERENCE_DISABLED",
		MessageKey:    "errors.secretReference.disabled",
		Message:       "a required secret reference is disabled",
		Severity:      "error",
		Category:      "secret_governance",
		UserActionKey: "actions.enableSecretReference",
		UserAction:    "enable and verify the required secret reference before retrying",
	},
	"SECRET_REFERENCE_EXPIRED": {
		Code:          "SECRET_REFERENCE_EXPIRED",
		MessageKey:    "errors.secretReference.expired",
		Message:       "a required secret reference is expired",
		Severity:      "error",
		Category:      "secret_governance",
		UserActionKey: "actions.rotateSecretReference",
		UserAction:    "rotate and verify the required secret reference before retrying",
	},
	"SECRET_REFERENCE_GOVERNANCE_UNAVAILABLE": {
		Code:       "SECRET_REFERENCE_GOVERNANCE_UNAVAILABLE",
		MessageKey: "errors.secretReference.governanceUnavailable",
		Message:    "secret reference governance is unavailable",
		Severity:   "critical",
		Category:   "secret_governance",
		Retryable:  true,
	},
	"BUILD_CREATE_INVALID_RELEASE_CHANNEL": {
		Code:          "BUILD_CREATE_INVALID_RELEASE_CHANNEL",
		MessageKey:    "errors.build.invalidReleaseChannel",
		Message:       "release builds must be promoted from validated preview builds",
		Severity:      "error",
		Category:      "business",
		UserActionKey: "actions.createPreviewFirst",
		UserAction:    "create a preview build and validate it before publishing a release",
	},
	"BUILD_RELEASE_GATE_BLOCKED": {
		Code:          "BUILD_RELEASE_GATE_BLOCKED",
		MessageKey:    "errors.build.releaseGateBlocked",
		Message:       "release gate blocked",
		Severity:      "warning",
		Category:      "business",
		UserActionKey: "actions.fixReleaseGate",
		UserAction:    "fix release gate blockers before publishing",
	},
	"BUILD_PREVIEW_NOT_READY": {
		Code:          "BUILD_PREVIEW_NOT_READY",
		MessageKey:    "errors.build.previewNotReady",
		Message:       "preview validation gate blocked",
		Severity:      "warning",
		Category:      "business",
		UserActionKey: "actions.validatePreview",
		UserAction:    "complete preview build validation before continuing",
	},
	"BUILD_ARTIFACT_NOT_AVAILABLE": {
		Code:       "BUILD_ARTIFACT_NOT_AVAILABLE",
		MessageKey: "errors.build.artifactNotAvailable",
		Message:    "build artifact is not available",
		Severity:   "error",
		Category:   "resource",
	},
	"ARTIFACT_EXPIRED": {
		Code:       "ARTIFACT_EXPIRED",
		MessageKey: "errors.artifact.expired",
		Message:    "artifact retention period has expired",
		Severity:   "error",
		Category:   "resource",
	},
	"RESOURCE_NOT_FOUND": {
		Code:       "RESOURCE_NOT_FOUND",
		MessageKey: "errors.resource.notFound",
		Message:    "resource not found",
		Severity:   "error",
		Category:   "resource",
	},
	"SCHEDULER_SUBMIT_FAILED": {
		Code:       "SCHEDULER_SUBMIT_FAILED",
		MessageKey: "errors.scheduler.submitFailed",
		Message:    "scheduler submit failed",
		Severity:   "critical",
		Category:   "system",
		Retryable:  true,
	},
	"SCHEDULER_STOP_FAILED": {
		Code:       "SCHEDULER_STOP_FAILED",
		MessageKey: "errors.scheduler.stopFailed",
		Message:    "scheduler stop failed",
		Severity:   "critical",
		Category:   "system",
		Retryable:  true,
	},
	"UPSTREAM_UNAVAILABLE": {
		Code:       "UPSTREAM_UNAVAILABLE",
		MessageKey: "errors.upstream.unavailable",
		Message:    "upstream dependency is unavailable",
		Severity:   "critical",
		Category:   "system",
		Retryable:  true,
	},
	"SYSTEM_INTERNAL_ERROR": {
		Code:       "SYSTEM_INTERNAL_ERROR",
		MessageKey: "errors.system.internal",
		Message:    "internal server error",
		Severity:   "critical",
		Category:   "system",
		Retryable:  true,
	},
	"REQUEST_BODY_TOO_LARGE": {
		Code:          "REQUEST_BODY_TOO_LARGE",
		MessageKey:    "errors.request.bodyTooLarge",
		Message:       "request body exceeds maximum allowed size",
		Severity:      "error",
		Category:      "validation",
		UserActionKey: "errors.request.bodyTooLarge.action",
		UserAction:    "Reduce the request payload size and retry.",
	},
	"REQUEST_FAILED": {
		Code:       "REQUEST_FAILED",
		MessageKey: "errors.request.failed",
		Message:    "request failed",
		Severity:   "error",
		Category:   "system",
	},
}

func errorSpecFor(code string, status int) errorSpec {
	if spec, ok := errorSpecs[code]; ok {
		return spec
	}
	fallbackCode := code
	if fallbackCode == "" {
		fallbackCode = defaultErrorCode(status)
	}
	spec := errorSpecs[fallbackCode]
	if spec.Code == "" {
		spec = errorSpecs["REQUEST_FAILED"]
	}
	spec.Code = fallbackCode
	spec.Severity = firstNonEmpty(spec.Severity, errorSeverity(status))
	spec.Category = firstNonEmpty(spec.Category, errorCategory(status, fallbackCode))
	spec.Retryable = spec.Retryable || errorRetryable(status)
	return spec
}

var errorDetailKeys = map[string]struct {
	TitleKey   string
	MessageKey string
}{
	"preview.succeeded":                  {"release.check.previewSucceeded.title", "release.check.previewSucceeded.reason"},
	"preview.channel":                    {"release.check.previewChannel.title", "release.check.previewChannel.reason"},
	"preview.artifact":                   {"release.check.previewArtifact.title", "release.check.previewArtifact.reason"},
	"preview.build-lock":                 {"release.check.previewBuildLock.title", "release.check.previewBuildLock.reason"},
	"preview.lock-identity":              {"release.check.previewLockIdentity.title", "release.check.previewLockIdentity.reason"},
	"preview.required-components":        {"release.check.previewRequiredComponents.title", "release.check.previewRequiredComponents.reason"},
	"release.qa-eligible":                {"release.check.qaEligible.title", "release.check.qaEligible.reason"},
	"release.fixed-version":              {"release.check.fixedVersion.title", "release.check.fixedVersion.reason"},
	"release.exact-component-uris":       {"release.check.exactComponentUris.title", "release.check.exactComponentUris.reason"},
	"release.fixed-component-versions":   {"release.check.fixedComponentVersions.title", "release.check.fixedComponentVersions.reason"},
	"release.gitlab-source-identity":     {"release.check.gitlabSourceIdentity.title", "release.check.gitlabSourceIdentity.reason"},
	"release.gitlab-job-artifact-policy": {"release.check.gitlabJobArtifactPolicy.title", "release.check.gitlabJobArtifactPolicy.reason"},
	"release.gitlab-image-digest":        {"release.check.gitlabImageDigest.title", "release.check.gitlabImageDigest.reason"},
	"release.gitlab-image-policy":        {"release.check.gitlabImagePolicy.title", "release.check.gitlabImagePolicy.reason"},
	"release.oci-source-identity":        {"release.check.ociSourceIdentity.title", "release.check.ociSourceIdentity.reason"},
	"release.artifact":                   {"release.check.releaseArtifact.title", "release.check.releaseArtifact.reason"},
	"release.no-build-error":             {"release.check.noBuildError.title", "release.check.noBuildError.reason"},
}

func enrichErrorDetails(details []domain.APIErrorDetail) []domain.APIErrorDetail {
	for index := range details {
		if details[index].Code == "" {
			continue
		}
		keys, ok := errorDetailKeys[details[index].Code]
		if !ok {
			continue
		}
		if details[index].TitleKey == "" {
			details[index].TitleKey = keys.TitleKey
		}
		if details[index].MessageKey == "" {
			details[index].MessageKey = keys.MessageKey
		}
	}
	return details
}

func appErrorStatus(err *apperr.AppError, fallback int) int {
	if err.Code == "COMPONENT_REQUEST_CONFLICT" || err.Code == "COMPONENT_VERSION_CONFLICT" || err.Code == "COMPONENT_VERSION_NOT_VERIFIED" {
		return http.StatusConflict
	}
	switch err.Kind {
	case apperr.KindForbidden:
		return http.StatusForbidden
	case apperr.KindValidation:
		return http.StatusBadRequest
	case apperr.KindNotFound:
		return http.StatusNotFound
	case apperr.KindConflict:
		return http.StatusConflict
	case apperr.KindBusiness:
		return http.StatusUnprocessableEntity
	case apperr.KindResource:
		if fallback == http.StatusGone {
			return http.StatusGone
		}
		return http.StatusNotFound
	case apperr.KindDependency:
		return http.StatusBadGateway
	case apperr.KindSystem:
		return http.StatusInternalServerError
	default:
		return fallback
	}
}

func appErrorDetails(err *apperr.AppError) []domain.APIErrorDetail {
	if len(err.Details) > 0 {
		return err.Details
	}
	if err.Field == "" && len(err.Params) == 0 {
		return nil
	}
	return []domain.APIErrorDetail{{
		Code:    err.Code,
		Field:   err.Field,
		Message: err.Message,
		Params:  err.Params,
	}}
}

func buildStateConflict(message string) error {
	return apperr.Conflict("BUILD_STATE_CONFLICT", message)
}

func errorDetails(messages []string) []domain.APIErrorDetail {
	details := make([]domain.APIErrorDetail, 0, len(messages))
	for _, message := range messages {
		details = append(details, domain.APIErrorDetail{Message: message})
	}
	return details
}

func defaultErrorCode(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "AUTH_REQUIRED"
	case http.StatusForbidden:
		return "AUTH_FORBIDDEN"
	case http.StatusBadRequest:
		return "VALIDATION_INVALID_REQUEST"
	case http.StatusNotFound:
		return "RESOURCE_NOT_FOUND"
	case http.StatusConflict:
		return "BUILD_STATE_CONFLICT"
	case http.StatusGone:
		return "ARTIFACT_EXPIRED"
	case http.StatusRequestEntityTooLarge:
		return "REQUEST_BODY_TOO_LARGE"
	case http.StatusUnprocessableEntity:
		return "BUSINESS_RULE_FAILED"
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "UPSTREAM_UNAVAILABLE"
	default:
		if status >= 500 {
			return "SYSTEM_INTERNAL_ERROR"
		}
		return "REQUEST_FAILED"
	}
}

func errorSeverity(status int) string {
	if status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return "warning"
	}
	if status >= 500 {
		return "critical"
	}
	return "error"
}

func errorCategory(status int, code string) string {
	if strings.HasPrefix(code, "BUILD_") {
		return "business"
	}
	if strings.HasPrefix(code, "AUTH_") || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "security"
	}
	if status >= 500 || status == http.StatusBadGateway || status == http.StatusServiceUnavailable {
		return "system"
	}
	return "validation"
}

func errorRetryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusBadGateway ||
		status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout ||
		status >= 500
}

func errorUserAction(code string) string {
	switch code {
	case "BUILD_RELEASE_GATE_BLOCKED":
		return "请先修复阻塞项后再发布"
	case "BUILD_PREVIEW_NOT_READY":
		return "请先完成 Preview 构建并确认制品可下载"
	case "MANIFEST_SCHEMA_INVALID":
		return "请修复 Manifest 校验错误后再保存"
	case "BUILD_CREATE_INVALID_RELEASE_CHANNEL":
		return "请先创建 Preview 构建，验证通过后再转 Release"
	default:
		return ""
	}
}

func applyUploadMetadata(record domain.UploadRecord, r *http.Request) domain.UploadRecord {
	record.RequestID, record.CorrelationID = requestIDs(r)
	record.DownloadPolicy = normalizedDownloadPolicy(firstNonEmpty(r.FormValue("downloadPolicy"), record.DownloadPolicy, "platform"))
	record.RetentionDays = parseRetentionDays(r.FormValue("retentionDays"), record.RetentionDays)
	if record.RetentionDays == 0 {
		record.ExpiresAt = nil
	} else {
		expiresAt := record.CreatedAt.Add(time.Duration(record.RetentionDays) * 24 * time.Hour)
		record.ExpiresAt = &expiresAt
	}
	record.RetentionStatus = uploadRetentionStatus(record, time.Now().UTC())
	if record.Metadata == nil {
		record.Metadata = map[string]string{}
	}
	for key, values := range r.MultipartForm.Value {
		if !strings.HasPrefix(key, "metadata.") || len(values) == 0 {
			continue
		}
		metadataKey := strings.TrimPrefix(key, "metadata.")
		if metadataKey == "" {
			continue
		}
		record.Metadata[metadataKey] = values[0]
	}
	return record
}

func normalizeUploadRecord(record domain.UploadRecord, now time.Time) domain.UploadRecord {
	record.DownloadPolicy = normalizedDownloadPolicy(firstNonEmpty(record.DownloadPolicy, "platform"))
	if record.RetentionDays < 0 {
		record.RetentionDays = 30
	}
	record.RetentionStatus = uploadRetentionStatus(record, now)
	return record
}

func normalizedDownloadPolicy(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "public", "platform", "restricted":
		return strings.ToLower(strings.TrimSpace(policy))
	default:
		return "platform"
	}
}

func parseRetentionDays(value string, fallback int) int {
	if strings.TrimSpace(value) == "" {
		if fallback >= 0 {
			return fallback
		}
		return 30
	}
	days, err := strconv.Atoi(value)
	if err != nil || days < 0 {
		return 30
	}
	if days > 3650 {
		return 3650
	}
	return days
}

func uploadRetentionStatus(record domain.UploadRecord, now time.Time) string {
	if record.RetentionDays == 0 {
		return "permanent"
	}
	if record.RetentionHold || len(record.HeldByReleaseIDs) > 0 || len(record.HeldByBuildIDs) > 0 {
		return "held"
	}
	if record.ExpiresAt != nil && now.After(*record.ExpiresAt) {
		return "expired"
	}
	return "active"
}

func runnerStatuses(builds []domain.Build, now time.Time) []domain.RunnerStatus {
	runners := map[string]*domain.RunnerStatus{}
	for _, build := range builds {
		if build.RunnerID != "" {
			status := runnerStatusFor(runners, build.RunnerID)
			mergeRunnerBuild(status, build)
		}
		for _, log := range logsWithSequence(build.Logs) {
			if log.Source == "" || log.Source == "system" || log.Source == "resolver" {
				continue
			}
			status := runnerStatusFor(runners, log.Source)
			if status.Target == "" {
				status.Target = build.Target
			}
			if status.LastLogAt == nil || log.Time.After(*status.LastLogAt) {
				logTime := log.Time
				status.LastLogAt = &logTime
			}
			if strings.HasPrefix(log.Message, "heartbeat") {
				logTime := log.Time
				if status.LastHeartbeatAt == nil || logTime.After(*status.LastHeartbeatAt) {
					status.LastHeartbeatAt = &logTime
				}
			}
			if strings.Contains(log.Message, "claimed by runner") {
				logTime := log.Time
				if status.LastClaimAt == nil || logTime.After(*status.LastClaimAt) {
					status.LastClaimAt = &logTime
				}
			}
			status.RecentMessages = append(status.RecentMessages, log)
		}
	}

	result := make([]domain.RunnerStatus, 0, len(runners))
	for _, status := range runners {
		sort.Slice(status.RecentMessages, func(i, j int) bool {
			return status.RecentMessages[i].Time.After(status.RecentMessages[j].Time)
		})
		if len(status.RecentMessages) > 5 {
			status.RecentMessages = status.RecentMessages[:5]
		}
		status.Status = runnerAvailability(*status, now)
		result = append(result, *status)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].RunnerID < result[j].RunnerID
	})
	return result
}

func runnerStatusFor(runners map[string]*domain.RunnerStatus, runnerID string) *domain.RunnerStatus {
	status, ok := runners[runnerID]
	if ok {
		return status
	}
	status = &domain.RunnerStatus{RunnerID: runnerID, Status: "unknown"}
	runners[runnerID] = status
	return status
}

func mergeRunnerBuild(status *domain.RunnerStatus, build domain.Build) {
	if status.Target == "" {
		status.Target = build.Target
	}
	switch build.Status {
	case domain.BuildRunning:
		status.RunningBuilds++
		status.CurrentBuildID = build.ID
		status.CurrentBuildState = build.Status
	case domain.BuildSucceeded:
		status.CompletedBuilds++
	case domain.BuildFailed:
		status.FailedBuilds++
	}
}

func runnerAvailability(status domain.RunnerStatus, now time.Time) string {
	last := status.LastHeartbeatAt
	if last == nil {
		last = status.LastLogAt
	}
	if last == nil {
		if status.RunningBuilds > 0 {
			return "unknown"
		}
		return "idle"
	}
	if now.Sub(*last) > 5*time.Minute {
		if status.RunningBuilds > 0 {
			return "stale"
		}
		return "offline"
	}
	if status.RunningBuilds > 0 {
		return "busy"
	}
	return "online"
}

func buildMetrics(builds []domain.Build, uploads []domain.UploadRecord, now time.Time) string {
	builder := &strings.Builder{}
	writeMetricHelp(builder, "packaging_builds_total", "Build count by status, target, and release channel.")
	writeMetricType(builder, "packaging_builds_total", "gauge")
	buildCounts := map[string]int{}
	for _, build := range builds {
		key := metricKey(
			metricLabel{"status", firstNonEmpty(build.Status, "unknown")},
			metricLabel{"target", firstNonEmpty(build.Target, "unknown")},
			metricLabel{"release_channel", firstNonEmpty(build.ReleaseChannel, "unknown")},
		)
		buildCounts[key]++
	}
	writeMetricIntMap(builder, "packaging_builds_total", buildCounts)

	writeMetricHelp(builder, "packaging_release_gate_blockers_total", "Blocked release gate checks by stage.")
	writeMetricType(builder, "packaging_release_gate_blockers_total", "gauge")
	gateBlockers := map[string]int{}
	releaseReady := 0
	previewReady := 0
	for _, build := range builds {
		check := buildReleaseCheck(build)
		if check.PreviewReady {
			previewReady++
		}
		if check.ReleaseReady {
			releaseReady++
		}
		for _, item := range check.Checks {
			if item.Status == "blocked" {
				gateBlockers[metricKey(metricLabel{"stage", firstNonEmpty(item.Stage, "unknown")})]++
			}
		}
	}
	writeMetricIntMap(builder, "packaging_release_gate_blockers_total", gateBlockers)
	writeMetricHelp(builder, "packaging_preview_ready_builds_total", "Builds currently satisfying preview validation gates.")
	writeMetricType(builder, "packaging_preview_ready_builds_total", "gauge")
	writeMetricInt(builder, "packaging_preview_ready_builds_total", nil, previewReady)
	writeMetricHelp(builder, "packaging_release_ready_builds_total", "Builds currently satisfying release gates.")
	writeMetricType(builder, "packaging_release_ready_builds_total", "gauge")
	writeMetricInt(builder, "packaging_release_ready_builds_total", nil, releaseReady)

	writeMetricHelp(builder, "packaging_uploads_total", "Upload count by retention status and download policy.")
	writeMetricType(builder, "packaging_uploads_total", "gauge")
	uploadCounts := map[string]int{}
	uploadBytes := map[string]int64{}
	for _, upload := range uploads {
		upload = normalizeUploadRecord(upload, now)
		key := metricKey(
			metricLabel{"retention_status", firstNonEmpty(upload.RetentionStatus, "unknown")},
			metricLabel{"download_policy", normalizedDownloadPolicy(upload.DownloadPolicy)},
		)
		uploadCounts[key]++
		uploadBytes[key] += upload.Size
	}
	writeMetricIntMap(builder, "packaging_uploads_total", uploadCounts)
	writeMetricHelp(builder, "packaging_upload_bytes_total", "Total uploaded artifact bytes by retention status and download policy.")
	writeMetricType(builder, "packaging_upload_bytes_total", "gauge")
	writeMetricInt64Map(builder, "packaging_upload_bytes_total", uploadBytes)

	writeMetricHelp(builder, "packaging_runners_total", "Runner count by availability status and target.")
	writeMetricType(builder, "packaging_runners_total", "gauge")
	runners := runnerStatuses(builds, now)
	runnerCounts := map[string]int{}
	for _, runner := range runners {
		key := metricKey(
			metricLabel{"status", firstNonEmpty(runner.Status, "unknown")},
			metricLabel{"target", firstNonEmpty(runner.Target, "unknown")},
		)
		runnerCounts[key]++
	}
	writeMetricIntMap(builder, "packaging_runners_total", runnerCounts)
	writeMetricHelp(builder, "packaging_runner_running_builds", "Running build count by runner.")
	writeMetricType(builder, "packaging_runner_running_builds", "gauge")
	writeMetricHelp(builder, "packaging_runner_last_heartbeat_age_seconds", "Seconds since runner last heartbeat or log.")
	writeMetricType(builder, "packaging_runner_last_heartbeat_age_seconds", "gauge")
	for _, runner := range runners {
		labels := []metricLabel{
			{"runner_id", runner.RunnerID},
			{"status", firstNonEmpty(runner.Status, "unknown")},
			{"target", firstNonEmpty(runner.Target, "unknown")},
		}
		writeMetricInt(builder, "packaging_runner_running_builds", labels, runner.RunningBuilds)
		if last := runner.LastHeartbeatAt; last != nil {
			writeMetricInt(builder, "packaging_runner_last_heartbeat_age_seconds", labels, int(now.Sub(*last).Seconds()))
		} else if last := runner.LastLogAt; last != nil {
			writeMetricInt(builder, "packaging_runner_last_heartbeat_age_seconds", labels, int(now.Sub(*last).Seconds()))
		}
	}
	writeRunnerCacheMetrics(builder, builds)
	return builder.String()
}

type runnerCacheMetric struct {
	RunnerID  string
	Target    string
	Stage     string
	CacheName string
	Status    string
	Bytes     int64
	Files     int
	Truncated bool
	LogTime   time.Time
}

func writeRunnerCacheMetrics(builder *strings.Builder, builds []domain.Build) {
	writeMetricHelp(builder, "packaging_runner_cache_entries", "Runner cache entry status by runner, target, stage, and cache name.")
	writeMetricType(builder, "packaging_runner_cache_entries", "gauge")
	writeMetricHelp(builder, "packaging_runner_cache_bytes", "Runner cache bytes parsed from latest cache heartbeat or log summary.")
	writeMetricType(builder, "packaging_runner_cache_bytes", "gauge")
	writeMetricHelp(builder, "packaging_runner_cache_files", "Runner cache file count parsed from latest cache heartbeat or log summary.")
	writeMetricType(builder, "packaging_runner_cache_files", "gauge")
	writeMetricHelp(builder, "packaging_runner_cache_scan_truncated", "Whether runner cache scan hit RUNNER_CACHE_SCAN_FILE_LIMIT.")
	writeMetricType(builder, "packaging_runner_cache_scan_truncated", "gauge")

	entries := map[string]int{}
	bytesByCache := map[string]int64{}
	filesByCache := map[string]int{}
	truncatedByCache := map[string]int{}
	for _, metric := range latestRunnerCacheMetrics(builds) {
		baseLabels := []metricLabel{
			{"runner_id", metric.RunnerID},
			{"target", firstNonEmpty(metric.Target, "unknown")},
			{"stage", metric.Stage},
			{"cache", metric.CacheName},
		}
		statusLabels := append([]metricLabel{}, baseLabels...)
		statusLabels = append(statusLabels, metricLabel{"status", metric.Status})
		entries[metricKey(statusLabels...)] = 1
		key := metricKey(baseLabels...)
		bytesByCache[key] = metric.Bytes
		filesByCache[key] = metric.Files
		if metric.Truncated {
			truncatedByCache[key] = 1
		} else {
			truncatedByCache[key] = 0
		}
	}
	writeMetricIntMap(builder, "packaging_runner_cache_entries", entries)
	writeMetricInt64Map(builder, "packaging_runner_cache_bytes", bytesByCache)
	writeMetricIntMap(builder, "packaging_runner_cache_files", filesByCache)
	writeMetricIntMap(builder, "packaging_runner_cache_scan_truncated", truncatedByCache)
}

func latestRunnerCacheMetrics(builds []domain.Build) []runnerCacheMetric {
	latest := map[string]runnerCacheMetric{}
	for _, build := range builds {
		for _, log := range logsWithSequence(build.Logs) {
			if log.Source == "" || log.Source == "system" || log.Source == "resolver" {
				continue
			}
			for _, metric := range parseRunnerCacheLog(log.Message) {
				metric.RunnerID = log.Source
				metric.Target = build.Target
				metric.LogTime = log.Time
				key := strings.Join([]string{metric.RunnerID, metric.Target, metric.Stage, metric.CacheName}, "\x00")
				if current, ok := latest[key]; !ok || metric.LogTime.After(current.LogTime) {
					latest[key] = metric
				}
			}
		}
	}
	result := make([]runnerCacheMetric, 0, len(latest))
	for _, metric := range latest {
		result = append(result, metric)
	}
	sort.Slice(result, func(i, j int) bool {
		left := strings.Join([]string{result[i].RunnerID, result[i].Target, result[i].Stage, result[i].CacheName}, "\x00")
		right := strings.Join([]string{result[j].RunnerID, result[j].Target, result[j].Stage, result[j].CacheName}, "\x00")
		return left < right
	})
	return result
}

func parseRunnerCacheLog(message string) []runnerCacheMetric {
	index := strings.Index(message, "cache ")
	if index < 0 {
		return nil
	}
	rest := message[index+len("cache "):]
	stageEnd := strings.Index(rest, ":")
	if stageEnd <= 0 {
		return nil
	}
	stage := strings.TrimSpace(rest[:stageEnd])
	if stage == "" || strings.ContainsAny(stage, " \t\r\n") {
		return nil
	}
	summary := rest[stageEnd+1:]
	metrics := []runnerCacheMetric{}
	for _, part := range strings.Split(summary, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, rawValue, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		rawValue = strings.TrimSpace(rawValue)
		if name == "" || rawValue == "" {
			continue
		}
		metric := runnerCacheMetric{Stage: stage, CacheName: name, Status: "ok"}
		switch {
		case strings.HasPrefix(rawValue, "unconfigured"):
			metric.Status = "unconfigured"
		case strings.HasPrefix(rawValue, "missing"):
			metric.Status = "missing"
		default:
			metric.Status = "ok"
			if strings.Contains(rawValue, " error=") {
				metric.Status = "error"
			}
			value := strings.Fields(rawValue)
			if len(value) == 0 {
				continue
			}
			sizeText, fileText, ok := strings.Cut(value[0], "/")
			if !ok {
				continue
			}
			bytes, ok := parseCacheBytes(sizeText)
			if !ok {
				continue
			}
			metric.Bytes = bytes
			if strings.HasSuffix(fileText, "+") {
				metric.Truncated = true
				fileText = strings.TrimSuffix(fileText, "+")
			}
			files, err := strconv.Atoi(fileText)
			if err != nil {
				continue
			}
			metric.Files = files
		}
		metrics = append(metrics, metric)
	}
	return metrics
}

func parseCacheBytes(value string) (int64, bool) {
	value = strings.TrimSpace(value)
	multipliers := []struct {
		suffix     string
		multiplier float64
	}{
		{"GB", 1024 * 1024 * 1024},
		{"MB", 1024 * 1024},
		{"KB", 1024},
		{"B", 1},
	}
	for _, entry := range multipliers {
		if strings.HasSuffix(value, entry.suffix) {
			number := strings.TrimSuffix(value, entry.suffix)
			parsed, err := strconv.ParseFloat(number, 64)
			if err != nil {
				return 0, false
			}
			return int64(parsed*entry.multiplier + 0.5), true
		}
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

type metricLabel struct {
	name  string
	value string
}

func writeMetricHelp(builder *strings.Builder, name string, help string) {
	builder.WriteString("# HELP ")
	builder.WriteString(name)
	builder.WriteByte(' ')
	builder.WriteString(help)
	builder.WriteByte('\n')
}

func writeMetricType(builder *strings.Builder, name string, metricType string) {
	builder.WriteString("# TYPE ")
	builder.WriteString(name)
	builder.WriteByte(' ')
	builder.WriteString(metricType)
	builder.WriteByte('\n')
}

func writeMetricIntMap(builder *strings.Builder, name string, values map[string]int) {
	keys := sortedMetricKeys(values)
	for _, key := range keys {
		writeMetricLine(builder, name, key, strconv.Itoa(values[key]))
	}
}

func writeMetricInt64Map(builder *strings.Builder, name string, values map[string]int64) {
	keys := sortedMetricKeys(values)
	for _, key := range keys {
		writeMetricLine(builder, name, key, strconv.FormatInt(values[key], 10))
	}
}

func writeMetricInt(builder *strings.Builder, name string, labels []metricLabel, value int) {
	writeMetricLine(builder, name, metricKey(labels...), strconv.Itoa(value))
}

func writeMetricLine(builder *strings.Builder, name string, labels string, value string) {
	builder.WriteString(name)
	if labels != "" {
		builder.WriteByte('{')
		builder.WriteString(labels)
		builder.WriteByte('}')
	}
	builder.WriteByte(' ')
	builder.WriteString(value)
	builder.WriteByte('\n')
}

func metricKey(labels ...metricLabel) string {
	if len(labels) == 0 {
		return ""
	}
	parts := make([]string, 0, len(labels))
	for _, label := range labels {
		parts = append(parts, label.name+"=\""+escapeMetricLabel(label.value)+"\"")
	}
	return strings.Join(parts, ",")
}

func escapeMetricLabel(value string) string {
	replacer := strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\"", "\\\"")
	return replacer.Replace(value)
}

func sortedMetricKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func logsWithSequence(logs []domain.BuildLog) []domain.BuildLog {
	next := make([]domain.BuildLog, len(logs))
	for index, log := range logs {
		next[index] = log
		if next[index].Sequence == 0 {
			next[index].Sequence = index + 1
		}
	}
	return next
}

func appendBuildLog(logs []domain.BuildLog, source string, message string) []domain.BuildLog {
	entry := logEntry(source, message)
	entry.Sequence = len(logs) + 1
	return append(logs, entry)
}

func appendBuildLogForRequest(logs []domain.BuildLog, r *http.Request, source string, message string) []domain.BuildLog {
	entry := logEntryForRequest(r, source, message)
	entry.Sequence = len(logs) + 1
	return append(logs, entry)
}

func requestIDs(r *http.Request) (string, string) {
	if r == nil {
		return "", ""
	}
	return r.Header.Get("X-Request-Id"), r.Header.Get("X-Correlation-Id")
}

func requestContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		requestID := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if requestID == "" {
			requestID = "req_" + randomID()
		}
		correlationID := strings.TrimSpace(r.Header.Get("X-Correlation-Id"))
		if correlationID == "" {
			correlationID = requestID
			if !strings.HasPrefix(correlationID, "corr_") {
				correlationID = "corr_" + strings.TrimPrefix(requestID, "req_")
			}
		}
		w.Header().Set("X-Request-Id", requestID)
		w.Header().Set("X-Correlation-Id", correlationID)
		r.Header.Set("X-Request-Id", requestID)
		r.Header.Set("X-Correlation-Id", correlationID)
		recorder := &statusResponseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		slog.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"request_id", requestID,
			"correlation_id", correlationID,
		)
	})
}

type statusResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusResponseWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

const defaultMaxJSONBodyBytes int64 = 4 << 20

func normalizeCORSOrigin(origin string) string {
	origin = strings.TrimSpace(origin)
	if origin == "*" {
		return "*"
	}
	return strings.TrimRight(origin, "/")
}

func normalizeCORSAllowedOrigins(origins []string) []string {
	if len(origins) == 0 {
		return nil
	}
	normalized := make([]string, 0, len(origins))
	for _, origin := range origins {
		if value := normalizeCORSOrigin(origin); value != "" {
			normalized = append(normalized, value)
		}
	}
	return normalized
}

func normalizeNotificationAllowedHosts(hosts []string) []string {
	if len(hosts) == 0 {
		return nil
	}
	normalized := make([]string, 0, len(hosts))
	for _, host := range hosts {
		if value := strings.ToLower(strings.TrimSpace(host)); value != "" {
			normalized = append(normalized, value)
		}
	}
	return normalized
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func (s Server) cors(next http.Handler) http.Handler {
	allowAll := false
	allowedSet := make(map[string]struct{}, len(s.corsAllowedOrigins))
	for _, origin := range s.corsAllowedOrigins {
		normalized := normalizeCORSOrigin(origin)
		if normalized == "" {
			continue
		}
		if normalized == "*" {
			allowAll = true
			break
		}
		allowedSet[normalized] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if allowAll {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if len(allowedSet) > 0 {
			rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
			if rawOrigin != "" {
				if _, ok := allowedSet[normalizeCORSOrigin(rawOrigin)]; ok {
					w.Header().Set("Access-Control-Allow-Origin", rawOrigin)
					w.Header().Add("Vary", "Origin")
				}
			}
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type,Authorization,X-Request-Id,X-Correlation-Id,X-Release-Token,X-Runner-Execution")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "X-Vela-Unread-Count,X-Vela-Next-Cursor")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isBodyLimitExempt(r *http.Request) bool {
	cleanPath := strings.TrimRight(r.URL.Path, "/")
	if cleanPath == "/api/uploads" {
		return true
	}
	if strings.HasPrefix(cleanPath, "/api/runner/tasks/") &&
		(strings.HasSuffix(cleanPath, "/artifacts/final") || strings.HasSuffix(cleanPath, "/artifacts/checksum")) {
		parts := strings.Split(cleanPath, "/")
		if len(parts) == 7 && parts[1] == "api" && parts[2] == "runner" && parts[3] == "tasks" && parts[4] != "" && parts[5] == "artifacts" && (parts[6] == "final" || parts[6] == "checksum") {
			return true
		}
	}
	if ct := strings.TrimSpace(r.Header.Get("Content-Type")); ct != "" {
		if mediaType, _, err := mime.ParseMediaType(ct); err == nil {
			if strings.EqualFold(mediaType, "multipart/form-data") {
				return true
			}
		} else if strings.HasPrefix(strings.ToLower(ct), "multipart/form-data") {
			return true
		}
	}
	return false
}

type maxBytesBodyTracker struct {
	io.ReadCloser
	exceeded atomic.Bool
}

func (t *maxBytesBodyTracker) Read(p []byte) (int, error) {
	n, err := t.ReadCloser.Read(p)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			t.exceeded.Store(true)
		}
	}
	return n, err
}

type bodyLimitResponseWriter struct {
	http.ResponseWriter
	tracker     *maxBytesBodyTracker
	limit       int64
	wroteHeader bool
	rewritten   bool
}

func (w *bodyLimitResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	if w.tracker.exceeded.Load() && status != http.StatusRequestEntityTooLarge {
		w.wroteHeader = true
		w.rewritten = true
		writeAPIError(w.ResponseWriter, http.StatusRequestEntityTooLarge, "REQUEST_BODY_TOO_LARGE", fmt.Sprintf("request body exceeds maximum allowed size of %d bytes", w.limit), nil)
		return
	}
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *bodyLimitResponseWriter) Write(p []byte) (int, error) {
	if w.rewritten {
		return len(p), nil
	}
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
		if w.rewritten {
			return len(p), nil
		}
	}
	return w.ResponseWriter.Write(p)
}

func (w *bodyLimitResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *bodyLimitResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (s Server) defaultBodyLimit(next http.Handler) http.Handler {
	limit := s.maxJSONBodyBytes
	if limit <= 0 {
		limit = defaultMaxJSONBodyBytes
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
		default:
			next.ServeHTTP(w, r)
			return
		}
		if isBodyLimitExempt(r) {
			next.ServeHTTP(w, r)
			return
		}
		if r.ContentLength > limit {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "REQUEST_BODY_TOO_LARGE", fmt.Sprintf("request body exceeds maximum allowed size of %d bytes", limit), nil)
			return
		}
		if r.Body != nil {
			tracker := &maxBytesBodyTracker{ReadCloser: http.MaxBytesReader(w, r.Body, limit)}
			r.Body = tracker
			lrw := &bodyLimitResponseWriter{
				ResponseWriter: w,
				tracker:        tracker,
				limit:          limit,
			}
			next.ServeHTTP(lrw, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func buildReleaseCheck(build domain.Build) domain.ReleaseCheckResult {
	return buildReleaseCheckForChannel(build, domain.ReleaseChannelStable)
}

func buildReleaseCheckForChannel(build domain.Build, channel string) domain.ReleaseCheckResult {
	components := build.BuildLock.Components
	if len(components) == 0 {
		components = build.Components
	}
	qualified := build.QAQualification != nil && build.QAQualification.Status == domain.QAQualificationReleaseEligible
	checks := []domain.ReleaseCheckItem{
		releaseCheckItem("preview.kind", "preview", "候选构建", candidateBuild(build), "only candidate builds can receive QA qualification"),
		releaseCheckItem("preview.succeeded", "preview", "候选构建已成功", build.Status == domain.BuildSucceeded, "candidate build must succeed before QA qualification"),
		releaseCheckItem("preview.channel", "preview", "候选通道为 Preview", build.ReleaseChannel == "preview", "candidate must use the preview channel"),
		releaseCheckItem("preview.artifact", "preview", "候选制品已验证", build.ArtifactUploadID != "" && build.ChecksumUploadID != "" && build.ArtifactVerifiedAt != nil && build.ArtifactVerificationStatus == "verified", "candidate requires server-verified final and checksum bindings"),
		releaseCheckItem("preview.build-lock", "preview", "Build Lock 已生成", build.BuildLock.BuildID != "", "Build Lock is not available"),
		releaseCheckItem("preview.lock-identity", "preview", "Build Lock 与构建参数一致", buildLockMatchesBuild(build), "Build Lock does not match build target, profile, or version"),
		releaseCheckItem("preview.required-components", "preview", "必需组件已锁定 URI", requiredComponentsLocked(components), "candidate requires locked required component URIs"),
		releaseCheckItem("release.qa-eligible", "release", "QA 已准入目标通道", qualified && containsString(build.QAQualification.EligibleChannels, channel), "QA qualification must include the requested release channel"),
		releaseCheckItem("release.no-build-error", "release", "构建无错误记录", strings.TrimSpace(build.Error) == "", "release requires a build without errors"),
	}
	if channel == domain.ReleaseChannelStable {
		checks = append(checks,
			releaseCheckItem("release.fixed-version", "release", "构建版本固定", strings.TrimSpace(build.Version) != "" && !strings.EqualFold(strings.TrimSpace(build.Version), "latest"), "stable requires a fixed build version"),
			releaseCheckItem("release.exact-component-uris", "release", "组件 URI 精确", componentURIsExact(components), "stable requires exact component URIs without wildcards"),
			releaseCheckItem("release.fixed-component-versions", "release", "组件版本固定", componentVersionsFixed(components), "stable requires fixed component versions"),
			releaseCheckItem("release.gitlab-source-identity", "release", "GitLab 组件来源不可变", gitLabSourceIdentitiesLocked(components), "stable requires complete GitLab source identity and sha256"),
			releaseCheckItem("release.gitlab-job-artifact-policy", "release", "Stable 使用长期制品", gitLabJobArtifactsPromoted(components), "GitLab job artifacts must be promoted to controlled long-term storage"),
			releaseCheckItem("release.gitlab-image-digest", "release", "GitLab 镜像锁定 digest 与平台", gitLabContainerImagesDigestLocked(components), "stable requires exact image digest, repository and platform"),
			releaseCheckItem("release.gitlab-image-policy", "release", "GitLab 镜像满足安全策略", gitLabContainerImagePoliciesPassed(components), "stable requires image size, platform, signature and vulnerability policy"),
			releaseCheckItem("release.oci-source-identity", "release", "OCI 镜像来源不可变", ociSourceIdentitiesLocked(components), "stable requires endpoint-bound OCI digest, repository, platform and manifest evidence"),
		)
	}
	check := domain.ReleaseCheckResult{BuildID: build.ID, Stage: "preview", PreviewReady: true, ReleaseReady: true, Checks: checks}
	if qualified {
		check.Stage = "release"
	}
	for _, item := range checks {
		if item.Status != "blocked" {
			continue
		}
		check.BlockingCount++
		if item.Stage == "preview" {
			check.PreviewReady = false
		}
		check.ReleaseReady = false
	}
	return check
}

func (s Server) reproducibilityReport(build domain.Build, generatedAt time.Time) (domain.ReproducibilityReport, error) {
	lineage, err := s.releaseLineageEvidence(&build)
	if err != nil {
		return domain.ReproducibilityReport{}, err
	}
	check := buildReleaseCheck(build)
	components := build.BuildLock.Components
	if len(components) == 0 {
		components = build.Components
	}
	sourceArtifacts := make([]domain.ReproducibilitySourceArtifact, 0, len(components))
	for _, component := range components {
		sourceArtifacts = append(sourceArtifacts, domain.ReproducibilitySourceArtifact{
			ComponentID:    component.ID,
			Type:           component.Type,
			Version:        component.Version,
			SourceKind:     component.Source.Kind,
			URI:            component.URI,
			SHA256:         component.SHA256,
			Required:       component.Required,
			SourceIdentity: component.SourceIdentity,
		})
	}
	output := domain.ReproducibilityArtifact{
		URI:                build.ArtifactURI,
		DownloadURL:        build.DownloadURL,
		VerificationStatus: verificationStatus(build),
	}
	for _, record := range lineage.Uploads {
		if record.ID != build.ArtifactUploadID {
			continue
		}
		record = normalizeUploadRecord(record, generatedAt)
		output.UploadID = record.ID
		output.SHA256 = record.SHA256
		output.Size = record.Size
		output.ContentType = record.ContentType
		output.DownloadPolicy = record.DownloadPolicy
		output.RetentionStatus = record.RetentionStatus
		output.Location = record.Location
		createdAt := record.CreatedAt
		output.CreatedAt = &createdAt
		break
	}
	if build.Target == "windows" {
		output.WindowsSigningRequested = build.WindowsSigningRequested
		output.WindowsSigningApplied = build.WindowsSigningApplied
		output.WindowsSigningStatus = build.WindowsSigningStatus
	}
	reportMetadata := map[string]string{}
	if build.Target == "windows" && build.WindowsSigningStatus != "" {
		reportMetadata["windowsSigningStatus"] = build.WindowsSigningStatus
		reportMetadata["windowsSigningRequested"] = strconv.FormatBool(build.WindowsSigningRequested)
		reportMetadata["windowsSigningApplied"] = strconv.FormatBool(build.WindowsSigningApplied)
	}
	if len(reportMetadata) == 0 {
		reportMetadata = nil
	}
	return domain.ReproducibilityReport{
		GeneratedAt:     generatedAt,
		BuildID:         build.ID,
		ProductID:       build.ProductID,
		Target:          build.Target,
		Profile:         build.Profile,
		Customer:        build.Customer,
		Version:         build.Version,
		ReleaseChannel:  build.ReleaseChannel,
		Status:          build.Status,
		Reproducible:    check.ReleaseReady,
		ReleaseCheck:    check,
		BuildLock:       build.BuildLock,
		SourceArtifacts: sourceArtifacts,
		OutputArtifact:  output,
		Metadata:        reportMetadata,
		ReleaseLineage:  lineage,
		Runner: domain.ReproducibilityRunner{
			RunnerID:   build.RunnerID,
			NomadJobID: build.NomadJobID,
		},
		Lifecycle: domain.ReproducibilityLifecycle{
			CreatedAt:   build.CreatedAt,
			ApprovedAt:  build.ApprovedAt,
			ValidatedAt: build.ValidatedAt,
			PublishedAt: build.PublishedAt,
			UpdatedAt:   build.UpdatedAt,
		},
	}, nil
}

func verificationStatus(build domain.Build) string {
	if build.ArtifactUploadID != "" && build.ChecksumUploadID != "" && build.ArtifactVerifiedAt != nil {
		return "verified"
	}
	if build.ArtifactURI != "" || build.DownloadURL != "" {
		return "legacy-unverified"
	}
	return "missing"
}

func runnerE2EEvidence(build domain.Build, final domain.UploadRecord, checksum domain.UploadRecord, authEnabled bool) domain.RunnerE2EEvidence {
	return domain.RunnerE2EEvidence{
		BuildID:              build.ID,
		Status:               build.Status,
		AuthEnabled:          authEnabled,
		Attempt:              build.Attempt,
		Target:               build.Target,
		RunnerID:             build.RunnerID,
		NomadJobID:           build.NomadJobID,
		DispatchStartedAt:    build.DispatchStartedAt,
		ArtifactUploadID:     build.ArtifactUploadID,
		ChecksumUploadID:     build.ChecksumUploadID,
		ArtifactSHA256:       build.ArtifactSHA256,
		ArtifactVerifiedAt:   build.ArtifactVerifiedAt,
		VerificationStatus:   verificationStatus(build),
		FinalBuildID:         final.BuildID,
		FinalAttempt:         final.Attempt,
		FinalRunnerID:        final.RunnerID,
		FinalKind:            final.Kind,
		ChecksumBuildID:      checksum.BuildID,
		ChecksumAttempt:      checksum.Attempt,
		ChecksumRunnerID:     checksum.RunnerID,
		ChecksumKind:         checksum.Kind,
		ChecksumParentUpload: checksum.ParentUploadID,
	}
}

// buildOutputUploadID is retained for compatibility with callers that need the
// authoritative runner-output relation. URI and download URL values are never
// interpreted as ownership evidence because legacy values are client controlled.
func buildOutputUploadID(build domain.Build) string {
	return build.ArtifactUploadID
}

func withReleaseCheckSummaries(builds []domain.Build) []domain.Build {
	for index := range builds {
		builds[index] = withReleaseCheckSummary(builds[index])
	}
	return builds
}

func withReleaseCheckSummary(build domain.Build) domain.Build {
	build.ArtifactVerificationStatus = verificationStatus(build)
	summary := releaseCheckSummary(buildReleaseCheck(build))
	build.ReleaseCheckSummary = &summary
	return build
}

func releaseCheckSummary(check domain.ReleaseCheckResult) domain.ReleaseCheckSummary {
	summary := domain.ReleaseCheckSummary{
		BuildID:       check.BuildID,
		Stage:         check.Stage,
		PreviewReady:  check.PreviewReady,
		ReleaseReady:  check.ReleaseReady,
		BlockingCount: check.BlockingCount,
	}
	for _, item := range check.Checks {
		if item.Status != "blocked" {
			continue
		}
		summary.FirstBlockedID = item.ID
		summary.FirstBlockedStage = item.Stage
		summary.FirstBlockedTitle = item.Title
		summary.FirstBlockedReason = item.Reason
		break
	}
	return summary
}

func releaseCheckItem(id string, stage string, title string, ok bool, reason string) domain.ReleaseCheckItem {
	item := domain.ReleaseCheckItem{ID: id, Stage: stage, Title: title, Status: "pass"}
	if !ok {
		item.Status = "blocked"
		item.Reason = reason
	}
	return item
}

func buildLockMatchesBuild(build domain.Build) bool {
	lock := build.BuildLock
	if lock.BuildID == "" {
		return false
	}
	if lock.Target != "" && lock.Target != build.Target {
		return false
	}
	if lock.Profile != "" && lock.Profile != build.Profile {
		return false
	}
	if lock.Version != "" && lock.Version != build.Version {
		return false
	}
	return true
}

func requiredComponentsLocked(components []domain.ResolvedComponent) bool {
	for _, component := range components {
		if component.Required && strings.TrimSpace(component.URI) == "" {
			return false
		}
	}
	return true
}

func componentURIsExact(components []domain.ResolvedComponent) bool {
	for _, component := range components {
		if strings.Contains(component.URI, "*") {
			return false
		}
	}
	return true
}

func componentVersionsFixed(components []domain.ResolvedComponent) bool {
	for _, component := range components {
		if component.Version == "latest" {
			return false
		}
	}
	return true
}

func gitLabSourceIdentitiesLocked(components []domain.ResolvedComponent) bool {
	for _, component := range components {
		kind := component.Source.Kind
		if kind != "gitlab-package" && kind != "gitlab-job-artifact" && kind != "gitlab-container-image" {
			continue
		}
		identity := component.SourceIdentity
		if identity == nil || strings.TrimSpace(identity.ProviderID) == "" ||
			(strings.TrimSpace(identity.ProjectID) == "" && strings.TrimSpace(identity.ProjectPath) == "") ||
			strings.TrimSpace(component.SHA256) == "" {
			return false
		}
		if kind == "gitlab-package" && (strings.TrimSpace(identity.PackageName) == "" ||
			strings.TrimSpace(identity.PackageVersion) == "" || strings.TrimSpace(identity.File) == "") {
			return false
		}
		if kind == "gitlab-job-artifact" && (strings.TrimSpace(identity.CommitSHA) == "" || identity.PipelineID <= 0 ||
			identity.JobID <= 0 || strings.TrimSpace(identity.ArtifactPath) == "") {
			return false
		}
		if kind == "gitlab-container-image" && (identity.RegistryRepositoryID <= 0 || strings.TrimSpace(identity.ImageRepository) == "" ||
			!validLockedImageDigest(identity.ImageDigest) || strings.TrimSpace(identity.Platform) == "" || identity.ImageSize <= 0) {
			return false
		}
	}
	return true
}

func gitLabJobArtifactsPromoted(components []domain.ResolvedComponent) bool {
	for _, component := range components {
		if component.Source.Kind == "gitlab-job-artifact" {
			return false
		}
	}
	return true
}

func ociSourceIdentitiesLocked(components []domain.ResolvedComponent) bool {
	for _, component := range components {
		if component.Source.Kind != "oci-image" {
			continue
		}
		identity := component.SourceIdentity
		if identity == nil || identity.ProviderID == "" || identity.OCIRegistryEndpoint == "" || identity.ImageRepository == "" || !validLockedImageDigest(identity.ImageDigest) || identity.Platform == "" || identity.MediaType == "" || identity.ImageSize <= 0 || identity.ComponentSize <= 0 || (identity.DeliveryMode != "reference" && identity.DeliveryMode != "tarball") {
			return false
		}
		endpoint := strings.TrimPrefix(strings.TrimPrefix(identity.OCIRegistryEndpoint, "https://"), "http://")
		if component.URI != "docker://"+endpoint+"/"+identity.ImageRepository+"@"+identity.ImageDigest || component.SHA256 != strings.TrimPrefix(identity.ImageDigest, "sha256:") {
			return false
		}
	}
	return true
}

func gitLabContainerImagesDigestLocked(components []domain.ResolvedComponent) bool {
	for _, component := range components {
		if component.Source.Kind != "gitlab-container-image" {
			continue
		}
		identity := component.SourceIdentity
		if identity == nil || strings.TrimSpace(identity.ImageRepository) == "" || !validLockedImageDigest(identity.ImageDigest) ||
			(identity.Platform != "linux/amd64" && identity.Platform != "linux/arm64") ||
			component.URI != "docker://"+identity.ImageRepository+"@"+identity.ImageDigest {
			return false
		}
	}
	return true
}

func gitLabContainerImagePoliciesPassed(components []domain.ResolvedComponent) bool {
	for _, component := range components {
		if component.Source.Kind != "gitlab-container-image" {
			continue
		}
		identity := component.SourceIdentity
		if identity == nil || identity.ImageSize <= 0 || identity.PolicyStatus != "pass" ||
			(identity.SignatureStatus != "verified" && identity.SignatureStatus != "not-required") ||
			(identity.VulnerabilityStatus != "passed" && identity.VulnerabilityStatus != "not-required") {
			return false
		}
	}
	return true
}

func validLockedImageDigest(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(value, "sha256:") || len(value) != len("sha256:")+64 {
		return false
	}
	for _, character := range value[len("sha256:"):] {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return false
		}
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func firstString(values []string, fallback string) string {
	if len(values) == 0 {
		return fallback
	}
	return values[0]
}

type errText string

func (e errText) Error() string {
	return string(e)
}

func logEntry(source string, message string) domain.BuildLog {
	return domain.BuildLog{Time: time.Now().UTC(), Source: source, Message: message}
}

func logEntryForRequest(r *http.Request, source string, message string) domain.BuildLog {
	requestID, correlationID := requestIDs(r)
	entry := logEntry(source, message)
	entry.RequestID = requestID
	entry.CorrelationID = correlationID
	return entry
}

func randomID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000")))
	}
	return hex.EncodeToString(b[:])
}
