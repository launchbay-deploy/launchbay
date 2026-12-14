package logic

import (
	"launchbay/ent"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The release tree (backend/CONTEXT.md: Release Version, Pre-release Line,
// Base Release) at its one seam: versions and an Ordering Rule in, columns,
// pre-release lines and builds out.

// columnCores lists each column's release version core, newest first.
func columnCores(tree ReleaseTree) []string {
	out := make([]string, len(tree.Columns))
	for i, c := range tree.Columns {
		out[i] = c.Core
	}
	return out
}

func TestReleaseTreeShowsTheSixNewestReleasesNewestFirst(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.0.0", 0),
		version("1.0.1", 1),
		version("1.1.0", 2),
		version("1.2.0", 3),
		version("1.10.0", 4),
		version("1.3.0", 5),
		version("1.4.0", 6),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.10.0", "1.4.0", "1.3.0", "1.2.0", "1.1.0", "1.0.1"}, columnCores(tree))
	for _, c := range tree.Columns {
		require.NotNil(t, c.Release, c.Core)
		assert.Equal(t, c.Core, c.Release.Version)
	}
}

// lineSummary is a line as "name→release: build, build", builds oldest first.
func lineSummary(l PreReleaseLine) string {
	return l.Name + "→" + l.ReleaseCore + ": " + strings.Join(names(l.Builds), ", ")
}

func linesOf(tree ReleaseTree, core string) []string {
	for _, c := range tree.Columns {
		if c.Core == core {
			out := []string{}
			for _, l := range c.Lines {
				out = append(out, lineSummary(l))
			}
			return out
		}
	}
	return nil
}

func columnOf(t *testing.T, tree ReleaseTree, core string) ReleaseColumn {
	t.Helper()
	for _, c := range tree.Columns {
		if c.Core == core {
			return c
		}
	}
	t.Fatalf("no column %s in %v", core, columnCores(tree))
	return ReleaseColumn{}
}

func TestPreReleaseLineNameDropsTrailingNumericIdentifiers(t *testing.T) {
	cases := map[string]string{
		"feat-x.1.2":                "feat-x",
		"rc.1":                      "rc",
		"rc":                        "rc",
		"feat-x.3":                  "feat-x",
		"fix-cron-retry-8cd9ee98.0": "fix-cron-retry-8cd9ee98",
		"beta.2.hotfix.1":           "beta.2.hotfix",
		"7":                         "",
	}
	for prerelease, want := range cases {
		assert.Equal(t, want, PreReleaseLineName(prerelease), prerelease)
	}
}

func TestReleaseTreeHangsAPatchPreReleaseFromItsPatchPredecessor(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.4.0", 0),
		version("1.4.1-feat-c.1", 1),
		version("1.4.1-feat-c.2", 2),
		version("1.4.1-rc.1", 3),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.4.0"}, columnCores(tree))
	assert.Equal(t, []string{
		"feat-c→1.4.1: 1.4.1-feat-c.1, 1.4.1-feat-c.2",
		"rc→1.4.1: 1.4.1-rc.1",
	}, linesOf(tree, "1.4.0"))
}

func TestReleaseTreeDrawsAMissingBaseReleaseAsNeverReleased(t *testing.T) {
	// 1.4.2's base release is 1.4.1 whether or not it exists.
	tree := BuildReleaseTree([]*ent.Version{
		version("1.4.0", 0),
		version("1.4.2-feat-a.1", 1),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.4.1", "1.4.0"}, columnCores(tree))
	missing := columnOf(t, tree, "1.4.1")
	assert.False(t, missing.Released())
	assert.Nil(t, missing.Release)
	assert.Equal(t, []string{"feat-a→1.4.2: 1.4.2-feat-a.1"}, linesOf(tree, "1.4.1"))
	assert.Empty(t, linesOf(tree, "1.4.0"))
}

func TestReleaseTreeHangsAPatchZeroPreReleaseFromTheNewestOlderRelease(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.9.0", 0),
		version("1.10.0", 1),
		version("1.9.3", 2),
		version("2.0.0", 3),
		version("2.0.0-rc.1", 4), // older than 2.0.0 itself
		version("2.1.0-beta.1", 5),
		version("1.11.0-feat-a.1", 6),
	}, semverRule, nil, ReleaseTreeView{})

	// Equal-length lines keep the one with the newest build first.
	assert.Equal(t, []string{
		"rc→2.0.0: 2.0.0-rc.1",
		"feat-a→1.11.0: 1.11.0-feat-a.1",
	}, linesOf(tree, "1.10.0"))
	assert.Equal(t, []string{"beta→2.1.0: 2.1.0-beta.1"}, linesOf(tree, "2.0.0"))
	assert.Empty(t, linesOf(tree, "1.9.3"))
}

// startLines lists the lines of the tree's start column, or nil when it has
// none.
func startLines(tree ReleaseTree) []string {
	for _, c := range tree.Columns {
		if c.Start {
			out := []string{}
			for _, l := range c.Lines {
				out = append(out, lineSummary(l))
			}
			return out
		}
	}
	return nil
}

func TestReleaseTreeDrawsAPatchZeroPreReleaseWithNoOlderReleaseFromTheStart(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.0.0-rc.1", 0),
		version("1.0.0-rc.2", 1),
	}, semverRule, nil, ReleaseTreeView{})

	require.Len(t, tree.Columns, 1)
	start := tree.Columns[0]
	assert.True(t, start.Start)
	assert.False(t, start.Released())
	assert.Empty(t, start.Core)
	assert.Equal(t, []string{"rc→1.0.0: 1.0.0-rc.1, 1.0.0-rc.2"}, startLines(tree))
}

