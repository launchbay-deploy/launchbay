package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDimensionConfig_ValidateDimensionValues(t *testing.T) {
	assert.NoError(t, (*DimensionConfig)(nil).ValidateDimensionValues())
	assert.NoError(t, (&DimensionConfig{Dimensions: map[string][]string{
		"environment": {"dev", "prod"},
		"region":      {"eu-west-1", "us-east"},
		"branch":      {},
	}}).ValidateDimensionValues())

	err := (&DimensionConfig{Dimensions: map[string][]string{"tier": {"dunk", "dunk", "dink", "dink"}}}).ValidateDimensionValues()
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), `dimension "tier" lists "dink", "dunk" more than once`)
	}

	err = (&DimensionConfig{Dimensions: map[string][]string{"tier": {"dunk", "dunk ", "My Value", "", "-x", "x-"}}}).ValidateDimensionValues()
	if assert.Error(t, err, "the same DNS label rule as an open value: no spaces, no uppercase, nothing empty") {
		assert.Contains(t, err.Error(), `dimension "tier" lists "", "-x", "My Value", "dunk ", "x-": a dimension value must be a DNS label`)
	}
}
