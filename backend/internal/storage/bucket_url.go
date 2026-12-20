package storage

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// BucketURL is where artifacts are stored, as the installation names it in
// ARTIFACT_BUCKET: gs://bucket for Google Cloud Storage, s3://bucket for S3
// and S3-compatible stores, optionally followed by a folder every artifact is
// stored under.
type BucketURL struct {
	// Scheme is "gs" for Google Cloud Storage or "s3" for S3 and
	// S3-compatible stores.
	Scheme string
	Bucket string
	// Prefix is the folder artifacts are stored under: empty, or ending in a
	// slash.
	Prefix string
	// PathStyle addresses an S3 bucket in the path (endpoint/bucket/key)
	// instead of the host name, which MinIO, RustFS and other S3-compatible
	// stores often need. It is set with ?path_style=true.
	PathStyle bool
}

// ErrInvalidBucketURL is what ParseBucketURL returns for a URL that does not
// name a bucket it can store artifacts in.
var ErrInvalidBucketURL = errors.New("invalid artifact bucket URL")

// ParseBucketURL reads a bucket URL such as s3://artifacts,
// gs://shared/launchbay/ or s3://artifacts?path_style=true.
func ParseBucketURL(raw string) (BucketURL, error) {
	invalid := func(format string, args ...any) (BucketURL, error) {
		return BucketURL{}, fmt.Errorf("%w %q: %s", ErrInvalidBucketURL, raw, fmt.Sprintf(format, args...))
	}
	u, err := url.Parse(raw)
	if err != nil {
		return invalid("%v", err)
	}
	if u.Scheme != "gs" && u.Scheme != "s3" {
		return invalid("must start with gs:// (Google Cloud Storage) or s3:// (S3 and S3-compatible stores)")
	}
	switch {
	case u.Opaque != "" || u.Host == "":
		return invalid("names no bucket")
	case u.User != nil:
		return invalid("must not carry credentials; they come from the cloud's own environment")
	case u.Port() != "":
		return invalid("must not carry a port; an S3-compatible endpoint is set with AWS_ENDPOINT_URL_S3")
	case u.Fragment != "" || strings.HasSuffix(raw, "#"):
		return invalid("must not have a fragment")
	}

	b := BucketURL{Scheme: u.Scheme, Bucket: u.Host}
	if folder := strings.Trim(u.Path, "/"); folder != "" {
		for _, segment := range strings.Split(folder, "/") {
			if segment == "" || segment == "." || segment == ".." {
				return invalid("folder %q has an empty or relative segment", folder)
			}
		}
		b.Prefix = folder + "/"
	}

	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return invalid("%v", err)
	}
	for name, values := range query {
		if name != "path_style" || u.Scheme != "s3" {
			return invalid("unknown option %q; the only option is path_style, for s3:// URLs", name)
		}
		if len(values) != 1 {
			return invalid("path_style is given more than once")
		}
		b.PathStyle, err = strconv.ParseBool(values[0])
		if err != nil {
			return invalid("path_style must be true or false, not %q", values[0])
		}
	}
	return b, nil
}
