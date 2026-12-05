package artifact

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

type ociFixture struct {
	service           *OCIService
	providers         *store.JSONStore
	source            domain.ComponentSource
	server            *httptest.Server
	manifest          []byte
	config            []byte
	layer             []byte
	digest            string
	corruptLayer      bool
	forgedHeader      bool
	wrongPlatformSize bool
}

func newOCIFixture(t *testing.T, driver string) *ociFixture {
	t.Helper()
	fixture := &ociFixture{config: []byte(`{"architecture":"amd64","os":"linux"}`), layer: []byte("verified image layer")}
	fixture.manifest, _ = json.Marshal(registryManifestDocument{SchemaVersion: 2, MediaType: ociManifestMediaType,
		Config: registryDescriptor{MediaType: "application/vnd.oci.image.config.v1+json", Digest: digestBytes(fixture.config), Size: int64(len(fixture.config))},
		Layers: []registryDescriptor{{MediaType: "application/vnd.oci.image.layer.v1.tar", Digest: digestBytes(fixture.layer), Size: int64(len(fixture.layer))}},
	})
	fixture.digest = digestBytes(fixture.manifest)
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			username, password, ok := r.BasicAuth()
			if !ok || username != "robot" || password != "server-only-password" {
				t.Error("token exchange lost the provider-specific credential")
				w.WriteHeader(401)
				return
			}
			if r.URL.Query().Get("scope") != "repository:team/image:pull" && r.URL.Query().Get("scope") != "" {
				t.Error("token scope was not restricted to pull")
			}
			io.WriteString(w, `{"token":"read-only-bearer"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer read-only-bearer" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm=%q,service="fixture",scope="repository:team/image:pull,push"`, fixture.server.URL+"/token"))
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v2/":
			io.WriteString(w, `{}`)
		case "/v2/team/image/tags/list":
			io.WriteString(w, `{"name":"team/image","tags":["stable"]}`)
		case "/v2/team/image/manifests/stable":
			size := int64(len(fixture.manifest))
			if fixture.wrongPlatformSize {
				size++
			}
			payload, _ := json.Marshal(registryManifestDocument{SchemaVersion: 2, MediaType: ociIndexMediaType, Manifests: []registryDescriptor{{MediaType: ociManifestMediaType, Digest: fixture.digest, Size: size, Platform: &registryPlatform{OS: "linux", Architecture: "amd64"}}}})
			w.Header().Set("Content-Type", ociIndexMediaType)
			w.Write(payload)
		case "/v2/team/image/manifests/" + fixture.digest:
			w.Header().Set("Content-Type", ociManifestMediaType)
			w.Header().Set("Docker-Content-Digest", fixture.digest)
			if fixture.forgedHeader {
				w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("0", 64))
			}
			w.Write(fixture.manifest)
		case "/v2/team/image/blobs/" + digestBytes(fixture.config):
			w.Write(fixture.config)
		case "/v2/team/image/blobs/" + digestBytes(fixture.layer):
			if fixture.corruptLayer {
				w.Write([]byte("corrupt"))
				return
			}
			w.Write(fixture.layer)
		default:
			t.Errorf("unexpected OCI request: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(fixture.server.Close)
	providers, err := store.NewJSONStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture.providers = providers
	provider := domain.OCIRegistryProvider{ID: "registry", Name: "Fixture", Driver: driver, Endpoint: fixture.server.URL, Insecure: true, AuthMode: "bearer-robot", Username: "robot", SecretRef: "secret:oci-fixture", Enabled: true, AllowedRepositories: []string{"team/*"}, UpdatedAt: time.Now().UTC()}
	if err := providers.CreateOCIRegistry(provider); err != nil {
		t.Fatal(err)
	}
	fixture.service = NewOCIService(providers, func(reference string) (string, error) {
		if reference != "secret:oci-fixture" {
			t.Error("wrong provider credential reference")
		}
		return "server-only-password", nil
	}, OCIServiceOptions{TempDir: t.TempDir(), MaxImageBytes: 1 << 20})
	fixture.source = domain.ComponentSource{Kind: "oci-image", ProviderID: provider.ID, ImageRepository: "team/image", Tag: "stable", Platform: "linux/amd64", DeliveryMode: "tarball"}
	return fixture
}

