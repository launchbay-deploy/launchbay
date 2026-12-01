package templatevar

import (
	"strings"
	_ "unsafe" // for go:linkname

	"launchbay/internal/secrets"

	"github.com/flosch/pongo2/v6"
)

// lex is pongo2's own lexer. pongo2 does not export it, and finding
// references needs its tokens and their positions rather than a parsed
// template, so it is linked to directly. A pongo2 upgrade that renames or
// reshapes it fails the build rather than changing what is found; the tests
// pin the behaviour.
//
//go:linkname lex github.com/flosch/pongo2/v6.lex
func lex(name string, input string) ([]*pongo2.Token, *pongo2.Error)

// Reference is one read of a template variable from the deploy context: a
// name a template does not bind for itself, in {{ }}, inside a tag, or as a
// filter's argument.
type Reference struct {
	// Path is where the string holding it sits in the document, dotted with
	// [i] for list positions, as secrets.Reference paths are.
	Path string
	// Root is the top-level name read, such as target or version.
	Root string
	// Attributes are the names read from it in turn: target.environment has
	// [environment], version.artifacts["app"].url has [artifacts app url].
	Attributes []string
	// Default is set when a default or default_if_none filter follows it,
	// which says the author expects it may be missing.
	Default bool
	// InTag is set for a read in a tag's arguments ({% if x %}), where a
	// missing name is meaningful rather than a mistake.
	InTag bool
	// Guarded is set for a read inside an {% if %} or {% elif %} branch whose
	// condition tests the same name and is only true when it is there (no
	// not, or or !=): it is only rendered where the condition found it.
	Guarded bool

	root *pongo2.Token
}

// Name is the reference as dotted text: version.metadata.git_sha.
func (r Reference) Name() string {
	return strings.Join(append([]string{r.Root}, r.Attributes...), ".")
}

// Optional reports whether the template itself says the reference may be
// missing: by a default filter, inside a tag, or guarded by an {% if %}.
func (r Reference) Optional() bool {
	return r.Default || r.InTag || r.Guarded
}

// FindReferences is every template variable read in every string of a step
// sequence (or any JSON-shaped value), in document order. Keys are not
// templates and are not read. A string that does not parse as a template has
// no references: rendering it fails whatever it reads.
func FindReferences(document map[string]interface{}) []Reference {
	var refs []Reference
	secrets.WalkStrings(document, func(path, value string) {
		found, _ := referencesIn(value)
		for _, ref := range found {
			ref.Path = path
			refs = append(refs, ref)
		}
	})
	return refs
}

// referencesIn is every reference in one template. ok is false when s is not
// a template that parses.
func referencesIn(s string) (refs []Reference, ok bool) {
	if !strings.Contains(s, "{") {
		return nil, true
	}
	if _, err := pongo2.FromString(s); err != nil {
		return nil, false
	}
	tokens, err := lex("", s)
	if err != nil {
		return nil, false
	}
	w := &walk{scopes: []map[string]bool{{}}}
	w.tokens(tokens)
	return w.refs, true
}

// walk is one template's tokens being read, with the names the template has
// bound for itself so far and the names the {% if %} branches it is in test.
type walk struct {
	scopes    []map[string]bool
	openers   []string
	guards    [][]string
	inComment bool
	inTag     bool
	refs      []Reference
}

// expressionTags are the tags whose arguments are expressions reading the
// context. Other tags' arguments are not read.
var expressionTags = map[string]bool{
	"if": true, "elif": true, "ifequal": true, "ifnotequal": true,
	"ifchanged": true, "firstof": true, "widthratio": true, "cycle": true,
}

// tokens reads a whole template, one {{ }} or {% %} at a time.
func (w *walk) tokens(tokens []*pongo2.Token) {
	for i := 0; i < len(tokens); i++ {
		open := tokens[i]
		if open.Typ != pongo2.TokenSymbol || (open.Val != "{{" && open.Val != "{%") {
			continue
		}
		closer := "}}"
		if open.Val == "{%" {
			closer = "%}"
		}
		end := i + 1
		for end < len(tokens) && !(tokens[end].Typ == pongo2.TokenSymbol && tokens[end].Val == closer) {
			end++
		}
		inner := tokens[i+1 : end]
		if open.Val == "{{" {
			if !w.inComment {
				w.expression(inner)
			}
		} else if len(inner) > 0 {
			w.inTag = true
			w.tag(inner[0].Val, inner[1:])
			w.inTag = false
		}
		i = end
	}
}

