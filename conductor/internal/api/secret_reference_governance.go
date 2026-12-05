package api

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
	"vela/conductor/internal/store"
)

// Online verification is deliberately a point-in-time signal. Requiring a
// periodic re-check prevents an old success from being presented as healthy
// forever after permissions, network policy, or the external value changed.
const secretReferenceVerificationMaxAge = 7 * 24 * time.Hour

type secretReferenceUsage struct {
	products       map[string]struct{}
	builds         map[string]struct{}
	configurations int
}

type secretReferenceInventory struct {
	byReference map[string]*secretReferenceUsage
}

func normalizeConfiguredSecretRefs(values []string) []string {
	unique := map[string]struct{}{}
	for _, value := range values {
		if canonical, ok := canonicalSecretReference(value); ok {
			unique[canonical] = struct{}{}
		}
	}
	result := make([]string, 0, len(unique))
	for value := range unique {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func normalizeConfiguredSecretRef(value string) string {
	canonical, _ := canonicalSecretReference(value)
	return canonical
}

func (s Server) gitLabProviderCredentialRef() string {
	if manager, ok := s.artifacts.(gitLabProviderSettingsManager); ok {
		settings := manager.GitLabProviderSettings()
		if settings.Origin == "managed" && !settings.Enabled {
			return ""
		}
		if reference := normalizeConfiguredSecretRef(settings.SecretRef); reference != "" {
			return reference
		}
	}
	return s.gitLabProviderSecretRef
}

func (s Server) gitLabWebhookCredentialRef() string {
	if manager, ok := s.artifacts.(gitLabProviderSettingsManager); ok {
		settings := manager.GitLabProviderSettings()
		if settings.Origin == "managed" {
			return normalizeConfiguredSecretRef(settings.WebhookSecretRef)
		}
		if reference := normalizeConfiguredSecretRef(settings.WebhookSecretRef); reference != "" {
			return reference
		}
	}
	return s.gitLabWebhookSecretRef
}

func (s Server) activeConfiguredSecretRefs() []string {
	configured := append([]string(nil), s.configuredSecretRefs...)
	if registry, ok := s.artifacts.(interface {
		StorageProviders() []domain.StorageProviderSnapshot
	}); ok {
		for _, provider := range registry.StorageProviders() {
			settings := provider.Settings
			configured = append(configured, settings.SecretRef, settings.AccessKeySecretRef, settings.SecretKeySecretRef, settings.SessionTokenSecretRef)
		}
	}
	managementRef := ""
	if manager, ok := s.artifacts.(gitLabProviderSettingsManager); ok {
		settings := manager.GitLabProviderSettings()
		managementRef = settings.WebhookManagementSecretRef
		if settings.Origin != "managed" {
			return normalizeConfiguredSecretRefs(append(configured, s.gitLabProviderCredentialRef(), s.gitLabWebhookCredentialRef(), managementRef))
		}
		bootstrapProviderRef := normalizeConfiguredSecretRef(s.gitLabProviderSecretRef)
		webhookRef := normalizeConfiguredSecretRef(s.gitLabWebhookSecretRef)
		filtered := configured[:0]
		for _, reference := range configured {
			canonical := normalizeConfiguredSecretRef(reference)
			if canonical != bootstrapProviderRef && canonical != webhookRef {
				filtered = append(filtered, reference)
			}
		}
		configured = append(filtered, settings.SecretRef, settings.WebhookSecretRef, settings.WebhookManagementSecretRef)
	}
	return normalizeConfiguredSecretRefs(append(configured, s.gitLabProviderCredentialRef(), s.gitLabWebhookCredentialRef(), managementRef))
}

func canonicalSecretReference(value string) (string, bool) {
	name, ok := secret.ParseRef(value)
	if !ok {
		return "", false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	return "secret:" + name, true
}

func newSecretReferenceInventory(configured []string) secretReferenceInventory {
	inventory := secretReferenceInventory{byReference: map[string]*secretReferenceUsage{}}
	for _, reference := range configured {
		inventory.add(reference, "configuration", "")
	}
	return inventory
}

func (inventory *secretReferenceInventory) add(reference string, kind string, id string) {
	canonical, ok := canonicalSecretReference(reference)
	if !ok {
		return
	}
	if inventory.byReference == nil {
		inventory.byReference = map[string]*secretReferenceUsage{}
	}
	usage := inventory.byReference[canonical]
	if usage == nil {
		usage = &secretReferenceUsage{products: map[string]struct{}{}, builds: map[string]struct{}{}}
		inventory.byReference[canonical] = usage
	}
	switch kind {
	case "product":
		usage.products[id] = struct{}{}
	case "build":
		usage.builds[id] = struct{}{}
	case "configuration":
		usage.configurations++
	}
}

func (inventory secretReferenceInventory) usageCount(reference string) int {
	canonical, ok := canonicalSecretReference(reference)
	if !ok {
		return 0
	}
	usage := inventory.byReference[canonical]
	if usage == nil {
		return 0
	}
	return len(usage.products) + len(usage.builds) + usage.configurations
}

func (s Server) secretReferenceInventoryFromBuilds(builds []domain.Build) (secretReferenceInventory, bool) {
	inventory := newSecretReferenceInventory(s.activeConfiguredSecretRefs())
	for _, build := range builds {
		if !buildMayResolveSecrets(build.Status) {
			continue
		}
		for _, reference := range secret.SecretRefs(build) {
			inventory.add("secret:"+reference, "build", build.ID)
		}
	}
	registries, err := s.store.ListOCIRegistries()
	if err != nil {
		return inventory, false
	}
	for _, registry := range registries {
		inventory.add(registry.SecretRef, "configuration", "oci-registry/"+registry.ID)
	}
	if err := s.store.ReleaseTransaction(func(transaction *store.ReleaseTransaction) error {
		for _, policy := range transaction.Policies {
			if policy.AccessMode == "token" {
				inventory.add(policy.TokenSecretRef, "configuration", "release-channel/"+policy.ProductID+"/"+policy.Channel)
			}
		}
		return nil
	}); err != nil {
		return inventory, false
	}

	products, err := s.store.ListProducts()
	if err != nil {
		return inventory, false
	}
	for _, product := range products {
		// SecretRefs already implements a bounded, type-safe traversal. Wrapping
		// the current product in FinalConfig lets inventory use the exact same
		// reference parser as dispatch.
		projection := domain.Build{FinalConfig: map[string]any{"product": product}}
		for _, reference := range secret.SecretRefs(projection) {
			inventory.add("secret:"+reference, "product", product.ID)
		}
		for _, kind := range []string{"profiles", "customers"} {
			overlays, err := s.store.ListOverlays(product.ID, kind)
			if err != nil {
				return inventory, false
			}
			for _, overlay := range overlays {
				projection := domain.Build{FinalConfig: map[string]any{"overlay": overlay.Data}}
				for _, reference := range secret.SecretRefs(projection) {
					inventory.add("secret:"+reference, "product", product.ID+"/"+kind+"/"+overlay.Name)
				}
			}
		}
	}
	return inventory, true
}

func buildMayResolveSecrets(status string) bool {
	switch status {
	case domain.BuildSucceeded, "preview_validated", "published":
		return false
	default:
		return true
	}
}

func (s Server) loadSecretReferenceInventory() (secretReferenceInventory, bool, error) {
	builds, err := s.store.ListBuilds()
	if err != nil {
		return newSecretReferenceInventory(s.activeConfiguredSecretRefs()), false, err
	}
	inventory, complete := s.secretReferenceInventoryFromBuilds(builds)
	if !complete {
		return inventory, false, errors.New("secret reference product inventory is unavailable")
	}
	return inventory, true, nil
}

// secretReferenceUsageCount is used by deletion to fail closed when current
// products, retriable/active builds, or process configuration still consume a
// reference. It returns no resource identities, keeping the API aggregate-only.
func (s Server) secretReferenceUsageCount(reference string) (int, error) {
	inventory, complete, err := s.loadSecretReferenceInventory()
	if err != nil || !complete {
		if err == nil {
			err = errors.New("secret reference usage inventory is incomplete")
		}
		return 0, err
	}
	return inventory.usageCount(reference), nil
}

// enforceSecretReferenceGovernance is the production data-plane gate. It is
// intentionally narrower than readiness: stale validation degrades the control
// plane, while an unregistered, disabled, or expired reference cannot be used
// to resolve a secret or dispatch work.
func (s Server) enforceSecretReferenceGovernance(required []string, now time.Time) error {
	canonicalRequired := map[string]struct{}{}
	for _, value := range required {
		canonical, ok := canonicalSecretReference(value)
		if !ok {
			// secret.SecretRefs returns parsed names rather than the original
			// secret: form. Re-add the scheme for internal callers.
			canonical, ok = canonicalSecretReference("secret:" + strings.TrimSpace(value))
		}
		if ok {
			canonicalRequired[canonical] = struct{}{}
		}
	}
	if len(canonicalRequired) == 0 {
		return nil
	}

	references, err := s.store.ListSecretReferences()
	if err != nil {
		return apperr.System("SECRET_REFERENCE_GOVERNANCE_UNAVAILABLE", "secret reference governance is unavailable", err)
	}
	registered := make(map[string]domain.SecretReference, len(references))
	for _, reference := range references {
		if canonical, ok := canonicalSecretReference(reference.SecretRef); ok {
			registered[canonical] = reference
		}
	}
	for requiredReference := range canonicalRequired {
		reference, ok := registered[requiredReference]
		if !ok {
			return apperr.Conflict("SECRET_REFERENCE_UNMANAGED", "a required secret reference is not registered")
		}
		if reference.Status != "enabled" {
			return apperr.Conflict("SECRET_REFERENCE_DISABLED", "a required secret reference is disabled")
		}
		if reference.ExpiresAt != nil && !reference.ExpiresAt.After(now) {
			return apperr.Conflict("SECRET_REFERENCE_EXPIRED", "a required secret reference is expired")
		}
	}
	return nil
}

func (s Server) enforceConfiguredSecretReferenceGovernance(reference string, now time.Time) error {
	if strings.TrimSpace(reference) == "" {
		return nil
	}
	return s.enforceSecretReferenceGovernance([]string{reference}, now)
}

func isGitLabComponentSource(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "gitlab-package", "gitlab-job-artifact", "gitlab-container-image":
		return true
	default:
		return false
	}
}

func secretGovernanceErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var appErr *apperr.AppError
	if errors.As(err, &appErr) && strings.TrimSpace(appErr.Code) != "" {
		return appErr.Code
	}
	return "SECRET_REFERENCE_GOVERNANCE_UNAVAILABLE"
}

func (s Server) recordBuildSecretGovernanceAudit(r *http.Request, build domain.Build, refs []string, stage string, checkErr error) {
	if len(refs) == 0 {
		return
	}
	status, summary := "success", "build secret-reference governance check passed"
	if checkErr != nil {
		status, summary = "blocked", "build secret-reference governance check blocked dispatch"
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "secret.governance.check",
		ResourceType: "secret_governance",
		ResourceID:   build.ID,
		BuildID:      build.ID,
		ProductID:    build.ProductID,
		Status:       status,
		Summary:      summary,
		Metadata: map[string]string{
			"secretCount": strconv.Itoa(len(refs)),
			"stage":       stage,
			"reason":      secretGovernanceErrorCode(checkErr),
		},
	})
}