func TestReleaseTreePutsTheStartColumnOldestAndOutsideTheWindowCount(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.0.0-rc.1", 0),
		version("1.0.0", 1),
		version("1.0.1", 2),
		version("1.1.0-beta.1", 3),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.1", "1.0.0", ""}, columnCores(tree))
	assert.True(t, tree.Columns[2].Start)
	assert.Equal(t, []string{"rc→1.0.0: 1.0.0-rc.1"}, startLines(tree))
	assert.Equal(t, []string{"beta→1.1.0: 1.1.0-beta.1"}, linesOf(tree, "1.0.1"))
	assert.Equal(t, 0, tree.OlderReleases)
}

func TestReleaseTreeHasNoStartColumnWithoutBaselessLines(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.0.0", 0),
		version("1.0.1-rc.1", 1),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.0"}, columnCores(tree))
}

func TestReleaseTreeSameLineNameOnAnotherReleaseIsAnotherLine(t *testing.T) {
	// feat-c rebased from 1.4.0 onto 1.4.1.
	tree := BuildReleaseTree([]*ent.Version{
		version("1.4.0", 0),
		version("1.4.1-feat-c.1", 1),
		version("1.4.1", 2),
		version("1.4.2-feat-c.2", 3),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"feat-c→1.4.2: 1.4.2-feat-c.2"}, linesOf(tree, "1.4.1"))
	assert.Equal(t, []string{"feat-c→1.4.1: 1.4.1-feat-c.1"}, linesOf(tree, "1.4.0"))
}

func TestReleaseTreeOrdersBuildsOldestFirstByTheOrderingRule(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.4.0", 0),
		version("1.4.1-feat-c.10", 1),
		version("1.4.1-feat-c.9", 2),
		version("1.4.1-feat-c.1.2", 3),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"feat-c→1.4.1: 1.4.1-feat-c.1.2, 1.4.1-feat-c.9, 1.4.1-feat-c.10"}, linesOf(tree, "1.4.0"))
	line := columnOf(t, tree, "1.4.0").Lines[0]
	assert.Equal(t, "1.4.1-feat-c.10", line.Newest().Version)
	assert.Equal(t, base.Add(time.Hour), line.Newest().CreatedAt)
}

