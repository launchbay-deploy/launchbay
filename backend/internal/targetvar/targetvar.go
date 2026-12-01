// Package targetvar holds the shape an application's target variables are
// stored in. It is a leaf package so the ent schema can use it as a typed JSON
// column; what may be saved is decided in the logic package.
//
// See Target Variable in backend/CONTEXT.md and
// adr/target-variables/target-variables.md.
package targetvar

// TargetVariable is a named value an application's steps can read, whose
// value depends on the deploy target. The JSON names are what is kept in the
// database.
type TargetVariable struct {
	Name    string  `json:"name"`
	Entries []Entry `json:"entries"`
}

// Entry is one value of a target variable and the deploy targets it applies
// to. Dimensions names those targets the way a deployment requirement rule's
// match does (see logic.MatchesDeployTarget): a dimension it does not name
// matches anything, so an entry naming none is the default.
//
// An entry holds either a literal Value or the name of a Secret, never both:
// an entry with a Secret is a secret entry, and its Value is unused. All
// entries of one target variable are the same kind. See Secret Entry in
// backend/CONTEXT.md and adr/target-variables/one-variable-model.md.
type Entry struct {
	Dimensions map[string][]string `json:"dimensions,omitempty"`
	Value      string              `json:"value"`
	Secret     string              `json:"secret,omitempty"`
	Priority   int                 `json:"priority"`
}

// IsSecret reports whether the entry names a secret rather than holding a
// literal.
func (e Entry) IsSecret() bool { return e.Secret != "" }

// SameValue reports whether two entries give a deploy the same thing: the same
// literal, or the same secret name. Entries of different kinds never do.
func (e Entry) SameValue(other Entry) bool {
	return e.Value == other.Value && e.Secret == other.Secret
}

// IsSecretValued reports whether the target variable's entries name secrets.
// Its entries are all one kind (a save mixing them is refused), so the first
// one decides; a variable with no entries is not secret-valued.
func (v TargetVariable) IsSecretValued() bool {
	return len(v.Entries) > 0 && v.Entries[0].IsSecret()
}

const (
	// DefaultPriority is an entry's priority when none is given.
	DefaultPriority = 50
	// MinPriority and MaxPriority bound an entry's priority. Higher wins.
	MinPriority = 0
	MaxPriority = 99
)

// Namespace is the name a deploy keeps its resolved target variables under
// among its variables, so a step reads one as {{ vars.NAME }}. It is one of
// the template variable namespaces (see package templatevar).
const Namespace = "vars"
