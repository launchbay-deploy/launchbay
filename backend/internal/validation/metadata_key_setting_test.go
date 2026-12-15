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
	assert.Empty(t, CheckMetadataKeySetting(ShadingKey, "db", declaring("git_commit", "db"), KeySet))
	assert.Empty(t, CheckMetadataKeySetting(ShadingKey, "git_commit", declaring("git_commit", "db"), KeySet))
}

func TestNoShadingKeyIsAlwaysAccepted(t *testing.T) {
	assert.Empty(t, CheckMetadataKeySetting(ShadingKey, "", nil, KeySet))
	assert.Empty(t, CheckMetadataKeySetting(ShadingKey, "", declaring(), VersionRequirementsChanged))
}

func TestShadingKeyNotDeclaredIsRefusedAtTheShadingKey(t *testing.T) {
	problems := CheckMetadataKeySetting(ShadingKey, "chart", declaring("db"), KeySet)

	assert.Equal(t, []RequirementProblem{{
		Location: "body.shading_key",
		Message:  "the shading key 'chart' is not one of the version metadata keys the version requirements declare",
	}}, problems)
}

func TestShadingKeyIsRefusedWithoutVersionRequirements(t *testing.T) {
	problems := CheckMetadataKeySetting(ShadingKey, "db", nil, KeySet)

	assert.Len(t, problems, 1)
	assert.Equal(t, "body.shading_key", problems[0].Location)
}

func TestVersionRequirementsDroppingTheShadingKeyAreRefused(t *testing.T) {
	problems := CheckMetadataKeySetting(ShadingKey, "db", declaring("git_commit"), VersionRequirementsChanged)

	assert.Equal(t, []RequirementProblem{{
		Location: "body.version_requirements.version_metadata_requirements",
		Message:  "the version metadata key 'db' cannot be removed while it is the shading key; change the shading key in the same request",
	}}, problems)
}

func TestLinkageKeyIsCheckedLikeTheShadingKeyButBlamedOnItself(t *testing.T) {
	assert.Empty(t, CheckMetadataKeySetting(LinkageKey, "git_commit", declaring("db", "git_commit"), KeySet))

	assert.Equal(t, []RequirementProblem{{
		Location: "body.linkage_key",
		Message:  "the linkage key 'sha' is not one of the version metadata keys the version requirements declare",
	}}, CheckMetadataKeySetting(LinkageKey, "sha", declaring("db"), KeySet))

	assert.Equal(t, []RequirementProblem{{
		Location: "body.version_requirements.version_metadata_requirements",
		Message:  "the version metadata key 'git_commit' cannot be removed while it is the linkage key; change the linkage key in the same request",
	}}, CheckMetadataKeySetting(LinkageKey, "git_commit", declaring("db"), VersionRequirementsChanged))
}
