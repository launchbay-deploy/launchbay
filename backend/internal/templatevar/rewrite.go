package templatevar

import (
	"strings"

	"launchbay/internal/secrets"

	"github.com/flosch/pongo2/v6"
)

// RewriteFlatNames rewrites a step sequence written for flat template
// variables to the namespaced ones, best-effort, and returns the rewritten
// copy. The document given is not modified. dimensions are the names the
// application's dimension group declares.
//
// Every string in the document is a template (keys are not), and in each one
// every name a template reads from the deploy context is moved to its
// namespace: in {{ }}, inside tags such as {% if %} and {% for %}, and in
// front of or as the argument of a filter. What a flat name meant decides
// where it goes, in the order a deploy used to resolve a clash:
//
//   - vars and secrets stay as they are
//   - a dimension becomes target.<name>
//   - version becomes version.name
//   - previous_version and deployed_by become deploy.<name>
//   - artifacts becomes version.artifacts
//   - anything else was version metadata, and becomes version.metadata.<name>
//
// Names a template binds for itself ({% for x in ... %}, {% with %},
// {% set %}, a macro's arguments, forloop) are left alone where they are
// bound. A string that does not parse as a template is left as it is, and so
// is everything inside {% comment %} and {% verbatim %} and the arguments of
// tags that do not take expressions ({% filter upper %}).
//
// It is not idempotent: a namespaced name is read as a flat one
// (target.env becomes version.metadata.target.env), so it is only for text
// written before namespaces. It is how an upgrade moves stored step sequences
// to the namespaces, once; see
// adr/target-variables/one-variable-model.md.
func RewriteFlatNames(document map[string]interface{}, dimensions []string) map[string]interface{} {
	if document == nil {
		return nil
	}
	r := rewriter{dimensions: map[string]bool{}}
	for _, name := range dimensions {
		r.dimensions[name] = true
	}
	return secrets.MapStrings(document, r.template)
}

type rewriter struct {
	dimensions map[string]bool
}

// namespaced is where a flat name a template read now lives, or "" when it
// stays as it is.
func (r rewriter) namespaced(name string) string {
	switch {
	case name == Vars || name == Secrets:
		return ""
	case r.dimensions[name]:
		return Target + "." + name
	case name == Version:
		return Version + ".name"
	case name == "previous_version" || name == "deployed_by":
		return Deploy + "." + name
	case name == "artifacts":
		return Version + ".artifacts"
	default:
		return Version + ".metadata." + name
	}
}

// template rewrites one string, or returns it unchanged when it is not a
// template the rewrite can read.
func (r rewriter) template(s string) string {
	if !strings.Contains(s, "{") {
		return s
	}
	refs, ok := referencesIn(s)
	if !ok {
		return s
	}
	var edits []edit
	for _, ref := range refs {
		if to := r.namespaced(ref.Root); to != "" {
			edits = append(edits, edit{token: ref.root, with: to})
		}
	}
	if len(edits) == 0 {
		return s
	}

	out, ok := apply(s, edits)
	if !ok {
		return s
	}
	// A rewrite that stops the template parsing would make it worse.
	if _, err := pongo2.FromString(out); err != nil {
		return s
	}
	return out
}

// edit replaces one identifier token with a namespaced name.
type edit struct {
	token *pongo2.Token
	with  string
}

// apply makes the edits, in the order the lexer produced them, which is the
// order they appear in s. Each token's position is its line and byte column;
// a token not found where its position says makes the whole rewrite give up.
func apply(s string, edits []edit) (string, bool) {
	lineStarts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}

	var out strings.Builder
	copied := 0
	for _, e := range edits {
		if e.token.Line < 1 || e.token.Line > len(lineStarts) {
			return "", false
		}
		at := lineStarts[e.token.Line-1] + e.token.Col - 1
		if at < copied || at+len(e.token.Val) > len(s) || s[at:at+len(e.token.Val)] != e.token.Val {
			return "", false
		}
		out.WriteString(s[copied:at])
		out.WriteString(e.with)
		copied = at + len(e.token.Val)
	}
	out.WriteString(s[copied:])
	return out.String(), true
}
