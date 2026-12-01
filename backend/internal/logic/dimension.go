package logic

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// RuleType defines the type of rule to apply
type RuleType string

const (
	RuleTypeRestrict RuleType = "restrict"
	RuleTypeForbid   RuleType = "forbid"
	// RuleTypeApplies says where one dimension applies: only on deploy
	// targets its When matches. A dimension with no applies rule applies
	// everywhere; one with several applies wherever any of them matches.
	// Elsewhere a deploy target has no value on it.
	RuleTypeApplies RuleType = "applies"
)

// DimensionRule represents a conditional rule for dimensions
type DimensionRule struct {
	When map[string][]string `json:"when" doc:"Conditions that must match for this rule to apply. Keys are dimension names, values are arrays of acceptable values. Supports wildcards (*) and negation (!)." example:"{\"environment\":[\"prod\"]}"`
	Then map[string][]string `json:"then,omitempty" doc:"Constraints to apply when conditions match. Keys are dimension names, values are arrays of allowed/forbidden values. Not used by 'applies' rules." example:"{\"region\":[\"us\",\"eu\"]}"`
	// Dimension is the one dimension an applies rule is about.
	Dimension string   `json:"dimension,omitempty" doc:"For 'applies' rules only: the dimension that applies only where the conditions match." example:"region"`
	RuleType  RuleType `json:"rule_type" doc:"Type of rule: 'restrict' limits values to the specified set, 'forbid' excludes the specified values, 'applies' says the dimension applies only to deploy targets the conditions match." enum:"restrict,forbid,applies"`
	Priority  int      `json:"priority" doc:"Rule priority (higher values are evaluated first). Use to control rule precedence when multiple rules match." example:"10"`
}

// DimensionConfig represents the complete configuration structure
type DimensionConfig struct {
	Dimensions map[string][]string `json:"dimensions" doc:"Available dimensions and their possible values. Keys are dimension names, values are arrays of allowed values, each a DNS label listed once." example:"{\"environment\":[\"dev\",\"staging\",\"prod\"],\"region\":[\"us\",\"eu\"]}"`
	Rules      []DimensionRule     `json:"rules" doc:"Rules that constrain which dimension value combinations are valid."`
	// ValueColors is the swatch each dimension value is drawn in, keyed by
	// dimension and then by value. Kept beside the dimensions rather than
	// inside them so that the shape of `dimensions` stays a plain map of
	// arrays. Always populated on the way out: a value with no color saved is
	// given a suggested one. See valuecolor.go.
	ValueColors map[string]map[string]string `json:"value_colors,omitempty" doc:"Color of each dimension value, keyed by dimension then value. One of: blue, purple, amber, teal, green, pink, red, gray." example:"{\"environment\":{\"prod\":\"amber\",\"dev\":\"blue\"}}"`
	// DimensionTypes is each dimension's type, kept beside the dimensions
	// for the same reason ValueColors is. A dimension with none is fixed, so
	// a group saved before types existed reads as all-fixed. Always
	// populated on the way out. See dimension_type.go.
	DimensionTypes map[string]DimensionType `json:"dimension_types,omitempty" doc:"Type of each dimension, keyed by dimension: 'fixed' (the default) declares its values in dimensions; 'rotating' declares them too, and Launchbay picks one when a deploy leaves the dimension out (at most one per group); 'open' declares none (an empty list in dimensions) and accepts any new value a deploy names, in DNS label form." example:"{\"environment\":\"fixed\",\"slot\":\"rotating\",\"branch\":\"open\"}"`
	// RotationModes is the rotating dimension's rotation mode, cycle where
	// none is given. Always populated on the way out when there is one.
	RotationModes map[string]RotationMode `json:"rotation_modes,omitempty" doc:"Rotation mode of the rotating dimension, keyed by dimension: 'cycle' (the default) picks the value after the one whose last deploy succeeded most recently; 'fill' picks the first value, in declared order, not already running the version being deployed, and refuses when every value runs it." example:"{\"slot\":\"cycle\"}"`
}

