import { describe, expect, it } from 'vitest';
import type { ReleaseTreeColumn, ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { layoutReleaseTree, type ShadeArea, type TreeLayout } from './releaseTreeLayout';

/**
 * Shading on the release tree: one softly tinted area behind the versions
 * that share a value for the application's shading key. These pin which
 * versions an area covers and which it leaves out, not exact pixels.
 */

const at = new Date('2026-12-01T00:00:00Z');

/** The shading key value of each version, by version. */
type Values = Record<string, string>;

function build(version: string, values: Values) {
  return { id: `id-${version}`, version, created_at: at, live_on: [], shading_value: values[version] };
}

function column(
  values: Values,
  version: string,
  lines: [name: string, becomes: string, builds: string[]][],
  { released = true, hidden = 0 } = {},
): ReleaseTreeColumn {
  return {
    version,
    released,
    release: released ? build(version, values) : undefined,
    metadata_variants: [],
    lines: lines.map(([name, release_version, builds]) => ({ name, release_version, builds: builds.map((b) => build(b, values)), folded: false })),
    start: false,
    pinned: hidden > 0,
    hidden_releases: hidden,
  };
}

function tree(shadingKey: string | undefined, ...columns: ReleaseTreeColumn[]): ReleaseTreeDetailResponseModel {
  return { columns, older_releases: 0, newer_releases: 0, shading_key: shadingKey };
}

/** Where a version's dot is drawn. */
function dotOf(layout: TreeLayout, version: string): { x: number; y: number } {
  const column = layout.columns.find((c) => c.version === version);
  if (column) return { x: column.x, y: layout.baselineY };
  const b = layout.lines.flatMap((l) => l.builds).find((b) => b.version === version);
  if (!b) throw new Error(`no dot for ${version}`);
  return b;
}

/** The areas whose shading covers the version's dot. */
function areasUnder(layout: TreeLayout, version: string): ShadeArea[] {
  const { x, y } = dotOf(layout, version);
  return layout.shading.filter((area) => area.rects.some((r) => r.left <= x && x <= r.right && r.top <= y && y <= r.bottom));
}

describe('release tree shading', () => {
  it('shades nothing without a shading key', () => {
    const values = { '1.4.0': 'a1', '1.3.0': 'a1' };
    const layout = layoutReleaseTree(tree(undefined, column(values, '1.4.0', []), column(values, '1.3.0', [])));

    expect(layout.shading).toEqual([]);
  });

  it('joins neighbouring releases with the same value into one labelled area', () => {
    const values = { '1.4.1': 'c41f07', '1.4.0': '9b2d4a', '1.3.9': '9b2d4a' };
    const layout = layoutReleaseTree(tree('db', column(values, '1.4.1', []), column(values, '1.4.0', []), column(values, '1.3.9', [])));

    expect(layout.shading.map((a) => a.label.text)).toEqual(['db c41f07', 'db 9b2d4a']);
    const [joined] = areasUnder(layout, '1.4.0');
    expect(areasUnder(layout, '1.3.9')).toEqual([joined]);
    // Continuous: shaded all the way along the baseline between the two dots.
    const y = layout.baselineY;
    for (let x = dotOf(layout, '1.4.0').x; x <= dotOf(layout, '1.3.9').x; x += 5) {
      expect(joined.rects.some((r) => r.left <= x && x <= r.right && r.top <= y && y <= r.bottom)).toBe(true);
    }
    // Labelled at its bottom left, below the first release's caption.
    const left = Math.min(...joined.rects.map((r) => r.left));
    expect(joined.label.x).toBeGreaterThanOrEqual(left);
    expect(joined.label.x).toBeLessThan(dotOf(layout, '1.4.0').x);
    expect(joined.label.y).toBeGreaterThan(layout.baselineY + 30);
    expect(layout.height).toBeGreaterThan(joined.label.y + 14);
  });

  it('does not join releases with different values', () => {
    const values = { '1.4.1': 'c41f07', '1.4.0': '9b2d4a' };
    const layout = layoutReleaseTree(tree('db', column(values, '1.4.1', []), column(values, '1.4.0', [])));

    expect(areasUnder(layout, '1.4.1')).toHaveLength(1);
    expect(areasUnder(layout, '1.4.0')).toHaveLength(1);
    expect(areasUnder(layout, '1.4.1')[0]).not.toBe(areasUnder(layout, '1.4.0')[0]);
    // Different values get different tints.
    expect(layout.shading[0].tint).not.toBe(layout.shading[1].tint);
  });

  it('does not join releases across a collapsed gap', () => {
    const values = { '1.4.0': '9b2d4a', '1.0.0': '9b2d4a' };
    const layout = layoutReleaseTree(tree('db', column(values, '1.4.0', []), column(values, '1.0.0', [], { hidden: 12 })));

    expect(layout.shading).toHaveLength(2);
    expect(layout.shading[0].tint).toBe(layout.shading[1].tint);
  });

  it("covers pre-release builds with their release's value in the release's area", () => {
    const values = { '1.4.0': '9b2d4a', '1.4.1-feat-c.1': '9b2d4a', '1.4.1-feat-c.2': '9b2d4a' };
    const layout = layoutReleaseTree(tree('db', column(values, '1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1', '1.4.1-feat-c.2']]])));

    expect(layout.shading).toHaveLength(1);
    const [area] = layout.shading;
    expect(areasUnder(layout, '1.4.1-feat-c.2')).toEqual([area]);
    expect(areasUnder(layout, '1.4.0')).toEqual([area]);
  });

  it('splits a column when its lines have another value', () => {
    const values = {
      '1.4.0': '9b2d4a',
      '1.4.1-feat-c.1': '9b2d4a',
      '1.4.1-fix-login.1': 'c41f07',
      '1.4.1-fix-login.2': 'c41f07',
    };
    const layout = layoutReleaseTree(
      tree('db', column(values, '1.4.0', [['fix-login', '1.4.1', ['1.4.1-fix-login.1', '1.4.1-fix-login.2']], ['feat-c', '1.4.1', ['1.4.1-feat-c.1']]])),
    );

    expect(layout.shading.map((a) => a.label.text).sort()).toEqual(['db 9b2d4a', 'db c41f07']);
    const release = areasUnder(layout, '1.4.0');
    const fix = areasUnder(layout, '1.4.1-fix-login.1');
    expect(fix).toHaveLength(1);
    expect(fix[0].value).toBe('c41f07');
    expect(areasUnder(layout, '1.4.1-fix-login.2')).toEqual(fix);
    expect(release.map((a) => a.value)).toEqual(['9b2d4a']);
    expect(areasUnder(layout, '1.4.1-feat-c.1')).toEqual(release);
  });

  it('splits a line where its value changes', () => {
    const values = { '1.4.0': '9b2d4a', '1.4.1-feat-c.1': '9b2d4a', '1.4.1-feat-c.2': 'c41f07' };
    const layout = layoutReleaseTree(tree('db', column(values, '1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1', '1.4.1-feat-c.2']]])));

    expect(areasUnder(layout, '1.4.1-feat-c.1').map((a) => a.value)).toEqual(['9b2d4a']);
    expect(areasUnder(layout, '1.4.1-feat-c.2').map((a) => a.value)).toEqual(['c41f07']);
  });

  it('leaves versions without a value unshaded', () => {
    const values = { '1.4.0': '9b2d4a', '1.3.0': '9b2d4a', '1.4.1-feat-c.1': '9b2d4a' };
    const layout = layoutReleaseTree(
      tree(
        'db',
        column(values, '1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1']], ['feat-cart', '1.4.1', ['1.4.1-feat-cart.1', '1.4.1-feat-cart.2']]]),
        column(values, '1.3.1', [['wip', '1.3.2', ['1.3.2-wip.1']]], { released: false }),
        column({}, '1.3.0', []),
      ),
    );

    expect(areasUnder(layout, '1.4.1-feat-cart.1')).toEqual([]);
    expect(areasUnder(layout, '1.4.1-feat-cart.2')).toEqual([]);
    expect(areasUnder(layout, '1.3.2-wip.1')).toEqual([]);
    expect(areasUnder(layout, '1.3.0')).toEqual([]);
    expect(areasUnder(layout, '1.4.1-feat-c.1')).toHaveLength(1);
  });

  it('shades the builds of a line from the start, but not the start itself', () => {
    const values = { '1.0.0-rc.1': 'c41f07', '1.0.0-rc.2': 'c41f07' };
    const layout = layoutReleaseTree(tree('db', { ...column(values, '', [['rc', '1.0.0', ['1.0.0-rc.1', '1.0.0-rc.2']]], { released: false }), start: true }));

    expect(layout.shading).toHaveLength(1);
    expect(areasUnder(layout, '1.0.0-rc.1')).toHaveLength(1);
    const start = layout.columns[0];
    const covers = layout.shading.flatMap((a) => a.rects).some((r) => r.left <= start.x && start.x <= r.right && r.top <= layout.baselineY && layout.baselineY <= r.bottom);
    expect(covers).toBe(false);
  });

  it('labels an area of pre-release builds alone beside them', () => {
    const values = { '1.4.1-feat-c.1': 'c41f07' };
    const layout = layoutReleaseTree(tree('db', column(values, '1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1']]])));

    expect(layout.shading).toHaveLength(1);
    const [area] = layout.shading;
    expect(area.label.text).toBe('db c41f07');
    expect(areasUnder(layout, '1.4.0')).toEqual([]);
    const dot = dotOf(layout, '1.4.1-feat-c.1');
    expect(area.label.y).toBeGreaterThan(dot.y);
    expect(area.label.y).toBeLessThan(layout.baselineY);
  });
});
