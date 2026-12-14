package service

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/logic"

	"github.com/google/uuid"
)

// GetReleaseTree lays the application's published versions out as a release
// tree under its Ordering Rule. Every published version is loaded, since
// semver order cannot be expressed in SQL.
func (s *versionService) GetReleaseTree(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.ReleaseTreeDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}
	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, err
	}
	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, err
	}
	versions, err := s.repo.GetAllByApplicationID(ctx, app.ID, false)
	if err != nil {
		return nil, err
	}

	rule := orderingRuleOf(app)
	tree := logic.BuildReleaseTree(versions, rule)
	return releaseTreeDTO(tree, rule), nil
}

func releaseTreeDTO(tree logic.ReleaseTree, rule logic.OrderingRule) *dto.ReleaseTreeDetailResponseModel {
	response := &dto.ReleaseTreeDetailResponseModel{Columns: make([]dto.ReleaseTreeColumn, len(tree.Columns))}
	for i, c := range tree.Columns {
		column := dto.ReleaseTreeColumn{
			Version:          rule.Prefix + c.Core,
			Released:         c.Released(),
			MetadataVariants: releaseTreeBuilds(c.MetadataVariants),
			Lines:            make([]dto.ReleaseTreePreReleaseLine, len(c.Lines)),
		}
		if c.Release != nil {
			release := releaseTreeBuild(c.Release)
			column.Version = release.Version
			column.Release = &release
		}
		for j, l := range c.Lines {
			column.Lines[j] = dto.ReleaseTreePreReleaseLine{
				Name:           l.Name,
				ReleaseVersion: rule.Prefix + l.ReleaseCore,
				Builds:         releaseTreeBuilds(l.Builds),
			}
		}
		response.Columns[i] = column
	}
	return response
}

func releaseTreeBuilds(versions []*ent.Version) []dto.ReleaseTreeBuild {
	out := make([]dto.ReleaseTreeBuild, len(versions))
	for i, v := range versions {
		out[i] = releaseTreeBuild(v)
	}
	return out
}

func releaseTreeBuild(v *ent.Version) dto.ReleaseTreeBuild {
	return dto.ReleaseTreeBuild{ID: v.PublicID, Version: v.Version, CreatedAt: v.CreatedAt}
}
