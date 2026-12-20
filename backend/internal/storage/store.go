// Package storage is where artifact files are kept: a bucket in Google Cloud
// Storage, or in S3 or an S3-compatible store, named by one bucket URL.
package storage

import (
	"context"
	"errors"
	"launchbay/internal/logger"
	"time"
)

// Store is a bucket artifacts are uploaded to and downloaded from through
// signed links, so their bytes never pass through Launchbay.
type Store interface {
	// Backend is the kind of store, as the API reports it in an upload's
	// upload_type: BackendGCS or BackendS3.
	Backend() string
	// GeneratePresignedURL signs a link a client PUTs the object to, with
	// the given Content-Type.
	GeneratePresignedURL(ctx context.Context, objectPath string, contentType string) (string, error)
	// GenerateDownloadURL signs a link a deploy GETs the object from.
	GenerateDownloadURL(ctx context.Context, objectPath string) (string, error)
	// VerifyObject reports whether the object exists.
	VerifyObject(ctx context.Context, objectPath string) (bool, error)
	DeleteObject(ctx context.Context, objectPath string) error
	Close() error
}

// The kinds of store, as Backend reports them and the API's upload_type
// enum lists them.
const (
	BackendGCS = "gcs"
	BackendS3  = "s3"
)

// How long signed links work: an upload starts right after it is requested,
// and a deploy may queue for a while before it downloads.
const (
	uploadURLLifetime   = 15 * time.Minute
	downloadURLLifetime = time.Hour
)

// ErrNotConfigured is what Open returns when no bucket is set: artifact
// storage is off, and nothing else is wrong.
var ErrNotConfigured = errors.New("artifact storage is not configured")

// Open connects to the bucket a bucket URL names (see ParseBucketURL), with
// credentials from that cloud's own environment: Google's default
// credentials for gs://, the AWS SDK's default configuration for s3://.
//
// An empty URL returns ErrNotConfigured without looking for credentials, and
// a URL ParseBucketURL refuses returns an error wrapping ErrInvalidBucketURL.
// The returned Store is nil whenever the error is not.
func Open(ctx context.Context, bucketURL string) (Store, error) {
	if bucketURL == "" {
		return nil, ErrNotConfigured
	}
	u, err := ParseBucketURL(bucketURL)
	if err != nil {
		return nil, err
	}

	var s Store
	switch u.Scheme {
	case "gs":
		s, err = newGCSStore(ctx, u.Bucket)
	case "s3":
		s, err = newS3Store(ctx, u.Bucket, u.PathStyle)
	}
	if err != nil {
		return nil, err
	}
	if u.Prefix != "" {
		s = prefixedStore{Store: s, prefix: u.Prefix}
	}
	return s, nil
}

// prefixedStore keeps every object under a folder of the bucket.
type prefixedStore struct {
	Store
	prefix string
}

func (s prefixedStore) GeneratePresignedURL(ctx context.Context, objectPath string, contentType string) (string, error) {
	return s.Store.GeneratePresignedURL(ctx, s.prefix+objectPath, contentType)
}

func (s prefixedStore) GenerateDownloadURL(ctx context.Context, objectPath string) (string, error) {
	return s.Store.GenerateDownloadURL(ctx, s.prefix+objectPath)
}

func (s prefixedStore) VerifyObject(ctx context.Context, objectPath string) (bool, error) {
	return s.Store.VerifyObject(ctx, s.prefix+objectPath)
}

func (s prefixedStore) DeleteObject(ctx context.Context, objectPath string) error {
	return s.Store.DeleteObject(ctx, s.prefix+objectPath)
}

// OpenOptional opens artifact storage for a server that works without it.
// With no bucket URL, or when the bucket cannot be opened (no credentials,
// say), it logs why and returns a nil Store: artifact records can still be
// read, and everything that needs storage says it is not configured. Only a
// bucket URL ParseBucketURL refuses is an error, since that is a mistake in
// the installation's configuration rather than a missing cloud.
func OpenOptional(ctx context.Context, bucketURL string) (Store, error) {
	s, err := Open(ctx, bucketURL)
	switch {
	case errors.Is(err, ErrNotConfigured):
		logger.Info("Artifact storage is off: ARTIFACT_BUCKET is not set")
		return nil, nil
	case errors.Is(err, ErrInvalidBucketURL):
		return nil, err
	case err != nil:
		logger.Error("Failed to open artifact storage; continuing without it", "bucket", bucketURL, "error", err)
		return nil, nil
	}
	logger.Info("Artifact storage is on", "backend", s.Backend(), "bucket", bucketURL)
	return s, nil
}
