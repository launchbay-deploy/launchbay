# Artifact Access in Deploy

When executing a deploy, the artifact should be available for use. It will be present in the form of a downloadable url, which the deploy script can use.
The download url should be a presigned url that can be downloaded for a limited time without any special tools or authentication.

## Implementation
There is currently an `Input` field in `DeployOperation struct`. We will add an `Artifacts` field to this struct as well.
That field consists of the following:
```json
{
  "name": "<artifact-name>"
}
```

We might expand on this later.

For each artifact in the list, when preparing the deploy operation we will generate a presigned url for the artifact. It will be added to the template-renderable variables under the name `artifacts.<artifact-name>.url`. (Since [one variable model](../target-variables/one-variable-model.md), a step reads it as `version.artifacts.<artifact-name>.url`.)