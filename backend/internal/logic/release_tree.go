package logic

import (
	"cmp"
	"errors"
	"fmt"
	"launchbay/ent"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
)

// ReleaseTreeWindow is how many existing release versions the release tree
// shows on its baseline unless the view asks for another number.
const ReleaseTreeWindow = 6

// ReleaseTreeMaxWindow is the most release versions a view may ask for.
const ReleaseTreeMaxWindow = 30

// ReleaseTreeFoldAfter is how long a pre-release line goes without a new
// build before it folds away into its base release's stub.
const ReleaseTreeFoldAfter = 14 * 24 * time.Hour

// ReleaseTreeView is which part of the release tree to lay out, and when.
type ReleaseTreeView struct {
	// Before pages the window back: when set, it holds the Releases newest
	// release versions strictly older than Before's release version. Nil is
	// the first page, the newest release versions.
	Before *semver.Version
	// Releases is how many existing release versions the window holds;
	// 0 means ReleaseTreeWindow.
	Releases int
	// Now is the time folding is measured from. Lines with no build in the
	// ReleaseTreeFoldAfter before it fold. The zero time folds nothing.
	Now time.Time
}

// ErrInvalidReleaseTreeBefore is returned for a before that is not a release
// version under the Ordering Rule.
var ErrInvalidReleaseTreeBefore = errors.New("before must be a release version")

// ParseReleaseTreeBefore reads before as the release version a page of the
// release tree ends before: prefix as the Ordering Rule has it, build metadata
// allowed and set aside, no pre-release part. It need not exist.
func ParseReleaseTreeBefore(rule OrderingRule, before string) (*semver.Version, error) {
	parsed := rule.ParseVersion(before)
	if parsed == nil || parsed.Prerelease() != "" {
		return nil, ErrInvalidReleaseTreeBefore
	}
	return parsed, nil
}

// ReleaseTree is an application's versions laid out as a release tree: a
// baseline of release versions, newest first, with the pre-release lines that
// branch from each.
type ReleaseTree struct {
	Columns []ReleaseColumn
	// OlderReleases is how many release versions are older than the window.
	OlderReleases int
	// OlderBefore is the before of the next older page: the core of the
	// window's oldest release version. Empty when OlderReleases is 0.
	OlderBefore string
	// NewerReleases is how many release versions are newer than the window.
	NewerReleases int
	// NewerBefore is the before of the next newer page, the core of the
	// release version above it; empty when that page is the first page.
	NewerBefore string
	live        LiveTargets
}

// LiveTargets are the deploy targets versions are the current version of, by
// version ID.
type LiveTargets map[int][]map[string]string

// LiveOn is the deploy targets v is the current version of, in a stable
// order, or none.
func (t ReleaseTree) LiveOn(v *ent.Version) []map[string]string {
	targets := slices.Clone(t.live[v.ID])
	slices.SortFunc(targets, func(a, b map[string]string) int {
		return strings.Compare(CombinationKey(a), CombinationKey(b))
	})
	return targets
}

// LiveDeployTargets is what each version is live on: the current versions of
// the valid combinations among current, by version ID. A current version of a
// target that is no longer a valid combination is not live anywhere that can
// be deployed to, so it does not count; nor does any, when there is no checker
// or its group permits nothing. A retired open value has no current version,
// and a deploy in flight is not current until it succeeds, so neither is seen
// here.
func LiveDeployTargets(checker *DeployTargetChecker, current []*ent.ApplicationCurrentVersion) LiveTargets {
	live := LiveTargets{}
	if checker == nil || !checker.PermitsAny() {
		return live
	}
	for _, cv := range current {
		if !checker.IsValidCombination(cv.DimensionCombination) {
			continue
		}
		live[cv.CurrentVersionID] = append(live[cv.CurrentVersionID], cv.DimensionCombination)
	}
	return live
}

