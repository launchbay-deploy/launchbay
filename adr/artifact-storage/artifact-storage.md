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
- For now we will only support Google Cloud Storage. We will add S3 (and s3-compatible) support later.
- Storage is optional. An installation turns it on with `GCS_BUCKET_NAME` (and `GCS_IMPERSONATE_SERVICE_ACCOUNT` to sign URLs as a service account; otherwise Google's default credentials). Without a bucket, or when storage cannot be initialised, the API and worker start without it: artifact records can still be read, uploading, completing an upload and deleting an artifact answer 501, and deploys get no artifact URLs.

## Upload client
We will add a cli tool simply called "cli" which will be used to many things. For now, add the ability to upload artifacts to a version. It should take these parameters:
- version id
- artifact name
- path to artifact
- launchbay api endpoint
- api key for launchbay

If the artifact path is a folder, it should tar/gzip the folder into a temporary location and upload the resulting artifact. For now, lets add a max size of 50MB for artifacts.
