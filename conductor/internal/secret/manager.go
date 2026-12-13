package secret

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

// Manager hot-swaps the operator-safe part of secret backend configuration.
// Tokens remain sourced from the immutable bootstrap configuration.
type Manager struct {
	mu        sync.RWMutex
	bootstrap config.Config
	settings  domain.SecretBackendSettings
}

func NewManager(cfg config.Config) (*Manager, error) {
	settings := settingsFromConfig(cfg)
	if _, err := NewResolver(configForSettings(cfg, settings)); err != nil {
		return nil, err
	}
	return &Manager{bootstrap: cfg, settings: settings}, nil
}

func (m *Manager) Settings() domain.SecretBackendSettings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.settings
}

func (m *Manager) ResolveRef(ref string) (string, error) {
	m.mu.RLock()
	cfg := configForSettings(m.bootstrap, m.settings)
	m.mu.RUnlock()
	resolver, err := NewResolver(cfg)
	if err != nil {
		return "", err
	}
	return resolver.ResolveRef(ref)
}

func (m *Manager) ResolveBuild(build domain.Build) (map[string]string, error) {
	m.mu.RLock()
	cfg := configForSettings(m.bootstrap, m.settings)
	m.mu.RUnlock()
	resolver, err := NewResolver(cfg)
	if err != nil {
		return nil, err
	}
	return resolver.ResolveBuild(build)
}

func (m *Manager) SecretEnvPrefix() string {
	m.mu.RLock()
	prefix := m.settings.EnvPrefix
	m.mu.RUnlock()
	if prefix == "" {
		return "PACKAGING_SECRET_"
	}
	return prefix
}

func (m *Manager) TestSettings(settings domain.SecretBackendSettings, testRef string) error {
	normalized, err := m.prepareManagedSettings(settings)
	if err != nil {
		return err
	}
	resolver, err := NewResolver(configForSettings(m.bootstrap, normalized))
	if err != nil {
		return err
	}
	if strings.TrimSpace(testRef) == "" {
		return resolver.Probe()
	}
	value, err := resolver.ResolveRef(testRef)
	if err != nil {
		return err
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("test secret reference resolved to an empty value")
	}
	return nil
}

func (m *Manager) ApplySettings(settings domain.SecretBackendSettings) error {
	normalized, err := m.prepareManagedSettings(settings)
	if err != nil {
		return err
	}
	if _, err := NewResolver(configForSettings(m.bootstrap, normalized)); err != nil {
		return err
	}
	m.mu.Lock()
	m.settings = normalized
	m.mu.Unlock()
	return nil
}

func (m *Manager) validateManagedSettings(settings domain.SecretBackendSettings) error {
	_, err := m.prepareManagedSettings(settings)
	return err
}

