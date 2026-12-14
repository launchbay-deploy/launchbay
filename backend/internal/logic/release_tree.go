package logic

import (
	"cmp"
	"fmt"
	"launchbay/ent"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// ReleaseTreeWindow is how many existing release versions the release tree
// shows on its baseline.
const ReleaseTreeWindow = 6

// ReleaseTree is an application's versions laid out as a release tree: a
// baseline of release versions, newest first, with the pre-release lines that
// branch from each.
type ReleaseTree struct {
	Columns []ReleaseColumn
}

// ReleaseColumn is one dot on the baseline: a release version, or a base
// release that was never released but has pre-release lines branching from
// it.
type ReleaseColumn struct {
	// Core is the release version's major.minor.patch, without prefix or
	// build metadata.
	Core string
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
// creation order the tree is empty. The baseline holds the newest
// ReleaseTreeWindow release versions, plus the base releases that were never
// released but have pre-release lines and fall among them (see windowCores). Each pre-release
// line hangs from its base release (see baseReleaseOf); lines whose base
// release falls outside the window, or who have none, are not drawn.
func BuildReleaseTree(versions []*ent.Version, rule OrderingRule) ReleaseTree {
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
	for _, key := range lineOrder {
		base, ok := baseReleaseOf(key.release, releaseCores)
		if !ok {
			continue
		}
		col, ok := columns[base]
		if !ok {
			col = &ReleaseColumn{Core: base.String(), MetadataVariants: []*ent.Version{}}
			columns[base] = col
		}
		line := lines[key]
		slices.Reverse(line.Builds) // oldest first
		col.Lines = append(col.Lines, *line)
	}

	tree := ReleaseTree{Columns: []ReleaseColumn{}}
	for _, c := range windowCores(columns, releaseCores) {
		col := columns[c]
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

// windowCores picks the columns the tree shows, newest first: the newest
// ReleaseTreeWindow existing release versions, and the never-released base
// releases newer than the oldest of them. A never-released base release below
// that belongs with the older releases, unless there are none: then it is
// shown too.
func windowCores(columns map[core]*ReleaseColumn, releaseCores []core) []core {
	var lowest *core // oldest release in the window, when older ones are left out
	if len(releaseCores) > ReleaseTreeWindow {
		lowest = &releaseCores[ReleaseTreeWindow-1]
	}
	shown := []core{}
	for c := range columns {
		if lowest == nil || compareCores(c, *lowest) >= 0 {
			shown = append(shown, c)
		}
	}
	slices.SortFunc(shown, func(a, b core) int { return compareCores(b, a) })
	return shown
}
