# Step type registry
In addition to the internal standardlib, external step types can be added to the step type registry - this registry is maintained in a database table
Each entry should consist of:
- The name
- Version (name + version should enforce uniqueness)
- Input definition. Each input has a type, an optional default and whether its required or not. If it's not required it _must_ have a default
- The docker image to execute
- Docker image entrypoint and command to execute

Create a CRUD api for maintaining step registry


We already have an endpoint for returning the schema for validating a step sequence definition (step-sequence-schema).
When generating the schema, it should take into account both standardlib step type (such as stdlib.wait) in addition to those registered in the step type registry

The openapi schema should use the `discriminator` keyword to show valid inputs for each step type.