func (m *Manager) prepareManagedSettings(settings domain.SecretBackendSettings) (domain.SecretBackendSettings, error) {
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	if settings.Backend == "" {
		settings.Backend = "env"
	}
	switch settings.Backend {
	case "env", "file", "sops", "vault", "vault-kv2", "nomad", "nomad-var", "nomad-variables", "disabled", "none":
	default:
		return settings, policyViolation("backend", fmt.Sprintf("unsupported secret backend %q", settings.Backend))
	}

	switch settings.Backend {
	case "env":
		if hasControlChars(settings.EnvPrefix) {
			return settings, policyViolation("envPrefix", "envPrefix contains invalid control characters")
		}
	case "file":
		cleaned, err := validateAllowedSecretFilePath(settings.SecretFile, m.bootstrap.SecretFile, m.bootstrap.SecretAllowedFileDir, "secretFile")
		if err != nil {
			return settings, err
		}
		settings.SecretFile = cleaned
	case "sops":
		cmd, err := m.validateSOPSCommand(settings.SOPSCommand)
		if err != nil {
			return settings, err
		}
		settings.SOPSCommand = cmd
		cleaned, err := validateAllowedSecretFilePath(settings.SOPSFile, m.bootstrap.SOPSFile, m.bootstrap.SecretAllowedFileDir, "sopsFile")
		if err != nil {
			return settings, err
		}
		settings.SOPSFile = cleaned
		if err := validateMetadataField("sopsSecretField", settings.SOPSSecretField, false); err != nil {
			return settings, err
		}
	case "vault", "vault-kv2":
		addr, err := validateSameOriginEndpoint("vaultAddr", settings.VaultAddr, m.bootstrap.VaultAddr, "VAULT_ADDR")
		if err != nil {
			return settings, err
		}
		settings.VaultAddr = addr
		if err := validateMetadataField("vaultNamespace", settings.VaultNamespace, false); err != nil {
			return settings, err
		}
		if err := validateMetadataField("vaultKVMount", settings.VaultKVMount, true); err != nil {
			return settings, err
		}
		if err := validateMetadataField("vaultSecretField", settings.VaultSecretField, false); err != nil {
			return settings, err
		}
	case "nomad", "nomad-var", "nomad-variables":
		addr, err := validateSameOriginEndpoint("nomadAddr", settings.NomadAddr, m.bootstrap.NomadAddr, "NOMAD_ADDR")
		if err != nil {
			return settings, err
		}
		settings.NomadAddr = addr
		if err := validateMetadataField("nomadNamespace", settings.NomadNamespace, false); err != nil {
			return settings, err
		}
		if err := validateMetadataField("nomadRegion", settings.NomadRegion, false); err != nil {
			return settings, err
		}
		if err := validateMetadataField("nomadVariablePathPrefix", settings.NomadVariablePathPrefix, true); err != nil {
			return settings, err
		}
		if err := validateMetadataField("nomadVariableItemKey", settings.NomadVariableItemKey, false); err != nil {
			return settings, err
		}
	}

	if strings.TrimSpace(settings.SOPSCommand) == "" {
		if bootCmd := strings.TrimSpace(m.bootstrap.SOPSCommand); bootCmd != "" {
			settings.SOPSCommand = bootCmd
		}
	}

	return normalizeSettings(settings)
}

func (m *Manager) validateSOPSCommand(raw string) (string, error) {
	if hasControlChars(raw) {
		return "", policyViolation("sopsCommand", "sopsCommand contains invalid control characters")
	}
	trimmed := strings.TrimSpace(raw)
	bootCmd := strings.TrimSpace(m.bootstrap.SOPSCommand)
	if trimmed == "" {
		if bootCmd != "" {
			return bootCmd, nil
		}
		return "sops", nil
	}
	if trimmed == "sops" || (bootCmd != "" && trimmed == bootCmd) {
		return trimmed, nil
	}
	return "", policyViolation("sopsCommand", "sopsCommand is locked to the bootstrap SOPS command or default \"sops\"")
}

func validateSameOriginEndpoint(field string, requested string, bootstrapAddr string, envName string) (string, error) {
	boot := strings.TrimSpace(bootstrapAddr)
	if boot == "" {
		return "", policyViolation(field, fmt.Sprintf("%s must be configured in bootstrap environment before using this backend", envName))
	}
	bootOrigin, err := validateEndpointURL(boot)
	if err != nil {
		return "", policyViolation(field, fmt.Sprintf("bootstrap %s is invalid: %v", envName, err))
	}
	if hasControlChars(requested) {
		return "", policyViolation(field, fmt.Sprintf("%s contains invalid control characters", field))
	}
	req := strings.TrimSpace(requested)
	if req == "" {
		return boot, nil
	}
	reqOrigin, err := validateEndpointURL(req)
	if err != nil {
		return "", policyViolation(field, fmt.Sprintf("%s is not a valid http/https endpoint: %v", field, err))
	}
	if reqOrigin != bootOrigin {
		return "", policyViolation(field, fmt.Sprintf("%s must match the bootstrap %s origin", field, envName))
	}
	return req, nil
}

