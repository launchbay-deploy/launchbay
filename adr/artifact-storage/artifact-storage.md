# Artifact storage

We will support uploading artifacts to a remote storage. Each artifact will be linked to a version of an application.

## Api
- First, we will add the ability to create versions in "draft" mode. Draft mode bypasses the approval process, and do not get checked for required fields etc. By default, 
draft mode versions are not visible when listing versions of an application. We will add the ability to list draft versions by adding a "draft=true" query parameter.

- A version can be transitioned from draft to published by sending simple POST request to the version endpoint with the query parameter "publish=true". 
At this point, the version should be checked for requirements etc is visible in the list of versions of the application.

- By default, a version is always created in "non-draft" mode (eq publish is implicitly set to true)

- Artifacts can be linked to a version, and a version can have multiple artifacts.

- when the client wishes to upload an artifact, it should POST a request to the artifact endpoint, containing the version id, and the artifact name, and a "request_upload" field set to true and the byte size and checksum of the artifact.
- If the byte size is greater than 50MB, the server will respond with an error.
- the server will then respond with a presigned url for the artifact that the client can use to upload the artifact.
- the client should then upload the artifact to the presigned url.
- after upload the client should POST the artifact to the artifact endpoint, containing the version id and the artifact name, and a "complete_upload" field set to true.
- the server will then verify the checksum of the uploaded artifact and mark the artifact as ready to be used. If they do not match, the server will respond with an error and delete the uploaded artifact.

## Storage implementation
- Artifacts live in Google Cloud Storage, Amazon S3 or an S3-compatible store (MinIO, RustFS, Ceph, R2, ...). (Originally Google Cloud Storage only; S3 was added in #63.)
- One setting, `ARTIFACT_BUCKET`, names the bucket as a URL: `gs://bucket` or `s3://bucket`, optionally with a folder every object is stored under (`gs://bucket/launchbay/`) and, for S3-compatible stores that need it, `?path_style=true`. The scheme picks the backend. We chose a URL over a setting per cloud because the backend, bucket and folder then travel together, and adding a backend adds a scheme rather than settings.
- Credentials, region and endpoint come only from each cloud's standard environment: Google's default credentials (including impersonation, so Launchbay has no impersonation setting of its own) and the AWS SDK's default configuration (`AWS_REGION`, `AWS_ENDPOINT_URL_S3`, ...). The only S3 option with no standard environment variable, path-style addressing, goes on the URL. Signing links is left to each cloud's library, which for GCS signs through the IAM credentials API when it has no key.
- Storage is optional. Without `ARTIFACT_BUCKET`, or when its bucket cannot be opened, the API and worker start without it: artifact records can still be read, uploading, completing an upload and deleting an artifact answer 501, and deploys get no artifact URLs. A malformed `ARTIFACT_BUCKET` is a configuration mistake and stops them from starting.
- See `docs/artifact-storage.md` for setting it up.

## Upload client
We will add a cli tool simply called "cli" which will be used to many things. For now, add the ability to upload artifacts to a version. It should take these parameters:
- version id
- artifact name
- path to artifact
- launchbay api endpoint
- api key for launchbay

If the artifact path is a folder, it should tar/gzip the folder into a temporary location and upload the resulting artifact. For now, lets add a max size of 50MB for artifacts.
