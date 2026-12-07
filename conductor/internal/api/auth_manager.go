package api

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"vela/conductor/internal/domain"
)

type AuthManager struct {
	mu            sync.RWMutex
	bootstrap     AuthConfig
	settings      domain.AuthSettings
	current       AuthConfig
	resolve       func(string) (string, error)
	hasLocalAdmin func() bool
}

func NewAuthManager(bootstrap AuthConfig, resolve func(string) (string, error)) (*AuthManager, error) {
	return NewAuthManagerWithLocalAdmin(bootstrap, resolve, nil)
}

func NewAuthManagerWithLocalAdmin(bootstrap AuthConfig, resolve func(string) (string, error), hasLocalAdmin func() bool) (*AuthManager, error) {
	manager := &AuthManager{bootstrap: bootstrap, resolve: resolve, hasLocalAdmin: hasLocalAdmin, settings: authSettingsFromConfig(bootstrap)}
	current, err := manager.configForSettings(manager.settings)
	if err != nil {
		return nil, err
	}
	manager.current = current
	return manager, nil
}

func (m *AuthManager) Settings() domain.AuthSettings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.settings
}

func (m *AuthManager) Snapshot() AuthConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current
}

func (m *AuthManager) TestSettings(settings domain.AuthSettings) (AuthConfig, error) {
	settings = normalizeAuthSettings(settings)
	return m.configForSettings(settings)
}

func (m *AuthManager) ApplySettings(settings domain.AuthSettings) error {
	settings = normalizeAuthSettings(settings)
	settings.BootstrapRecovery = strings.TrimSpace(m.bootstrap.AdminToken) != ""
	current, err := m.configForSettings(settings)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.settings = settings
	m.current = current
	m.mu.Unlock()
	return nil
}

func (m *AuthManager) configForSettings(settings domain.AuthSettings) (AuthConfig, error) {
	config := m.bootstrap
	config.Enabled = settings.Enabled
	config.OIDCAuthorizationURL = strings.TrimSpace(settings.AuthorizationURL)
	config.OIDCIssuer = strings.TrimSpace(settings.Issuer)
	config.OIDCAudience = strings.TrimSpace(settings.Audience)
	config.OIDCJWKSURL = strings.TrimSpace(settings.JWKSURL)
	config.OIDCTokenURL = strings.TrimSpace(settings.TokenURL)
	config.OIDCClientID = strings.TrimSpace(settings.ClientID)
	config.OIDCScope = strings.TrimSpace(settings.Scope)
	config.OIDCResponseType = strings.TrimSpace(settings.ResponseType)
	config.OIDCRoleClaim = strings.TrimSpace(settings.RoleClaim)
	config.OIDCSubClaim = strings.TrimSpace(settings.SubjectClaim)
	config.OIDCAdminRole = strings.TrimSpace(settings.AdminRole)
	config.OIDCOperatorRole = strings.TrimSpace(settings.OperatorRole)
	config.OIDCQARole = strings.TrimSpace(settings.QARole)
	config.OIDCProductRole = strings.TrimSpace(settings.ProductRole)
	config.OIDCViewerRole = strings.TrimSpace(settings.ViewerRole)
	config.SessionTTL = time.Duration(settings.SessionTTLSeconds) * time.Second
	config.SessionStore = settings.SessionStore
	if ref := strings.TrimSpace(settings.ClientSecretRef); ref != "" {
		if m.resolve == nil {
			return AuthConfig{}, fmt.Errorf("secret resolver is unavailable")
		}
		value, err := m.resolve(ref)
		if err != nil {
			return AuthConfig{}, fmt.Errorf("resolve OIDC client secret: %w", err)
		}
		config.OIDCClientSecret = value
	}
	if ref := strings.TrimSpace(settings.SessionHMACSecretRef); ref != "" {
		if m.resolve == nil {
			return AuthConfig{}, fmt.Errorf("secret resolver is unavailable")
		}
		value, err := m.resolve(ref)
		if err != nil {
			return AuthConfig{}, fmt.Errorf("resolve session HMAC key: %w", err)
		}
		config.SessionHMACKey = value
	}
	hasLocal := m.hasLocalAdmin != nil && m.hasLocalAdmin()
	if config.Enabled && strings.TrimSpace(config.AdminToken) == "" && !browserOIDCLoginConfigured(config) && !hasLocal {
		return AuthConfig{}, fmt.Errorf("enabling authentication without a bootstrap admin token requires a complete browser OIDC login flow or an enabled local administrator account")
	}
	return config, nil
}

func browserOIDCLoginConfigured(config AuthConfig) bool {
	if !config.oidcConfig().enabled() || strings.TrimSpace(config.OIDCAuthorizationURL) == "" || strings.TrimSpace(config.OIDCClientID) == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(config.OIDCResponseType)) {
	case "token":
		return true
	case "code", "":
		return strings.TrimSpace(config.OIDCTokenURL) != "" && strings.TrimSpace(config.SessionHMACKey) != ""
	default:
		return false
	}
}

func authSettingsFromConfig(config AuthConfig) domain.AuthSettings {
	return normalizeAuthSettings(domain.AuthSettings{
		Enabled: config.Enabled, AuthorizationURL: config.OIDCAuthorizationURL, Issuer: config.OIDCIssuer,
		Audience: config.OIDCAudience, JWKSURL: config.OIDCJWKSURL, TokenURL: config.OIDCTokenURL,
		ClientID: config.OIDCClientID, Scope: config.OIDCScope, ResponseType: config.OIDCResponseType,
		RoleClaim: config.OIDCRoleClaim, SubjectClaim: config.OIDCSubClaim, AdminRole: config.OIDCAdminRole,
		OperatorRole: config.OIDCOperatorRole, QARole: config.OIDCQARole,
		ProductRole: config.OIDCProductRole, ViewerRole: config.OIDCViewerRole,
		SessionTTLSeconds: int64(config.SessionTTL / time.Second), SessionStore: config.SessionStore,
		BootstrapRecovery: strings.TrimSpace(config.AdminToken) != "", Origin: "bootstrap",
	})
}

func normalizeAuthSettings(settings domain.AuthSettings) domain.AuthSettings {
	if settings.Scope == "" {
		settings.Scope = "openid profile email"
	}
	if settings.ResponseType == "" {
		settings.ResponseType = "code"
	}
	if settings.RoleClaim == "" {
		settings.RoleClaim = "roles"
	}
	if settings.SubjectClaim == "" {
		settings.SubjectClaim = "sub"
	}
	if settings.AdminRole == "" {
		settings.AdminRole = roleAdmin
	}
	if settings.OperatorRole == "" {
		settings.OperatorRole = roleOperator
	}
	settings.QARole = defaultString(settings.QARole, roleQA)
	settings.ProductRole = defaultString(settings.ProductRole, roleProduct)
	if settings.ViewerRole == "" {
		settings.ViewerRole = roleViewer
	}
	if settings.SessionTTLSeconds <= 0 {
		settings.SessionTTLSeconds = 3600
	}
	return settings
}
