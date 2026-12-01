package handler

import (
	"net/http"
	"net/url"
	"testing"
)

func TestParseCapabilities(t *testing.T) {
	tests := []struct {
		name          string
		queryParam    string
		expected      []string
		expectError   bool
		errorContains string
	}{
		{
			name:        "Valid single capability",
			queryParam:  "docker",
			expected:    []string{"docker"},
			expectError: false,
		},
		{
			name:        "Valid multiple capabilities",
			queryParam:  "docker,kubernetespod",
			expected:    []string{"docker", "kubernetespod"},
			expectError: false,
		},
		{
			name:        "Valid all capabilities",
			queryParam:  "docker,kubernetespod,argoworkflow",
			expected:    []string{"docker", "kubernetespod", "argoworkflow"},
			expectError: false,
		},
		{
			name:        "Valid with spaces",
			queryParam:  "docker, kubernetespod , argoworkflow",
			expected:    []string{"docker", "kubernetespod", "argoworkflow"},
			expectError: false,
		},
		{
			name:        "Empty capabilities",
			queryParam:  "",
			expected:    nil,
			expectError: false,
		},
		{
			name:          "Invalid capability",
			queryParam:    "invalid",
			expected:      nil,
			expectError:   true,
			errorContains: "invalid capability 'invalid'",
		},
		{
			name:          "Mixed valid and invalid",
			queryParam:    "docker,invalid,kubernetespod",
			expected:      nil,
			expectError:   true,
			errorContains: "invalid capability 'invalid'",
		},
		{
			name:          "Invalid capability with typo",
			queryParam:    "dockerr",
			expected:      nil,
			expectError:   true,
			errorContains: "invalid capability 'dockerr'",
		},
		{
			name:        "Empty items are skipped",
			queryParam:  "docker,,kubernetespod",
			expected:    []string{"docker", "kubernetespod"},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a mock request with the capabilities query parameter
			req := &http.Request{
				URL: &url.URL{
					RawQuery: url.Values{"capabilities": []string{tt.queryParam}}.Encode(),
				},
			}

			result, err := parseCapabilities(req)

			// Check error expectation
			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error but got none")
				} else if tt.errorContains != "" && !contains(err.Error(), tt.errorContains) {
					t.Errorf("Expected error to contain '%s', got '%s'", tt.errorContains, err.Error())
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error: %v", err)
				return
			}

			// Check result
			if len(result) != len(tt.expected) {
				t.Errorf("Expected %d capabilities, got %d", len(tt.expected), len(result))
				return
			}

			for i, expected := range tt.expected {
				if result[i] != expected {
					t.Errorf("Expected capability[%d] to be '%s', got '%s'", i, expected, result[i])
				}
			}
		})
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && findSubstring(s, substr))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
