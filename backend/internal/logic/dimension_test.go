package logic

import (
	"encoding/json"
	"testing"
)

func TestGetAllowedValues(t *testing.T) {
	dimensions := map[string][]string{
		"environment": {"dev", "prod"},
		"region":      {"us", "eu"},
	}

	rules := []DimensionRule{
		{
			When:     map[string][]string{"environment": {"dev"}},
			Then:     map[string][]string{"region": {"eu"}},
			RuleType: RuleTypeRestrict,
		},
	}

	validator := NewDimensionValidator(dimensions, rules)

	config := map[string]string{"environment": "dev"}
	allowed := validator.GetAllowedValues("region", config)

	if len(allowed) != 1 || allowed[0] != "eu" {
		t.Errorf("Expected [eu], got %v", allowed)
	}
}

func TestGetAllowedValuesMultiDimension(t *testing.T) {
	dimensions := map[string][]string{
		"environment": {"dev", "prod"},
		"region":      {"us", "eu"},
		"tenant":      {"tenant1", "tenant2"},
	}

	rules := []DimensionRule{
		{
			When:     map[string][]string{"environment": {"prod"}, "region": {"us"}},
			Then:     map[string][]string{"tenant": {"tenant1"}},
			RuleType: RuleTypeRestrict,
		},
	}

	validator := NewDimensionValidator(dimensions, rules)

	config := map[string]string{"environment": "prod", "region": "us"}
	allowed := validator.GetAllowedValues("tenant", config)

	// for prod, allow only tenant1
	if len(allowed) != 1 || allowed[0] != "tenant1" {
		t.Errorf("Expected [tenant1], got %v", allowed)
	}

	newConfig := map[string]string{"environment": "dev", "region": "us"}
	newAllowed := validator.GetAllowedValues("tenant", newConfig)

	//for dev, allow both tenants
	if len(newAllowed) != 2 {
		t.Errorf("Expected [tenant1], got %v", allowed)
	}
}

