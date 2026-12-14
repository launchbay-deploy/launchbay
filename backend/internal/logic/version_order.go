package logic

import (
	"cmp"
	"launchbay/ent"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
)

// OrderingRule is how an application decides which of two versions is newer:
// semver order when Semver is set, creation order otherwise. Prefix is the
// version prefix from the application's version requirements; under semver it
// is removed before a version is parsed.
type OrderingRule struct {
	Semver bool
	Prefix string
}

// ParseVersion parses version as semver the way the Ordering Rule does, or
// returns nil when it does not parse. With a configured prefix the version
// must start with it and what follows is parsed; without one a leading "v" is
// tolerated. Under creation order nothing parses. Every reading of a version
// as semver for ordering goes through here.
func (r OrderingRule) ParseVersion(version string) *semver.Version {
	if !r.Semver {
		return nil
	}
	rest, ok := strings.CutPrefix(version, r.Prefix)
	if !ok || rest == "" {
		return nil
	}
	parsed, err := semver.NewVersion(rest)
	if err != nil {
		return nil
	}
	return parsed
}

// versionKey is everything the Ordering Rule needs to know about one version,
// computed once so that sorting never re-parses a version string.
type versionKey struct {
	semver    *semver.Version // nil when the rule is creation order or the string does not parse
	raw       string
	createdAt time.Time
}

func keyOf(v *ent.Version, rule OrderingRule) versionKey {
	return versionKey{semver: rule.ParseVersion(v.Version), raw: v.Version, createdAt: v.CreatedAt}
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
	rule     OrderingRule
	versions []*ent.Version
	keys     []versionKey
}

// OrderVersions parses each version once and sorts the list newest first.
// The input is left untouched.
func OrderVersions(versions []*ent.Version, rule OrderingRule) *OrderedVersions {
	type entry struct {
		version *ent.Version
		key     versionKey
	}
	entries := make([]entry, len(versions))
	for i, v := range versions {
		entries[i] = entry{version: v, key: keyOf(v, rule)}
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		if c := compareKeys(b.key, a.key, rule.Semver); c != 0 {
			return c
		}
		// Neither is newer than the other; show the later-created one first.
		return b.key.createdAt.Compare(a.key.createdAt)
	})

	ordered := &OrderedVersions{
		rule:     rule,
		versions: make([]*ent.Version, len(entries)),
		keys:     make([]versionKey, len(entries)),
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
	key := keyOf(v, o.rule)
	// The list is sorted newest first, so the versions newer than v are a
	// prefix of it. Find where that prefix ends: the first key that is not
	// newer than v's. The search compares in list order, newest first.
	end, _ := slices.BinarySearchFunc(o.keys, key, func(k, target versionKey) int {
		return compareKeys(target, k, o.rule.Semver)
	})
	return o.versions[:end]
}