// DimensionValidator validates deployment configurations against rules
//
// It enumerates and validates fixed dimensions only. Open dimensions have no
// values to enumerate, and no rule may condition on one, so all it knows of
// them is where they apply.
type DimensionValidator struct {
	dimensions map[string][]string
	rules      []DimensionRule
	// open are the open dimensions, sorted.
	open []string
}

type PossibleValues map[string][]string

// NewDimensionValidator creates a new validator with dimensions and rules
func NewDimensionValidator(dimensions map[string][]string, rules []DimensionRule) *DimensionValidator {
	// Sort rules by priority (descending)
	sortedRules := make([]DimensionRule, len(rules))
	copy(sortedRules, rules)

	// Simple bubble sort by priority
	for i := 0; i < len(sortedRules); i++ {
		for j := i + 1; j < len(sortedRules); j++ {
			if sortedRules[j].Priority > sortedRules[i].Priority {
				sortedRules[i], sortedRules[j] = sortedRules[j], sortedRules[i]
			}
		}
	}

	return &DimensionValidator{
		dimensions: dimensions,
		rules:      sortedRules,
	}
}

// GetAllowedValues returns allowed values for a dimension given current configuration
func (v *DimensionValidator) GetAllowedValues(dimension string, currentConfig map[string]string) []string {
	baseValues, exists := v.dimensions[dimension]
	if !exists {
		return []string{}
	}

	// Start with all base values as allowed
	allowed := make(map[string]bool)
	for _, val := range baseValues {
		allowed[val] = true
	}

	// Apply all matching rules
	for _, rule := range v.rules {
		if v.matchesConditions(rule.When, currentConfig) {
			thenValues, hasDimension := rule.Then[dimension]
			if !hasDimension {
				continue
			}

			switch rule.RuleType {
			case RuleTypeRestrict:
				// Intersect with allowed values
				newAllowed := make(map[string]bool)
				for _, val := range thenValues {
					if allowed[val] {
						newAllowed[val] = true
					}
				}
				allowed = newAllowed

			case RuleTypeForbid:
				// Remove forbidden values
				for _, val := range thenValues {
					delete(allowed, val)
				}
			}
		}
	}

	// Back to a slice in the order the values were declared. Ranging the map
	// instead made this non-deterministic: identical calls returned different
	// orders, so combinations reshuffled between requests and a table built
	// from them moved under the reader.
	//
	// Declared order is the one that carries meaning. Alphabetically, prod
	// falls between dev and staging.
	result := make([]string, 0, len(allowed))
	for _, val := range baseValues {
		if allowed[val] {
			result = append(result, val)
		}
	}

	return result
}

