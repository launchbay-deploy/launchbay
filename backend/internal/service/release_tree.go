package service

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/errors"
	"launchbay/internal/logic"
	"time"

	"github.com/google/uuid"
)

// GetReleaseTree lays the application's published versions out as a release
// tree under its Ordering Rule, with the deploy targets each is live on. Every
// published version is loaded, since semver order cannot be expressed in SQL.
//
// before, when not empty, pages the window back to the release versions older
// than it; it must be a release version under the application's Ordering
// Rule, or it is refused with a validation error. releases is how many
// release versions the window holds, up to logic.ReleaseTreeMaxWindow; 0
// means logic.ReleaseTreeWindow. Lines fold relative to the current time.
func (s *versionService) GetReleaseTree(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, before string, releases int) (*dto.ReleaseTreeDetailResponseModel, error) {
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
	if releases < 0 || releases > logic.ReleaseTreeMaxWindow {
		return nil, errors.NewValidationErrorf("releases must be between 1 and %d", logic.ReleaseTreeMaxWindow)
	}
	view := logic.ReleaseTreeView{Now: time.Now(), Releases: releases}
	if before != "" {
		view.Before, err = logic.ParseReleaseTreeBefore(rule, before)
		if err != nil {
			return nil, errors.NewValidationErrorf("before %q is not a release version of this application", before)
		}
	}
	tree := logic.BuildReleaseTree(versions, rule, logic.LiveDeployTargets(checker, current), view)
	linkageKey := deref(app.LinkageKey)
	linkage := logic.LinkVersions(versions, rule, linkageKey)
	return releaseTreeDTO(tree, rule, releaseTreeKeys{shading: deref(app.ShadingKey), linkage: linkageKey, infoURL: deref(app.InfoURLKey)}, linkage), nil
}

// releaseTreeKeys are the application's metadata key settings the tree reads
// versions by.
type releaseTreeKeys struct {
	shading, linkage, infoURL string
}

// releaseTreeDTO is the tree as the endpoint returns it. Each version carries
// its value for the shading key, when there is one, for the tree to shade by,
// its linkage, for the tree to link and flag by, and its info URL.
func releaseTreeDTO(tree logic.ReleaseTree, rule logic.OrderingRule, keys releaseTreeKeys, linkage logic.Linkage) *dto.ReleaseTreeDetailResponseModel {
	b := releaseTreeBuilder{tree: tree, shadingKey: keys.shading, infoURLKey: keys.infoURL, linkage: linkage}
	response := &dto.ReleaseTreeDetailResponseModel{
		Columns:       make([]dto.ReleaseTreeColumn, len(tree.Columns)),
		OlderReleases: tree.OlderReleases,
		NewerReleases: tree.NewerReleases,
		ShadingKey:    keys.shading,
		LinkageKey:    keys.linkage,
		InfoURLKey:    keys.infoURL,
	}
	if tree.OlderBefore != "" {
		response.OlderBefore = rule.Prefix + tree.OlderBefore
	}
	if tree.NewerBefore != "" {
		response.NewerBefore = rule.Prefix + tree.NewerBefore
	}
	for i, c := range tree.Columns {
		column := dto.ReleaseTreeColumn{
			Released:         c.Released(),
			Start:            c.Start,
			MetadataVariants: b.builds(c.MetadataVariants),
			Lines:            make([]dto.ReleaseTreePreReleaseLine, len(c.Lines)),
			Pinned:           c.Pinned,
			HiddenReleases:   c.HiddenReleasesBefore,
		}
		if !c.Start {
			column.Version = rule.Prefix + c.Core
		}
		if c.Release != nil {
			release := b.build(c.Release)
			column.Version = release.Version
			column.Release = &release
		}
		for j, l := range c.Lines {
			column.Lines[j] = dto.ReleaseTreePreReleaseLine{
				Name:           l.Name,
				ReleaseVersion: rule.Prefix + l.ReleaseCore,
				Builds:         b.builds(l.Builds),
				Folded:         l.Folded,
			}
		}
		response.Columns[i] = column
	}
	return response
}

// releaseTreeBuilder turns the tree's versions into the builds the endpoint
// returns.
type releaseTreeBuilder struct {
	tree       logic.ReleaseTree
	shadingKey string
	infoURLKey string
	linkage    logic.Linkage
}

func (b releaseTreeBuilder) builds(versions []*ent.Version) []dto.ReleaseTreeBuild {
	out := make([]dto.ReleaseTreeBuild, len(versions))
	for i, v := range versions {
		out[i] = b.build(v)
	}
	return out
}

func (b releaseTreeBuilder) build(v *ent.Version) dto.ReleaseTreeBuild {
	liveOn := b.tree.LiveOn(v)
	if liveOn == nil {
		liveOn = []map[string]string{}
	}
	shade, _ := logic.MetadataValue(v.Metadata, b.shadingKey)
	build := dto.ReleaseTreeBuild{ID: v.PublicID, Version: v.Version, CreatedAt: v.CreatedAt, LiveOn: liveOn, ShadingValue: shade, InfoURL: logic.InfoURL(v.Metadata, b.infoURLKey)}
	if became := b.linkage.Became(v); became != nil {
		build.Became = became.Version
	}
	if builtAs := b.linkage.BuiltAs(v); builtAs != nil {
		build.BuiltAs = builtAs.Version
	}
	for _, other := range b.linkage.Conflicts(v) {
		build.LinkageConflicts = append(build.LinkageConflicts, other.Version)
	}
	return build
}