func lockedOCIComponent(t *testing.T, fixture *ociFixture) domain.ResolvedComponent {
	t.Helper()
	resolution, err := fixture.service.Resolve(context.Background(), fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	return domain.ResolvedComponent{ID: "image", Source: fixture.source, URI: resolution.URI, SHA256: resolution.SHA256, SourceIdentity: resolution.SourceIdentity}
}

func assertOCICode(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *apperr.AppError
	if !errors.As(err, &appErr) || appErr.Code != code {
		t.Fatalf("expected %s, got %v", code, err)
	}
}

func TestOCIProvidersChallengeDigestLockAndArchive(t *testing.T) {
	for _, driver := range []string{"harbor", "zot", "registry-v2", "nexus", "gitlab"} {
		t.Run(driver, func(t *testing.T) {
			fixture := newOCIFixture(t, driver)
			if err := fixture.service.Test(context.Background(), "registry"); err != nil {
				t.Fatal(err)
			}
			tags, err := fixture.service.Tags(context.Background(), "registry", "team/image", "")
			if err != nil || len(tags.Tags) != 1 || tags.Tags[0] != "stable" {
				t.Fatalf("tags: %#v %v", tags, err)
			}
			component := lockedOCIComponent(t, fixture)
			identity := component.SourceIdentity
			if identity.ImageDigest != fixture.digest || identity.ImageSize != int64(len(fixture.manifest)) || identity.OCIRegistryEndpoint != fixture.server.URL || identity.Platform != "linux/amd64" {
				t.Fatalf("incomplete immutable identity: %#v", identity)
			}
			response := httptest.NewRecorder()
			if err := fixture.service.ServeComponent(response, httptest.NewRequest("GET", "/build-scoped/component", nil), component); err != nil {
				t.Fatal(err)
			}
			reader := tar.NewReader(bytes.NewReader(response.Body.Bytes()))
			files := map[string][]byte{}
			for {
				header, err := reader.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				files[header.Name], err = io.ReadAll(reader)
				if err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(files[registryBlobArchivePath(fixture.digest)], fixture.manifest) || !bytes.Equal(files[registryBlobArchivePath(digestBytes(fixture.layer))], fixture.layer) || !bytes.Equal(files[registryBlobArchivePath(digestBytes(fixture.config))], fixture.config) {
				t.Fatal("OCI archive omitted or changed verified content")
			}
			if string(files["oci-layout"]) != `{"imageLayoutVersion":"1.0.0"}` || len(files["index.json"]) == 0 {
				t.Fatal("invalid OCI archive layout")
			}
			if bytes.Contains(response.Body.Bytes(), []byte("server-only-password")) {
				t.Fatal("registry secret escaped the Conductor")
			}
		})
	}
}

func TestOCIReferenceProxyAndIdentityChanges(t *testing.T) {
	fixture := newOCIFixture(t, "gitlab")
	fixture.source.DeliveryMode = "reference"
	component := lockedOCIComponent(t, fixture)
	response := httptest.NewRecorder()
	if err := fixture.service.ServeComponent(response, httptest.NewRequest("GET", "/component", nil), component); err != nil {
		t.Fatal(err)
	}
	var document struct {
		Image        string `json:"image"`
		Digest       string `json:"digest"`
		ManifestSize int64  `json:"manifestSize"`
	}
	if json.Unmarshal(response.Body.Bytes(), &document) != nil || document.Image != component.URI || document.Digest != fixture.digest || document.ManifestSize != int64(len(fixture.manifest)) {
		t.Fatal("reference proxy did not return immutable manifest evidence")
	}
	provider, _ := fixture.providers.ReadOCIRegistry("registry")
	expected := provider.UpdatedAt
	provider.Endpoint += "/other"
	provider.UpdatedAt = time.Now().UTC()
	if err := fixture.providers.UpdateOCIRegistry(provider, expected); err != nil {
		t.Fatal(err)
	}
	err := fixture.service.ServeComponent(httptest.NewRecorder(), httptest.NewRequest("GET", "/component", nil), component)
	assertOCICode(t, err, "OCI_LOCK_INVALID")
}

func TestOCIRejectsUntrustedContentAndRepositories(t *testing.T) {
	fixture := newOCIFixture(t, "registry-v2")
	blocked := fixture.source
	blocked.ImageRepository = "other/image"
	_, err := fixture.service.Resolve(context.Background(), blocked)
	assertOCICode(t, err, "OCI_REPOSITORY_NOT_ALLOWED")
	for _, repository := range []string{"team/../image", "team/image?x=1", "https://registry/team/image", "team/%2fimage", "team/image\\x"} {
		blocked.ImageRepository = repository
		_, err := fixture.service.Resolve(context.Background(), blocked)
		assertOCICode(t, err, "OCI_REPOSITORY_NOT_ALLOWED")
	}
	fixture.wrongPlatformSize = true
	_, err = fixture.service.Resolve(context.Background(), fixture.source)
	assertOCICode(t, err, "OCI_DIGEST_MISMATCH")
	fixture.wrongPlatformSize = false
	fixture.forgedHeader = true
	_, err = fixture.service.Resolve(context.Background(), fixture.source)
	assertOCICode(t, err, "OCI_DIGEST_MISMATCH")
	fixture.forgedHeader = false
	component := lockedOCIComponent(t, fixture)
	fixture.corruptLayer = true
	response := httptest.NewRecorder()
	err = fixture.service.ServeComponent(response, httptest.NewRequest("GET", "/component", nil), component)
	assertOCICode(t, err, "OCI_DIGEST_MISMATCH")
	if response.Body.Len() != 0 {
		t.Fatal("corrupt archive was partially served")
	}
}

func TestOCIChallengeParserAndCrossOriginTrust(t *testing.T) {
	for _, challenge := range []string{`Basic realm="registry"`, `Bearer realm=https://evil.test`, `Bearer realm="https://ok.test",realm="https://evil.test"`, `Bearer realm="https://ok.test",`, `Bearer realm="https://ok.test" garbage`, `Bearer realm="unterminated`} {
		if _, ok := parseOCIChallenge(challenge); ok {
			t.Errorf("accepted malformed challenge %q", challenge)
		}
	}
	if parsed, ok := parseOCIChallenge(`Bearer realm="https://auth.test/token",service="a,b",scope="repository:team/image:pull"`); !ok || parsed["service"] != "a,b" {
		t.Fatal("quoted challenge parsing failed")
	}
	credentialReceived := false
	auth := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		credentialReceived = r.Header.Get("Authorization") != ""
		if r.URL.Query().Get("scope") != "repository:team/image:pull" {
			t.Error("write scope was not removed")
		}
		io.WriteString(w, `{"token":"scoped"}`)
	}))
	defer auth.Close()
	service := NewOCIService(nil, nil, OCIServiceOptions{HTTPClient: auth.Client()})
	provider := domain.OCIRegistryProvider{Endpoint: "https://registry.test", Username: "robot"}
	challenge := fmt.Sprintf(`Bearer realm=%q,scope="repository:team/image:pull,push"`, auth.URL+"/token")
	_, err := service.bearer(context.Background(), provider, "team/image", challenge, "private")
	assertOCICode(t, err, "OCI_REGISTRY_AUTH_FAILED")
	if credentialReceived {
		t.Fatal("credential sent to an untrusted realm")
	}
	provider.AllowedTokenRealmOrigins = []string{auth.URL}
	token, err := service.bearer(context.Background(), provider, "team/image", challenge, "private")
	if err != nil || token != "scoped" || !credentialReceived {
		t.Fatalf("explicit split-host realm failed: %v", err)
	}
}

