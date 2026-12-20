package storage

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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

// A gs:// bucket signs upload and download links with nothing but Google's
// default credentials, here a service account key file, and stores every
// object under the URL's folder. Signing with a key happens offline.
func TestOpenGCSSignsLinksWithDefaultCredentials(t *testing.T) {
	const email = "artifacts@example-project.iam.gserviceaccount.com"
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", writeServiceAccountKey(t, email))

	s, err := Open(context.Background(), "gs://launchbay-artifacts/shared/launchbay/")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	if got := s.Backend(); got != "gcs" {
		t.Errorf("Backend() = %q, want gcs", got)
	}

	upload, err := s.GeneratePresignedURL(context.Background(), "org/app/1.0.0/app.tar.gz", "application/octet-stream")
	if err != nil {
		t.Fatalf("GeneratePresignedURL: %v", err)
	}
	assertSignedGCSURL(t, upload, email, "/launchbay-artifacts/shared/launchbay/org/app/1.0.0/app.tar.gz", 15*time.Minute)
	if u, _ := url.Parse(upload); !strings.Contains(u.Query().Get("X-Goog-SignedHeaders"), "content-type") {
		t.Errorf("upload URL %s does not sign the content type", upload)
	}

	download, err := s.GenerateDownloadURL(context.Background(), "org/app/1.0.0/app.tar.gz")
	if err != nil {
		t.Fatalf("GenerateDownloadURL: %v", err)
	}
	assertSignedGCSURL(t, download, email, "/launchbay-artifacts/shared/launchbay/org/app/1.0.0/app.tar.gz", time.Hour)
}

func assertSignedGCSURL(t *testing.T, raw, email, path string, lifetime time.Duration) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %s: %v", raw, err)
	}
	if u.Host != "storage.googleapis.com" || u.Path != path {
		t.Errorf("URL %s, want https://storage.googleapis.com%s", raw, path)
	}
	q := u.Query()
	if !strings.HasPrefix(q.Get("X-Goog-Credential"), email+"/") {
		t.Errorf("X-Goog-Credential = %q, want it signed by %s", q.Get("X-Goog-Credential"), email)
	}
	// The library counts the lifetime from its own clock, a moment later.
	if expires, _ := strconv.Atoi(q.Get("X-Goog-Expires")); time.Duration(expires)*time.Second > lifetime || time.Duration(expires)*time.Second < lifetime-time.Minute {
		t.Errorf("X-Goog-Expires = %q, want about %s", q.Get("X-Goog-Expires"), lifetime)
	}
	if q.Get("X-Goog-Signature") == "" {
		t.Errorf("URL %s is not signed", raw)
	}
}

// writeServiceAccountKey writes a service account key file for a key made up
// on the spot, and returns its path.
func writeServiceAccountKey(t *testing.T, email string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := json.Marshal(map[string]string{
		"type":           "service_account",
		"project_id":     "example-project",
		"private_key_id": "test-key",
		"private_key":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"client_email":   email,
		"client_id":      "1",
		"token_uri":      "https://oauth2.googleapis.com/token",
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(path, creds, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
