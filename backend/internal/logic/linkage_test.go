package logic

import (
	"launchbay/ent"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// The Linkage Key (backend/CONTEXT.md) at its seam: versions, an Ordering
// Rule and the key in; which pre-release became which release, and which
// versions conflict, out.

// linked is a version with the given value for the "commit" metadata key.
func linked(v string, hoursAfterBase int, commit any) *ent.Version {
	out := version(v, hoursAfterBase)
	if commit != nil {
		out.Metadata = map[string]interface{}{"commit": commit}
	}
	return out
}

// linkageSummary describes every version's linkage as "version→became",
// "version←built as" or "version!conflict, conflict", in the order given.
func linkageSummary(l Linkage, versions []*ent.Version) []string {
	var out []string
	for _, v := range versions {
		if b := l.Became(v); b != nil {
			out = append(out, v.Version+"→"+b.Version)
		}
		if b := l.BuiltAs(v); b != nil {
			out = append(out, v.Version+"←"+b.Version)
		}
		if cs := l.Conflicts(v); len(cs) > 0 {
			s := v.Version + "!"
			for i, c := range cs {
				if i > 0 {
					s += ", "
				}
				s += c.Version
			}
			out = append(out, s)
		}
	}
	return out
}

func TestLinkage(t *testing.T) {
	cases := []struct {
		name     string
		versions []*ent.Version
		key      string
		want     []string
	}{
		{
			name: "a pre-release and a release sharing a value are linked",
			versions: []*ent.Version{
				linked("1.4.1-feat-c.1", 0, "a1"),
				linked("1.4.1-feat-c.2", 1, "b2"),
				linked("1.4.1", 2, "b2"),
			},
			key:  "commit",
			want: []string{"1.4.1-feat-c.2→1.4.1", "1.4.1←1.4.1-feat-c.2"},
		},
		{
			name: "whatever their version numbers",
			versions: []*ent.Version{
				linked("1.4.1-feat-c.2", 0, "b2"),
				linked("1.4.2", 1, "b2"),
			},
			key:  "commit",
			want: []string{"1.4.1-feat-c.2→1.4.2", "1.4.2←1.4.1-feat-c.2"},
		},
		{
			name: "no linkage key, no links",
			versions: []*ent.Version{
				linked("1.4.1-feat-c.2", 0, "b2"),
				linked("1.4.1", 1, "b2"),
			},
			key:  "",
			want: nil,
		},
		{
			name: "versions without a value are linked to nothing",
			versions: []*ent.Version{
				linked("1.4.1-feat-c.2", 0, nil),
				linked("1.4.1", 1, nil),
				linked("1.4.2-feat-d.1", 2, ""),
				linked("1.4.2", 3, ""),
			},
			key:  "commit",
			want: nil,
		},
		{
			name: "two pre-releases sharing a value are neither linked nor in conflict",
			versions: []*ent.Version{
				linked("1.4.1-feat-c.3", 0, "c3"),
				linked("1.4.1-feat-c.4", 1, "c3"),
			},
			key:  "commit",
			want: nil,
		},
		{
			name: "two releases sharing a value conflict",
			versions: []*ent.Version{
				linked("1.4.1", 0, "c3"),
				linked("1.4.2", 1, "c3"),
			},
			key:  "commit",
			want: []string{"1.4.1!1.4.2", "1.4.2!1.4.1"},
		},
		{
			name: "three versions sharing a value conflict, each naming the others newest first",
			versions: []*ent.Version{
				linked("1.4.1-feat-c.3", 0, "c3"),
				linked("1.4.1-fix-d.1", 1, "c3"),
				linked("1.4.1", 2, "c3"),
			},
			key: "commit",
			want: []string{
				"1.4.1-feat-c.3!1.4.1, 1.4.1-fix-d.1",
				"1.4.1-fix-d.1!1.4.1, 1.4.1-feat-c.3",
				"1.4.1!1.4.1-fix-d.1, 1.4.1-feat-c.3",
			},
		},
		{
			// Versions created before the key was required have no value,
			// or an empty one: they neither link nor conflict, and the
			// pairs and conflicts around them are as they would be without
			// them.
			name: "versions without a value, as before the key was required, leave the others alone",
			versions: []*ent.Version{
				version("1.4.0", 0),
				linked("1.4.1-feat-c.1", 1, nil),
				{Version: "1.4.1-feat-c.2", CreatedAt: base.Add(2 * time.Hour), Metadata: map[string]interface{}{"commit": nil}},
				{Version: "1.4.1-feat-c.3", CreatedAt: base.Add(3 * time.Hour), Metadata: map[string]interface{}{"other": "c3"}},
				linked("1.4.1-feat-c.4", 4, "c4"),
				linked("1.4.1", 5, "c4"),
				linked("1.4.2-fix-d.1", 6, ""),
				linked("1.4.2", 7, ""),
				linked("1.4.3", 8, "d1"),
				linked("1.4.4", 9, "d1"),
				version("1.4.5", 10),
			},
			key: "commit",
			want: []string{
				"1.4.1-feat-c.4→1.4.1",
				"1.4.1←1.4.1-feat-c.4",
				"1.4.3!1.4.4",
				"1.4.4!1.4.3",
			},
		},
		{
			name: "a non-string value links by its JSON",
			versions: []*ent.Version{
				linked("1.4.1-feat-c.2", 0, float64(7)),
				linked("1.4.1", 1, float64(7)),
			},
			key:  "commit",
			want: []string{"1.4.1-feat-c.2→1.4.1", "1.4.1←1.4.1-feat-c.2"},
		},
		{
			name: "a version that does not parse is linked to nothing but still counts",
			versions: []*ent.Version{
				linked("nightly", 0, "n1"),
				linked("1.4.1", 1, "n1"),
				linked("1.4.2-feat-e.1", 2, "e1"),
				linked("nightly-2", 3, "e1"),
				linked("1.4.2", 4, "e1"),
			},
			key: "commit",
			want: []string{
				"1.4.2-feat-e.1!1.4.2, nightly-2",
				"nightly-2!1.4.2, 1.4.2-feat-e.1",
				"1.4.2!nightly-2, 1.4.2-feat-e.1",
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := LinkVersions(c.versions, semverRule, c.key)
			assert.Equal(t, c.want, linkageSummary(l, c.versions))
		})
	}
}
