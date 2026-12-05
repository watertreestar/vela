package artifact

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

type ociImage struct {
	manifest  []byte
	digest    string
	mediaType string
	platform  string
	document  registryManifestDocument
	totalSize int64
}

func (s *OCIService) manifest(ctx context.Context, provider domain.OCIRegistryProvider, repository, reference string) ([]byte, registryManifestDocument, string, string, error) {
	var document registryManifestDocument
	accept := strings.Join([]string{ociIndexMediaType, dockerManifestListMediaType, ociManifestMediaType, dockerManifestMediaType}, ", ")
	response, err := s.do(ctx, provider, repository, provider.Endpoint+"/v2/"+repository+"/manifests/"+reference, accept)
	if err != nil {
		return nil, document, "", "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, document, "", "", ociFailure("OCI_REGISTRY_FAILED", "OCI manifest fetch failed")
	}
	payload, err := readOCIBounded(response.Body, registryManifestMaxBytes)
	if err != nil {
		return nil, document, "", "", ociFailure("OCI_MANIFEST_INVALID", "OCI manifest exceeds its size limit")
	}
	digest := digestBytes(payload)
	if (validRegistryDigest(reference) && reference != digest) || (response.Header.Get("Docker-Content-Digest") != "" && response.Header.Get("Docker-Content-Digest") != digest) {
		return nil, document, "", "", ociFailure("OCI_DIGEST_MISMATCH", "OCI manifest digest does not match its content")
	}
	if err := json.Unmarshal(payload, &document); err != nil || document.SchemaVersion != 2 {
		return nil, document, "", "", ociFailure("OCI_MANIFEST_INVALID", "OCI manifest schema is invalid")
	}
	mediaType := strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0])
	if document.MediaType != "" {
		if mediaType != "" && mediaType != "application/json" && mediaType != document.MediaType {
			return nil, document, "", "", ociFailure("OCI_MANIFEST_INVALID", "OCI manifest media type is inconsistent")
		}
		mediaType = document.MediaType
	}
	return payload, document, digest, mediaType, nil
}

func validOCIDigest(value string) bool {
	return len(value) == 71 && strings.HasPrefix(value, "sha256:") && value == strings.ToLower(value) && validRegistryDigest(value)
}

func ociDescriptorValid(descriptor registryDescriptor, max int64) bool {
	return validOCIDigest(descriptor.Digest) && descriptor.Size >= 0 && descriptor.Size <= max && descriptor.MediaType != ""
}

func ociPlatformString(platform registryPlatform) string {
	result := platform.OS + "/" + platform.Architecture
	if platform.Variant != "" {
		result += "/" + platform.Variant
	}
	return result
}

