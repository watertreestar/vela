package manifest

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateProductAcceptsFirstClassGitLabPackage(t *testing.T) {
	raw := json.RawMessage(`{
  "id":"lsap",
  "name":"LSAP",
  "targets":["linux"],
  "targetConfig":{"linux":{"installDir":"/opt/lsap","packageName":"lsap"}},
  "profiles":["qa"],
  "versions":["1.0.0"],
  "components":[{
    "id":"engine",
    "type":"archive",
    "version":"2.3.1",
    "required":true,
    "source":{"kind":"gitlab-package","providerId":"corp-gitlab","project":"42","packageName":"engine","packageVersion":"{{version}}","file":"engine.tar.gz"}
  }],
  "config":{}
}`)
	product, errors := ValidateProduct(raw)
	if len(errors) != 0 {
		t.Fatalf("expected valid GitLab package source, got %#v", errors)
	}
	if product.Components[0].Version != "2.3.1" {
		t.Fatalf("component version not decoded: %#v", product.Components[0])
	}
}

func TestValidateProductRejectsIncompleteOrWildcardGitLabPackage(t *testing.T) {
	raw := json.RawMessage(`{
  "id":"lsap",
  "name":"LSAP",
  "targets":["linux"],
  "targetConfig":{"linux":{"installDir":"/opt/lsap","packageName":"lsap"}},
  "profiles":["qa"],
  "versions":["1.0.0"],
  "components":[{"id":"engine","type":"archive","required":true,"source":{"kind":"gitlab-package","project":"","packageName":"","file":"*.tar.gz"}}],
  "config":{}
}`)
	_, errors := ValidateProduct(raw)
	if len(errors) != 3 {
		t.Fatalf("expected project, package and exact-file errors, got %#v", errors)
	}
}

func TestValidateProductAcceptsExactGitLabJobArtifact(t *testing.T) {
	raw := json.RawMessage(`{
  "id":"lsap",
  "name":"LSAP",
  "targets":["linux"],
  "targetConfig":{"linux":{"installDir":"/opt/lsap","packageName":"lsap"}},
  "profiles":["qa"],
  "versions":["1.0.0"],
  "components":[{
    "id":"engine",
    "type":"archive",
    "version":"2.3.1",
    "required":true,
    "source":{"kind":"gitlab-job-artifact","providerId":"corp-gitlab","project":"42","ref":"main","commitSha":"abc123","pipelineId":101,"jobId":201,"artifactPath":"dist/engine.tar.gz"}
  }],
  "config":{}
}`)
	_, errors := ValidateProduct(raw)
	if len(errors) != 0 {
		t.Fatalf("expected valid GitLab job artifact source, got %#v", errors)
	}
}

func TestValidateProductRejectsIncompleteOrWildcardGitLabJobArtifact(t *testing.T) {
	raw := json.RawMessage(`{
  "id":"lsap",
  "name":"LSAP",
  "targets":["linux"],
  "targetConfig":{"linux":{"installDir":"/opt/lsap","packageName":"lsap"}},
  "profiles":["qa"],
  "versions":["1.0.0"],
  "components":[{"id":"engine","type":"archive","required":true,"source":{"kind":"gitlab-job-artifact","project":"","commitSha":"","pipelineId":0,"jobId":0,"artifactPath":"dist/*.zip"}}],
  "config":{}
}`)
	_, errors := ValidateProduct(raw)
	if len(errors) != 5 {
		t.Fatalf("expected project, commit, pipeline, job and exact-path errors, got %#v", errors)
	}
}

