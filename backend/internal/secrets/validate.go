package secrets

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"launchbay/internal/targetvar"
)

// StepTypeInfo is what the rules need to know about a step type.
//
// WorkerRun marks a type Launchbay executes itself rather than handing to an
// satellite. Such a step's secrets must come from a backend the control plane can
// reach.
//
// SecretInputs are inputs the type declared as holding a secret. A literal in
// one of those is refused, which is the one place the shape of a step sequence
// can stop a credential being typed in.
type StepTypeInfo struct {
	WorkerRun    bool
	SecretInputs map[string]bool
}

// Rules are the facts the step sequence is checked against.
type Rules struct {
	// StepType describes a step type by name. The second result is false for
	// a type neither the stdlib nor the registry knows; the schema rejects
	// those, so the rules here simply skip what they cannot judge.
	StepType func(name string) (StepTypeInfo, bool)
	// Decentralized reports whether any secret visible under this name lives
	// in a backend only a satellite can reach. The deploy target is unknown when
	// a step sequence is saved, so any visible match counts.
	Decentralized func(name string) bool
	// TargetVariables are the application's target variables. A reference to
	// a secret-valued one ({{ vars.NAME }} whose entries name secrets) is held
	// to the rules a secret reference is; any other is a plain value. See
	// Target Variable in backend/CONTEXT.md.
	TargetVariables []targetvar.TargetVariable
}

// ifPath matches a step's condition; defaultPath an operation input's default.
var (
	ifPath           = regexp.MustCompile(`\.steps\[\d+\]\.if$`)
	inputDefaultPath = regexp.MustCompile(`^spec\.(deploy|undeploy)\.inputs\[\d+\]\.default$`)
)

// ValidateStepSequence applies the rules that govern where a secret may be
// referenced, reporting every problem it finds rather than the first.
//
// See adr/secrets/satellite-side-resolution.md for why conditions and defaults
// are excluded, and backend/CONTEXT.md for the vocabulary.
func ValidateStepSequence(definition map[string]interface{}, rules Rules) error {
	problems := Problems(definition, rules)
	if len(problems) == 0 {
		return nil
	}
	messages := make([]string, len(problems))
	for i, problem := range problems {
		messages[i] = problem.Message
	}
	return fmt.Errorf("%s", strings.Join(messages, "; "))
}

// Problem is one way a step sequence breaks the rules.
//
// Key says which rule is broken where, and for a target variable's entry,
// which secret it names, but not the rest of the message: an entry's position
// or the reason a secret input holds no secret can change without the problem
// changing. Checking one step sequence against two sets of target variables,
// the problems whose keys only the second has are the ones changing the
// target variables would introduce.
type Problem struct {
	Key     string
	Message string
}

// Problems is every problem ValidateStepSequence would report, by message,
// each once.
func Problems(definition map[string]interface{}, rules Rules) []Problem {
	found := problems{}

	for _, m := range FindMalformed(definition) {
		found.add("malformed|"+m.Path+"|"+m.Expression,
			"%s at %s cannot be resolved; write {{ secrets.NAME }} exactly", m.Expression, m.Path)
	}

	variables := map[string]targetvar.TargetVariable{}
	for _, variable := range rules.TargetVariables {
		variables[variable.Name] = variable
	}

	references := FindReferences(definition)
	for _, ref := range references {
		switch {
		case ifPath.MatchString(ref.Path):
			found.add("condition|"+ref.Path+"|"+ref.Name,
				"%s is used in a step condition at %s; conditions are evaluated by Launchbay, which never holds a secret value",
				ref.Name, ref.Path)
		case inputDefaultPath.MatchString(ref.Path):
			found.add("default|"+ref.Path+"|"+ref.Name,
				"%s is used in an input default at %s; a default is stored on the application, which is no place for a secret",
				ref.Name, ref.Path)
		}
	}

	// A secret-valued target variable is held to the same two rules. An input
	// default belongs to no step, so it is named by where it sits; a step's
	// condition is named with its step, in checkSteps.
	secretValued := findSecretValuedReferences(definition, variables)
	for _, ref := range secretValued {
		if inputDefaultPath.MatchString(ref.Path) {
			found.add("variable default|"+ref.Path+"|"+ref.Name,
				"target variable %s names secrets and is used in an input default at %s; a default is stored on the application, which is no place for a secret",
				ref.Name, ref.Path)
		}
	}

	checkSteps(found, definition, references, secretValued, variables, rules)

	return found.sorted()
}

// problems collects Problems by key, so a rule broken twice in the same place
// is reported once.
type problems map[string]Problem

func (p problems) add(key, format string, args ...interface{}) {
	p[key] = Problem{Key: key, Message: fmt.Sprintf(format, args...)}
}

func (p problems) sorted() []Problem {
	list := make([]Problem, 0, len(p))
	for _, problem := range p {
		list = append(list, problem)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Message < list[j].Message })
	return list
}

// findSecretValuedReferences is every read of a secret-valued target variable
// in the definition, and where it sits. Name is the target variable's name.
func findSecretValuedReferences(definition map[string]interface{}, variables map[string]targetvar.TargetVariable) []Reference {
	var refs []Reference
	walk(definition, "", func(path, value string) {
		for _, name := range targetvar.NamesIn(value) {
			if variables[name].IsSecretValued() {
				refs = append(refs, Reference{Path: path, Name: name})
			}
		}
	})
	return refs
}

