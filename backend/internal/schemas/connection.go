package schemas

// GithubConnectionConfig represents the configuration schema for a Github connection
type GithubConnectionConfig struct {
	InstallationID int64    `json:"installation_id" doc:"GitHub App installation ID"`
	Repositories   []string `json:"repositories" doc:"List of repository names"`
}
