package logic

import (
	"launchbay/ent"
)

// VersionComparator answers the Ordering Rule for a single pair of versions.
// When a whole list is in hand, use OrderVersions instead: it parses each
// version once and answers every ordering question the list has.
type VersionComparator struct {
	useSemver bool
}

// NewVersionComparator creates a comparator for an application's Ordering
// Rule: semver when useSemver is true, creation order otherwise.
func NewVersionComparator(useSemver bool) *VersionComparator {
	return &VersionComparator{
		useSemver: useSemver,
	}
}

// IsNewer returns true if v1 is newer than v2 by the Ordering Rule. Equal
// versions are never newer than each other.
func (vc *VersionComparator) IsNewer(v1, v2 *ent.Version) bool {
	return compareKeys(keyOf(v1, vc.useSemver), keyOf(v2, vc.useSemver), vc.useSemver) > 0
}

// SortVersionsByNewest returns a new slice sorted newest first.
func (vc *VersionComparator) SortVersionsByNewest(versions []*ent.Version) []*ent.Version {
	return OrderVersions(versions, vc.useSemver).Versions()
}
