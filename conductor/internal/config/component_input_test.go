package config

import "testing"

func TestLoadIndependentComponentInputS3(t *testing.T) {
	t.Setenv("COMPONENT_INPUT_S3_ENDPOINT", "https://input.example.test")
	t.Setenv("COMPONENT_INPUT_S3_BUCKET", "components")
	t.Setenv("COMPONENT_INPUT_S3_REGION", "input-region")
	t.Setenv("COMPONENT_INPUT_S3_ACCESS_KEY_SECRET_REF", "secret:input-access")
	t.Setenv("COMPONENT_INPUT_S3_SECRET_KEY_SECRET_REF", "secret:input-key")
	t.Setenv("COMPONENT_INPUT_S3_FORCE_PATH_STYLE", "true")
	t.Setenv("S3_ENDPOINT", "https://output.example.test")
	cfg := Load()
	if cfg.ComponentInputS3.Endpoint == cfg.S3Endpoint || cfg.ComponentInputS3.Bucket != "components" || !cfg.ComponentInputS3.UseSSL || !cfg.ComponentInputS3.ForcePathStyle || cfg.ComponentInputS3.AccessKeySecretRef != "secret:input-access" {
		t.Fatalf("independent input not loaded: %#v", cfg.ComponentInputS3)
	}
}
