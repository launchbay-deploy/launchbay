package storage

import (
	"errors"
	"testing"
)

func TestParseBucketURL(t *testing.T) {
	tests := []struct {
		raw  string
		want BucketURL
	}{
		{"s3://artifacts", BucketURL{Scheme: "s3", Bucket: "artifacts"}},
		{"gs://artifacts", BucketURL{Scheme: "gs", Bucket: "artifacts"}},
		{"s3://artifacts/", BucketURL{Scheme: "s3", Bucket: "artifacts"}},
		{"gs://shared/launchbay", BucketURL{Scheme: "gs", Bucket: "shared", Prefix: "launchbay/"}},
		{"gs://shared/launchbay/", BucketURL{Scheme: "gs", Bucket: "shared", Prefix: "launchbay/"}},
		{"s3://shared/a/b/c/", BucketURL{Scheme: "s3", Bucket: "shared", Prefix: "a/b/c/"}},
		{"s3://artifacts?path_style=true", BucketURL{Scheme: "s3", Bucket: "artifacts", PathStyle: true}},
		{"s3://artifacts?path_style=false", BucketURL{Scheme: "s3", Bucket: "artifacts"}},
		{"s3://shared/launchbay/?path_style=true", BucketURL{Scheme: "s3", Bucket: "shared", Prefix: "launchbay/", PathStyle: true}},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := ParseBucketURL(tt.raw)
			if err != nil {
				t.Fatalf("ParseBucketURL(%q) error = %v", tt.raw, err)
			}
			if got != tt.want {
				t.Fatalf("ParseBucketURL(%q) = %+v, want %+v", tt.raw, got, tt.want)
			}
		})
	}
}

// A URL that does not name a bucket artifacts can go in is refused, rather
// than storing them somewhere the installation did not mean.
func TestParseBucketURLRefuses(t *testing.T) {
	for _, raw := range []string{
		"artifacts",                          // no scheme
		"gcs://artifacts",                    // gs://, not gcs://
		"https://artifacts.s3.amazonaws.com", // not a bucket URL
		"az://artifacts",                     // unsupported cloud
		"s3://",                              // no bucket
		"s3:///folder",                       // no bucket
		"s3:artifacts",                       // no //
		"s3://user@artifacts",                // credentials do not belong here
		"s3://artifacts:9000",                // the endpoint is AWS_ENDPOINT_URL_S3
		"s3://artifacts#folder",              // fragment
		"s3://shared/a//b",                   // empty folder name
		"s3://shared/a/../b",                 // relative folder
		"s3://artifacts?path_style=yes",      // not a boolean
		"s3://artifacts?path_style=true&path_style=false",
		"s3://artifacts?region=eu-north-1", // region comes from AWS_REGION
		"gs://artifacts?path_style=true",   // S3 only
		"s3://%zz",                         // unparsable
	} {
		t.Run(raw, func(t *testing.T) {
			got, err := ParseBucketURL(raw)
			if !errors.Is(err, ErrInvalidBucketURL) {
				t.Fatalf("ParseBucketURL(%q) = %+v, %v; want ErrInvalidBucketURL", raw, got, err)
			}
		})
	}
}