func validateEndpointURL(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("endpoint URL is required")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			return "", fmt.Errorf("endpoint URL must not contain whitespace or control characters")
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("endpoint URL must not contain query parameters or fragments")
	}
	return urlOrigin(parsed)
}

func validateMetadataField(field string, value string, disallowURLSeparators bool) error {
	if hasControlChars(value) {
		return policyViolation(field, fmt.Sprintf("%s contains invalid control characters", field))
	}
	if strings.Contains(value, "..") {
		return policyViolation(field, fmt.Sprintf("%s must not contain path traversal segments", field))
	}
	if disallowURLSeparators && strings.ContainsAny(value, "\\?#") {
		return policyViolation(field, fmt.Sprintf("%s contains disallowed characters", field))
	}
	return nil
}

func validateAllowedSecretFilePath(candidate string, bootstrapFile string, allowedDirsRaw string, field string) (string, error) {
	if hasControlChars(candidate) {
		return "", policyViolation(field, fmt.Sprintf("%s contains invalid control characters", field))
	}
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return "", policyViolation(field, fmt.Sprintf("%s is required", field))
	}

	bootFile := strings.TrimSpace(bootstrapFile)
	allowedDirs := parseAllowedFileDirs(allowedDirsRaw)
	if bootFile == "" && len(allowedDirs) == 0 {
		return "", policyViolation(field, fmt.Sprintf("%s is not allowed without a bootstrap file path or SECRET_ALLOWED_FILE_DIR", field))
	}

	cleaned := filepath.Clean(trimmed)
	absCandidate, err := filepath.Abs(cleaned)
	if err != nil {
		return "", policyViolation(field, fmt.Sprintf("%s is not a valid file path", field))
	}
	resolvedCandidate, err := evalPathWithParent(absCandidate)
	if err != nil {
		return "", policyViolation(field, fmt.Sprintf("%s could not be validated against allowed file boundaries", field))
	}
	if info, err := os.Stat(resolvedCandidate); err == nil && info.IsDir() {
		return "", policyViolation(field, fmt.Sprintf("%s must reference a file, not a directory", field))
	}

	if bootFile != "" {
		absBoot, err := filepath.Abs(filepath.Clean(bootFile))
		if err == nil {
			if resolvedBoot, err := evalPathWithParent(absBoot); err == nil {
				if sameFilePath(resolvedCandidate, resolvedBoot) {
					return cleaned, nil
				}
				resolvedBootDir := filepath.Dir(resolvedBoot)
				if isWithinDir(resolvedCandidate, resolvedBootDir) {
					return cleaned, nil
				}
			}
		}
	}

	for _, dir := range allowedDirs {
		absDir, err := filepath.Abs(filepath.Clean(dir))
		if err != nil {
			continue
		}
		resolvedDir, err := evalPathWithParent(absDir)
		if err != nil {
			continue
		}
		if isWithinDir(resolvedCandidate, resolvedDir) {
			return cleaned, nil
		}
	}

	return "", policyViolation(field, fmt.Sprintf("%s must reside within the bootstrap secret directory or SECRET_ALLOWED_FILE_DIR", field))
}

func parseAllowedFileDirs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := filepath.SplitList(raw)
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func evalPathWithParent(absPath string) (string, error) {
	cleaned := filepath.Clean(absPath)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return filepath.Clean(resolved), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if info, lerr := os.Lstat(cleaned); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("dangling symlink is not allowed")
	}
	var suffix []string
	current := cleaned
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return cleaned, nil
		}
		suffix = append([]string{filepath.Base(current)}, suffix...)
		current = parent
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Clean(filepath.Join(parts...)), nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if info, lerr := os.Lstat(current); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("dangling symlink ancestor is not allowed")
		}
	}
}

