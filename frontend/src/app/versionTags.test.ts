import { describe, expect, it } from 'vitest';
import { classifyVersions, isPatchRelease, isPreRelease, versionTypeIsSemver } from './versionTags';

/**
 * What a version is, said in a word: the newest one, a pre-release, one that is
 * running somewhere. The rules are small but they are read off free strings and
 * an application's own opinion about whether those strings are semver, which is
 * where getting it wrong would be quiet rather than loud.
 */

const semver = { usesSemver: true };

describe('versionTypeIsSemver', () => {
  it('is true exactly when the version type is semver', () => {
    expect(versionTypeIsSemver({ version_requirements: { version_type: { type: 'semver' } } })).toBe(true);
    expect(versionTypeIsSemver({ version_requirements: { version_type: { type: 'semver', prefix: 'v' } } })).toBe(true);
  });

  it('is false for an application without a version type', () => {
    expect(versionTypeIsSemver({})).toBe(false);
    expect(versionTypeIsSemver({ version_requirements: {} })).toBe(false);
    expect(versionTypeIsSemver({ version_requirements: { version_type: null } })).toBe(false);
    expect(versionTypeIsSemver(undefined)).toBe(false);
  });
});

describe('isPreRelease', () => {
  it('recognises a semver prerelease', () => {
    expect(isPreRelease('2.15.0-rc1')).toBe(true);
    expect(isPreRelease('1.0.0-alpha.1')).toBe(true);
  });

  it('does not treat a plain release as one', () => {
    expect(isPreRelease('2.15.0')).toBe(false);
    expect(isPreRelease('1.0')).toBe(false);
  });

  it('does not treat build metadata as a prerelease', () => {
    // "+" is build metadata in semver and says nothing about readiness.
    expect(isPreRelease('2.15.0+build.42')).toBe(false);
  });

  it('sees a prerelease that also carries build metadata', () => {
    expect(isPreRelease('1.0.0-rc1+build.5')).toBe(true);
    expect(isPreRelease('1.0.0+build-5')).toBe(false);
  });

  it('ignores a dash that is not a prerelease separator', () => {
    // A hyphen before the version proper is part of the name, not a marker.
    expect(isPreRelease('-nonsense')).toBe(false);
    expect(isPreRelease('')).toBe(false);
  });
});

describe('isPatchRelease', () => {
  it('recognises a release on a patch line', () => {
    // 2.14.0 was the minor release; 2.14.1 is a fix on top of it.
    expect(isPatchRelease('2.14.1')).toBe(true);
    expect(isPatchRelease('1.0.12')).toBe(true);
  });

  it('does not call a major or minor release a patch', () => {
    expect(isPatchRelease('2.15.0')).toBe(false);
    expect(isPatchRelease('3.0.0')).toBe(false);
  });

  it('ignores build metadata after the patch number', () => {
    expect(isPatchRelease('2.14.1+build.42')).toBe(true);
    expect(isPatchRelease('2.14.0+build.42')).toBe(false);
  });

  it('does not call a prerelease of a patch a patch release', () => {
    // 2.14.1-rc1 is not yet the fix; it is a candidate for it, and the
    // prerelease label is the one that matters about it.
    expect(isPatchRelease('2.14.1-rc1')).toBe(false);
  });

  it('says no to anything it cannot read as semver', () => {
    expect(isPatchRelease('2.14')).toBe(false);
    expect(isPatchRelease('2026-03-release')).toBe(false);
    expect(isPatchRelease('')).toBe(false);
    expect(isPatchRelease('v2.14.1')).toBe(false);
  });
});