// sortedDimensions names a rule's dimensions in a fixed order, so anything
// built by walking them comes out the same way every time.
func sortedDimensions(then map[string][]string) []string {
	names := make([]string, 0, len(then))
	for name := range then {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Validate checks if a configuration is valid against all rules
func (v *DimensionValidator) Validate(config map[string]string) (bool, []string) {
	var errors []string

	for _, rule := range v.rules {
		if !v.matchesConditions(rule.When, config) {
			continue
		}

		switch rule.RuleType {
		case RuleTypeRestrict:
			// Sorted, because ranging the map put the violations in a
			// different order on every call, and these strings reach a user.
			for _, dim := range sortedDimensions(rule.Then) {
				allowedValues := rule.Then[dim]
				configValue, hasValue := config[dim]
				if !hasValue {
					continue
				}

				if !v.contains(allowedValues, configValue) {
					errors = append(errors, fmt.Sprintf(
						"Rule violation: %s=%s not in %v when %v",
						dim, configValue, allowedValues, rule.When,
					))
				}
			}

		case RuleTypeForbid:
			for _, dim := range sortedDimensions(rule.Then) {
				forbiddenValues := rule.Then[dim]
				configValue, hasValue := config[dim]
				if !hasValue {
					continue
				}

				if v.contains(forbiddenValues, configValue) {
					errors = append(errors, fmt.Sprintf(
						"Rule violation: %s=%s is forbidden when %v",
						dim, configValue, rule.When,
					))
				}
			}
		}
	}

	return len(errors) == 0, errors
}

// Applies reports whether dimension applies to a deploy target: it does
// unless the group has applies rules for it, and then only where one of them
// matches the target. A condition on a dimension the target has no value on
// does not match.
func (v *DimensionValidator) Applies(dimension string, target map[string]string) bool {
	rules := appliesRulesFor(v.rules, dimension)
	for _, rule := range rules {
		if v.matchesConditions(rule.When, target) {
			return true
		}
	}
	return len(rules) == 0
}

// hasAppliesRules reports whether dimension applies only somewhere.
func (v *DimensionValidator) hasAppliesRules(dimension string) bool {
	return len(appliesRulesFor(v.rules, dimension)) > 0
}

// AppliesRules returns the configuration's applies rules: where a dimension
// applies only to some deploy targets.
func (c *DimensionConfig) AppliesRules() []DimensionRule {
	var applies []DimensionRule
	for _, rule := range c.Rules {
		if rule.RuleType == RuleTypeApplies {
			applies = append(applies, rule)
		}
	}
	return applies
}

// appliesRulesFor returns the applies rules about dimension.
func appliesRulesFor(rules []DimensionRule, dimension string) []DimensionRule {
	var about []DimensionRule
	for _, rule := range rules {
		if rule.RuleType == RuleTypeApplies && rule.Dimension == dimension {
			about = append(about, rule)
		}
	}
	return about
}

// hasTheDimensionsThatApply reports whether a deploy target has a value on
// exactly the dimensions that apply to it.
func (v *DimensionValidator) hasTheDimensionsThatApply(target map[string]string) bool {
	for dimension := range v.dimensions {
		_, has := target[dimension]
		if has != v.Applies(dimension, target) {
			return false
		}
	}
	return true
}

// matchesConditions checks if config matches all conditions
func (v *DimensionValidator) matchesConditions(conditions map[string][]string, config map[string]string) bool {
	for dim, values := range conditions {
		configValue, exists := config[dim]
		if !exists {
			return false
		}

		if !v.matchesValueList(values, configValue) {
			return false
		}
	}
	return true
}

// matchesPattern checks if a value matches a pattern (with negation and wildcard support)
func (v *DimensionValidator) matchesPattern(pattern, value string) bool {
	// Check for negation
	if strings.HasPrefix(pattern, "!") {
		// Negated pattern - value must NOT match
		return !v.matchesWildcard(pattern[1:], value)
	}

	// Positive pattern - value must match
	return v.matchesWildcard(pattern, value)
}

// matchesWildcard checks if a value matches a wildcard pattern
func (v *DimensionValidator) matchesWildcard(pattern, value string) bool {
	return MatchesGlob(pattern, value)
}

// MatchesGlob reports whether value matches a wildcard pattern, where "*"
// stands for any run of characters. A pattern without a wildcard must match
// exactly. This is the one definition of glob matching in the codebase; the
// dimension group's rules use it.
func MatchesGlob(pattern, value string) bool {
	// If no wildcard, do exact match
	if !strings.Contains(pattern, "*") {
		return pattern == value
	}

	// Handle wildcard matching
	parts := strings.Split(pattern, "*")

	// Check if value starts with the first part
	if len(parts[0]) > 0 {
		if !strings.HasPrefix(value, parts[0]) {
			return false
		}
		value = value[len(parts[0]):]
	}

	// Check if value ends with the last part
	if len(parts[len(parts)-1]) > 0 {
		if !strings.HasSuffix(value, parts[len(parts)-1]) {
			return false
		}
		value = value[:len(value)-len(parts[len(parts)-1])]
	}

	// Check middle parts appear in order
	for i := 1; i < len(parts)-1; i++ {
		if len(parts[i]) == 0 {
			continue
		}
		idx := strings.Index(value, parts[i])
		if idx == -1 {
			return false
		}
		value = value[idx+len(parts[i]):]
	}

	return true
}

// matchesValueList checks if a value matches a list, handling negation and wildcards
func (v *DimensionValidator) matchesValueList(values []string, configValue string) bool {
	// Check if all values are negated
	allNegated := true
	for _, val := range values {
		if !strings.HasPrefix(val, "!") {
			allNegated = false
			break
		}
	}

	if allNegated {
		// All negated: value must NOT match any of the negated patterns
		for _, val := range values {
			pattern := val[1:] // Remove the '!' prefix
			if v.matchesWildcard(pattern, configValue) {
				return false
			}
		}
		return true
	}

	// Mixed or all positive: value must match at least one positive pattern
	for _, val := range values {
		if strings.HasPrefix(val, "!") {
			// Negated value in a mixed list: skip it for positive matching
			continue
		}
		if v.matchesWildcard(val, configValue) {
			return true
		}
	}
	return false
}

func (v *DimensionValidator) contains(slice []string, value string) bool {
	for _, item := range slice {
		if item == value {
			return true
		}
	}
	return false
}

// PrettyPrint returns a formatted string of the configuration
func PrettyPrint(config map[string]string) string {
	var parts []string
	for k, v := range config {
		parts = append(parts, fmt.Sprintf("%s=%s", k, v))
	}
	return strings.Join(parts, ", ")
}

// NewDimensionValidatorFromConfig creates a validator from a DimensionConfig,
// telling its fixed dimensions from its open ones.
func NewDimensionValidatorFromConfig(config *DimensionConfig) *DimensionValidator {
	validator := NewDimensionValidator(config.fixedDimensions(), config.Rules)
	validator.open = config.OpenDimensions()
	return validator
}

// OpenDimensionsThatApply returns the open dimensions that apply to a deploy
// target, given its fixed values, sorted.
func (v *DimensionValidator) OpenDimensionsThatApply(fixed map[string]string) []string {
	var applying []string
	for _, dimension := range v.open {
		if v.Applies(dimension, fixed) {
			applying = append(applying, dimension)
		}
	}
	return applying
}

// ToConfig exports the validator configuration as a DimensionConfig
func (v *DimensionValidator) ToConfig() *DimensionConfig {
	return &DimensionConfig{
		Dimensions: v.dimensions,
		Rules:      v.rules,
	}
}

// MarshalJSON implements custom JSON marshaling for DimensionValidator
func (v *DimensionValidator) MarshalJSON() ([]byte, error) {
	return json.Marshal(v.ToConfig())
}

// UnmarshalJSON implements custom JSON unmarshaling for DimensionValidator
func (v *DimensionValidator) UnmarshalJSON(data []byte) error {
	var config DimensionConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return err
	}

	validator := NewDimensionValidatorFromConfig(&config)
	v.dimensions = validator.dimensions
	v.rules = validator.rules
	v.open = validator.open

	return nil
}

// DimensionConfigFromMap reads a dimension group's configuration as it is
// stored. A group with none reads as one declaring nothing.
func DimensionConfigFromMap(stored map[string]any) (*DimensionConfig, error) {
	var config DimensionConfig
	if stored == nil {
		return &config, nil
	}
	data, err := json.Marshal(stored)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal dimension config: %w", err)
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal dimension config: %w", err)
	}
	return &config, nil
}