func TestReleaseTreePutsTheLineWithTheMostBuildsFirst(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.4.0", 0),
		version("1.4.1-short.1", 1),
		version("1.4.1-long.1", 2),
		version("1.4.1-long.2", 3),
		version("1.4.1-long.3", 4),
		version("1.4.1-mid.1", 5),
		version("1.4.1-mid.2", 6),
	}, semverRule, nil, ReleaseTreeView{})

	got := linesOf(tree, "1.4.0")
	require.Len(t, got, 3)
	assert.True(t, strings.HasPrefix(got[0], "long→"), got[0])
	assert.True(t, strings.HasPrefix(got[1], "mid→"), got[1])
	assert.True(t, strings.HasPrefix(got[2], "short→"), got[2])
}

func TestReleaseTreeLeavesOutUnparsableVersions(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.4.0", 0),
		version("nightly-2026-01-01", 1),
		version("1.4.1-feat-c.1", 2),
		version("not.a.version-x", 3),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.4.0"}, columnCores(tree))
	assert.Equal(t, []string{"feat-c→1.4.1: 1.4.1-feat-c.1"}, linesOf(tree, "1.4.0"))
}

func TestReleaseTreeIsEmptyUnderCreationOrder(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{version("1.4.0", 0), version("1.4.1-rc.1", 1)}, creationRule, nil, ReleaseTreeView{})
	assert.Empty(t, tree.Columns)
}

func TestReleaseTreeStripsTheVersionPrefix(t *testing.T) {
	rule := OrderingRule{Semver: true, Prefix: "app-"}
	tree := BuildReleaseTree([]*ent.Version{
		version("app-1.4.0", 0),
		version("app-1.4.1-rc.1", 1),
		version("1.5.0", 2), // no prefix: does not parse
	}, rule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.4.0"}, columnCores(tree))
	assert.Equal(t, "app-1.4.0", columnOf(t, tree, "1.4.0").Release.Version)
	assert.Equal(t, []string{"rc→1.4.1: app-1.4.1-rc.1"}, linesOf(tree, "1.4.0"))
}

func TestReleaseTreeCollapsesReleasesThatDifferOnlyInBuildMetadata(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.4.0+build.1", 0),
		version("1.4.0+build.3", 2),
		version("1.4.0+build.2", 1),
		version("1.3.0", 3),
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.4.0", "1.3.0"}, columnCores(tree))
	col := columnOf(t, tree, "1.4.0")
	// Equal by semver, so the newest-created one is drawn.
	assert.Equal(t, "1.4.0+build.3", col.Release.Version)
	assert.Equal(t, []string{"1.4.0+build.2", "1.4.0+build.1"}, names(col.MetadataVariants))
	assert.Empty(t, columnOf(t, tree, "1.3.0").MetadataVariants)
}

func TestReleaseTreeShowsMissingBaseReleasesOnlyAmongTheWindow(t *testing.T) {
	// Seven releases, 1.0.0 .. 1.0.6 at patches 0,2,4,..: the window is the
	// six newest, 1.0.2 and up, so 1.0.0 is below it.
	tree := BuildReleaseTree([]*ent.Version{
		version("1.0.0", 0),
		version("1.0.2", 1),
		version("1.0.4", 2),
		version("1.0.6", 3),
		version("1.0.8", 4),
		version("1.0.10", 5),
		version("1.0.12", 6),
		version("1.0.2-below.1", 7),  // base 1.0.1: missing, below the window's oldest
		version("1.0.4-inside.1", 8), // base 1.0.3: missing, inside it
		version("1.0.15-above.1", 9), // base 1.0.14: missing, above the newest
		version("1.0.1-old.1", 10),   // base 1.0.0: exists, outside the window
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.14", "1.0.12", "1.0.10", "1.0.8", "1.0.6", "1.0.4", "1.0.3", "1.0.2"}, columnCores(tree))
	assert.False(t, columnOf(t, tree, "1.0.14").Released())
	assert.False(t, columnOf(t, tree, "1.0.3").Released())
}

func TestReleaseTreeShowsEveryMissingBaseReleaseWhenNoReleaseIsLeftOut(t *testing.T) {
	tree := BuildReleaseTree([]*ent.Version{
		version("1.0.5", 0),
		version("1.0.3-old.1", 1), // base 1.0.2, below the only release
	}, semverRule, nil, ReleaseTreeView{})

	assert.Equal(t, []string{"1.0.5", "1.0.2"}, columnCores(tree))
}
