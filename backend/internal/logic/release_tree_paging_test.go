package logic

import (
	"fmt"
	"launchbay/ent"
	"testing"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Paging the release tree's window back through older release versions with
// before, and folding stale pre-release lines.

// releases is 1.0.0 .. 1.0.(n-1), created in that order, IDs 1 .. n, followed
// by extra.
func releases(n int, extra ...*ent.Version) []*ent.Version {
	versions := []*ent.Version{}
	for i := range n {
		versions = append(versions, version(fmt.Sprintf("1.0.%d", i), i))
	}
	return numbered(append(versions, extra...)...)
}

func before(v string) ReleaseTreeView {
	return ReleaseTreeView{Before: semver.MustParse(v)}
}

func TestReleaseTreeFirstPageSaysHowManyOlderReleasesThereAre(t *testing.T) {
	tree := BuildReleaseTree(releases(20), semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.19", "1.0.18", "1.0.17", "1.0.16", "1.0.15", "1.0.14"}, columnCores(tree))
	assert.Equal(t, 14, tree.OlderReleases)
	assert.Equal(t, "1.0.14", tree.OlderBefore)
	assert.Equal(t, 0, tree.NewerReleases)
}

func TestReleaseTreeBeforeShowsTheSixReleasesOlderThanIt(t *testing.T) {
	tree := BuildReleaseTree(releases(20), semverRule, nil, before("1.0.14"))

	assert.Equal(t, []string{"1.0.13", "1.0.12", "1.0.11", "1.0.10", "1.0.9", "1.0.8"}, columnCores(tree))
	assert.Equal(t, 8, tree.OlderReleases)
	assert.Equal(t, "1.0.8", tree.OlderBefore)
	assert.Equal(t, 6, tree.NewerReleases)
	assert.Empty(t, tree.NewerBefore, "six newer releases are the first page")
}

func TestReleaseTreeNewerBeforeGoesBackOnePage(t *testing.T) {
	tree := BuildReleaseTree(releases(20), semverRule, nil, before("1.0.8"))

	assert.Equal(t, []string{"1.0.7", "1.0.6", "1.0.5", "1.0.4", "1.0.3", "1.0.2"}, columnCores(tree))
	assert.Equal(t, 12, tree.NewerReleases)
	assert.Equal(t, "1.0.14", tree.NewerBefore)

	back := BuildReleaseTree(releases(20), semverRule, nil, before(tree.NewerBefore))
	assert.Equal(t, []string{"1.0.13", "1.0.12", "1.0.11", "1.0.10", "1.0.9", "1.0.8"}, columnCores(back))
}

func TestReleaseTreeLastPageHasNoOlderReleases(t *testing.T) {
	tree := BuildReleaseTree(releases(20), semverRule, nil, before("1.0.2"))

	assert.Equal(t, []string{"1.0.1", "1.0.0"}, columnCores(tree))
	assert.Equal(t, 0, tree.OlderReleases)
	assert.Empty(t, tree.OlderBefore)
	assert.Equal(t, 18, tree.NewerReleases)
	assert.Equal(t, "1.0.8", tree.NewerBefore)
}

func TestReleaseTreeBeforeNeedNotBeAnExistingRelease(t *testing.T) {
	// 1.0.5 is between releases; build metadata is set aside.
	versions := numbered(version("1.0.0", 0), version("1.0.4", 1), version("1.0.6", 2), version("1.0.8", 3))

	tree := BuildReleaseTree(versions, semverRule, nil, before("1.0.5+build.1"))

	assert.Equal(t, []string{"1.0.4", "1.0.0"}, columnCores(tree))
	assert.Equal(t, 2, tree.NewerReleases)
}

func TestReleaseTreeBeforeOlderThanEveryReleaseIsEmpty(t *testing.T) {
	tree := BuildReleaseTree(releases(3), semverRule, nil, before("0.1.0"))

	assert.Empty(t, tree.Columns)
	assert.Equal(t, 3, tree.NewerReleases)
	assert.Empty(t, tree.NewerBefore)
}

// Releases at even patches 1.0.0 .. 1.0.30, and on each a line of the next
// even patch, whose base release, the odd patch between them, was never
// released: 1.0.(p+2)-feat.1 hangs from the missing 1.0.(p+1).
func evenReleasesWithMissingBaseReleases() []*ent.Version {
	versions := []*ent.Version{}
	for p := 0; p <= 30; p += 2 {
		versions = append(versions, version(fmt.Sprintf("1.0.%d", p), p))
		versions = append(versions, version(fmt.Sprintf("1.0.%d-feat.1", p+2), p+1))
	}
	return numbered(versions...)
}

func TestReleaseTreeNeverReleasedBaseReleasesBelongToThePageOfTheReleaseBelowThem(t *testing.T) {
	versions := evenReleasesWithMissingBaseReleases()

	first := BuildReleaseTree(versions, semverRule, nil, ReleaseTreeView{})
	// The missing 1.0.31 is above the newest release and shows; 1.0.19 is
	// below the window's oldest, 1.0.20, so it waits for the next page.
	assert.Equal(t, []string{"1.0.31", "1.0.30", "1.0.29", "1.0.28", "1.0.27", "1.0.26", "1.0.25", "1.0.24", "1.0.23", "1.0.22", "1.0.21", "1.0.20"}, columnCores(first))
	assert.Equal(t, "1.0.20", first.OlderBefore)
	assert.Equal(t, 10, first.OlderReleases)

	// The missing 1.0.19 at the newer edge is on this page, the missing 1.0.7
	// at the older edge is not.
	second := BuildReleaseTree(versions, semverRule, nil, before(first.OlderBefore))
	assert.Equal(t, []string{"1.0.19", "1.0.18", "1.0.17", "1.0.16", "1.0.15", "1.0.14", "1.0.13", "1.0.12", "1.0.11", "1.0.10", "1.0.9", "1.0.8"}, columnCores(second))
	assert.False(t, columnOf(t, second, "1.0.19").Released())
	assert.Equal(t, "1.0.8", second.OlderBefore)
	assert.Equal(t, 4, second.OlderReleases)

	// The last page leaves no older release out, so every never-released base
	// release below its newest shows.
	last := BuildReleaseTree(versions, semverRule, nil, before(second.OlderBefore))
	assert.Equal(t, []string{"1.0.7", "1.0.6", "1.0.5", "1.0.4", "1.0.3", "1.0.2", "1.0.1", "1.0.0"}, columnCores(last))
	assert.Equal(t, 0, last.OlderReleases)
	assert.Empty(t, last.OlderBefore)
}

func TestReleaseTreePinsLiveColumnsNewerThanThePagedWindow(t *testing.T) {
	versions := releases(20)
	live := LiveTargets{
		versions[19].ID: {liveProdUS}, // 1.0.19, the newest
		versions[16].ID: {liveProdUS}, // 1.0.16
		versions[2].ID:  {liveProdUS}, // 1.0.2, older than the window
	}

	tree := BuildReleaseTree(versions, semverRule, live, before("1.0.12"))

	assert.Equal(t, []string{"1.0.19", "1.0.16", "1.0.11", "1.0.10", "1.0.9", "1.0.8", "1.0.7", "1.0.6", "1.0.2"}, columnCores(tree))
	assert.Equal(t, map[string]int{"1.0.19": 0, "1.0.16": 2, "1.0.2": 3}, pinnedCores(tree))
	// The window's first column follows a gap too: 1.0.15 .. 1.0.12.
	assert.Equal(t, 4, columnOf(t, tree, "1.0.11").HiddenReleasesBefore)
	assert.Equal(t, 0, columnOf(t, tree, "1.0.10").HiddenReleasesBefore)
}

func TestReleaseTreeShowsTheStartColumnOnlyOnTheOldestPage(t *testing.T) {
	versions := releases(10, version("1.0.0-rc.1", 10))

	first := BuildReleaseTree(versions, semverRule, nil, ReleaseTreeView{})
	assert.Nil(t, startLines(first))

	last := BuildReleaseTree(versions, semverRule, nil, before("1.0.4"))
	assert.Equal(t, []string{"1.0.3", "1.0.2", "1.0.1", "1.0.0", ""}, columnCores(last))
	assert.Equal(t, 0, last.OlderReleases)
	assert.Equal(t, []string{"rc→1.0.0: 1.0.0-rc.1"}, startLines(last))
}

func TestReleaseTreeFoldsAStaleStartLine(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{builtAgo("1.0.0-rc.1", 20*24*time.Hour)}, semverRule, nil, ReleaseTreeView{Now: now})

	require.Len(t, tree.Columns, 1)
	require.Len(t, tree.Columns[0].Lines, 1)
	assert.True(t, tree.Columns[0].Lines[0].Folded)
}

func TestParseReleaseTreeBefore(t *testing.T) {
	prefixed := OrderingRule{Semver: true, Prefix: "app-"}

	v, err := ParseReleaseTreeBefore(prefixed, "app-1.0.487")
	require.NoError(t, err)
	assert.Equal(t, "1.0.487", v.String())

	v, err = ParseReleaseTreeBefore(semverRule, "v1.2.3+build.4")
	require.NoError(t, err)
	assert.Equal(t, "1.2.3", coreOf(v).String())

	for _, bad := range []string{"1.0.487", "app-nightly", "app-1.0.487-rc.1"} {
		_, err := ParseReleaseTreeBefore(prefixed, bad)
		assert.Error(t, err, bad)
	}
	_, err = ParseReleaseTreeBefore(creationRule, "1.0.0")
	assert.Error(t, err, "nothing parses under creation order")
}

// Folding: a line with no build in the last 14 days folds, unless live.

var now = base.Add(1000 * time.Hour)

func builtAgo(v string, ago time.Duration) *ent.Version {
	return &ent.Version{Version: v, CreatedAt: now.Add(-ago)}
}

func foldedLines(tree ReleaseTree, core string) map[string]bool {
	out := map[string]bool{}
	for _, c := range tree.Columns {
		if c.Core == core {
			for _, l := range c.Lines {
				out[l.Name] = l.Folded
			}
		}
	}
	return out
}

const day = 24 * time.Hour

func TestReleaseTreeFoldsLinesWithNoBuildInFourteenDays(t *testing.T) {
	versions := numbered(
		builtAgo("1.0.0", 100*day),
		builtAgo("1.0.1-stale.1", 30*day),
		builtAgo("1.0.1-stale.2", 15*day),
		builtAgo("1.0.1-fresh.1", 30*day),
		builtAgo("1.0.1-fresh.2", 13*day),
		builtAgo("1.0.1-edge.1", 14*day), // exactly 14 days: still in
	)

	tree := BuildReleaseTree(versions, semverRule, nil, ReleaseTreeView{Now: now})

	assert.Equal(t, map[string]bool{"stale": true, "fresh": false, "edge": false}, foldedLines(tree, "1.0.0"))
}

func TestReleaseTreeNeverFoldsALiveLine(t *testing.T) {
	versions := numbered(
		builtAgo("1.0.0", 100*day),
		builtAgo("1.0.1-old.1", 60*day),
		builtAgo("1.0.1-old.2", 50*day),
	)
	live := LiveTargets{versions[1].ID: {liveProdUS}} // the older build

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{Now: now})

	assert.Equal(t, map[string]bool{"old": false}, foldedLines(tree, "1.0.0"))
}

