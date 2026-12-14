import { beforeEach, describe, expect, it } from 'vitest';
import type { ReleaseTreeColumn, ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { layoutReleaseTree, TREE_GEOMETRY, type Point } from './releaseTreeLayout';

/**
 * Where the release tree draws things. The backend decides what is on the tree
 * and in which order; this decides only geometry, so the tests pin the
 * relationships the design depends on rather than every pixel.
 */

const at = new Date('2026-12-01T00:00:00Z');

/** Deploy targets each version is live on, by version, for the next tree built. */
let live: Record<string, Record<string, string>[]> = {};

function build(version: string) {
  return { id: `id-${version}`, version, created_at: at, live_on: live[version] ?? [] };
}

function column(version: string, lines: [name: string, becomes: string, builds: string[]][], released = true): ReleaseTreeColumn {
  return {
    version,
    released,
    release: released ? build(version) : undefined,
    metadata_variants: [],
    lines: lines.map(([name, release_version, builds]) => ({ name, release_version, builds: builds.map(build) })),
    pinned: false,
    hidden_releases: 0,
  };
}

function pinned(c: ReleaseTreeColumn, hidden: number): ReleaseTreeColumn {
  return { ...c, pinned: true, hidden_releases: hidden };
}

function tree(...columns: ReleaseTreeColumn[]): ReleaseTreeDetailResponseModel {
  return { columns };
}

const { LANE, STEP, CHIP_ROW } = TREE_GEOMETRY;

beforeEach(() => {
  live = {};
});

describe('layoutReleaseTree', () => {
  it('puts the newest release on the left, all on one baseline', () => {
    const layout = layoutReleaseTree(tree(column('1.4.1', []), column('1.4.0', []), column('1.3.0', [])));

    expect(layout.columns.map((c) => c.version)).toEqual(['1.4.1', '1.4.0', '1.3.0']);
    const xs = layout.columns.map((c) => c.x);
    expect(xs[0]).toBeLessThan(xs[1]);
    expect(xs[1]).toBeLessThan(xs[2]);
    expect(layout.width).toBeGreaterThan(xs[2]);
  });

  it('marks a base release that was never released', () => {
    const layout = layoutReleaseTree(tree(column('1.4.1', [['feat-a', '1.4.2', ['1.4.2-feat-a.1']]], false)));

    expect(layout.columns[0].released).toBe(false);
    expect(layout.columns[0].releaseId).toBeUndefined();
  });

  it('stacks builds upwards from the baseline, oldest at the bottom', () => {
    const layout = layoutReleaseTree(tree(column('1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1', '1.4.1-feat-c.2', '1.4.1-feat-c.3']]])));

    const [line] = layout.lines;
    expect(line.builds.map((b) => b.version)).toEqual(['1.4.1-feat-c.1', '1.4.1-feat-c.2', '1.4.1-feat-c.3']);
    const ys = line.builds.map((b) => b.y);
    expect(ys[0]).toBeLessThan(layout.baselineY);
    expect(ys[0] - ys[1]).toBe(STEP);
    expect(ys[1] - ys[2]).toBe(STEP);
  });

  it('runs a lone line straight down into its release dot', () => {
    const layout = layoutReleaseTree(tree(column('1.4.0', [['rc', '1.4.1', ['1.4.1-rc.1']]])));

    const [line] = layout.lines;
    const col = layout.columns[0];
    expect(line.builds[0].x).toBe(col.x);
    expect(line.path[line.path.length - 1]).toEqual({ x: col.x, y: layout.baselineY });
    expect(line.path.every((p) => p.x === col.x)).toBe(true);
  });

  it('spreads several lines a lane apart and angles each into the release dot', () => {
    const layout = layoutReleaseTree(tree(column('1.4.0', [
      ['long', '1.4.1', ['1.4.1-long.1', '1.4.1-long.2']],
      ['mid', '1.4.1', ['1.4.1-mid.1']],
      ['short', '1.4.1', ['1.4.1-short.1']],
    ])));

    const col = layout.columns[0];
    const xs = layout.lines.map((l) => l.builds[0].x);
    // In the backend's order, which puts the line with the most builds first.
    expect(xs[1] - xs[0]).toBe(LANE);
    expect(xs[2] - xs[1]).toBe(LANE);
    // Centred on the release dot.
    expect(xs[1]).toBe(col.x);
    for (const line of layout.lines) {
      const end = line.path[line.path.length - 1];
      expect(end).toEqual({ x: col.x, y: layout.baselineY });
      // Vertical through its builds, then one diagonal into the dot.
      expect(line.path[0].x).toBe(line.builds[0].x);
    }
    expect(layout.lines[0].path).toHaveLength(3);
  });

  it('labels each line at its top with the full version of its newest build', () => {
    const layout = layoutReleaseTree(tree(column('1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1', '1.4.1-feat-c.2']]])));

    const [line] = layout.lines;
    expect(line.label.text).toBe('1.4.1-feat-c.2');
    expect(line.label.y).toBeLessThan(line.builds[1].y);
    expect(line.label.y).toBeGreaterThanOrEqual(0);
  });

  it('makes room for the tallest line and its label above the baseline', () => {
    const short = layoutReleaseTree(tree(column('1.4.0', [['a', '1.4.1', ['1.4.1-a.1']]])));
    const tall = layoutReleaseTree(tree(column('1.4.0', [['a', '1.4.1', ['1.4.1-a.1', '1.4.1-a.2', '1.4.1-a.3', '1.4.1-a.4']]])));

    expect(tall.baselineY - short.baselineY).toBe(3 * STEP);
    expect(tall.height - tall.baselineY).toBe(short.height - short.baselineY);
  });

  it('widens to fit labels that lean out past the last column', () => {
    const plain = layoutReleaseTree(tree(column('1.4.0', [['a', '1.4.1', ['1.4.1-a.1']]])));
    const wordy = layoutReleaseTree(tree(column('1.4.0', [['a-very-long-line-name-for-a-feature', '1.4.1', ['1.4.1-a-very-long-line-name-for-a-feature.1']]])));

    expect(wordy.width).toBeGreaterThan(plain.width);
  });

  it('gives a wider column to a release with more lines', () => {
    const layout = layoutReleaseTree(tree(
      column('1.4.0', [['a', '1.4.1', ['1.4.1-a.1']], ['b', '1.4.1', ['1.4.1-b.1']], ['c', '1.4.1', ['1.4.1-c.1']], ['d', '1.4.1', ['1.4.1-d.1']]]),
      column('1.3.0', []),
      column('1.2.0', []),
    ));

    const [a, b, c] = layout.columns.map((col) => col.x);
    expect(b - a).toBeGreaterThan(c - b);
  });

  it('lays out an empty tree', () => {
    const layout = layoutReleaseTree({ columns: null });
    expect(layout.columns).toEqual([]);
    expect(layout.lines).toEqual([]);
  });
});

