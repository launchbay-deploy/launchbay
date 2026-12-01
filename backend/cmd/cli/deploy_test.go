package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTargets(t *testing.T) {
	got, err := parseTargets([]string{"env=prod", "region=eu"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"env": "prod", "region": "eu"}, got)

	_, err = parseTargets([]string{"env"})
	assert.Error(t, err)
	_, err = parseTargets([]string{"env=prod", "env=dev"})
	assert.Error(t, err, "one value per dimension")
}

func TestDeployRequestBodyCarriesTheForceOnlyWithAReason(t *testing.T) {
	plain, err := json.Marshal(deployRequestBody("v1", map[string]string{"env": "prod"}, ""))
	require.NoError(t, err)
	assert.JSONEq(t, `{"version_id":"v1","targets":{"env":"prod"}}`, string(plain))

	forced, err := json.Marshal(deployRequestBody("v1", map[string]string{"env": "prod"}, "prod is down"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"version_id":"v1","targets":{"env":"prod"},"force":{"reason":"prod is down"}}`, string(forced))
}