func isWithinDir(candidate string, dir string) bool {
	rel, err := filepath.Rel(dir, candidate)
	if err != nil {
		return false
	}
	rel = filepath.Clean(rel)
	if rel == "" || rel == "." || rel == ".." {
		return false
	}
	if filepath.IsAbs(rel) {
		return false
	}
	if strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func sameFilePath(a string, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func policyViolation(field string, message string) error {
	err := apperr.Validation("SECRET_BACKEND_POLICY_VIOLATION", message)
	if field != "" {
		err = err.WithField(field)
	}
	return err
}

func settingsFromConfig(cfg config.Config) domain.SecretBackendSettings {
	settings, _ := normalizeSettings(domain.SecretBackendSettings{
		Backend: cfg.SecretBackend, SecretFile: cfg.SecretFile, EnvPrefix: cfg.SecretEnvPrefix,
		SOPSFile: cfg.SOPSFile, SOPSCommand: cfg.SOPSCommand, SOPSSecretField: cfg.SOPSSecretField,
		VaultAddr: cfg.VaultAddr, VaultNamespace: cfg.VaultNamespace, VaultKVMount: cfg.VaultKVMount,
		VaultSecretField: cfg.VaultSecretField, VaultAuthMode: "bootstrap-token",
		NomadAddr: cfg.NomadAddr, NomadNamespace: cfg.NomadNamespace, NomadRegion: cfg.NomadRegion,
		NomadVariablePathPrefix: cfg.NomadVariablePathPrefix, NomadVariableItemKey: cfg.NomadVariableItemKey,
		NomadAuthMode: "bootstrap-token", Origin: "bootstrap",
	})
	return settings
}

func normalizeSettings(settings domain.SecretBackendSettings) (domain.SecretBackendSettings, error) {
	settings.Backend = strings.ToLower(strings.TrimSpace(settings.Backend))
	if settings.Backend == "" {
		settings.Backend = "env"
	}
	switch settings.Backend {
	case "env", "file", "sops", "vault", "vault-kv2", "nomad", "nomad-var", "nomad-variables", "disabled", "none":
	default:
		return settings, fmt.Errorf("unsupported secret backend %q", settings.Backend)
	}
	if settings.EnvPrefix == "" {
		settings.EnvPrefix = "PACKAGING_SECRET_"
	}
	if settings.SOPSCommand == "" {
		settings.SOPSCommand = "sops"
	}
	if settings.SOPSSecretField == "" {
		settings.SOPSSecretField = "value"
	}
	if settings.VaultKVMount == "" {
		settings.VaultKVMount = "secret"
	}
	if settings.VaultSecretField == "" {
		settings.VaultSecretField = "value"
	}
	if settings.VaultAuthMode == "" {
		settings.VaultAuthMode = "bootstrap-token"
	}
	if settings.NomadVariablePathPrefix == "" {
		settings.NomadVariablePathPrefix = "packaging/secrets"
	}
	if settings.NomadVariableItemKey == "" {
		settings.NomadVariableItemKey = "value"
	}
	if settings.NomadAuthMode == "" {
		settings.NomadAuthMode = "bootstrap-token"
	}
	return settings, nil
}

func configForSettings(base config.Config, settings domain.SecretBackendSettings) config.Config {
	base.SecretBackend = settings.Backend
	base.SecretFile = settings.SecretFile
	base.SecretEnvPrefix = settings.EnvPrefix
	base.SOPSFile = settings.SOPSFile
	base.SOPSCommand = settings.SOPSCommand
	base.SOPSSecretField = settings.SOPSSecretField
	base.VaultAddr = settings.VaultAddr
	base.VaultNamespace = settings.VaultNamespace
	base.VaultKVMount = settings.VaultKVMount
	base.VaultSecretField = settings.VaultSecretField
	base.NomadAddr = settings.NomadAddr
	base.NomadNamespace = settings.NomadNamespace
	base.NomadRegion = settings.NomadRegion
	base.NomadVariablePathPrefix = settings.NomadVariablePathPrefix
	base.NomadVariableItemKey = settings.NomadVariableItemKey
	return base
}
