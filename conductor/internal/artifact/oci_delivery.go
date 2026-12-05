package artifact

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

// ServeComponent is called only after the API validates the build-scoped Runner
// capability. It revalidates locked identity before writing any response bytes.
func (s *OCIService) ServeComponent(w http.ResponseWriter, r *http.Request, component domain.ResolvedComponent) error {
	provider, image, err := s.lockedImage(r.Context(), component)
	if err != nil {
		return err
	}
	identity := component.SourceIdentity
	if identity.DeliveryMode == "reference" {
		payload, err := json.Marshal(struct {
			Image        string `json:"image"`
			Digest       string `json:"digest"`
			Platform     string `json:"platform"`
			MediaType    string `json:"mediaType"`
			ManifestSize int64  `json:"manifestSize"`
		}{component.URI, image.digest, image.platform, image.mediaType, int64(len(image.manifest))})
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Vela-Image-Digest", image.digest)
		_, err = w.Write(payload)
		return err
	}
	archivePath, err := s.archive(r.Context(), provider, identity.ImageRepository, identity.ImageTag, image)
	if err != nil {
		return err
	}
	defer os.Remove(archivePath)
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	name := "image.oci.tar"
	w.Header().Set("Content-Type", "application/vnd.oci.image.layer.v1.tar")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("X-Vela-Image-Digest", image.digest)
	http.ServeContent(w, r, name, time.Time{}, file)
	return nil
}

func (s *OCIService) archive(ctx context.Context, provider domain.OCIRegistryProvider, repository, tag string, image ociImage) (string, error) {
	file, err := os.CreateTemp(s.tempDir, "vela-oci-*.tar")
	if err != nil {
		return "", err
	}
	name, success := file.Name(), false
	defer func() {
		file.Close()
		if !success {
			os.Remove(name)
		}
	}()
	archive := tar.NewWriter(file)
	write := func(name string, payload []byte) error {
		if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0644, Size: int64(len(payload)), ModTime: time.Unix(0, 0).UTC(), Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := archive.Write(payload)
		return err
	}
	if err := write("oci-layout", []byte(`{"imageLayoutVersion":"1.0.0"}`)); err != nil {
		return "", err
	}
	parts := strings.Split(image.platform, "/")
	platform := &registryPlatform{OS: parts[0], Architecture: parts[1]}
	if len(parts) == 3 {
		platform.Variant = parts[2]
	}
	descriptor := registryDescriptor{MediaType: image.mediaType, Digest: image.digest, Size: int64(len(image.manifest)), Platform: platform}
	if tag != "" {
		descriptor.Annotations = map[string]string{"org.opencontainers.image.ref.name": tag}
	}
	index, err := json.Marshal(struct {
		SchemaVersion int                  `json:"schemaVersion"`
		MediaType     string               `json:"mediaType"`
		Manifests     []registryDescriptor `json:"manifests"`
	}{2, ociIndexMediaType, []registryDescriptor{descriptor}})
	if err != nil {
		return "", err
	}
	if err := write("index.json", index); err != nil {
		return "", err
	}
	if err := write(registryBlobArchivePath(image.digest), image.manifest); err != nil {
		return "", err
	}
	seen := map[string]bool{image.digest: true}
	descriptors := make([]registryDescriptor, 0, len(image.document.Layers)+1)
	descriptors = append(descriptors, image.document.Config)
	descriptors = append(descriptors, image.document.Layers...)
	for _, descriptor := range descriptors {
		if seen[descriptor.Digest] {
			continue
		}
		seen[descriptor.Digest] = true
		blobPath, err := s.verifiedBlobFile(ctx, provider, repository, descriptor)
		if err != nil {
			return "", err
		}
		err = appendOCIBlob(archive, blobPath, descriptor)
		os.Remove(blobPath)
		if err != nil {
			return "", err
		}
	}
	if err := archive.Close(); err != nil {
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	success = true
	return name, nil
}

func appendOCIBlob(archive *tar.Writer, name string, descriptor registryDescriptor) error {
	file, err := os.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := archive.WriteHeader(&tar.Header{Name: registryBlobArchivePath(descriptor.Digest), Mode: 0644, Size: descriptor.Size, ModTime: time.Unix(0, 0).UTC(), Format: tar.FormatPAX}); err != nil {
		return err
	}
	_, err = io.Copy(archive, file)
	return err
}

func (s *OCIService) verifiedBlobFile(ctx context.Context, provider domain.OCIRegistryProvider, repository string, descriptor registryDescriptor) (string, error) {
	response, err := s.do(ctx, provider, repository, provider.Endpoint+"/v2/"+repository+"/blobs/"+descriptor.Digest, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", ociFailure("OCI_REGISTRY_FAILED", "OCI blob download failed")
	}
	if response.ContentLength > descriptor.Size {
		return "", ociFailure("OCI_DIGEST_MISMATCH", "OCI blob exceeds its locked size")
	}
	file, err := os.CreateTemp(s.tempDir, "vela-oci-blob-*")
	if err != nil {
		return "", err
	}
	name, success := file.Name(), false
	defer func() {
		file.Close()
		if !success {
			os.Remove(name)
		}
	}()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, descriptor.Size+1))
	if err != nil {
		return "", ociFailure("OCI_REGISTRY_FAILED", "OCI blob transfer failed")
	}
	if written != descriptor.Size || "sha256:"+hex.EncodeToString(hash.Sum(nil)) != descriptor.Digest {
		return "", ociFailure("OCI_DIGEST_MISMATCH", "OCI blob size or digest does not match the locked descriptor")
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	success = true
	return name, nil
}
