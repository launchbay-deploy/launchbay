import { describe, expect, it } from 'vitest';
import type { ReleaseTreeColumn, ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { layoutReleaseTree } from './releaseTreeLayout';
import { LINK_GEOMETRY, linkageRoute } from './releaseTreeLinkage';

/**
 * The line from a pre-release build to the release it became (the Linkage
 * Key, backend/CONTEXT.md). Every way into a release dot from above is
 * taken, so it comes in from under the baseline.
 */

const { DROP } = LINK_GEOMETRY;

/** Every segment of a route is horizontal, vertical or at 45 degrees. */
function expectRightAnglesAnd45s(path: { x: number; y: number }[]) {
  for (let i = 1; i < path.length; i++) {
    const dx = Math.abs(path[i].x - path[i - 1].x);
    const dy = Math.abs(path[i].y - path[i - 1].y);
    expect(dx === 0 || dy === 0 || Math.abs(dx - dy) < 1e-9, `segment ${i}: ${dx}×${dy}`).toBe(true);
  }
}

describe('linkageRoute', () => {
  it('drops at 45 degrees under the baseline, runs along it and rises at 45 degrees into the release', () => {
    const path = linkageRoute({ x: 300, y: 100 }, { x: 100, y: 200 }, 200);
    expect(path).toEqual([
      { x: 300, y: 100 },
      { x: 300 - (200 + DROP - 100), y: 200 + DROP },
      { x: 100 + DROP, y: 200 + DROP },
      { x: 100, y: 200 },
    ]);
    expectRightAnglesAnd45s(path);
  });

  it('from a build high above its release, turns straight down rather than overshoot it', () => {
    const path = linkageRoute({ x: 200, y: 0 }, { x: 100, y: 200 }, 200);
    expect(path).toEqual([
      { x: 200, y: 0 },
      { x: 100 + DROP, y: 100 - DROP },
      { x: 100 + DROP, y: 200 + DROP },
      { x: 100, y: 200 },
    ]);
    expectRightAnglesAnd45s(path);
  });

  it('runs the other way to a release right of the build', () => {
    const path = linkageRoute({ x: 100, y: 100 }, { x: 300, y: 200 }, 200);
    expect(path[0]).toEqual({ x: 100, y: 100 });
    expect(path[path.length - 1]).toEqual({ x: 300, y: 200 });
    expect(path[path.length - 2]).toEqual({ x: 300 - DROP, y: 200 + DROP });
    expect(path.every((p) => p.x >= 100 && p.x <= 300)).toBe(true);
    expectRightAnglesAnd45s(path);
  });
});

const at = new Date('2026-12-01T00:00:00Z');

function build(version: string, linkage: { became?: string; built_as?: string; linkage_conflicts?: string[] } = {}) {
  return { id: `id-${version}`, version, created_at: at, live_on: [], ...linkage };
}

/**
 * 1.0.2 was built as 1.0.2-feat.2, on a line from 1.0.1; 1.0.1 is in
 * conflict; 1.0.1-fix.1 became 0.9.0, which is not on the page.
 */
function tree(): ReleaseTreeDetailResponseModel {
  const columns: ReleaseTreeColumn[] = [
    {
      version: '1.0.2',
      released: true,
      release: build('1.0.2', { built_as: '1.0.2-feat.2' }),
      metadata_variants: [],
      lines: [],
      start: false,
      pinned: false,
      hidden_releases: 0,
    },
    {
      version: '1.0.1',
      released: true,
      release: build('1.0.1', { linkage_conflicts: ['1.0.0', '1.0.1-fix.1'] }),
      metadata_variants: [],
      lines: [
        { name: 'feat', release_version: '1.0.2', builds: [build('1.0.2-feat.1'), build('1.0.2-feat.2', { became: '1.0.2' })], folded: false },
        { name: 'fix', release_version: '1.0.2', builds: [build('1.0.2-fix.1', { became: '0.9.0' })], folded: false },
      ],
      start: false,
      pinned: false,
      hidden_releases: 0,
    },
  ];
  return { columns, older_releases: 0, newer_releases: 0, linkage_key: 'commit' };
}

describe('layoutReleaseTree links', () => {
  it('links a build to the release it became, from its dot to the release dot', () => {
    const layout = layoutReleaseTree(tree());
    expect(layout.links.map((l) => [l.build, l.release, l.lineName])).toEqual([['1.0.2-feat.2', '1.0.2', 'feat']]);
    const [link] = layout.links;
    const from = layout.lines.find((l) => l.name === 'feat')!.builds[1];
    const to = layout.columns.find((c) => c.version === '1.0.2')!;
    expect(link.path[0]).toEqual({ x: from.x, y: from.y });
    expect(link.path[link.path.length - 1]).toEqual({ x: to.x, y: layout.baselineY });
    expect(Math.max(...link.path.map((p) => p.y))).toBe(layout.baselineY + DROP);
  });

  it('draws no line to a release that is not on the page', () => {
    expect(layoutReleaseTree(tree()).links.some((l) => l.build === '1.0.2-fix.1')).toBe(false);
  });

  it('marks the versions in a linkage conflict', () => {
    const layout = layoutReleaseTree(tree());
    expect(layout.columns.find((c) => c.version === '1.0.1')!.conflicts).toEqual(['1.0.0', '1.0.1-fix.1']);
    expect(layout.columns.find((c) => c.version === '1.0.2')!.conflicts).toEqual([]);
  });

  it('draws no links when no build on the page became a release', () => {
    const t = tree();
    expect(layoutReleaseTree({ ...t, columns: t.columns.map((c) => ({ ...c, lines: [] })) }).links).toEqual([]);
  });
});
