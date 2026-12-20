# Artifact storage

Artifacts are files attached to a version, such as a build archive, that a
deploy downloads. Launchbay keeps them in a bucket: Google Cloud Storage, Amazon
S3, or an S3-compatible store such as MinIO, RustFS, Ceph or Cloudflare R2.
Their bytes never pass through Launchbay. Clients upload to a signed link, and
deploys download from one.

Artifact storage is optional. Without it, the API and worker start as usual,
artifact records can still be read, uploading, completing an upload and
deleting an artifact answer 501, and deploys get no artifact URLs.

## Configuration

Set one environment variable on both the API and the worker:

```
ARTIFACT_BUCKET=gs://my-bucket
ARTIFACT_BUCKET=s3://my-bucket
```

- The scheme picks the cloud: `gs://` for Google Cloud Storage, `s3://` for S3
  and S3-compatible stores.
- A path after the bucket is a folder. Every artifact is stored under it, so a
  bucket can be shared with other uses: `gs://shared-bucket/launchbay/`.
- `?path_style=true` (S3 only) addresses the bucket in the path rather than in
  the host name. MinIO, RustFS and some other S3-compatible stores need it:
  `s3://my-bucket/artifacts/?path_style=true`.

There are no other Launchbay settings. Credentials, region and endpoint come
from the cloud's own standard environment, as below. A malformed
`ARTIFACT_BUCKET` stops the API and worker from starting. A well-formed one
whose bucket cannot be opened, for example because there are no credentials,
is logged, and they start without artifact storage.

Uploads use links that work for 15 minutes, and downloads use links that work
for an hour.

## Google Cloud Storage

Launchbay uses Google's default credentials, and signs links with them:

- **A service account key file** (`GOOGLE_APPLICATION_CREDENTIALS`): links are
  signed with its key.
- **GKE (Workload Identity) or Cloud Run**: the workload's service account.
- **Impersonation**, for example on a developer machine:
  `gcloud auth application-default login --impersonate-service-account=artifacts@my-project.iam.gserviceaccount.com`.

Without a key, links are signed through the IAM credentials API as that
service account. The account then needs `iam.serviceAccounts.signBlob` on
itself (the Service Account Token Creator role on its own account), as well as
object read, write and delete on the bucket.

## S3 and S3-compatible stores

Launchbay uses the AWS SDK's default configuration:

- `AWS_REGION`. It is required. For an S3-compatible store, use any region it
  accepts, usually `us-east-1`.
- Credentials: `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, `AWS_PROFILE`,
  web identity (EKS IRSA or Pod Identity), or an instance role.
- `AWS_ENDPOINT_URL_S3` for an S3-compatible store, for example
  `http://minio.storage.svc:9000`.

The credentials need `s3:PutObject`, `s3:GetObject` and `s3:DeleteObject` on
the bucket's objects. Without `s3:ListBucket`, S3 answers "access denied"
rather than "not found" for a missing object. Completing an upload that never
arrived then deletes the artifact record instead of marking it failed.

An example for MinIO:

```
ARTIFACT_BUCKET=s3://launchbay-artifacts?path_style=true
AWS_REGION=us-east-1
AWS_ENDPOINT_URL_S3=http://minio:9000
AWS_ACCESS_KEY_ID=...
AWS_SECRET_ACCESS_KEY=...
```

## Development

`docker compose up -d rustfs` starts RustFS, an S3-compatible store, at
`http://localhost:9400` (`RUSTFS_PORT` moves it). The S3 artifact storage e2e
test uses it, and reads it at `TEST_S3_ENDPOINT` when it is elsewhere.