func TestReleaseTreeFoldsByCreationNotByOrderingRule(t *testing.T) {
	// The newest build by semver was created long ago; a lower one recently.
	versions := numbered(
		builtAgo("1.0.0", 100*day),
		builtAgo("1.0.1-feat.9", 60*day),
		builtAgo("1.0.1-feat.2", day),
	)

	tree := BuildReleaseTree(versions, semverRule, nil, ReleaseTreeView{Now: now})

	assert.Equal(t, map[string]bool{"feat": false}, foldedLines(tree, "1.0.0"))
}

// The window holds view.Releases release versions instead of six when set.

func TestReleaseTreeWindowHoldsTheAskedNumberOfReleases(t *testing.T) {
	tree := BuildReleaseTree(releases(20), semverRule, nil, ReleaseTreeView{Releases: 9})

	assert.Equal(t, []string{"1.0.19", "1.0.18", "1.0.17", "1.0.16", "1.0.15", "1.0.14", "1.0.13", "1.0.12", "1.0.11"}, columnCores(tree))
	assert.Equal(t, 11, tree.OlderReleases)
	assert.Equal(t, "1.0.11", tree.OlderBefore)
}

func TestReleaseTreePagesByTheAskedNumberOfReleases(t *testing.T) {
	second := BuildReleaseTree(releases(20), semverRule, nil, ReleaseTreeView{Before: semver.MustParse("1.0.11"), Releases: 9})
	assert.Equal(t, []string{"1.0.10", "1.0.9", "1.0.8", "1.0.7", "1.0.6", "1.0.5", "1.0.4", "1.0.3", "1.0.2"}, columnCores(second))
	assert.Equal(t, 2, second.OlderReleases)
	assert.Equal(t, "1.0.2", second.OlderBefore)
	assert.Equal(t, 9, second.NewerReleases)
	assert.Empty(t, second.NewerBefore, "nine newer releases are the first page")

	last := BuildReleaseTree(releases(20), semverRule, nil, ReleaseTreeView{Before: semver.MustParse("1.0.2"), Releases: 9})
	assert.Equal(t, []string{"1.0.1", "1.0.0"}, columnCores(last))
	assert.Equal(t, 0, last.OlderReleases)
	assert.Empty(t, last.OlderBefore)
	assert.Equal(t, 18, last.NewerReleases)
	assert.Equal(t, "1.0.11", last.NewerBefore)
}

