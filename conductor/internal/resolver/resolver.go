package resolver

import (
	"fmt"
	"slices"
	"strings"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/manifest"
)

type OverlayReader interface {
	ReadOverlay(productID string, kind string, name string) (map[string]any, error)
	ReadUpload(id string) (domain.UploadRecord, error)
}

type ArtifactSourceResolver interface {
	ResolveArtifactSource(source domain.ComponentSource, version string) (domain.ArtifactResolution, bool, error)
}

type ProductTemplateReader interface {
	ReadProductTemplate(productID string, name string) (string, error)
}

func ResolveBuild(
	product domain.Product,
	request domain.BuildRequest,
	buildID string,
	overlays OverlayReader,
) (map[string]any, []domain.ResolvedComponent, domain.BuildLock, error) {
	config := map[string]any{}
	templates := map[string]string{}
	mergeInto(config, product.Config)

	if target, ok := product.TargetConfig[request.Target]; ok {
		if target.InstallDir != "" {
			setPath(config, []string{"installDir"}, target.InstallDir)
		}
		if target.PackageName != "" {
			setPath(config, []string{"packageName"}, target.PackageName)
		}
		mergeInto(config, target.Config)
		for name, sourcePath := range target.Templates {
			if !manifest.ValidTemplatePath(name) || !manifest.ValidTemplatePath(sourcePath) {
				return nil, nil, domain.BuildLock{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "template paths must be safe relative paths").WithField("targetConfig.templates")
			}
			reader, ok := overlays.(ProductTemplateReader)
			if !ok {
				return nil, nil, domain.BuildLock{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "product template reader is unavailable").WithField("targetConfig.templates")
			}
			content, err := reader.ReadProductTemplate(product.ID, sourcePath)
			if err != nil {
				return nil, nil, domain.BuildLock{}, apperr.Wrap(err, apperr.KindDependency, "ARTIFACT_RESOLVE_FAILED", "product template could not be loaded").WithField("targetConfig.templates")
			}
			templates[name] = content
		}
	}

	if request.Profile != "" && overlays != nil {
		if overlay, err := overlays.ReadOverlay(product.ID, "profiles", request.Profile); err == nil {
			mergeInto(config, overlay)
		}
	}
	if request.Customer != "" && overlays != nil {
		if overlay, err := overlays.ReadOverlay(product.ID, "customers", request.Customer); err == nil {
			mergeInto(config, overlay)
		}
	}
	mergeInto(config, request.ConfigOverrides)
	mergeInto(config, request.Variables)

	components := normalizeComponents(product)
	resolved := make([]domain.ResolvedComponent, 0, len(components))
	excluded := map[string]bool{}
	for _, component := range components {
		if len(component.Targets) > 0 && !slices.Contains(component.Targets, request.Target) {
			excluded[component.ID] = true
			continue
		}
		source := component.Source
		override, overridden := request.ComponentOverrides[component.ID]
		if overridden {
			source = override
		}
		if source.Kind == "component-version" {
			if source.Platform != "" && source.Platform != request.Target {
				return nil, nil, domain.BuildLock{}, apperr.Business("COMPONENT_SOURCE_MISMATCH", "catalog platform does not match build target")
			}
			source.Platform = request.Target
		}
		componentVersion := resolveComponentVersion(component, source, request, overridden)
		if source.Kind == "gitlab-package" {
			source.PackageVersion = strings.ReplaceAll(source.PackageVersion, "{{version}}", componentVersion)
			if strings.TrimSpace(source.PackageVersion) == "" {
				source.PackageVersion = componentVersion
			}
			source.File = strings.ReplaceAll(source.File, "{{version}}", componentVersion)
		}
		if source.Kind == "gitlab-job-artifact" {
			source.ArtifactPath = strings.ReplaceAll(source.ArtifactPath, "{{version}}", componentVersion)
		}
		item, err := resolveComponent(component, source, componentVersion, overlays)
		if err != nil {
			return nil, nil, domain.BuildLock{}, err
		}
		resolved = append(resolved, item)
	}
	workloadInputs := make([]domain.Workload, 0, len(product.Workloads))
	for _, workload := range product.Workloads {
		if !excluded[workload.Component] {
			workloadInputs = append(workloadInputs, workload)
		}
	}
	workloads, err := resolveWorkloads(workloadInputs, config, resolved, request.Target)
	if err != nil {
		return nil, nil, domain.BuildLock{}, err
	}

	lock := domain.BuildLock{
		BuildID:        buildID,
		ProductID:      product.ID,
		Target:         request.Target,
		Profile:        request.Profile,
		Customer:       request.Customer,
		Version:        request.Version,
		ReleaseChannel: request.ReleaseChannel,
		Config:         config,
		Components:     resolved,
		Workloads:      workloads,
		Templates:      templates,
	}
	return config, resolved, lock, nil
}

