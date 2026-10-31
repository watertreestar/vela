package artifact

import (
	"fmt"
	"strings"

	"github.com/minio/minio-go/v7/pkg/credentials"
)

// References stay fixed for this provider; their values are resolved for each
// signing operation. MinIO serializes Retrieve calls via Credentials.Get.
// There is deliberately no stale-value fallback after a resolver failure.
type s3ReferenceCredentials struct {
	resolve                        func(string) (string, error)
	accessRef, secretRef, tokenRef string
}

func (p *s3ReferenceCredentials) IsExpired() bool { return true }
func (p *s3ReferenceCredentials) RetrieveWithCredContext(*credentials.CredContext) (credentials.Value, error) {
	return p.Retrieve()
}
func (p *s3ReferenceCredentials) Retrieve() (credentials.Value, error) {
	refs := []string{p.accessRef, p.secretRef, p.tokenRef}
	values := make([]string, 3)
	for i, ref := range refs {
		if i == 2 && strings.TrimSpace(ref) == "" {
			continue
		}
		if p.resolve == nil || strings.TrimSpace(ref) == "" {
			return credentials.Value{}, fmt.Errorf("S3 credential references are incomplete")
		}
		value, err := p.resolve(ref)
		if err != nil || strings.TrimSpace(value) == "" {
			return credentials.Value{}, fmt.Errorf("S3 credential reference resolution failed")
		}
		values[i] = value
	}
	return credentials.Value{AccessKeyID: values[0], SecretAccessKey: values[1], SessionToken: values[2], SignerType: credentials.SignatureV4}, nil
}
func newS3ReferenceCredentials(resolve func(string) (string, error), access, secret, token string) (*credentials.Credentials, error) {
	provider := &s3ReferenceCredentials{resolve: resolve, accessRef: access, secretRef: secret, tokenRef: token}
	// Fail early for configuration tests; values are not kept as a static fallback.
	if _, err := provider.Retrieve(); err != nil {
		return nil, err
	}
	return credentials.New(provider), nil
}