interface Rect {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

/** Whether the segment from a to b passes through the rectangle, checked by walking it a pixel at a time. */
function crosses(a: Point, b: Point, r: Rect): boolean {
  const steps = Math.max(1, Math.ceil(Math.hypot(b.x - a.x, b.y - a.y)));
  for (let i = 0; i <= steps; i++) {
    const x = a.x + ((b.x - a.x) * i) / steps;
    const y = a.y + ((b.y - a.y) * i) / steps;
    if (x >= r.left && x <= r.right && y >= r.top && y <= r.bottom) return true;
  }
  return false;
}

function rowRect(row: { x: number; y: number; width: number }): Rect {
  return { left: row.x, top: row.y, right: row.x + row.width, bottom: row.y + CHIP_ROW };
}

function overlaps(a: Rect, b: Rect): boolean {
  return a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
}

const prodUS = { environment: 'prod', region: 'us' };
const prodEU = { environment: 'prod', region: 'eu' };
const stagingEU = { region: 'eu', environment: 'staging' };

describe('layoutReleaseTree live targets', () => {
  it('marks live dots and lists their targets as chips sorted by dimension', () => {
    live = { '1.4.0': [prodUS], '1.4.1-feat-c.1': [stagingEU] };
    const layout = layoutReleaseTree(tree(column('1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1', '1.4.1-feat-c.2']]])));

    expect(layout.columns[0].live).toBe(true);
    expect(layout.lines[0].builds.map((b) => b.live)).toEqual([true, false]);
    const rows = layout.chipRows.map((r) => r.chips.map((c) => `${c.dimension}=${c.value}`));
    expect(rows).toContainEqual(['environment=prod', 'region=us']);
    expect(rows).toContainEqual(['environment=staging', 'region=eu']);
  });

  it('counts a live metadata variant as live on its release dot', () => {
    const c = column('1.4.0', []);
    c.metadata_variants = [{ ...build('1.4.0+build.1'), live_on: [prodEU] }];
    const layout = layoutReleaseTree(tree(c));

    expect(layout.columns[0].live).toBe(true);
    expect(layout.chipRows).toHaveLength(1);
  });

  it('stacks one row per target upwards and keeps every chip off every line', () => {
    live = {
      '1.4.0': [prodUS, prodEU, stagingEU],
      '1.4.1-long.1': [prodUS],
      '1.4.1-long.2': [prodEU, stagingEU],
      '1.4.1-long.3': [{ environment: 'dev', region: 'eu' }],
      '1.4.1-mid.1': [{ environment: 'qa', region: 'us' }],
      '1.3.1-a.1': [prodUS],
    };
    const layout = layoutReleaseTree(tree(
      column('1.4.0', [
        ['long', '1.4.1', ['1.4.1-long.1', '1.4.1-long.2', '1.4.1-long.3']],
        ['mid', '1.4.1', ['1.4.1-mid.1', '1.4.1-mid.2']],
        ['short', '1.4.1', ['1.4.1-short.1']],
      ]),
      column('1.3.0', [['a', '1.3.1', ['1.3.1-a.1']], ['b', '1.3.1', ['1.3.1-b.1']]]),
    ));

    expect(layout.chipRows).toHaveLength(3 + 1 + 2 + 1 + 1 + 1);
    const rects = layout.chipRows.map(rowRect);
    for (const rect of rects) {
      for (const line of layout.lines) {
        for (let i = 1; i < line.path.length; i++) {
          expect(crosses(line.path[i - 1], line.path[i], rect)).toBe(false);
        }
      }
      expect(rect.bottom).toBeLessThan(layout.baselineY);
      expect(rect.right).toBeLessThan(layout.width);
    }
    rects.forEach((a, i) => rects.slice(i + 1).forEach((b) => expect(overlaps(a, b)).toBe(false)));

    // A release dot with lines rising from it: its chips sit right of the column's rightmost line.
    const release = layout.chipRows.filter((r) => r.dot === 'id-1.4.0');
    const rightmost = Math.max(...layout.lines.filter((l) => l.baseVersion === '1.4.0').map((l) => l.builds[0].x));
    expect(release).toHaveLength(3);
    for (const row of release) expect(row.x).toBeGreaterThan(rightmost);
    // Stacked upwards, one row each.
    const ys = release.map((r) => r.y);
    expect(ys[1]).toBeLessThan(ys[0]);
    expect(ys[2]).toBeLessThan(ys[1]);
  });

  it('keeps the next column clear of wide chips', () => {
    live = { '1.4.0': [{ environment: 'a-very-long-environment-name', region: 'a-very-long-region-name' }] };
    const layout = layoutReleaseTree(tree(column('1.4.0', []), column('1.3.0', [['a', '1.3.1', ['1.3.1-a.1']]])));

    const [row] = layout.chipRows;
    const next = layout.columns[1].x - TREE_GEOMETRY.AXIS_HALF;
    expect(row.x + row.width).toBeLessThan(next);
  });
});

describe('layoutReleaseTree pinned columns', () => {
  it('puts a collapsed gap before a pinned column, saying how many releases it hides', () => {
    live = { '1.0.1': [prodUS] };
    const layout = layoutReleaseTree(tree(column('1.0.18', []), column('1.0.17', []), pinned(column('1.0.1', []), 16)));

    expect(layout.gaps).toHaveLength(1);
    const [gap] = layout.gaps;
    expect(gap.hidden).toBe(16);
    const [, before, after] = layout.columns.map((c) => c.x);
    expect(gap.x1).toBeGreaterThan(before);
    expect(gap.x2).toBeLessThan(after);
    expect(layout.columns[2].pinned).toBe(true);
  });

  it('draws no gap when the pinned column follows on directly', () => {
    const layout = layoutReleaseTree(tree(column('1.0.4', []), pinned(column('1.0.3', []), 0)));
    expect(layout.gaps).toEqual([]);
  });
});

