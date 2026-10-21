package artifact

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

var registryTagPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)

const (
	ociIndexMediaType           = "application/vnd.oci.image.index.v1+json"
	ociManifestMediaType        = "application/vnd.oci.image.manifest.v1+json"
	dockerManifestListMediaType = "application/vnd.docker.distribution.manifest.list.v2+json"
	dockerManifestMediaType     = "application/vnd.docker.distribution.manifest.v2+json"
	registryManifestMaxBytes    = int64(8 << 20)
	registryConfigMaxBytes      = int64(4 << 20)
)

type gitLabRegistryRepositoryPayload struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Location  string `json:"location"`
	Status    string `json:"status"`
	TagsCount int64  `json:"tags_count"`
}

type gitLabRegistryTagPayload struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Location    string `json:"location"`
	Digest      string `json:"digest"`
	MediaType   string `json:"media_type"`
	TotalSize   int64  `json:"total_size"`
	CreatedAt   string `json:"created_at"`
	PublishedAt string `json:"published_at"`
}

type registryPlatform struct {
	Architecture string `json:"architecture"`
	OS           string `json:"os"`
	Variant      string `json:"variant,omitempty"`
}

type registryDescriptor struct {
	MediaType   string            `json:"mediaType"`
	Digest      string            `json:"digest"`
	Size        int64             `json:"size"`
	Platform    *registryPlatform `json:"platform,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

type registryManifestDocument struct {
	SchemaVersion int                  `json:"schemaVersion"`
	MediaType     string               `json:"mediaType"`
	Config        registryDescriptor   `json:"config"`
	Layers        []registryDescriptor `json:"layers"`
	Manifests     []registryDescriptor `json:"manifests"`
}

type resolvedRegistryManifest struct {
	Repository string
	Digest     string
	MediaType  string
	Platform   string
	Size       int64
	Payload    []byte
	Document   registryManifestDocument
}

func (s *Store) ListGitLabRegistryRepositories(providerID string, project string, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabRegistryRepository], error) {
	page, perPage = normalizeCatalogPagination(page, perPage)
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabRegistryRepository]{}, err
	}
	query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}, "tags_count": {"true"}}
	var payload []gitLabRegistryRepositoryPayload
	header, err := s.gitLabCatalogJSON("/api/v4/projects/"+strconv.FormatInt(projectID, 10)+"/registry/repositories", query, &payload)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabRegistryRepository]{}, err
	}
	items := make([]domain.GitLabRegistryRepository, 0, len(payload))
	for _, repository := range payload {
		items = append(items, domain.GitLabRegistryRepository{
			ID: repository.ID, Name: repository.Name, Path: repository.Path,
			Location: normalizeImageRepository(repository.Location), Status: repository.Status, TagsCount: repository.TagsCount,
		})
	}
	return domain.SourceCatalogPage[domain.GitLabRegistryRepository]{
		Items: items, Page: page, PerPage: perPage, NextPage: headerPage(header, "X-Next-Page"),
	}, nil
}

func (s *Store) ListGitLabRegistryTags(providerID string, project string, repositoryID int64, page int, perPage int) (domain.SourceCatalogPage[domain.GitLabRegistryTag], error) {
	page, perPage = normalizeCatalogPagination(page, perPage)
	projectID, err := s.allowedGitLabProjectID(providerID, project)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabRegistryTag]{}, err
	}
	if repositoryID <= 0 {
		return domain.SourceCatalogPage[domain.GitLabRegistryTag]{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "registryRepositoryId must be a positive integer").WithField("registryRepositoryId")
	}
	if _, err := s.gitLabRegistryRepository(projectID, repositoryID); err != nil {
		return domain.SourceCatalogPage[domain.GitLabRegistryTag]{}, err
	}
	query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}, "order_by": {"updated_at"}, "sort": {"desc"}}
	var payload []gitLabRegistryTagPayload
	header, err := s.gitLabCatalogJSON("/api/v4/registry/repositories/"+strconv.FormatInt(repositoryID, 10)+"/tags", query, &payload)
	if err != nil {
		return domain.SourceCatalogPage[domain.GitLabRegistryTag]{}, err
	}
	items := make([]domain.GitLabRegistryTag, 0, len(payload))
	for _, tag := range payload {
		items = append(items, domain.GitLabRegistryTag{
			Name: tag.Name, Path: tag.Path, Location: normalizeImageRepository(tag.Location), Digest: tag.Digest,
			MediaType: tag.MediaType, TotalSize: tag.TotalSize, CreatedAt: tag.CreatedAt, PublishedAt: tag.PublishedAt,
		})
	}
	return domain.SourceCatalogPage[domain.GitLabRegistryTag]{
		Items: items, Page: page, PerPage: perPage, NextPage: headerPage(header, "X-Next-Page"),
	}, nil
}

func (s *Store) gitLabRegistryRepository(projectID int64, repositoryID int64) (gitLabRegistryRepositoryPayload, error) {
	for page := 1; page <= 100; page++ {
		query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {"100"}}
		var payload []gitLabRegistryRepositoryPayload
		header, err := s.gitLabCatalogJSON("/api/v4/projects/"+strconv.FormatInt(projectID, 10)+"/registry/repositories", query, &payload)
		if err != nil {
			return gitLabRegistryRepositoryPayload{}, err
		}
		for _, repository := range payload {
			if repository.ID == repositoryID {
				return repository, nil
			}
		}
		if headerPage(header, "X-Next-Page") == 0 {
			break
		}
	}
	return gitLabRegistryRepositoryPayload{}, apperr.Business("GITLAB_REGISTRY_REPOSITORY_FORBIDDEN", "GitLab registry repository does not belong to the selected allowlisted project")
}

func (s *Store) resolveGitLabContainerImage(source domain.ComponentSource) (domain.ArtifactResolution, bool, error) {
	if s.gitlabPackageBaseURL == "" {
		return domain.ArtifactResolution{}, false, nil
	}
	providerID := strings.TrimSpace(source.ProviderID)
	if providerID == "" {
		providerID = s.gitlabProviderID
	}
	projectID, err := s.allowedGitLabProjectID(providerID, source.Project)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	if source.RegistryRepositoryID <= 0 {
		return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", "gitlab-container-image requires registryRepositoryId").WithField("registryRepositoryId")
	}
	repository, err := s.gitLabRegistryRepository(projectID, source.RegistryRepositoryID)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	imageRepository := normalizeImageRepository(source.ImageRepository)
	if imageRepository == "" || !strings.EqualFold(imageRepository, normalizeImageRepository(repository.Location)) {
		return domain.ArtifactResolution{}, true, apperr.Business("GITLAB_REGISTRY_REPOSITORY_MISMATCH", "GitLab image repository does not match the selected project repository")
	}
	platform, err := s.validateRegistryPlatform(source.Platform)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	deliveryMode := strings.ToLower(strings.TrimSpace(source.DeliveryMode))
	if deliveryMode != "online" && deliveryMode != "offline" {
		return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", "gitlab-container-image deliveryMode must be online or offline").WithField("deliveryMode")
	}
	reference := strings.TrimSpace(source.Tag)
	if digest := strings.TrimSpace(source.Digest); digest != "" {
		if !validRegistryDigest(digest) {
			return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", "gitlab-container-image digest must be sha256:<64 hex>").WithField("digest")
		}
		reference = strings.ToLower(digest)
	}
	if reference == "" || (!validRegistryDigest(reference) && !registryTagPattern.MatchString(reference)) {
		return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", "gitlab-container-image requires an exact tag or digest").WithField("tag")
	}
	for field, value := range map[string]string{"sbomUri": source.SBOMURI, "provenanceUri": source.ProvenanceURI} {
		if err := validateImageEvidenceURI(value); err != nil {
			return domain.ArtifactResolution{}, true, apperr.Validation("VALIDATION_INVALID_REQUEST", err.Error()).WithField(field)
		}
	}
	resolved, err := s.resolveRegistryManifest(imageRepository, reference, platform)
	if err != nil {
		return domain.ArtifactResolution{}, true, err
	}
	if resolved.Size > s.gitlabRegistryMaxBytes {
		return domain.ArtifactResolution{}, true, apperr.Business("GITLAB_REGISTRY_IMAGE_TOO_LARGE", fmt.Sprintf("GitLab container image exceeds maximum size of %d bytes", s.gitlabRegistryMaxBytes))
	}
	identity := &domain.ComponentSourceIdentity{
		ProviderID: providerID, ProjectID: strconv.FormatInt(projectID, 10), RegistryRepositoryID: repository.ID,
		ImageRepository: imageRepository, ImageTag: strings.TrimSpace(source.Tag), ImageDigest: resolved.Digest,
		Platform: platform, MediaType: resolved.MediaType, ImageSize: resolved.Size, DeliveryMode: deliveryMode,
		SBOMURI: strings.TrimSpace(source.SBOMURI), ProvenanceURI: strings.TrimSpace(source.ProvenanceURI),
		SignatureStatus: "not-required", VulnerabilityStatus: "not-required", PolicyStatus: "pass", ResolvedAt: time.Now().UTC(),
	}
	if _, parseErr := strconv.ParseInt(strings.TrimSpace(source.Project), 10, 64); parseErr != nil {
		identity.ProjectPath = strings.TrimSpace(source.Project)
	}
	return domain.ArtifactResolution{
		URI:    "docker://" + imageRepository + "@" + resolved.Digest,
		SHA256: strings.TrimPrefix(resolved.Digest, "sha256:"), SourceIdentity: identity,
	}, true, nil
}

func (s *Store) validateRegistryPlatform(value string) (string, error) {
	platform := strings.ToLower(strings.TrimSpace(value))
	for _, allowed := range s.gitlabRegistryAllowedPlatforms {
		if platform == strings.ToLower(strings.TrimSpace(allowed)) {
			return platform, nil
		}
	}
	return "", apperr.Business("GITLAB_REGISTRY_PLATFORM_FORBIDDEN", "GitLab container image platform is outside the provider allowlist")
}

func (s *Store) resolveRegistryManifest(repository string, reference string, platform string) (resolvedRegistryManifest, error) {
	payload, mediaType, digest, err := s.fetchRegistryManifest(repository, reference)
	if err != nil {
		return resolvedRegistryManifest{}, err
	}
	var document registryManifestDocument
	if err := json.Unmarshal(payload, &document); err != nil {
		return resolvedRegistryManifest{}, apperr.Dependency("GITLAB_REGISTRY_INVALID_MANIFEST", "GitLab registry returned an invalid OCI manifest", err)
	}
	if document.MediaType != "" {
		mediaType = document.MediaType
	}
	if mediaType == ociIndexMediaType || mediaType == dockerManifestListMediaType || len(document.Manifests) > 0 {
		var selected *registryDescriptor
		for index := range document.Manifests {
			descriptor := &document.Manifests[index]
			if descriptor.Platform != nil && registryPlatformString(*descriptor.Platform) == platform {
				selected = descriptor
				break
			}
		}
		if selected == nil {
			return resolvedRegistryManifest{}, apperr.Business("GITLAB_REGISTRY_PLATFORM_MISMATCH", "GitLab container image does not contain the selected platform")
		}
		payload, mediaType, digest, err = s.fetchRegistryManifest(repository, selected.Digest)
		if err != nil {
			return resolvedRegistryManifest{}, err
		}
		if !strings.EqualFold(digest, selected.Digest) {
			return resolvedRegistryManifest{}, apperr.Dependency("GITLAB_REGISTRY_DIGEST_MISMATCH", "GitLab registry manifest digest changed during resolution", nil)
		}
		if err := json.Unmarshal(payload, &document); err != nil {
			return resolvedRegistryManifest{}, apperr.Dependency("GITLAB_REGISTRY_INVALID_MANIFEST", "GitLab registry returned an invalid platform manifest", err)
		}
		if document.MediaType != "" {
			mediaType = document.MediaType
		}
	}
	if mediaType != ociManifestMediaType && mediaType != dockerManifestMediaType {
		return resolvedRegistryManifest{}, apperr.Dependency("GITLAB_REGISTRY_INVALID_MANIFEST", "GitLab registry did not return a supported OCI image manifest", nil)
	}
	if err := validateRegistryManifestDescriptors(document); err != nil {
		return resolvedRegistryManifest{}, err
	}
	actualPlatform, err := s.registryManifestPlatform(repository, document)
	if err != nil {
		return resolvedRegistryManifest{}, err
	}
	if actualPlatform != platform {
		return resolvedRegistryManifest{}, apperr.Business("GITLAB_REGISTRY_PLATFORM_MISMATCH", "GitLab container image platform does not match the selected platform")
	}
	size := int64(len(payload)) + document.Config.Size
	for _, layer := range document.Layers {
		size += layer.Size
	}
	return resolvedRegistryManifest{
		Repository: repository, Digest: digest, MediaType: mediaType, Platform: platform,
		Size: size, Payload: payload, Document: document,
	}, nil
}

func validateRegistryManifestDescriptors(document registryManifestDocument) error {
	descriptors := append([]registryDescriptor{document.Config}, document.Layers...)
	for _, descriptor := range descriptors {
		if !validRegistryDigest(descriptor.Digest) || descriptor.Size < 0 {
			return apperr.Dependency("GITLAB_REGISTRY_INVALID_MANIFEST", "GitLab image manifest contains an invalid blob descriptor", nil)
		}
	}
	return nil
}

func (s *Store) registryManifestPlatform(repository string, document registryManifestDocument) (string, error) {
	if !validRegistryDigest(document.Config.Digest) {
		return "", apperr.Dependency("GITLAB_REGISTRY_INVALID_MANIFEST", "GitLab image manifest does not contain a valid config digest", nil)
	}
	payload, err := s.readRegistryBlob(repository, document.Config.Digest, registryConfigMaxBytes)
	if err != nil {
		return "", err
	}
	var config struct {
		Architecture string `json:"architecture"`
		OS           string `json:"os"`
		Variant      string `json:"variant"`
	}
	if err := json.Unmarshal(payload, &config); err != nil {
		return "", apperr.Dependency("GITLAB_REGISTRY_INVALID_CONFIG", "GitLab image config is invalid", err)
	}
	return registryPlatformString(registryPlatform{Architecture: config.Architecture, OS: config.OS, Variant: config.Variant}), nil
}

func registryPlatformString(platform registryPlatform) string {
	value := strings.ToLower(strings.TrimSpace(platform.OS)) + "/" + strings.ToLower(strings.TrimSpace(platform.Architecture))
	return value
}

func (s *Store) fetchRegistryManifest(repository string, reference string) ([]byte, string, string, error) {
	requestURL, err := s.registryResourceURL(repository, "manifests", reference)
	if err != nil {
		return nil, "", "", err
	}
	headers := http.Header{"Accept": []string{strings.Join([]string{ociIndexMediaType, dockerManifestListMediaType, ociManifestMediaType, dockerManifestMediaType}, ", ")}}
	response, err := s.doRegistryRequest(http.MethodGet, requestURL, headers)
	if err != nil {
		return nil, "", "", err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, "", "", apperr.NotFound("GitLab container image manifest", reference)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, "", "", apperr.Dependency("GITLAB_REGISTRY_FAILED", fmt.Sprintf("GitLab registry returned HTTP %d", response.StatusCode), nil)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, registryManifestMaxBytes+1))
	if err != nil || int64(len(payload)) > registryManifestMaxBytes {
		return nil, "", "", apperr.Dependency("GITLAB_REGISTRY_INVALID_MANIFEST", "GitLab registry manifest exceeded the size limit", err)
	}
	computed := digestBytes(payload)
	if headerDigest := strings.TrimSpace(response.Header.Get("Docker-Content-Digest")); headerDigest != "" && !strings.EqualFold(headerDigest, computed) {
		return nil, "", "", apperr.Dependency("GITLAB_REGISTRY_DIGEST_MISMATCH", "GitLab registry content digest does not match the manifest", nil)
	}
	mediaType := strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0])
	return payload, mediaType, computed, nil
}

func (s *Store) readRegistryBlob(repository string, digest string, limit int64) ([]byte, error) {
	requestURL, err := s.registryResourceURL(repository, "blobs", digest)
	if err != nil {
		return nil, err
	}
	response, err := s.doRegistryRequest(http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, apperr.Dependency("GITLAB_REGISTRY_FAILED", fmt.Sprintf("GitLab registry blob returned HTTP %d", response.StatusCode), nil)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(payload)) > limit {
		return nil, apperr.Dependency("GITLAB_REGISTRY_BLOB_TOO_LARGE", "GitLab registry blob exceeded the size limit", err)
	}
	if !strings.EqualFold(digestBytes(payload), digest) {
		return nil, apperr.Dependency("GITLAB_REGISTRY_DIGEST_MISMATCH", "GitLab registry blob digest mismatch", nil)
	}
	return payload, nil
}

func (s *Store) registryResourceURL(repository string, kind string, reference string) (string, error) {
	normalized := normalizeImageRepository(repository)
	parts := strings.SplitN(normalized, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.Contains(parts[1], "..") {
		return "", apperr.Validation("VALIDATION_INVALID_REQUEST", "imageRepository must contain registry host and repository path")
	}
	scheme := s.gitlabRegistryScheme
	if scheme == "" {
		scheme = "https"
		if base, err := url.Parse(s.gitlabPackageBaseURL); err == nil && strings.EqualFold(base.Host, parts[0]) {
			scheme = base.Scheme
		}
	}
	if scheme != "http" && scheme != "https" {
		return "", apperr.Validation("VALIDATION_INVALID_REQUEST", "GitLab registry scheme must be http or https")
	}
	pathParts := strings.Split(strings.Trim(parts[1], "/"), "/")
	return scheme + "://" + parts[0] + "/v2/" + escapePathParts(pathParts) + "/" + kind + "/" + url.PathEscape(reference), nil
}

func (s *Store) doRegistryRequest(method string, requestURL string, headers http.Header) (*http.Response, error) {
	request, err := http.NewRequest(method, requestURL, nil)
	if err != nil {
		return nil, apperr.Dependency("GITLAB_REGISTRY_FAILED", "GitLab registry request could not be created", err)
	}
	request.Header = cloneHeader(headers)
	response, err := s.registryClient.Do(request)
	if err != nil {
		return nil, gitLabDependencyError("GITLAB_REGISTRY_FAILED", "GitLab registry request failed", err)
	}
	if response.StatusCode != http.StatusUnauthorized {
		return response, nil
	}
	challenge := response.Header.Get("WWW-Authenticate")
	response.Body.Close()
	token, err := s.registryBearerToken(challenge, request.URL)
	if err != nil {
		return nil, err
	}
	retry, err := http.NewRequest(method, requestURL, nil)
	if err != nil {
		return nil, err
	}
	retry.Header = cloneHeader(headers)
	retry.Header.Set("Authorization", "Bearer "+token)
	response, err = s.registryClient.Do(retry)
	if err != nil {
		return nil, gitLabDependencyError("GITLAB_REGISTRY_FAILED", "GitLab registry authenticated request failed", err)
	}
	return response, nil
}

func (s *Store) registryBearerToken(challenge string, registryURL *url.URL) (string, error) {
	parameters, ok := parseBearerChallenge(challenge)
	if !ok {
		return "", apperr.Dependency("GITLAB_REGISTRY_AUTH_FAILED", "GitLab registry did not provide a supported Bearer challenge", nil)
	}
	realm, err := url.Parse(parameters["realm"])
	if err != nil || realm.Host == "" || (realm.Scheme != "https" && realm.Scheme != "http") {
		return "", apperr.Dependency("GITLAB_REGISTRY_AUTH_FAILED", "GitLab registry provided an invalid token realm", err)
	}
	base, _ := url.Parse(s.gitlabPackageBaseURL)
	if realm.Scheme == "http" && (base == nil || base.Scheme != "http") && s.gitlabRegistryScheme != "http" {
		return "", apperr.Dependency("GITLAB_REGISTRY_AUTH_FAILED", "GitLab registry token realm must use HTTPS", nil)
	}
	if !strings.EqualFold(realm.Host, registryURL.Host) && (base == nil || !strings.EqualFold(realm.Host, base.Host)) {
		return "", apperr.Dependency("GITLAB_REGISTRY_AUTH_FAILED", "GitLab registry token realm is outside the configured provider", nil)
	}
	query := realm.Query()
	for _, key := range []string{"service", "scope"} {
		if value := parameters[key]; value != "" {
			query.Set(key, value)
		}
	}
	realm.RawQuery = query.Encode()
	request, err := http.NewRequest(http.MethodGet, realm.String(), nil)
	if err != nil {
		return "", err
	}
	providerCredential, err := s.gitlabCredential()
	if err != nil {
		return "", apperr.Dependency("GITLAB_CREDENTIAL_UNAVAILABLE", "GitLab provider credential could not be resolved", err)
	}
	if providerCredential != "" {
		request.SetBasicAuth(s.gitLabRegistryUsername(), providerCredential)
	}
	response, err := s.registryClient.Do(request)
	if err != nil {
		return "", gitLabDependencyError("GITLAB_REGISTRY_AUTH_FAILED", "GitLab registry token request failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", apperr.Dependency("GITLAB_REGISTRY_AUTH_FAILED", fmt.Sprintf("GitLab registry token service returned HTTP %d", response.StatusCode), nil)
	}
	var payload struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&payload); err != nil {
		return "", apperr.Dependency("GITLAB_REGISTRY_AUTH_FAILED", "GitLab registry token response was invalid", err)
	}
	token := strings.TrimSpace(payload.Token)
	if token == "" {
		token = strings.TrimSpace(payload.AccessToken)
	}
	if token == "" {
		return "", apperr.Dependency("GITLAB_REGISTRY_AUTH_FAILED", "GitLab registry token response was empty", nil)
	}
	return token, nil
}

func parseBearerChallenge(challenge string) (map[string]string, bool) {
	challenge = strings.TrimSpace(challenge)
	if len(challenge) < 7 || !strings.EqualFold(challenge[:7], "Bearer ") {
		return nil, false
	}
	result := map[string]string{}
	for _, part := range strings.Split(challenge[7:], ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		result[strings.ToLower(strings.TrimSpace(key))] = strings.Trim(strings.TrimSpace(value), `"`)
	}
	return result, result["realm"] != ""
}

