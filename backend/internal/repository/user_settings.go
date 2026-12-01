package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/usersettings"
)

// UserSettingsUpdate holds the fields to update for user settings
type UserSettingsUpdate struct {
	DateFormat           *usersettings.DateFormat
	ClockFormat          *usersettings.ClockFormat
	Timezone             *usersettings.Timezone
	TimezoneOffsetHours  *int
	Theme                *usersettings.Theme
	DefaultLocation      *string
	ClearDefaultLocation bool
}

// UserSettingsRepository defines the interface for user settings data access
type UserSettingsRepository interface {
	GetByUserID(ctx context.Context, userID int) (*ent.UserSettings, error)
	Upsert(ctx context.Context, userID int, orgID int, update UserSettingsUpdate) (*ent.UserSettings, error)
}

// userSettingsRepository implements UserSettingsRepository
type userSettingsRepository struct {
	client *ent.Client
}

// NewUserSettingsRepository creates a new user settings repository
func NewUserSettingsRepository(client *ent.Client) UserSettingsRepository {
	return &userSettingsRepository{client: client}
}

func (r *userSettingsRepository) GetByUserID(ctx context.Context, userID int) (*ent.UserSettings, error) {
	return r.client.UserSettings.Query().
		Where(usersettings.UserID(userID)).
		Only(ctx)
}

func (r *userSettingsRepository) Upsert(ctx context.Context, userID int, orgID int, update UserSettingsUpdate) (*ent.UserSettings, error) {
	existing, err := r.GetByUserID(ctx, userID)
	if err != nil {
		// Not found — create new settings with provided values (defaults handled by ent)
		creator := r.client.UserSettings.Create().
			SetUserID(userID).
			SetOrganizationID(orgID)
		if update.DateFormat != nil {
			creator.SetDateFormat(*update.DateFormat)
		}
		if update.ClockFormat != nil {
			creator.SetClockFormat(*update.ClockFormat)
		}
		if update.Timezone != nil {
			creator.SetTimezone(*update.Timezone)
		}
		if update.TimezoneOffsetHours != nil {
			creator.SetTimezoneOffsetHours(*update.TimezoneOffsetHours)
		}
		if update.Theme != nil {
			creator.SetTheme(*update.Theme)
		}
		if update.DefaultLocation != nil {
			creator.SetDefaultLocation(*update.DefaultLocation)
		}
		return creator.Save(ctx)
	}
	// Update existing settings
	updater := existing.Update()
	if update.DateFormat != nil {
		updater.SetDateFormat(*update.DateFormat)
	}
	if update.ClockFormat != nil {
		updater.SetClockFormat(*update.ClockFormat)
	}
	if update.Timezone != nil {
		updater.SetTimezone(*update.Timezone)
	}
	if update.TimezoneOffsetHours != nil {
		updater.SetTimezoneOffsetHours(*update.TimezoneOffsetHours)
	}
	if update.Theme != nil {
		updater.SetTheme(*update.Theme)
	}
	if update.ClearDefaultLocation {
		updater.ClearDefaultLocation()
	} else if update.DefaultLocation != nil {
		updater.SetDefaultLocation(*update.DefaultLocation)
	}
	return updater.Save(ctx)
}
