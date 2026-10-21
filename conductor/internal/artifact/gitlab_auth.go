package artifact

import (
	"fmt"
	"net/http"
	"strings"
)

const (
	gitLabAuthPrivateToken = "private-token"
	gitLabAuthDeployToken  = "deploy-token"
	gitLabAuthJobToken     = "job-token"
)

func normalizeGitLabAuthMode(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", gitLabAuthPrivateToken:
		return gitLabAuthPrivateToken, nil
	case gitLabAuthDeployToken:
		return gitLabAuthDeployToken, nil
	case gitLabAuthJobToken, "ci-job-token":
		return gitLabAuthJobToken, nil
	default:
		return "", fmt.Errorf("GITLAB_PROVIDER_AUTH_MODE must be private-token, deploy-token, or job-token")
	}
}

func normalizeGitLabLegacyTokenPolicy(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "warn":
		return "warn", nil
	case "allow":
		return "allow", nil
	case "deny":
		return "deny", nil
	default:
		return "", fmt.Errorf("GITLAB_LEGACY_TOKEN_POLICY must be allow, warn, or deny")
	}
}

func (s *Store) applyGitLabAPIAuth(request *http.Request) error {
	credential, err := s.gitlabCredential()
	if err != nil {
		return err
	}
	if strings.TrimSpace(credential) == "" {
		return nil
	}
	switch s.gitlabAuthMode {
	case gitLabAuthDeployToken:
		request.SetBasicAuth(s.gitlabAuthUsername, credential)
	case gitLabAuthJobToken:
		request.Header.Set("JOB-TOKEN", credential)
	default:
		request.Header.Set("PRIVATE-TOKEN", credential)
	}
	return nil
}

func (s *Store) gitLabRegistryUsername() string {
	if s.gitlabAuthMode == gitLabAuthJobToken {
		return "gitlab-ci-token"
	}
	if s.gitlabAuthMode == gitLabAuthDeployToken && s.gitlabAuthUsername != "" {
		return s.gitlabAuthUsername
	}
	return s.gitlabRegistryUsername
}
