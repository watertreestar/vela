package config

// ComponentInputS3Config is independent of output S3 credentials and defaults.
// Empty Endpoint disables it. Static credentials must use secret references.
type ComponentInputS3Config struct {
	MaxConcurrent         int
	TempMaxBytes          int64
	MaxBytes              int64
	TimeoutSeconds        int
	Endpoint              string
	Bucket                string
	Region                string
	UseSSL                bool
	ForcePathStyle        bool
	UseIAM                bool
	AccessKeySecretRef    string
	SecretKeySecretRef    string
	SessionTokenSecretRef string
}
