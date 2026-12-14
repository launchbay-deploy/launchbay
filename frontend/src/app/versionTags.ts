/**
 * What a version is, said in a word.
 *
 * The design tags versions in three places - the upgrades panel, the deploy
 * form's version chips, and the matrix - and they have to agree. This is the
 * one place that decides.
 *
 * Two of the four labels are read off the version string, so they are only
 * offered when the application's version type is semver. Otherwise a name
 * like "2026-03-release" would be confidently called a prerelease, and
 * "2026.03.1" a patch.
 *
 * Nothing here sorts, and nothing here assumes an order. Which version is
 * newest is the application's own answer, carried on its detail response as
 * latest_version: an application whose version type is semver orders its versions by
 * semver, and a hotfix is routinely published after the release it is behind,
 * so the version list - which can only come back in creation order - would name
 * the wrong one.
 */

export type VersionTagLabel = 'latest' | 'pre-release' | 'patch' | 'live';

export interface VersionTag {
  label: VersionTagLabel;
  /** A Tailwind text colour class, so every use of a label matches. */
  color: string;
}

const TAG_COLORS: Record<VersionTagLabel, string> = {
  latest: 'text-accent-text',
  'pre-release': 'text-purple',
  patch: 'text-info',
  live: 'text-ok',
};

/**
 * Whether a version string names a semver prerelease.
 *
 * A prerelease is what follows the first "-" after the version numbers.
 * Build metadata after a "+" is not one: it says where a build came from, not
 * whether it is ready.
 *
 * Only meaningful for an application that uses semver. `classifyVersions`
 * checks that before asking.
 */
export function isPreRelease(version: string): boolean {
  const withoutBuild = version.split('+', 1)[0];
  const dash = withoutBuild.indexOf('-');
  // A leading dash is part of the name rather than a separator, and there has
  // to be something after it to be a prerelease identifier.
  return dash > 0 && dash < withoutBuild.length - 1;
}

/**
 * Whether a version names a release on a patch line: the third number is not
 * zero, so it is a fix on top of a minor release rather than the minor release
 * itself.
 *
 * Read off the one version rather than by comparing it against what is live.
 * The design tags a version in a list where each row can be going to targets
 * sitting on different versions, so there is no single other version to compare
 * against - and "this is a z-bump" is the useful thing to know anyway.
 *
 * A prerelease of a patch is not one: it is not the fix yet, and the
 * prerelease label is the one that matters about it.
 *
 * Only meaningful for an application that uses semver. `classifyVersions`
 * checks that before asking.
 */
export function isPatchRelease(version: string): boolean {
  // Exactly three numbers and nothing else but build metadata. A stricter read
  // than isPreRelease needs, because a wrong answer here is a claim about how
  // safe an upgrade is.
  const match = /^(\d+)\.(\d+)\.(\d+)(?:\+[0-9A-Za-z.-]+)?$/.exec(version);
  return match !== null && Number(match[3]) !== 0;
}

/**
 * Whether an application uses semver versioning: its version type is semver.
 * That is the one switch for it, and it also makes the application order its
 * versions by semver; without a version type they are ordered by creation.
 */
export function versionTypeIsSemver(
  application: { version_requirements?: { version_type?: { type?: string; prefix?: string | null } | null } | null } | undefined,
): boolean {
  return application?.version_requirements?.version_type?.type === 'semver';
}

export interface ClassifyInput {
  /** The versions to classify, in any order. */
  versions: { id: string; version: string }[];
  /**
   * The application's newest version, from `latest_version` on its detail
   * response. Undefined before the application has loaded, or when it has no
   * versions, in which case nothing is called latest rather than something
   * being called it wrongly.
   */
  latestVersionId?: string;
  /** Versions that are live on at least one deploy target right now. */
  liveVersionIds: Set<string>;
  /** Whether this application's version type is semver; see versionTypeIsSemver. */
  usesSemver: boolean;
}

/**
 * The tags for each version, keyed by version id.
 *
 * Order within a version is fixed - latest, pre-release, patch, live - so a row
 * of tags does not reshuffle between renders.
 */
export function classifyVersions(input: ClassifyInput): Map<string, VersionTag[]> {
  const { versions, latestVersionId, liveVersionIds, usesSemver } = input;
  const tags = new Map<string, VersionTag[]>();

  versions.forEach((version) => {
    const labels: VersionTagLabel[] = [];

    if (latestVersionId !== undefined && version.id === latestVersionId) labels.push('latest');
    // Read off the version string, so only offered when the application says
    // those strings are semver. Otherwise a name like "2026-03-release" would
    // be confidently mislabelled a prerelease.
    if (usesSemver && isPreRelease(version.version)) labels.push('pre-release');
    if (usesSemver && isPatchRelease(version.version)) labels.push('patch');
    if (liveVersionIds.has(version.id)) labels.push('live');

    tags.set(
      version.id,
      labels.map((label) => ({ label, color: TAG_COLORS[label] })),
    );
  });

  return tags;
}

/**
 * The versions that are live somewhere, from an application's current deployed
 * versions. A convenience so callers do not each build the same set.
 */
export function liveVersionIds(current: { version_id: string }[] | undefined | null): Set<string> {
  return new Set((current ?? []).map((entry) => entry.version_id));
}
