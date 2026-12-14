import { describe, expect, it } from 'vitest';
import type { ReleaseTreeColumn, ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { fitReleaseTree, releasesFor, releasesToRequest } from './releaseTreeFit';
import { layoutReleaseTree } from './releaseTreeLayout';

/**
 * Fitting the release tree to the width of its card: the oldest columns of the
 * window go first, and the paging control counts them as older releases.
 */

const at = new Date('2026-12-01T00:00:00Z');

function build(version: string) {
  return { id: `id-${version}`, version, created_at: at, live_on: [] };
}

function column(version: string, lines: [name: string, becomes: string, builds: string[]][] = [], released = true): ReleaseTreeColumn {
  return {
    version,
    released,
    release: released ? build(version) : undefined,
    metadata_variants: [],
    lines: lines.map(([name, release_version, builds]) => ({ name, release_version, builds: builds.map(build), folded: false })),
    start: false,
    pinned: false,
    hidden_releases: 0,
  };
}

function neverReleased(version: string, becomes: string): ReleaseTreeColumn {
  return column(version, [['feat-a', becomes, [`${becomes}-feat-a.1`]]], false);
}

function start(): ReleaseTreeColumn {
  return { ...column('', [['rc', '1.0.0', ['1.0.0-rc.1']]], false), start: true };
}

function pinned(c: ReleaseTreeColumn, hidden: number): ReleaseTreeColumn {
  return { ...c, pinned: true, hidden_releases: hidden };
}

function tree(columns: ReleaseTreeColumn[], older = 0, olderBefore?: string): ReleaseTreeDetailResponseModel {
  return { columns, older_releases: older, older_before: olderBefore, newer_releases: 0 };
}

const versions = (t: ReleaseTreeDetailResponseModel) => (t.columns ?? []).map((c) => (c.start ? 'start' : c.version));

/** The width the tree takes when its window is cut to the first `keep` columns. */
function widthKeeping(t: ReleaseTreeDetailResponseModel, keep: number, older: number, before: string): number {
  const columns = t.columns ?? [];
  return layoutReleaseTree({ ...t, columns: columns.slice(0, keep), older_releases: older, older_before: before }).width;
}

const six = tree([column('1.6.0'), column('1.5.0'), column('1.4.0'), column('1.3.0'), column('1.2.0'), column('1.1.0')], 4, '1.1.0');

describe('fitReleaseTree', () => {
  it('leaves a tree that fits as it is', () => {
    expect(fitReleaseTree(six, 10_000)).toBe(six);
  });

  it('drops the oldest columns first, until the tree fits', () => {
    const fitted = fitReleaseTree(six, widthKeeping(six, 4, 6, '1.3.0'));

    expect(versions(fitted)).toEqual(['1.6.0', '1.5.0', '1.4.0', '1.3.0']);
    expect(layoutReleaseTree(fitted).width).toBeLessThanOrEqual(widthKeeping(six, 4, 6, '1.3.0'));
  });

  it('counts the deploy target boxes that reach right of the oldest column', () => {
    const oldest = column('1.1.0');
    oldest.release = { ...build('1.1.0'), live_on: [{ environment: 'a-very-long-environment-name', region: 'a-very-long-region-name' }] };
    const live = tree([...(six.columns ?? []).slice(0, 5), oldest], 4, '1.1.0');
    const available = widthKeeping(six, 6, 4, '1.1.0');
    expect(layoutReleaseTree(live).width).toBeGreaterThan(available);

    const fitted = fitReleaseTree(live, available);

    expect(versions(fitted)).toEqual(['1.6.0', '1.5.0', '1.4.0', '1.3.0', '1.2.0']);
    expect(layoutReleaseTree(fitted).width).toBeLessThanOrEqual(available);
  });

  it('counts the dropped columns as older releases, the next page starting right after the oldest kept', () => {
    const fitted = fitReleaseTree(six, widthKeeping(six, 4, 6, '1.3.0'));

    expect(fitted.older_releases).toBe(6);
    expect(fitted.older_before).toBe('1.3.0');
  });

  it('offers older releases when the server had none but some were dropped', () => {
    const oldest = { ...six, older_releases: 0, older_before: undefined };
    const fitted = fitReleaseTree(oldest, widthKeeping(oldest, 5, 1, '1.2.0'));

    expect(versions(fitted)).toEqual(['1.6.0', '1.5.0', '1.4.0', '1.3.0', '1.2.0']);
    expect(fitted.older_releases).toBe(1);
    expect(fitted.older_before).toBe('1.2.0');
    expect(layoutReleaseTree(fitted).older?.text).toBe('1 older release →');
  });

  it('always keeps the newest column, however narrow the card', () => {
    const fitted = fitReleaseTree(six, 0);

    expect(versions(fitted)).toEqual(['1.6.0']);
    expect(fitted.older_releases).toBe(9);
    expect(fitted.older_before).toBe('1.6.0');
  });

  it('keeps a pinned column and widens its gap by the releases dropped in front of it', () => {
    const t = tree([column('1.6.0'), column('1.5.0'), column('1.4.0'), pinned(column('1.0.0'), 3)], 4, '1.4.0');
    const fitted = fitReleaseTree(t, 0);

    expect(versions(fitted)).toEqual(['1.6.0', '1.0.0']);
    expect(fitted.columns?.[1]).toMatchObject({ pinned: true, hidden_releases: 5 });
    expect(fitted.older_releases).toBe(6);
  });

  it('keeps a pinned newer column ahead of the window', () => {
    const t = { ...tree([pinned(column('2.0.0'), 0), { ...column('1.6.0'), hidden_releases: 4 }, column('1.5.0'), column('1.4.0')]), newer_releases: 5 };
    const fitted = fitReleaseTree(t, 0);

    expect(versions(fitted)).toEqual(['2.0.0', '1.6.0']);
    expect(fitted.columns?.[1].hidden_releases).toBe(4);
  });

  it('drops a never-released base release with the release below it, as the next page shows it', () => {
    // 1.5.0 was never released: the page that ends before 1.6.0 starts with it.
    const t = tree([column('1.6.0'), neverReleased('1.5.0', '1.5.1'), column('1.4.0'), column('1.3.0')], 2, '1.3.0');
    const widthWithout = widthKeeping(t, 1, 4, '1.6.0');
    const fitted = fitReleaseTree(t, widthWithout);

    expect(versions(fitted)).toEqual(['1.6.0']);
    expect(fitted.older_releases).toBe(4);
    expect(fitted.older_before).toBe('1.6.0');
  });

  it('keeps a never-released base release above the oldest kept release', () => {
    const t = tree([column('1.6.0'), neverReleased('1.5.0', '1.5.1'), column('1.4.0'), column('1.3.0')], 2, '1.3.0');
    const fitted = fitReleaseTree(t, widthKeeping(t, 3, 3, '1.4.0'));

    expect(versions(fitted)).toEqual(['1.6.0', '1.5.0', '1.4.0']);
  });

  it('drops the start, and never-released base releases below the oldest release, with the first column dropped', () => {
    const t = tree([column('1.2.0'), column('1.1.0'), neverReleased('0.9.0', '0.9.1'), start()]);
    const fitted = fitReleaseTree(t, widthKeeping(t, 1, 1, '1.2.0'));

    expect(versions(fitted)).toEqual(['1.2.0']);
    expect(fitted.older_releases).toBe(1);
    expect(fitted.older_before).toBe('1.2.0');
  });

  it('keeps a pinned start and widens its gap', () => {
    const t = tree([column('1.2.0'), column('1.1.0'), pinned(start(), 7)], 7, '1.1.0');
    const fitted = fitReleaseTree(t, 0);

    expect(versions(fitted)).toEqual(['1.2.0', 'start']);
    expect(fitted.columns?.[1].hidden_releases).toBe(8);
  });

  it('leaves a tree with only the start alone', () => {
    const t = tree([start()]);

    expect(fitReleaseTree(t, 0)).toBe(t);
  });
});

describe('releasesToRequest', () => {
  it('asks for the default six on a narrow card', () => {
    expect(releasesToRequest(0)).toBe(6);
    expect(releasesToRequest(200)).toBe(6);
  });

  it('asks for as many release versions as the narrowest columns could fit, and three more, in steps of four', () => {
    // 1000px holds (1000 - 48) / 134 = 7 columns: 10 asked for, rounded up to 12.
    expect(releasesToRequest(1000)).toBe(12);
    expect(releasesToRequest(1050)).toBe(12);
    // 1600px holds 11: 14, rounded up to 16.
    expect(releasesToRequest(1600)).toBe(16);
    expect(releasesToRequest(2400)).toBe(20);
  });

  it('asks for no more than the endpoint gives', () => {
    expect(releasesToRequest(10_000)).toBe(30);
  });
});

describe('releasesFor', () => {
  it('asks for more when the card widens past its step', () => {
    expect(releasesFor(12, 1600)).toBe(16);
  });

  it('keeps what it has when the card narrows or moves within its step, so resizing does not reload', () => {
    expect(releasesFor(16, 1000)).toBe(16);
    expect(releasesFor(12, 1050)).toBe(12);
  });
});

describe('fitReleaseTree with the spread layout', () => {
  const many = tree(
    Array.from({ length: 16 }, (_, i) =>
      column(`1.${16 - i}.0`, i % 3 === 0 ? [['feat-a', `1.${16 - i}.1`, [`1.${16 - i}.1-feat-a.1`, `1.${16 - i}.1-feat-a.2`]]] : []),
    ),
    9,
    '1.1.0',
  );

  it('never draws wider than the card, and fills it while columns are left out', () => {
    for (let width = 500; width <= 2600; width += 37) {
      const fitted = fitReleaseTree(many, width);
      const layout = layoutReleaseTree(fitted, { targetWidth: width });

      expect(layout.width).toBeLessThanOrEqual(width);
      expect(layout.width).toBeGreaterThanOrEqual(width - 1);
    }
  });
});
