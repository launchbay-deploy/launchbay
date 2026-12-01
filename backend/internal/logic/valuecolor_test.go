package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSuggestValueColorMatchesKeywords(t *testing.T) {
	cases := map[string]string{
		"prod":        ColorAmber,
		"production":  ColorAmber,
		"eu-prod":     ColorAmber,
		"staging":     ColorPurple,
		"stage":       ColorPurple,
		"canary":      ColorPink,
		"dev":         ColorBlue,
		"development": ColorBlue,
		"test":        ColorBlue,
		"qa":          ColorBlue,
		// No keyword: the caller decides, which is FillValueColors' job.
		"us-east":  "",
		"tenant-a": "",
		"":         "",
	}
	for value, want := range cases {
		assert.Equal(t, want, SuggestValueColor(value), "value %q", value)
	}
}

// "prod" wins over "dev" in a value containing both, because which environment
// a target is matters more than what it is called.
func TestSuggestValueColorPrefersProdOverDev(t *testing.T) {
	assert.Equal(t, ColorAmber, SuggestValueColor("devtools-prod"))
}

func TestFillValueColorsUsesKeywordsThenPalette(t *testing.T) {
	got := FillValueColors([]string{"dev", "staging", "prod"}, nil)

	assert.Equal(t, map[string]string{
		"dev":     ColorBlue,
		"staging": ColorPurple,
		"prod":    ColorAmber,
	}, got)
}

// Values with no keyword take palette colors in order, and never one that a
// keyword match in the same dimension already took.
func TestFillValueColorsGivesUnmatchedValuesUnusedColors(t *testing.T) {
	got := FillValueColors([]string{"us-east", "prod", "eu-west", "ap-south"}, nil)

	assert.Equal(t, ColorAmber, got["prod"], "keyword match keeps its color")

	unmatched := []string{got["us-east"], got["eu-west"], got["ap-south"]}
	seen := map[string]bool{}
	for _, color := range unmatched {
		require.True(t, IsValidValueColor(color), "got %q", color)
		assert.NotEqual(t, ColorAmber, color, "must not reuse the color prod took")
		assert.False(t, seen[color], "colors within a dimension must differ: %q twice", color)
		seen[color] = true
	}
}

// The point of storing colors: an existing assignment survives its dimension
// gaining, losing and reordering values around it.
func TestFillValueColorsKeepsExistingAssignments(t *testing.T) {
	existing := map[string]string{
		"prod":    ColorRed,
		"staging": ColorGreen,
		"gone":    ColorTeal,
	}

	got := FillValueColors([]string{"staging", "prod", "brand-new"}, existing)

	assert.Equal(t, ColorRed, got["prod"], "a deliberate color is not replaced by the keyword suggestion")
	assert.Equal(t, ColorGreen, got["staging"])
	assert.NotContains(t, got, "gone", "a value that no longer exists keeps no color")
	require.True(t, IsValidValueColor(got["brand-new"]))
	assert.NotEqual(t, ColorRed, got["brand-new"])
	assert.NotEqual(t, ColorGreen, got["brand-new"])
}

// A color that is not in the palette is treated as absent rather than kept,
// so a hand-edited config cannot put an unrenderable color into a response.
func TestFillValueColorsReplacesUnknownColors(t *testing.T) {
	got := FillValueColors([]string{"us-east"}, map[string]string{"us-east": "chartreuse"})

	require.True(t, IsValidValueColor(got["us-east"]), "got %q", got["us-east"])
}

func TestFillValueColorsCyclesWhenValuesOutnumberThePalette(t *testing.T) {
	values := make([]string, len(ValueColorPalette)+3)
	for i := range values {
		values[i] = string(rune('a' + i))
	}

	got := FillValueColors(values, nil)

	require.Len(t, got, len(values))
	for value, color := range got {
		assert.True(t, IsValidValueColor(color), "value %q got %q", value, color)
	}
}

func TestFillValueColorsIsStable(t *testing.T) {
	values := []string{"us-east", "us-west", "eu-west", "ap-south"}

	first := FillValueColors(values, nil)
	for i := 0; i < 20; i++ {
		assert.Equal(t, first, FillValueColors(values, nil), "run %d differed", i)
	}
}

func TestWithValueColorsFillsEveryDimension(t *testing.T) {
	config := &DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "prod"},
			"region":      {"us-east", "eu-west"},
		},
	}

	filled := config.WithValueColors()

	require.Len(t, filled.ValueColors, 2)
	assert.Equal(t, ColorBlue, filled.ValueColors["environment"]["dev"])
	assert.Equal(t, ColorAmber, filled.ValueColors["environment"]["prod"])
	for _, value := range []string{"us-east", "eu-west"} {
		assert.True(t, IsValidValueColor(filled.ValueColors["region"][value]))
	}

	assert.Nil(t, config.ValueColors, "the original config is not modified")
}

func TestValidateValueColors(t *testing.T) {
	base := func(colors map[string]map[string]string) *DimensionConfig {
		return &DimensionConfig{
			Dimensions:  map[string][]string{"environment": {"dev", "prod"}},
			ValueColors: colors,
		}
	}

	t.Run("accepts palette colors", func(t *testing.T) {
		err := base(map[string]map[string]string{
			"environment": {"prod": ColorAmber, "dev": ColorBlue},
		}).ValidateValueColors()
		assert.NoError(t, err)
	})

	t.Run("rejects a color outside the palette", func(t *testing.T) {
		err := base(map[string]map[string]string{
			"environment": {"prod": "chartreuse"},
		}).ValidateValueColors()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "chartreuse")
		assert.Contains(t, err.Error(), ColorAmber, "the error lists what is allowed")
	})

	t.Run("rejects a dimension the group does not have", func(t *testing.T) {
		err := base(map[string]map[string]string{
			"tenant": {"tenant-a": ColorBlue},
		}).ValidateValueColors()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "tenant")
	})

	t.Run("accepts a color for a value that no longer exists", func(t *testing.T) {
		// What a renamed value leaves behind. WithValueColors drops it; it is
		// not the caller's mistake to fix.
		err := base(map[string]map[string]string{
			"environment": {"staging": ColorPurple},
		}).ValidateValueColors()
		assert.NoError(t, err)
	})

	t.Run("accepts a config with no colors at all", func(t *testing.T) {
		assert.NoError(t, base(nil).ValidateValueColors())
		var nilConfig *DimensionConfig
		assert.NoError(t, nilConfig.ValidateValueColors())
	})
}
