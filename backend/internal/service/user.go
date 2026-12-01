package service

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/repository"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
)

// UserService defines the interface for user business logic
type UserService interface {
	GetAllByOrganizationPublicID(ctx context.Context, orgPublicID uuid.UUID) ([]dto.UserListResponseModel, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.UserDetailResponseModel, error)
	Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateUserRequestModel) (*dto.UserDetailResponseModel, error)
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateUserRequestModel) (*dto.UserDetailResponseModel, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) error
}

// userService implements UserService
type userService struct {
	repo    repository.UserRepository
	orgRepo repository.OrganizationRepository
}

// NewUserService creates a new user service
func NewUserService(repo repository.UserRepository, orgRepo repository.OrganizationRepository) UserService {
	return &userService{
		repo:    repo,
		orgRepo: orgRepo,
	}
}

// GetAllByOrganizationPublicID retrieves all users for an organization
func (s *userService) GetAllByOrganizationPublicID(ctx context.Context, orgPublicID uuid.UUID) ([]dto.UserListResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	users, err := s.repo.GetAllByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	response := make([]dto.UserListResponseModel, len(users))
	for i, user := range users {
		response[i] = s.toListDTO(user)
	}

	return response, nil
}

// GetByPublicID retrieves a user by its public ID within an organization
func (s *userService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.UserDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	user, err := s.repo.GetByPublicID(ctx, publicID, org.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(user)
	return &response, nil
}

// Create creates a new user
func (s *userService) Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateUserRequestModel) (*dto.UserDetailResponseModel, error) {
	// Get organization to find its internal ID
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	var email *string
	if req.Email != nil {
		parsed, err := ParseEmail(*req.Email)
		if err != nil {
			return nil, err
		}
		email = &parsed
	}

	user, err := s.repo.Create(ctx, req.Name, req.Username, email, org.ID)
	if err != nil {
		return nil, conflictOnDuplicate(err)
	}

	response := s.toDetailDTO(user)
	return &response, nil
}

// Update updates a user within an organization
func (s *userService) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateUserRequestModel) (*dto.UserDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	update := repository.UserUpdate{Name: req.Name, Username: req.Username}
	switch {
	case req.Email == nil:
		// Left unchanged.
	case strings.TrimSpace(*req.Email) == "":
		update.ClearEmail = true
	default:
		parsed, err := ParseEmail(*req.Email)
		if err != nil {
			return nil, err
		}
		update.Email = &parsed
	}

	user, err := s.repo.Update(ctx, publicID, org.ID, update)
	if err != nil {
		return nil, conflictOnDuplicate(err)
	}

	response := s.toDetailDTO(user)
	return &response, nil
}

// Delete deletes a user within an organization
func (s *userService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) error {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return err
	}

	return s.repo.Delete(ctx, publicID, org.ID)
}

// toListDTO converts an Ent user to a list DTO
func (s *userService) toListDTO(user *ent.User) dto.UserListResponseModel {
	return dto.UserListResponseModel{
		ID:             user.PublicID,
		Name:           user.Name,
		Username:       user.Username,
		Email:          user.Email,
		LastSignedInAt: lastSignedInAt(user),
	}
}

// toDetailDTO converts an Ent user to a detail DTO
func (s *userService) toDetailDTO(user *ent.User) dto.UserDetailResponseModel {
	return dto.UserDetailResponseModel{
		ID:             user.PublicID,
		Name:           user.Name,
		Username:       user.Username,
		Email:          user.Email,
		LastSignedInAt: lastSignedInAt(user),
	}
}

// lastSignedInAt is when the user last signed in with any of their
// identities, or nil if they never have. It needs the user's identities
// loaded; a user created a moment ago has none.
func lastSignedInAt(user *ent.User) *time.Time {
	var last *time.Time
	for _, identity := range user.Edges.Identities {
		if identity.LastUsedAt.IsZero() {
			continue
		}
		if last == nil || identity.LastUsedAt.After(*last) {
			t := identity.LastUsedAt
			last = &t
		}
	}
	return last
}

// conflictOnDuplicate reports a clash with another user's username or email as a
// conflict.
func conflictOnDuplicate(err error) error {
	if ent.IsConstraintError(err) {
		return apperrors.NewConflictError("a user with this username or email already exists")
	}
	return err
}

// canonicalEmail is the form emails are stored and compared in: users.email
// is unique ignoring case because every write goes through here.
func canonicalEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ParseEmail returns the canonical form of a bare email address, or a
// validation error if it is not one.
func ParseEmail(email string) (string, error) {
	canonical := canonicalEmail(email)
	addr, err := mail.ParseAddress(canonical)
	if err != nil || addr.Address != canonical {
		return "", apperrors.NewValidationErrorf("invalid email address %q", email)
	}
	return canonical, nil
}
