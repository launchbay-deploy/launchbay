import { describe, expect, it } from 'vitest';
import type { ReleaseTreeColumn, ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { onSelectedLine, resolveSelection, selectionChoices } from './releaseTreeSelection';

/**
 * What is selected on the release tree, read from the version in the URL,
 * and what the selection lights up and lists.
 */

const at = new Date('2026-12-01T00:00:00Z');

/** Shading key values, by version. */
const shades: Record<string, string> = { '1.4.0': '9b2d4a', '1.4.1-feat-c.5': 'c41f07' };

/** Linkage, by version: 1.4.0-feat-c.3 became 1.4.0, and 1.3.9 is in a conflict. */
const linkage: Record<string, { became?: string; built_as?: string; linkage_conflicts?: string[] }> = {
  '1.4.0-feat-c.3': { became: '1.4.0' },
  '1.4.0': { built_as: '1.4.0-feat-c.3' },
  '1.3.9': { linkage_conflicts: ['1.3.8', '1.4.1-fix-login.1'] },
};

/** Info URLs, by version. */
const infoUrls: Record<string, string> = { '1.4.1-feat-c.5': 'https://example.com/pull/5', '1.3.9': 'https://ci.example.com/runs/9' };

function build(version: string) {
  return { id: `id-${version}`, version, created_at: at, live_on: [], shading_value: shades[version], info_url: infoUrls[version], ...linkage[version] };
}

function column(
  version: string,
  lines: [name: string, becomes: string, builds: string[], folded?: boolean][],
  { released = true, variants = [] as string[] } = {},
): ReleaseTreeColumn {
  return {
    version,
    released,
    release: released ? build(version) : undefined,
    metadata_variants: variants.map(build),
    lines: lines.map(([name, release_version, builds, folded = false]) => ({ name, release_version, builds: builds.map(build), folded })),
    start: false,
    pinned: false,
    hidden_releases: 0,
  };
}

function tree(...columns: ReleaseTreeColumn[]): ReleaseTreeDetailResponseModel {
  return { columns, older_releases: 0, newer_releases: 0 };
}

// feat-c was rebased: it has a line on 1.4.0 and another on 1.3.9.
const sample = tree(
  column('1.4.1', [['feat-d', '1.4.2', ['1.4.2-feat-d.1', '1.4.2-feat-d.2']]], { released: false }),
  column('1.4.0', [
    ['feat-c', '1.4.1', ['1.4.1-feat-c.4', '1.4.1-feat-c.5']],
    ['fix-login', '1.4.1', ['1.4.1-fix-login.1']],
  ]),
  column('1.3.9', [['feat-c', '1.4.0', ['1.4.0-feat-c.1', '1.4.0-feat-c.2', '1.4.0-feat-c.3']]], { variants: ['1.3.9+build.7'] }),
);

describe('resolveSelection', () => {
  it("carries the selected version's shading key value, when it has one", () => {
    expect(resolveSelection(sample, '1.4.0')).toMatchObject({ shade: '9b2d4a' });
    expect(resolveSelection(sample, '1.4.1-feat-c.5')).toMatchObject({ shade: 'c41f07' });
    expect(resolveSelection(sample, '1.4.1-feat-c.4')?.shade).toBeUndefined();
    expect(resolveSelection(sample, '1.4.1')?.shade).toBeUndefined();
  });

  it("carries the selected version's linkage", () => {
    expect(resolveSelection(sample, '1.4.0-feat-c.3')).toMatchObject({ became: '1.4.0', conflicts: [] });
    expect(resolveSelection(sample, '1.4.0')).toMatchObject({ builtAs: '1.4.0-feat-c.3', conflicts: [] });
    expect(resolveSelection(sample, '1.3.9')).toMatchObject({ conflicts: ['1.3.8', '1.4.1-fix-login.1'] });
    expect(resolveSelection(sample, '1.4.1')).toMatchObject({ conflicts: [] });
    expect(resolveSelection(sample, '1.4.1-feat-c.4')).not.toHaveProperty('became', expect.anything());
  });

  it("carries the selected version's info URL, when it has one", () => {
    expect(resolveSelection(sample, '1.4.1-feat-c.5')?.infoUrl).toBe('https://example.com/pull/5');
    expect(resolveSelection(sample, '1.3.9')?.infoUrl).toBe('https://ci.example.com/runs/9');
    expect(resolveSelection(sample, '1.4.1-feat-c.4')?.infoUrl).toBeUndefined();
    expect(resolveSelection(sample, '1.4.1')?.infoUrl).toBeUndefined();
  });

  it('selects nothing when the URL names no version', () => {
    expect(resolveSelection(sample, null)).toBeUndefined();
  });

  it('selects nothing when the URL names a version not on the tree', () => {
    expect(resolveSelection(sample, '0.9.0')).toBeUndefined();
  });

  it('selects a pre-release build with its line and base release', () => {
    const selection = resolveSelection(sample, '1.4.1-feat-c.4');

    expect(selection).toMatchObject({
      kind: 'pre-release',
      version: '1.4.1-feat-c.4',
      lineName: 'feat-c',
      baseRelease: '1.4.0',
      becomes: '1.4.1',
      dot: 'id-1.4.1-feat-c.4',
    });
  });

  it('selects a release version on its own dot', () => {
    expect(resolveSelection(sample, '1.4.0')).toMatchObject({ kind: 'release', version: '1.4.0', id: 'id-1.4.0', dot: 'id-1.4.0' });
  });

  it('selects a metadata variant of a release version, lighting up its column dot', () => {
    expect(resolveSelection(sample, '1.3.9+build.7')).toMatchObject({
      kind: 'release',
      version: '1.3.9+build.7',
      id: 'id-1.3.9+build.7',
      dot: 'id-1.3.9',
    });
  });

  it('selects a base release that was never released by the version it would have', () => {
    expect(resolveSelection(sample, '1.4.1')).toMatchObject({ kind: 'never-released', version: '1.4.1', dot: '1.4.1', liveOn: [] });
  });
});

describe('onSelectedLine', () => {
  it('selects a build on a line from the start, which has no base release', () => {
    const onlyRC = tree({ ...column('', [['rc', '1.0.0', ['1.0.0-rc.1']]], { released: false }), start: true });

    expect(resolveSelection(onlyRC, '1.0.0-rc.1')).toMatchObject({ kind: 'pre-release', lineName: 'rc', baseRelease: undefined, becomes: '1.0.0' });
  });

  it('does not select the start itself', () => {
    const onlyRC = tree({ ...column('', [['rc', '1.0.0', ['1.0.0-rc.1']]], { released: false }), start: true });

    expect(resolveSelection(onlyRC, '')).toBeUndefined();
  });

  it('lights up every line with the selected build\'s line name, on every base release', () => {
    const selection = resolveSelection(sample, '1.4.0-feat-c.2');

    expect(onSelectedLine(selection, 'feat-c')).toBe(true);
    expect(onSelectedLine(selection, 'fix-login')).toBe(false);
    expect(onSelectedLine(selection, 'feat-d')).toBe(false);
  });

  it('lights up no line for a release version, or for no selection', () => {
    expect(onSelectedLine(resolveSelection(sample, '1.4.0'), 'feat-c')).toBe(false);
    expect(onSelectedLine(undefined, 'feat-c')).toBe(false);
  });
});

describe('selectionChoices', () => {
  it('lists every build on lines of the selected name, newest first, marking the selected one', () => {
    const choices = selectionChoices(sample, resolveSelection(sample, '1.4.0-feat-c.2')!);

    expect(choices).toEqual({
      title: 'All builds on feat-c',
      versions: [
        { version: '1.4.1-feat-c.5', selected: false },
        { version: '1.4.1-feat-c.4', selected: false },
        { version: '1.4.0-feat-c.3', selected: false },
        { version: '1.4.0-feat-c.2', selected: true },
        { version: '1.4.0-feat-c.1', selected: false },
      ],
    });
  });

  it('lists the release versions in view for a release version', () => {
    const choices = selectionChoices(sample, resolveSelection(sample, '1.3.9')!);

    expect(choices).toEqual({
      title: 'Release versions',
      versions: [
        { version: '1.4.0', selected: false },
        { version: '1.3.9', selected: true },
      ],
    });
  });

  it('lists the release versions in view for a base release that was never released', () => {
    const choices = selectionChoices(sample, resolveSelection(sample, '1.4.1')!);

    expect(choices.versions.map((c) => c.version)).toEqual(['1.4.0', '1.3.9']);
    expect(choices.versions.some((c) => c.selected)).toBe(false);
  });
});
