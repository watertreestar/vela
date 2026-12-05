package artifact

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

const defaultOCIImageMaxBytes int64 = 8 << 30

// OCIService never exposes resolved credentials to its consumers. The supplied
// resolver must enforce secret-reference governance immediately before use.
type OCIService struct {
	store         store.OCIRegistryStore
	resolveSecret func(string) (string, error)
	client        *http.Client
	maxBytes      int64
	tempDir       string
}

type OCIServiceOptions struct {
	HTTPClient    *http.Client
	MaxImageBytes int64
	TempDir       string
}

func NewOCIService(providers store.OCIRegistryStore, resolveSecret func(string) (string, error), options OCIServiceOptions) *OCIService {
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	maxBytes := options.MaxImageBytes
	if maxBytes <= 0 {
		maxBytes = defaultOCIImageMaxBytes
	}
	return &OCIService{store: providers, resolveSecret: resolveSecret, client: client, maxBytes: maxBytes, tempDir: options.TempDir}
}

func ociFailure(code, message string) error { return apperr.Dependency(code, message, nil) }

func (s *OCIService) provider(id string) (domain.OCIRegistryProvider, error) {
	provider, err := s.store.ReadOCIRegistry(id)
	if err != nil {
		return provider, err
	}
	provider, err = provider.Normalize()
	if err != nil {
		return provider, apperr.Validation("OCI_REGISTRY_INVALID", "OCI provider settings are invalid")
	}
	if !provider.Enabled {
		return provider, apperr.Conflict("OCI_REGISTRY_DISABLED", "OCI provider is disabled")
	}
	return provider, nil
}

func (s *OCIService) credential(provider domain.OCIRegistryProvider) (string, error) {
	if provider.AuthMode == "anonymous" {
		return "", nil
	}
	if s.resolveSecret == nil {
		return "", ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI credential resolver is unavailable")
	}
	value, err := s.resolveSecret(provider.SecretRef)
	if err != nil {
		return "", err
	}
	if value == "" {
		return "", ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI credential reference resolved to an empty value")
	}
	return value, nil
}

func sameOCIOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func (s *OCIService) do(ctx context.Context, provider domain.OCIRegistryProvider, repository, target string, accept string) (*http.Response, error) {
	origin, _ := url.Parse(provider.Endpoint)
	targetURL, err := url.Parse(target)
	if err != nil || !sameOCIOrigin(origin, targetURL) {
		return nil, ociFailure("OCI_REGISTRY_FAILED", "OCI request escaped the configured endpoint")
	}
	credential, err := s.credential(provider)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", accept)
	if provider.AuthMode == "basic" {
		request.SetBasicAuth(provider.Username, credential)
	}
	response, err := s.send(request, provider, false)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusForbidden {
		response.Body.Close()
		return nil, ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI registry rejected pull credentials")
	}
	if response.StatusCode != http.StatusUnauthorized {
		return response, nil
	}
	challenge := response.Header.Get("WWW-Authenticate")
	response.Body.Close()
	token, err := s.bearer(ctx, provider, repository, challenge, credential)
	if err != nil {
		return nil, err
	}
	request, err = http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("Authorization", "Bearer "+token)
	response, err = s.send(request, provider, false)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == 401 || response.StatusCode == 403 {
		response.Body.Close()
		return nil, ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI registry rejected pull credentials")
	}
	return response, nil
}

func (s *OCIService) send(request *http.Request, provider domain.OCIRegistryProvider, tokenRequest bool) (*http.Response, error) {
	client := *s.client
	initial := request.URL
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("OCI redirect limit exceeded")
		}
		if next.URL.User != nil || next.URL.Fragment != "" {
			return fmt.Errorf("unsafe OCI redirect")
		}
		if !sameOCIOrigin(initial, next.URL) {
			next.Header.Del("Authorization")
			if tokenRequest || next.URL.Scheme != "https" {
				return fmt.Errorf("unsafe OCI cross-origin redirect")
			}
		}
		if initial.Scheme == "https" && next.URL.Scheme != "https" {
			return fmt.Errorf("OCI HTTPS downgrade rejected")
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, ociFailure("OCI_REGISTRY_FAILED", "OCI registry request failed")
	}
	return response, nil
}

// parseOCIChallenge rejects malformed/duplicate attributes instead of silently
// accepting a forged realm. Quoted commas and escaped quotes are parsed intact.
func parseOCIChallenge(value string) (map[string]string, bool) {
	value = strings.TrimSpace(value)
	if len(value) < 7 || !strings.EqualFold(value[:7], "Bearer ") {
		return nil, false
	}
	value = strings.TrimSpace(value[7:])
	parameters := map[string]string{}
	for value != "" {
		key, rest, found := strings.Cut(value, "=")
		key = strings.ToLower(strings.TrimSpace(key))
		if !found || (key != "realm" && key != "service" && key != "scope") {
			return nil, false
		}
		if _, exists := parameters[key]; exists {
			return nil, false
		}
		rest = strings.TrimSpace(rest)
		if !strings.HasPrefix(rest, "\"") {
			return nil, false
		}
		var parsed strings.Builder
		i, closed := 1, false
		for ; i < len(rest); i++ {
			c := rest[i]
			if c == '"' {
				i++
				closed = true
				break
			}
			if c == '\\' {
				i++
				if i >= len(rest) {
					return nil, false
				}
				c = rest[i]
			}
			if c < 32 || c == 127 {
				return nil, false
			}
			parsed.WriteByte(c)
		}
		if !closed {
			return nil, false
		}
		parameters[key] = parsed.String()
		value = strings.TrimSpace(rest[i:])
		if value != "" {
			if value[0] != ',' {
				return nil, false
			}
			value = strings.TrimSpace(value[1:])
			if value == "" {
				return nil, false
			}
		}
	}
	return parameters, parameters["realm"] != ""
}