func resolveComponentVersion(component domain.Component, source domain.ComponentSource, request domain.BuildRequest, overridden bool) string {
	version := strings.TrimSpace(request.Version)
	if candidate := strings.TrimSpace(component.Version); candidate != "" {
		version = candidate
	} else if candidate := explicitPackageVersion(component.Source.PackageVersion); candidate != "" {
		version = candidate
	}
	if candidate := strings.TrimSpace(request.ComponentVersions[component.ID]); candidate != "" {
		version = candidate
	}
	if overridden {
		if candidate := explicitPackageVersion(source.PackageVersion); candidate != "" {
			version = candidate
		}
	}
	return version
}

func explicitPackageVersion(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "{{") {
		return ""
	}
	return value
}

func normalizeComponents(product domain.Product) []domain.Component {
	if len(product.Components) > 0 {
		return product.Components
	}
	components := make([]domain.Component, 0, len(product.Artifacts))
	for id, objectPath := range product.Artifacts {
		components = append(components, domain.Component{
			ID:       id,
			Type:     "artifact",
			Required: true,
			Source: domain.ComponentSource{
				Kind:       "artifact-repository",
				Repository: "minio",
				Path:       objectPath,
			},
		})
	}
	return components
}

func resolveComponent(component domain.Component, source domain.ComponentSource, version string, uploads OverlayReader) (domain.ResolvedComponent, error) {
	if (source.Kind == "component-version" || source.Kind == "oci-image") && (source.URI != "" || source.URL != "") {
		return domain.ResolvedComponent{}, apperr.Validation("VALIDATION_INVALID_REQUEST", "catalog or OCI selection cannot supply a direct URI")
	}
	uri := source.URI
	sha256 := ""
	var sourceIdentity *domain.ComponentSourceIdentity
	if uri == "" {
		switch source.Kind {
		case "artifact-repository", "", "managed", "component-version", "gitlab-package", "gitlab-job-artifact", "gitlab-container-image", "oci-image":
			if resolver, ok := uploads.(ArtifactSourceResolver); ok {
				resolution, resolved, err := resolver.ResolveArtifactSource(source, version)
				if err != nil {
					return domain.ResolvedComponent{}, apperr.Wrap(
						err,
						apperr.KindDependency,
						"ARTIFACT_RESOLVE_FAILED",
						fmt.Sprintf("component %s artifact source could not be resolved", component.ID),
					).WithField("components.source.path").WithParam("componentId", component.ID)
				}
				if resolved {
					if source.Kind == "component-version" && (resolution.SourceIdentity == nil || resolution.SourceIdentity.ComponentID != component.ID) {
						return domain.ResolvedComponent{}, apperr.Business("COMPONENT_SOURCE_MISMATCH", "catalog component does not match the requested component identity")
					}
					uri = resolution.URI
					sha256 = resolution.SHA256
					sourceIdentity = resolution.SourceIdentity
					if resolution.Source != nil {
						source = *resolution.Source
					}
					break
				}
			}
			if source.Kind == "oci-image" {
				return domain.ResolvedComponent{}, apperr.Wrap(fmt.Errorf("OCI provider did not resolve the image"), apperr.KindDependency, "ARTIFACT_RESOLVE_FAILED", "OCI component could not be resolved").WithField("components.source.providerId")
			}
			if source.Kind == "component-version" {
				return domain.ResolvedComponent{}, apperr.Business("COMPONENT_VERSION_NOT_VERIFIED", "verified catalog component could not be resolved")
			}
			if source.Kind == "managed" {
				return domain.ResolvedComponent{}, apperr.Business("COMPONENT_SOURCE_BINDING_NOT_FOUND", fmt.Sprintf("component %s managed source could not be resolved", component.ID)).
					WithField("components.source.sourceRef").WithParam("componentId", component.ID)
			}
			if source.Kind == "gitlab-package" {
				return domain.ResolvedComponent{}, apperr.Wrap(
					fmt.Errorf("GitLab provider did not resolve the package"),
					apperr.KindDependency,
					"ARTIFACT_RESOLVE_FAILED",
					fmt.Sprintf("component %s GitLab package could not be resolved", component.ID),
				).WithField("components.source.providerId").WithParam("componentId", component.ID)
			}
			if source.Kind == "gitlab-job-artifact" {
				return domain.ResolvedComponent{}, apperr.Wrap(
					fmt.Errorf("GitLab provider did not resolve the job artifact"),
					apperr.KindDependency,
					"ARTIFACT_RESOLVE_FAILED",
					fmt.Sprintf("component %s GitLab job artifact could not be resolved", component.ID),
				).WithField("components.source.providerId").WithParam("componentId", component.ID)
			}
			if source.Kind == "gitlab-container-image" {
				return domain.ResolvedComponent{}, apperr.Wrap(
					fmt.Errorf("GitLab provider did not resolve the container image"),
					apperr.KindDependency,
					"ARTIFACT_RESOLVE_FAILED",
					fmt.Sprintf("component %s GitLab container image could not be resolved", component.ID),
				).WithField("components.source.providerId").WithParam("componentId", component.ID)
			}
			uri = artifactRepositoryURI(source, version)
		case "manual-upload":
			if source.UploadID != "" && uploads != nil {
				record, err := uploads.ReadUpload(source.UploadID)
				if err != nil {
					return domain.ResolvedComponent{}, apperr.Wrap(
						err,
						apperr.KindNotFound,
						"RESOURCE_NOT_FOUND",
						fmt.Sprintf("component %s upload %s not found", component.ID, source.UploadID),
					).WithParam("componentId", component.ID).WithParam("uploadId", source.UploadID)
				}
				uri = record.URI
				sha256 = record.SHA256
				break
			}
			if !component.Required {
				break
			}
			if source.URI == "" {
				return domain.ResolvedComponent{}, apperr.Validation("VALIDATION_REQUIRED_FIELD", fmt.Sprintf("component %s requires upload uri", component.ID)).
					WithField("components.source.uri").
					WithParam("componentId", component.ID)
			}
			uri = source.URI
		case "fixed-url":
			uri = source.URL
		case "previous-build":
			uri = source.URI
		default:
			return domain.ResolvedComponent{}, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("unsupported source kind %q for component %s", source.Kind, component.ID)).
				WithField("components.source.kind").
				WithParam("kind", source.Kind).
				WithParam("componentId", component.ID)
		}
	}
	return domain.ResolvedComponent{
		ID:             component.ID,
		Type:           component.Type,
		Version:        version,
		Source:         source,
		URI:            uri,
		SHA256:         sha256,
		Required:       component.Required,
		SourceIdentity: sourceIdentity,
	}, nil
}

