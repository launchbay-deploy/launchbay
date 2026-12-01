package logic

import (
	"cmp"
	"launchbay/ent"
	"slices"
	"time"

	"github.com/Masterminds/semver/v3"
)

// versionKey is everything the Ordering Rule needs to know about one version,
// computed once so that sorting never re-parses a version string.
type versionKey struct {
	semver    *semver.Version // nil when the rule is creation order or the string does not parse
	raw       string
	createdAt time.Time
}

func keyOf(v *ent.Version, useSemver bool) versionKey {
	k := versionKey{raw: v.Version, createdAt: v.CreatedAt}
	if useSemver {
		if parsed, err := semver.NewVersion(v.Version); err == nil {
			k.semver = parsed
		}
	}
	return k
}

// compareKeys applies the Ordering Rule: positive when a is newer than b,
// negative when older, zero when neither is newer than the other.
//
// Under semver, parsable versions are newer than any unparsable one, parsable
// versions compare as semver and unparsable ones compare as strings. Under
// creation order only the timestamps count.
func compareKeys(a, b versionKey, useSemver bool) int {
	if !useSemver {
		return a.createdAt.Compare(b.createdAt)
	}
	switch {
	case a.semver != nil && b.semver != nil:
		return a.semver.Compare(b.semver)
	case a.semver != nil:
		return 1
	case b.semver != nil:
		return -1
	default:
		return cmp.Compare(a.raw, b.raw)
	}
}

// OrderedVersions is a list of versions in the order the application's
// Ordering Rule gives them, newest first. Build it once per request and ask it
// every ordering question the request has.
type OrderedVersions struct {
	useSemver bool
	versions  []*ent.Version
	keys      []versionKey
}

// OrderVersions parses each version once and sorts the list newest first.
// The input is left untouched.
func OrderVersions(versions []*ent.Version, useSemver bool) *OrderedVersions {
	type entry struct {
		version *ent.Version
		key     versionKey
	}
	entries := make([]entry, len(versions))
	for i, v := range versions {
		entries[i] = entry{version: v, key: keyOf(v, useSemver)}
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		if c := compareKeys(b.key, a.key, useSemver); c != 0 {
			return c
		}
		// Neither is newer than the other; show the later-created one first.
		return b.key.createdAt.Compare(a.key.createdAt)
	})

	ordered := &OrderedVersions{
		useSemver: useSemver,
		versions:  make([]*ent.Version, len(entries)),
		keys:      make([]versionKey, len(entries)),
	}
	for i, e := range entries {
		ordered.versions[i] = e.version
		ordered.keys[i] = e.key
	}
	return ordered
}

// Versions returns every version, newest first.
func (o *OrderedVersions) Versions() []*ent.Version {
	return o.versions
}

// Latest returns the Latest Version, or nil when there are none.
func (o *OrderedVersions) Latest() *ent.Version {
	if len(o.versions) == 0 {
		return nil
	}
	return o.versions[0]
}

// NewerThan returns every version that is newer than v by the Ordering Rule,
// newest first. Equal versions are not newer. v need not be in the list: a
// target may be running a draft, and drafts are not published versions.
func (o *OrderedVersions) NewerThan(v *ent.Version) []*ent.Version {
	key := keyOf(v, o.useSemver)
	// The list is sorted newest first, so the versions newer than v are a
	// prefix of it. Find where that prefix ends: the first key that is not
	// newer than v's. The search compares in list order, newest first.
	end, _ := slices.BinarySearchFunc(o.keys, key, func(k, target versionKey) int {
		return compareKeys(target, k, o.useSemver)
	})
	return o.versions[:end]
}
