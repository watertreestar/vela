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

func TestLoadAstrumOutputDoesNotChangeInputBootstrap(t *testing.T) {
	t.Setenv("ARTIFACT_STORE", "astrum")
	t.Setenv("ASTRUM_ENDPOINT", "https://output.example.test")
	t.Setenv("ASTRUM_REPOSITORY", "final-packages")
	t.Setenv("ASTRUM_AUTH_MODE", "bearer")
	t.Setenv("ASTRUM_SECRET_REF", "secret:output-token")
	t.Setenv("ARTIFACT_ALLOWED_PREFIX", "releases")
	t.Setenv("COMPONENT_INPUT_S3_ENDPOINT", "https://input.example.test")
	t.Setenv("COMPONENT_INPUT_S3_ACCESS_KEY_SECRET_REF", "secret:input-access")
	cfg := Load()
	if cfg.ArtifactStore != "astrum" || cfg.Astrum.Endpoint != "https://output.example.test" || cfg.Astrum.Repository != "final-packages" || cfg.Astrum.AuthMode != "bearer" || cfg.Astrum.SecretRef != "secret:output-token" || cfg.ArtifactAllowedPrefix != "releases" {
		t.Fatalf("Astrum bootstrap not loaded: %+v", cfg.Astrum)
	}
	if cfg.ComponentInputS3.Endpoint != "https://input.example.test" || cfg.ComponentInputS3.AccessKeySecretRef != "secret:input-access" {
		t.Fatal("Astrum output altered independent S3 input")
	}
}
