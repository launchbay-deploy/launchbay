package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"cloud.google.com/go/storage"
)

// gcsStore keeps artifacts in a Google Cloud Storage bucket.
//
// It uses Google's default credentials, and the storage library signs links
// with them: with the key of a service account key file, or through the IAM
// credentials API as the service account of impersonated credentials
// (gcloud auth application-default login --impersonate-service-account) or
// of the GKE or Cloud Run workload. Signing through IAM needs that account to
// hold iam.serviceAccounts.signBlob on itself (Service Account Token Creator).
type gcsStore struct {
	client *storage.Client
	bucket *storage.BucketHandle
}

func newGCSStore(ctx context.Context, bucket string) (*gcsStore, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCS client: %w", err)
	}
	return &gcsStore{client: client, bucket: client.Bucket(bucket)}, nil
}

func (s *gcsStore) Backend() string { return BackendGCS }

func (s *gcsStore) Close() error { return s.client.Close() }

func (s *gcsStore) GeneratePresignedURL(ctx context.Context, objectPath string, contentType string) (string, error) {
	url, err := s.bucket.SignedURL(objectPath, &storage.SignedURLOptions{
		Scheme:      storage.SigningSchemeV4,
		Method:      http.MethodPut,
		Expires:     time.Now().Add(uploadURLLifetime),
		ContentType: contentType,
	})
	if err != nil {
		return "", fmt.Errorf("failed to sign GCS upload URL: %w", err)
	}
	return url, nil
}

func (s *gcsStore) GenerateDownloadURL(ctx context.Context, objectPath string) (string, error) {
	url, err := s.bucket.SignedURL(objectPath, &storage.SignedURLOptions{
		Scheme:  storage.SigningSchemeV4,
		Method:  http.MethodGet,
		Expires: time.Now().Add(downloadURLLifetime),
	})
	if err != nil {
		return "", fmt.Errorf("failed to sign GCS download URL: %w", err)
	}
	return url, nil
}

func (s *gcsStore) VerifyObject(ctx context.Context, objectPath string) (bool, error) {
	_, err := s.bucket.Object(objectPath).Attrs(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to verify GCS object: %w", err)
	}
	return true, nil
}

func (s *gcsStore) DeleteObject(ctx context.Context, objectPath string) error {
	if err := s.bucket.Object(objectPath).Delete(ctx); err != nil {
		return fmt.Errorf("failed to delete GCS object: %w", err)
	}
	return nil
}