func TestValidateProductAcceptsGitLabContainerImageSource(t *testing.T) {
	raw := json.RawMessage(`{
  "id":"image-product","name":"Image Product","targets":["linux"],
  "targetConfig":{"linux":{"installDir":"/opt/image-product","packageName":"image-product"}},
  "profiles":["qa"],"versions":["1.0.0"],"config":{},
  "components":[{"id":"api-image","type":"docker-image","required":true,
    "source":{"kind":"gitlab-container-image","providerId":"corp-gitlab","project":"42","registryRepositoryId":7,"imageRepository":"registry.example/platform/api","tag":"stable","platform":"linux/amd64","deliveryMode":"offline"}
  }],
  "workloads":[{"id":"api","runtime":"docker","component":"api-image","docker":{"image":"registry.example/platform/api:stable"}}]
}`)
	product, errors := ValidateProduct(raw)
	if len(errors) != 0 || product.Components[0].Source.RegistryRepositoryID != 7 {
		t.Fatalf("unexpected validation result: %#v %#v", product, errors)
	}
}

func TestValidateProductRejectsMutableOrIncompleteGitLabContainerImageSource(t *testing.T) {
	raw := json.RawMessage(`{
  "id":"image-product","name":"Image Product","targets":["linux"],
  "targetConfig":{"linux":{"installDir":"/opt/image-product","packageName":"image-product"}},
  "profiles":["qa"],"versions":["1.0.0"],"config":{},
  "components":[{"id":"api-image","type":"docker-image","required":true,
    "source":{"kind":"gitlab-container-image","project":"","registryRepositoryId":0,"imageRepository":"","platform":"linux/s390x","deliveryMode":"cache"}
  }]
}`)
	_, errors := ValidateProduct(raw)
	joined := strings.Join(errors, "\n")
	for _, expected := range []string{"需要 project", "registryRepositoryId", "imageRepository", "tag 或 digest", "platform", "deliveryMode"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("missing validation error %q in %s", expected, joined)
		}
	}
}

func TestValidateProductAcceptsManagedSourceReference(t *testing.T) {
	raw := json.RawMessage(`{
  "id":"portable-product","name":"Portable Product","targets":["linux"],
  "targetConfig":{"linux":{"installDir":"/opt/portable","packageName":"portable"}},
  "profiles":["qa"],"versions":["1.0.0"],"config":{},
  "components":[{"id":"engine","type":"archive","required":true,"source":{"kind":"managed","sourceRef":"portable.engine"}}]
}`)
	product, errors := ValidateProduct(raw)
	if len(errors) != 0 || product.Components[0].Source.SourceRef != "portable.engine" {
		t.Fatalf("unexpected managed source validation result: %#v %#v", product, errors)
	}

	raw = json.RawMessage(strings.Replace(string(raw), `"sourceRef":"portable.engine"`, `"sourceRef":""`, 1))
	_, errors = ValidateProduct(raw)
	if len(errors) != 1 || !strings.Contains(errors[0], "sourceRef") {
		t.Fatalf("expected missing sourceRef validation error, got %#v", errors)
	}
}

func TestTemplatePathsRejectTraversalAndReservedContexts(t *testing.T) {
	for _, name := range []string{"../setup.iss", "/setup.iss", "C:\\setup.iss", "release-docs/info.json", "components/file", "build-lock.json", "a//b", "a/%2e%2e/b", "a/../b"} {
		if ValidTemplatePath(name) {
			t.Errorf("accepted unsafe path %q", name)
		}
	}
	for _, name := range []string{"setup.iss", "linux/compose.template.yml", "config/runtime.json"} {
		if !ValidTemplatePath(name) {
			t.Errorf("rejected safe path %q", name)
		}
	}
}

func TestValidateProductRejectsComponentTargetsOutsideProduct(t *testing.T) {
	raw := json.RawMessage(`{"id":"p","name":"P","targets":["linux"],"targetConfig":{"linux":{"installDir":"/opt/p","packageName":"p"}},"profiles":["qa"],"versions":["1"],"config":{},"components":[{"id":"c","type":"archive","targets":["windows","windows"],"source":{"kind":"fixed-url","url":"https://example.test/c"}}]}`)
	_, errors := ValidateProduct(raw)
	if !strings.Contains(strings.Join(errors, " "), "targets") {
		t.Fatalf("expected component target error, got %#v", errors)
	}
}
