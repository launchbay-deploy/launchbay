package templatevar

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"launchbay/internal/secrets"
)

// A reference to a template variable nothing provides is refused rather than
// rendered as an empty string: when the step sequence is saved, for what is
// known then, and when a deploy is created, for what depends on the version.
// A reference the template marks optional (Reference.Optional) is exempt from
// both. See adr/target-variables/one-variable-model.md.

// Undefined is one reference nothing provides.
type Undefined struct {
	// Reference is as much of the reference as is undefined, dotted:
	// version.metadata.provider for {{ version.metadata.provider.id }}.
	Reference string
	// Path is where the string holding it sits in the document.
	Path string
	// Location names the step it is in, by name and path, or the path.
	Location string
	// Reason says what is missing and where a value of its namespace comes
	// from.
	Reason string
}

// String is the reference for a message: what, where and why.
func (u Undefined) String() string {
	return fmt.Sprintf("{{ %s }} in %s: %s", u.Reference, u.Location, u.Reason)
}

// Problem is u as a save rule's problem, the same problem wherever the rest
// of the document changes.
func (u Undefined) Problem() secrets.Problem {
	return secrets.Problem{Key: "undefined|" + u.Path + "|" + u.Reference, Message: u.String()}
}

// Messages is each of undefined as a message.
func Messages(undefined []Undefined) []string {
	messages := make([]string, len(undefined))
	for i, u := range undefined {
		messages[i] = u.String()
	}
	return messages
}

// Provided is what a deploy of one application can put in the context, as far
// as it is known without a version or a deploy target.
type Provided struct {
	// Dimensions are the dimensions the application's dimension group
	// declares, with their values, by name.
	Dimensions map[string][]string
	// TargetVariable reports whether the application declares a target
	// variable of that name. Target variables are not checked when it is nil.
	TargetVariable func(name string) bool
	// Secret reports whether any scope visible from the application holds a
	// secret of that name. Secrets are not checked when it is nil.
	Secret func(name string) bool
}

// SaveUndefined is every reference in a step sequence that no deploy of the
// application could provide: a name under no namespace, the reserved inputs,
// a dimension the dimension group does not declare, a target variable the
// application does not declare, a secret no visible scope holds, a field
// version or deploy does not have, and an artifact the step sequence does
// not ask for. Version metadata is left to deploy creation. Each problem names
// the reference, where it sits and where a value of its namespace comes from.
func SaveUndefined(document map[string]interface{}, provided Provided) []Undefined {
	c := checker{
		document:       document,
		asked:          askedArtifacts(document),
		dimension:      func(name string) bool { _, ok := provided.Dimensions[name]; return ok },
		dimensionNames: func() []string { return sortedKeys(provided.Dimensions) },
		targetVariable: provided.TargetVariable,
		secret:         provided.Secret,
	}
	return c.undefinedAll()
}

// Undefined is every reference in a step sequence that a deploy with this
// context cannot provide, as SaveUndefined, with the context's own target,
// version metadata and artifact download URLs in place of what the
// application declares. Target variables and secrets are not checked here:
// deploy creation refuses those itself, when it resolves them. version names
// the version in the problems. artifactWhy says why an artifact has no
// download URL.
func (c DeployContext) Undefined(document map[string]interface{}, artifactWhy func(name string) string) []Undefined {
	return checker{
		document:       document,
		asked:          askedArtifacts(document),
		dimension:      func(name string) bool { _, ok := c.Target[name]; return ok },
		dimensionNames: func() []string { return sortedKeys(c.Target) },
		deploy:         &c,
		artifactWhy:    artifactWhy,
	}.undefinedAll()
}

// checker holds what one check knows. deploy is nil when a step sequence is
// saved, and set when a deploy is created; targetVariable and secret are nil
// when they are not checked.
type checker struct {
	document       map[string]interface{}
	asked          map[string]bool
	dimension      func(name string) bool
	dimensionNames func() []string
	targetVariable func(name string) bool
	secret         func(name string) bool
	deploy         *DeployContext
	artifactWhy    func(name string) string
}

func (c checker) undefinedAll() []Undefined {
	seen := map[string]bool{}
	var list []Undefined
	for _, ref := range FindReferences(c.document) {
		if ref.Optional() {
			continue
		}
		name, why := c.undefined(ref)
		if why == "" || seen[ref.Path+"|"+name] {
			continue
		}
		seen[ref.Path+"|"+name] = true
		list = append(list, Undefined{Reference: name, Path: ref.Path, Location: describe(c.document, ref.Path), Reason: why})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].String() < list[j].String() })
	return list
}

// namespaces is what the message for a name under no namespace lists.
const namespaces = "every template variable is under target (the deploy target's dimensions), " +
	"version (name, metadata.<key>, artifacts.<name>.url), deploy (previous_version, deployed_by), " +
	"vars (the application's target variables) or secrets"

