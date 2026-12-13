package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"vela/conductor/internal/api"
	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/lifecycle"
	"vela/conductor/internal/nomad"
	"vela/conductor/internal/secret"
	"vela/conductor/internal/store"
)

func main() {
	cfg := config.Load()
	if strings.TrimSpace(cfg.GitLabPackageToken) != "" && cfg.GitLabLegacyTokenPolicy == "warn" {
		log.Printf("WARNING: GITLAB_PACKAGE_TOKEN is deprecated; migrate to GITLAB_PROVIDER_SECRET_REF before setting GITLAB_LEGACY_TOKEN_POLICY=deny")
	}
	gitLabRules, err := api.ParseGitLabAutomationRules(cfg.GitLabAutomationRulesJSON)
	if err != nil {
		log.Fatal(err)
	}
	st, err := store.New(cfg)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	secretManager, err := secret.NewManager(cfg)
	if err != nil {
		log.Fatalf("init secret backend: %v", err)
	}
	if managedSecrets, found, err := st.ReadSecretBackendSettings(); err != nil {
		log.Fatalf("read managed secret backend settings: %v", err)
	} else if found {
		if err := secretManager.ApplySettings(managedSecrets); err != nil {
			log.Fatalf("apply managed secret backend settings: %v", err)
		}
	}
	gitLabWebhookSecret := cfg.GitLabWebhookSecret
	var gitLabWebhookResolver func() (string, error)
	if cfg.GitLabWebhookSecretRef != "" {
		gitLabWebhookResolver = func() (string, error) {
			value, err := secretManager.ResolveRef(cfg.GitLabWebhookSecretRef)
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(value) == "" {
				return "", fmt.Errorf("GitLab webhook secret is empty")
			}
			return value, nil
		}
		if _, err := gitLabWebhookResolver(); err != nil {
			log.Fatalf("resolve GitLab webhook secret: %v", err)
		}
		gitLabWebhookSecret = ""
	}

	authBootstrap := api.AuthConfig{
		Enabled:              cfg.AuthEnabled,
		AdminToken:           cfg.AuthAdminToken,
		OperatorToken:        cfg.AuthOperatorToken,
		QAToken:              cfg.AuthQAToken,
		ProductToken:         cfg.AuthProductToken,
		ViewerToken:          cfg.AuthViewerToken,
		RunnerToken:          cfg.AuthRunnerToken,
		OIDCIssuer:           cfg.OIDCIssuer,
		OIDCAuthorizationURL: cfg.OIDCAuthorizationURL,
		OIDCAudience:         cfg.OIDCAudience,
		OIDCJWKSURL:          cfg.OIDCJWKSURL,
		OIDCTokenURL:         cfg.OIDCTokenURL,
		OIDCClientID:         cfg.OIDCClientID,
		OIDCClientSecret:     cfg.OIDCClientSecret,
		OIDCScope:            cfg.OIDCScope,
		OIDCResponseType:     cfg.OIDCResponseType,
		OIDCRoleClaim:        cfg.OIDCRoleClaim,
		OIDCSubClaim:         cfg.OIDCSubjectClaim,
		OIDCAdminRole:        cfg.OIDCAdminRole,
		OIDCOperatorRole:     cfg.OIDCOperatorRole,
		OIDCQARole:           cfg.OIDCQARole,
		OIDCProductRole:      cfg.OIDCProductRole,
		OIDCViewerRole:       cfg.OIDCViewerRole,
		SessionHMACKey:       cfg.AuthSessionHMACKey,
		SessionTTL:           cfg.AuthSessionTTL,
		SessionStore:         cfg.AuthSessionStoreEnabled,
	}
	if created, err := api.BootstrapLocalAdmin(st, cfg.AuthBootstrapAdminUsername, cfg.AuthBootstrapAdminPassword); err != nil {
		log.Fatalf("bootstrap local admin: %v", err)
	} else if created {
		log.Printf("bootstrapped initial local administrator account")
	}

	authManager, err := api.NewAuthManagerWithLocalAdmin(authBootstrap, secretManager.ResolveRef, func() bool {
		users, err := st.ListLocalUsers()
		if err != nil {
			return false
		}
		for _, user := range users {
			if user.Enabled && user.Role == "admin" {
				return true
			}
		}
		return false
	})
	if err != nil {
		log.Fatalf("init authentication settings: %v", err)
	}
	if managedAuth, found, err := st.ReadAuthSettings(); err != nil {
		log.Fatalf("read managed authentication settings: %v", err)
	} else if found {
		if err := authManager.ApplySettings(managedAuth); err != nil {
			log.Fatalf("apply managed authentication settings: %v", err)
		}
	}
	if authManager.Snapshot().Enabled && strings.TrimSpace(cfg.RunnerExecutionHMACKey) == "" {
		log.Fatal("RUNNER_EXECUTION_HMAC_KEY is required when authentication is enabled")
	}
	if authManager.Snapshot().Enabled && !cfg.DryRun && strings.TrimSpace(authManager.Snapshot().RunnerToken) == "" {
		log.Fatal("AUTH_RUNNER_TOKEN is required when authentication is enabled and DRY_RUN=false")
	}

	scheduler, err := nomad.NewSchedulerWithDeps(cfg, nomad.SchedulerDeps{
		SecretResolver: secretManager,
		AuthProvider:   authStateProvider{manager: authManager},
	})
	if err != nil {
		log.Fatalf("init scheduler: %v", err)
	}
	secretReferenceResolver := secretManager.ResolveRef
	artifacts, err := artifact.NewManager(cfg, secretReferenceResolver)
	if err != nil {
		log.Fatalf("init artifact store: %v", err)
	}
	if managedStorage, found, err := st.ReadArtifactStorageSettings(); err != nil {
		log.Fatalf("read managed artifact storage settings: %v", err)
	} else if found {
		if err := artifacts.ApplyStorageSettings(managedStorage); err != nil {
			log.Fatalf("apply managed artifact storage settings: %v", err)
		}
	}
	if input, found, err := st.ReadComponentInputStorageSettings(); err != nil {
		log.Fatalf("read managed component storage: %v", err)
	} else if found {
		if err := artifacts.CommitInputStorageSettings(input, nil); err != nil {
			log.Fatalf("apply managed component storage: %v", err)
		}
	}
	if providers, err := st.ReadStorageProviders(); err != nil {
		log.Fatalf("read historical storage providers: %v", err)
	} else if err := artifacts.RestoreStorageProviders(providers); err != nil {
		log.Fatalf("restore historical storage providers: %v", err)
	}
	if err := st.WriteStorageProviders(artifacts.StorageProviders()); err != nil {
		log.Fatalf("persist storage provider inventory: %v", err)
	}
	if managedGitLab, found, err := st.ReadGitLabProviderSettings(); err != nil {
		log.Fatalf("read managed GitLab provider settings: %v", err)
	} else if found {
		if err := artifacts.ApplyGitLabProviderSettings(managedGitLab); err != nil {
			log.Fatalf("apply managed GitLab provider settings: %v", err)
		}
	}
	if cfg.GitLabRequireSecretRefs && len(gitLabRules) > 0 {
		effective := artifacts.GitLabProviderSettings()
		if strings.TrimSpace(effective.WebhookSecretRef) == "" {
			log.Fatal("GitLab automation rules require a governed webhook secret reference")
		}
		if _, err := artifacts.ResolveGitLabWebhookSecret(); err != nil {
			log.Fatalf("resolve managed GitLab webhook secret: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go lifecycle.NewMonitor(st, scheduler, cfg.ReconcileInterval, cfg.RunnerTimeout).
		WithNotificationRetention(cfg.NotificationRetention).
		Run(ctx)

	server := api.NewServerWithOptions(st, scheduler, artifacts, api.ServerOptions{
		Auth:                   authBootstrap,
		AuthManager:            authManager,
		DryRun:                 cfg.DryRun,
		AuditArchiveHMACKey:    cfg.AuditArchiveHMACKey,
		AuditArchiveHMACKeyID:  cfg.AuditArchiveHMACKeyID,
		RunnerExecutionHMACKey: cfg.RunnerExecutionHMACKey,
		RunnerCapabilityTTL:    cfg.RunnerCapabilityTTL,
		UploadMaxBytes:         cfg.UploadMaxBytes,
		GitLabWebhookSecret:    gitLabWebhookSecret,
		GitLabWebhookResolver:  gitLabWebhookResolver,
		GitLabAutomationRules:  gitLabRules,
		GitLabStatusWriteback:  cfg.GitLabStatusWriteback,
		SecretResolver:         secretReferenceResolver,
		SecretBackend:          secretManager,
		ConfiguredSecretRefs: []string{
			cfg.GitLabProviderSecretRef,
			cfg.GitLabWebhookSecretRef,
			cfg.ComponentInputS3.AccessKeySecretRef,
			cfg.ComponentInputS3.SecretKeySecretRef,
			cfg.ComponentInputS3.SessionTokenSecretRef,
		},
		GitLabProviderSecretRef:          cfg.GitLabProviderSecretRef,
		GitLabWebhookSecretRef:           cfg.GitLabWebhookSecretRef,
		WindowsSigningConfigured:         strings.TrimSpace(cfg.WindowsSigningCmd) != "",
		CORSAllowedOrigins:               cfg.CORSAllowedOrigins,
		MaxJSONBodyBytes:                 cfg.MaxJSONBodyBytes,
		NotificationAllowPrivateNetworks: cfg.NotificationAllowPrivateNetworks,
		NotificationAllowedHosts:         cfg.NotificationAllowedHosts,
	})
	go server.RunComponentBuildRequests(ctx, cfg.ReconcileInterval)
	go func() {
		if err := server.RunGitLabHub(ctx); err != nil {
			log.Printf("GitLab hub stopped: %v", err)
		}
	}()
	go func() {
		ticker := time.NewTicker(cfg.ReconcileInterval)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			if err := server.ReconcileProductReleaseRepackages(); err != nil {
				log.Printf("release repackage reconciliation: %v", err)
			}
			if err := server.ReconcileProductReleaseNotifications(); err != nil {
				log.Printf("release notification reconciliation: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	if cfg.AuthSessionPruneEnabled {
		go server.RunAuthSessionPruner(ctx, cfg.AuthSessionPruneInterval, cfg.AuthSessionPruneGrace)
	}
	if cfg.UploadPruneEnabled {
		go server.RunUploadPruner(ctx, cfg.UploadPruneInterval, cfg.UploadPruneBatchLimit)
	}

	addr := ":" + cfg.Port
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           server.Routes(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("packaging api listening on %s", addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			stop()
			log.Fatal(err)
		}
	case <-ctx.Done():
		log.Printf("shutdown signal received; draining HTTP server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown error: %v", err)
		}
		if err := <-errCh; err != nil {
			log.Fatal(err)
		}
		log.Printf("packaging api stopped cleanly")
	}
}

type authStateProvider struct {
	manager *api.AuthManager
}

func (p authStateProvider) AuthEnabled() bool {
	return p.manager.Snapshot().Enabled
}

func (p authStateProvider) AuthRunnerToken() string {
	return p.manager.Snapshot().RunnerToken
}