// ReleaseColumn is one dot on the baseline: a release version, a base
// release that was never released but has pre-release lines branching from
// it, or the start: nothing released before, for the lines that have no base
// release.
type ReleaseColumn struct {
	// Core is the release version's major.minor.patch, without prefix or
	// build metadata. Empty for the start.
	Core string
	// Start is set on the start column, the oldest end of the baseline, from
	// which the pre-release lines with no base release rise. It has no
	// release version, does not count towards the window, and shows on the
	// oldest page, or pinned when one of its builds is live.
	Start bool
	// Release is the release version drawn on the baseline: of those that
	// differ only in build metadata, the newest by the Ordering Rule. Nil when
	// the base release was never released.
	Release *ent.Version
	// MetadataVariants are the other release versions with the same core,
	// newest first.
	MetadataVariants []*ent.Version
	// Lines are the pre-release lines whose base release this is, the line
	// with the most builds first.
	Lines []PreReleaseLine
	// Pinned is set on a column outside the window that is shown because it
	// holds a live version: its release version, one of its metadata
	// variants, or a build on one of its lines.
	Pinned bool
	// HiddenReleasesBefore is how many release versions the collapsed gap
	// between this column and the column before it hides: before a pinned
	// column, or before the window when a pinned column newer than it comes
	// first. 0 for the first column and within the window.
	HiddenReleasesBefore int
}

// Released reports whether the column's release version exists.
func (c ReleaseColumn) Released() bool {
	return c.Release != nil
}

// PreReleaseLine is the pre-release versions of one release version that
// share a line name.
type PreReleaseLine struct {
	// Name is the pre-release part with trailing all-numeric identifiers
	// dropped: `feat-x.1.2` is on line `feat-x`.
	Name string
	// ReleaseCore is the major.minor.patch of the release version these
	// builds will become.
	ReleaseCore string
	// Builds are the line's versions, oldest first by the Ordering Rule.
	Builds []*ent.Version
	// Folded is set on a line with no build created in the
	// ReleaseTreeFoldAfter before the view's Now and no live build: it is
	// drawn folded into its base release's "+N older lines" stub.
	Folded bool
}

// Newest is the line's newest build.
func (l PreReleaseLine) Newest() *ent.Version {
	return l.Builds[len(l.Builds)-1]
}

