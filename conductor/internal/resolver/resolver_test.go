package resolver

import (
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

type fakeOverlayStore struct {
	overlays  map[string]map[string]any
	uploads   map[string]domain.UploadRecord
	artifacts map[string]domain.ArtifactResolution
	templates map[string]string
}

func (s fakeOverlayStore) ReadOverlay(productID string, kind string, name string) (map[string]any, error) {
	return s.overlays[kind+"/"+name], nil
}

func (s fakeOverlayStore) ReadUpload(id string) (domain.UploadRecord, error) {
	return s.uploads[id], nil
}

func (s fakeOverlayStore) ReadProductTemplate(productID string, name string) (string, error) {
	return s.templates[name], nil
}

func (s fakeOverlayStore) ResolveArtifactSource(source domain.ComponentSource, version string) (domain.ArtifactResolution, bool, error) {
	if s.artifacts == nil {
		return domain.ArtifactResolution{}, false, nil
	}
	key := source.Path
	if source.Kind == "managed" {
		key = source.SourceRef
	}
	if source.Kind == "gitlab-package" {
		key = source.PackageName
	}
	if source.Kind == "gitlab-job-artifact" {
		key = source.ArtifactPath
	}
	if source.Kind == "gitlab-container-image" || source.Kind == "oci-image" {
		key = source.ImageRepository + ":" + source.Tag
	}
	resolution, ok := s.artifacts[key+"@"+version]
	return resolution, ok, nil
}

func TestResolveBuildReplacesManagedSourceWithConcreteBuildLockSource(t *testing.T) {
	product := domain.Product{ID: "portable", Components: []domain.Component{{
		ID: "engine", Type: "archive", Required: true,
		Source: domain.ComponentSource{Kind: "managed", SourceRef: "portable.engine"},
	}}}
	concrete := domain.ComponentSource{
		Kind: "gitlab-package", ProviderID: "corp-gitlab", Project: "42",
		PackageName: "engine", PackageVersion: "1.2.3", File: "engine.tar.gz",
	}
	identity := &domain.ComponentSourceIdentity{ProviderID: "corp-gitlab", ProjectID: "42", PackageName: "engine", PackageVersion: "1.2.3", File: "engine.tar.gz"}
	store := fakeOverlayStore{artifacts: map[string]domain.ArtifactResolution{
		"portable.engine@1.2.3": {URI: "https://gitlab.test/engine.tar.gz", SHA256: "sha", Source: &concrete, SourceIdentity: identity},
	}}
	_, _, lock, err := ResolveBuild(product, domain.BuildRequest{ProductID: "portable", Target: "linux", Version: "1.2.3"}, "build-managed", store)
	if err != nil {
		t.Fatal(err)
	}
	component := lock.Components[0]
	if component.Source.Kind != "gitlab-package" || component.Source.SourceRef != "" || component.SourceIdentity != identity {
		t.Fatalf("expected BuildLock to contain the concrete provider source, got %#v", component)
	}
}

func TestResolveBuildUsesIndependentComponentVersionsAndSourceIdentity(t *testing.T) {
	product := domain.Product{
		ID: "lsap",
		Components: []domain.Component{
			{
				ID: "engine", Type: "archive", Version: "1.0.0", Required: true,
				Source: domain.ComponentSource{Kind: "gitlab-package", Project: "42", PackageName: "engine", PackageVersion: "{{version}}", File: "engine.tar.gz"},
			},
			{
				ID: "ui", Type: "archive", Version: "4.0.0", Required: true,
				Source: domain.ComponentSource{Kind: "gitlab-package", Project: "43", PackageName: "ui", PackageVersion: "{{version}}", File: "ui.zip"},
			},
		},
	}
	identity := &domain.ComponentSourceIdentity{ProviderID: "corp-gitlab", ProjectID: "42", PackageVersion: "2.0.0"}
	store := fakeOverlayStore{artifacts: map[string]domain.ArtifactResolution{
		"engine@2.0.0": {URI: "https://gitlab.test/engine/2.0.0/engine.tar.gz", SHA256: "engine-sha", SourceIdentity: identity},
		"ui@5.0.0":     {URI: "https://gitlab.test/ui/5.0.0/ui.zip", SHA256: "ui-sha"},
	}}

	_, components, lock, err := ResolveBuild(product, domain.BuildRequest{
		ProductID: "lsap",
		Target:    "linux",
		Version:   "2026.10.0",
		ComponentVersions: map[string]string{
			"engine": "2.0.0",
			"ui":     "4.5.0",
		},
		ComponentOverrides: map[string]domain.ComponentSource{
			"ui": {Kind: "gitlab-package", Project: "43", PackageName: "ui", PackageVersion: "5.0.0", File: "ui.zip"},
		},
	}, "build-independent", store)
	if err != nil {
		t.Fatal(err)
	}
	if components[0].Version != "2.0.0" || components[0].Source.PackageVersion != "2.0.0" {
		t.Fatalf("componentVersions did not override manifest default: %#v", components[0])
	}
	if components[1].Version != "5.0.0" || components[1].Source.PackageVersion != "5.0.0" {
		t.Fatalf("explicit source override version did not win: %#v", components[1])
	}
	if components[0].SourceIdentity != identity || lock.Components[0].SourceIdentity != identity {
		t.Fatalf("source identity was not preserved in BuildLock: %#v", lock.Components[0])
	}
}

func TestResolveBuildDoesNotFallbackGitLabPackageToMinIO(t *testing.T) {
	product := domain.Product{ID: "lsap", Components: []domain.Component{{
		ID: "engine", Type: "archive", Required: true,
		Source: domain.ComponentSource{Kind: "gitlab-package", Project: "42", PackageName: "engine", PackageVersion: "1.0.0", File: "engine.tar.gz"},
	}}}
	_, _, _, err := ResolveBuild(product, domain.BuildRequest{ProductID: "lsap", Target: "linux", Version: "1.0.0"}, "build-no-provider", nil)
	if err == nil || !strings.Contains(err.Error(), "GitLab package could not be resolved") {
		t.Fatalf("expected missing GitLab provider error, got %v", err)
	}
}

func TestResolveBuildLocksGitLabJobArtifactWithoutMinIOFallback(t *testing.T) {
	product := domain.Product{ID: "lsap", Components: []domain.Component{{
		ID: "engine", Type: "archive", Version: "1.2.3", Required: true,
		Source: domain.ComponentSource{
			Kind: "gitlab-job-artifact", Project: "42", CommitSHA: "abc123", PipelineID: 101, JobID: 201,
			ArtifactPath: "dist/engine-{{version}}.tar.gz",
		},
	}}}
	identity := &domain.ComponentSourceIdentity{
		ProviderID: "corp-gitlab", ProjectID: "42", CommitSHA: "abc123", PipelineID: 101, JobID: 201, ArtifactPath: "dist/engine-2.0.0.tar.gz",
	}
	store := fakeOverlayStore{artifacts: map[string]domain.ArtifactResolution{
		"dist/engine-2.0.0.tar.gz@2.0.0": {
			URI: "https://gitlab.test/api/v4/projects/42/jobs/201/artifacts/dist/engine-2.0.0.tar.gz", SHA256: "job-sha", SourceIdentity: identity,
		},
	}}
	_, components, lock, err := ResolveBuild(product, domain.BuildRequest{
		ProductID: "lsap", Target: "linux", Version: "2026.10.0", ComponentVersions: map[string]string{"engine": "2.0.0"},
	}, "build-job-artifact", store)
	if err != nil {
		t.Fatal(err)
	}
	if components[0].Source.ArtifactPath != "dist/engine-2.0.0.tar.gz" || components[0].SourceIdentity != identity || lock.Components[0].SHA256 != "job-sha" {
		t.Fatalf("job artifact was not resolved into BuildLock: %#v", lock.Components[0])
	}

	_, _, _, err = ResolveBuild(product, domain.BuildRequest{ProductID: "lsap", Target: "linux", Version: "1.0.0"}, "build-no-job-provider", nil)
	if err == nil || !strings.Contains(err.Error(), "GitLab job artifact could not be resolved") {
		t.Fatalf("expected missing job artifact provider error without MinIO fallback, got %v", err)
	}
}

func TestResolveBuildPinsGitLabContainerImageIntoDockerWorkload(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	product := domain.Product{
		ID: "lsap",
		Components: []domain.Component{{
			ID: "api-image", Type: "docker-image", Required: true,
			Source: domain.ComponentSource{
				Kind: "gitlab-container-image", Project: "42", RegistryRepositoryID: 7,
				ImageRepository: "registry.test/platform/api", Tag: "stable", Platform: "linux/amd64", DeliveryMode: "offline",
			},
		}},
		Workloads: []domain.Workload{{
			ID: "api", Runtime: "docker", Component: "api-image", Docker: map[string]any{"image": "registry.test/platform/api:stable"},
		}},
	}
	identity := &domain.ComponentSourceIdentity{
		ProviderID: "corp-gitlab", ProjectID: "42", RegistryRepositoryID: 7,
		ImageRepository: "registry.test/platform/api", ImageDigest: digest, Platform: "linux/amd64", DeliveryMode: "offline",
	}
	store := fakeOverlayStore{artifacts: map[string]domain.ArtifactResolution{
		"registry.test/platform/api:stable@1.0.0": {
			URI: "docker://registry.test/platform/api@" + digest, SHA256: strings.TrimPrefix(digest, "sha256:"), SourceIdentity: identity,
		},
	}}
	_, components, lock, err := ResolveBuild(product, domain.BuildRequest{ProductID: "lsap", Target: "linux", Version: "1.0.0"}, "build-image", store)
	if err != nil {
		t.Fatal(err)
	}
	if components[0].SourceIdentity != identity || lock.Workloads[0].Docker["image"] != "registry.test/platform/api@"+digest ||
		lock.Workloads[0].Docker["platform"] != "linux/amd64" || lock.Workloads[0].Docker["imageArchive"] != "components/api-image.oci.tar" {
		t.Fatalf("container image was not immutably projected into workload: %#v %#v", components[0], lock.Workloads[0])
	}

	product.Workloads[0].Runtime = "systemd"
	product.Workloads[0].Systemd = &domain.SystemdWorkload{ExecStart: "/bin/true"}
	_, _, _, err = ResolveBuild(product, domain.BuildRequest{ProductID: "lsap", Target: "linux", Version: "1.0.0"}, "build-image-invalid", store)
	if err == nil || !strings.Contains(err.Error(), "not docker") {
		t.Fatalf("expected image component/runtime mismatch, got %v", err)
	}
}

func TestResolveBuildMergesConfigAndLocksComponents(t *testing.T) {
	product := domain.Product{
		ID:       "lsap",
		Profiles: []string{"qa"},
		TargetConfig: map[string]domain.TargetConfig{
			"linux": {
				InstallDir: "/opt/lsap",
				Config: map[string]any{
					"runtime": "docker-compose",
				},
			},
		},
		Config: map[string]any{
			"ports": map[string]any{"web": float64(48000)},
			"modules": map[string]any{
				"camera": true,
				"push":   true,
			},
		},
		Components: []domain.Component{{
			ID:       "engine",
			Type:     "archive",
			Required: true,
			Source: domain.ComponentSource{
				Kind:       "artifact-repository",
				Repository: "minio",
				Path:       "artifact/engine/{{version}}/engine.tar.gz",
			},
		}},
	}
	store := fakeOverlayStore{
		overlays: map[string]map[string]any{
			"profiles/qa": {
				"ports": map[string]any{"web": float64(49000)},
			},
		},
	}

	config, components, lock, err := ResolveBuild(product, domain.BuildRequest{
		ProductID: "lsap",
		Target:    "linux",
		Profile:   "qa",
		Version:   "1.2.3",
		ConfigOverrides: map[string]any{
			"modules.camera": false,
		},
	}, "build-1", store)
	if err != nil {
		t.Fatalf("ResolveBuild returned error: %v", err)
	}

	if config["installDir"] != "/opt/lsap" {
		t.Fatalf("installDir not merged: %#v", config["installDir"])
	}
	if config["runtime"] != "docker-compose" {
		t.Fatalf("target config not merged: %#v", config["runtime"])
	}
	if config["ports"].(map[string]any)["web"] != float64(49000) {
		t.Fatalf("profile overlay did not win: %#v", config["ports"])
	}
	if config["modules"].(map[string]any)["camera"] != false {
		t.Fatalf("dot override did not win: %#v", config["modules"])
	}
	if components[0].URI != "minio://artifact/engine/1.2.3/engine.tar.gz" {
		t.Fatalf("component uri not locked: %s", components[0].URI)
	}
	if lock.BuildID != "build-1" || lock.Components[0].URI != components[0].URI {
		t.Fatalf("build lock mismatch: %#v", lock)
	}
}

func TestResolveBuildUsesArtifactSourceResolver(t *testing.T) {
	product := domain.Product{
		ID: "lsap",
		Components: []domain.Component{{
			ID:       "engine",
			Type:     "archive",
			Required: true,
			Source: domain.ComponentSource{
				Kind:       "artifact-repository",
				Repository: "minio",
				Path:       "artifact/engine/{{version}}/engine-*.tar.gz",
			},
		}},
	}
	store := fakeOverlayStore{
		artifacts: map[string]domain.ArtifactResolution{
			"artifact/engine/{{version}}/engine-*.tar.gz@1.2.3": {
				URI:    "minio://artifact/engine/1.2.3/engine-1.2.3.tar.gz",
				SHA256: "resolved-sha",
			},
		},
	}

	_, components, lock, err := ResolveBuild(product, domain.BuildRequest{
		ProductID: "lsap",
		Target:    "linux",
		Version:   "1.2.3",
	}, "build-1", store)
	if err != nil {
		t.Fatalf("ResolveBuild returned error: %v", err)
	}
	if components[0].URI != "minio://artifact/engine/1.2.3/engine-1.2.3.tar.gz" {
		t.Fatalf("artifact resolver uri not used: %#v", components[0])
	}
	if components[0].SHA256 != "resolved-sha" {
		t.Fatalf("artifact resolver sha not used: %#v", components[0])
	}
	if lock.Components[0].URI != components[0].URI || lock.Components[0].SHA256 != "resolved-sha" {
		t.Fatalf("build lock did not capture resolved artifact: %#v", lock.Components[0])
	}
}

func TestResolveBuildUsesManualUploadRecord(t *testing.T) {
	product := domain.Product{
		ID: "lsap",
		Components: []domain.Component{{
			ID:       "license",
			Type:     "license",
			Required: true,
			Source: domain.ComponentSource{
				Kind: "manual-upload",
			},
		}},
	}
	store := fakeOverlayStore{
		uploads: map[string]domain.UploadRecord{
			"upload-1": {
				ID:        "upload-1",
				URI:       "local-upload://upload-1/license.lic",
				SHA256:    "abc",
				CreatedAt: time.Now(),
			},
		},
	}

	_, components, _, err := ResolveBuild(product, domain.BuildRequest{
		ProductID: "lsap",
		Target:    "linux",
		Version:   "latest",
		ComponentOverrides: map[string]domain.ComponentSource{
			"license": {
				Kind:     "manual-upload",
				UploadID: "upload-1",
			},
		},
	}, "build-1", store)
	if err != nil {
		t.Fatalf("ResolveBuild returned error: %v", err)
	}
	if components[0].URI != "local-upload://upload-1/license.lic" {
		t.Fatalf("upload uri not resolved: %#v", components[0])
	}
	if components[0].SHA256 != "abc" {
		t.Fatalf("upload sha not resolved: %#v", components[0])
	}
}

func TestManualUploadLocksStoredDigestEvenWithClientURI(t *testing.T) {
	record := domain.UploadRecord{ID: "up", URI: "local-upload://up/demo.exe", SHA256: "abc"}
	store := fakeOverlayStore{uploads: map[string]domain.UploadRecord{"up": record}}
	for _, uri := range []string{record.URI, "local-upload://other/stale.exe"} {
		source := domain.ComponentSource{Kind: "manual-upload", UploadID: record.ID, URI: uri}
		got, err := resolveComponent(domain.Component{ID: "app", Required: true}, source, "1", store)
		if err != nil || got.URI != record.URI || got.Source.URI != record.URI || got.SHA256 != record.SHA256 {
			t.Fatalf("expected authoritative upload, got %+v, %v", got, err)
		}
	}
}

func TestResolveBuildResolvesWorkloadsFromModuleFlags(t *testing.T) {
	enabled := true
	product := domain.Product{
		ID: "lsap",
		Config: map[string]any{
			"modules": map[string]any{
				"camera": false,
				"push":   true,
			},
		},
		Components: []domain.Component{{
			ID:       "worker",
			Type:     "binary",
			Required: true,
			Source: domain.ComponentSource{
				Kind: "fixed-url",
				URL:  "https://example.invalid/worker",
			},
		}},
		Workloads: []domain.Workload{
			{
				ID:        "worker",
				Runtime:   "systemd",
				Component: "worker",
				Module:    "camera",
				Enabled:   &enabled,
				Systemd: &domain.SystemdWorkload{
					UnitName:  "worker.service",
					ExecStart: "/opt/worker",
				},
			},
			{
				ID:        "push",
				Runtime:   "docker",
				Component: "worker",
				Module:    "push",
			},
		},
	}

	_, _, lock, err := ResolveBuild(product, domain.BuildRequest{
		ProductID: "lsap",
		Target:    "linux",
		Version:   "latest",
	}, "build-1", nil)
	if err != nil {
		t.Fatalf("ResolveBuild returned error: %v", err)
	}
	if lock.Workloads[0].Enabled {
		t.Fatalf("camera workload should be disabled by module flag: %#v", lock.Workloads[0])
	}
	if !lock.Workloads[1].Enabled {
		t.Fatalf("push workload should be enabled: %#v", lock.Workloads[1])
	}
}

func TestResolveBuildFiltersTargetsBeforeResolvingAndSnapshotsTemplates(t *testing.T) {
	product := domain.Product{
		ID: "product", Config: map[string]any{},
		TargetConfig: map[string]domain.TargetConfig{
			"linux": {Templates: map[string]string{"docker-compose.yml": "linux/compose.template.yml"}},
		},
		Components: []domain.Component{
			{ID: "windows-only", Targets: []string{"windows"}, Source: domain.ComponentSource{Kind: "managed", SourceRef: "unavailable"}},
			{ID: "shared", Source: domain.ComponentSource{Kind: "fixed-url", URL: "https://example.test/shared"}},
		},
		Workloads: []domain.Workload{{ID: "windows-service", Component: "windows-only", Runtime: "systemd"}},
	}
	reader := fakeOverlayStore{templates: map[string]string{"linux/compose.template.yml": "services: {{version}}"}}
	_, components, lock, err := ResolveBuild(product, domain.BuildRequest{Target: "linux", Version: "2.0"}, "build", reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(components) != 1 || components[0].ID != "shared" || len(lock.Workloads) != 0 {
		t.Fatalf("target filtering failed: %#v", lock)
	}
	reader.templates["linux/compose.template.yml"] = "changed"
	if lock.Templates["docker-compose.yml"] != "services: {{version}}" {
		t.Fatal("template snapshot changed")
	}
	product.TargetConfig["linux"] = domain.TargetConfig{Templates: map[string]string{"../escape": "linux/compose.template.yml"}}
	if _, _, _, err := ResolveBuild(product, domain.BuildRequest{Target: "linux"}, "build", reader); err == nil {
		t.Fatal("unsafe template output was accepted")
	}
}

func TestResolveBuildPinsOCIImageWithoutFallback(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	source := domain.ComponentSource{Kind: "oci-image", ProviderID: "registry", ImageRepository: "team/api", Tag: "2", Platform: "linux/amd64", DeliveryMode: "tarball"}
	product := domain.Product{ID: "p", Components: []domain.Component{{ID: "api", Source: source}}, Workloads: []domain.Workload{{ID: "api", Runtime: "docker", Component: "api"}}}
	request := domain.BuildRequest{Target: "linux", Version: "2"}
	if _, _, _, err := ResolveBuild(product, request, "build", fakeOverlayStore{}); err == nil {
		t.Fatal("OCI resolution fell back to an unpinned URI")
	}
	reader := fakeOverlayStore{artifacts: map[string]domain.ArtifactResolution{"team/api:2@2": {
		URI: "docker://registry.test/team/api@" + digest, SHA256: strings.Repeat("a", 64),
		SourceIdentity: &domain.ComponentSourceIdentity{ProviderID: "registry", ImageRepository: "team/api", ImageDigest: digest, DeliveryMode: "tarball", Platform: "linux/amd64"},
	}}}
	_, _, lock, err := ResolveBuild(product, request, "build", reader)
	if err != nil {
		t.Fatal(err)
	}
	if lock.Workloads[0].Docker["image"] != "registry.test/team/api@"+digest || lock.Workloads[0].Docker["imageArchive"] != "components/api.oci.tar" {
		t.Fatalf("OCI workload not pinned: %#v", lock.Workloads)
	}
}

func TestWindowsBuildOmitsSystemdUnits(t *testing.T) {
	product := domain.Product{ID: "demo", Workloads: []domain.Workload{{ID: "worker", Runtime: "systemd"}}}
	_, _, lock, err := ResolveBuild(product, domain.BuildRequest{ProductID: "demo", Target: "windows", Version: "1"}, "demo", fakeOverlayStore{})
	if err != nil || len(lock.Workloads) != 0 {
		t.Fatalf("Windows lock should omit systemd: %+v, %v", lock.Workloads, err)
	}
}
