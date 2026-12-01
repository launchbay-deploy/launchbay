package secrets

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolve_NarrowestScopeWins(t *testing.T) {
	entries := []Entry{
		{Scope: ScopeOrganization, Name: "DB_PASSWORD"},
		{Scope: ScopeApplicationGroup, Name: "DB_PASSWORD"},
		{Scope: ScopeApplication, Name: "DB_PASSWORD"},
	}

	winner := Resolve(entries, "DB_PASSWORD")
	require.NotNil(t, winner)
	assert.Equal(t, 2, *winner, "the application's own secret shadows the group's and the organization's")
}

func TestResolve_NoMatch(t *testing.T) {
	entries := []Entry{{Scope: ScopeApplication, Name: "DB_PASSWORD"}}

	assert.Nil(t, Resolve(entries, "OTHER"), "no secret by that name")
	assert.Nil(t, Resolve(nil, "DB_PASSWORD"))
}

func TestResolve_NamesAreIndependent(t *testing.T) {
	entries := []Entry{
		{Scope: ScopeOrganization, Name: "API_TOKEN"},
		{Scope: ScopeApplication, Name: "DB_PASSWORD"},
	}

	assert.Equal(t, 0, *Resolve(entries, "API_TOKEN"), "a narrower secret of another name shadows nothing")
	assert.Equal(t, 1, *Resolve(entries, "DB_PASSWORD"))
}

func TestResolveAll(t *testing.T) {
	entries := []Entry{
		{Scope: ScopeOrganization, Name: "DB_PASSWORD"},
		{Scope: ScopeApplication, Name: "DB_PASSWORD"},
		{Scope: ScopeOrganization, Name: "API_TOKEN"},
		{Scope: ScopeApplicationGroup, Name: "REGISTRY"},
	}

	assert.Equal(t, map[string]int{"DB_PASSWORD": 1, "API_TOKEN": 2, "REGISTRY": 3}, ResolveAll(entries))
	assert.Empty(t, ResolveAll(nil))
}

func TestShadowed_WiderScopesOfTheSameNameNarrowestFirst(t *testing.T) {
	entries := []Entry{
		{Scope: ScopeOrganization, Name: "DB_PASSWORD"},
		{Scope: ScopeApplication, Name: "DB_PASSWORD"},
		{Scope: ScopeApplicationGroup, Name: "DB_PASSWORD"},
		{Scope: ScopeApplicationGroup, Name: "OTHER"},
	}

	assert.Equal(t, []int{2, 0}, Shadowed(entries, "DB_PASSWORD"),
		"the winner hides the group's and then the organization's")
	assert.Empty(t, Shadowed(entries, "OTHER"), "a name only one scope holds shadows nothing")
	assert.Empty(t, Shadowed(entries, "MISSING"))
}
