package artifact

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func registryFixture(t *testing.T) (*Store, *httptest.Server, domain.ComponentSource, string) {
	t.Helper()
	configPayload := []byte(`{"architecture":"amd64","os":"linux"}`)
	layerPayload := []byte("image layer")
	configDigest := digestBytes(configPayload)
	layerDigest := digestBytes(layerPayload)
	manifestPayload, _ := json.Marshal(map[string]any{
		"schemaVersion": 2, "mediaType": ociManifestMediaType,
		"config": map[string]any{"mediaType": "application/vnd.oci.image.config.v1+json", "digest": configDigest, "size": len(configPayload)},
		"layers": []map[string]any{{"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": layerDigest, "size": len(layerPayload)}},
	})
	manifestDigest := digestBytes(manifestPayload)
	indexPayload, _ := json.Marshal(map[string]any{
		"schemaVersion": 2, "mediaType": ociIndexMediaType,
		"manifests": []map[string]any{{"mediaType": ociManifestMediaType, "digest": manifestDigest, "size": len(manifestPayload), "platform": map[string]any{"os": "linux", "architecture": "amd64"}}},
	})

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v4/") {
			if r.Header.Get("PRIVATE-TOKEN") != "server-only-token" {
				t.Fatalf("GitLab API token was not kept server-side")
			}
			switch r.URL.Path {
			case "/api/v4/projects/42":
				_, _ = w.Write([]byte(`{"id":42,"path_with_namespace":"platform/engine"}`))
			case "/api/v4/projects/42/registry/repositories":
				_, _ = fmt.Fprintf(w, `[{"id":7,"name":"engine","path":"platform/engine","location":%q,"tags_count":1}]`, strings.TrimPrefix(server.URL, "http://")+"/platform/engine")
			case "/api/v4/registry/repositories/7/tags":
				_, _ = fmt.Fprintf(w, `[{"name":"stable","location":%q}]`, strings.TrimPrefix(server.URL, "http://")+"/platform/engine:stable")
			default:
				t.Fatalf("unexpected GitLab API path: %s", r.URL.Path)
			}
			return
		}
		if r.URL.Path == "/jwt/auth" {
			username, password, ok := r.BasicAuth()
			if !ok || username != "oauth2" || password != "server-only-token" {
				t.Fatalf("unexpected registry token credentials: %q %t", username, ok)
			}
			if r.URL.Query().Get("scope") != "repository:platform/engine:pull" {
				t.Fatalf("unexpected registry scope: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"token":"registry-bearer"}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v2/") && r.Header.Get("Authorization") != "Bearer registry-bearer" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm=%q,service="container_registry",scope="repository:platform/engine:pull"`, server.URL+"/jwt/auth"))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v2/platform/engine/manifests/stable":
			w.Header().Set("Content-Type", ociIndexMediaType)
			w.Header().Set("Docker-Content-Digest", digestBytes(indexPayload))
			_, _ = w.Write(indexPayload)
		case "/v2/platform/engine/manifests/" + manifestDigest:
			w.Header().Set("Content-Type", ociManifestMediaType)
			w.Header().Set("Docker-Content-Digest", manifestDigest)
			_, _ = w.Write(manifestPayload)
		case "/v2/platform/engine/blobs/" + configDigest:
			_, _ = w.Write(configPayload)
		case "/v2/platform/engine/blobs/" + layerDigest:
			_, _ = w.Write(layerPayload)
		default:
			t.Fatalf("unexpected registry path: %s", r.URL.Path)
		}
	}))

	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), APIBaseURL: "http://api.test", ArtifactStore: "local",
		GitLabPackageBaseURL: server.URL, GitLabPackageToken: "server-only-token", GitLabProviderID: "corp-gitlab",
		GitLabPackageAllowedProjects: []string{"42"}, GitLabRegistryScheme: "http", GitLabRegistryUsername: "oauth2",
		GitLabRegistryMaxBytes: 1 << 20, GitLabRegistryAllowedPlatforms: []string{"linux/amd64"},
	})
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	repository := strings.TrimPrefix(server.URL, "http://") + "/platform/engine"
	source := domain.ComponentSource{
		Kind: "gitlab-container-image", ProviderID: "corp-gitlab", Project: "42", RegistryRepositoryID: 7,
		ImageRepository: repository, Tag: "stable", Platform: "linux/amd64", DeliveryMode: "offline",
	}
	return store, server, source, manifestDigest
}

func TestResolveGitLabContainerImageLocksPlatformDigestAndPolicy(t *testing.T) {
	store, server, source, manifestDigest := registryFixture(t)
	defer server.Close()

	repositories, err := store.ListGitLabRegistryRepositories("corp-gitlab", "42", 1, 20)
	if err != nil || len(repositories.Items) != 1 || repositories.Items[0].ID != 7 {
		t.Fatalf("unexpected registry repositories: %#v %v", repositories, err)
	}
	tags, err := store.ListGitLabRegistryTags("corp-gitlab", "42", 7, 1, 20)
	if err != nil || len(tags.Items) != 1 || tags.Items[0].Name != "stable" {
		t.Fatalf("unexpected registry tags: %#v %v", tags, err)
	}

	resolution, handled, err := store.ResolveArtifactSource(source, "")
	if err != nil || !handled {
		t.Fatalf("resolve image: handled=%t err=%v", handled, err)
	}
	identity := resolution.SourceIdentity
	if identity == nil || identity.ImageDigest != manifestDigest || identity.Platform != "linux/amd64" || identity.PolicyStatus != "pass" {
		t.Fatalf("unexpected image identity: %#v", identity)
	}
	if resolution.URI != "docker://"+source.ImageRepository+"@"+manifestDigest || resolution.SHA256 != strings.TrimPrefix(manifestDigest, "sha256:") {
		t.Fatalf("unexpected resolution: %#v", resolution)
	}
}

func TestServeGitLabContainerImageBuildsDigestVerifiedOCIArchive(t *testing.T) {
	store, server, source, _ := registryFixture(t)
	defer server.Close()
	resolution, _, err := store.ResolveArtifactSource(source, "")
	if err != nil {
		t.Fatal(err)
	}
	component := domain.ResolvedComponent{
		ID: "engine-image", Source: source, URI: resolution.URI, SHA256: resolution.SHA256, SourceIdentity: resolution.SourceIdentity,
	}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/component", nil)
	if err := store.ServeResolvedComponent(response, request, component); err != nil {
		t.Fatal(err)
	}
	if response.Header().Get("X-Vela-Image-Digest") != resolution.SourceIdentity.ImageDigest {
		t.Fatalf("missing locked image digest header: %#v", response.Header())
	}
	archive := tar.NewReader(bytes.NewReader(response.Body.Bytes()))
	files := map[string][]byte{}
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		files[header.Name], err = io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
	}
	manifestPath := registryBlobArchivePath(resolution.SourceIdentity.ImageDigest)
	if len(files["index.json"]) == 0 || digestBytes(files[manifestPath]) != resolution.SourceIdentity.ImageDigest {
		t.Fatalf("OCI archive did not preserve the locked manifest: %v", files)
	}
}

func TestGitLabContainerImageRejectsPlatformAndRepositoryDrift(t *testing.T) {
	store, server, source, _ := registryFixture(t)
	defer server.Close()
	for _, test := range []struct {
		name string
		edit func(*domain.ComponentSource)
		code string
	}{
		{name: "repository", edit: func(value *domain.ComponentSource) { value.ImageRepository = "registry.invalid/platform/engine" }, code: "GITLAB_REGISTRY_REPOSITORY_MISMATCH"},
		{name: "platform", edit: func(value *domain.ComponentSource) { value.Platform = "linux/arm64" }, code: "GITLAB_REGISTRY_PLATFORM_FORBIDDEN"},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := source
			test.edit(&candidate)
			_, handled, err := store.ResolveArtifactSource(candidate, "")
			var appError *apperr.AppError
			if !handled || err == nil || !errors.As(err, &appError) || appError.Code != test.code {
				t.Fatalf("expected %s, handled=%t err=%v", test.code, handled, err)
			}
		})
	}
}

func TestParseBearerChallenge(t *testing.T) {
	values, ok := parseBearerChallenge(`Bearer realm="https://gitlab.test/jwt/auth",service="container_registry",scope="repository:group/app:pull"`)
	if !ok || values["service"] != "container_registry" || values["scope"] != "repository:group/app:pull" {
		t.Fatalf("unexpected challenge: %#v", values)
	}
	if _, err := url.Parse(values["realm"]); err != nil {
		t.Fatal(err)
	}
}
