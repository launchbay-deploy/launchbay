package dto

import (
	"time"

	"github.com/google/uuid"
)

// VersionListResponseModel represents the public-facing version data in list views
type VersionListResponseModel struct {
	ID        uuid.UUID `json:"id"`
	Version   string    `json:"version"`
	Draft     bool      `json:"draft" doc:"If true, version is in draft mode"`
	CreatedAt time.Time `json:"created_at"`
	InfoURL   string    `json:"info_url,omitempty" doc:"The version's value for the application's info URL key, when it is an http or https address with more about the version. Absent otherwise"`
}

// VersionDetailResponseModel represents the public-facing version data in detail views
type VersionDetailResponseModel struct {
	ID        uuid.UUID              `json:"id"`
	Version   string                 `json:"version"`
	Draft     bool                   `json:"draft" doc:"If true, version is in draft mode"`
	CreatedAt time.Time              `json:"created_at"`
	Metadata  map[string]interface{} `json:"metadata"`
}

// CreateVersionRequestModel represents the request to create a new version
type CreateVersionRequestModel struct {
	Version  string                 `json:"version" minLength:"1" doc:"Version identifier" example:"v1.0.0"`
	Draft    *bool                  `json:"draft,omitempty" doc:"If true, create as draft (bypasses validation)" example:"false" default:"false"`
	Metadata map[string]interface{} `json:"metadata,omitempty" doc:"Additional metadata for the version"`
}

// UpdateVersionRequestModel represents the request to update a version
type UpdateVersionRequestModel struct {
	Version  string                 `json:"version,omitempty"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

// VersionLookupResponseModel represents version data with parent IDs for lookup
type VersionLookupResponseModel struct {
	ID             uuid.UUID `json:"id"`
	Version        string    `json:"version"`
	Draft          bool      `json:"draft"`
	OrganizationID uuid.UUID `json:"organization_id"`
	AppGroupID     uuid.UUID `json:"app_group_id"`
	ApplicationID  uuid.UUID `json:"application_id"`
}

// ReleaseTreeDetailResponseModel is an application's versions laid out as a
// release tree: a baseline of release versions, newest first, with the
// pre-release lines that branch from each. Empty unless the application's
// version type is semver.
type ReleaseTreeDetailResponseModel struct {
	Columns       []ReleaseTreeColumn `json:"columns" doc:"Baseline columns, newest release first"`
	OlderReleases int                 `json:"older_releases" doc:"How many release versions are older than the window"`
	OlderBefore   string              `json:"older_before,omitempty" doc:"The before that shows the next older release versions; absent when there are none"`
	NewerReleases int                 `json:"newer_releases" doc:"How many release versions are newer than the window; 0 on the first page"`
	NewerBefore   string              `json:"newer_before,omitempty" doc:"The before that shows the next newer release versions, for the same releases; absent when that is the first page, which takes no before"`
	ShadingKey    string              `json:"shading_key,omitempty" doc:"The application's shading key: versions sharing a value for this version metadata key are shaded together. Absent for no shading"`
	LinkageKey    string              `json:"linkage_key,omitempty" doc:"The application's linkage key: versions with the same value for this version metadata key are the same build. Absent for no linkage"`
	InfoURLKey    string              `json:"info_url_key,omitempty" doc:"The application's info URL key: the version metadata key whose http or https value has more about a version. Absent for none"`
}

// ReleaseTreeColumn is one dot on the release tree's baseline: a release
// version, a base release that was never released, or the start.
type ReleaseTreeColumn struct {
	Version          string                      `json:"version" doc:"The release version drawn on the baseline; for a base release that was never released, the version it would have, with the application's version prefix. Empty for the start"`
	Released         bool                        `json:"released" doc:"False for a base release that was never released but has pre-release lines branching from it, and for the start"`
	Start            bool                        `json:"start" doc:"True for the start: the oldest end of the baseline, nothing released before, from which rise the pre-release lines that have no base release. It has no release version, is not counted among the window's release versions, and is shown on the oldest page, or pinned when one of its builds is live"`
	Release          *ReleaseTreeBuild           `json:"release,omitempty" doc:"The release version, absent when never released. Of release versions that differ only in build metadata, the newest by the ordering rule"`
	MetadataVariants []ReleaseTreeBuild          `json:"metadata_variants" doc:"Other release versions that differ from this one only in build metadata, newest first"`
	Lines            []ReleaseTreePreReleaseLine `json:"lines" doc:"Pre-release lines whose base release this is, the line with the most builds first"`
	Pinned           bool                        `json:"pinned" doc:"True for a column outside the window, newer or older, that is shown because one of its versions is live on a deploy target. It comes after a collapsed gap"`
	HiddenReleases   int                         `json:"hidden_releases" doc:"How many release versions the collapsed gap between this column and the column before it hides: before a pinned column, or before the window after a pinned newer column. 0 for the first column and within the window"`
}

// ReleaseTreePreReleaseLine is one pre-release line of the release tree.
type ReleaseTreePreReleaseLine struct {
	Name           string             `json:"name" doc:"The pre-release part with trailing all-numeric identifiers dropped"`
	ReleaseVersion string             `json:"release_version" doc:"The release version the line's builds will become, with the application's version prefix"`
	Builds         []ReleaseTreeBuild `json:"builds" doc:"The line's pre-release versions, oldest first by the ordering rule"`
	Folded         bool               `json:"folded" doc:"True for a line with no build created in the last 14 days and none live: drawn folded into its base release's older-lines stub"`
}

// ReleaseTreeBuild is one version placed on the release tree.
type ReleaseTreeBuild struct {
	ID               uuid.UUID           `json:"id"`
	Version          string              `json:"version"`
	CreatedAt        time.Time           `json:"created_at"`
	LiveOn           []map[string]string `json:"live_on" doc:"The deploy targets this version is the current version of, each as its dimension values. Only valid combinations count: a deploy in flight, a retired open value or a combination the dimension group no longer permits is not shown"`
	ShadingValue     string              `json:"shading_value,omitempty" doc:"This version's value for the shading key, a string as it is and any other value as JSON. Absent when there is no shading key or the version has no value for it, which leaves it unshaded"`
	Became           string              `json:"became,omitempty" doc:"For a pre-release version, the release version it became: the one other version sharing its value for the linkage key. It may be outside the tree's window. Absent when there is none"`
	BuiltAs          string              `json:"built_as,omitempty" doc:"For a release version, the pre-release version it was built as: the one other version sharing its value for the linkage key. It may be outside the tree's window. Absent when there is none"`
	InfoURL          string              `json:"info_url,omitempty" doc:"This version's value for the info URL key, when it is an http or https address with more about the version. Absent otherwise"`
	LinkageConflicts []string            `json:"linkage_conflicts,omitempty" doc:"The other versions sharing this version's value for the linkage key, newest first, when that is a linkage conflict: two release versions, or three versions or more. Absent when there is none"`
}
