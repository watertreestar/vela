package manifest

import (
	"encoding/json"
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