func (s *Store) serveGitLabContainerImage(w http.ResponseWriter, r *http.Request, component domain.ResolvedComponent) error {
	identity := component.SourceIdentity
	if identity == nil || identity.DeliveryMode != "offline" || !validRegistryDigest(identity.ImageDigest) {
		return fmt.Errorf("locked GitLab container image is not an offline digest-pinned source")
	}
	projectID, err := strconv.ParseInt(identity.ProjectID, 10, 64)
	if err != nil || projectID <= 0 {
		return fmt.Errorf("locked GitLab container image project is invalid")
	}
	repository, err := s.gitLabRegistryRepository(projectID, identity.RegistryRepositoryID)
	if err != nil || !strings.EqualFold(normalizeImageRepository(repository.Location), identity.ImageRepository) {
		return fmt.Errorf("locked GitLab container image repository no longer matches the project")
	}
	resolved, err := s.resolveRegistryManifest(identity.ImageRepository, identity.ImageDigest, identity.Platform)
	if err != nil {
		return err
	}
	if !strings.EqualFold(resolved.Digest, identity.ImageDigest) {
		return fmt.Errorf("locked GitLab container image digest mismatch")
	}
	archivePath, err := s.writeOCIArchive(resolved, identity.ImageTag)
	if err != nil {
		return err
	}
	defer os.Remove(archivePath)
	archive, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer archive.Close()
	name := component.ID + ".oci.tar"
	w.Header().Set("Content-Type", "application/vnd.oci.image.layer.v1.tar")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("X-Vela-Image-Digest", identity.ImageDigest)
	http.ServeContent(w, r, name, time.Time{}, archive)
	return nil
}

