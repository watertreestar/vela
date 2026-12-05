package manifest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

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

var ociDigestPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