func TestReleaseTreeWindowOfOneRelease(t *testing.T) {
	tree := BuildReleaseTree(releases(3), semverRule, nil, ReleaseTreeView{Releases: 1})
	assert.Equal(t, []string{"1.0.2"}, columnCores(tree))
	assert.Equal(t, 2, tree.OlderReleases)
	assert.Equal(t, "1.0.2", tree.OlderBefore)

	next := BuildReleaseTree(releases(3), semverRule, nil, ReleaseTreeView{Before: semver.MustParse("1.0.1"), Releases: 1})
	assert.Equal(t, []string{"1.0.0"}, columnCores(next))
	assert.Equal(t, 2, next.NewerReleases)
	assert.Equal(t, "1.0.2", next.NewerBefore)
}

func TestReleaseTreeWindowWiderThanTheReleasesShowsThemAllAndTheStart(t *testing.T) {
	tree := BuildReleaseTree(releases(5, version("1.0.0-rc.1", 5)), semverRule, nil, ReleaseTreeView{Releases: 30})

	assert.Equal(t, []string{"1.0.4", "1.0.3", "1.0.2", "1.0.1", "1.0.0", ""}, columnCores(tree), "the start last")
	assert.Equal(t, 0, tree.OlderReleases)
	assert.Empty(t, tree.OlderBefore)
	assert.NotNil(t, startLines(tree))
}

