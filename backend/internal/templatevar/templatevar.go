// Package templatevar is the template variables a deploy's steps read: which
// namespaces there are, the context a deploy renders with, and the rewrite
// that moved step sequences from flat names to the namespaces.
//
// Every template variable lives under one namespace that says where it came
// from, and nothing user-defined is a top-level name, so no dimension,
// metadata key or artifact name can collide with another source. See
// adr/target-variables/one-variable-model.md.
package templatevar

import "launchbay/internal/targetvar"

// The namespaces, the only top-level names in a deploy's context.
const (
	// Target holds the deploy target's dimension values, by dimension name.
	Target = "target"
	// Version holds the version: its name, metadata and artifacts.
	Version = "version"
	// Deploy holds facts about the deploy itself.
	Deploy = "deploy"
	// Vars holds the target variables, resolved for the deploy target.
	Vars = targetvar.Namespace
	// Secrets is how a step names a secret. It is never in the context:
	// references are replaced before rendering.
	Secrets = "secrets"
	// Inputs is reserved for step sequence inputs. Nothing puts it
	// in the context yet.
	Inputs = "inputs"
)

// DeployContext is what a deploy's steps can read, before it is laid out as
// template variables.
type DeployContext struct {
	// Target is the deploy target's dimension values.
	Target map[string]string
	// VersionName is the version being deployed.
	VersionName string
	// Metadata is the version's metadata.
	Metadata map[string]interface{}
	// ArtifactURLs is a download URL for each of the version's artifacts the
	// step sequence asks for, by artifact name.
	ArtifactURLs map[string]string
	// PreviousVersion is the version the deploy replaces on its target, or
	// empty on the first deploy there.
	PreviousVersion string
	// DeployedBy is the username of the user who started the deploy, or
	// empty when an API key or a trigger did.
	DeployedBy string
	// Vars is the target variables' values for the deploy target.
	Vars map[string]string
}

// Variables lays the context out as the template variables a step reads:
//
//	target.<dimension>
//	version.name, version.metadata.<key>, version.artifacts.<name>.url
//	deploy.previous_version, deploy.deployed_by
//	vars.<name>
//
// Every namespace and every field of version and deploy is present, empty
// when there is nothing in it, so a normal state such as a first deploy
// never reads as a missing variable. Vars is the map given, not a copy.
func (c DeployContext) Variables() map[string]any {
	target := make(map[string]any, len(c.Target))
	for name, value := range c.Target {
		target[name] = value
	}
	metadata := make(map[string]any, len(c.Metadata))
	for key, value := range c.Metadata {
		metadata[key] = value
	}
	artifacts := make(map[string]any, len(c.ArtifactURLs))
	for name, url := range c.ArtifactURLs {
		artifacts[name] = map[string]any{"url": url}
	}
	vars := c.Vars
	if vars == nil {
		vars = map[string]string{}
	}
	return map[string]any{
		Target: target,
		Version: map[string]any{
			"name":      c.VersionName,
			"metadata":  metadata,
			"artifacts": artifacts,
		},
		Deploy: map[string]any{
			"previous_version": c.PreviousVersion,
			"deployed_by":      c.DeployedBy,
		},
		Vars: vars,
	}
}