func artifactRepositoryURI(source domain.ComponentSource, version string) string {
	path := strings.ReplaceAll(source.Path, "{{version}}", version)
	repo := source.Repository
	if repo == "" {
		repo = "minio"
	}
	return fmt.Sprintf("%s://%s", repo, strings.TrimLeft(path, "/"))
}

func resolveWorkloads(workloads []domain.Workload, config map[string]any, components []domain.ResolvedComponent, target string) ([]domain.ResolvedWorkload, error) {
	componentIDs := map[string]bool{}
	componentsByID := map[string]domain.ResolvedComponent{}
	for _, component := range components {
		componentIDs[component.ID] = true
		componentsByID[component.ID] = component
	}

	resolved := make([]domain.ResolvedWorkload, 0, len(workloads))
	for _, workload := range workloads {
		if workload.ID == "" {
			return nil, apperr.Validation("VALIDATION_REQUIRED_FIELD", "workload id is required").WithField("workloads.id")
		}
		if workload.Runtime == "" {
			return nil, apperr.Validation("VALIDATION_REQUIRED_FIELD", fmt.Sprintf("workload %s runtime is required", workload.ID)).
				WithField("workloads.runtime").
				WithParam("workloadId", workload.ID)
		}
		enabled := workloadEnabled(workload, config)
		if enabled && workload.Component != "" && !componentIDs[workload.Component] {
			return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("workload %s references unknown component %s", workload.ID, workload.Component)).
				WithField("workloads.component").
				WithParam("workloadId", workload.ID).
				WithParam("componentId", workload.Component)
		}
		docker := workload.Docker
		if enabled && workload.Component != "" {
			component := componentsByID[workload.Component]
			if component.Source.Kind == "gitlab-container-image" || component.Source.Kind == "oci-image" {
				if target != "linux" {
					return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("workload %s container image supports linux package targets only", workload.ID)).
						WithField("target").WithParam("workloadId", workload.ID)
				}
				if workload.Runtime != "docker" {
					return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("workload %s uses a container image component but is not docker", workload.ID)).
						WithField("workloads.runtime").WithParam("workloadId", workload.ID)
				}
				if component.SourceIdentity == nil || strings.TrimSpace(component.SourceIdentity.ImageRepository) == "" || strings.TrimSpace(component.SourceIdentity.ImageDigest) == "" {
					return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("workload %s container image is not digest locked", workload.ID)).
						WithField("workloads.component").WithParam("workloadId", workload.ID)
				}
				docker = cloneAnyMap(workload.Docker)
				docker["image"] = component.SourceIdentity.ImageRepository + "@" + component.SourceIdentity.ImageDigest
				if component.Source.Kind == "oci-image" {
					docker["image"] = strings.TrimPrefix(component.URI, "docker://")
				}
				docker["platform"] = component.SourceIdentity.Platform
				docker["deliveryMode"] = component.SourceIdentity.DeliveryMode
				if component.SourceIdentity.DeliveryMode == "offline" || component.SourceIdentity.DeliveryMode == "tarball" {
					docker["imageArchive"] = "components/" + component.ID + ".oci.tar"
				}
			}
		}
		resolved = append(resolved, domain.ResolvedWorkload{
			ID:        workload.ID,
			Runtime:   workload.Runtime,
			Component: workload.Component,
			Module:    workload.Module,
			Enabled:   enabled,
			Docker:    docker,
			Systemd:   workload.Systemd,
		})
	}
	return resolved, nil
}

func cloneAnyMap(source map[string]any) map[string]any {
	cloned := make(map[string]any, len(source)+3)
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func workloadEnabled(workload domain.Workload, config map[string]any) bool {
	enabled := true
	if workload.Enabled != nil {
		enabled = *workload.Enabled
	}
	if workload.Module == "" {
		return enabled
	}
	modules, ok := config["modules"].(map[string]any)
	if !ok {
		return enabled
	}
	if value, ok := modules[workload.Module].(bool); ok {
		return enabled && value
	}
	return enabled
}

func mergeInto(dst map[string]any, src map[string]any) {
	for key, value := range src {
		if srcMap, ok := value.(map[string]any); ok {
			if existing, ok := dst[key].(map[string]any); ok {
				mergeInto(existing, srcMap)
				continue
			}
		}
		if strings.Contains(key, ".") {
			setPath(dst, strings.Split(key, "."), value)
			continue
		}
		dst[key] = value
	}
}

func setPath(dst map[string]any, parts []string, value any) {
	current := dst
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}
