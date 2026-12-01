package service

import (
	"context"

	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"

	"github.com/google/uuid"
)

// StepSequenceService saves an application's step sequence with every check
// a save goes through, whichever client sends it: the REST API and the MCP
// server both save through it, so neither can skip one.
type StepSequenceService interface {
	// Save checks the step sequence against the schema, then the rules on
	// secrets and template variables, then ifMatch (see
	// ApplicationService.UpdateStepSequenceDefinition), and saves it unless
	// dryRun. It returns the step sequence as saved and its ETag.
	Save(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.UpdateStepSequenceDefinitionRequestModel, ifMatch string, dryRun bool) (*dto.StepSequenceDefinitionDetailResponseModel, string, error)
}

// InvalidStepSequenceError is a step sequence the schema refused, or one the
// secret rules could not be checked against. Err says why.
type InvalidStepSequenceError struct{ Err error }

func (e *InvalidStepSequenceError) Error() string {
	return "invalid step sequence definition: " + e.Err.Error()
}

func (e *InvalidStepSequenceError) Unwrap() error { return e.Err }

type stepSequenceService struct {
	applications ApplicationService
	schema       StepSequenceSchemaService
	secrets      SecretService
}

// NewStepSequenceService creates the service every step sequence save goes
// through. secrets may be nil, for tests that check no secret rules.
func NewStepSequenceService(applications ApplicationService, schema StepSequenceSchemaService, secrets SecretService) StepSequenceService {
	return &stepSequenceService{applications: applications, schema: schema, secrets: secrets}
}

func (s *stepSequenceService) Save(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.UpdateStepSequenceDefinitionRequestModel, ifMatch string, dryRun bool) (*dto.StepSequenceDefinitionDetailResponseModel, string, error) {
	if err := s.schema.ValidateStepSequenceDefinition(ctx, orgPublicID, req.StepSequenceDefinition); err != nil {
		return nil, "", &InvalidStepSequenceError{Err: err}
	}

	// Then the rules about where a secret may be referenced, which the schema
	// cannot express: they depend on the step types in use and on which
	// backends this application's secrets live in.
	if s.secrets != nil {
		if err := s.secrets.ValidateStepSequence(ctx, orgPublicID, appGroupPublicID, appPublicID, req.StepSequenceDefinition); err != nil {
			if apperrors.IsValidationError(err) {
				return nil, "", err
			}
			return nil, "", &InvalidStepSequenceError{Err: err}
		}
	}

	return s.applications.UpdateStepSequenceDefinition(ctx, appPublicID, orgPublicID, appGroupPublicID, req, ifMatch, dryRun)
}
