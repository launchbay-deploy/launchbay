package logic

import (
	"launchbay/ent"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Live versions on the release tree: which deploy targets each version is the
// current version of, and the columns pinned after a gap because they hold a
// live version outside the window.

// numbered gives each version an ID, in order from 1, the way the database
// would, so live targets can name them.
func numbered(versions ...*ent.Version) []*ent.Version {
	for i, v := range versions {
		v.ID = i + 1
	}
	return versions
}

// tenReleases is 1.0.0 .. 1.0.9, IDs 1 .. 10: the window is 1.0.9 .. 1.0.4.
func tenReleases(extra ...*ent.Version) []*ent.Version {
	versions := []*ent.Version{}
	for i := range 10 {
		versions = append(versions, version("1.0."+string(rune('0'+i)), i))
	}
	return numbered(append(versions, extra...)...)
}

func pinnedCores(tree ReleaseTree) map[string]int {
	out := map[string]int{}
	for _, c := range tree.Columns {
		if c.Pinned {
			out[c.Core] = c.HiddenReleasesBefore
		}
	}
	return out
}

var liveProdUS = map[string]string{"environment": "prod", "region": "us"}

func TestReleaseTreePinsALiveReleaseOutsideTheWindowAfterAGap(t *testing.T) {
	versions := tenReleases()
	live := LiveTargets{versions[1].ID: {liveProdUS}} // 1.0.1

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.9", "1.0.8", "1.0.7", "1.0.6", "1.0.5", "1.0.4", "1.0.1"}, columnCores(tree))
	// The gap hides 1.0.3 and 1.0.2.
	assert.Equal(t, map[string]int{"1.0.1": 2}, pinnedCores(tree))
	assert.Equal(t, []map[string]string{liveProdUS}, tree.LiveOn(columnOf(t, tree, "1.0.1").Release))
}

func TestReleaseTreePinsTheBaseReleaseOfALivePreReleaseOutsideTheWindow(t *testing.T) {
	// 1.0.3-feat-x builds hang from 1.0.2, which is outside the window.
	versions := tenReleases(version("1.0.3-feat-x.1", 10), version("1.0.3-feat-x.2", 11))
	live := LiveTargets{versions[10].ID: {liveProdUS}}

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.9", "1.0.8", "1.0.7", "1.0.6", "1.0.5", "1.0.4", "1.0.2"}, columnCores(tree))
	assert.Equal(t, map[string]int{"1.0.2": 1}, pinnedCores(tree))
	assert.Equal(t, []string{"feat-x→1.0.3: 1.0.3-feat-x.1, 1.0.3-feat-x.2"}, linesOf(tree, "1.0.2"))
	line := columnOf(t, tree, "1.0.2").Lines[0]
	assert.Equal(t, []map[string]string{liveProdUS}, tree.LiveOn(line.Builds[0]))
	assert.Empty(t, tree.LiveOn(line.Builds[1]))
}

func TestReleaseTreeCountsTheGapBeforeEachPinnedColumn(t *testing.T) {
	versions := tenReleases()
	live := LiveTargets{
		versions[0].ID: {{"environment": "prod"}}, // 1.0.0
		versions[2].ID: {{"environment": "dev"}},  // 1.0.2
		versions[3].ID: {{"environment": "qa"}},   // 1.0.3: right below the window
	}

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.9", "1.0.8", "1.0.7", "1.0.6", "1.0.5", "1.0.4", "1.0.3", "1.0.2", "1.0.0"}, columnCores(tree))
	assert.Equal(t, map[string]int{"1.0.3": 0, "1.0.2": 0, "1.0.0": 1}, pinnedCores(tree))
}

func TestReleaseTreePinsTheStartColumnOfALiveBaselessPreReleaseAfterAGap(t *testing.T) {
	versions := tenReleases(version("1.0.0-rc.1", 10))
	live := LiveTargets{versions[10].ID: {liveProdUS}}

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.9", "1.0.8", "1.0.7", "1.0.6", "1.0.5", "1.0.4", ""}, columnCores(tree))
	start := tree.Columns[6]
	assert.True(t, start.Start)
	assert.True(t, start.Pinned)
	// The gap hides 1.0.3 .. 1.0.0.
	assert.Equal(t, 4, start.HiddenReleasesBefore)
	assert.Equal(t, 4, tree.OlderReleases)
}

func TestReleaseTreeDoesNotPinALiveVersionInsideTheWindow(t *testing.T) {
	versions := tenReleases()
	live := LiveTargets{versions[9].ID: {liveProdUS}} // 1.0.9

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{})

	assert.Len(t, tree.Columns, ReleaseTreeWindow)
	assert.Empty(t, pinnedCores(tree))
	assert.Equal(t, []map[string]string{liveProdUS}, tree.LiveOn(columnOf(t, tree, "1.0.9").Release))
}

func TestReleaseTreePinsAColumnWhoseMetadataVariantIsLive(t *testing.T) {
	versions := tenReleases(version("1.0.1+build.0", -1)) // older than 1.0.1 by creation
	live := LiveTargets{versions[10].ID: {liveProdUS}}

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{})

	require.Contains(t, pinnedCores(tree), "1.0.1")
	col := columnOf(t, tree, "1.0.1")
	assert.Equal(t, []string{"1.0.1+build.0"}, names(col.MetadataVariants))
	assert.Equal(t, []map[string]string{liveProdUS}, tree.LiveOn(col.MetadataVariants[0]))
}

func TestReleaseTreeListsAVersionsLiveTargetsInAStableOrder(t *testing.T) {
	versions := tenReleases()
	prodEU := map[string]string{"environment": "prod", "region": "eu"}
	live := LiveTargets{versions[9].ID: {liveProdUS, prodEU}}

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{})

	assert.Equal(t, []map[string]string{prodEU, liveProdUS}, tree.LiveOn(versions[9]))
}

func TestLiveDeployTargetsCountsOnlyValidCombinations(t *testing.T) {
	checker := checkerFor([]map[string]string{liveProdUS, {"environment": "staging", "region": "us"}})
	current := []*ent.ApplicationCurrentVersion{
		{CurrentVersionID: 1, DimensionCombination: liveProdUS},
		{CurrentVersionID: 1, DimensionCombination: map[string]string{"environment": "staging", "region": "us"}},
		{CurrentVersionID: 2, DimensionCombination: map[string]string{"environment": "prod", "region": "eu"}}, // no longer permitted
		{CurrentVersionID: 3, DimensionCombination: map[string]string{}},                                      // names no target
	}

	live := LiveDeployTargets(checker, current)

	assert.Equal(t, LiveTargets{1: {liveProdUS, {"environment": "staging", "region": "us"}}}, live)
}

func TestLiveDeployTargetsCountsNothingForAGroupThatPermitsNothing(t *testing.T) {
	current := []*ent.ApplicationCurrentVersion{{CurrentVersionID: 1, DimensionCombination: liveProdUS}}

	assert.Empty(t, LiveDeployTargets(checkerFor(nil), current))
	assert.Empty(t, LiveDeployTargets(nil, current))
}
