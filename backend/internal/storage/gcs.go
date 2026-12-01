package storage

import (
	"context"
	"errors"
	"fmt"
	"launchbay/internal/logger"
	"time"

	"cloud.google.com/go/iam/credentials/apiv1"
	"cloud.google.com/go/iam/credentials/apiv1/credentialspb"
	"cloud.google.com/go/storage"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/impersonate"
	"google.golang.org/api/option"
)

// GCSStorage implements artifact storage using Google Cloud Storage
type GCSStorage struct {
	client                    *storage.Client
	bucketName                string
	impersonateServiceAccount string
}

// ErrNotConfigured is what NewGCSStorage returns when no bucket is set:
// artifact storage is off, and nothing else is wrong.
var ErrNotConfigured = errors.New("artifact storage is not configured")

// NewGCSStorage creates a new GCS storage instance. With no bucket it returns
// ErrNotConfigured without looking for Google credentials.
func NewGCSStorage(ctx context.Context, bucketName string, impersonateServiceAccount string) (*GCSStorage, error) {
	if bucketName == "" {
		return nil, ErrNotConfigured
	}
	var client *storage.Client

	if impersonateServiceAccount != "" {
		// Use service account impersonation for signing URLs
		logger.Info("Using service account impersonation", "service_account", impersonateServiceAccount)

		ts, err := impersonate.CredentialsTokenSource(ctx, impersonate.CredentialsConfig{
			TargetPrincipal: impersonateServiceAccount,
			Scopes:          []string{storage.ScopeFullControl},
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create impersonated credentials: %w", err)
		}

		client, err = storage.NewClient(ctx, option.WithTokenSource(ts))
		if err != nil {
			return nil, fmt.Errorf("failed to create GCS client with impersonation: %w", err)
		}
	} else {
		// Use default credentials
		creds, err := google.FindDefaultCredentials(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to find Google default credentials: %w", err)
		}
		logger.Debug("Using GCS default credentials", "project_id", creds.ProjectID)

		var clientErr error
		client, clientErr = storage.NewClient(ctx)
		if clientErr != nil {
			return nil, fmt.Errorf("failed to create GCS client: %w", clientErr)
		}
	}

	return &GCSStorage{
		client:                    client,
		bucketName:                bucketName,
		impersonateServiceAccount: impersonateServiceAccount,
	}, nil
}

// Close closes the GCS client
func (s *GCSStorage) Close() error {
	return s.client.Close()
}

// GeneratePresignedURL generates a presigned URL for uploading an artifact
func (s *GCSStorage) GeneratePresignedURL(ctx context.Context, objectPath string, contentType string) (string, error) {
	opts := &storage.SignedURLOptions{
		Scheme:  storage.SigningSchemeV4,
		Method:  "PUT",
		Expires: time.Now().Add(15 * time.Minute),
		Headers: []string{
			fmt.Sprintf("Content-Type:%s", contentType),
		},
	}

	// If using service account impersonation, configure signing
	if s.impersonateServiceAccount != "" {
		opts.GoogleAccessID = s.impersonateServiceAccount
		opts.SignBytes = func(b []byte) ([]byte, error) {
			// Create IAM credentials client to sign the blob
			iamClient, err := credentials.NewIamCredentialsClient(ctx)
			if err != nil {
				return nil, fmt.Errorf("failed to create IAM credentials client: %w", err)
			}
			defer iamClient.Close()

			// Sign the blob using the service account
			req := &credentialspb.SignBlobRequest{
				Name:    fmt.Sprintf("projects/-/serviceAccounts/%s", s.impersonateServiceAccount),
				Payload: b,
			}

			resp, err := iamClient.SignBlob(ctx, req)
			if err != nil {
				return nil, fmt.Errorf("failed to sign blob: %w", err)
			}

			return resp.SignedBlob, nil
		}
	}

	url, err := s.client.Bucket(s.bucketName).SignedURL(objectPath, opts)
	if err != nil {
		return "", fmt.Errorf("failed to generate presigned URL: %w", err)
	}

	return url, nil
}

// GenerateDownloadURL generates a presigned URL for downloading an artifact
func (s *GCSStorage) GenerateDownloadURL(ctx context.Context, objectPath string) (string, error) {
	opts := &storage.SignedURLOptions{
		Scheme:  storage.SigningSchemeV4,
		Method:  "GET",
		Expires: time.Now().Add(1 * time.Hour), // Download URLs valid for 1 hour
	}

	// If using service account impersonation, configure signing
	if s.impersonateServiceAccount != "" {
		opts.GoogleAccessID = s.impersonateServiceAccount
		opts.SignBytes = func(b []byte) ([]byte, error) {
			// Create IAM credentials client to sign the blob
			iamClient, err := credentials.NewIamCredentialsClient(ctx)
			if err != nil {
				return nil, fmt.Errorf("failed to create IAM credentials client: %w", err)
			}
			defer iamClient.Close()

			// Sign the blob using the service account
			req := &credentialspb.SignBlobRequest{
				Name:    fmt.Sprintf("projects/-/serviceAccounts/%s", s.impersonateServiceAccount),
				Payload: b,
			}

			resp, err := iamClient.SignBlob(ctx, req)
			if err != nil {
				return nil, fmt.Errorf("failed to sign blob: %w", err)
			}

			return resp.SignedBlob, nil
		}
	}

	url, err := s.client.Bucket(s.bucketName).SignedURL(objectPath, opts)
	if err != nil {
		return "", fmt.Errorf("failed to generate download URL: %w", err)
	}

	return url, nil
}

// VerifyObject checks if an object exists in GCS
func (s *GCSStorage) VerifyObject(ctx context.Context, objectPath string) (bool, error) {
	bucket := s.client.Bucket(s.bucketName)
	object := bucket.Object(objectPath)

	_, err := object.Attrs(ctx)
	if err == storage.ErrObjectNotExist {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to verify object: %w", err)
	}

	return true, nil
}

// DeleteObject deletes an object from GCS
func (s *GCSStorage) DeleteObject(ctx context.Context, objectPath string) error {
	bucket := s.client.Bucket(s.bucketName)
	object := bucket.Object(objectPath)

	if err := object.Delete(ctx); err != nil {
		return fmt.Errorf("failed to delete object: %w", err)
	}

	return nil
}
