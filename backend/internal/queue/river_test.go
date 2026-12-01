package queue

import (
	"encoding/json"
	"errors"
	edeploy "launchbay/ent/deploy"
	"launchbay/internal/repository"
	"testing"

	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A deploy whose initialization fails validation has ended, so it records
// when, or its duration never stops.
func TestDeployErrorHandler_InitializeValidationFailure_MarksDeployFinished(t *testing.T) {
	_, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)
	args, err := json.Marshal(InitializeDeployJobArgs{DeployID: deploy.PublicID.String()})
	require.NoError(t, err)

	handler := NewDeployErrorHandler(repository.NewDeployRepository(client))
	result := handler.HandleError(ctx, &rivertype.JobRow{Kind: "initialize_deploy", EncodedArgs: args},
		errors.New("validation failed: no steps"))
	require.NotNil(t, result)
	assert.True(t, result.SetCancelled)

	updated, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, edeploy.StatusFailure, updated.Status)
	assert.False(t, updated.Finished.IsZero(), "a failed deploy must record when it finished")
}
