package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"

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
	if cfg.AuthEnabled && cfg.RunnerExecutionHMACKey == "" {
		log.Fatal("RUNNER_EXECUTION_HMAC_KEY is required when AUTH_ENABLED=true")
	}
	gitLabRules, err := api.ParseGitLabAutomationRules(cfg.GitLabAutomationRulesJSON)
	if err != nil {
		log.Fatal(err)
	}
	gitLabWebhookSecret := cfg.GitLabWebhookSecret
	var gitLabWebhookResolver func() (string, error)
	if cfg.GitLabWebhookSecretRef != "" {
		gitLabWebhookResolver = func() (string, error) {
			secretResolver, err := secret.NewResolver(cfg)
			if err != nil {
				return "", err
			}
			value, err := secretResolver.ResolveRef(cfg.GitLabWebhookSecretRef)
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
	} else if cfg.GitLabRequireSecretRefs && len(gitLabRules) > 0 {
		log.Fatal("GITLAB_REQUIRE_SECRET_REFS=true requires GITLAB_WEBHOOK_SECRET_REF when automation rules are configured")
	}

	st, err := store.New(cfg)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}

	scheduler, err := nomad.NewScheduler(cfg)
	if err != nil {
		log.Fatalf("init scheduler: %v", err)
	}
	artifacts, err := artifact.NewStore(cfg)
	if err != nil {
		log.Fatalf("init artifact store: %v", err)
	}

	go lifecycle.NewMonitor(st, scheduler, cfg.ReconcileInterval, cfg.RunnerTimeout).
		WithNotificationRetention(cfg.NotificationRetention).
		Run(context.Background())
	var secretReferenceResolver func(string) (string, error)
	if backend := strings.ToLower(strings.TrimSpace(cfg.SecretBackend)); backend != "disabled" && backend != "none" {
		secretReferenceResolver = func(ref string) (string, error) {
			resolver, err := secret.NewResolver(cfg)
			if err != nil {
				return "", err
			}
			return resolver.ResolveRef(ref)
		}
	}

	server := api.NewServerWithOptions(st, scheduler, artifacts, api.ServerOptions{
		Auth: api.AuthConfig{
			Enabled:          cfg.AuthEnabled,
			AdminToken:       cfg.AuthAdminToken,
			OperatorToken:    cfg.AuthOperatorToken,
			ViewerToken:      cfg.AuthViewerToken,
			RunnerToken:      cfg.AuthRunnerToken,
			OIDCIssuer:       cfg.OIDCIssuer,
			OIDCAudience:     cfg.OIDCAudience,
			OIDCJWKSURL:      cfg.OIDCJWKSURL,
			OIDCTokenURL:     cfg.OIDCTokenURL,
			OIDCClientID:     cfg.OIDCClientID,
			OIDCClientSecret: cfg.OIDCClientSecret,
			OIDCRoleClaim:    cfg.OIDCRoleClaim,
			OIDCSubClaim:     cfg.OIDCSubjectClaim,
			OIDCAdminRole:    cfg.OIDCAdminRole,
			OIDCOperatorRole: cfg.OIDCOperatorRole,
			OIDCViewerRole:   cfg.OIDCViewerRole,
			SessionHMACKey:   cfg.AuthSessionHMACKey,
			SessionTTL:       cfg.AuthSessionTTL,
			SessionStore:     cfg.AuthSessionStoreEnabled,
		},
		AuditArchiveHMACKey:    cfg.AuditArchiveHMACKey,
		AuditArchiveHMACKeyID:  cfg.AuditArchiveHMACKeyID,
		RunnerExecutionHMACKey: cfg.RunnerExecutionHMACKey,
		RunnerCapabilityTTL:    cfg.RunnerCapabilityTTL,
		GitLabWebhookSecret:    gitLabWebhookSecret,
		GitLabWebhookResolver:  gitLabWebhookResolver,
		GitLabAutomationRules:  gitLabRules,
		GitLabStatusWriteback:  cfg.GitLabStatusWriteback,
		SecretResolver:         secretReferenceResolver,
	})
	addr := ":" + cfg.Port
	log.Printf("packaging api listening on %s", addr)
	if err := http.ListenAndServe(addr, server.Routes()); err != nil {
		log.Fatal(err)
	}
}
