package manifest

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

var sourceKinds = map[string]bool{
	"managed":                true,
	"component-version":      true,
	"artifact-repository":    true,
	"gitlab-package":         true,
	"gitlab-job-artifact":    true,
	"gitlab-container-image": true,
	"oci-image":              true,
	"manual-upload":          true,
	"fixed-url":              true,
	"previous-build":         true,
}

func ValidateProduct(raw json.RawMessage) (domain.Product, []string) {
	var product domain.Product
	if err := json.Unmarshal(raw, &product); err != nil {
		return domain.Product{}, []string{"JSON 解析失败：" + err.Error()}
	}

	errors := []string{}
	requiredString(&errors, "id", product.ID)
	requiredString(&errors, "name", product.Name)
	if len(product.Targets) == 0 {
		errors = append(errors, "targets 必须至少包含 linux 或 windows")
	}
	seenTargets := map[string]bool{}
	for _, target := range product.Targets {
		if target != "linux" && target != "windows" {
			errors = append(errors, fmt.Sprintf("targets 包含不支持的目标：%s", target))
			continue
		}
		seenTargets[target] = true
		if product.TargetConfig == nil {
			errors = append(errors, fmt.Sprintf("targetConfig.%s 缺失", target))
			continue
		}
		config, ok := product.TargetConfig[target]
		if !ok {
			errors = append(errors, fmt.Sprintf("targetConfig.%s 缺失", target))
			continue
		}
		if strings.TrimSpace(config.InstallDir) == "" {
			errors = append(errors, fmt.Sprintf("targetConfig.%s.installDir 缺失", target))
		}
		if strings.TrimSpace(config.PackageName) == "" {
			errors = append(errors, fmt.Sprintf("targetConfig.%s.packageName 缺失", target))
		}
		for output, source := range config.Templates {
			if !ValidTemplatePath(output) || !ValidTemplatePath(source) {
				errors = append(errors, fmt.Sprintf("targetConfig.%s.templates 必须使用安全相对路径", target))
			}
		}
		validateTargetExtensions(&errors, target, config)
	}
	if len(product.Profiles) == 0 {
		errors = append(errors, "profiles 必须至少包含一个配置面")
	}
	if len(product.Versions) == 0 {
		errors = append(errors, "versions 必须至少包含一个版本")
	}
	if len(product.Components) == 0 && len(product.Artifacts) == 0 {
		errors = append(errors, "components 或 artifacts 必须至少定义一个组件来源")
	}
	componentIDs := map[string]bool{}
	exactTargetPaths := map[string]string{}
	for index, component := range product.Components {
		prefix := fmt.Sprintf("components[%d]", index)
		if strings.TrimSpace(component.ID) == "" {
			errors = append(errors, prefix+" 缺少 id")
		} else if componentIDs[component.ID] {
			errors = append(errors, prefix+" id 重复："+component.ID)
		} else {
			componentIDs[component.ID] = true
		}
		if strings.TrimSpace(component.Type) == "" {
			errors = append(errors, prefix+" 缺少 type")
		}
		componentTargets := map[string]bool{}
		for _, target := range component.Targets {
			if !seenTargets[target] || componentTargets[target] {
				errors = append(errors, prefix+" targets 必须是产品目标平台的非重复子集")
			}
			componentTargets[target] = true
		}
		if strings.TrimSpace(component.TargetPath) != "" {
			if !ValidComponentTargetPath(component.TargetPath) {
				errors = append(errors, prefix+" targetPath 必须为非保留的安全相对路径")
			} else if !strings.HasSuffix(component.TargetPath, "/") && !component.Extract {
				normalized := strings.ToLower(strings.TrimSpace(component.TargetPath))
				if prev, exists := exactTargetPaths[normalized]; exists {
					errors = append(errors, fmt.Sprintf("%s targetPath 与组件 %s 冲突：%s", prefix, prev, component.TargetPath))
				} else {
					exactTargetPaths[normalized] = component.ID
				}
			}
		}
		if component.Extract && (component.Source.Kind == "oci-image" || component.Source.Kind == "gitlab-container-image") {
			errors = append(errors, prefix+" 容器镜像来源不支持自动解压（extract）")
		}
		validateSource(&errors, prefix+".source", component.Source)
	}
	for index, workload := range product.Workloads {
		prefix := fmt.Sprintf("workloads[%d]", index)
		if strings.TrimSpace(workload.ID) == "" {
			errors = append(errors, prefix+" 缺少 id")
		}
		if workload.Runtime != "docker" && workload.Runtime != "systemd" {
			errors = append(errors, prefix+" runtime 必须是 docker 或 systemd")
		}
		if workload.Component != "" && len(componentIDs) > 0 && !componentIDs[workload.Component] {
			errors = append(errors, prefix+" 引用了未知组件："+workload.Component)
		}
		if workload.Runtime == "systemd" && workload.Systemd == nil {
			errors = append(errors, prefix+" systemd runtime 需要 systemd 配置")
		}
	}
	if product.Config == nil {
		errors = append(errors, "config 必须是对象")
	}
	_ = seenTargets
	return product, errors
}

