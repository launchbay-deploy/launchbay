package service

import (
	"context"

	"launchbay/ent"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
)

// DeletedApplicationCleanup removes what a deleted application owned outside
// the database: the values Launchbay stored for its managed secrets, and its
// artifacts' objects in storage. It runs once the delete has committed, so a
// failure cannot undo the delete; it is logged and the rest goes on. See
// adr/secrets/deleting-an-application.md.
type DeletedApplicationCleanup interface {
	CleanUp(ctx context.Context, org *ent.Organization, deleted *repository.DeletedApplication)
}

// ObjectDeleter deletes an object from artifact storage.
type ObjectDeleter interface {
	DeleteObject(ctx context.Context, objectPath string) error
}

type deletedApplicationCleanup struct {
	secrets SecretService
	objects ObjectDeleter
}

// NewDeletedApplicationCleanup removes stored secret values through secrets
// and artifact objects through objects, which is nil where no artifact
// storage is configured.
func NewDeletedApplicationCleanup(secrets SecretService, objects ObjectDeleter) DeletedApplicationCleanup {
	return &deletedApplicationCleanup{secrets: secrets, objects: objects}
}

func (l *deletedApplicationCleanup) CleanUp(ctx context.Context, org *ent.Organization, deleted *repository.DeletedApplication) {
	// The delete has committed: a client that has stopped waiting must not
	// stop what is left of it.
	ctx = context.WithoutCancel(ctx)
	if err := l.secrets.DeleteStoredValues(ctx, org, deleted.Secrets); err != nil {
		logger.Error("Deleted application's secret values were not all removed", "organization", org.PublicID, "error", err)
	}
	if l.objects == nil {
		return
	}
	for _, path := range deleted.ArtifactPaths {
		if err := l.objects.DeleteObject(ctx, path); err != nil {
			logger.Error("Deleted application's artifact object was not removed", "path", path, "error", err)
		}
	}
}