func TestReleaseTreeNeverReleasedBaseReleasesFollowTheAskedWindow(t *testing.T) {
	// Even releases 1.0.0 .. 1.0.30; four of them reach down to 1.0.24, and
	// the missing 1.0.23 below it waits for the next page.
	first := BuildReleaseTree(evenReleasesWithMissingBaseReleases(), semverRule, nil, ReleaseTreeView{Releases: 4})
	assert.Equal(t, []string{"1.0.31", "1.0.30", "1.0.29", "1.0.28", "1.0.27", "1.0.26", "1.0.25", "1.0.24"}, columnCores(first))
	assert.Equal(t, "1.0.24", first.OlderBefore)
	assert.Equal(t, 12, first.OlderReleases)
}

func TestReleaseTreePinsLiveColumnsOutsideTheAskedWindow(t *testing.T) {
	versions := releases(20)
	live := LiveTargets{versions[2].ID: {liveProdUS}} // 1.0.2

	tree := BuildReleaseTree(versions, semverRule, live, ReleaseTreeView{Releases: 10})

	assert.Equal(t, []string{"1.0.19", "1.0.18", "1.0.17", "1.0.16", "1.0.15", "1.0.14", "1.0.13", "1.0.12", "1.0.11", "1.0.10", "1.0.2"}, columnCores(tree))
	assert.Equal(t, map[string]int{"1.0.2": 7}, pinnedCores(tree))
}
