package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/config"
	"launchbay/internal/dto"
	"launchbay/internal/repository"
	"launchbay/internal/schemas"

	"github.com/google/uuid"
)

// ConnectionService defines the interface for connection business logic
type ConnectionService interface {
	GetAllByOrganizationPublicID(ctx context.Context, orgPublicID uuid.UUID) ([]dto.ConnectionListResponseModel, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.ConnectionDetailResponseModel, error)
	Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateConnectionRequestModel) (*dto.ConnectionDetailResponseModel, error)
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateConnectionRequestModel) (*dto.ConnectionDetailResponseModel, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) error
	GetGitHubInstallationURL(ctx context.Context, orgPublicID uuid.UUID) (*dto.GitHubInstallationURLResponseModel, error)
	HandleGitHubCallback(ctx context.Context, orgPublicID uuid.UUID, state string, installationID int64, repositories []string) (*dto.ConnectionDetailResponseModel, error)
	UpdateConnectionByInstallationID(ctx context.Context, installationID int64, connectionName *string, repositories *[]string) error
	UpdateRepositoriesByInstallationID(ctx context.Context, installationID int64, repositories []string) error
	UpdateNameByInstallationID(ctx context.Context, installationID int64, connectionName string) error
	DeleteByInstallationID(ctx context.Context, installationID int64) error
	AddRepositoriesToInstallation(ctx context.Context, installationID int64, repositoriesToAdd []string, repositoriesToRemove []string) error
	GetOrganizationPublicIDByInstallationID(ctx context.Context, installationID int64) (*uuid.UUID, error)
}

// connectionService implements ConnectionService
type connectionService struct {
	repo    repository.ConnectionRepository
	orgRepo repository.OrganizationRepository
	config  *config.Config
}

// NewConnectionService creates a new connection service
func NewConnectionService(repo repository.ConnectionRepository, orgRepo repository.OrganizationRepository, cfg *config.Config) ConnectionService {
	return &connectionService{
		repo:    repo,
		orgRepo: orgRepo,
		config:  cfg,
	}
}

// GetAllByOrganizationPublicID retrieves all connections for an organization
func (s *connectionService) GetAllByOrganizationPublicID(ctx context.Context, orgPublicID uuid.UUID) ([]dto.ConnectionListResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	connections, err := s.repo.GetAllByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	response := make([]dto.ConnectionListResponseModel, len(connections))
	for i, conn := range connections {
		response[i] = s.toListDTO(conn)
	}

	return response, nil
}

// GetByPublicID retrieves a connection by its public ID within an organization
func (s *connectionService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.ConnectionDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	conn, err := s.repo.GetByPublicID(ctx, publicID, org.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(conn)
	return &response, nil
}

// Create creates a new connection
func (s *connectionService) Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateConnectionRequestModel) (*dto.ConnectionDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	conn, err := s.repo.Create(ctx, req.Name, req.Type, req.ProviderID, req.Config, org.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(conn)
	return &response, nil
}

// Update updates a connection within an organization
func (s *connectionService) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateConnectionRequestModel) (*dto.ConnectionDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	conn, err := s.repo.Update(ctx, publicID, req.Name, req.Type, req.Config, org.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(conn)
	return &response, nil
}

// Delete deletes a connection within an organization
func (s *connectionService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) error {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return err
	}

	return s.repo.Delete(ctx, publicID, org.ID)
}

// ErrGitHubAppNotConfigured means this installation has no GitHub App, so
// nothing can be connected to GitHub.
var ErrGitHubAppNotConfigured = errors.New("the GitHub integration is not configured on this Launchbay installation: an administrator needs to register a GitHub App and set GITHUB_APP_NAME, GITHUB_APP_ID and GITHUB_APP_PRIVATE_KEY_PATH")

// GetGitHubInstallationURL generates the GitHub App installation URL with state
func (s *connectionService) GetGitHubInstallationURL(ctx context.Context, orgPublicID uuid.UUID) (*dto.GitHubInstallationURLResponseModel, error) {
	if s.config.GitHubAppName == "" {
		return nil, ErrGitHubAppNotConfigured
	}

	// Verify organization exists
	_, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	// Use organization public ID as state for verification in callback
	state := orgPublicID.String()
	url := fmt.Sprintf("https://github.com/apps/%s/installations/new?state=%s", s.config.GitHubAppName, state)

	return &dto.GitHubInstallationURLResponseModel{
		URL: url,
	}, nil
}

