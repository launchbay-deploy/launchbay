package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// s3Store keeps artifacts in an S3 bucket, or a bucket in an S3-compatible
// store such as MinIO, RustFS, Ceph or Cloudflare R2.
//
// Everything but the bucket and path-style addressing comes from the AWS
// SDK's default configuration: AWS_REGION, credentials (access keys,
// AWS_PROFILE, web identity, instance roles) and, for an S3-compatible
// store, AWS_ENDPOINT_URL_S3.
type s3Store struct {
	bucket  string
	client  *s3.Client
	presign *s3.PresignClient
}

func newS3Store(ctx context.Context, bucket string, pathStyle bool) (*s3Store, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS configuration: %w", err)
	}
	if cfg.Region == "" {
		return nil, errors.New("no AWS region: set AWS_REGION (any region an S3-compatible store accepts, such as us-east-1)")
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = pathStyle
		// Checksums only where S3 requires them: a signed upload link that
		// demands a checksum header plain PUT clients do not send would
		// refuse their uploads, and not every S3-compatible store checks
		// them.
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	})
	return &s3Store{bucket: bucket, client: client, presign: s3.NewPresignClient(client)}, nil
}

func (s *s3Store) Backend() string { return BackendS3 }

func (s *s3Store) Close() error { return nil }

func (s *s3Store) GeneratePresignedURL(ctx context.Context, objectPath string, contentType string) (string, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(objectPath),
		ContentType: aws.String(contentType),
	}, s3.WithPresignExpires(uploadURLLifetime))
	if err != nil {
		return "", fmt.Errorf("failed to sign S3 upload URL: %w", err)
	}
	return req.URL, nil
}

func (s *s3Store) GenerateDownloadURL(ctx context.Context, objectPath string) (string, error) {
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(objectPath),
	}, s3.WithPresignExpires(downloadURLLifetime))
	if err != nil {
		return "", fmt.Errorf("failed to sign S3 download URL: %w", err)
	}
	return req.URL, nil
}

func (s *s3Store) VerifyObject(ctx context.Context, objectPath string) (bool, error) {
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(objectPath),
	})
	var notFound *types.NotFound
	if errors.As(err, &notFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to verify S3 object: %w", err)
	}
	return true, nil
}

func (s *s3Store) DeleteObject(ctx context.Context, objectPath string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(objectPath),
	})
	if err != nil {
		return fmt.Errorf("failed to delete S3 object: %w", err)
	}
	return nil
}