func (s *OCIService) image(ctx context.Context, provider domain.OCIRegistryProvider, repository, reference, platform string) (ociImage, error) {
	payload, document, digest, mediaType, err := s.manifest(ctx, provider, repository, reference)
	if err != nil {
		return ociImage{}, err
	}
	if mediaType == ociIndexMediaType || mediaType == dockerManifestListMediaType {
		if len(document.Manifests) == 0 || len(document.Manifests) > 1024 {
			return ociImage{}, ociFailure("OCI_MANIFEST_INVALID", "OCI image index descriptors are invalid")
		}
		var selected *registryDescriptor
		for i := range document.Manifests {
			descriptor := &document.Manifests[i]
			if !ociDescriptorValid(*descriptor, registryManifestMaxBytes) {
				return ociImage{}, ociFailure("OCI_MANIFEST_INVALID", "OCI image index descriptor is invalid")
			}
			if descriptor.Platform != nil && ociPlatformString(*descriptor.Platform) == platform {
				if selected != nil {
					return ociImage{}, ociFailure("OCI_MANIFEST_INVALID", "OCI image index has ambiguous platform descriptors")
				}
				selected = descriptor
			}
		}
		if selected == nil {
			return ociImage{}, apperr.Business("OCI_PLATFORM_MISMATCH", "OCI image index does not contain the requested platform")
		}
		payload, document, digest, mediaType, err = s.manifest(ctx, provider, repository, selected.Digest)
		if err != nil {
			return ociImage{}, err
		}
		if int64(len(payload)) != selected.Size || mediaType != selected.MediaType {
			return ociImage{}, ociFailure("OCI_DIGEST_MISMATCH", "OCI platform manifest descriptor does not match the manifest")
		}
	}
	if mediaType != ociManifestMediaType && mediaType != dockerManifestMediaType {
		return ociImage{}, ociFailure("OCI_MANIFEST_INVALID", "OCI manifest media type is unsupported")
	}
	if len(document.Manifests) != 0 || !ociDescriptorValid(document.Config, registryConfigMaxBytes) || len(document.Layers) > 10000 {
		return ociImage{}, ociFailure("OCI_MANIFEST_INVALID", "OCI image config or layers are invalid")
	}
	total := int64(len(payload))
	if document.Config.Size > s.maxBytes-total {
		return ociImage{}, apperr.Business("OCI_IMAGE_TOO_LARGE", "OCI image exceeds its size limit")
	}
	total += document.Config.Size
	seenSizes := map[string]int64{document.Config.Digest: document.Config.Size}
	for _, layer := range document.Layers {
		if !ociDescriptorValid(layer, s.maxBytes) {
			return ociImage{}, ociFailure("OCI_MANIFEST_INVALID", "OCI image layer descriptor is invalid")
		}
		if size, exists := seenSizes[layer.Digest]; exists && size != layer.Size {
			return ociImage{}, ociFailure("OCI_MANIFEST_INVALID", "OCI descriptors disagree about blob size")
		}
		seenSizes[layer.Digest] = layer.Size
		if layer.Size > s.maxBytes-total {
			return ociImage{}, apperr.Business("OCI_IMAGE_TOO_LARGE", "OCI image exceeds its size limit")
		}
		total += layer.Size
	}
	if total > s.maxBytes {
		return ociImage{}, apperr.Business("OCI_IMAGE_TOO_LARGE", "OCI image exceeds its size limit")
	}
	configPayload, err := s.blobBytes(ctx, provider, repository, document.Config)
	if err != nil {
		return ociImage{}, err
	}
	var config registryPlatform
	if json.Unmarshal(configPayload, &config) != nil || ociPlatformString(config) != platform {
		return ociImage{}, apperr.Business("OCI_PLATFORM_MISMATCH", "OCI image config does not match the requested platform")
	}
	return ociImage{manifest: payload, digest: digest, mediaType: mediaType, platform: platform, document: document, totalSize: total}, nil
}

func (s *OCIService) blobBytes(ctx context.Context, provider domain.OCIRegistryProvider, repository string, descriptor registryDescriptor) ([]byte, error) {
	response, err := s.do(ctx, provider, repository, provider.Endpoint+"/v2/"+repository+"/blobs/"+descriptor.Digest, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, ociFailure("OCI_REGISTRY_FAILED", "OCI blob fetch failed")
	}
	payload, err := readOCIBounded(response.Body, descriptor.Size)
	if err != nil || int64(len(payload)) != descriptor.Size || digestBytes(payload) != descriptor.Digest {
		return nil, ociFailure("OCI_DIGEST_MISMATCH", "OCI blob size or digest does not match the manifest")
	}
	return payload, nil
}

func ociImageURI(provider domain.OCIRegistryProvider, repository, digest string) string {
	return "docker://" + strings.TrimPrefix(strings.TrimPrefix(provider.Endpoint, "https://"), "http://") + "/" + repository + "@" + digest
}

func (s *OCIService) ResolveArtifactSource(source domain.ComponentSource, _ string) (domain.ArtifactResolution, bool, error) {
	if source.Kind != "oci-image" {
		return domain.ArtifactResolution{}, false, nil
	}
	resolution, err := s.Resolve(context.Background(), source)
	return resolution, true, err
}

