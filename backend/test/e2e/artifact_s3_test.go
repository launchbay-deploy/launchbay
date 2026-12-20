package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"launchbay/internal/storage"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The S3-compatible store the tests use: docker compose's and CI's RustFS.
const (
	defaultTestS3Endpoint = "http://localhost:9400"
	testS3AccessKey       = "launchbay"
	testS3SecretKey       = "launchbay"
)

// An installation whose ARTIFACT_BUCKET is an s3:// URL, here a folder of a
// bucket in an S3-compatible store addressed path-style, stores artifacts
// there: a client uploads to the signed link, completing the upload finds
// the object, a deploy downloads it from a signed link, and deleting the
// artifact deletes the object. Everything about the connection comes from
// the AWS SDK's own environment variables.
func TestArtifactsInS3CompatibleStorage(t *testing.T) {
	bucket := useTestS3Store(t)
	client, cleanup := SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	store, err := storage.Open(ctx, fmt.Sprintf("s3://%s/shared/launchbay/?path_style=true", bucket.name))
	require.NoError(t, err)
	defer store.Close()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	dims := client.DimensionGroup.Create().SetPublicID(uuid.New()).SetName("dims").SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{"dimensions": map[string]interface{}{"environment": []string{"dev"}}}).SaveX(ctx)
	group := client.ApplicationGroup.Create().SetPublicID(uuid.New()).SetName("group").SetOrganizationID(org.ID).SaveX(ctx)
	app := client.Application.Create().SetPublicID(uuid.New()).SetName("app").SetApplicationgroupID(group.ID).
		SetDimensiongroupID(dims.ID).SetStepSequenceDefinition(testStepSequence()).SaveX(ctx)
	ver := client.Version.Create().SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).SaveX(ctx)

	artifactService := service.NewArtifactService(repository.NewArtifactRepository(client), repository.NewVersionRepository(client),
		repository.NewApplicationRepository(client), repository.NewApplicationGroupRepository(client),
		repository.NewOrganizationRepository(client), store)
	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	handler.NewArtifactHandler(artifactService).RegisterRoutes(huma.NewGroup(api, "/api/v1"))

	base := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s/artifacts",
		org.PublicID, group.PublicID, app.PublicID, ver.PublicID)
	do := func(method, path string, body, out any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Less(t, w.Code, 300, "%s %s: %s", method, path, w.Body.String())
		if out != nil {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), out))
		}
	}

	content := []byte("artifact bytes " + uuid.NewString())
	sum := sha256.Sum256(content)
	var upload dto.RequestArtifactUploadResponseModel
	do(http.MethodPost, base+"/request-upload", dto.RequestArtifactUploadRequestModel{
		Name: "app.tar.gz", Size: int64(len(content)), Checksum: hex.EncodeToString(sum[:]),
	}, &upload)
	assert.Equal(t, "s3", upload.UploadType)
	objectKey := fmt.Sprintf("shared/launchbay/%s/%s/%s/%s/app.tar.gz", org.PublicID, app.PublicID, ver.PublicID, upload.ID)

	t.Run("completing an upload that never happened fails it", func(t *testing.T) {
		var other dto.RequestArtifactUploadResponseModel
		do(http.MethodPost, base+"/request-upload", dto.RequestArtifactUploadRequestModel{
			Name: "never.tar.gz", Size: 1, Checksum: hex.EncodeToString(sum[:]),
		}, &other)
		var art dto.ArtifactDetailResponseModel
		do(http.MethodPost, base+"/"+other.ID.String()+"/complete-upload", dto.CompleteArtifactUploadRequestModel{Success: true}, &art)
		assert.Equal(t, "failed", art.Status)
	})

	t.Run("a plain PUT to the signed link uploads into the folder", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodPut, upload.UploadURL, bytes.NewReader(content))
		require.NoError(t, err)
		// What the CLI sends.
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))

		assert.Equal(t, content, bucket.get(t, objectKey))
	})

	var art dto.ArtifactDetailResponseModel
	t.Run("completing the upload finds the object", func(t *testing.T) {
		do(http.MethodPost, base+"/"+upload.ID.String()+"/complete-upload", dto.CompleteArtifactUploadRequestModel{Success: true}, &art)
		assert.Equal(t, "ready", art.Status)
	})

	t.Run("a deploy downloads it from a signed link", func(t *testing.T) {
		// What the deploy service hands a deploy for each artifact.
		var signer service.ArtifactURLSigner = store
		link, err := signer.GenerateDownloadURL(ctx, art.StoragePath)
		require.NoError(t, err)

		resp, err := http.Get(link)
		require.NoError(t, err)
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(got))
		assert.Equal(t, content, got)
	})

	t.Run("deleting the artifact deletes the object", func(t *testing.T) {
		do(http.MethodDelete, base+"/"+upload.ID.String(), nil, nil)
		assert.False(t, bucket.exists(t, objectKey), "object %s is still in the bucket", objectKey)
	})
}

// testS3Bucket is a bucket of its own in the test S3-compatible store,
// reached directly rather than through Launchbay.
type testS3Bucket struct {
	name   string
	client *s3.Client
}

// useTestS3Store points the AWS SDK's environment at the test S3-compatible
// store (TEST_S3_ENDPOINT, or docker compose's RustFS), shutting out the
// developer's own AWS configuration, and creates a bucket that is emptied
// and removed when the test ends.
func useTestS3Store(t *testing.T) *testS3Bucket {
	t.Helper()
	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		endpoint = defaultTestS3Endpoint
	}
	none := filepath.Join(t.TempDir(), "none")
	t.Setenv("AWS_CONFIG_FILE", none)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", none)
	for _, name := range []string{"AWS_PROFILE", "AWS_SESSION_TOKEN", "AWS_ENDPOINT_URL", "AWS_DEFAULT_REGION"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	t.Setenv("AWS_ACCESS_KEY_ID", testS3AccessKey)
	t.Setenv("AWS_SECRET_ACCESS_KEY", testS3SecretKey)
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_ENDPOINT_URL_S3", endpoint)

	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	require.NoError(t, err)
	client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.UsePathStyle = true })

	b := &testS3Bucket{name: fmt.Sprintf("launchbay-e2e-%d", time.Now().UnixNano()), client: client}
	_, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(b.name)})
	require.NoError(t, err, "cannot create a bucket at %s; start it with `docker compose up -d rustfs`, or set TEST_S3_ENDPOINT", endpoint)
	t.Cleanup(func() {
		objects, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(b.name)})
		if err == nil {
			for _, o := range objects.Contents {
				_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(b.name), Key: o.Key})
			}
		}
		_, _ = client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(b.name)})
	})
	return b
}

func (b *testS3Bucket) get(t *testing.T, key string) []byte {
	t.Helper()
	out, err := b.client.GetObject(context.Background(), &s3.GetObjectInput{Bucket: aws.String(b.name), Key: aws.String(key)})
	require.NoError(t, err, "object %s", key)
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	require.NoError(t, err)
	return data
}

func (b *testS3Bucket) exists(t *testing.T, key string) bool {
	t.Helper()
	_, err := b.client.HeadObject(context.Background(), &s3.HeadObjectInput{Bucket: aws.String(b.name), Key: aws.String(key)})
	var notFound *types.NotFound
	if errors.As(err, &notFound) {
		return false
	}
	require.NoError(t, err, "object %s", key)
	return true
}
