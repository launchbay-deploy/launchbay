package dto

// InvalidDeploysResponseModel is an application's finished deploys to deploy
// targets its current dimension group does not permit: invalid combinations,
// which nothing can deploy to or supersede again.
type InvalidDeploysResponseModel struct {
	InvalidDeployCount  int                 `json:"invalid_deploy_count" doc:"How many finished deploys are to a deploy target the application's dimension group does not permit"`
	InvalidCombinations []map[string]string `json:"invalid_combinations" doc:"The distinct deploy targets those deploys were made against"`
}

// DeleteInvalidDeploysResponseModel is what deleting an application's deploys
// to invalid combinations removed.
type DeleteInvalidDeploysResponseModel struct {
	DeletedDeployCount int `json:"deleted_deploy_count" doc:"How many deploys were deleted, together with their steps, satellite jobs, logs and current-version rows"`
}
