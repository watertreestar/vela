package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

func (s *Store) GitLabProviderReadiness(ctx context.Context, refresh bool) domain.GitLabProviderReadiness {
	s.gitlabReadinessMu.Lock()
	defer s.gitlabReadinessMu.Unlock()
	now := time.Now().UTC()
	if !refresh && !s.gitlabReadinessExpiresAt.IsZero() && now.Before(s.gitlabReadinessExpiresAt) {
		return s.decorateGitLabReadiness(s.gitlabReadinessCache, now)
	}
	result := s.checkGitLabProviderReadiness(ctx, now)
	s.gitlabReadinessCache = result
	s.gitlabReadinessExpiresAt = now.Add(s.gitlabReadinessCacheTTL)
	return s.decorateGitLabReadiness(result, now)
}

func (s *Store) decorateGitLabReadiness(result domain.GitLabProviderReadiness, now time.Time) domain.GitLabProviderReadiness {
	if s.gitlabResilience != nil {
		snapshot := s.gitlabResilience.snapshot(now)
		result.CircuitState = snapshot.CircuitState
		result.CircuitOpenUntil = snapshot.CircuitOpenUntil
		result.InFlightRequests = snapshot.InFlight
		result.RequestsTotal = snapshot.RequestsTotal
		result.FailuresTotal = snapshot.FailuresTotal
		result.RetriesTotal = snapshot.RetriesTotal
		result.RejectedTotal = snapshot.RejectedTotal
		if snapshot.CircuitState == "open" && (result.Status == "ready" || result.Status == "degraded") {
			result.Status = "not_ready"
			result.ErrorCode = "GITLAB_CIRCUIT_OPEN"
			result.Message = "GitLab provider circuit is open after repeated transient failures"
		}
	}
	result.CatalogCacheHits, result.CatalogCacheMisses = s.gitlabCatalogCache.snapshot()
	return result
}

func (s *Store) checkGitLabProviderReadiness(ctx context.Context, now time.Time) domain.GitLabProviderReadiness {
	result := domain.GitLabProviderReadiness{
		ProviderID: s.gitlabProviderID, Status: "not_ready", Configured: s.gitlabPackageBaseURL != "",
		AuthConfigured: s.gitlabAuthConfigured, AuthMode: s.gitlabAuthMode,
		LegacyCredential: s.gitlabLegacyTokenConfigured, CheckedAt: now,
	}
	if !result.Configured {
		result.Status, result.ErrorCode, result.Message = "disabled", "GITLAB_PROVIDER_DISABLED", "GitLab provider is not configured"
		return result
	}
	if !result.AuthConfigured {
		result.ErrorCode, result.Message = "GITLAB_CREDENTIAL_UNAVAILABLE", "GitLab provider credential is not configured"
		return result
	}
	project := strings.TrimSpace(s.gitlabReadinessProject)
	if project == "" {
		for _, candidate := range s.gitlabAllowedProjects {
			candidate = strings.TrimSpace(candidate)
			if candidate != "" && !hasWildcard(candidate) {
				project = candidate
				break
			}
		}
	}
	if project == "" {
		result.ErrorCode, result.Message = "GITLAB_READINESS_PROJECT_REQUIRED", "configure an exact allowlisted GitLab readiness project"
		return result
	}
	if !gitLabProjectAllowed(project, s.gitlabAllowedProjects) {
		result.ErrorCode, result.Message = "GITLAB_READINESS_PROJECT_FORBIDDEN", "GitLab readiness project is outside the provider allowlist"
		return result
	}
	result.ReadinessProject = project
	endpoint := s.gitlabPackageBaseURL + "/api/v4/projects/" + gitlabProjectPath(project) + "/packages?per_page=1&package_type=generic"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		result.ErrorCode, result.Message = "GITLAB_READINESS_REQUEST_INVALID", "GitLab readiness request could not be created"
		return result
	}
	if err := s.applyGitLabAPIAuth(request); err != nil {
		result.ErrorCode, result.Message = "GITLAB_CREDENTIAL_UNAVAILABLE", "GitLab provider credential could not be resolved"
		return result
	}
	started := time.Now()
	response, err := s.httpClient.Do(request)
	result.LatencyMillis = time.Since(started).Milliseconds()
	if err != nil {
		if errors.Is(err, errGitLabCircuitOpen) {
			result.ErrorCode, result.Message = "GITLAB_CIRCUIT_OPEN", "GitLab provider circuit is open after repeated transient failures"
			return result
		}
		result.ErrorCode, result.Message = "GITLAB_PROVIDER_UNREACHABLE", "GitLab provider could not be reached"
		return result
	}
	defer response.Body.Close()
	result.Reachable = true
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		result.ErrorCode, result.Message = "GITLAB_PROVIDER_AUTH_FAILED", "GitLab provider rejected the configured credential"
		return result
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		result.ErrorCode = "GITLAB_PROVIDER_UNHEALTHY"
		result.Message = fmt.Sprintf("GitLab readiness endpoint returned HTTP %d", response.StatusCode)
		return result
	}
	result.Authenticated = true
	result.Status = "ready"
	if result.LegacyCredential {
		result.Status = "degraded"
		result.ErrorCode = "GITLAB_LEGACY_CREDENTIAL"
		result.Message = "migrate GITLAB_PACKAGE_TOKEN to GITLAB_PROVIDER_SECRET_REF"
	}
	return result
}
