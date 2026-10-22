package secret

import (
	"fmt"
	"strings"
	"sync"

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

func (m *Manager) TestSettings(settings domain.SecretBackendSettings, testRef string) error {
	normalized, err := normalizeSettings(settings)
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
	normalized, err := normalizeSettings(settings)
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