// LoadFromJSON creates a DimensionValidator from JSON bytes
func LoadFromJSON(data []byte) (*DimensionValidator, error) {
	var config DimensionConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	return NewDimensionValidatorFromConfig(&config), nil
}

// ToJSON serializes the validator to JSON bytes
func (v *DimensionValidator) ToJSON() ([]byte, error) {
	return json.MarshalIndent(v.ToConfig(), "", "  ")
}

// GetAllDimensions returns a list of all dimension names
func (v *DimensionValidator) GetAllDimensions() []string {
	dimensions := make([]string, 0, len(v.dimensions))
	for dim := range v.dimensions {
		dimensions = append(dimensions, dim)
	}
	sort.Strings(dimensions) // Sort for consistent ordering
	return dimensions
}

// GetRemainingDimensions returns dimensions that haven't been set in the config
func (v *DimensionValidator) GetRemainingDimensions(currentConfig map[string]string) []string {
	remaining := make([]string, 0)

	for dim := range v.dimensions {
		if _, exists := currentConfig[dim]; !exists {
			remaining = append(remaining, dim)
		}
	}

	sort.Strings(remaining)
	return remaining
}

// GetNextDimension returns the next dimension to configure based on current config
// Returns empty string if all dimensions are configured
func (v *DimensionValidator) GetNextDimension(currentConfig map[string]string) string {
	remaining := v.GetRemainingDimensions(currentConfig)
	if len(remaining) == 0 {
		return ""
	}
	return remaining[0]
}

