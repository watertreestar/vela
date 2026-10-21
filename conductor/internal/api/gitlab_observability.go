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
	return builder.String()
}