func (s Server) recordRuntimeSecretGovernanceFailure(r *http.Request, resourceID string, stage string, checkErr error) {
	if checkErr == nil {
		return
	}
	s.recordAudit(r, domain.AuditEvent{
		Action:       "secret.governance.check",
		ResourceType: "source_provider",
		ResourceID:   resourceID,
		Status:       "blocked",
		Summary:      "runtime secret-reference governance check blocked credential use",
		Metadata: map[string]string{
			"secretCount": "1",
			"stage":       stage,
			"reason":      secretGovernanceErrorCode(checkErr),
		},
	})
}

func summarizeSecretReferenceGovernance(
	references []domain.SecretReference,
	inventory secretReferenceInventory,
	backendEnabled bool,
	inventoryComplete bool,
	now time.Time,
) domain.SecretReferenceReadiness {
	result := domain.SecretReferenceReadiness{
		Status:            "ready",
		Total:             len(references),
		BackendEnabled:    backendEnabled,
		InventoryComplete: inventoryComplete,
		InUse:             len(inventory.byReference),
	}
	registered := make(map[string]domain.SecretReference, len(references))
	for _, reference := range references {
		canonical, ok := canonicalSecretReference(reference.SecretRef)
		if ok {
			registered[canonical] = reference
		}
		if reference.Status != "enabled" {
			continue
		}
		result.Enabled++
		if reference.ExpiresAt != nil {
			if !reference.ExpiresAt.After(now) {
				result.Expired++
			} else if reference.ExpiresAt.Before(now.Add(30 * 24 * time.Hour)) {
				result.Expiring++
			}
		}
		if reference.LastCheckAt == nil {
			result.Unchecked++
			continue
		}
		if reference.LastFailureAt != nil && (reference.LastSuccessAt == nil || reference.LastFailureAt.After(*reference.LastSuccessAt)) {
			result.Failing++
			continue
		}
		if reference.LastSuccessAt == nil {
			result.Unchecked++
			continue
		}
		if now.Sub(*reference.LastSuccessAt) > secretReferenceVerificationMaxAge {
			result.Stale++
			continue
		}
		result.Healthy++
	}
	for usedReference := range inventory.byReference {
		reference, ok := registered[usedReference]
		if !ok {
			result.Unmanaged++
			continue
		}
		if reference.Status != "enabled" {
			result.DisabledInUse++
		}
	}

	if !backendEnabled || !inventoryComplete || result.Failing > 0 || result.Expired > 0 || result.Unmanaged > 0 || result.DisabledInUse > 0 {
		result.Status = "not_ready"
	} else if result.Unchecked > 0 || result.Expiring > 0 || result.Stale > 0 {
		result.Status = "degraded"
	}
	return result
}