// ConfigurationProgress represents the state of configuration
type ConfigurationProgress struct {
	CurrentConfig       map[string]string `json:"current_config"`
	RemainingDimensions []string          `json:"remaining_dimensions"`
	PossibleValues      PossibleValues    `json:"possible_values"`
	IsComplete          bool              `json:"is_complete"`
	IsValid             bool              `json:"is_valid"`
	ValidationErrors    []string          `json:"validation_errors,omitempty"`
}

// GetAllPossibleValues returns all possible values for all dimensions given a partial configuration
func (v *DimensionValidator) GetAllPossibleValues(currentConfig map[string]string) PossibleValues {
	result := make(PossibleValues)

	// Get all dimension names
	for dimension := range v.dimensions {
		result[dimension] = v.GetAllowedValues(dimension, currentConfig)
	}

	return result
}

// PossibleValues is GetAllPossibleValues for a partial deploy target, except
// that a dimension no valid combination matching it has, because the
// dimension does not apply there, has no possible values. Without applies
// rules every combination has every dimension, so this is
// GetAllPossibleValues.
func (v *DimensionValidator) PossibleValues(filters map[string]string) PossibleValues {
	result := v.GetAllPossibleValues(filters)
	matching := MatchCombinations(v.GetAllValidCombinations(), filters)
	if len(matching) == 0 {
		return result
	}
	for dimension := range result {
		if _, given := filters[dimension]; given {
			continue
		}
		applies := false
		for _, combination := range matching {
			if _, ok := combination[dimension]; ok {
				applies = true
				break
			}
		}
		if !applies {
			result[dimension] = []string{}
		}
	}
	return result
}

// GetConfigurationProgress returns detailed information about configuration state
func (v *DimensionValidator) GetConfigurationProgress(currentConfig map[string]string) *ConfigurationProgress {
	remaining := v.GetRemainingDimensions(currentConfig)
	possibleValues := v.GetAllPossibleValues(currentConfig)
	isComplete := len(remaining) == 0

	var isValid bool
	var validationErrors []string

	if isComplete {
		isValid, validationErrors = v.Validate(currentConfig)
	} else {
		isValid = true // Partial config is considered valid if not complete
	}

	return &ConfigurationProgress{
		CurrentConfig:       currentConfig,
		RemainingDimensions: remaining,
		PossibleValues:      possibleValues,
		IsComplete:          isComplete,
		IsValid:             isValid,
		ValidationErrors:    validationErrors,
	}
}

// PrettyPrintPossibleValues returns a formatted string of possible values
func PrettyPrintPossibleValues(pv PossibleValues) string {
	if len(pv) == 0 {
		return "No dimensions available"
	}

	// Sort dimension names for consistent output
	dimensions := make([]string, 0, len(pv))
	for dim := range pv {
		dimensions = append(dimensions, dim)
	}
	sort.Strings(dimensions)

	result := "Possible values:\n"
	for _, dim := range dimensions {
		values := pv[dim]
		if len(values) == 0 {
			result += fmt.Sprintf("  %s: [no valid values]\n", dim)
		} else {
			result += fmt.Sprintf("  %s: %v\n", dim, values)
		}
	}

	return result
}

