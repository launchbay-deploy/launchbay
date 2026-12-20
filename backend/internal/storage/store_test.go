package storage

import (
	"context"
	"errors"
	"testing"
)

// With no bucket, artifact storage is off: Open says so without looking for
// any cloud's credentials, so an installation without a bucket starts.
func TestOpenWithoutABucketIsNotConfigured(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent/credentials.json")

	s, err := Open(context.Background(), "")

	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
	if s != nil {
		t.Fatalf("storage = %v, want nil", s)
	}
}
