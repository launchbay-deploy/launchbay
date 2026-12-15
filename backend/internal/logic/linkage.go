package logic

import (
	"launchbay/ent"
	"sort"
)

// Linkage is which versions of an application are the same build, by its
// Linkage Key (backend/CONTEXT.md): when exactly two versions share a value
// and one is a pre-release version and the other a release version, the
// pre-release became the release. Any other sharing of a value by two
// release versions, or by three versions or more, is a linkage conflict.
// Two pre-release versions sharing a value are neither.
type Linkage struct {
	became    map[*ent.Version]*ent.Version
	builtAs   map[*ent.Version]*ent.Version
	conflicts map[*ent.Version][]*ent.Version
}

// LinkVersions works out the linkage of versions, all of one application's,
// by their value for linkageKey. A version whose version string does not
// parse under rule is neither a pre-release nor a release, so it is never
// linked, but it still shares its value: with two others, they conflict.
func LinkVersions(versions []*ent.Version, rule OrderingRule, linkageKey string) Linkage {
	l := Linkage{
		became:    map[*ent.Version]*ent.Version{},
		builtAs:   map[*ent.Version]*ent.Version{},
		conflicts: map[*ent.Version][]*ent.Version{},
	}
	if linkageKey == "" {
		return l
	}
	byValue := map[string][]*ent.Version{}
	for _, v := range versions {
		if value, ok := MetadataValue(v.Metadata, linkageKey); ok {
			byValue[value] = append(byValue[value], v)
		}
	}
	for _, same := range byValue {
		if len(same) < 2 {
			continue
		}
		var pre, rel []*ent.Version
		for _, v := range same {
			parsed := rule.ParseVersion(v.Version)
			switch {
			case parsed == nil:
			case parsed.Prerelease() != "":
				pre = append(pre, v)
			default:
				rel = append(rel, v)
			}
		}
		switch {
		case len(same) == 2 && len(pre) == 1 && len(rel) == 1:
			l.became[pre[0]] = rel[0]
			l.builtAs[rel[0]] = pre[0]
		case len(same) > 2 || len(rel) == 2:
			newestFirst := append([]*ent.Version(nil), same...)
			sort.SliceStable(newestFirst, func(i, j int) bool {
				if !newestFirst[i].CreatedAt.Equal(newestFirst[j].CreatedAt) {
					return newestFirst[i].CreatedAt.After(newestFirst[j].CreatedAt)
				}
				return newestFirst[i].Version > newestFirst[j].Version
			})
			for _, v := range same {
				for _, other := range newestFirst {
					if other != v {
						l.conflicts[v] = append(l.conflicts[v], other)
					}
				}
			}
		}
	}
	return l
}

// Became is the release version the pre-release version v became, or nil.
func (l Linkage) Became(v *ent.Version) *ent.Version { return l.became[v] }

// BuiltAs is the pre-release version the release version v was built as,
// or nil.
func (l Linkage) BuiltAs(v *ent.Version) *ent.Version { return l.builtAs[v] }

// Conflicts are the other versions v shares its linkage value with when that
// is a linkage conflict, newest first; nil when it is not.
func (l Linkage) Conflicts(v *ent.Version) []*ent.Version { return l.conflicts[v] }