func TestOCIRedirectDropsCredentialsAndRejectsTokenRedirect(t *testing.T) {
	credentialReceived := false
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		credentialReceived = r.Header.Get("Authorization") != ""
		io.WriteString(w, `ok`)
	}))
	defer target.Close()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL+"/blob", 302) }))
	defer origin.Close()
	service := NewOCIService(nil, nil, OCIServiceOptions{HTTPClient: target.Client()})
	request, _ := http.NewRequest("GET", origin.URL+"/blob", nil)
	request.Header.Set("Authorization", "Bearer private")
	response, err := service.send(request, domain.OCIRegistryProvider{}, false)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if credentialReceived {
		t.Fatal("registry bearer credential crossed origins")
	}
	request, _ = http.NewRequest("GET", origin.URL+"/token", nil)
	request.SetBasicAuth("robot", "private")
	_, err = service.send(request, domain.OCIRegistryProvider{}, true)
	assertOCICode(t, err, "OCI_REGISTRY_FAILED")
}

func TestOCIAnonymousBasicAndBoundedFailures(t *testing.T) {
	for _, mode := range []string{"anonymous", "basic"} {
		t.Run(mode, func(t *testing.T) {
			registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "anonymous" && r.Header.Get("Authorization") != "" {
					t.Error("anonymous request carried credentials")
				}
				if mode == "basic" {
					username, password, ok := r.BasicAuth()
					if !ok || username != "robot" || password != "private" {
						w.WriteHeader(401)
						return
					}
				}
				io.WriteString(w, `{}`)
			}))
			defer registry.Close()
			providers, err := store.NewJSONStore(t.TempDir(), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			provider := domain.OCIRegistryProvider{ID: "registry", Name: "Fixture", Driver: "zot", Endpoint: registry.URL, Insecure: true, AuthMode: mode, Enabled: true}
			if mode == "basic" {
				provider.Username = "robot"
				provider.SecretRef = "secret:robot"
			}
			if err := providers.CreateOCIRegistry(provider); err != nil {
				t.Fatal(err)
			}
			service := NewOCIService(providers, func(string) (string, error) { return "private", nil }, OCIServiceOptions{})
			if err := service.Test(context.Background(), "registry"); err != nil {
				t.Fatal(err)
			}
		})
	}
	fixture := newOCIFixture(t, "harbor")
	fixture.service.maxBytes = 1
	_, err := fixture.service.Resolve(context.Background(), fixture.source)
	assertOCICode(t, err, "OCI_IMAGE_TOO_LARGE")
	fixture.service.maxBytes = 1 << 20
	fixture.source.Platform = "linux/arm64"
	_, err = fixture.service.Resolve(context.Background(), fixture.source)
	assertOCICode(t, err, "OCI_PLATFORM_MISMATCH")
	fixture.source.Platform = "linux/amd64"
	fixture.source.Digest = "sha256:" + strings.Repeat("0", 63) + " " + "0"
	_, err = fixture.service.Resolve(context.Background(), fixture.source)
	assertOCICode(t, err, "OCI_SOURCE_INVALID")
}
