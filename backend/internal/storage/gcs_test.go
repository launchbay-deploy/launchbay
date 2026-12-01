package storage

import (
	"context"
	"errors"
	"testing"
)

// With no bucket, artifact storage is off: the constructor says so without
// looking for Google credentials, so an installation without GCP starts.
func TestNewGCSStorageWithoutABucketIsNotConfigured(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent/credentials.json")

	s, err := NewGCSStorage(context.Background(), "", "")

	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
	if s != nil {
		t.Fatalf("storage = %v, want nil", s)
	}
}