// checkSteps applies the rules that depend on which step a reference sits in:
// its condition, what its type declared as secret, and whether the type runs
// in Launchbay.
func checkSteps(
	found problems,
	definition map[string]interface{},
	references, secretValued []Reference,
	variables map[string]targetvar.TargetVariable,
	rules Rules,
) {
	for stepPath, step := range findSteps(definition) {
		stepType, _ := step["type"].(string)
		info, known := rules.StepType(stepType)
		described := describeStep(stepPath, step)

		for _, ref := range secretValued {
			if ifPath.MatchString(ref.Path) && strings.HasPrefix(ref.Path, stepPath+".") {
				found.add("variable condition|"+ref.Path+"|"+ref.Name,
					"target variable %s names secrets and is used in the condition of %s; conditions are evaluated by Launchbay, which never holds a secret value",
					ref.Name, described)
			}
		}

		if known {
			checkSecretInputs(found, stepPath, step, stepType, info, variables)
		}

		if known && info.WorkerRun && rules.Decentralized != nil {
			for _, ref := range references {
				if strings.HasPrefix(ref.Path, stepPath+".") && rules.Decentralized(ref.Name) {
					found.add("worker-run|"+ref.Path+"|"+ref.Name,
						"%s at %s comes from a backend only a satellite can read, but step type %q runs in Launchbay itself",
						ref.Name, ref.Path, stepType)
				}
			}
			// A target variable's entry is chosen per deploy target, which is
			// unknown here, so every secret any of its entries names counts.
			for _, ref := range secretValued {
				if !strings.HasPrefix(ref.Path, stepPath+".") {
					continue
				}
				for i, entry := range variables[ref.Name].Entries {
					if rules.Decentralized(entry.Secret) {
						found.add("variable worker-run|"+ref.Path+"|"+ref.Name+"|"+entry.Secret,
							"target variable %s, entry %d: names %s, which comes from a backend only a satellite can read, but %s is of step type %q, which runs in Launchbay itself (at %s)",
							ref.Name, i+1, entry.Secret, described, stepType, ref.Path)
					}
				}
			}
		}
	}
}

// describeStep names a step for a message: by its name, and where it sits.
func describeStep(stepPath string, step map[string]interface{}) string {
	if name, _ := step["name"].(string); name != "" {
		return fmt.Sprintf("step %q (%s)", name, stepPath)
	}
	return "the step at " + stepPath
}

// checkSecretInputs refuses a literal where the type asked for a secret. A
// secret-valued target variable is a secret here; any other is a literal.
func checkSecretInputs(
	found problems,
	stepPath string,
	step map[string]interface{},
	stepType string,
	info StepTypeInfo,
	variables map[string]targetvar.TargetVariable,
) {
	if len(info.SecretInputs) == 0 {
		return
	}
	spec, ok := step["spec"].(map[string]interface{})
	if !ok {
		return
	}

	for _, input := range sortedKeys(spec) {
		if !info.SecretInputs[input] {
			continue
		}
		value, ok := spec[input].(string)
		if !ok {
			continue
		}
		// Composition is allowed; typing the credential in is not. A value
		// carrying no secret reference at all is a literal.
		if len(FindReferences(map[string]interface{}{input: value})) > 0 {
			continue
		}
		var why []string
		holdsSecret := false
		for _, name := range targetvar.NamesIn(value) {
			variable, defined := variables[name]
			switch {
			case variable.IsSecretValued():
				holdsSecret = true
			case !defined:
				why = append(why, fmt.Sprintf("no target variable %s is defined", name))
			case len(variable.Entries) == 0:
				why = append(why, fmt.Sprintf("target variable %s has no entries", name))
			default:
				why = append(why, fmt.Sprintf("target variable %s holds literal values", name))
			}
		}
		if holdsSecret {
			continue
		}
		reason := ""
		if len(why) > 0 {
			reason = ", but " + strings.Join(why, " and ")
		}
		found.add("secret input|"+stepPath+"|"+input,
			"input %q of step type %q holds a secret and must reference one%s; write {{ secrets.NAME }}, or {{ vars.NAME }} of a target variable that names secrets, instead of a literal (in %s, at %s.spec.%s)",
			input, stepType, reason, describeStep(stepPath, step), stepPath, input)
	}
}

// findSteps returns every step in the definition by its path.
func findSteps(definition map[string]interface{}) map[string]map[string]interface{} {
	steps := map[string]map[string]interface{}{}

	spec, ok := definition["spec"].(map[string]interface{})
	if !ok {
		return steps
	}
	for _, operationName := range sortedKeys(spec) {
		operation, ok := spec[operationName].(map[string]interface{})
		if !ok {
			continue
		}
		hooks, ok := operation["hooks"].(map[string]interface{})
		if !ok {
			continue
		}
		for _, hookName := range sortedKeys(hooks) {
			hook, ok := hooks[hookName].(map[string]interface{})
			if !ok {
				continue
			}
			list, ok := hook["steps"].([]interface{})
			if !ok {
				continue
			}
			for i, entry := range list {
				step, ok := entry.(map[string]interface{})
				if !ok {
					continue
				}
				steps[fmt.Sprintf("spec.%s.hooks.%s.steps[%d]", operationName, hookName, i)] = step
			}
		}
	}
	return steps
}