func validateSource(errors *[]string, path string, source domain.ComponentSource) {
	if strings.TrimSpace(source.Kind) == "" {
		*errors = append(*errors, path+" 缺少 kind")
		return
	}
	if !sourceKinds[source.Kind] {
		*errors = append(*errors, path+" kind 不支持："+source.Kind)
		return
	}
	switch source.Kind {
	case "component-version":
		if strings.TrimSpace(source.SourceRef) == "" {
			*errors = append(*errors, path+" component-version 需要 sourceRef")
		}
		if source.URI != "" || source.URL != "" {
			*errors = append(*errors, path+" component-version 不接受直接 URI")
		}
	case "managed":
		if strings.TrimSpace(source.SourceRef) == "" {
			*errors = append(*errors, path+" managed 需要 sourceRef")
		}
	case "artifact-repository":
		if strings.TrimSpace(source.Path) == "" {
			*errors = append(*errors, path+" artifact-repository 需要 path")
		}
	case "gitlab-package":
		if strings.TrimSpace(source.Project) == "" {
			*errors = append(*errors, path+" gitlab-package 需要 project")
		}
		if strings.TrimSpace(source.PackageName) == "" {
			*errors = append(*errors, path+" gitlab-package 需要 packageName")
		}
		if strings.TrimSpace(source.File) == "" {
			*errors = append(*errors, path+" gitlab-package 需要 file")
		}
		if strings.ContainsAny(source.File, "*?[") {
			*errors = append(*errors, path+" gitlab-package file 必须是精确路径")
		}
	case "gitlab-job-artifact":
		if strings.TrimSpace(source.Project) == "" {
			*errors = append(*errors, path+" gitlab-job-artifact 需要 project")
		}
		if strings.TrimSpace(source.CommitSHA) == "" {
			*errors = append(*errors, path+" gitlab-job-artifact 需要 commitSha")
		}
		if source.PipelineID <= 0 {
			*errors = append(*errors, path+" gitlab-job-artifact 需要 pipelineId")
		}
		if source.JobID <= 0 {
			*errors = append(*errors, path+" gitlab-job-artifact 需要 jobId")
		}
		if strings.TrimSpace(source.ArtifactPath) == "" {
			*errors = append(*errors, path+" gitlab-job-artifact 需要 artifactPath")
		}
		if strings.ContainsAny(source.ArtifactPath, "*?[") {
			*errors = append(*errors, path+" gitlab-job-artifact artifactPath 必须是精确路径")
		}
	case "oci-image":
		if strings.TrimSpace(source.ProviderID) == "" || strings.TrimSpace(source.ImageRepository) == "" {
			*errors = append(*errors, path+" oci-image 需要 providerId 和 imageRepository")
		}
		if source.URI != "" || source.URL != "" {
			*errors = append(*errors, path+" oci-image 不接受直接 URI")
		}
		if source.Tag == "" && source.Digest == "" {
			*errors = append(*errors, path+" oci-image 需要 tag 或 digest")
		}
		if source.Digest != "" && !ociDigestPattern.MatchString(source.Digest) {
			*errors = append(*errors, path+" oci-image digest 必须为小写 SHA256")
		}
		if source.Platform != "linux/amd64" && source.Platform != "linux/arm64" {
			*errors = append(*errors, path+" oci-image platform 必须是 linux/amd64 或 linux/arm64")
		}
		if source.DeliveryMode != "reference" && source.DeliveryMode != "tarball" {
			*errors = append(*errors, path+" oci-image deliveryMode 必须是 reference 或 tarball")
		}
	case "gitlab-container-image":
		if strings.TrimSpace(source.Project) == "" {
			*errors = append(*errors, path+" gitlab-container-image 需要 project")
		}
		if source.RegistryRepositoryID <= 0 {
			*errors = append(*errors, path+" gitlab-container-image 需要 registryRepositoryId")
		}
		if strings.TrimSpace(source.ImageRepository) == "" {
			*errors = append(*errors, path+" gitlab-container-image 需要 imageRepository")
		}
		if strings.TrimSpace(source.Tag) == "" && strings.TrimSpace(source.Digest) == "" {
			*errors = append(*errors, path+" gitlab-container-image 需要 tag 或 digest")
		}
		if source.Platform != "linux/amd64" && source.Platform != "linux/arm64" {
			*errors = append(*errors, path+" gitlab-container-image platform 必须是 linux/amd64 或 linux/arm64")
		}
		if source.DeliveryMode != "online" && source.DeliveryMode != "offline" {
			*errors = append(*errors, path+" gitlab-container-image deliveryMode 必须是 online 或 offline")
		}
	case "fixed-url":
		if strings.TrimSpace(source.URL) == "" {
			*errors = append(*errors, path+" fixed-url 需要 url")
		}
	case "previous-build":
		if strings.TrimSpace(source.URI) == "" {
			*errors = append(*errors, path+" previous-build 需要 uri")
		}
	}
}