// PreReleaseLineName is the name of the pre-release line a pre-release part
// belongs to: its dot-separated identifiers with the trailing all-numeric ones
// dropped (`rc.1` is on `rc`, `feat-x.1.2` on `feat-x`). A pre-release part
// made only of numbers is on the line with the empty name.
func PreReleaseLineName(prerelease string) string {
	ids := strings.Split(prerelease, ".")
	end := len(ids)
	for end > 0 && isNumeric(ids[end-1]) {
		end--
	}
	return strings.Join(ids[:end], ".")
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// core is a version's major.minor.patch, the identity of a release version
// once prefix and build metadata are set aside.
type core struct {
	major, minor, patch uint64
}

func coreOf(v *semver.Version) core {
	return core{v.Major(), v.Minor(), v.Patch()}
}

func (c core) String() string {
	return fmt.Sprintf("%d.%d.%d", c.major, c.minor, c.patch)
}

func compareCores(a, b core) int {
	return cmp.Or(cmp.Compare(a.major, b.major), cmp.Compare(a.minor, b.minor), cmp.Compare(a.patch, b.patch))
}

// lineKey identifies a pre-release line: its name and the release version it
// will become. The same name on another release version is another line.
type lineKey struct {
	release core
	name    string
}

// BuildReleaseTree lays out versions as a release tree under rule.
//
// Versions that do not parse as semver under rule are left out, so under
// creation order the tree is empty. The baseline holds a window of
// view.Releases release versions (ReleaseTreeWindow by default), the newest
// or, with view.Before, the newest older than it, plus the base releases that
// were never released but have pre-release lines and fall among them (see
// windowCores). Each
// pre-release line hangs from its base release (see baseReleaseOf); lines
// whose base release falls outside the window are not drawn. Lines with no
// base release rise from a start column after the oldest release version,
// shown on the oldest page, when the window leaves no older release out.
//
// Columns outside the window, newer or older, that hold a version live on a
// deploy target are pinned: shown whatever the window, each after a collapsed
// gap counting the release versions left out between it and the column before
// it. Lines with no recent build fold unless live (see PreReleaseLine.Folded).
func BuildReleaseTree(versions []*ent.Version, rule OrderingRule, live LiveTargets, view ReleaseTreeView) ReleaseTree {
	ordered := OrderVersions(versions, rule)

	// Newest first, so the first version seen for a core is its release.
	releases := map[core]*ReleaseColumn{}
	var releaseCores []core // newest first
	lines := map[lineKey]*PreReleaseLine{}
	var lineOrder []lineKey // order of first appearance, newest first
	for i, v := range ordered.versions {
		parsed := ordered.keys[i].semver
		if parsed == nil {
			continue
		}
		c := coreOf(parsed)
		if parsed.Prerelease() == "" {
			if col, ok := releases[c]; ok {
				col.MetadataVariants = append(col.MetadataVariants, v)
				continue
			}
			releases[c] = &ReleaseColumn{Core: c.String(), Release: v, MetadataVariants: []*ent.Version{}}
			releaseCores = append(releaseCores, c)
			continue
		}
		key := lineKey{release: c, name: PreReleaseLineName(parsed.Prerelease())}
		line, ok := lines[key]
		if !ok {
			line = &PreReleaseLine{Name: key.name, ReleaseCore: c.String()}
			lines[key] = line
			lineOrder = append(lineOrder, key)
		}
		line.Builds = append(line.Builds, v)
	}

	// Hang each line from its base release, making a never-released column
	// for a base release that does not exist.
	columns := map[core]*ReleaseColumn{}
	for c, col := range releases {
		columns[c] = col
	}
	var start *ReleaseColumn // for lines with no base release
	for _, key := range lineOrder {
		var col *ReleaseColumn
		if base, ok := baseReleaseOf(key.release, releaseCores); !ok {
			if start == nil {
				start = &ReleaseColumn{Start: true, MetadataVariants: []*ent.Version{}}
			}
			col = start
		} else if col, ok = columns[base]; !ok {
			col = &ReleaseColumn{Core: base.String(), MetadataVariants: []*ent.Version{}}
			columns[base] = col
		}
		line := lines[key]
		slices.Reverse(line.Builds) // oldest first
		line.Folded = isStale(line.Builds, view.Now) && !slices.ContainsFunc(line.Builds, live.isLive)
		col.Lines = append(col.Lines, *line)
	}

	tree := ReleaseTree{Columns: []ReleaseColumn{}, live: live}
	size := view.windowSize()
	var shown []core
	shown, tree.NewerReleases, tree.OlderReleases = windowCores(columns, releaseCores, view.Before, size)
	if tree.OlderReleases > 0 {
		tree.OlderBefore = releaseCores[tree.NewerReleases+size-1].String()
	}
	if tree.NewerReleases > size {
		tree.NewerBefore = releaseCores[tree.NewerReleases-size-1].String()
	}
	inWindow := map[core]bool{}
	for _, c := range shown {
		inWindow[c] = true
	}
	for c, col := range columns {
		if !inWindow[c] && col.holdsLive(live) {
			col.Pinned = true
			shown = append(shown, c)
		}
	}
	slices.SortFunc(shown, func(a, b core) int { return compareCores(b, a) })
	drawn := make([]*ReleaseColumn, len(shown))
	for i, c := range shown {
		drawn[i] = columns[c]
		if i > 0 {
			drawn[i].HiddenReleasesBefore = releasesBetween(releaseCores, shown[i-1], c)
		}
	}
	// The start goes last, with the oldest page, or pinned after a gap when it
	// holds a live build.
	onPage := tree.OlderReleases == 0 && startOnPage(releaseCores, view.Before)
	if start != nil && (onPage || start.holdsLive(live)) {
		start.Pinned = !onPage
		if len(shown) > 0 {
			start.HiddenReleasesBefore = releasesOlderThan(releaseCores, shown[len(shown)-1])
		}
		drawn = append(drawn, start)
	}
	for _, col := range drawn {
		// The line with the most builds goes first; lineOrder already put the
		// line with the newest build first among equals.
		slices.SortStableFunc(col.Lines, func(a, b PreReleaseLine) int {
			return cmp.Compare(len(b.Builds), len(a.Builds))
		})
		if col.Lines == nil {
			col.Lines = []PreReleaseLine{}
		}
		tree.Columns = append(tree.Columns, *col)
	}
	return tree
}

func (live LiveTargets) isLive(v *ent.Version) bool {
	return len(live[v.ID]) > 0
}

// holdsLive reports whether any of the column's versions is live.
func (c *ReleaseColumn) holdsLive(live LiveTargets) bool {
	if c.Release != nil && live.isLive(c.Release) || slices.ContainsFunc(c.MetadataVariants, live.isLive) {
		return true
	}
	return slices.ContainsFunc(c.Lines, func(l PreReleaseLine) bool { return slices.ContainsFunc(l.Builds, live.isLive) })
}

// startOnPage reports whether the page ending before before reaches the start:
// it does unless before is older than every release version, which is past
// the oldest page.
func startOnPage(releaseCores []core, before *semver.Version) bool {
	if before == nil || len(releaseCores) == 0 {
		return true
	}
	return compareCores(releaseCores[len(releaseCores)-1], coreOf(before)) < 0
}

// releasesOlderThan counts the existing release versions older than c.
func releasesOlderThan(releaseCores []core, c core) int {
	n := 0
	for _, r := range releaseCores {
		if compareCores(r, c) < 0 {
			n++
		}
	}
	return n
}

// isStale reports whether no build was created in the ReleaseTreeFoldAfter
// before now. Creation, not the Ordering Rule, says how recent a build is.
func isStale(builds []*ent.Version, now time.Time) bool {
	cutoff := now.Add(-ReleaseTreeFoldAfter)
	return !slices.ContainsFunc(builds, func(v *ent.Version) bool { return !v.CreatedAt.Before(cutoff) })
}

// releasesBetween counts the existing release versions strictly between newer
// and older.
func releasesBetween(releaseCores []core, newer, older core) int {
	n := 0
	for _, c := range releaseCores {
		if compareCores(c, newer) < 0 && compareCores(c, older) > 0 {
			n++
		}
	}
	return n
}

// baseReleaseOf is the Base Release of the pre-releases of release: the patch
// predecessor when the patch is above 0, whether or not it exists; otherwise
// the newest existing release version older than release. existing is newest
// first. ok is false when there is no base release.
func baseReleaseOf(release core, existing []core) (core, bool) {
	if release.patch > 0 {
		return core{release.major, release.minor, release.patch - 1}, true
	}
	for _, c := range existing {
		if compareCores(c, release) < 0 {
			return c, true
		}
	}
	return core{}, false
}

// windowSize is how many existing release versions the view's window holds.
func (view ReleaseTreeView) windowSize() int {
	if view.Releases > 0 {
		return view.Releases
	}
	return ReleaseTreeWindow
}

// windowCores picks the columns the tree shows, newest first, and counts the
// release versions newer and older than the window. The window is the newest
// size existing release versions older than before (all when
// before is nil), and the never-released base releases between the oldest of
// them and before. So every column belongs to exactly one page: a
// never-released base release goes with the release versions above it, down
// to the next existing one. A never-released base release below the window's
// oldest belongs with the older releases, unless there are none: then it is
// shown too.
func windowCores(columns map[core]*ReleaseColumn, releaseCores []core, before *semver.Version, size int) (shown []core, newer, older int) {
	var upper *core
	if before != nil {
		c := coreOf(before)
		upper = &c
		for newer < len(releaseCores) && compareCores(releaseCores[newer], c) >= 0 {
			newer++
		}
	}
	candidates := releaseCores[newer:]
	var lowest *core // oldest release in the window, when older ones are left out
	if len(candidates) > size {
		lowest = &candidates[size-1]
		older = len(candidates) - size
	}
	shown = []core{}
	for c := range columns {
		if (upper == nil || compareCores(c, *upper) < 0) && (lowest == nil || compareCores(c, *lowest) >= 0) {
			shown = append(shown, c)
		}
	}
	slices.SortFunc(shown, func(a, b core) int { return compareCores(b, a) })
	return shown, newer, older
}
