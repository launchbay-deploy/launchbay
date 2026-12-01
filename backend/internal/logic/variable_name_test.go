package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInvalidVariableNames(t *testing.T) {
	assert.Empty(t, InvalidVariableNames([]string{"environment", "cloud_provider", "Region2", "_x"}))
	assert.Equal(t,
		[]string{`"build.number"`, `"cloud-provider"`, `"has space"`},
		InvalidVariableNames([]string{"ok", "has space", "cloud-provider", "build.number"}))
	assert.Equal(t, []string{`""`}, InvalidVariableNames([]string{""}))
}

func TestValidateVariableNames(t *testing.T) {
	assert.NoError(t, ValidateVariableNames("dimension", []string{"environment"}))

	err := ValidateVariableNames("dimension", []string{"environment", "cloud-provider"})
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), `"cloud-provider" does not`)
		assert.Contains(t, err.Error(), "letters, digits and underscores")
		assert.Contains(t, err.Error(), "dimension")
		assert.NotContains(t, err.Error(), `"environment"`)
	}
}

func TestDimensionConfig_ValidateDimensionNames(t *testing.T) {
	assert.NoError(t, (*DimensionConfig)(nil).ValidateDimensionNames())
	assert.NoError(t, (&DimensionConfig{Dimensions: map[string][]string{"environment": {"stuff-duff"}}}).ValidateDimensionNames(),
		"a dash in a value is fine; only names become variables")
	assert.Error(t, (&DimensionConfig{Dimensions: map[string][]string{"cloud-provider": {"aws"}}}).ValidateDimensionNames())
}
