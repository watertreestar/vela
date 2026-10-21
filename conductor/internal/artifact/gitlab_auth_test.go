package artifact

import (
	"testing"

	"vela/conductor/internal/config"
)

func TestGitLabProviderAuthenticationModes(t *testing.T) {
	tests := []struct {
		name       string
		mode       string
		username   string
		wantHeader string
		wantUser   string
	}{
		{name: "private token", mode: "private-token", wantHeader: "private-value", wantUser: "oauth2"},
		{name: "deploy token", mode: "deploy-token", username: "gitlab+deploy-token-7", wantHeader: "deploy-value", wantUser: "gitlab+deploy-token-7"},
		{name: "job token", mode: "job-token", wantHeader: "job-value", wantUser: "gitlab-ci-token"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, err := NewStore(config.Config{
				DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: "https://gitlab.example.test",
				GitLabPackageToken: test.wantHeader, GitLabProviderAuthMode: test.mode,
				GitLabProviderUsername: test.username,
			})
			if err != nil {
				t.Fatal(err)
			}
			request, err := store.newGitLabRequest("https://gitlab.example.test/api/v4/projects/42")
			if err != nil {
				t.Fatal(err)
			}
			switch test.mode {
			case "deploy-token":
				username, password, ok := request.BasicAuth()
				if !ok || username != test.username || password != test.wantHeader {
					t.Fatalf("unexpected deploy-token basic auth: %q %q %v", username, password, ok)
				}
			case "job-token":
				if request.Header.Get("JOB-TOKEN") != test.wantHeader || request.Header.Get("PRIVATE-TOKEN") != "" {
					t.Fatalf("unexpected job-token headers: %#v", request.Header)
				}
			default:
				if request.Header.Get("PRIVATE-TOKEN") != test.wantHeader || request.Header.Get("JOB-TOKEN") != "" {
					t.Fatalf("unexpected private-token headers: %#v", request.Header)
				}
			}
			if got := store.gitLabRegistryUsername(); got != test.wantUser {
				t.Fatalf("registry username = %q, want %q", got, test.wantUser)
			}
		})
	}
}

func TestGitLabLegacyTokenDeprecationPolicy(t *testing.T) {
	_, err := NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: "https://gitlab.example.test",
		GitLabPackageToken: "legacy", GitLabLegacyTokenPolicy: "deny",
	})
	if err == nil {
		t.Fatal("expected deny policy to reject GITLAB_PACKAGE_TOKEN")
	}
	_, err = NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: "https://gitlab.example.test",
		GitLabPackageToken: "legacy", GitLabProviderSecretRef: "secret:gitlab/provider", GitLabLegacyTokenPolicy: "deny",
	})
	if err == nil {
		t.Fatal("expected deny policy to reject a leftover GITLAB_PACKAGE_TOKEN even when a secret reference is configured")
	}
	_, err = NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: "https://gitlab.example.test",
		GitLabPackageToken: "deploy", GitLabProviderAuthMode: "deploy-token", GitLabRegistryUsername: "oauth2",
	})
	if err == nil {
		t.Fatal("expected deploy-token mode to require a username")
	}
}
