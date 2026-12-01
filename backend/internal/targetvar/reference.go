package targetvar

import "regexp"

// tagPattern is a template expression `{{ ... }}` or tag `{% ... %}`, which
// may span lines. Comments `{# ... #}` render nothing and plain text is not
// interpreted, so neither can read a target variable.
var tagPattern = regexp.MustCompile(`(?s)\{\{.*?\}\}|\{%.*?%\}`)

// referencePattern is a read of one target variable inside a tag: `vars.NAME`
// or `vars["NAME"]` / `vars['NAME']`, wherever it sits in the tag, so a filter
// (`{{ vars.NAME|upper }}`), an expression or `{% if vars.NAME %}` counts: each
// would read nothing when the variable has no value, just as the bare form
// would. `vars` must stand on its own, not be an attribute of something else
// (`version.artifacts.vars.url`) or the end of a longer name (`myvars.url`).
var referencePattern = regexp.MustCompile(`(?:^|[^\w.])vars(?:\.(\w+)|\[\s*(?:"(\w+)"|'(\w+)')\s*\])`)

// NamesIn is the names of the target variables one string's templates read,
// in the order they are read, repeats included. See referencePattern for what
// counts as a read.
func NamesIn(value string) []string {
	var names []string
	for _, tag := range tagPattern.FindAllString(value, -1) {
		for _, match := range referencePattern.FindAllStringSubmatch(tag, -1) {
			for _, name := range match[1:] {
				if name != "" {
					names = append(names, name)
				}
			}
		}
	}
	return names
}
