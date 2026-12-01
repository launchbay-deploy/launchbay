package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/ent/application"
	"launchbay/ent/deploy"
	"launchbay/internal/dto"
	"launchbay/internal/repository"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deployTo asks for a deploy of the version to env=<env>.
func (f *requirementsFixture) deployTo(t *testing.T, appID, versionID uuid.UUID, env string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPost, f.appsPath()+"/"+appID.String()+"/deploys", map[string]any{
		"version_id": versionID,
		"targets":    map[string]string{"env": env},
	})
}

// appWithDeployIn creates an application with one deploy to env=dev, moved
// to the given status directly, as the worker would.
func (f *requirementsFixture) appWithDeployIn(t *testing.T, status deploy.Status) (dto.ApplicationDetailResponseModel, uuid.UUID) {
	t.Helper()
	app := f.mustCreateApp(t, nil, nil)
	version := f.addVersion(t, app.ID, "1.0.0")
	first := createdDeploy(t, f.deployTo(t, app.ID, version, "dev"))
	_, err := f.client.Deploy.Update().
		Where(deploy.PublicID(first.ID)).
		SetStatus(status).
		Save(context.Background())
	require.NoError(t, err)
	return app, version
}

func TestADeployThatHasNotFinishedBlocksASecondToTheSameTarget(t *testing.T) {
	f := setupRequirementsFixture(t)
	ctx := context.Background()

	for _, status := range repository.LiveDeployStatuses {
		t.Run(string(status), func(t *testing.T) {
			app, version := f.appWithDeployIn(t, status)

			w := f.deployTo(t, app.ID, version, "dev")
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.Contains(t, readProblem(t, w).Detail, "already in progress")

			// The re-check under the application's lock refuses it too, for a
			// deploy that got past the first check before this one was saved.
			entApp := f.client.Application.Query().Where(application.PublicID(app.ID)).OnlyX(ctx)
			group := entApp.QueryDimensiongroup().OnlyX(ctx)
			entVersion := entApp.QueryVersions().OnlyX(ctx)
			_, err := repository.NewDeployRepository(f.client).Create(ctx, group, map[string]string{"env": "dev"},
				nil, nil, nil, entVersion.ID, entApp.ID, repository.DeployCreatedBy{}, nil, nil)
			assert.ErrorIs(t, err, repository.ErrTargetBusy)

			// Another target is free.
			createdDeploy(t, f.deployTo(t, app.ID, version, "prod"))
		})
	}
}

func TestAFinishedDeployDoesNotBlockTheNext(t *testing.T) {
	f := setupRequirementsFixture(t)

	for _, status := range []deploy.Status{deploy.StatusSuccess, deploy.StatusFailure, deploy.StatusCancelled} {
		t.Run(string(status), func(t *testing.T) {
			app, version := f.appWithDeployIn(t, status)
			createdDeploy(t, f.deployTo(t, app.ID, version, "dev"))
		})
	}
}

func TestCurrentlyExecutingStillListsOnlyPendingAndRunning(t *testing.T) {
	f := setupRequirementsFixture(t)

	for status, listed := range map[deploy.Status]bool{
		deploy.StatusPending:    true,
		deploy.StatusRunning:    true,
		deploy.StatusAccepted:   false,
		deploy.StatusCancelling: false,
	} {
		t.Run(string(status), func(t *testing.T) {
			app, _ := f.appWithDeployIn(t, status)
			var detail dto.ApplicationDetailResponseModel
			f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+app.ID.String(), nil), http.StatusOK, &detail)
			if listed {
				assert.Len(t, detail.CurrentlyExecuting, 1)
			} else {
				assert.Empty(t, detail.CurrentlyExecuting)
			}
		})
	}
}
