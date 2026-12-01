package dto

// VersionRequirements represents the complete version requirements structure for an application
type VersionRequirements struct {
	VersionType                 *VersionType                 `json:"version_type,omitempty" doc:"Version type configuration (e.g., semver with optional prefix)"`
	VersionMetadataRequirements []VersionMetadataRequirement `json:"version_metadata_requirements,omitempty" doc:"Requirements for version metadata fields"`
	ArtifactRequirements        []ArtifactRequirement        `json:"artifact_requirements,omitempty" doc:"Requirements for artifacts"`
}

// VersionType represents the version type configuration
type VersionType struct {
	_      struct{} `nullable:"true"`
	Type   string   `json:"type" doc:"Version type identifier (currently only 'semver' is supported)" enum:"semver" example:"semver"`
	Prefix *string  `json:"prefix,omitempty" doc:"Optional prefix that versions must start with (e.g., 'v')" example:"v"`
}

// VersionMetadataRequirement represents a requirement for a metadata field
type VersionMetadataRequirement struct {
	Key      string  `json:"key" minLength:"1" doc:"Metadata field key" example:"git_commit"`
	Type     *string `json:"type,omitempty" doc:"Metadata field type (defaults to 'string')" enum:"string" example:"string" default:"string"`
	Optional *bool   `json:"optional,omitempty" doc:"If true, the metadata field can be missing. If false or omitted, the field is required" example:"false" default:"false"`
}

type ArtifactRequirement struct {
	Name     string `json:"name" minLength:"1" doc:"Artifact name" example:"my-artifact"`
	Optional *bool  `json:"optional,omitempty" doc:"If true, the artifact can be missing. If false or omitted, the artifact is required" example:"false" default:"false"`
}