func requiredString(errors *[]string, key string, value string) {
	if strings.TrimSpace(value) == "" {
		*errors = append(*errors, "缺少必填字段 "+key)
	}
}

func ValidTemplatePath(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\:%?*<>|") || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		base := strings.ToLower(strings.SplitN(part, ".", 2)[0])
		if base == "con" || base == "prn" || base == "aux" || base == "nul" ||
			(len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '1' && base[3] <= '9') {
			return false
		}
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	for _, prefix := range []string{"release-docs", "components", "rendered"} {
		lower := strings.ToLower(name)
		if lower == prefix || strings.HasPrefix(lower, prefix+"/") {
			return false
		}
	}
	lower := strings.ToLower(name)
	return lower != "build-lock.json" && lower != "build-info.json" && lower != "final-config.json"
}

var (
	ociDigestPattern          = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	configFileScopeNameRegexp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	privateKeyPattern         = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
)

const MaxConfigFileBytes = 1 << 20

func isReservedSystemPath(lower string) bool {
	if lower == "build-lock.json" ||
		lower == "build-info.json" ||
		lower == "final-config.json" ||
		lower == "lsapctl" ||
		lower == "lsapctl.exe" ||
		lower == "lsapctl-src" ||
		strings.HasPrefix(lower, "lsapctl-src/") ||
		lower == "release-docs" ||
		strings.HasPrefix(lower, "release-docs/") ||
		lower == "rendered/install-config.json" ||
		lower == "rendered/build-lock.json" ||
		lower == "rendered/workloads.json" ||
		lower == "rendered/components.json" ||
		lower == "rendered/config-files.json" ||
		lower == "rendered/release.env" ||
		lower == "rendered/lsapctl-runtime.json" ||
		lower == "rendered/linux_package_packager.py" ||
		strings.HasPrefix(lower, "rendered/runner-cache-") {
		return true
	}
	return false
}

