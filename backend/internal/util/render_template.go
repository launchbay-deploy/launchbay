package util

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"launchbay/internal/logic"

	"github.com/flosch/pongo2/v6"
)

// RenderTemplates renders the pongo2 template in every string value of the
// config, at any depth, and returns the rendered copy. The config is not
// modified. It is used by both worker-run and satellite-run steps, for a step's own
// config and for a registry step type's spec.
//
// Values are inserted as they are. pongo2 escapes for HTML by default, which
// turned a quote in a value into &quot;; the output here is a step's config,
// not HTML, so nothing is escaped (see autoescapeOff).
//
// Each string is rendered on its own, so what a value contains cannot change
// the shape of the config around it: a quote, a backslash or a newline stays
// inside the string it was inserted into. Map keys are not templates, and
// neither are numbers, booleans or nulls, which come back as they went in, in
// the shapes JSON decoding gives them.
func RenderTemplates(config map[string]interface{}, variables map[string]any) (map[string]interface{}, error) {
	if variables == nil {
		variables = make(map[string]any)
	}

	// pongo2 refuses a context key that is not an identifier, but its error
	// quotes the key's value. Checked here first, so the error names every
	// offending key and none of their values.
	if err := checkVariableNames(variables); err != nil {
		return nil, err
	}

	// A config built in Go (a []string, an int) is brought to the shapes a
	// config decoded from JSON has, which is what every caller reads the
	// rendered config as.
	shaped, err := jsonShaped(config)
	if err != nil {
		return nil, err
	}

	// The variables and the rendered config are never logged. They carry
	// whatever a secret reference resolved to, and a placeholder is only
	// harmless for as long as nothing prints what replaced it. See
	// adr/secrets/satellite-side-resolution.md.
	rendered, err := renderer(variables).renderNode(shaped, "")
	if err != nil {
		return nil, err
	}
	out, _ := rendered.(map[string]interface{})
	return out, nil
}

// jsonShaped is config as encoding/json would decode it.
func jsonShaped(config map[string]interface{}) (map[string]interface{}, error) {
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config for template rendering: %w", err)
	}
	shaped := make(map[string]interface{})
	if err := json.Unmarshal(encoded, &shaped); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config for template rendering: %w", err)
	}
	return shaped, nil
}

// renderer is the variables every template in one config is rendered with.
type renderer map[string]any

// renderNode renders every string leaf under a JSON-shaped value. path is where the
// value sits, dotted with [i] for list positions, for error messages.
func (r renderer) renderNode(value interface{}, path string) (interface{}, error) {
	switch v := value.(type) {
	case string:
		return r.renderString(v, path)
	case map[string]interface{}:
		// In key order, so that of several broken templates the same one is
		// always reported.
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make(map[string]interface{}, len(v))
		for _, key := range keys {
			childPath := key
			if path != "" {
				childPath = path + "." + key
			}
			rendered, err := r.renderNode(v[key], childPath)
			if err != nil {
				return nil, err
			}
			out[key] = rendered
		}
		return out, nil
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, child := range v {
			rendered, err := r.renderNode(child, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			out[i] = rendered
		}
		return out, nil
	default:
		return value, nil
	}
}

// autoescapeOff and autoescapeEnd wrap every template. pongo2's only other
// switch for escaping is process-wide, and this package is shared by the API,
// the worker and the satellite; the tag keeps the choice to this renderer.
const (
	autoescapeOff = "{% autoescape off %}"
	autoescapeEnd = "{% endautoescape %}"
)

// autoescapeTag is an autoescape or endautoescape tag as a template author
// would write it. One in a template would end or override the wrapper.
var autoescapeTag = regexp.MustCompile(`\{%-?\s*(end)?autoescape\b`)

// renderString renders one string.
func (r renderer) renderString(s, path string) (string, error) {
	// Nothing to render without a tag, an expression or a comment, all of
	// which open with a brace.
	if !strings.Contains(s, "{") {
		return s, nil
	}

	// Nothing is escaped, so there is nothing to switch on or off.
	if autoescapeTag.MatchString(s) {
		return "", fmt.Errorf("failed to parse template at %s: the autoescape tag is not supported; values are never escaped, use the escape filter where a step needs HTML escaping", path)
	}

	// Parsing reads only the template, which is the config as written, so
	// pongo2's error is safe to pass on as it is.
	tpl, err := pongo2.FromString(autoescapeOff + s + autoescapeEnd)
	if err != nil {
		return "", fmt.Errorf("failed to parse template at %s: %w", path, positionAsWritten(err))
	}
	rendered, err := tpl.Execute(pongo2.Context(r))
	if err != nil {
		// Executing reads the variables, and some of pongo2's errors quote
		// what they read: a filter's argument, for one, which can be a
		// variable. The message is kept for the position and the reason, but
		// not wrapped, and every variable value in it is redacted.
		return "", fmt.Errorf("failed to execute template at %s: %s", path, redactValues(positionAsWritten(err).Error(), r))
	}
	return rendered, nil
}

// positionAsWritten moves the position in a pongo2 error back to where it is
// in the string as written, before autoescapeOff was put in front of it.
func positionAsWritten(err error) error {
	var perr *pongo2.Error
	if !errors.As(err, &perr) {
		return err
	}
	adjusted := *perr
	if adjusted.Line == 1 && adjusted.Column > len(autoescapeOff) {
		adjusted.Column -= len(autoescapeOff)
	}
	return &adjusted
}

// checkVariableNames refuses variables pongo2 cannot take, naming them.
func checkVariableNames(variables map[string]any) error {
	names := make([]string, 0, len(variables))
	for name := range variables {
		names = append(names, name)
	}
	invalid := logic.InvalidVariableNames(names)
	if len(invalid) == 0 {
		return nil
	}
	return errors.New("failed to execute template: variable names may only contain letters, digits and underscores, and " +
		strings.Join(invalid, ", ") + " do not; rename the dimension or version metadata key")
}

// minRedactedLength is the shortest value redactValues hides. A shorter one is
// too short to be a secret, and hiding it would scatter the redaction marker
// through the words and numbers of the message.
const minRedactedLength = 4

// redactValues replaces every string value in the variables, at any depth,
// that appears in the message.
func redactValues(message string, variables map[string]any) string {
	var values []string
	var collect func(any)
	collect = func(v any) {
		switch v := v.(type) {
		case string:
			if len(v) >= minRedactedLength {
				values = append(values, v)
			}
		case map[string]any:
			for _, inner := range v {
				collect(inner)
			}
		case []any:
			for _, inner := range v {
				collect(inner)
			}
		case []string:
			for _, inner := range v {
				collect(inner)
			}
		case map[string]string:
			for _, inner := range v {
				collect(inner)
			}
		default:
			if v != nil {
				collect(fmt.Sprint(v))
			}
		}
	}
	for _, v := range variables {
		collect(v)
	}

	// Longest first, so a value that contains another is hidden whole.
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	for _, value := range values {
		message = strings.ReplaceAll(message, value, "[redacted]")
	}
	return message
}
