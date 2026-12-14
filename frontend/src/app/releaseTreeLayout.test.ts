import { describe, expect, it } from 'vitest';
import type { ReleaseTreeColumn, ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { layoutReleaseTree, TREE_GEOMETRY } from './releaseTreeLayout';

/**
 * Where the release tree draws things. The backend decides what is on the tree
 * and in which order; this decides only geometry, so the tests pin the
 * relationships the design depends on rather than every pixel.
 */

const at = new Date('2026-12-01T00:00:00Z');

function build(version: string) {
  return { id: `id-${version}`, version, created_at: at };
}

function column(version: string, lines: [name: string, becomes: string, builds: string[]][], released = true): ReleaseTreeColumn {
  return {
    version,
    released,
    release: released ? build(version) : undefined,
    metadata_variants: [],
    lines: lines.map(([name, release_version, builds]) => ({ name, release_version, builds: builds.map(build) })),
  };
}

function tree(...columns: ReleaseTreeColumn[]): ReleaseTreeDetailResponseModel {
  return { columns };
}

const { LANE, STEP } = TREE_GEOMETRY;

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
