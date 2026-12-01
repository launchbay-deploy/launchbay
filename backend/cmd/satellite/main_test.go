package main

import (
	"net/url"
	"testing"

	"github.com/google/uuid"
)

func TestValidateCapabilities(t *testing.T) {
	tests := []struct {
		name          string
		capabilities  []string
		expectError   bool
		errorContains string
	}{
		{
			name:         "Valid single capability - docker",
			capabilities: []string{"docker"},
			expectError:  false,
		},
		{
			name:         "Valid single capability - kubernetespod",
			capabilities: []string{"kubernetespod"},
			expectError:  false,
		},
		{
			name:         "Valid single capability - argoworkflow",
			capabilities: []string{"argoworkflow"},
			expectError:  false,
		},
		{
			name:         "Valid multiple capabilities as array",
			capabilities: []string{"docker", "kubernetespod"},
			expectError:  false,
		},
		{
			name:         "Valid multiple capabilities comma-separated",
			capabilities: []string{"docker,kubernetespod"},
			expectError:  false,
		},
		{
			name:         "Valid all capabilities",
			capabilities: []string{"docker", "kubernetespod", "argoworkflow"},
			expectError:  false,
		},
		{
			name:         "Valid with spaces",
			capabilities: []string{"docker, kubernetespod , argoworkflow"},
			expectError:  false,
		},
		{
			name:         "Empty capabilities",
			capabilities: []string{},
			expectError:  false,
		},
		{
			name:         "Nil capabilities",
			capabilities: nil,
			expectError:  false,
		},
		{
			name:          "Invalid capability",
			capabilities:  []string{"invalid"},
			expectError:   true,
			errorContains: "invalid",
		},
		{
			name:          "Invalid capability - typo",
			capabilities:  []string{"dockerr"},
			expectError:   true,
			errorContains: "dockerr",
		},
		{
			name:          "Mixed valid and invalid",
			capabilities:  []string{"docker,invalid,kubernetespod"},
			expectError:   true,
			errorContains: "invalid",
		},
		{
			name:         "Empty items are skipped",
			capabilities: []string{"docker,,kubernetespod"},
			expectError:  false,
		},
		{
			name:          "Invalid with uppercase",
			capabilities:  []string{"Docker"},
			expectError:   true,
			errorContains: "Docker",
		},
		{
			name:         "Mixed array and comma-separated",
			capabilities: []string{"docker", "kubernetespod,argoworkflow"},
			expectError:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Set the global variable
			capabilitiesList = tt.capabilities

			// The names only: whether a capability is usable is a startup
			// check that reaches Docker and the cluster, so asserting it here
			// would make the suite pass or fail on whether the machine running
			// it happens to have a kubeconfig.
			err := validateCapabilityNames()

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
			}
		})
	}
}

func TestBuildWebSocketURL(t *testing.T) {
	tests := []struct {
		name                 string
		serverAddr           string
		orgID                string
		satelliteName        string
		satelliteID          string
		capabilities         []string
		expectedCapabilities string // Expected value in query string
	}{
		{
			name:                 "No capabilities",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "test-satellite",
			satelliteID:          "",
			capabilities:         []string{},
			expectedCapabilities: "",
		},
		{
			name:                 "Single capability",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "test-satellite",
			satelliteID:          "",
			capabilities:         []string{"docker"},
			expectedCapabilities: "docker",
		},
		{
			name:                 "Multiple capabilities as array",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "test-satellite",
			satelliteID:          "",
			capabilities:         []string{"docker", "kubernetespod"},
			expectedCapabilities: "docker,kubernetespod",
		},
		{
			name:                 "All three capabilities",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "test-satellite",
			satelliteID:          "",
			capabilities:         []string{"docker", "kubernetespod", "argoworkflow"},
			expectedCapabilities: "docker,kubernetespod,argoworkflow",
		},
		{
			name:                 "Comma-separated in single flag",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "test-satellite",
			satelliteID:          "",
			capabilities:         []string{"docker,kubernetespod"},
			expectedCapabilities: "docker,kubernetespod",
		},
		{
			name:                 "Mixed array and comma-separated",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "test-satellite",
			satelliteID:          "",
			capabilities:         []string{"docker", "kubernetespod,argoworkflow"},
			expectedCapabilities: "docker,kubernetespod,argoworkflow",
		},
		{
			name:                 "With spaces (should be trimmed)",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "test-satellite",
			satelliteID:          "",
			capabilities:         []string{"docker, kubernetespod , argoworkflow"},
			expectedCapabilities: "docker,kubernetespod,argoworkflow",
		},
		{
			name:                 "Empty values filtered out",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "test-satellite",
			satelliteID:          "",
			capabilities:         []string{"docker", "", "kubernetespod"},
			expectedCapabilities: "docker,kubernetespod",
		},
		{
			name:                 "With satellite_id (reconnect)",
			serverAddr:           "localhost:8080",
			orgID:                "org123",
			satelliteName:        "",
			satelliteID:          "satellite-uuid-123",
			capabilities:         []string{"docker", "kubernetespod"},
			expectedCapabilities: "docker,kubernetespod",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Set global variables
			serverAddr = tt.serverAddr
			orgID = tt.orgID
			satelliteName = tt.satelliteName
			satelliteID = tt.satelliteID
			capabilitiesList = tt.capabilities
			targetsJSON = ""
			targetsList = []string{}
			useTLS = false

			// Use a test token
			testToken := uuid.MustParse("12345678-1234-1234-1234-123456789012")

			// Build URL
			urlStr := buildWebSocketURL(testToken)

			// Parse URL to properly handle encoding
			parsedURL, err := url.Parse(urlStr)
			if err != nil {
				t.Fatalf("Failed to parse URL: %v", err)
			}

			// Verify scheme
			if parsedURL.Scheme != "ws" {
				t.Errorf("Expected scheme 'ws', got: %s", parsedURL.Scheme)
			}

			// Verify host
			if parsedURL.Host != tt.serverAddr {
				t.Errorf("Expected host %s, got: %s", tt.serverAddr, parsedURL.Host)
			}

			// Verify path
			expectedPath := "/api/v1/organizations/" + tt.orgID + "/satellites/ws"
			if parsedURL.Path != expectedPath {
				t.Errorf("Expected path %s, got: %s", expectedPath, parsedURL.Path)
			}

			// Get query parameters
			query := parsedURL.Query()

			// Verify token parameter
			if query.Get("token") != testToken.String() {
				t.Errorf("Expected token=%s, got: %s", testToken.String(), query.Get("token"))
			}

			// Verify satellite_id or name parameter
			if tt.satelliteID != "" {
				if query.Get("satellite_id") != tt.satelliteID {
					t.Errorf("Expected satellite_id=%s, got: %s", tt.satelliteID, query.Get("satellite_id"))
				}
			} else if tt.satelliteName != "" {
				if query.Get("name") != tt.satelliteName {
					t.Errorf("Expected name=%s, got: %s", tt.satelliteName, query.Get("name"))
				}
			}

			// Verify capabilities parameter
			if tt.expectedCapabilities != "" {
				actualCaps := query.Get("capabilities")
				if actualCaps != tt.expectedCapabilities {
					t.Errorf("Expected capabilities=%s, got: %s", tt.expectedCapabilities, actualCaps)
				}
			} else {
				// Should not have capabilities parameter
				if query.Has("capabilities") {
					t.Errorf("Expected URL to not contain capabilities parameter, got: %s", query.Get("capabilities"))
				}
			}
		})
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && findSubstring(s, substr)
}

func findSubstring(s, substr string) bool {
	if len(s) < len(substr) {
		return false
	}
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
