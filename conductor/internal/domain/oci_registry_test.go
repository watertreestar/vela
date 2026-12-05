package domain

import "testing"

func validOCIProvider() OCIRegistryProvider {
	return OCIRegistryProvider{ID: "registry", Name: "Registry", Driver: "registry-v2", Endpoint: "https://registry.example.test", AuthMode: "basic", Username: "robot", SecretRef: "secret:registry", AllowedRepositories: []string{"team/*"}, Enabled: true}
}

func TestOCIProviderValidationAndAllowlist(t *testing.T) {
	provider := validOCIProvider()
	if _, err := provider.Normalize(); err != nil {
		t.Fatal(err)
	}
	for _, repository := range []string{"team/image", "team/nested/image"} {
		if !provider.AllowsRepository(repository) {
			t.Errorf("rejected allowed repository %s", repository)
		}
	}
	for _, repository := range []string{"team", "team-other/image", "other/image", "team/../other", "team/%2e/image", "team/image?secret=x"} {
		if provider.AllowsRepository(repository) {
			t.Errorf("accepted forbidden repository %s", repository)
		}
	}
	for _, endpoint := range []string{"http://registry.test", "https://user:password@registry.test", "https://registry.test?token=x", "https://registry.test/#fragment", "https://registry.test/../escape", "https://registry.test/%2e%2e/escape", "file:///tmp/registry"} {
		invalid := provider
		invalid.Endpoint = endpoint
		invalid.Insecure = true
		if _, err := invalid.Normalize(); err == nil {
			t.Errorf("accepted unsafe endpoint %s", endpoint)
		}
	}
	fixture := provider
	fixture.Endpoint = "http://127.0.0.1:1234"
	fixture.Insecure = true
	if _, err := fixture.Normalize(); err != nil {
		t.Fatal(err)
	}
	fixture.Insecure = false
	if _, err := fixture.Normalize(); err == nil {
		t.Fatal("HTTP enabled without explicit fixture flag")
	}
	for _, origin := range []string{"http://auth.test", "https://auth.test/path", "https://auth.test/", "https://user@auth.test", "https://auth.test?token=x"} {
		invalid := provider
		invalid.AllowedTokenRealmOrigins = []string{origin}
		if _, err := invalid.Normalize(); err == nil {
			t.Errorf("accepted unsafe auth origin %s", origin)
		}
	}
	provider.AllowedTokenRealmOrigins = []string{"https://gitlab.example.test:8443"}
	if _, err := provider.Normalize(); err != nil {
		t.Fatal(err)
	}
	provider.SecretRef = "plaintext-password"
	if _, err := provider.Normalize(); err == nil {
		t.Fatal("plaintext credential accepted")
	}
}
