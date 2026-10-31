package artifact

import (
	"fmt"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"vela/conductor/internal/config"
)

func (s *Store) inputMaxBytes() int64 {
	if s.s3InputMaxBytes <= 0 {
		return 8 << 30
	}
	return s.s3InputMaxBytes
}
func (s *Store) inputTimeout() time.Duration {
	if s.s3InputTimeout <= 0 {
		return 300 * time.Second
	}
	return s.s3InputTimeout
}

func newComponentInputStore(cfg config.Config, resolve func(string) (string, error)) (*Store, error) {
	input := cfg.ComponentInputS3
	if input.MaxBytes < 0 || input.MaxBytes == 1<<63-1 || input.TimeoutSeconds < 0 {
		return nil, fmt.Errorf("component input S3 limits must be positive")
	}
	if strings.TrimSpace(input.Endpoint) == "" {
		if input.Bucket != "" || input.UseIAM || input.AccessKeySecretRef != "" || input.SecretKeySecretRef != "" || input.SessionTokenSecretRef != "" {
			return nil, fmt.Errorf("component input S3 endpoint is required")
		}
		return nil, nil
	}
	if strings.TrimSpace(input.Bucket) == "" {
		return nil, fmt.Errorf("component input S3 bucket is required")
	}
	endpoint, secure, err := normalizeS3Endpoint(input.Endpoint, input.UseSSL)
	if err != nil {
		return nil, err
	}
	var creds *credentials.Credentials
	if input.UseIAM {
		if input.AccessKeySecretRef != "" || input.SecretKeySecretRef != "" || input.SessionTokenSecretRef != "" {
			return nil, fmt.Errorf("component input S3 IAM and secret references are mutually exclusive")
		}
		creds = credentials.NewIAM("")
	} else {
		if input.AccessKeySecretRef == "" || input.SecretKeySecretRef == "" || resolve == nil {
			return nil, fmt.Errorf("component input S3 requires IAM or independent access/secret key references")
		}
		creds, err = newS3ReferenceCredentials(resolve, input.AccessKeySecretRef, input.SecretKeySecretRef, input.SessionTokenSecretRef)
		if err != nil {
			return nil, err
		}
	}
	lookup := minio.BucketLookupAuto
	if input.ForcePathStyle {
		lookup = minio.BucketLookupPath
	}
	client, err := minio.New(endpoint, &minio.Options{Creds: creds, Secure: secure, Region: input.Region, BucketLookup: lookup})
	if err != nil {
		return nil, err
	}
	// Deliberately no ensureBucket/MakeBucket/ObjectLock call on an input source.
	return &Store{backend: "s3", bucket: input.Bucket, minioClient: client, dataDir: cfg.DataDir, s3InputMaxBytes: input.MaxBytes, s3InputTimeout: time.Duration(input.TimeoutSeconds) * time.Second}, nil
}
