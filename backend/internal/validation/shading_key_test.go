package validation

import (
	"launchbay/internal/dto"
	"testing"

	"github.com/stretchr/testify/assert"
)

func declaring(keys ...string) *dto.VersionRequirements {
	optional := true
	vr := &dto.VersionRequirements{}
	for i, key := range keys {
		req := dto.VersionMetadataRequirement{Key: key}
		if i%2 == 1 {
			req.Optional = &optional
		}
		vr.VersionMetadataRequirements = append(vr.VersionMetadataRequirements, req)
	}
	return vr
}

func TestShadingKeyNamingADeclaredKeyIsAccepted(t *testing.T) {
	assert.Empty(t, CheckShadingKey("db", declaring("git_commit", "db"), ShadingKeySet))
	assert.Empty(t, CheckShadingKey("git_commit", declaring("git_commit", "db"), ShadingKeySet))
}

func TestNoShadingKeyIsAlwaysAccepted(t *testing.T) {
	assert.Empty(t, CheckShadingKey("", nil, ShadingKeySet))
	assert.Empty(t, CheckShadingKey("", declaring(), VersionRequirementsChanged))
}

func TestShadingKeyNotDeclaredIsRefusedAtTheShadingKey(t *testing.T) {
	problems := CheckShadingKey("chart", declaring("db"), ShadingKeySet)

	assert.Equal(t, []RequirementProblem{{
		Location: "body.shading_key",
		Message:  "the shading key 'chart' is not one of the version metadata keys the version requirements declare",
	}}, problems)
}

func TestShadingKeyIsRefusedWithoutVersionRequirements(t *testing.T) {
	problems := CheckShadingKey("db", nil, ShadingKeySet)

	assert.Len(t, problems, 1)
	assert.Equal(t, "body.shading_key", problems[0].Location)
}

func TestVersionRequirementsDroppingTheShadingKeyAreRefused(t *testing.T) {
	problems := CheckShadingKey("db", declaring("git_commit"), VersionRequirementsChanged)

	assert.Equal(t, []RequirementProblem{{
		Location: "body.version_requirements.version_metadata_requirements",
		Message:  "the version metadata key 'db' cannot be removed while it is the shading key; change the shading key in the same request",
	}}, problems)
}
