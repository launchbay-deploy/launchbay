package logic

import (
	"fmt"
	"launchbay/ent"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Ordering Rule (backend/CONTEXT.md): semver order when the application
// uses semver versioning, creation order otherwise. These tests pin the rule
// at the seam the application detail endpoint uses.

// semverRule and creationRule are the two Ordering Rules of an application
// without a version prefix.
var (
	semverRule   = OrderingRule{Semver: true}
	creationRule = OrderingRule{}
)

var base = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// version builds a version created the given number of hours after base, so
// creation order is visible in every test without wall-clock time.
func version(v string, hoursAfterBase int) *ent.Version {
	return &ent.Version{Version: v, CreatedAt: base.Add(time.Duration(hoursAfterBase) * time.Hour)}
}

func names(versions []*ent.Version) []string {
	out := make([]string, len(versions))
	for i, v := range versions {
		out[i] = v.Version
	}
	return out
}

func TestOrderVersionsSemverOrdersByVersionNotCreation(t *testing.T) {
	// 1.10.0 ships, then 1.9.1 as a hotfix on the older line, then a release
	// candidate for 2.0.0 which is older than 2.0.0 would be but newer than
	// everything shipped.
	ordered := OrderVersions([]*ent.Version{
		version("1.9.0", 0),
		version("1.10.0", 1),
		version("1.9.1", 2),
		version("2.0.0-rc.1", 3),
	}, semverRule)

	assert.Equal(t, []string{"2.0.0-rc.1", "1.10.0", "1.9.1", "1.9.0"}, names(ordered.Versions()))
	require.NotNil(t, ordered.Latest())
	assert.Equal(t, "2.0.0-rc.1", ordered.Latest().Version)
}

func TestOrderVersionsEmpty(t *testing.T) {
	ordered := OrderVersions(nil, semverRule)
	assert.Empty(t, ordered.Versions())
	assert.Nil(t, ordered.Latest())
}

func TestOrderVersionsDoesNotModifyInput(t *testing.T) {
	input := []*ent.Version{version("1.0.0", 0), version("2.0.0", 1)}
	OrderVersions(input, semverRule)
	assert.Equal(t, []string{"1.0.0", "2.0.0"}, names(input))
}

func TestOrderVersionsSemverPutsUnparsableVersionsLast(t *testing.T) {
	// Parsable versions first in semver order, then the rest by descending
	// string, so a stray build name never becomes the Latest Version.
	ordered := OrderVersions([]*ent.Version{
		version("release-2026.1", 0),
		version("1.2.0", 1),
		version("release-2025.9", 2),
		version("1.10.0", 3),
	}, semverRule)

	assert.Equal(t, []string{"1.10.0", "1.2.0", "release-2026.1", "release-2025.9"}, names(ordered.Versions()))
}

func TestOrderVersionsEqualVersionsOrderByCreationNewestFirst(t *testing.T) {
	// "1.0.0" and "v1.0.0" are the same semver. The later-created one sorts
	// first, but see TestNewerThanExcludesEqualVersions: neither is an
	// upgrade over the other.
	ordered := OrderVersions([]*ent.Version{
		version("1.0.0", 0),
		version("v1.0.0", 5),
		version("1.0.0", 2),
	}, semverRule)

	assert.Equal(t, []time.Time{base.Add(5 * time.Hour), base.Add(2 * time.Hour), base}, createdAts(ordered.Versions()))
}

func createdAts(versions []*ent.Version) []time.Time {
	out := make([]time.Time, len(versions))
	for i, v := range versions {
		out[i] = v.CreatedAt
	}
	return out
}

func TestNewerThanReturnsStrictlyNewerVersionsNewestFirst(t *testing.T) {
	current := version("1.9.1", 2)
	ordered := OrderVersions([]*ent.Version{
		version("1.9.0", 0),
		version("1.10.0", 1),
		current,
		version("2.0.0", 3),
	}, semverRule)

	assert.Equal(t, []string{"2.0.0", "1.10.0"}, names(ordered.NewerThan(current)))
	assert.Empty(t, ordered.NewerThan(version("2.0.0", 3)))
}

func TestNewerThanExcludesEqualVersions(t *testing.T) {
	ordered := OrderVersions([]*ent.Version{
		version("1.0.0", 0),
		version("v1.0.0", 5),
		version("1.0.1", 1),
	}, semverRule)

	assert.Equal(t, []string{"1.0.1"}, names(ordered.NewerThan(version("1.0.0", 0))))
}

func TestNewerThanWorksForAVersionOutsideTheList(t *testing.T) {
	// A target can be running a draft version, and drafts are not in the
	// published list. The answer must not depend on membership.
	ordered := OrderVersions([]*ent.Version{
		version("1.0.0", 0),
		version("1.2.0", 1),
		version("2.0.0", 2),
	}, semverRule)

	draft := version("1.1.0-draft.3", 9)
	assert.Equal(t, []string{"2.0.0", "1.2.0"}, names(ordered.NewerThan(draft)))
}

func TestOrderVersionsCreationOrderIgnoresVersionStrings(t *testing.T) {
	ordered := OrderVersions([]*ent.Version{
		version("2026-03-release", 0),
		version("9.9.9", 1),
		version("2026-02-release", 2),
	}, creationRule)

	assert.Equal(t, []string{"2026-02-release", "9.9.9", "2026-03-release"}, names(ordered.Versions()))
	assert.Equal(t, []string{"2026-02-release", "9.9.9"}, names(ordered.NewerThan(version("whatever", 0))))
	assert.Empty(t, ordered.NewerThan(version("whatever", 2)))
}

func TestIsNewerFollowsTheSameOrderingRule(t *testing.T) {
	semverOrder := NewVersionComparator(semverRule)
	assert.True(t, semverOrder.IsNewer(version("1.10.0", 0), version("1.9.1", 9)))
	assert.False(t, semverOrder.IsNewer(version("v1.0.0", 9), version("1.0.0", 0)), "equal versions are never newer")
	assert.True(t, semverOrder.IsNewer(version("0.0.1", 0), version("release-2026.1", 9)), "a parsable version is newer than any unparsable one")
	assert.True(t, semverOrder.IsNewer(version("release-2026.1", 0), version("release-2025.9", 9)), "unparsable versions compare as strings")

	creationOrder := NewVersionComparator(creationRule)
	assert.True(t, creationOrder.IsNewer(version("1.0.0", 1), version("2.0.0", 0)))
}

func TestSortVersionsByNewestUsesTheOrderingRule(t *testing.T) {
	sorted := NewVersionComparator(semverRule).SortVersionsByNewest([]*ent.Version{
		version("1.9.0", 0), version("1.10.0", 1), version("1.9.1", 2),
	})
	assert.Equal(t, []string{"1.10.0", "1.9.1", "1.9.0"}, names(sorted))
}

// Regression guard: the sort used to be a bubble sort that parsed
// both semver strings on every comparison, which took seconds at a few
// thousand versions. Parse-once and O(n log n) takes milliseconds at this size,
// so the budget is roughly a hundred times what the fix needs and far below
// what the old code took.
func TestOrderVersionsHandlesThousandsOfPreReleaseVersionsQuickly(t *testing.T) {
	const n = 5000
	versions := make([]*ent.Version, 0, n)
	for i := 0; i < n; i++ {
		var name string
		switch i % 3 {
		case 0:
			name = fmt.Sprintf("1.%d.%d", i/100, i%100)
		case 1:
			name = fmt.Sprintf("1.%d.%d-feat-fileupload-product.%d", i/100, i%100, i%17)
		default:
			name = fmt.Sprintf("1.%d.%d-rc.%d", i/100, i%100, i%5)
		}
		versions = append(versions, version(name, (i*7919)%n))
	}

	start := time.Now()
	ordered := OrderVersions(versions, semverRule)
	newest := ordered.Latest()
	for _, current := range versions[:100] {
		ordered.NewerThan(current)
	}
	elapsed := time.Since(start)

	require.NotNil(t, newest)
	// The highest patch number is generated as a pre-release, which semver
	// still ranks above the release of the patch below it.
	assert.Equal(t, "1.49.99-feat-fileupload-product.1", newest.Version)
	assert.Less(t, elapsed, time.Second, "ordering %d versions took %s", n, elapsed)
}

func TestOrderVersionsStripsTheConfiguredPrefixBeforeParsing(t *testing.T) {
	// With prefix "app-", every version carries it. Ordered as raw strings
	// "app-1.10.0" would sort below "app-1.9.1"; once the prefix is removed
	// they order by semver. A version without the prefix does not parse and
	// sorts below every one that does.
	rule := OrderingRule{Semver: true, Prefix: "app-"}
	ordered := OrderVersions([]*ent.Version{
		version("app-1.9.0", 0),
		version("app-1.10.0", 1),
		version("1.99.0", 2),
		version("app-1.9.1", 3),
		version("app-2.0.0-rc.1", 4),
	}, rule)

	assert.Equal(t, []string{"app-2.0.0-rc.1", "app-1.10.0", "app-1.9.1", "app-1.9.0", "1.99.0"}, names(ordered.Versions()))
	assert.Equal(t, []string{"app-2.0.0-rc.1", "app-1.10.0"}, names(ordered.NewerThan(version("app-1.9.1", 3))))
}

func TestIsNewerStripsTheConfiguredPrefix(t *testing.T) {
	// Downgrade detection asks this one pair question.
	rule := NewVersionComparator(OrderingRule{Semver: true, Prefix: "app-"})
	assert.True(t, rule.IsNewer(version("app-1.10.0", 0), version("app-1.9.1", 9)))
	assert.True(t, rule.IsNewer(version("app-0.0.1", 9), version("1.0.0", 0)), "a version without the prefix does not parse")
}

func TestParseVersion(t *testing.T) {
	cases := []struct {
		rule    OrderingRule
		version string
		want    string // "" when the version does not parse
	}{
		{OrderingRule{Semver: true}, "1.4.0", "1.4.0"},
		{OrderingRule{Semver: true}, "v1.4.0", "1.4.0"},
		{OrderingRule{Semver: true}, "app-1.4.0", ""},
		{OrderingRule{Semver: true, Prefix: "app-"}, "app-1.4.0", "1.4.0"},
		{OrderingRule{Semver: true, Prefix: "app-"}, "app-1.4.1-feat-x.3+b.7", "1.4.1-feat-x.3+b.7"},
		{OrderingRule{Semver: true, Prefix: "app-"}, "1.4.0", ""},
		{OrderingRule{Semver: true, Prefix: "app-"}, "app-", ""},
		{OrderingRule{Semver: true, Prefix: "v"}, "v1.4.0", "1.4.0"},
		{OrderingRule{Semver: true, Prefix: "v"}, "1.4.0", ""},
		{OrderingRule{Semver: false, Prefix: "app-"}, "app-1.4.0", ""},
	}
	for _, c := range cases {
		got := c.rule.ParseVersion(c.version)
		if c.want == "" {
			assert.Nil(t, got, "%+v %q", c.rule, c.version)
			continue
		}
		if assert.NotNil(t, got, "%+v %q", c.rule, c.version) {
			assert.Equal(t, c.want, got.String())
		}
	}
}