func (s *OCIService) bearer(ctx context.Context, provider domain.OCIRegistryProvider, repository, challenge, credential string) (string, error) {
	parameters, ok := parseOCIChallenge(challenge)
	if !ok {
		return "", ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI registry returned a malformed Bearer challenge")
	}
	realm, err := url.Parse(parameters["realm"])
	origin, _ := url.Parse(provider.Endpoint)
	trusted := err == nil && realm != nil && sameOCIOrigin(origin, realm)
	if err == nil && realm != nil {
		for _, allowed := range provider.AllowedTokenRealmOrigins {
			allowedURL, _ := url.Parse(allowed)
			if allowedURL != nil && sameOCIOrigin(allowedURL, realm) {
				trusted = true
			}
		}
	}
	if err != nil || realm == nil || realm.Host == "" || realm.User != nil || realm.Fragment != "" || realm.Opaque != "" || !trusted || (realm.Scheme != "https" && !sameOCIOrigin(origin, realm)) {
		return "", ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI token realm is not trusted by this provider")
	}
	query := realm.Query()
	query.Del("scope")
	if repository != "" {
		query.Set("scope", "repository:"+repository+":pull")
	}
	if service := parameters["service"]; service != "" {
		query.Set("service", service)
	}
	realm.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, realm.String(), nil)
	if err != nil {
		return "", err
	}
	if credential != "" {
		request.SetBasicAuth(provider.Username, credential)
	}
	response, err := s.send(request, provider, true)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI token endpoint rejected credentials")
	}
	payload, err := readOCIBounded(response.Body, 1<<20)
	if err != nil {
		return "", ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI token response exceeded its limit")
	}
	var document struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(payload, &document) != nil {
		return "", ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI token response is invalid")
	}
	token := document.Token
	if token == "" {
		token = document.AccessToken
	}
	if token == "" || strings.ContainsAny(token, "\r\n") {
		return "", ociFailure("OCI_REGISTRY_AUTH_FAILED", "OCI token response is empty or invalid")
	}
	return token, nil
}

func readOCIBounded(reader io.Reader, limit int64) ([]byte, error) {
	payload, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(payload)) > limit {
		return nil, fmt.Errorf("OCI response exceeds limit")
	}
	return payload, nil
}

func ociRepositoryAllowed(provider domain.OCIRegistryProvider, repository string) error {
	if !provider.AllowsRepository(repository) {
		return apperr.New(apperr.KindForbidden, "OCI_REPOSITORY_NOT_ALLOWED", "OCI repository is not allowed by this provider")
	}
	return nil
}

func (s *OCIService) Test(ctx context.Context, id string) error {
	provider, err := s.provider(id)
	if err != nil {
		return err
	}
	response, err := s.do(ctx, provider, "", provider.Endpoint+"/v2/", "application/json")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ociFailure("OCI_REGISTRY_FAILED", "OCI Distribution v2 probe failed")
	}
	return nil
}

type OCITags struct {
	Repository string   `json:"repository"`
	Tags       []string `json:"tags"`
	Next       string   `json:"next,omitempty"`
}

func (s *OCIService) Tags(ctx context.Context, id, repository, last string) (OCITags, error) {
	result := OCITags{Repository: repository, Tags: []string{}}
	provider, err := s.provider(id)
	if err != nil {
		return result, err
	}
	if err := ociRepositoryAllowed(provider, repository); err != nil {
		return result, err
	}
	if last != "" && !registryTagPattern.MatchString(last) {
		return result, apperr.Validation("OCI_SOURCE_INVALID", "invalid OCI tag cursor")
	}
	query := url.Values{"n": {"100"}}
	if last != "" {
		query.Set("last", last)
	}
	response, err := s.do(ctx, provider, repository, provider.Endpoint+"/v2/"+repository+"/tags/list?"+query.Encode(), "application/json")
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return result, ociFailure("OCI_REGISTRY_FAILED", "OCI tag listing failed")
	}
	payload, err := readOCIBounded(response.Body, 1<<20)
	if err != nil {
		return result, ociFailure("OCI_REGISTRY_FAILED", "OCI tag response exceeded its limit")
	}
	var document struct {
		Name string   `json:"name"`
		Tags []string `json:"tags"`
	}
	if json.Unmarshal(payload, &document) != nil || document.Name != repository || len(document.Tags) > 100 {
		return result, ociFailure("OCI_REGISTRY_FAILED", "OCI tag response is invalid")
	}
	for _, tag := range document.Tags {
		if !registryTagPattern.MatchString(tag) {
			return result, ociFailure("OCI_REGISTRY_FAILED", "OCI tag response contains an invalid tag")
		}
	}
	if document.Tags != nil {
		result.Tags = document.Tags
	}
	if len(result.Tags) == 100 {
		result.Next = result.Tags[99]
	}
	return result, nil
}

var ociPlatformPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*(?:/[a-z0-9][a-z0-9_.-]*)?$`)