func (s *OCIService) Resolve(ctx context.Context, source domain.ComponentSource) (domain.ArtifactResolution, error) {
	provider, err := s.provider(source.ProviderID)
	if err != nil {
		return domain.ArtifactResolution{}, err
	}
	if source.Kind != "oci-image" || !ociPlatformPattern.MatchString(source.Platform) || (source.DeliveryMode != "reference" && source.DeliveryMode != "tarball") {
		return domain.ArtifactResolution{}, apperr.Validation("OCI_SOURCE_INVALID", "OCI source requires platform and reference or tarball deliveryMode")
	}
	if err := ociRepositoryAllowed(provider, source.ImageRepository); err != nil {
		return domain.ArtifactResolution{}, err
	}
	reference := source.Tag
	if source.Tag != "" && !registryTagPattern.MatchString(source.Tag) {
		return domain.ArtifactResolution{}, apperr.Validation("OCI_SOURCE_INVALID", "OCI tag is invalid")
	}
	if source.Digest != "" {
		if !validOCIDigest(source.Digest) {
			return domain.ArtifactResolution{}, apperr.Validation("OCI_SOURCE_INVALID", "OCI digest requires lowercase sha256:<64 hex>")
		}
		reference = source.Digest
	}
	if reference == "" {
		return domain.ArtifactResolution{}, apperr.Validation("OCI_SOURCE_INVALID", "OCI source requires an exact tag or digest")
	}
	for _, value := range []string{source.SBOMURI, source.ProvenanceURI} {
		if err := validateImageEvidenceURI(value); err != nil {
			return domain.ArtifactResolution{}, apperr.Validation("OCI_SOURCE_INVALID", "OCI evidence URI is invalid")
		}
	}
	probe, err := s.do(ctx, provider, source.ImageRepository, provider.Endpoint+"/v2/", "application/json")
	if err != nil {
		return domain.ArtifactResolution{}, err
	}
	probe.Body.Close()
	if probe.StatusCode != http.StatusOK {
		return domain.ArtifactResolution{}, ociFailure("OCI_REGISTRY_FAILED", "OCI Distribution v2 probe failed")
	}
	image, err := s.image(ctx, provider, source.ImageRepository, reference, source.Platform)
	if err != nil {
		return domain.ArtifactResolution{}, err
	}
	identity := &domain.ComponentSourceIdentity{
		ProviderID: provider.ID, OCIRegistryEndpoint: provider.Endpoint, ImageRepository: source.ImageRepository, ImageTag: source.Tag, ImageDigest: image.digest,
		Platform: image.platform, MediaType: image.mediaType, ImageSize: int64(len(image.manifest)), ComponentSize: image.totalSize,
		DeliveryMode: source.DeliveryMode, SBOMURI: source.SBOMURI, ProvenanceURI: source.ProvenanceURI,
		PolicyStatus: "pass", SignatureStatus: "not-required", VulnerabilityStatus: "not-required", ResolvedAt: time.Now().UTC(),
	}
	return domain.ArtifactResolution{URI: ociImageURI(provider, source.ImageRepository, image.digest), SHA256: strings.TrimPrefix(image.digest, "sha256:"), SourceIdentity: identity}, nil
}

func (s *OCIService) lockedImage(ctx context.Context, component domain.ResolvedComponent) (domain.OCIRegistryProvider, ociImage, error) {
	identity := component.SourceIdentity
	if component.Source.Kind != "oci-image" || identity == nil || !validOCIDigest(identity.ImageDigest) || !ociPlatformPattern.MatchString(identity.Platform) || (identity.DeliveryMode != "reference" && identity.DeliveryMode != "tarball") {
		return domain.OCIRegistryProvider{}, ociImage{}, apperr.Validation("OCI_LOCK_INVALID", "OCI build lock evidence is invalid")
	}
	provider, err := s.provider(identity.ProviderID)
	if err != nil {
		return provider, ociImage{}, err
	}
	if err := ociRepositoryAllowed(provider, identity.ImageRepository); err != nil {
		return provider, ociImage{}, err
	}
	if identity.OCIRegistryEndpoint != provider.Endpoint || component.URI != ociImageURI(provider, identity.ImageRepository, identity.ImageDigest) || component.SHA256 != strings.TrimPrefix(identity.ImageDigest, "sha256:") {
		return provider, ociImage{}, apperr.Conflict("OCI_LOCK_INVALID", "OCI provider endpoint or locked identity changed after resolution")
	}
	image, err := s.image(ctx, provider, identity.ImageRepository, identity.ImageDigest, identity.Platform)
	if err != nil {
		return provider, ociImage{}, err
	}
	if image.digest != identity.ImageDigest || image.mediaType != identity.MediaType || int64(len(image.manifest)) != identity.ImageSize || image.totalSize != identity.ComponentSize {
		return provider, ociImage{}, ociFailure("OCI_DIGEST_MISMATCH", "OCI image no longer matches its locked manifest evidence")
	}
	return provider, image, nil
}
