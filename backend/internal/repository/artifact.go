package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/artifact"
	"launchbay/ent/version"

	"github.com/google/uuid"
)

// ArtifactRepository defines the interface for artifact data access
type ArtifactRepository interface {
	GetAllByVersionID(ctx context.Context, versionID int) ([]*ent.Artifact, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, versionID int) (*ent.Artifact, error)
	Create(ctx context.Context, name string, size int64, checksum string, versionID int) (*ent.Artifact, error)
	UpdateStatus(ctx context.Context, publicID uuid.UUID, status string, storagePath *string, versionID int) (*ent.Artifact, error)
	Delete(ctx context.Context, publicID uuid.UUID, versionID int) error
}

// artifactRepository implements ArtifactRepository
type artifactRepository struct {
	client *ent.Client
}

// NewArtifactRepository creates a new artifact repository
func NewArtifactRepository(client *ent.Client) ArtifactRepository {
	return &artifactRepository{
		client: client,
	}
}

// GetAllByVersionID retrieves all artifacts for a specific version
func (r *artifactRepository) GetAllByVersionID(ctx context.Context, versionID int) ([]*ent.Artifact, error) {
	return r.client.Artifact.Query().
		Where(artifact.HasVersionWith(version.ID(versionID))).
		Order(ent.Desc(artifact.FieldCreatedAt)).
		All(ctx)
}

// GetByPublicID retrieves an artifact by its public ID within a version
func (r *artifactRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, versionID int) (*ent.Artifact, error) {
	return r.client.Artifact.Query().
		Where(
			artifact.PublicID(publicID),
			artifact.HasVersionWith(version.ID(versionID)),
		).
		Only(ctx)
}

// Create creates a new artifact
func (r *artifactRepository) Create(ctx context.Context, name string, size int64, checksum string, versionID int) (*ent.Artifact, error) {
	return r.client.Artifact.Create().
		SetName(name).
		SetSize(size).
		SetChecksum(checksum).
		SetStatus(artifact.StatusPending).
		SetVersionID(versionID).
		Save(ctx)
}

// UpdateStatus updates the status of an artifact
func (r *artifactRepository) UpdateStatus(ctx context.Context, publicID uuid.UUID, status string, storagePath *string, versionID int) (*ent.Artifact, error) {
	art, err := r.GetByPublicID(ctx, publicID, versionID)
	if err != nil {
		return nil, err
	}

	update := art.Update().SetStatus(artifact.Status(status))

	if storagePath != nil {
		update = update.SetStoragePath(*storagePath)
	}

	return update.Save(ctx)
}

// Delete deletes an artifact within a version
func (r *artifactRepository) Delete(ctx context.Context, publicID uuid.UUID, versionID int) error {
	art, err := r.GetByPublicID(ctx, publicID, versionID)
	if err != nil {
		return err
	}

	return r.client.Artifact.DeleteOne(art).Exec(ctx)
}
