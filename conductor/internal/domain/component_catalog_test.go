package domain

import (
	"strings"
	"testing"
)

func TestComponentOutputManifestValidation(t *testing.T) {
	valid := ComponentOutputManifest{SchemaVersion: ComponentOutputManifestV1, RequestID: "request-1", GitLab: GitLabOutputClaim{ProjectID: 1, PipelineID: 2, JobID: 3, Commit: strings.Repeat("a", 40)}, Outputs: []ComponentOutput{{ComponentID: "engine", Version: "1.0", Platform: "linux-amd64", ObjectKey: "requests/r1/engine.tar", SHA256: strings.Repeat("b", 64), Size: 10}}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"../escape", "/absolute", "a/../b", "a/*.tar", "a\\b", "."} {
		copy := valid
		copy.Outputs = append([]ComponentOutput{}, valid.Outputs...)
		copy.Outputs[0].ObjectKey = key
		if err := copy.Validate(); err == nil {
			t.Fatalf("accepted %q", key)
		}
	}
	duplicate := valid
	duplicate.Outputs = append(append([]ComponentOutput{}, valid.Outputs...), valid.Outputs[0])
	if err := duplicate.Validate(); err == nil {
		t.Fatal("duplicate identity accepted")
	}
	valid.GitLab.Commit = "main"
	if err := valid.Validate(); err == nil {
		t.Fatal("moving ref accepted")
	}
}
