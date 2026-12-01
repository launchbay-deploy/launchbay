package repository

import (
	"context"
	"time"

	"launchbay/ent"
	"launchbay/ent/instance"
)

// InstanceRepository handles database operations for instances
type InstanceRepository interface {
	// Register creates or updates an instance with the current timestamp
	Register(ctx context.Context, apiID string) (*ent.Instance, error)
	// UpdateHeartbeat updates the last_seen timestamp for an instance
	UpdateHeartbeat(ctx context.Context, apiID string) error
	// GetByAPIID retrieves an instance by its API ID
	GetByAPIID(ctx context.Context, apiID string) (*ent.Instance, error)
	// GetAll retrieves all instances
	GetAll(ctx context.Context) ([]*ent.Instance, error)
	// Delete removes an instance by its API ID
	Delete(ctx context.Context, apiID string) error
}

type instanceRepository struct {
	client *ent.Client
}

// NewInstanceRepository creates a new instance repository
func NewInstanceRepository(client *ent.Client) InstanceRepository {
	return &instanceRepository{client: client}
}

// Register creates or updates an instance with the current timestamp
func (r *instanceRepository) Register(ctx context.Context, apiID string) (*ent.Instance, error) {
	now := time.Now()

	// Try to get existing instance
	existing, err := r.client.Instance.
		Query().
		Where(instance.APIIDEQ(apiID)).
		Only(ctx)

	if err != nil {
		if ent.IsNotFound(err) {
			// Create new instance
			return r.client.Instance.
				Create().
				SetAPIID(apiID).
				SetLastSeen(now).
				Save(ctx)
		}
		return nil, err
	}

	// Update existing instance
	return r.client.Instance.
		UpdateOne(existing).
		SetLastSeen(now).
		Save(ctx)
}

// UpdateHeartbeat updates the last_seen timestamp for an instance
func (r *instanceRepository) UpdateHeartbeat(ctx context.Context, apiID string) error {
	return r.client.Instance.
		Update().
		Where(instance.APIIDEQ(apiID)).
		SetLastSeen(time.Now()).
		Exec(ctx)
}

// GetByAPIID retrieves an instance by its API ID
func (r *instanceRepository) GetByAPIID(ctx context.Context, apiID string) (*ent.Instance, error) {
	return r.client.Instance.
		Query().
		Where(instance.APIIDEQ(apiID)).
		Only(ctx)
}

// GetAll retrieves all instances
func (r *instanceRepository) GetAll(ctx context.Context) ([]*ent.Instance, error) {
	return r.client.Instance.
		Query().
		All(ctx)
}

// Delete removes an instance by its API ID
func (r *instanceRepository) Delete(ctx context.Context, apiID string) error {
	_, err := r.client.Instance.
		Delete().
		Where(instance.APIIDEQ(apiID)).
		Exec(ctx)
	return err
}
