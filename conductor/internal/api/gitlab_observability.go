package api

import (
	"strconv"
	"strings"

	"vela/conductor/internal/domain"
)

func buildGitLabProviderMetrics(readiness domain.GitLabProviderReadiness) string {
	var builder strings.Builder
	labels := []metricLabel{
		{name: "provider_id", value: firstNonEmpty(readiness.ProviderID, "unknown")},
		{name: "auth_mode", value: firstNonEmpty(readiness.AuthMode, "unknown")},
	}
	writeMetricHelp(&builder, "vela_gitlab_provider_configured", "Whether the GitLab provider has a base URL configured.")
	writeMetricType(&builder, "vela_gitlab_provider_configured", "gauge")
	writeMetricInt(&builder, "vela_gitlab_provider_configured", labels, boolMetric(readiness.Configured))
	writeMetricHelp(&builder, "vela_gitlab_provider_up", "Whether the configured GitLab provider passed its live package-readiness check.")
	writeMetricType(&builder, "vela_gitlab_provider_up", "gauge")
	writeMetricInt(&builder, "vela_gitlab_provider_up", labels, boolMetric(readiness.Status == "ready" || readiness.Status == "degraded"))
	writeMetricHelp(&builder, "vela_gitlab_provider_authenticated", "Whether GitLab accepted the configured provider credential.")
	writeMetricType(&builder, "vela_gitlab_provider_authenticated", "gauge")
	writeMetricInt(&builder, "vela_gitlab_provider_authenticated", labels, boolMetric(readiness.Authenticated))
	writeMetricHelp(&builder, "vela_gitlab_provider_legacy_credential", "Whether deprecated GITLAB_PACKAGE_TOKEN configuration is active.")
	writeMetricType(&builder, "vela_gitlab_provider_legacy_credential", "gauge")
	writeMetricInt(&builder, "vela_gitlab_provider_legacy_credential", labels, boolMetric(readiness.LegacyCredential))
	writeMetricHelp(&builder, "vela_gitlab_provider_readiness_latency_seconds", "GitLab provider readiness request latency in seconds.")
	writeMetricType(&builder, "vela_gitlab_provider_readiness_latency_seconds", "gauge")
	writeMetricLine(&builder, "vela_gitlab_provider_readiness_latency_seconds", metricKey(labels...), strconv.FormatFloat(float64(readiness.LatencyMillis)/1000, 'f', 3, 64))
	writeMetricHelp(&builder, "vela_gitlab_provider_circuit_open", "Whether the GitLab provider circuit breaker is open.")
	writeMetricType(&builder, "vela_gitlab_provider_circuit_open", "gauge")
	writeMetricInt(&builder, "vela_gitlab_provider_circuit_open", labels, boolMetric(readiness.CircuitState == "open"))
	writeMetricHelp(&builder, "vela_gitlab_provider_inflight_requests", "Current in-flight GitLab provider requests.")
	writeMetricType(&builder, "vela_gitlab_provider_inflight_requests", "gauge")
	writeMetricLine(&builder, "vela_gitlab_provider_inflight_requests", metricKey(labels...), strconv.FormatInt(readiness.InFlightRequests, 10))
	for _, metric := range []struct {
		name, help string
		value      uint64
	}{
		{"vela_gitlab_provider_requests_total", "GitLab provider requests admitted by the resilience layer.", readiness.RequestsTotal},
		{"vela_gitlab_provider_failures_total", "GitLab provider requests ending in a transient failure.", readiness.FailuresTotal},
		{"vela_gitlab_provider_retries_total", "GitLab provider retry attempts.", readiness.RetriesTotal},
		{"vela_gitlab_provider_rejected_total", "GitLab provider requests rejected by the circuit breaker.", readiness.RejectedTotal},
		{"vela_gitlab_catalog_cache_hits_total", "GitLab catalog cache hits.", readiness.CatalogCacheHits},
		{"vela_gitlab_catalog_cache_misses_total", "GitLab catalog cache misses.", readiness.CatalogCacheMisses},
	} {
		writeMetricHelp(&builder, metric.name, metric.help)
		writeMetricType(&builder, metric.name, "counter")
		writeMetricLine(&builder, metric.name, metricKey(labels...), strconv.FormatUint(metric.value, 10))
	}
	return builder.String()
}