func validPathSegments(path string) bool {
	if path == "" || len(path) > 240 || strings.ContainsAny(path, "\\:%?*<>|") || strings.ContainsFunc(path, unicode.IsControl) {
		return false
	}
	if !fs.ValidPath(path) {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		base := strings.ToLower(strings.SplitN(part, ".", 2)[0])
		if base == "con" || base == "prn" || base == "aux" || base == "nul" ||
			(len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '1' && base[3] <= '9') {
			return false
		}
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

// ValidConfigFilePath validates relative package paths for online-managed config files.
func ValidConfigFilePath(name string) bool {
	if strings.TrimSpace(name) != name || strings.HasSuffix(name, "/") {
		return false
	}
	if !validPathSegments(name) {
		return false
	}
	lower := strings.ToLower(name)
	if isReservedSystemPath(lower) {
		return false
	}
	if lower == "components" || strings.HasPrefix(lower, "components/") || lower == "rendered" || strings.HasPrefix(lower, "rendered/") {
		return false
	}
	return true
}

// ValidComponentTargetPath validates relative package paths for component placement (file or trailing-slash directory).
func ValidComponentTargetPath(name string) bool {
	if strings.TrimSpace(name) != name || name == "" {
		return false
	}
	trimmed := strings.TrimSuffix(name, "/")
	if !validPathSegments(trimmed) {
		return false
	}
	lower := strings.ToLower(trimmed)
	if isReservedSystemPath(lower) {
		return false
	}
	if lower == "rendered" || strings.HasPrefix(lower, "rendered/") {
		return false
	}
	return true
}

func ContainsPlaintextPrivateKey(content string) bool {
	return privateKeyPattern.MatchString(content)
}

func ValidateConfigFileScope(scope string, scopeName string) error {
	switch scope {
	case domain.ConfigFileScopeDefault:
		if strings.TrimSpace(scopeName) != "" {
			return apperr.Validation("CONFIG_FILE_SCOPE_INVALID", "default scope must not specify scopeName").WithField("scopeName")
		}
		return nil
	case domain.ConfigFileScopeProfile, domain.ConfigFileScopeCustomer:
		if !configFileScopeNameRegexp.MatchString(scopeName) {
			return apperr.Validation("CONFIG_FILE_SCOPE_INVALID", "scopeName must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$").WithField("scopeName")
		}
		return nil
	default:
		return apperr.Validation("CONFIG_FILE_SCOPE_INVALID", "scope must be default, profile, or customer").WithField("scope")
	}
}

func ValidateConfigFileContent(path string, content string) error {
	if !ValidConfigFilePath(path) {
		return apperr.Validation("CONFIG_FILE_PATH_INVALID", fmt.Sprintf("config file path %q is invalid or reserved", path)).WithField("path")
	}
	if !utf8.ValidString(content) {
		return apperr.Validation("CONFIG_FILE_NOT_UTF8", "config file content must be valid UTF-8 text").WithField("content")
	}
	if len(content) > MaxConfigFileBytes {
		return apperr.Validation("CONFIG_FILE_TOO_LARGE", "config file content exceeds 1 MiB limit").WithField("content")
	}
	if ContainsPlaintextPrivateKey(content) {
		return apperr.Validation("CONFIG_FILE_PLAINTEXT_SECRET_FORBIDDEN", "plaintext private key is forbidden in config files; use secret:<name> references instead").WithField("content")
	}
	return nil
}

// ValidPreservePath validates a Linux installDir-relative path preserved during lsapctl install.
func ValidPreservePath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "\\") || strings.Contains(trimmed, "\\") {
		return false
	}
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" || !ValidTemplatePath(trimmed) {
		return false
	}
	lower := strings.ToLower(trimmed)
	if isReservedSystemPath(lower) || lower == "rendered" || strings.HasPrefix(lower, "rendered/") {
		return false
	}
	return true
}