// PrettyPrintProgress returns a formatted string of configuration progress
func PrettyPrintProgress(progress *ConfigurationProgress) string {
	result := "Configuration Progress:\n"
	result += fmt.Sprintf("  Complete: %v\n", progress.IsComplete)
	result += fmt.Sprintf("  Valid: %v\n", progress.IsValid)

	if len(progress.CurrentConfig) > 0 {
		result += fmt.Sprintf("  Current: %s\n", PrettyPrint(progress.CurrentConfig))
	} else {
		result += "  Current: [empty]\n"
	}

	if len(progress.RemainingDimensions) > 0 {
		result += fmt.Sprintf("  Remaining: %v\n", progress.RemainingDimensions)
	}

	if len(progress.ValidationErrors) > 0 {
		result += "  Errors:\n"
		for _, err := range progress.ValidationErrors {
			result += fmt.Sprintf("    - %s\n", err)
		}
	}

	result += "\n" + PrettyPrintPossibleValues(progress.PossibleValues)

	return result
}

// GetConstrainedDimensions returns dimensions that are constrained by current config
// A dimension is constrained if it has fewer possible values than its base definition
func (v *DimensionValidator) GetConstrainedDimensions(currentConfig map[string]string) map[string]struct {
	BaseValues    []string
	AllowedValues []string
	IsConstrained bool
} {
	result := make(map[string]struct {
		BaseValues    []string
		AllowedValues []string
		IsConstrained bool
	})

	for dimension, baseValues := range v.dimensions {
		allowedValues := v.GetAllowedValues(dimension, currentConfig)
		isConstrained := len(allowedValues) < len(baseValues)

		result[dimension] = struct {
			BaseValues    []string
			AllowedValues []string
			IsConstrained bool
		}{
			BaseValues:    baseValues,
			AllowedValues: allowedValues,
			IsConstrained: isConstrained,
		}
	}

	return result
}

// GetAllValidCombinations returns all valid combinations of dimension values.
// Each combination has a value on exactly the fixed dimensions that apply to
// it, so with applies rules they differ in which dimensions they have. Open
// dimensions add no values: which of them apply to a combination is
// OpenDimensionsThatApply, and a group with only open dimensions has one
// combination, with no fixed values.
func (v *DimensionValidator) GetAllValidCombinations() []map[string]string {
	dimensions := v.GetAllDimensions()
	if len(dimensions) == 0 {
		if len(v.open) > 0 {
			return []map[string]string{{}}
		}
		return []map[string]string{}
	}

	var results []map[string]string
	v.generateCombinations(dimensions, 0, make(map[string]string), &results)
	return results
}

// generateCombinations recursively generates all combinations
func (v *DimensionValidator) generateCombinations(dimensions []string, index int, current map[string]string, results *[]map[string]string) {
	if index >= len(dimensions) {
		// We have a complete configuration, validate it
		if !v.hasTheDimensionsThatApply(current) {
			return
		}
		if valid, _ := v.Validate(current); valid {
			// Make a copy of current config
			config := make(map[string]string)
			for k, v := range current {
				config[k] = v
			}
			*results = append(*results, config)
		}
		return
	}

	dimension := dimensions[index]
	allowedValues := v.GetAllowedValues(dimension, current)

	for _, value := range allowedValues {
		current[dimension] = value
		v.generateCombinations(dimensions, index+1, current, results)
		delete(current, dimension)
	}

	// A dimension that applies only somewhere may also have no value. Which
	// dimensions a combination really has is settled once every value is
	// chosen, because an applies rule can depend on any of them.
	if v.hasAppliesRules(dimension) {
		v.generateCombinations(dimensions, index+1, current, results)
	}
}