func buildSecretReferenceOperationalMetrics(
	references []domain.SecretReference,
	inventory secretReferenceInventory,
	storeOK bool,
	inventoryComplete bool,
	backendEnabled bool,
	now time.Time,
) string {
	var result strings.Builder
	result.WriteString("# HELP vela_secret_reference_store_up Whether the secret-reference governance store is readable.\n")
	result.WriteString("# TYPE vela_secret_reference_store_up gauge\n")
	fmt.Fprintf(&result, "vela_secret_reference_store_up %d\n", boolMetric(storeOK))
	result.WriteString("# HELP vela_secret_reference_inventory_up Whether all configured, product, and actionable-build references were inventoried.\n")
	result.WriteString("# TYPE vela_secret_reference_inventory_up gauge\n")
	fmt.Fprintf(&result, "vela_secret_reference_inventory_up %d\n", boolMetric(inventoryComplete))
	result.WriteString("# HELP vela_secret_reference_backend_enabled Whether online secret-reference resolution is configured.\n")
	result.WriteString("# TYPE vela_secret_reference_backend_enabled gauge\n")
	fmt.Fprintf(&result, "vela_secret_reference_backend_enabled %d\n", boolMetric(backendEnabled))
	if !storeOK {
		return result.String()
	}

	readiness := summarizeSecretReferenceGovernance(references, inventory, backendEnabled, inventoryComplete, now)
	values := map[string]int{
		"disabled_in_use": readiness.DisabledInUse,
		"enabled":         readiness.Enabled,
		"expired":         readiness.Expired,
		"expiring":        readiness.Expiring,
		"failing":         readiness.Failing,
		"healthy":         readiness.Healthy,
		"in_use":          readiness.InUse,
		"stale":           readiness.Stale,
		"total":           readiness.Total,
		"unchecked":       readiness.Unchecked,
		"unmanaged":       readiness.Unmanaged,
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result.WriteString("# HELP vela_secret_references Secret reference governance counts by state.\n")
	result.WriteString("# TYPE vela_secret_references gauge\n")
	for _, key := range keys {
		fmt.Fprintf(&result, "vela_secret_references{state=%q} %d\n", key, values[key])
	}
	return result.String()
}

func boolMetric(value bool) int {
	if value {
		return 1
	}
	return 0
}