func validateTargetExtensions(errors *[]string, target string, cfg domain.TargetConfig) {
	if len(cfg.PreservePaths) > 0 {
		seen := map[string]bool{}
		for idx, item := range cfg.PreservePaths {
			if !ValidPreservePath(item) {
				*errors = append(*errors, fmt.Sprintf("targetConfig.%s.preservePaths[%d] 必须为非保留的安全相对路径", target, idx))
				continue
			}
			key := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(item), "/"))
			if seen[key] {
				*errors = append(*errors, fmt.Sprintf("targetConfig.%s.preservePaths 包含重复路径：%s", target, item))
			}
			seen[key] = true
		}
	}
	if target == "windows" {
		if rawEngine, ok := cfg.Config["installer"]; ok && rawEngine != nil {
			engineStr, okStr := rawEngine.(string)
			if !okStr {
				*errors = append(*errors, "targetConfig.windows.config.installer 必须是字符串（inno 或 nsis）")
			} else {
				norm := strings.ToLower(strings.TrimSpace(engineStr))
				if norm != "" && norm != "inno" && norm != "nsis" {
					*errors = append(*errors, fmt.Sprintf("targetConfig.windows.config.installer 不支持：%s（仅支持 inno 或 nsis）", engineStr))
				}
			}
		}
	}
	if cfg.InstallerMetadata != nil {
		if target != "windows" {
			*errors = append(*errors, fmt.Sprintf("targetConfig.%s.installerMetadata 仅适用于 windows 目标", target))
			return
		}
		meta := cfg.InstallerMetadata
		checkText := func(field, val string) {
			if val == "" {
				return
			}
			if len(val) > 256 || strings.ContainsAny(val, "\r\n\x00") {
				*errors = append(*errors, fmt.Sprintf("targetConfig.windows.installerMetadata.%s 不能包含换行符且长度不超过 256", field))
			}
		}
		checkText("appName", meta.AppName)
		checkText("appId", meta.AppID)
		checkText("publisher", meta.Publisher)
		checkText("description", meta.Description)
		checkText("copyright", meta.Copyright)
		checkText("language", meta.Language)
		checkURL := func(field, val string) {
			if strings.TrimSpace(val) == "" {
				return
			}
			if len(val) > 512 || strings.ContainsAny(val, "\r\n\x00\"") {
				*errors = append(*errors, fmt.Sprintf("targetConfig.windows.installerMetadata.%s 包含非法字符", field))
				return
			}
			lower := strings.ToLower(strings.TrimSpace(val))
			if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
				*errors = append(*errors, fmt.Sprintf("targetConfig.windows.installerMetadata.%s 必须以 http:// 或 https:// 开头", field))
			}
		}
		checkURL("publisherUrl", meta.PublisherURL)
		checkURL("supportUrl", meta.SupportURL)
		if strings.TrimSpace(meta.IconPath) != "" {
			if !ValidTemplatePath(meta.IconPath) || !strings.HasSuffix(strings.ToLower(strings.TrimSpace(meta.IconPath)), ".ico") {
				*errors = append(*errors, "targetConfig.windows.installerMetadata.iconPath 必须为 .ico 结尾的安全相对路径")
			}
		}
		if strings.TrimSpace(meta.IconUploadID) != "" {
			if !configFileScopeNameRegexp.MatchString(strings.TrimSpace(meta.IconUploadID)) {
				*errors = append(*errors, "targetConfig.windows.installerMetadata.iconUploadId 格式无效")
			}
		}
		if strings.TrimSpace(meta.LicenseFile) != "" {
			if !ValidTemplatePath(meta.LicenseFile) {
				*errors = append(*errors, "targetConfig.windows.installerMetadata.licenseFile 必须为安全相对路径")
			}
		}
	}
}