func (s *Store) writeOCIArchive(image resolvedRegistryManifest, tag string) (string, error) {
	temporary, err := os.CreateTemp(s.dataDir, "gitlab-image-*.oci.tar")
	if err != nil {
		return "", err
	}
	name := temporary.Name()
	failed := true
	defer func() {
		_ = temporary.Close()
		if failed {
			_ = os.Remove(name)
		}
	}()
	archive := tar.NewWriter(temporary)
	write := func(path string, payload []byte) error {
		header := &tar.Header{Name: path, Mode: 0o644, Size: int64(len(payload)), ModTime: time.Unix(0, 0).UTC(), Format: tar.FormatPAX}
		if err := archive.WriteHeader(header); err != nil {
			return err
		}
		_, err := archive.Write(payload)
		return err
	}
	if err := write("oci-layout", []byte(`{"imageLayoutVersion":"1.0.0"}`)); err != nil {
		return "", err
	}
	platformParts := strings.Split(image.Platform, "/")
	descriptor := registryDescriptor{MediaType: image.MediaType, Digest: image.Digest, Size: int64(len(image.Payload)), Platform: &registryPlatform{OS: platformParts[0], Architecture: platformParts[1]}}
	if strings.TrimSpace(tag) != "" {
		descriptor.Annotations = map[string]string{"org.opencontainers.image.ref.name": image.Repository + ":" + strings.TrimSpace(tag)}
	}
	index := struct {
		SchemaVersion int                  `json:"schemaVersion"`
		MediaType     string               `json:"mediaType"`
		Manifests     []registryDescriptor `json:"manifests"`
	}{SchemaVersion: 2, MediaType: ociIndexMediaType, Manifests: []registryDescriptor{descriptor}}
	indexPayload, _ := json.Marshal(index)
	if err := write("index.json", indexPayload); err != nil {
		return "", err
	}
	if err := write(registryBlobArchivePath(image.Digest), image.Payload); err != nil {
		return "", err
	}
	total := int64(len(image.Payload))
	descriptors := append([]registryDescriptor{image.Document.Config}, image.Document.Layers...)
	seen := map[string]bool{image.Digest: true}
	for _, item := range descriptors {
		if seen[item.Digest] {
			continue
		}
		seen[item.Digest] = true
		remaining := s.gitlabRegistryMaxBytes - total
		if remaining <= 0 {
			return "", apperr.Business("GITLAB_REGISTRY_IMAGE_TOO_LARGE", "GitLab container image exceeds the offline archive size limit")
		}
		if item.Size > remaining {
			return "", apperr.Business("GITLAB_REGISTRY_IMAGE_TOO_LARGE", "GitLab container image exceeds the offline archive size limit")
		}
		blobPath, blobSize, err := s.downloadRegistryBlob(image.Repository, item.Digest, remaining)
		if err != nil {
			return "", err
		}
		if item.Size > 0 && blobSize != item.Size {
			_ = os.Remove(blobPath)
			return "", apperr.Dependency("GITLAB_REGISTRY_DIGEST_MISMATCH", "GitLab registry blob size does not match the manifest", nil)
		}
		total += blobSize
		blob, err := os.Open(blobPath)
		if err != nil {
			_ = os.Remove(blobPath)
			return "", err
		}
		header := &tar.Header{Name: registryBlobArchivePath(item.Digest), Mode: 0o644, Size: blobSize, ModTime: time.Unix(0, 0).UTC(), Format: tar.FormatPAX}
		if err := archive.WriteHeader(header); err == nil {
			_, err = io.Copy(archive, blob)
		}
		closeErr := blob.Close()
		_ = os.Remove(blobPath)
		if err != nil {
			return "", err
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	if err := archive.Close(); err != nil {
		return "", err
	}
	if err := temporary.Close(); err != nil {
		return "", err
	}
	failed = false
	return name, nil
}

func (s *Store) downloadRegistryBlob(repository string, digest string, limit int64) (string, int64, error) {
	requestURL, err := s.registryResourceURL(repository, "blobs", digest)
	if err != nil {
		return "", 0, err
	}
	response, err := s.doRegistryRequest(http.MethodGet, requestURL, nil)
	if err != nil {
		return "", 0, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", 0, apperr.Dependency("GITLAB_REGISTRY_FAILED", fmt.Sprintf("GitLab registry blob returned HTTP %d", response.StatusCode), nil)
	}
	if response.ContentLength > limit {
		return "", 0, apperr.Business("GITLAB_REGISTRY_IMAGE_TOO_LARGE", "GitLab registry blob exceeds the offline archive size limit")
	}
	temporary, err := os.CreateTemp(s.dataDir, "gitlab-image-blob-*")
	if err != nil {
		return "", 0, err
	}
	name := temporary.Name()
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(temporary, hash), io.LimitReader(response.Body, limit+1))
	closeErr := temporary.Close()
	if copyErr != nil || closeErr != nil || written > limit || !strings.EqualFold("sha256:"+hex.EncodeToString(hash.Sum(nil)), digest) {
		_ = os.Remove(name)
		switch {
		case written > limit:
			return "", 0, apperr.Business("GITLAB_REGISTRY_IMAGE_TOO_LARGE", "GitLab registry blob exceeds the offline archive size limit")
		case copyErr != nil:
			return "", 0, copyErr
		case closeErr != nil:
			return "", 0, closeErr
		default:
			return "", 0, apperr.Dependency("GITLAB_REGISTRY_DIGEST_MISMATCH", "GitLab registry blob digest mismatch", nil)
		}
	}
	return name, written, nil
}

func registryBlobArchivePath(digest string) string {
	algorithm, value, _ := strings.Cut(strings.ToLower(digest), ":")
	return pathpkg.Join("blobs", algorithm, value)
}

func normalizeImageRepository(value string) string {
	value = strings.TrimSpace(strings.TrimSuffix(value, "/"))
	value = strings.TrimPrefix(value, "https://")
	value = strings.TrimPrefix(value, "http://")
	return value
}

func validateImageEvidenceURI(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("image evidence URI must not contain credentials, query parameters, or fragments")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https", "artifact", "minio", "oci":
		return nil
	default:
		return fmt.Errorf("image evidence URI uses an unsupported scheme")
	}
}

func validRegistryDigest(value string) bool {
	algorithm, digest, ok := strings.Cut(strings.ToLower(strings.TrimSpace(value)), ":")
	if !ok || algorithm != "sha256" || len(digest) != 64 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func digestBytes(payload []byte) string {
	digest := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(digest[:])
}

func cloneHeader(source http.Header) http.Header {
	if source == nil {
		return make(http.Header)
	}
	return source.Clone()
}
