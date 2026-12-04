package artifact

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/config"
)

type astrumStore struct {
	endpoint, repository, authMode, username, secretRef string
	resolve                                             func(string) (string, error)
	client                                              *http.Client
}

func storagePathError() error {
	return apperr.Validation("COMPONENT_STORAGE_PATH_INVALID", "storage key must be an exact relative path within the allowed prefix")
}
func validateStorageKey(key string) error {
	if key == "" || key != strings.TrimSpace(key) || path.Clean(key) != key || strings.HasPrefix(key, "/") || strings.ContainsAny(key, "\\%:*?[]#") {
		return storagePathError()
	}
	for _, c := range key {
		if unicode.IsControl(c) {
			return storagePathError()
		}
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return storagePathError()
		}
	}
	return nil
}
func validateStoragePrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	return validateStorageKey(strings.TrimSuffix(prefix, "/"))
}
func withinStoragePrefix(key, prefix string) bool {
	prefix = strings.TrimSuffix(prefix, "/")
	return prefix == "" || key == prefix || strings.HasPrefix(key, prefix+"/")
}
func newAstrumStore(cfg config.AstrumConfig, resolve func(string) (string, error)) (*astrumStore, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" {
		return nil, fmt.Errorf("Astrum endpoint must be an HTTP(S) URL without credentials, query, or fragment")
	}
	if u.Path != "" && validateStorageKey(strings.TrimPrefix(u.Path, "/")) != nil {
		return nil, fmt.Errorf("invalid Astrum endpoint path")
	}
	repository := strings.TrimSpace(cfg.Repository)
	if validateStorageKey(repository) != nil || strings.Contains(repository, "/") {
		return nil, fmt.Errorf("Astrum repository must be a single exact name")
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.AuthMode))
	if mode != "basic" && mode != "bearer" {
		return nil, fmt.Errorf("Astrum auth mode must be basic or bearer")
	}
	if mode == "basic" && (strings.TrimSpace(cfg.Username) == "" || strings.ContainsAny(cfg.Username, ":\r\n")) {
		return nil, fmt.Errorf("Astrum basic authentication requires a valid username")
	}
	if strings.TrimSpace(cfg.SecretRef) == "" || resolve == nil {
		return nil, fmt.Errorf("Astrum requires a Secret Backend reference")
	}
	return &astrumStore{endpoint: u.String(), repository: repository, authMode: mode, username: cfg.Username, secretRef: strings.TrimSpace(cfg.SecretRef), resolve: resolve,
		client: &http.Client{Timeout: 300 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (a *astrumStore) request(ctx context.Context, method, suffix string, body io.Reader, size int64) (*http.Response, error) {
	value, err := a.resolve(a.secretRef)
	if err != nil || strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n") {
		return nil, apperr.Dependency("COMPONENT_STORAGE_UNAVAILABLE", "storage credential reference could not be resolved", nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.endpoint+suffix, body)
	if err != nil {
		return nil, storageUnavailable()
	}
	req.ContentLength = size
	req.Header.Set("Accept-Encoding", "identity")
	if a.authMode == "basic" {
		req.SetBasicAuth(a.username, value)
	} else {
		req.Header.Set("Authorization", "Bearer "+value)
	}
	if method == http.MethodPut {
		req.Header.Set("If-None-Match", "*")
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, storageUnavailable()
	}
	return resp, nil
}
func storageUnavailable() error {
	return apperr.Dependency("COMPONENT_STORAGE_UNAVAILABLE", "storage request failed or access was denied", nil)
}
func storageResponseError(status int) error {
	if status == http.StatusNotFound {
		return apperr.Business("COMPONENT_STORAGE_NOT_FOUND", "storage object does not exist")
	}
	if status == http.StatusConflict || status == http.StatusPreconditionFailed {
		return apperr.Conflict("ARTIFACT_STORAGE_CONFLICT", "storage object already exists; overwriting is prohibited")
	}
	return storageUnavailable()
}
func (a *astrumStore) rawPath(key string) string {
	parts := strings.Split(key, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return "/repository/" + url.PathEscape(a.repository) + "/" + strings.Join(parts, "/")
}
func (a *astrumStore) open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := validateStorageKey(key); err != nil {
		return nil, err
	}
	resp, err := a.request(ctx, http.MethodGet, a.rawPath(key), nil, 0)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, storageResponseError(resp.StatusCode)
	}
	if resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity" {
		resp.Body.Close()
		return nil, storageUnavailable()
	}
	return resp.Body, nil
}
func (a *astrumStore) put(ctx context.Context, key string, body io.Reader, size int64) error {
	if err := validateStorageKey(key); err != nil {
		return err
	}
	if err := a.test(ctx, true); err != nil {
		return err
	}
	// A preflight GET also protects deployments whose conditional PUT handling is
	// incomplete. Repository ALLOW_ONCE remains the atomic cross-client guard.
	existing, err := a.request(ctx, http.MethodGet, a.rawPath(key), nil, 0)
	if err != nil {
		return err
	}
	existing.Body.Close()
	if existing.StatusCode == http.StatusOK {
		return storageResponseError(http.StatusConflict)
	}
	if existing.StatusCode != http.StatusNotFound {
		return storageResponseError(existing.StatusCode)
	}
	resp, err := a.request(ctx, http.MethodPut, a.rawPath(key), body, size)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		return storageResponseError(resp.StatusCode)
	}
	return nil
}
func readStorageBounded(body io.Reader, cap int64) ([]byte, error) {
	payload, err := io.ReadAll(io.LimitReader(body, cap+1))
	if err != nil {
		return nil, storageUnavailable()
	}
	if int64(len(payload)) > cap {
		return nil, apperr.Business("COMPONENT_STORAGE_LIMIT_EXCEEDED", "storage response exceeds the configured limit")
	}
	return payload, nil
}
func (a *astrumStore) readJSON(ctx context.Context, suffix string, target any) error {
	resp, err := a.request(ctx, http.MethodGet, suffix, nil, 0)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return storageResponseError(resp.StatusCode)
	}
	payload, err := readStorageBounded(resp.Body, 1<<20)
	if err != nil {
		return err
	}
	if json.Unmarshal(payload, target) != nil {
		return storageUnavailable()
	}
	return nil
}
func (a *astrumStore) test(ctx context.Context, output bool) error {
	var repository struct {
		Name    string `json:"name"`
		Format  string `json:"format"`
		Type    string `json:"type"`
		Online  bool   `json:"online"`
		Storage struct {
			WritePolicy string `json:"writePolicy"`
		} `json:"storage"`
	}
	suffix := "/service/rest/v1/repositories/" + url.PathEscape(a.repository)
	if output {
		suffix = "/service/rest/v1/repositories/raw/hosted/" + url.PathEscape(a.repository)
	}
	if err := a.readJSON(ctx, suffix, &repository); err != nil {
		return err
	}
	if repository.Name != a.repository || repository.Format != "raw" || repository.Type != "hosted" || !repository.Online {
		return fmt.Errorf("Astrum requires an online hosted raw repository")
	}
	if output && repository.Storage.WritePolicy != "ALLOW_ONCE" {
		return fmt.Errorf("Astrum output repository must use ALLOW_ONCE write policy")
	}
	return nil
}
