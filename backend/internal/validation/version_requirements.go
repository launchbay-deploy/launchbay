package validation

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/errors"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// ValidateVersionAgainstRequirements validates a version and its metadata against version requirements
// This validates version type and metadata, but not artifacts (use ValidateVersionArtifacts for artifact validation)
func ValidateVersionAgainstRequirements(version string, metadata map[string]interface{}, requirements *dto.VersionRequirements, checkArtifacts bool) error {
	if requirements == nil {
		return nil
	}

	// Validate version type
	if requirements.VersionType != nil {
		if err := validateVersionType(version, requirements.VersionType); err != nil {
			return err
		}
	}

	// Validate metadata requirements
	if requirements.VersionMetadataRequirements != nil {
		if err := validateMetadataRequirements(metadata, requirements.VersionMetadataRequirements); err != nil {
			return err
		}
	}

	if checkArtifacts && requirements.ArtifactRequirements != nil && len(requirements.ArtifactRequirements) > 0 {
		return errors.NewValidationError("need to create a draft version first and upload artifacts before publishing")
	}

	// Note: Artifact requirements are NOT validated here because we don't have access to the database
	// Use ValidateVersionArtifacts when you need to validate artifacts

	return nil
}

// ValidateVersionArtifacts validates a version including its artifacts against version requirements
// This should be called when you have a version entity and need to validate that all required artifacts exist
func ValidateVersionArtifacts(ctx context.Context, ver *ent.Version, requirements *dto.VersionRequirements) error {
	if requirements == nil {
		return nil
	}

	// Validate artifact requirements if specified
	if requirements.ArtifactRequirements != nil && len(requirements.ArtifactRequirements) > 0 {
		if err := validateArtifactRequirements(ctx, ver, requirements.ArtifactRequirements); err != nil {
			return err
		}
	}

	return nil
}

// validateArtifactRequirements validates that required artifacts exist and have been uploaded
func validateArtifactRequirements(ctx context.Context, ver *ent.Version, requirements []dto.ArtifactRequirement) error {
	// Load artifacts for this version
	artifacts, err := ver.QueryArtifacts().All(ctx)
	if err != nil {
		return errors.NewValidationErrorf("failed to load artifacts for version: %v", err)
	}

	// Build a map of artifact names to artifacts for quick lookup
	artifactMap := make(map[string]*ent.Artifact)
	for _, artifact := range artifacts {
		artifactMap[artifact.Name] = artifact
	}

	// Validate each requirement
	for _, req := range requirements {
		// Check if artifact is optional (defaults to required)
		optional := false
		if req.Optional != nil {
			optional = *req.Optional
		}

		artifact, exists := artifactMap[req.Name]

		// If artifact doesn't exist and it's required, fail validation
		if !exists {
			if !optional {
				return errors.NewValidationErrorf("required artifact '%s' is missing", req.Name)
			}
			continue
		}

		// If artifact exists, check that it has been uploaded (status = "ready")
		if artifact.Status != "ready" {
			if !optional {
				return errors.NewValidationErrorf("required artifact '%s' exists but has not been uploaded (status: %s)", req.Name, artifact.Status)
			}
		}
	}

	return nil
}

// validateVersionType validates that the version conforms to the version type requirements
func validateVersionType(version string, vt *dto.VersionType) error {
	// Check version type
	if vt.Type == "semver" {
		var versionToValidate string

		// If prefix is specified, ensure version starts with it and remove it for validation
		if vt.Prefix != nil && *vt.Prefix != "" {
			if !strings.HasPrefix(version, *vt.Prefix) {
				return errors.NewValidationErrorf("version must start with prefix '%s'", *vt.Prefix)
			}
			versionToValidate = strings.TrimPrefix(version, *vt.Prefix)
		} else {
			// No prefix specified - version must be pure semver without any prefix
			// Check that it doesn't start with 'v' or other common prefixes
			if len(version) > 0 && !isDigit(version[0]) {
				return errors.NewValidationError("version must be a valid semantic version without prefix (e.g., '1.0.0', not 'v1.0.0')")
			}
			versionToValidate = version
		}

		// Validate that the (possibly stripped) version is valid semver
		_, err := semver.NewVersion(versionToValidate)
		if err != nil {
			return errors.NewValidationErrorf("version must be a valid semantic version: %v", err)
		}
	}

	return nil
}

// isDigit checks if a byte is a digit (0-9)
func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// validateMetadataRequirements validates that the metadata conforms to the requirements
func validateMetadataRequirements(metadata map[string]interface{}, requirements []dto.VersionMetadataRequirement) error {
	if metadata == nil {
		metadata = make(map[string]interface{})
	}

	for _, req := range requirements {
		value, exists := metadata[req.Key]

		// Check if field is required
		optional := false
		if req.Optional != nil {
			optional = *req.Optional
		}

		if !exists {
			if !optional {
				return errors.NewValidationErrorf("required metadata field '%s' is missing", req.Key)
			}
			continue
		}

		// Validate type if specified
		expectedType := "string"
		if req.Type != nil {
			expectedType = *req.Type
		}

		if err := validateMetadataType(req.Key, value, expectedType); err != nil {
			return err
		}
	}

	return nil
}

// validateMetadataType validates that a metadata value is of the expected type
func validateMetadataType(key string, value interface{}, expectedType string) error {
	switch expectedType {
	case "string":
		if _, ok := value.(string); !ok {
			return errors.NewValidationErrorf("metadata field '%s' must be of type string", key)
		}
	// Add more types in the future as needed
	default:
		return errors.NewValidationErrorf("unsupported metadata type '%s' for field '%s'", expectedType, key)
	}

	return nil
}