describe('classifyVersions', () => {
  it('marks the version the API calls newest', () => {
    const tags = classifyVersions({
      versions: [
        { id: 'c', version: '2.1.0' },
        { id: 'b', version: '2.0.0' },
        { id: 'a', version: '1.0.0' },
      ],
      latestVersionId: 'c',
      liveVersionIds: new Set(),
      ...semver,
    });

    expect(labels(tags, 'c')).toEqual(['latest']);
    expect(labels(tags, 'b')).toEqual([]);
    expect(labels(tags, 'a')).toEqual([]);
  });

  it('does not assume the first version in the list is the newest', () => {
    // The versions endpoint can only order by creation date, and a hotfix is
    // routinely published after the release it is behind. Calling the first
    // one "latest" would contradict the application's own answer.
    const tags = classifyVersions({
      versions: [
        { id: 'hotfix', version: '1.9.1' },
        { id: 'release', version: '1.10.0' },
      ],
      latestVersionId: 'release',
      liveVersionIds: new Set(),
      ...semver,
    });

    expect(labels(tags, 'release')).toEqual(['latest']);
    // The hotfix is a patch release, which it was before and still is. What it
    // is not is the newest version.
    expect(labels(tags, 'hotfix')).toEqual(['patch']);
  });

  it('labels nothing latest when the application has no answer yet', () => {
    const tags = classifyVersions({
      versions: [{ id: 'a', version: '1.0.0' }],
      latestVersionId: undefined,
      liveVersionIds: new Set(),
      ...semver,
    });

    expect(labels(tags, 'a')).toEqual([]);
  });

  it('marks a version that is running somewhere live', () => {
    const tags = classifyVersions({
      versions: [
        { id: 'b', version: '2.0.0' },
        { id: 'a', version: '1.0.0' },
      ],
      latestVersionId: 'b',
      liveVersionIds: new Set(['a']),
      ...semver,
    });

    expect(labels(tags, 'a')).toEqual(['live']);
  });

  it('marks a prerelease', () => {
    const tags = classifyVersions({
      versions: [{ id: 'a', version: '2.0.0-rc1' }],
      latestVersionId: undefined,
      liveVersionIds: new Set(),
      ...semver,
    });

    expect(labels(tags, 'a')).toContain('pre-release');
  });

  it('gives the newest prerelease both labels, newest first', () => {
    const tags = classifyVersions({
      versions: [
        { id: 'b', version: '2.1.0-rc1' },
        { id: 'a', version: '2.0.0' },
      ],
      latestVersionId: 'b',
      liveVersionIds: new Set(['b']),
      ...semver,
    });

    // A fixed order, so a row of tags does not reshuffle between renders.
    expect(labels(tags, 'b')).toEqual(['latest', 'pre-release', 'live']);
  });

  it('says nothing about prereleases when the application does not use semver', () => {
    const tags = classifyVersions({
      versions: [
        { id: 'b', version: '2026-03-release' },
        { id: 'a', version: 'build-1-rc' },
      ],
      latestVersionId: 'b',
      liveVersionIds: new Set(['a']),
      usesSemver: false,
    });

    // "latest" and "live" are facts about deploys and ordering, not about how
    // the string is spelled, so they still hold.
    expect(labels(tags, 'b')).toEqual(['latest']);
    expect(labels(tags, 'a')).toEqual(['live']);
  });

  it('marks a patch release', () => {
    const tags = classifyVersions({
      versions: [
        { id: 'patch', version: '2.14.1' },
        { id: 'minor', version: '2.15.0' },
      ],
      latestVersionId: undefined,
      liveVersionIds: new Set(),
      ...semver,
    });

    expect(labels(tags, 'patch')).toEqual(['patch']);
    expect(labels(tags, 'minor')).toEqual([]);
  });

  it('says nothing about patches when the application does not use semver', () => {
    // "1.2.3" in a scheme that is not semver is three numbers, not a patch.
    const tags = classifyVersions({
      versions: [{ id: 'a', version: '2026.03.1' }],
      latestVersionId: undefined,
      liveVersionIds: new Set(),
      usesSemver: false,
    });

    expect(labels(tags, 'a')).toEqual([]);
  });

  it('keeps every label in a fixed order', () => {
    const tags = classifyVersions({
      versions: [{ id: 'a', version: '2.14.1' }],
      latestVersionId: 'a',
      liveVersionIds: new Set(['a']),
      ...semver,
    });

    expect(labels(tags, 'a')).toEqual(['latest', 'patch', 'live']);
  });

  it('copes with no versions at all', () => {
    const tags = classifyVersions({
      versions: [],
      latestVersionId: undefined,
      liveVersionIds: new Set(),
      ...semver,
    });
    expect(tags.size).toBe(0);
  });

  it('gives every tag a colour', () => {
    const tags = classifyVersions({
      versions: [{ id: 'a', version: '2.0.0-rc1' }],
      latestVersionId: 'a',
      liveVersionIds: new Set(['a']),
      ...semver,
    });

    for (const tag of tags.get('a') ?? []) {
      expect(tag.color).toBeTruthy();
    }
  });
});

function labels(tags: ReturnType<typeof classifyVersions>, id: string): string[] {
  return (tags.get(id) ?? []).map((tag) => tag.label);
}