// HandleGitHubCallback handles the GitHub App installation callback
func (s *connectionService) HandleGitHubCallback(ctx context.Context, orgPublicID uuid.UUID, state string, installationID int64, repositories []string) (*dto.ConnectionDetailResponseModel, error) {
	// Verify state matches organization ID
	if state != orgPublicID.String() {
		return nil, fmt.Errorf("invalid state parameter")
	}

	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	// Create GitHub connection config
	githubConfig := schemas.GithubConnectionConfig{
		InstallationID: installationID,
		Repositories:   repositories,
	}

	// Convert to map[string]interface{} for storage
	configBytes, err := json.Marshal(githubConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal GitHub config: %w", err)
	}

	var configMap map[string]interface{}
	if err := json.Unmarshal(configBytes, &configMap); err != nil {
		return nil, fmt.Errorf("failed to unmarshal GitHub config: %w", err)
	}

	// Check if a GitHub connection already exists for this organization
	existingConn, err := s.repo.GetByTypeAndOrganizationID(ctx, "Github", org.ID)
	if err == nil {
		// Update existing connection
		conn, err := s.repo.Update(ctx, existingConn.PublicID, "", "", configMap, org.ID)
		if err != nil {
			return nil, err
		}
		response := s.toDetailDTO(conn)
		return &response, nil
	}

	// Create new connection
	connectionName := fmt.Sprintf("GitHub Connection (waiting for name)")
	providerID := fmt.Sprintf("%d", installationID)
	conn, err := s.repo.Create(ctx, connectionName, "Github", providerID, configMap, org.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(conn)
	return &response, nil
}

// toListDTO converts an Ent connection to a list DTO
func (s *connectionService) toListDTO(conn *ent.Connection) dto.ConnectionListResponseModel {
	return dto.ConnectionListResponseModel{
		ID:   conn.PublicID,
		Name: conn.Name,
		Type: string(conn.Type),
	}
}

// toDetailDTO converts an Ent connection to a detail DTO
func (s *connectionService) toDetailDTO(conn *ent.Connection) dto.ConnectionDetailResponseModel {
	return dto.ConnectionDetailResponseModel{
		ID:     conn.PublicID,
		Name:   conn.Name,
		Type:   string(conn.Type),
		Config: conn.Config,
	}
}

// UpdateRepositoriesByInstallationID updates the repository list for a connection by installation ID
func (s *connectionService) UpdateRepositoriesByInstallationID(ctx context.Context, installationID int64, repositories []string) error {
	// Use provider_id for efficient lookup
	providerID := fmt.Sprintf("%d", installationID)
	conn, err := s.repo.GetByTypeAndProviderID(ctx, "Github", providerID)
	if err != nil {
		return fmt.Errorf("no connection found with installation ID %d: %w", installationID, err)
	}

	// Parse the existing config
	var githubConfig schemas.GithubConnectionConfig
	configBytes, err := json.Marshal(conn.Config)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := json.Unmarshal(configBytes, &githubConfig); err != nil {
		return fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Update the repositories list
	githubConfig.Repositories = repositories

	// Convert back to map[string]interface{}
	updatedConfigBytes, err := json.Marshal(githubConfig)
	if err != nil {
		return fmt.Errorf("failed to marshal updated config: %w", err)
	}

	var updatedConfigMap map[string]interface{}
	if err := json.Unmarshal(updatedConfigBytes, &updatedConfigMap); err != nil {
		return fmt.Errorf("failed to unmarshal updated config: %w", err)
	}

	// Update the connection
	if err := s.repo.UpdateConfig(ctx, conn.ID, updatedConfigMap); err != nil {
		return fmt.Errorf("failed to update connection config: %w", err)
	}

	return nil
}

// UpdateConnectionByInstallationID updates name and/or repositories for a connection by installation ID
func (s *connectionService) UpdateConnectionByInstallationID(ctx context.Context, installationID int64, connectionName *string, repositories *[]string) error {
	// Use provider_id for efficient lookup
	providerID := fmt.Sprintf("%d", installationID)
	conn, err := s.repo.GetByTypeAndProviderID(ctx, "Github", providerID)
	if err != nil {
		return fmt.Errorf("no connection found with installation ID %d: %w", installationID, err)
	}

	// If no updates needed, return early
	if connectionName == nil && repositories == nil {
		return nil
	}

	// Parse the existing config
	var githubConfig schemas.GithubConnectionConfig
	configBytes, err := json.Marshal(conn.Config)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := json.Unmarshal(configBytes, &githubConfig); err != nil {
		return fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Update repositories if provided
	if repositories != nil {
		githubConfig.Repositories = *repositories
	}

	// Convert back to map[string]interface{}
	updatedConfigBytes, err := json.Marshal(githubConfig)
	if err != nil {
		return fmt.Errorf("failed to marshal updated config: %w", err)
	}

	var updatedConfigMap map[string]interface{}
	if err := json.Unmarshal(updatedConfigBytes, &updatedConfigMap); err != nil {
		return fmt.Errorf("failed to unmarshal updated config: %w", err)
	}

	// Determine name to use
	nameToUse := conn.Name
	if connectionName != nil {
		nameToUse = *connectionName
	}

	// Update both name and config in a single operation
	_, err = s.repo.Update(ctx, conn.PublicID, nameToUse, conn.Type.String(), updatedConfigMap, conn.OrganizationID)
	if err != nil {
		return fmt.Errorf("failed to update connection: %w", err)
	}

	return nil
}

// UpdateNameByInstallationID updates the name of a connection by installation ID
func (s *connectionService) UpdateNameByInstallationID(ctx context.Context, installationID int64, connectionName string) error {
	providerID := fmt.Sprintf("%d", installationID)
	conn, err := s.repo.GetByTypeAndProviderID(ctx, "Github", providerID)
	if err != nil {
		return fmt.Errorf("no connection found with installation ID %d: %w", installationID, err)
	}

	_, err = s.repo.Update(ctx, conn.PublicID, connectionName, conn.Type.String(), conn.Config, conn.OrganizationID)
	if err != nil {
		return fmt.Errorf("failed to update connection name: %w", err)
	}

	return nil
}

// DeleteByInstallationID deletes a connection by its installation ID
func (s *connectionService) DeleteByInstallationID(ctx context.Context, installationID int64) error {
	// Use provider_id for efficient lookup
	providerID := fmt.Sprintf("%d", installationID)
	conn, err := s.repo.GetByTypeAndProviderID(ctx, "Github", providerID)
	if err != nil {
		return fmt.Errorf("no connection found with installation ID %d: %w", installationID, err)
	}

	// Delete the connection
	if err := s.repo.Delete(ctx, conn.PublicID, conn.OrganizationID); err != nil {
		return fmt.Errorf("failed to delete connection: %w", err)
	}

	return nil
}

// AddRepositoriesToInstallation adds and removes repositories from a connection by installation ID
func (s *connectionService) AddRepositoriesToInstallation(ctx context.Context, installationID int64, repositoriesToAdd []string, repositoriesToRemove []string) error {
	// Use provider_id for efficient lookup
	providerID := fmt.Sprintf("%d", installationID)
	conn, err := s.repo.GetByTypeAndProviderID(ctx, "Github", providerID)
	if err != nil {
		return fmt.Errorf("no connection found with installation ID %d: %w", installationID, err)
	}

	// Parse the existing config
	var githubConfig schemas.GithubConnectionConfig
	configBytes, err := json.Marshal(conn.Config)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := json.Unmarshal(configBytes, &githubConfig); err != nil {
		return fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Create a map for quick lookup of existing repositories
	repoMap := make(map[string]bool)
	for _, repo := range githubConfig.Repositories {
		repoMap[repo] = true
	}

	// Remove repositories
	for _, repo := range repositoriesToRemove {
		delete(repoMap, repo)
	}

	// Add new repositories
	for _, repo := range repositoriesToAdd {
		repoMap[repo] = true
	}

	// Convert map back to slice
	updatedRepos := make([]string, 0, len(repoMap))
	for repo := range repoMap {
		updatedRepos = append(updatedRepos, repo)
	}

	// Update the repositories list
	githubConfig.Repositories = updatedRepos

	// Convert back to map[string]interface{}
	updatedConfigBytes, err := json.Marshal(githubConfig)
	if err != nil {
		return fmt.Errorf("failed to marshal updated config: %w", err)
	}

	var updatedConfigMap map[string]interface{}
	if err := json.Unmarshal(updatedConfigBytes, &updatedConfigMap); err != nil {
		return fmt.Errorf("failed to unmarshal updated config: %w", err)
	}

	// Update the connection
	if err := s.repo.UpdateConfig(ctx, conn.ID, updatedConfigMap); err != nil {
		return fmt.Errorf("failed to update connection config: %w", err)
	}

	return nil
}

// GetOrganizationPublicIDByInstallationID retrieves the organization public ID for a given installation ID
func (s *connectionService) GetOrganizationPublicIDByInstallationID(ctx context.Context, installationID int64) (*uuid.UUID, error) {
	// Use provider_id for efficient lookup
	providerID := fmt.Sprintf("%d", installationID)
	conn, err := s.repo.GetByTypeAndProviderID(ctx, "Github", providerID)
	if err != nil {
		return nil, fmt.Errorf("no connection found with installation ID %d: %w", installationID, err)
	}

	// Query the organization through the edge
	org, err := conn.QueryOrganization().Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get organization: %w", err)
	}

	return &org.PublicID, nil
}
