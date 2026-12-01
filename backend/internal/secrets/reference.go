package secrets

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// referencePattern is a secret reference as a step sequence author writes it:
// `{{ secrets.NAME }}`, whitespace inside the braces allowed. It is the one
// spelling; bracket forms and filters are not references and pass through to
// the template renderer as whatever it makes of them.
var referencePattern = regexp.MustCompile(`\{\{\s*secrets\.([A-Z][A-Z0-9_]*)\s*\}\}`)

// expressionPattern is any template expression or tag. Used to find mentions
// of `secrets` that are not canonical references: the renderer would turn
// `{{ secrets["NAME"] }}`, `{{ secrets.NAME|upper }}` or `{% if secrets.X %}`
// into an empty string without a word, which is exactly the silent failure
// references exist to remove.
var expressionPattern = regexp.MustCompile(`\{\{.*?\}\}|\{%.*?%\}`)

// mentionsSecrets matches an expression that talks about secrets at all:
// secrets standing on its own, not an attribute of something else
// (`target.secrets`, a dimension named secrets) or part of a longer name.
var mentionsSecrets = regexp.MustCompile(`(?:^|[^\w.])secrets\b`)

// Reference is one occurrence of `{{ secrets.NAME }}` in a step sequence, and
// where it sits. Path is dotted with `[i]` for list positions, for example
// `spec.deploy.hooks.execute.steps[0].spec.database_url`, so a caller can tell
// a step input from an `if` condition or an input default.
type Reference struct {
	Path string
	Name string
}

// FindReferences walks a step sequence definition (or any JSON-shaped value)
// and reports every secret reference in every string it contains, in document
// order. Nothing else in the definition is interpreted.
func FindReferences(node interface{}) []Reference {
	var refs []Reference
	walk(node, "", func(path, value string) {
		for _, match := range referencePattern.FindAllStringSubmatch(value, -1) {
			refs = append(refs, Reference{Path: path, Name: match[1]})
		}
	})
	return refs
}

// Malformed is a template expression that mentions secrets without being a
// canonical reference, and where it sits.
type Malformed struct {
	Path       string
	Expression string
}

// FindMalformed reports every expression that mentions `secrets` but is not
// `{{ secrets.NAME }}`. Such an expression cannot be resolved, and left alone
// it would render as nothing, so callers reject it.
func FindMalformed(node interface{}) []Malformed {
	var found []Malformed
	walk(node, "", func(path, value string) {
		for _, expression := range expressionPattern.FindAllString(value, -1) {
			if mentionsSecrets.MatchString(expression) && !referencePattern.MatchString(expression) {
				found = append(found, Malformed{Path: path, Expression: expression})
			}
		}
	})
	return found
}

// DescribeMalformed lists malformed expressions for an error message.
func DescribeMalformed(found []Malformed) string {
	parts := make([]string, 0, len(found))
	for _, m := range found {
		parts = append(parts, fmt.Sprintf("%s at %s", m.Expression, m.Path))
	}
	return strings.Join(parts, "; ")
}

// Contains reports whether any string leaf of a JSON-shaped value contains
// needle. The worker uses it to see which placeholder tokens a rendered job
// config actually carries.
func Contains(node interface{}, needle string) bool {
	found := false
	walk(node, "", func(_, value string) {
		if strings.Contains(value, needle) {
			found = true
		}
	})
	return found
}

// ReferenceNames is the distinct names among references, sorted.
func ReferenceNames(refs []Reference) []string {
	seen := map[string]bool{}
	var names []string
	for _, ref := range refs {
		if !seen[ref.Name] {
			seen[ref.Name] = true
			names = append(names, ref.Name)
		}
	}
	sort.Strings(names)
	return names
}

// ReplaceReferences swaps every reference in s whose name has a token for
// that token, leaving every other template expression for the renderer. A
// reference with no token is left as written; deciding what that means is the
// caller's job, not something to hide here.
func ReplaceReferences(s string, tokens map[string]string) string {
	return referencePattern.ReplaceAllStringFunc(s, func(match string) string {
		name := referencePattern.FindStringSubmatch(match)[1]
		if token, ok := tokens[name]; ok {
			return token
		}
		return match
	})
}

// TokenizeConfig returns a copy of a step config with every reference in every
// string leaf replaced by the token pinned for that name. The input is not
// modified. tokens is keyed by secret name.
func TokenizeConfig(config map[string]interface{}, tokens map[string]string) map[string]interface{} {
	return MapStrings(config, func(value string) string { return ReplaceReferences(value, tokens) })
}

// ReplaceTokens returns a copy of a step config with every placeholder token
// replaced by its value. The input is not modified. values is keyed by token,
// which is what a resolver returns, and is the inverse of TokenizeConfig.
func ReplaceTokens(config map[string]interface{}, values map[string]string) map[string]interface{} {
	if len(values) == 0 {
		return config
	}
	return MapStrings(config, func(value string) string {
		for token, replacement := range values {
			value = strings.ReplaceAll(value, token, replacement)
		}
		return value
	})
}

// MapStrings returns a copy of a JSON-shaped value with fn applied to every
// string leaf. The input is not modified.
func MapStrings(config map[string]interface{}, fn func(string) string) map[string]interface{} {
	out, _ := mapStrings(config, fn).(map[string]interface{})
	return out
}

func mapStrings(node interface{}, fn func(string) string) interface{} {
	switch v := node.(type) {
	case string:
		return fn(v)
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for key, child := range v {
			out[key] = mapStrings(child, fn)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, child := range v {
			out[i] = mapStrings(child, fn)
		}
		return out
	case map[string]string:
		// A job config built in Go, rather than decoded from JSON, carries
		// its environment as a string map.
		out := make(map[string]string, len(v))
		for key, child := range v {
			out[key] = fn(child)
		}
		return out
	case []string:
		out := make([]string, len(v))
		for i, child := range v {
			out[i] = fn(child)
		}
		return out
	default:
		return v
	}
}

// WalkStrings visits every string leaf of a JSON-shaped value with its path,
// in the path format References use, map keys in sorted order. Keys are not
// visited.
func WalkStrings(node interface{}, visit func(path, value string)) {
	walk(node, "", visit)
}

// walk visits every string leaf with its path.
func walk(node interface{}, path string, visit func(path, value string)) {
	switch v := node.(type) {
	case string:
		visit(path, v)
	case map[string]interface{}:
		for _, key := range sortedKeys(v) {
			walk(v[key], joinPath(path, key), visit)
		}
	case []interface{}:
		for i, child := range v {
			walk(child, path+"["+strconv.Itoa(i)+"]", visit)
		}
	case map[string]string:
		for _, key := range sortedKeys(v) {
			visit(joinPath(path, key), v[key])
		}
	case []string:
		for i, child := range v {
			visit(path+"["+strconv.Itoa(i)+"]", child)
		}
	}
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}