// undefined is the part of ref that nothing provides, and why, or "" for a
// reference that is provided.
func (c checker) undefined(ref Reference) (name, why string) {
	attrs := ref.Attributes
	switch ref.Root {
	case Target:
		if len(attrs) == 0 || c.dimension(attrs[0]) {
			return "", ""
		}
		if c.deploy != nil {
			return ref.Root + "." + attrs[0], fmt.Sprintf(
				"the deploy target has no dimension %s; target holds the deploy target's dimensions: %s",
				attrs[0], listed(c.dimensionNames()))
		}
		return ref.Root + "." + attrs[0], fmt.Sprintf(
			"the application's dimension group has no dimension %s; target holds the deploy target's dimensions: %s",
			attrs[0], listed(c.dimensionNames()))
	case Version:
		return c.undefinedInVersion(ref)
	case Deploy:
		if len(attrs) == 0 || attrs[0] == "previous_version" || attrs[0] == "deployed_by" {
			return "", ""
		}
		return ref.Root + "." + attrs[0], fmt.Sprintf(
			"deploy has no field %s; it has previous_version and deployed_by", attrs[0])
	case Vars:
		if c.targetVariable == nil || len(attrs) == 0 || c.targetVariable(attrs[0]) {
			return "", ""
		}
		return ref.Root + "." + attrs[0], fmt.Sprintf(
			"the application declares no target variable %s; vars holds the application's target variables, set on its Variables tab",
			attrs[0])
	case Secrets:
		if c.secret == nil || len(attrs) == 0 || c.secret(attrs[0]) {
			return "", ""
		}
		return ref.Root + "." + attrs[0], fmt.Sprintf(
			"no secret %s is visible to this application; secrets holds the secrets of the application, its application group and the organization",
			attrs[0])
	case Inputs:
		return ref.Name(), "inputs is reserved for step sequence inputs, which are not template variables yet"
	}
	why = ref.Root + " is not a template variable; " + namespaces
	if c.dimension(ref.Root) {
		why = fmt.Sprintf("%s is not a template variable (did you mean target.%s?); %s", ref.Root, ref.Root, namespaces)
	}
	return ref.Root, why
}

// undefinedInVersion is undefined for a reference under version.
func (c checker) undefinedInVersion(ref Reference) (name, why string) {
	attrs := ref.Attributes
	if len(attrs) == 0 {
		return "", ""
	}
	switch attrs[0] {
	case "name":
		return "", ""
	case "metadata":
		if c.deploy == nil || len(attrs) < 2 {
			return "", ""
		}
		// Read as far as the metadata has objects; a value that is not one
		// is as far as a missing key can be told apart.
		var node interface{} = c.deploy.Metadata
		for i, key := range attrs[1:] {
			object, ok := node.(map[string]interface{})
			if !ok {
				return "", ""
			}
			child, ok := object[key]
			if !ok {
				path := strings.Join(attrs[:i+2], ".")
				return Version + "." + path, fmt.Sprintf(
					"version %s has no metadata key %s; version.metadata holds the metadata the version was created with",
					c.deploy.VersionName, strings.Join(attrs[1:i+2], "."))
			}
			node = child
		}
		return "", ""
	case "artifacts":
		if len(attrs) < 2 {
			return "", ""
		}
		artifact := attrs[1]
		name = Version + ".artifacts." + artifact
		if len(attrs) > 2 && attrs[2] != "url" {
			return name + "." + attrs[2], fmt.Sprintf("an artifact has no field %s; it has url", attrs[2])
		}
		if !c.asked[artifact] {
			return name, fmt.Sprintf(
				"the step sequence does not ask for artifact %s; an artifact has a download URL only when spec.deploy.artifacts lists it",
				artifact)
		}
		if c.deploy == nil {
			return "", ""
		}
		if _, ok := c.deploy.ArtifactURLs[artifact]; ok {
			return "", ""
		}
		why := "it has no download URL"
		if c.artifactWhy != nil {
			if reason := c.artifactWhy(artifact); reason != "" {
				why = reason
			}
		}
		return name, fmt.Sprintf("version %s has no artifact %s to download: %s", c.deploy.VersionName, artifact, why)
	}
	return Version + "." + attrs[0], fmt.Sprintf(
		"version has no field %s; it has name, metadata.<key> and artifacts.<name>.url", attrs[0])
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// RequiredTargetVariables is the names of the target variables a step
// sequence reads without saying they are optional (see Reference.Optional),
// sorted, each once.
func RequiredTargetVariables(document map[string]interface{}) []string {
	required := map[string]bool{}
	for _, ref := range FindReferences(document) {
		if ref.Root == Vars && len(ref.Attributes) > 0 && !ref.Optional() {
			required[ref.Attributes[0]] = true
		}
	}
	return sortedKeys(required)
}

func listed(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// askedArtifacts is the artifacts spec.deploy.artifacts lists, by name.
func askedArtifacts(document map[string]interface{}) map[string]bool {
	asked := map[string]bool{}
	spec, _ := document["spec"].(map[string]interface{})
	deploy, _ := spec["deploy"].(map[string]interface{})
	list, _ := deploy["artifacts"].([]interface{})
	for _, entry := range list {
		if artifact, ok := entry.(map[string]interface{}); ok {
			if name, ok := artifact["name"].(string); ok {
				asked[name] = true
			}
		}
	}
	return asked
}

// stepPath is the path of a step, at the start of the path of anything in it.
var stepPath = regexp.MustCompile(`^spec\.(\w+)\.hooks\.(\w+)\.steps\[(\d+)\]`)

// describe names where a path sits for a message: the step it is in, by name
// and position, and the path itself.
func describe(document map[string]interface{}, path string) string {
	match := stepPath.FindStringSubmatch(path)
	if match == nil {
		return path
	}
	spec, _ := document["spec"].(map[string]interface{})
	operation, _ := spec[match[1]].(map[string]interface{})
	hooks, _ := operation["hooks"].(map[string]interface{})
	hook, _ := hooks[match[2]].(map[string]interface{})
	steps, _ := hook["steps"].([]interface{})
	index, _ := strconv.Atoi(match[3]) // digits, by stepPath
	if index < len(steps) {
		if step, ok := steps[index].(map[string]interface{}); ok {
			if name, _ := step["name"].(string); name != "" {
				return fmt.Sprintf("step %q (at %s)", name, path)
			}
		}
	}
	return "the step at " + path
}
