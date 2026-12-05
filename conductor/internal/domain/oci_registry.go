package domain

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// OCIRegistryProvider contains credential references only. Insecure permits HTTP
// solely for explicitly enabled loopback fixtures, never remote registries.
type OCIRegistryProvider struct {
	ID                       string    `json:"id"`
	Name                     string    `json:"name"`
	Driver                   string    `json:"driver"`
	Endpoint                 string    `json:"endpoint"`
	Insecure                 bool      `json:"insecure"`
	AuthMode                 string    `json:"authMode"`
	Username                 string    `json:"username,omitempty"`
	SecretRef                string    `json:"secretRef,omitempty"`
	AllowedRepositories      []string  `json:"allowedRepositories"`
	Enabled                  bool      `json:"enabled"`
	UpdatedAt                time.Time `json:"updatedAt"`
	AllowedTokenRealmOrigins []string  `json:"allowedTokenRealmOrigins,omitempty"`
}

var ociProviderIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var ociRepositoryPattern = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*$`)
var ociSecretRefPattern = regexp.MustCompile(`^secret:[A-Za-z0-9][A-Za-z0-9_./-]*$`)

func ValidOCIRepository(repository string) bool {
	return len(repository) <= 255 && ociRepositoryPattern.MatchString(repository)
}

func (p OCIRegistryProvider) Normalize() (OCIRegistryProvider, error) {
	p.ID, p.Name = strings.TrimSpace(p.ID), strings.TrimSpace(p.Name)
	p.Endpoint = strings.TrimRight(strings.TrimSpace(p.Endpoint), "/")
	p.Username, p.SecretRef = strings.TrimSpace(p.Username), strings.TrimSpace(p.SecretRef)
	if !ociProviderIDPattern.MatchString(p.ID) || p.Name == "" || len(p.Name) > 256 {
		return p, fmt.Errorf("OCI provider requires a valid id and name")
	}
	switch p.Driver {
	case "harbor", "zot", "registry-v2", "nexus", "gitlab":
	default:
		return p, fmt.Errorf("unsupported OCI registry driver")
	}
	u, err := url.Parse(p.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" {
		return p, fmt.Errorf("OCI endpoint must be an absolute HTTPS URL without credentials, query or fragment")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || !p.Insecure || (u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return p, fmt.Errorf("OCI endpoint requires HTTPS; insecure HTTP is limited to loopback tests")
		}
	}
	for _, part := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if part == "." || part == ".." || strings.ContainsAny(part, "\\%\x00\r\n") {
			return p, fmt.Errorf("OCI endpoint has an invalid path")
		}
	}
	switch p.AuthMode {
	case "anonymous":
		if p.Username != "" || p.SecretRef != "" {
			return p, fmt.Errorf("anonymous OCI provider cannot contain credentials")
		}
	case "basic", "bearer-robot":
		if p.Username == "" || strings.ContainsAny(p.Username, ":\r\n") || !ociSecretRefPattern.MatchString(p.SecretRef) {
			return p, fmt.Errorf("authenticated OCI provider requires username and secret: reference")
		}
	default:
		return p, fmt.Errorf("unsupported OCI auth mode")
	}
	p.AllowedRepositories = append([]string{}, p.AllowedRepositories...)
	for _, pattern := range p.AllowedRepositories {
		candidate := strings.TrimSuffix(pattern, "/*")
		if !ValidOCIRepository(candidate) {
			return p, fmt.Errorf("invalid OCI repository allowlist entry")
		}
	}
	p.AllowedTokenRealmOrigins = append([]string{}, p.AllowedTokenRealmOrigins...)
	for _, origin := range p.AllowedTokenRealmOrigins {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return p, fmt.Errorf("OCI token realm allowlist requires exact HTTPS origins without paths")
		}
	}
	return p, nil
}

func (p OCIRegistryProvider) AllowsRepository(repository string) bool {
	if !ValidOCIRepository(repository) {
		return false
	}
	if len(p.AllowedRepositories) == 0 {
		return true
	}
	for _, pattern := range p.AllowedRepositories {
		if pattern == repository {
			return true
		}
		if strings.HasSuffix(pattern, "/*") && strings.HasPrefix(repository, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}
