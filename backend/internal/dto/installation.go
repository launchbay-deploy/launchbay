package dto

// InstallationResponseModel describes the installation itself rather than
// anything in an organization
type InstallationResponseModel struct {
	Version string  `json:"version" doc:"The installation's version: the operator's API_VERSION override if set, otherwise the version the build was stamped with, otherwise dev"`
	MCPURL  *string `json:"mcp_url" nullable:"true" doc:"The MCP server's URL, to give a connected app. Null when the operator has not enabled the MCP server"`
}
