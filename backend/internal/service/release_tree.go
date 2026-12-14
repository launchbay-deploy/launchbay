package service

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/logic"

	"github.com/google/uuid"
)

// GetReleaseTree lays the application's published versions out as a release
// tree under its Ordering Rule, with the deploy targets each is live on. Every
// published version is loaded, since semver order cannot be expressed in SQL.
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

	checker, err := deployTargetCheckerFor(app.Edges.Dimensiongroup)
	if err != nil {
		return nil, err
	}
	current, err := s.currentVersionRepo.GetAllCurrentVersionsForApplication(ctx, app.ID)
	if err != nil {
		return nil, err
	}

	rule := orderingRuleOf(app)
	tree := logic.BuildReleaseTree(versions, rule, logic.LiveDeployTargets(checker, current))
	return releaseTreeDTO(tree, rule), nil
}

func releaseTreeDTO(tree logic.ReleaseTree, rule logic.OrderingRule) *dto.ReleaseTreeDetailResponseModel {
	response := &dto.ReleaseTreeDetailResponseModel{Columns: make([]dto.ReleaseTreeColumn, len(tree.Columns))}
	for i, c := range tree.Columns {
		column := dto.ReleaseTreeColumn{
			Version:          rule.Prefix + c.Core,
			Released:         c.Released(),
			MetadataVariants: releaseTreeBuilds(tree, c.MetadataVariants),
			Lines:            make([]dto.ReleaseTreePreReleaseLine, len(c.Lines)),
			Pinned:           c.Pinned,
			HiddenReleases:   c.HiddenReleasesBefore,
		}
		if c.Release != nil {
			release := releaseTreeBuild(tree, c.Release)
			column.Version = release.Version
			column.Release = &release
		}
		for j, l := range c.Lines {
			column.Lines[j] = dto.ReleaseTreePreReleaseLine{
				Name:           l.Name,
				ReleaseVersion: rule.Prefix + l.ReleaseCore,
				Builds:         releaseTreeBuilds(tree, l.Builds),
			}
		}
		response.Columns[i] = column
	}
	return response
}

func releaseTreeBuilds(tree logic.ReleaseTree, versions []*ent.Version) []dto.ReleaseTreeBuild {
	out := make([]dto.ReleaseTreeBuild, len(versions))
	for i, v := range versions {
		out[i] = releaseTreeBuild(tree, v)
	}
	return out
}

func releaseTreeBuild(tree logic.ReleaseTree, v *ent.Version) dto.ReleaseTreeBuild {
	liveOn := tree.LiveOn(v)
	if liveOn == nil {
		liveOn = []map[string]string{}
	}
	return dto.ReleaseTreeBuild{ID: v.PublicID, Version: v.Version, CreatedAt: v.CreatedAt, LiveOn: liveOn}
}
