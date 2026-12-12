package resolver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"sort"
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

type ProductConfigFileReader interface {
	ListProductConfigFiles(productID string) ([]domain.ProductConfigFile, error)
}

var templatePlaceholderPattern = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}`)

const maxBuildConfigFileOverrides = 64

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
		if !excluded[workload.Component] && !(request.Target == "windows" && workload.Runtime == "systemd") {
			workloadInputs = append(workloadInputs, workload)
		}
	}
	workloads, err := resolveWorkloads(workloadInputs, config, resolved, request.Target)
	if err != nil {
		return nil, nil, domain.BuildLock{}, err
	}

	configFiles, err := resolveConfigFiles(product, request, config, templates, overlays)
	if err != nil {
		return nil, nil, domain.BuildLock{}, err
	}

	if err := checkComponentConfigPathCollisions(resolved, configFiles); err != nil {
		return nil, nil, domain.BuildLock{}, err
	}

	var linuxRuntime *domain.LockedLinuxRuntime
	var windowsInstaller *domain.LockedWindowsInstaller
	if targetCfg, ok := product.TargetConfig[request.Target]; ok {
		if request.Target == "linux" && len(targetCfg.PreservePaths) > 0 {
			cleaned := make([]string, 0, len(targetCfg.PreservePaths))
			for _, item := range targetCfg.PreservePaths {
				trimmed := strings.TrimSuffix(strings.TrimSpace(item), "/")
				if !manifest.ValidPreservePath(trimmed) {
					return nil, nil, domain.BuildLock{}, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("invalid linux preservePath: %s", item)).WithField("targetConfig.linux.preservePaths")
				}
				cleaned = append(cleaned, trimmed)
			}
			linuxRuntime = &domain.LockedLinuxRuntime{PreservePaths: cleaned}
		}
		if request.Target == "windows" {
			var err error
			windowsInstaller, err = resolveWindowsInstallerLock(targetCfg, config, overlays)
			if err != nil {
				return nil, nil, domain.BuildLock{}, err
			}
		}
	}

	lock := domain.BuildLock{
		BuildID:          buildID,
		ProductID:        product.ID,
		Target:           request.Target,
		Profile:          request.Profile,
		Customer:         request.Customer,
		Version:          request.Version,
		ReleaseChannel:   request.ReleaseChannel,
		Config:           config,
		Components:       resolved,
		Workloads:        workloads,
		Templates:        templates,
		ConfigFiles:      configFiles,
		LinuxRuntime:     linuxRuntime,
		WindowsInstaller: windowsInstaller,
	}
	return config, resolved, lock, nil
}

const maxWindowsIconBytes int64 = 4 << 20

func resolveWindowsInstallerLock(targetCfg domain.TargetConfig, config map[string]any, overlays OverlayReader) (*domain.LockedWindowsInstaller, error) {
	engine := "inno"
	if raw, ok := config["installer"]; ok && raw != nil {
		s, okStr := raw.(string)
		if !okStr {
			return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", "windows installer engine must be a string").WithField("targetConfig.windows.config.installer")
		}
		norm := strings.ToLower(strings.TrimSpace(s))
		if norm != "" {
			if norm != "inno" && norm != "nsis" {
				return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("unsupported windows installer engine: %s", s)).WithField("targetConfig.windows.config.installer")
			}
			engine = norm
		}
	}
	if engine == "inno" && targetCfg.InstallerMetadata == nil {
		return nil, nil
	}
	locked := &domain.LockedWindowsInstaller{Engine: engine}
	if targetCfg.InstallerMetadata != nil {
		metaCopy := *targetCfg.InstallerMetadata
		metaCopy.AppName = strings.TrimSpace(metaCopy.AppName)
		metaCopy.AppID = strings.TrimSpace(metaCopy.AppID)
		metaCopy.Publisher = strings.TrimSpace(metaCopy.Publisher)
		metaCopy.PublisherURL = strings.TrimSpace(metaCopy.PublisherURL)
		metaCopy.SupportURL = strings.TrimSpace(metaCopy.SupportURL)
		metaCopy.Description = strings.TrimSpace(metaCopy.Description)
		metaCopy.Copyright = strings.TrimSpace(metaCopy.Copyright)
		metaCopy.IconPath = strings.TrimSpace(metaCopy.IconPath)
		metaCopy.IconUploadID = strings.TrimSpace(metaCopy.IconUploadID)
		metaCopy.LicenseFile = strings.TrimSpace(metaCopy.LicenseFile)
		metaCopy.Language = strings.TrimSpace(metaCopy.Language)
		locked.Metadata = &metaCopy
		if metaCopy.IconUploadID != "" {
			if overlays == nil {
				return nil, apperr.Validation("ARTIFACT_RESOLVE_FAILED", "upload store unavailable for windows installer icon").WithField("targetConfig.windows.installerMetadata.iconUploadId")
			}
			upload, err := overlays.ReadUpload(metaCopy.IconUploadID)
			if err != nil {
				return nil, apperr.Wrap(err, apperr.KindValidation, "ARTIFACT_RESOLVE_FAILED", fmt.Sprintf("windows installer icon upload not found: %s", metaCopy.IconUploadID)).WithField("targetConfig.windows.installerMetadata.iconUploadId")
			}
			if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(upload.FileName)), ".ico") {
				return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", "windows installer icon upload must be a .ico file").WithField("targetConfig.windows.installerMetadata.iconUploadId")
			}
			if upload.Size > maxWindowsIconBytes {
				return nil, apperr.Validation("VALIDATION_INVALID_REQUEST", "windows installer icon exceeds 4 MiB limit").WithField("targetConfig.windows.installerMetadata.iconUploadId")
			}
			if strings.TrimSpace(upload.SHA256) == "" || strings.TrimSpace(upload.URI) == "" {
				return nil, apperr.Validation("ARTIFACT_RESOLVE_FAILED", "windows installer icon upload lacks sha256 or uri").WithField("targetConfig.windows.installerMetadata.iconUploadId")
			}
			locked.IconURI = upload.URI
			locked.IconSHA256 = upload.SHA256
		}
	}
	return locked, nil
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
	// Studio sends both fields. Only the stored upload can supply the locked URI and digest.
	if source.Kind == "manual-upload" && source.UploadID != "" && uploads != nil {
		uri = ""
	}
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
				source.URI = record.URI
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
	if strings.TrimSpace(component.TargetPath) != "" && !manifest.ValidComponentTargetPath(component.TargetPath) {
		return domain.ResolvedComponent{}, apperr.Validation("COMPONENT_TARGET_PATH_INVALID", fmt.Sprintf("component %s targetPath %q is invalid or reserved", component.ID, component.TargetPath)).
			WithField("components.targetPath").
			WithParam("componentId", component.ID)
	}
	if component.Extract && (source.Kind == "oci-image" || source.Kind == "gitlab-container-image") {
		return domain.ResolvedComponent{}, apperr.Validation("COMPONENT_EXTRACT_UNSUPPORTED", fmt.Sprintf("component %s container image source does not support extract", component.ID)).
			WithField("components.extract").
			WithParam("componentId", component.ID)
	}
	return domain.ResolvedComponent{
		ID:             component.ID,
		Type:           component.Type,
		Version:        version,
		Source:         source,
		URI:            uri,
		SHA256:         sha256,
		Required:       component.Required,
		TargetPath:     strings.TrimSpace(component.TargetPath),
		Extract:        component.Extract,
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

func resolveConfigFiles(
	product domain.Product,
	request domain.BuildRequest,
	config map[string]any,
	diskTemplates map[string]string,
	overlays OverlayReader,
) ([]domain.ResolvedConfigFile, error) {
	if len(request.ConfigFileOverrides) > maxBuildConfigFileOverrides {
		return nil, apperr.Validation("CONFIG_FILE_OVERRIDES_TOO_MANY", fmt.Sprintf("at most %d build configFileOverrides are allowed", maxBuildConfigFileOverrides)).
			WithField("configFileOverrides")
	}

	type candidate struct {
		path            string
		content         string
		sourceScope     string
		sourceScopeName string
		renderTemplate  bool
	}
	merged := map[string]candidate{}

	// Layer 0: disk templates fallback from targetConfig.<target>.templates
	for outFile, content := range diskTemplates {
		merged[outFile] = candidate{
			path:           outFile,
			content:        content,
			sourceScope:    "disk",
			renderTemplate: true,
		}
	}

	// Layers 1-3: managed product config files (default -> profile -> customer)
	if reader, ok := overlays.(ProductConfigFileReader); ok {
		managed, err := reader.ListProductConfigFiles(product.ID)
		if err != nil {
			return nil, err
		}
		applyScope := func(scope string, scopeName string) error {
			for _, item := range managed {
				if item.Scope != scope || item.ScopeName != scopeName {
					continue
				}
				if err := manifest.ValidateConfigFileContent(item.Path, item.Content); err != nil {
					return err
				}
				merged[item.Path] = candidate{
					path:            item.Path,
					content:         item.Content,
					sourceScope:     scope,
					sourceScopeName: scopeName,
					renderTemplate:  item.RenderTemplate,
				}
			}
			return nil
		}
		if err := applyScope(domain.ConfigFileScopeDefault, ""); err != nil {
			return nil, err
		}
		if strings.TrimSpace(request.Profile) != "" {
			if err := applyScope(domain.ConfigFileScopeProfile, strings.TrimSpace(request.Profile)); err != nil {
				return nil, err
			}
		}
		if strings.TrimSpace(request.Customer) != "" {
			if err := applyScope(domain.ConfigFileScopeCustomer, strings.TrimSpace(request.Customer)); err != nil {
				return nil, err
			}
		}
	}

	// Layer 4: one-shot build configFileOverrides
	overridePaths := make([]string, 0, len(request.ConfigFileOverrides))
	for p := range request.ConfigFileOverrides {
		overridePaths = append(overridePaths, p)
	}
	sort.Strings(overridePaths)
	for _, p := range overridePaths {
		content := request.ConfigFileOverrides[p]
		if err := manifest.ValidateConfigFileContent(p, content); err != nil {
			return nil, err
		}
		renderTpl := true
		if prev, ok := merged[p]; ok {
			renderTpl = prev.renderTemplate
		}
		merged[p] = candidate{
			path:            p,
			content:         content,
			sourceScope:     domain.ConfigFileScopeBuild,
			sourceScopeName: "build",
			renderTemplate:  renderTpl,
		}
	}

	if len(merged) == 0 {
		return nil, nil
	}

	renderContext := cloneAnyMap(config)
	renderContext["version"] = request.Version
	renderContext["profile"] = request.Profile
	renderContext["customer"] = request.Customer
	renderContext["target"] = request.Target
	renderContext["productId"] = product.ID

	paths := make([]string, 0, len(merged))
	for p := range merged {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	result := make([]domain.ResolvedConfigFile, 0, len(paths))
	for _, p := range paths {
		item := merged[p]
		rendered := item.content
		if item.renderTemplate {
			rendered = renderTemplateText(item.content, renderContext)
		}
		sum := sha256.Sum256([]byte(rendered))
		result = append(result, domain.ResolvedConfigFile{
			Path:            item.path,
			Content:         rendered,
			SHA256:          hex.EncodeToString(sum[:]),
			SourceScope:     item.sourceScope,
			SourceScopeName: item.sourceScopeName,
			RenderTemplate:  item.renderTemplate,
		})
	}
	return result, nil
}

func renderTemplateText(template string, values map[string]any) string {
	return templatePlaceholderPattern.ReplaceAllStringFunc(template, func(match string) string {
		sub := templatePlaceholderPattern.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		if resolved, ok := lookupPath(values, strings.Split(sub[1], ".")); ok {
			return fmt.Sprint(resolved)
		}
		return match
	})
}

func lookupPath(values map[string]any, parts []string) (any, bool) {
	var current any = values
	for _, part := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[part]
		if !exists || next == nil {
			return nil, false
		}
		current = next
	}
	switch current.(type) {
	case map[string]any, []any:
		return nil, false
	default:
		return current, true
	}
}

func checkComponentConfigPathCollisions(components []domain.ResolvedComponent, configFiles []domain.ResolvedConfigFile) error {
	if len(components) == 0 || len(configFiles) == 0 {
		return nil
	}
	cfgPaths := make(map[string]bool, len(configFiles))
	for _, cf := range configFiles {
		cfgPaths[strings.ToLower(cf.Path)] = true
	}
	for _, comp := range components {
		tp := strings.TrimSpace(comp.TargetPath)
		if tp == "" || strings.HasSuffix(tp, "/") || comp.Extract {
			continue
		}
		if cfgPaths[strings.ToLower(tp)] {
			return apperr.Validation("COMPONENT_TARGET_PATH_CONFLICT", fmt.Sprintf("component %s targetPath %q collides with config file path", comp.ID, tp)).
				WithField("components.targetPath").
				WithParam("componentId", comp.ID)
		}
	}
	return nil
}