func TestValidate(t *testing.T) {
	dimensions := map[string][]string{
		"environment": {"dev", "prod"},
		"region":      {"us", "eu"},
	}

	rules := []DimensionRule{
		{
			When:     map[string][]string{"environment": {"dev"}},
			Then:     map[string][]string{"region": {"eu"}},
			RuleType: RuleTypeRestrict,
		},
	}

	validator := NewDimensionValidator(dimensions, rules)

	// Invalid config
	config := map[string]string{
		"environment": "dev",
		"region":      "us",
	}
	valid, errors := validator.Validate(config)
	if valid {
		t.Error("Expected validation to fail")
	}
	if len(errors) == 0 {
		t.Error("Expected errors")
	}

	// Valid config
	config = map[string]string{
		"environment": "dev",
		"region":      "eu",
	}
	valid, errors = validator.Validate(config)
	if !valid {
		t.Errorf("Expected validation to pass, got errors: %v", errors)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	originalJSON := `{
  "dimensions": {
    "environment": ["dev", "staging", "prod"],
    "region": ["us", "eu", "asia"],
    "tenant": ["acme", "globex", "initech"]
  },
  "rules": [
    {
      "when": {
        "environment": ["dev"]
      },
      "then": {
        "region": ["eu"]
      },
      "rule_type": "restrict",
      "priority": 0
    },
    {
      "when": {
        "environment": ["prod"]
      },
      "then": {
        "region": ["us", "eu"]
      },
      "rule_type": "restrict",
      "priority": 0
    },
    {
      "when": {
        "region": ["asia"]
      },
      "then": {
        "tenant": ["acme"]
      },
      "rule_type": "restrict",
      "priority": 0
    }
  ]
}`

	// Load from JSON string
	validator, err := LoadFromJSON([]byte(originalJSON))
	if err != nil {
		t.Fatalf("Failed to load from JSON: %v", err)
	}

	// Test validator functionality
	t.Run("DevEnvironmentRestriction", func(t *testing.T) {
		config := map[string]string{"environment": "dev"}
		allowedRegions := validator.GetAllowedValues("region", config)

		if len(allowedRegions) != 1 || allowedRegions[0] != "eu" {
			t.Errorf("Expected [eu], got %v", allowedRegions)
		}
	})

	t.Run("ProdEnvironmentRestriction", func(t *testing.T) {
		config := map[string]string{"environment": "prod"}
		allowedRegions := validator.GetAllowedValues("region", config)

		if len(allowedRegions) != 2 {
			t.Errorf("Expected 2 regions for prod, got %d", len(allowedRegions))
		}

		hasUS := false
		hasEU := false
		for _, region := range allowedRegions {
			if region == "us" {
				hasUS = true
			}
			if region == "eu" {
				hasEU = true
			}
		}

		if !hasUS || !hasEU {
			t.Errorf("Expected [us, eu], got %v", allowedRegions)
		}
	})

	t.Run("AsiaRestriction", func(t *testing.T) {
		config := map[string]string{
			"environment": "prod",
			"region":      "asia",
			"tenant":      "globex",
		}
		valid, errors := validator.Validate(config)

		if valid {
			t.Error("Expected validation to fail for globex in asia")
		}

		if len(errors) == 0 {
			t.Error("Expected validation errors")
		}

		t.Logf("Validation errors: %v", errors)
	})

	// Marshal back to JSON and compare structure
	outputJSON, err := validator.ToJSON()
	if err != nil {
		t.Fatalf("Failed to marshal back to JSON: %v", err)
	}

	t.Logf("Output JSON:\n%s", string(outputJSON))

	// Verify the JSON can be parsed again
	var originalConfig, outputConfig DimensionConfig
	if err := json.Unmarshal([]byte(originalJSON), &originalConfig); err != nil {
		t.Fatalf("Failed to unmarshal original JSON: %v", err)
	}
	if err := json.Unmarshal(outputJSON, &outputConfig); err != nil {
		t.Fatalf("Failed to unmarshal output JSON: %v", err)
	}

	// Compare dimensions count
	if len(originalConfig.Dimensions) != len(outputConfig.Dimensions) {
		t.Errorf("Dimension count mismatch: original=%d, output=%d",
			len(originalConfig.Dimensions), len(outputConfig.Dimensions))
	}

	// Compare rules count
	if len(originalConfig.Rules) != len(outputConfig.Rules) {
		t.Errorf("Rules count mismatch: original=%d, output=%d",
			len(originalConfig.Rules), len(outputConfig.Rules))
	}
}

func TestComplexRuleTypes(t *testing.T) {
	jsonConfig := `{
	  "dimensions": {
		"environment": ["dev", "prod"],
		"region": ["us", "eu"],
		"tier": ["free", "premium", "enterprise"]
	  },
	  "rules": [
		{
		  "when": {
			"environment": ["prod"],
			"tier": ["free"]
		  },
		  "then": {
			"region": ["us"]
		  },
		  "rule_type": "forbid",
		  "priority": 10
		},
		{
		  "when": {
			"tier": ["enterprise"]
		  },
		  "then": {
			"environment": ["prod"]
		  },
		  "rule_type": "restrict",
		  "priority": 5
		}
	  ]
	}`

	validator, err := LoadFromJSON([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("Failed to load JSON: %v", err)
	}

	t.Run("ForbidRule", func(t *testing.T) {
		config := map[string]string{
			"environment": "prod",
			"tier":        "free",
			"region":      "us",
		}
		valid, errors := validator.Validate(config)

		if valid {
			t.Error("Expected validation to fail (forbid rule)")
		}

		t.Logf("Forbid rule errors: %v", errors)
	})

	t.Run("RestrictToSingleValue", func(t *testing.T) {
		config := map[string]string{
			"tier":        "enterprise",
			"environment": "dev",
			"region":      "us",
		}
		valid, errors := validator.Validate(config)

		if valid {
			t.Error("Expected validation to fail (restrict to single value)")
		}

		t.Logf("Restrict rule errors: %v", errors)
	})

	t.Run("RestrictToSingleValueSuccess", func(t *testing.T) {
		config := map[string]string{
			"tier":        "enterprise",
			"environment": "prod",
			"region":      "eu",
		}
		valid, errors := validator.Validate(config)

		if !valid {
			t.Errorf("Expected validation to pass, got errors: %v", errors)
		}
	})
}

func TestInvalidJSON(t *testing.T) {
	invalidJSON := `{
  "dimensions": {
    "environment": ["dev", "prod"]
  },
  "rules": [
    {
      "when": {"environment": ["dev"]},
      "then": {"region": ["eu"]},
      "rule_type": "invalid_type"
    }
  ]
}`

	_, err := LoadFromJSON([]byte(invalidJSON))
	// Should not error on invalid rule_type, it just becomes that string value
	if err != nil {
		t.Logf("Error loading invalid JSON (expected): %v", err)
	}
}

func TestEmptyConfig(t *testing.T) {
	jsonConfig := `{
  "dimensions": {},
  "rules": []
}`

	validator, err := LoadFromJSON([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("Failed to load empty config: %v", err)
	}

	config := map[string]string{"environment": "dev"}
	valid, errors := validator.Validate(config)

	if !valid {
		t.Errorf("Empty config should validate any configuration, got errors: %v", errors)
	}
}

func TestNegationInConditions(t *testing.T) {
	jsonConfig := `{
		"dimensions": {
			"environment": ["dev", "staging", "prod"],
			"region": ["us", "eu", "asia"],
			"tier": ["free", "premium", "enterprise"]
		},
		"rules": [
			{
				"when": {
					"environment": ["!dev"]
				},
				"then": {
					"tier": ["premium", "enterprise"]
				},
				"rule_type": "restrict",
				"priority": 10
			},
			{
				"when": {
					"region": ["!asia"]
				},
				"then": {
					"tier": ["free", "premium", "enterprise"]
				},
				"rule_type": "restrict",
				"priority": 5
			}
		]
	}`

	validator, err := LoadFromJSON([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("Failed to load JSON: %v", err)
	}

	t.Run("SingleNegation_String", func(t *testing.T) {
		// When environment is NOT dev (e.g., prod), tier should be restricted to premium/enterprise
		config := map[string]string{"environment": "prod", "region": "us"}
		allowedTiers := validator.GetAllowedValues("tier", config)

		// Should have 2 tiers (premium, enterprise) because environment is not dev
		if len(allowedTiers) != 2 {
			t.Errorf("Expected 2 tiers for prod, got %d: %v", len(allowedTiers), allowedTiers)
		}
	})

	t.Run("SingleNegation_DoesNotMatch", func(t *testing.T) {
		// When environment IS dev, the !dev rule should not apply
		config := map[string]string{"environment": "dev", "region": "us"}
		allowedTiers := validator.GetAllowedValues("tier", config)

		// Should have all 3 tiers because the !dev rule doesn't match
		if len(allowedTiers) != 3 {
			t.Errorf("Expected 3 tiers for dev, got %d: %v", len(allowedTiers), allowedTiers)
		}
	})

	t.Run("ArrayNegation", func(t *testing.T) {
		// When region is NOT asia (e.g., us or eu), tier can be anything
		config := map[string]string{"environment": "dev", "region": "us"}
		allowedTiers := validator.GetAllowedValues("tier", config)

		// Should have all 3 tiers because region is not asia
		if len(allowedTiers) != 3 {
			t.Errorf("Expected 3 tiers for region=us, got %d: %v", len(allowedTiers), allowedTiers)
		}
	})

	t.Run("ArrayNegation_DoesNotMatch", func(t *testing.T) {
		// When region IS asia, the !asia rule should not apply
		config := map[string]string{"environment": "dev", "region": "asia"}
		allowedTiers := validator.GetAllowedValues("tier", config)

		// Should have all 3 tiers because the !asia rule doesn't match
		if len(allowedTiers) != 3 {
			t.Errorf("Expected 3 tiers for region=asia, got %d: %v", len(allowedTiers), allowedTiers)
		}
	})

	t.Run("CombinedNegation", func(t *testing.T) {
		// When environment is NOT dev AND region is NOT asia
		config := map[string]string{"environment": "prod", "region": "us"}
		allowedTiers := validator.GetAllowedValues("tier", config)

		// Both rules apply, so intersection: [premium, enterprise] ∩ [free, premium, enterprise] = [premium, enterprise]
		if len(allowedTiers) != 2 {
			t.Errorf("Expected 2 tiers (premium, enterprise), got %d: %v", len(allowedTiers), allowedTiers)
		}
	})
}

func TestMultipleNegationsInArray(t *testing.T) {
	jsonConfig := `{
		"dimensions": {
			"environment": ["dev", "staging", "prod"],
			"feature": ["feature-a", "feature-b", "feature-c"]
		},
		"rules": [
			{
				"when": {
					"environment": ["!dev", "!staging"]
				},
				"then": {
					"feature": ["feature-a"]
				},
				"rule_type": "restrict",
				"priority": 10
			}
		]
	}`

	validator, err := LoadFromJSON([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("Failed to load JSON: %v", err)
	}

	t.Run("AllNegations_Matches", func(t *testing.T) {
		// When environment is NOT dev AND NOT staging (i.e., prod)
		config := map[string]string{"environment": "prod"}
		allowedFeatures := validator.GetAllowedValues("feature", config)

		// Rule should apply, restricting to feature-a
		if len(allowedFeatures) != 1 || allowedFeatures[0] != "feature-a" {
			t.Errorf("Expected [feature-a], got %v", allowedFeatures)
		}
	})

	t.Run("AllNegations_DoesNotMatch_Dev", func(t *testing.T) {
		// When environment IS dev, rule should not apply
		config := map[string]string{"environment": "dev"}
		allowedFeatures := validator.GetAllowedValues("feature", config)

		// Should have all features
		if len(allowedFeatures) != 3 {
			t.Errorf("Expected 3 features for dev, got %d: %v", len(allowedFeatures), allowedFeatures)
		}
	})

	t.Run("AllNegations_DoesNotMatch_Staging", func(t *testing.T) {
		// When environment IS staging, rule should not apply
		config := map[string]string{"environment": "staging"}
		allowedFeatures := validator.GetAllowedValues("feature", config)

		// Should have all features
		if len(allowedFeatures) != 3 {
			t.Errorf("Expected 3 features for staging, got %d: %v", len(allowedFeatures), allowedFeatures)
		}
	})
}

func TestWildcardMatching(t *testing.T) {
	jsonConfig := `{
		"dimensions": {
			"environment": ["dev", "dev-east", "dev-west", "prod", "prod-east", "prod-west", "staging"],
			"service": ["api-gateway", "api-auth", "web-frontend", "worker-queue"]
		},
		"rules": [
			{
				"when": {
					"environment": ["prod*"]
				},
				"then": {
					"service": ["api-gateway", "api-auth"]
				},
				"rule_type": "restrict",
				"priority": 10
			},
			{
				"when": {
					"environment": ["dev*"]
				},
				"then": {
					"service": ["web-frontend", "worker-queue"]
				},
				"rule_type": "restrict",
				"priority": 10
			},
			{
				"when": {
					"service": ["api-*"]
				},
				"then": {
					"environment": ["prod", "prod-east", "prod-west"]
				},
				"rule_type": "restrict",
				"priority": 5
			}
		]
	}`

	validator, err := LoadFromJSON([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("Failed to load JSON: %v", err)
	}

	t.Run("Wildcard_PrefixMatch", func(t *testing.T) {
		// prod* should match prod, prod-east, prod-west
		config := map[string]string{"environment": "prod"}
		allowedServices := validator.GetAllowedValues("service", config)

		// Should have api-gateway and api-auth only
		if len(allowedServices) != 2 {
			t.Errorf("Expected 2 services, got %d: %v", len(allowedServices), allowedServices)
		}
	})

	t.Run("Wildcard_PrefixMatch_WithSuffix", func(t *testing.T) {
		// prod* should match prod-east
		config := map[string]string{"environment": "prod-east"}
		allowedServices := validator.GetAllowedValues("service", config)

		// Should have api-gateway and api-auth only
		if len(allowedServices) != 2 {
			t.Errorf("Expected 2 services, got %d: %v", len(allowedServices), allowedServices)
		}
	})

	t.Run("Wildcard_DevPrefix", func(t *testing.T) {
		// dev* should match dev-west
		config := map[string]string{"environment": "dev-west"}
		allowedServices := validator.GetAllowedValues("service", config)

		// Should have web-frontend and worker-queue
		if len(allowedServices) != 2 {
			t.Errorf("Expected 2 services, got %d: %v", len(allowedServices), allowedServices)
		}
	})

	t.Run("Wildcard_ServicePrefix", func(t *testing.T) {
		// When service matches api-*, only prod environments allowed
		config := map[string]string{"environment": "staging", "service": "api-gateway"}
		allowedEnvironments := validator.GetAllowedValues("environment", config)

		// Should only have prod environments
		if len(allowedEnvironments) != 3 {
			t.Errorf("Expected 3 environments (prod*), got %d: %v", len(allowedEnvironments), allowedEnvironments)
		}
	})

	t.Run("Wildcard_NoMatch", func(t *testing.T) {
		// staging doesn't match any wildcard rules
		config := map[string]string{"environment": "staging"}
		allowedServices := validator.GetAllowedValues("service", config)

		// Should have all services
		if len(allowedServices) != 4 {
			t.Errorf("Expected 4 services for staging, got %d: %v", len(allowedServices), allowedServices)
		}
	})
}

func TestWildcardWithNegation(t *testing.T) {
	jsonConfig := `{
		"dimensions": {
			"environment": ["dev", "dev-temp", "staging", "prod", "prod-canary"],
			"tier": ["free", "premium", "enterprise"]
		},
		"rules": [
			{
				"when": {
					"environment": ["!prod*"]
				},
				"then": {
					"tier": ["free"]
				},
				"rule_type": "restrict",
				"priority": 10
			}
		]
	}`

	validator, err := LoadFromJSON([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("Failed to load JSON: %v", err)
	}

	t.Run("NegatedWildcard_DoesNotMatch", func(t *testing.T) {
		// !prod* means NOT matching prod*, so dev should match the condition
		config := map[string]string{"environment": "dev"}
		allowedTiers := validator.GetAllowedValues("tier", config)

		// Should have only free tier
		if len(allowedTiers) != 1 || allowedTiers[0] != "free" {
			t.Errorf("Expected [free], got %v", allowedTiers)
		}
	})

	t.Run("NegatedWildcard_Matches", func(t *testing.T) {
		// !prod* means NOT matching prod*, so prod should NOT match the condition
		config := map[string]string{"environment": "prod"}
		allowedTiers := validator.GetAllowedValues("tier", config)

		// Should have all tiers because rule doesn't apply
		if len(allowedTiers) != 3 {
			t.Errorf("Expected 3 tiers for prod, got %d: %v", len(allowedTiers), allowedTiers)
		}
	})

	t.Run("NegatedWildcard_MatchesCanary", func(t *testing.T) {
		// !prod* means NOT matching prod*, so prod-canary should NOT match the condition
		config := map[string]string{"environment": "prod-canary"}
		allowedTiers := validator.GetAllowedValues("tier", config)

		// Should have all tiers because rule doesn't apply
		if len(allowedTiers) != 3 {
			t.Errorf("Expected 3 tiers for prod-canary, got %d: %v", len(allowedTiers), allowedTiers)
		}
	})
}

func TestWildcardArrayMatching(t *testing.T) {
	jsonConfig := `{
		"dimensions": {
			"environment": ["dev", "staging-1", "staging-2", "prod"],
			"feature": ["feature-a", "feature-b", "feature-c"]
		},
		"rules": [
			{
				"when": {
					"environment": ["dev", "staging-*"]
				},
				"then": {
					"feature": ["feature-a", "feature-b"]
				},
				"rule_type": "restrict",
				"priority": 10
			}
		]
	}`

	validator, err := LoadFromJSON([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("Failed to load JSON: %v", err)
	}

	t.Run("ArrayWithWildcard_ExactMatch", func(t *testing.T) {
		// dev matches exactly
		config := map[string]string{"environment": "dev"}
		allowedFeatures := validator.GetAllowedValues("feature", config)

		// Should have feature-a and feature-b
		if len(allowedFeatures) != 2 {
			t.Errorf("Expected 2 features, got %d: %v", len(allowedFeatures), allowedFeatures)
		}
	})

	t.Run("ArrayWithWildcard_WildcardMatch", func(t *testing.T) {
		// staging-1 matches staging-*
		config := map[string]string{"environment": "staging-1"}
		allowedFeatures := validator.GetAllowedValues("feature", config)

		// Should have feature-a and feature-b
		if len(allowedFeatures) != 2 {
			t.Errorf("Expected 2 features, got %d: %v", len(allowedFeatures), allowedFeatures)
		}
	})

	t.Run("ArrayWithWildcard_NoMatch", func(t *testing.T) {
		// prod doesn't match
		config := map[string]string{"environment": "prod"}
		allowedFeatures := validator.GetAllowedValues("feature", config)

		// Should have all features
		if len(allowedFeatures) != 3 {
			t.Errorf("Expected 3 features, got %d: %v", len(allowedFeatures), allowedFeatures)
		}
	})
}

// The order combinations come back in used to depend on Go's map iteration,
// so identical calls could disagree. Anything consuming the endpoint saw rows
// move under it, and a table in the UI reshuffled between visits.

func TestGetAllowedValuesKeepsDeclaredOrder(t *testing.T) {
	// Declared order is meaningful: dev, staging, prod is a progression, and
	// alphabetical would put prod in the middle of it.
	dimensions := map[string][]string{"environment": {"dev", "staging", "prod"}}
	validator := NewDimensionValidator(dimensions, nil)

	for attempt := 0; attempt < 50; attempt++ {
		allowed := validator.GetAllowedValues("environment", map[string]string{})
		if len(allowed) != 3 || allowed[0] != "dev" || allowed[1] != "staging" || allowed[2] != "prod" {
			t.Fatalf("attempt %d: expected [dev staging prod], got %v", attempt, allowed)
		}
	}
}

func TestGetAllowedValuesKeepsDeclaredOrderAfterRules(t *testing.T) {
	// A rule narrows the set; what survives should still be in the order it
	// was declared, not the order the rule happened to name them in.
	dimensions := map[string][]string{"environment": {"dev", "staging", "prod"}, "region": {"us", "eu", "ap"}}
	rules := []DimensionRule{{
		When:     map[string][]string{"environment": {"prod"}},
		Then:     map[string][]string{"region": {"ap", "us"}},
		RuleType: RuleTypeRestrict,
	}}
	validator := NewDimensionValidator(dimensions, rules)

	for attempt := 0; attempt < 50; attempt++ {
		allowed := validator.GetAllowedValues("region", map[string]string{"environment": "prod"})
		if len(allowed) != 2 || allowed[0] != "us" || allowed[1] != "ap" {
			t.Fatalf("attempt %d: expected [us ap] in declared order, got %v", attempt, allowed)
		}
	}
}

func TestGetAllValidCombinationsIsStable(t *testing.T) {
	dimensions := map[string][]string{
		"environment": {"dev", "staging", "prod"},
		"region":      {"us-east", "us-west", "eu-west"},
		"tenant":      {"tenant-a", "tenant-b"},
	}
	rules := []DimensionRule{{
		When:     map[string][]string{"environment": {"dev"}},
		Then:     map[string][]string{"region": {"us-east"}},
		RuleType: RuleTypeRestrict,
	}}
	validator := NewDimensionValidator(dimensions, rules)

	first := validator.GetAllValidCombinations()
	if len(first) == 0 {
		t.Fatal("expected some combinations")
	}

	for attempt := 0; attempt < 50; attempt++ {
		again := validator.GetAllValidCombinations()
		if len(again) != len(first) {
			t.Fatalf("attempt %d: got %d combinations, first call gave %d", attempt, len(again), len(first))
		}
		for i := range first {
			for dimension, value := range first[i] {
				if again[i][dimension] != value {
					t.Fatalf("attempt %d: row %d differs: %v then %v", attempt, i, first[i], again[i])
				}
			}
		}
	}
}

func TestGetAllValidCombinationsOrdersByDeclaration(t *testing.T) {
	// Dimensions are walked in sorted name order, and within each dimension the
	// values come in the order they were declared, so the first rows are the
	// first declared value of every dimension.
	dimensions := map[string][]string{
		"environment": {"dev", "staging", "prod"},
		"region":      {"us", "eu"},
	}
	validator := NewDimensionValidator(dimensions, nil)

	combinations := validator.GetAllValidCombinations()
	want := []map[string]string{
		{"environment": "dev", "region": "us"},
		{"environment": "dev", "region": "eu"},
		{"environment": "staging", "region": "us"},
		{"environment": "staging", "region": "eu"},
		{"environment": "prod", "region": "us"},
		{"environment": "prod", "region": "eu"},
	}
	if len(combinations) != len(want) {
		t.Fatalf("expected %d combinations, got %d: %v", len(want), len(combinations), combinations)
	}
	for i, expected := range want {
		for dimension, value := range expected {
			if combinations[i][dimension] != value {
				t.Fatalf("row %d: expected %v, got %v", i, expected, combinations[i])
			}
		}
	}
}

// Validation errors were built by ranging a map too, so a config breaking a
// rule on two dimensions at once reported them in a different order each run.
func TestValidateReportsErrorsInAStableOrder(t *testing.T) {
	dimensions := map[string][]string{
		"environment": {"dev", "prod"},
		"region":      {"us", "eu"},
		"tenant":      {"a", "b"},
	}
	rules := []DimensionRule{{
		When:     map[string][]string{"environment": {"prod"}},
		Then:     map[string][]string{"region": {"us"}, "tenant": {"a"}},
		RuleType: RuleTypeRestrict,
	}}
	validator := NewDimensionValidator(dimensions, rules)

	broken := map[string]string{"environment": "prod", "region": "eu", "tenant": "b"}

	valid, first := validator.Validate(broken)
	if valid || len(first) != 2 {
		t.Fatalf("expected two violations, got valid=%v errors=%v", valid, first)
	}

	for attempt := 0; attempt < 50; attempt++ {
		_, again := validator.Validate(broken)
		for i := range first {
			if again[i] != first[i] {
				t.Fatalf("attempt %d: error %d differs:\n  %s\n  %s", attempt, i, first[i], again[i])
			}
		}
	}
}