// tag reads one {% name args %}.
func (w *walk) tag(name string, args []*pongo2.Token) {
	if w.inComment {
		if name == "endcomment" {
			w.inComment = false
		}
		return
	}
	switch name {
	case "comment":
		w.inComment = true
	case "for":
		w.forTag(args)
	case "with":
		bound := w.assignments(args)
		w.push("with", bound)
	case "set":
		for name := range w.assignments(args) {
			w.scopes[len(w.scopes)-1][name] = true
		}
	case "macro":
		w.macroTag(args)
	case "endfor", "endwith", "endmacro":
		w.pop(strings.TrimPrefix(name, "end"))
	case "if":
		w.guards = append(w.guards, w.tested(args))
	case "elif":
		tested := w.tested(args)
		if n := len(w.guards); n > 0 {
			w.guards[n-1] = tested
		}
	case "else":
		if n := len(w.guards); n > 0 {
			w.guards[n-1] = nil
		}
	case "ifequal", "ifnotequal", "ifchanged":
		// Blocks with an {% else %} of their own, which tests nothing.
		w.assignments(args)
		w.guards = append(w.guards, nil)
	case "endif", "endifequal", "endifnotequal", "endifchanged":
		if n := len(w.guards); n > 0 {
			w.guards = w.guards[:n-1]
		}
	default:
		if expressionTags[name] {
			for name := range w.assignments(args) {
				w.scopes[len(w.scopes)-1][name] = true
			}
		}
	}
}

// tested records what an {% if %} or {% elif %} condition reads, and returns
// the names its branch can rely on being there: every name it reads when the
// condition is only true with all of them present, and none when it can be
// true without one (it has not, or, or !=).
func (w *walk) tested(condition []*pongo2.Token) []string {
	refs := w.expression(condition)
	for _, token := range condition {
		if (token.Typ == pongo2.TokenKeyword && (token.Val == "not" || token.Val == "or")) ||
			isSymbol(token, "!=", "<>", "!", "||") {
			return nil
		}
	}
	names := make([]string, len(refs))
	for i, ref := range refs {
		names[i] = ref.Name()
	}
	return names
}

// macroTag reads {% macro name(arg, arg=default) %}: the name is callable
// after the macro, the arguments are bound only inside it, and a default is
// read from the context where the macro is defined.
func (w *walk) macroTag(args []*pongo2.Token) {
	bound := map[string]bool{}
	var defaults []*pongo2.Token
	inDefault := false
	for i, token := range args {
		switch {
		case i == 0:
			if token.Typ == pongo2.TokenIdentifier {
				w.scopes[len(w.scopes)-1][token.Val] = true
			}
		case token.Typ == pongo2.TokenSymbol && (token.Val == "," || token.Val == ")"):
			inDefault = false
			defaults = append(defaults, token)
		case token.Typ == pongo2.TokenSymbol && token.Val == "=":
			inDefault = true
			defaults = append(defaults, token)
		case inDefault:
			defaults = append(defaults, token)
		case token.Typ == pongo2.TokenIdentifier:
			bound[token.Val] = true
		}
	}
	w.expression(defaults)
	w.push("macro", bound)
}

// forTag reads {% for a[, b] in expression [reversed] [sorted] %}: the names
// before in are the loop's own, and so is forloop.
func (w *walk) forTag(args []*pongo2.Token) {
	in := -1
	for i, token := range args {
		if token.Typ == pongo2.TokenKeyword && token.Val == "in" {
			in = i
			break
		}
	}
	bound := map[string]bool{"forloop": true}
	if in < 0 {
		w.push("for", bound)
		return
	}
	for _, token := range args[:in] {
		if token.Typ == pongo2.TokenIdentifier {
			bound[token.Val] = true
		}
	}
	expression := args[in+1:]
	for len(expression) > 1 {
		last := expression[len(expression)-1]
		if last.Typ != pongo2.TokenIdentifier || (last.Val != "reversed" && last.Val != "sorted") {
			break
		}
		expression = expression[:len(expression)-1]
	}
	w.expression(expression)
	w.push("for", bound)
}

