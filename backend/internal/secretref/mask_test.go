package secretref

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMasker_ReplacesEveryOccurrence(t *testing.T) {
	m := NewMasker([]string{"hunter2", "tok-abc"})

	assert.Equal(t, "pw=*** again ***", m.Mask("pw=hunter2 again hunter2"))
	assert.Equal(t, "url=postgres://app:***@db?token=***", m.Mask("url=postgres://app:hunter2@db?token=tok-abc"))
	assert.Equal(t, "nothing here", m.Mask("nothing here"))
}

func TestMasker_LongerValuesFirst(t *testing.T) {
	// If "abc" were masked before "abcdef", the longer value would be left as
	// "***def" and leak its tail.
	m := NewMasker([]string{"abc", "abcdef"})
	assert.Equal(t, "*** and ***", m.Mask("abcdef and abc"))
}

func TestMasker_IgnoresEmptyAndDuplicateValues(t *testing.T) {
	m := NewMasker([]string{"", "x", "x"})
	assert.Equal(t, "a***b", m.Mask("axb"))
	assert.Equal(t, "plain", m.Mask("plain"), "an empty value must not mask between every character")
}

func TestMasker_Lines(t *testing.T) {
	m := NewMasker([]string{"hunter2"})
	assert.Equal(t, []string{"a ***", "b", "*** ***"}, m.MaskLines([]string{"a hunter2", "b", "hunter2 hunter2"}))
	assert.Nil(t, m.MaskLines(nil))
}

func TestMasker_NothingToMask(t *testing.T) {
	m := NewMasker(nil)
	assert.Equal(t, "as is", m.Mask("as is"))
	lines := []string{"one", "two"}
	assert.Equal(t, lines, m.MaskLines(lines))
}