// assignments reads the arguments of a tag that may bind names, returning
// what it binds: `name=expression` pairs ({% with %}, {% set %}), and the
// name after `as` ({% with x as name %}, {% cycle ... as name %}).
func (w *walk) assignments(args []*pongo2.Token) map[string]bool {
	bound := map[string]bool{}
	var reads []*pongo2.Token
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token.Typ == pongo2.TokenKeyword && token.Val == "as" {
			for _, name := range args[i+1:] {
				if name.Typ == pongo2.TokenIdentifier {
					bound[name.Val] = true
					break
				}
			}
			break
		}
		if token.Typ == pongo2.TokenIdentifier && i+1 < len(args) &&
			args[i+1].Typ == pongo2.TokenSymbol && args[i+1].Val == "=" {
			bound[token.Val] = true
			// The = is kept, so the next name does not look like an
			// attribute or a filter.
			reads = append(reads, args[i+1])
			i++
			continue
		}
		reads = append(reads, token)
	}
	w.expression(reads)
	return bound
}

// expression records every name an expression reads from the context: an
// identifier that is not an attribute (after . or inside []), not a filter's
// name (after |), and not bound by the template itself. It returns what it
// recorded.
func (w *walk) expression(tokens []*pongo2.Token) []Reference {
	first := len(w.refs)
	for i, token := range tokens {
		if token.Typ != pongo2.TokenIdentifier || w.bound(token.Val) {
			continue
		}
		if i > 0 && isSymbol(tokens[i-1], ".", "|") {
			continue
		}
		attributes, end := attributeChain(tokens, i+1)
		ref := Reference{
			Root:       token.Val,
			Attributes: attributes,
			Default:    defaulted(tokens, end),
			InTag:      w.inTag,
			root:       token,
		}
		ref.Guarded = !w.inTag && w.guarded(ref.Name())
		w.refs = append(w.refs, ref)
	}
	return w.refs[first:]
}

// attributeChain reads .name, .0 and ["name"] after a name, returning the
// names read and where the chain ends.
func attributeChain(tokens []*pongo2.Token, i int) ([]string, int) {
	var attributes []string
	for i < len(tokens) {
		switch {
		case isSymbol(tokens[i], ".") && i+1 < len(tokens) &&
			(tokens[i+1].Typ == pongo2.TokenIdentifier || tokens[i+1].Typ == pongo2.TokenNumber):
			attributes = append(attributes, tokens[i+1].Val)
			i += 2
		case isSymbol(tokens[i], "[") && i+2 < len(tokens) &&
			(tokens[i+1].Typ == pongo2.TokenString || tokens[i+1].Typ == pongo2.TokenNumber) &&
			isSymbol(tokens[i+2], "]"):
			attributes = append(attributes, tokens[i+1].Val)
			i += 3
		default:
			return attributes, i
		}
	}
	return attributes, i
}

// defaulted reports whether the filters starting at i include default or
// default_if_none. A filter's argument is skipped: it is read on its own.
func defaulted(tokens []*pongo2.Token, i int) bool {
	for i+1 < len(tokens) && isSymbol(tokens[i], "|") && tokens[i+1].Typ == pongo2.TokenIdentifier {
		if tokens[i+1].Val == "default" || tokens[i+1].Val == "default_if_none" {
			return true
		}
		i += 2
		if i+1 < len(tokens) && isSymbol(tokens[i], ":") {
			_, i = attributeChain(tokens, i+2)
		}
	}
	return false
}

func isSymbol(token *pongo2.Token, values ...string) bool {
	if token.Typ != pongo2.TokenSymbol {
		return false
	}
	for _, value := range values {
		if token.Val == value {
			return true
		}
	}
	return false
}

// guarded reports whether an enclosing {% if %} branch tests name.
func (w *walk) guarded(name string) bool {
	for _, tested := range w.guards {
		for _, guard := range tested {
			if name == guard {
				return true
			}
		}
	}
	return false
}

func (w *walk) bound(name string) bool {
	for _, scope := range w.scopes {
		if scope[name] {
			return true
		}
	}
	return false
}

func (w *walk) push(opener string, bound map[string]bool) {
	w.scopes = append(w.scopes, bound)
	w.openers = append(w.openers, opener)
}

// pop ends the innermost scope when the tag ending is the one that opened it.
func (w *walk) pop(opener string) {
	if n := len(w.openers); n > 0 && w.openers[n-1] == opener {
		w.openers = w.openers[:n-1]
		w.scopes = w.scopes[:len(w.scopes)-1]
	}
}
