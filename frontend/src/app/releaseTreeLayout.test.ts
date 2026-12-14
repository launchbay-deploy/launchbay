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

function column(version: string, lines: [name: string, becomes: string, builds: string[], folded?: boolean][], released = true): ReleaseTreeColumn {
  return {
    version,
    released,
    release: released ? build(version) : undefined,
    metadata_variants: [],
    lines: lines.map(([name, release_version, builds, folded = false]) => ({ name, release_version, builds: builds.map(build), folded })),
    start: false,
    pinned: false,
    hidden_releases: 0,
  };
}

/** The start column, nothing released before, with its baseless lines. */
function start(lines: [name: string, becomes: string, builds: string[], folded?: boolean][]): ReleaseTreeColumn {
  return { ...column('', lines, false), start: true };
}

function pinned(c: ReleaseTreeColumn, hidden: number): ReleaseTreeColumn {
  return { ...c, pinned: true, hidden_releases: hidden };
}

function tree(...columns: ReleaseTreeColumn[]): ReleaseTreeDetailResponseModel {
  return { columns, older_releases: 0, newer_releases: 0 };
}

const { LANE, STEP } = TREE_GEOMETRY;

/** Least distance from a link's straight part to a line or the centre of a build dot: its radius (6) and 10 more. */
const LINK_CLEARANCE = 16;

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

  it('clips a long label in the middle, keeping the full version alongside', () => {
    const version = '1.4.1-feat-checkout-with-a-very-long-branch-name.12';
    const layout = layoutReleaseTree(tree(column('1.4.0', [['feat-checkout-with-a-very-long-branch-name', '1.4.1', [version]]])));

    expect(layout.lines[0].label).toMatchObject({ text: '1.4.1-feat-checkout-with-a-…12', version });
  });

  it('keeps the same height whatever the length of the labels', () => {
    const short = layoutReleaseTree(tree(column('1.4.0', [['a', '1.4.1', ['1.4.1-a.1']]])));
    const long = layoutReleaseTree(tree(column('1.4.0', [['feat-checkout-flow', '1.4.1', ['1.4.1-feat-checkout-flow.1']]])));

    expect(long.baselineY).toBe(short.baselineY);
    expect(long.height).toBe(short.height);
  });

  it('keeps the baseline at least as low as asked, to hold the height of an earlier page', () => {
    const short = layoutReleaseTree(tree(column('1.4.0', [['a', '1.4.1', ['1.4.1-a.1']]])));
    const held = layoutReleaseTree(tree(column('1.4.0', [['a', '1.4.1', ['1.4.1-a.1']]])), { minBaseline: short.baselineY + 100 });

    expect(held.baselineY).toBe(short.baselineY + 100);
    expect(held.lines[0].builds[0].y).toBe(held.baselineY - TREE_GEOMETRY.FIRST_BUILD);
  });

  it('widens to fit labels that lean out past the last column', () => {
    const plain = layoutReleaseTree(tree(column('1.4.0', [['a', '1.4.1', ['1.4.1-a.1']]])));
    const wordy = layoutReleaseTree(tree(column('1.4.0', [['feat-checkout', '1.4.1', ['1.4.1-feat-checkout.1']]])));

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
    const layout = layoutReleaseTree({ columns: null, older_releases: 0, newer_releases: 0 });
    expect(layout.columns).toEqual([]);
    expect(layout.lines).toEqual([]);
  });
});

const prodUS = { environment: 'prod', region: 'us' };
const prodEU = { environment: 'prod', region: 'eu' };
const stagingEU = { region: 'eu', environment: 'staging' };

/** Where a box's link must end: the centre of its dot. */
function dotOf(layout: ReturnType<typeof layoutReleaseTree>, key: string): Point {
  const column = layout.columns.find((c) => (c.releaseId ?? c.version) === key);
  if (column) return { x: column.x, y: layout.baselineY };
  const b = layout.lines.flatMap((l) => l.builds).find((b) => b.id === key);
  if (!b) throw new Error(`no dot ${key}`);
  return { x: b.x, y: b.y };
}

describe('layoutReleaseTree deploy target band', () => {
  it('marks live dots and gives each one box in the band, a row of chips per target sorted by dimension', () => {
    live = { '1.4.0': [prodUS], '1.4.1-feat-c.1': [stagingEU] };
    const layout = layoutReleaseTree(tree(column('1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1', '1.4.1-feat-c.2']]])));

    expect(layout.columns[0].live).toBe(true);
    expect(layout.lines[0].builds.map((b) => b.live)).toEqual([true, false]);
    expect(layout.boxes.map((b) => b.dot).sort()).toEqual(['id-1.4.0', 'id-1.4.1-feat-c.1']);
    const rows = layout.boxes.flatMap((b) => b.rows.map((r) => r.chips.map((c) => `${c.dimension}=${c.value}`)));
    expect(rows).toContainEqual(['environment=prod', 'region=us']);
    expect(rows).toContainEqual(['environment=staging', 'region=eu']);
  });

  it('counts a live metadata variant as live on its release dot', () => {
    const c = column('1.4.0', []);
    c.metadata_variants = [{ ...build('1.4.0+build.1'), live_on: [prodEU] }];
    const layout = layoutReleaseTree(tree(c));

    expect(layout.columns[0].live).toBe(true);
    expect(layout.boxes).toHaveLength(1);
  });

  it('has no band, and no box, when nothing is live', () => {
    const layout = layoutReleaseTree(tree(column('1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1']]])));
    live = { '1.4.0': [prodUS] };
    const withBand = layoutReleaseTree(tree(column('1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1']]])));

    expect(layout.boxes).toEqual([]);
    expect(withBand.baselineY).toBeGreaterThan(layout.baselineY);
  });

  it('stacks one row per target in a single box, sorted by their values', () => {
    live = { '1.0.0': [stagingEU, prodUS, prodEU] };
    const layout = layoutReleaseTree(tree(column('1.0.0', [])));

    expect(layout.boxes).toHaveLength(1);
    const [box] = layout.boxes;
    expect(box.rows.map((r) => r.chips.map((c) => c.value).join(' '))).toEqual(['prod eu', 'prod us', 'staging eu']);
    const one = (live = { '1.0.0': [prodUS] }, layoutReleaseTree(tree(column('1.0.0', []))).boxes[0]);
    expect(box.height).toBeGreaterThan(one.height);
  });

  it('shows the first targets and a "+K more" row when a version is live on more than fit, naming all in the box', () => {
    const targets = ['a', 'b', 'c', 'd', 'e'].map((environment) => ({ environment }));
    live = { '1.0.0': targets };
    const layout = layoutReleaseTree(tree(column('1.0.0', [])));

    const [box] = layout.boxes;
    expect(box.rows).toHaveLength(3);
    expect(box.rows.map((r) => r.chips.map((c) => c.value).join(' '))).toEqual(['a', 'b', '']);
    expect(box.rows[2].more).toBe(3);
    expect(box.targets).toEqual(['a', 'b', 'c', 'd', 'e']);
  });

  it('keeps the chart the same height whether a live version has one target or many', () => {
    live = { '1.0.0': [prodUS] };
    const one = layoutReleaseTree(tree(column('1.0.0', [['a', '1.0.1', ['1.0.1-a.1']]])));
    live = { '1.0.0': ['a', 'b', 'c', 'd', 'e'].map((environment) => ({ environment })) };
    const many = layoutReleaseTree(tree(column('1.0.0', [['a', '1.0.1', ['1.0.1-a.1']]])));

    expect(many.height).toBe(one.height);
    expect(many.baselineY).toBe(one.baselineY);
  });

  it('puts a box over a release dot with no lines, joined by a straight line down to it, above every line label', () => {
    live = { '1.4.0': [prodUS] };
    const layout = layoutReleaseTree(tree(column('1.4.0', []), column('1.3.0', [['feat-c', '1.3.1', ['1.3.1-feat-c.1', '1.3.1-feat-c.2']]])));

    const [box] = layout.boxes;
    const dot = dotOf(layout, box.dot);
    expect(box.x + box.width / 2).toBeCloseTo(dot.x);
    expect(box.link).toEqual([{ x: dot.x, y: box.y + box.height }, dot]);
    for (const line of layout.lines) expect(box.y + box.height).toBeLessThan(line.label.y - 40);
  });

  it('brings the link into a release dot with a line rising from it in at 45 degrees, its straight part clear of the line', () => {
    live = { '1.4.0': [prodUS] };
    const layout = layoutReleaseTree(tree(column('1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1', '1.4.1-feat-c.2']]])));

    const [box] = layout.boxes;
    const dot = dotOf(layout, box.dot);
    const [line] = layout.lines;
    expect(line.path[0].x).toBe(dot.x);
    expect(box.link).toHaveLength(3);
    const [from, turn, end] = box.link;
    expect(from).toEqual({ x: box.x + box.width / 2, y: box.y + box.height });
    expect(turn.x).toBe(from.x);
    expect(from.x - dot.x).toBeGreaterThanOrEqual(LINK_CLEARANCE);
    expect(end).toEqual(dot);
    expect(end.x - turn.x).toBeCloseTo(-(end.y - turn.y));
    // The straight part ends below the line's lowest build, so it passes
    // beside every build dot, not through one.
    expect(turn.y).toBeGreaterThan(line.builds[0].y);
  });

  it('brings the link into a release dot with several lines from beyond the rightmost, folded-lines stub included', () => {
    live = { '1.4.0': [prodUS] };
    const c = column('1.4.0', [
      ['long', '1.4.1', ['1.4.1-long.1', '1.4.1-long.2', '1.4.1-long.3']],
      ['mid', '1.4.1', ['1.4.1-mid.1', '1.4.1-mid.2']],
      ['stale', '1.4.1', ['1.4.1-stale.1'], true],
    ]);
    const layout = layoutReleaseTree(tree(c));

    const [box] = layout.boxes;
    const dot = dotOf(layout, box.dot);
    const rightmost = Math.max(...layout.lines.map((l) => l.path[0].x), ...layout.stubs.map((s) => s.path[0].x));
    const [from, turn, end] = box.link;
    expect(turn.x).toBe(from.x);
    expect(from.x - rightmost).toBeGreaterThanOrEqual(LINK_CLEARANCE);
    expect(end).toEqual(dot);
    expect(dot.x - turn.x).toBeCloseTo(-(dot.y - turn.y));
  });

  it('runs a live pre-release build\'s link straight down when it tops its line, and in at 45 degrees beside the line when it does not', () => {
    live = { '1.4.1-feat-c.1': [stagingEU], '1.3.1-fix-a.2': [prodUS] };
    const layout = layoutReleaseTree(tree(
      column('1.4.0', [['feat-c', '1.4.1', ['1.4.1-feat-c.1', '1.4.1-feat-c.2', '1.4.1-feat-c.3']]]),
      column('1.3.0', [['fix-a', '1.3.1', ['1.3.1-fix-a.1', '1.3.1-fix-a.2']]]),
    ));

    const top = layout.boxes.find((b) => b.dot === 'id-1.3.1-fix-a.2')!;
    expect(top.link).toEqual([{ x: dotOf(layout, top.dot).x, y: top.y + top.height }, dotOf(layout, top.dot)]);

    const low = layout.boxes.find((b) => b.dot === 'id-1.4.1-feat-c.1')!;
    const dot = dotOf(layout, low.dot);
    const [from, turn, end] = low.link;
    expect(turn.x).toBe(from.x);
    expect(Math.abs(from.x - dot.x)).toBeGreaterThanOrEqual(LINK_CLEARANCE);
    expect(end).toEqual(dot);
    expect(Math.abs(dot.x - turn.x)).toBeCloseTo(dot.y - turn.y);
    // Below every build above it on its line, so it passes beside them.
    const above = layout.lines[0].builds.slice(1);
    for (const b of above) expect(turn.y).toBeGreaterThan(b.y);
  });

  it('never overlaps boxes, and links each one from its bottom centre to its dot, angling in at 45 degrees', () => {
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

    expect(layout.boxes).toHaveLength(6);
    const sorted = [...layout.boxes].sort((a, b) => a.x - b.x);
    for (let i = 1; i < sorted.length; i++) expect(sorted[i].x).toBeGreaterThanOrEqual(sorted[i - 1].x + sorted[i - 1].width + 6);
    for (const box of layout.boxes) {
      expect(box.y).toBe(layout.boxes[0].y);
      const [from, ...rest] = box.link;
      expect(from).toEqual({ x: box.x + box.width / 2, y: box.y + box.height });
      expect(rest[rest.length - 1]).toEqual(dotOf(layout, box.dot));
      if (box.link.length === 3) {
        const [, turn, dot] = box.link;
        expect(turn.x).toBe(from.x);
        expect(Math.abs(dot.x - turn.x)).toBeCloseTo(dot.y - turn.y);
      }
      expect(box.x + box.width).toBeLessThanOrEqual(layout.width - TREE_GEOMETRY.PAD);
    }
  });

  it('widens to fit boxes shifted right past the last column', () => {
    const wide = { environment: 'a-very-long-environment-name', region: 'a-very-long-region-name' };
    live = { '1.0.0': [wide], '1.0.1-a.1': [wide], '1.0.1-a.2': [wide] };
    const layout = layoutReleaseTree(tree(column('1.0.0', [['a', '1.0.1', ['1.0.1-a.1', '1.0.1-a.2']]])));

    const right = Math.max(...layout.boxes.map((b) => b.x + b.width));
    expect(right).toBeGreaterThan(layout.columns[0].x + 200);
    expect(layout.width).toBeGreaterThanOrEqual(right + TREE_GEOMETRY.PAD);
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

describe('layoutReleaseTree start', () => {
  it('places the start dot at the right end of the baseline, its lines rising from it', () => {
    const layout = layoutReleaseTree(tree(column('1.0.1', []), column('1.0.0', []), start([['rc', '1.0.0', ['1.0.0-rc.1', '1.0.0-rc.2']]])));

    const [newest, oldest, first] = layout.columns;
    expect(first.start).toBe(true);
    expect(newest.start).toBe(false);
    expect(first.released).toBe(false);
    expect(first.x).toBeGreaterThan(oldest.x);
    expect(layout.baselineEnd).toBeGreaterThanOrEqual(first.x);
    const [line] = layout.lines;
    expect(line.path[line.path.length - 1]).toEqual({ x: first.x, y: layout.baselineY });
    expect(line.releaseVersion).toBe('1.0.0');
  });

  it('draws an application with only release candidates from the start dot alone', () => {
    const layout = layoutReleaseTree(tree(start([['rc', '1.0.0', ['1.0.0-rc.1']]])));

    expect(layout.columns).toHaveLength(1);
    expect(layout.columns[0].start).toBe(true);
    expect(layout.lines[0].builds[0].x).toBe(layout.columns[0].x);
  });

  it('puts a collapsed gap before a pinned start', () => {
    live = { '1.0.0-rc.1': [prodUS] };
    const layout = layoutReleaseTree(tree(column('1.0.9', []), pinned(start([['rc', '1.0.0', ['1.0.0-rc.1']]]), 9)));

    expect(layout.gaps).toEqual([expect.objectContaining({ hidden: 9 })]);
    expect(layout.gaps[0].x2).toBeLessThan(layout.columns[1].x);
  });
});

describe('layoutReleaseTree folded lines', () => {
  const busy = () =>
    column('1.4.0', [
      ['fresh', '1.4.1', ['1.4.1-fresh.1', '1.4.1-fresh.2']],
      ['stale-a', '1.4.1', ['1.4.1-stale-a.1'], true],
      ['recent', '1.4.1', ['1.4.1-recent.1']],
      ['stale-b', '1.4.1', ['1.4.1-stale-b.1'], true],
    ]);

  it('leaves folded lines out and puts a stub counting them right of the lines that stay', () => {
    const layout = layoutReleaseTree(tree(busy(), column('1.3.0', [])));

    expect(layout.lines.map((l) => l.name)).toEqual(['fresh', 'recent']);
    expect(layout.stubs).toHaveLength(1);
    const [stub] = layout.stubs;
    expect(stub).toMatchObject({ column: '1.4.0', count: 2, expanded: false });
    expect(stub.label.text).toBe('+2 older lines');
    const col = layout.columns[0];
    // The stub takes the next lane and angles into the release dot like a line.
    expect(stub.path[0].x - layout.lines[1].builds[0].x).toBe(LANE);
    expect(stub.path[stub.path.length - 1]).toEqual({ x: col.x, y: layout.baselineY });
    expect(stub.path[0].y).toBeLessThan(layout.baselineY);
    // Centred with the lines that stay.
    expect(col.x).toBe((layout.lines[0].builds[0].x + stub.path[0].x) / 2);
    expect(stub.label.x + 50).toBeLessThan(layout.columns[1].x);
  });

  it('draws every line of an expanded column, with the stub to fold them again', () => {
    const layout = layoutReleaseTree(tree(busy()), { expanded: new Set(['1.4.0']) });

    expect(layout.lines.map((l) => l.name)).toEqual(['fresh', 'stale-a', 'recent', 'stale-b']);
    const [stub] = layout.stubs;
    expect(stub).toMatchObject({ count: 2, expanded: true });
    expect(stub.label.text).toBe('Fold 2 older lines');
    expect(stub.path[0].x).toBeGreaterThan(Math.max(...layout.lines.map((l) => l.builds[0].x)));
  });

  it('says line, not lines, for one', () => {
    const layout = layoutReleaseTree(tree(column('1.4.0', [['stale', '1.4.1', ['1.4.1-stale.1'], true]])));

    expect(layout.lines).toEqual([]);
    expect(layout.stubs[0].label.text).toBe('+1 older line');
    expect(layout.stubs[0].path.every((p) => p.x === layout.columns[0].x)).toBe(true);
  });

  it('has no stub where nothing is folded', () => {
    const layout = layoutReleaseTree(tree(column('1.4.0', [['fresh', '1.4.1', ['1.4.1-fresh.1']]])));
    expect(layout.stubs).toEqual([]);
  });
});

describe('layoutReleaseTree paging', () => {
  it('puts the older releases control under the right end of the baseline', () => {
    const columns = [column('1.0.13', []), column('1.0.8', [['a', '1.0.9', ['1.0.9-a.1']]])];
    const t = { ...tree(...columns), older_releases: 8, older_before: '1.0.8' };
    const layout = layoutReleaseTree(t);

    expect(layout.older).toMatchObject({ count: 8, before: '1.0.8', text: '8 older releases →' });
    const older = layout.older!;
    const last = layout.columns[1].x;
    // A dashed stretch of baseline leads from the last column, the control
    // under its end, right-aligned with it, below the version captions.
    expect(older.x1).toBeGreaterThan(last);
    expect(older.x2).toBeGreaterThan(older.x1);
    expect(layout.baselineEnd).toBe(older.x1);
    expect(older.label.x).toBe(older.x2);
    expect(older.label.y).toBeGreaterThanOrEqual(layout.baselineY + TREE_GEOMETRY.PAGE_DROP);
    expect(layout.height).toBeGreaterThan(older.label.y + 28);
    expect(layout.width).toBeGreaterThanOrEqual(older.x2);
    expect(layout.newer).toBeUndefined();
  });

  it('takes no more width for the older releases control than its dashed stretch', () => {
    const columns = [column('1.0.13', []), column('1.0.8', [['a', '1.0.9', ['1.0.9-a.1']]])];
    const without = layoutReleaseTree(tree(...columns));
    const withOlder = layoutReleaseTree({ ...tree(...columns), older_releases: 8, older_before: '1.0.8' });

    expect(withOlder.width).toBeLessThanOrEqual(without.width + TREE_GEOMETRY.PAGE_DASH);
  });

  it('says release, not releases, for one', () => {
    const layout = layoutReleaseTree({ ...tree(column('1.0.1', [])), older_releases: 1, older_before: '1.0.1' });
    expect(layout.older?.text).toBe('1 older release →');
  });

  it('puts the newer releases control under the left end and moves the columns over for its dashed stretch', () => {
    const first = layoutReleaseTree(tree(column('1.0.7', [])));
    const paged = layoutReleaseTree({ ...tree(column('1.0.7', [])), newer_releases: 6 });

    expect(paged.newer).toMatchObject({ text: '← newer releases', before: undefined });
    const newer = paged.newer!;
    expect(newer.label.x).toBe(TREE_GEOMETRY.PAD);
    expect(newer.label.y).toBeGreaterThanOrEqual(paged.baselineY + TREE_GEOMETRY.PAGE_DROP);
    expect(newer.x2).toBeLessThanOrEqual(paged.columns[0].x - TREE_GEOMETRY.AXIS_HALF);
    expect(paged.baselineStart).toBe(newer.x2);
    expect(paged.columns[0].x).toBeGreaterThan(first.columns[0].x);
    expect(first.baselineStart).toBe(TREE_GEOMETRY.PAD);
  });

  it('carries the before that goes back a page', () => {
    const layout = layoutReleaseTree({ ...tree(column('1.0.1', [])), newer_releases: 12, newer_before: '1.0.14' });
    expect(layout.newer?.before).toBe('1.0.14');
  });

  it('puts a gap before the window when a pinned newer column comes first', () => {
    live = { '1.0.19': [prodUS] };
    const layout = layoutReleaseTree({
      ...tree(pinned(column('1.0.19', []), 0), { ...column('1.0.11', []), hidden_releases: 7 }),
      newer_releases: 8,
    });

    expect(layout.gaps.map((g) => g.hidden)).toEqual([7]);
    expect(layout.gaps[0].x1).toBeGreaterThan(layout.columns[0].x);
  });
});

describe('layoutReleaseTree spread to a target width', () => {
  const columns = () => [
    column('1.0.5', [['feat-a', '1.0.6', ['1.0.6-feat-a.1', '1.0.6-feat-a.2']], ['fix-b', '1.0.6', ['1.0.6-fix-b.1']]]),
    column('1.0.4', []),
    column('1.0.3', [['feat-c', '1.0.4', ['1.0.4-feat-c.1']]]),
    column('1.0.2', []),
  ];

  it('widens the gaps between columns evenly until the tree fills the target width', () => {
    const natural = layoutReleaseTree(tree(...columns()));
    const target = natural.width + 150;
    const spread = layoutReleaseTree(tree(...columns()), { targetWidth: target });

    expect(spread.width).toBeLessThanOrEqual(target);
    expect(spread.width).toBeGreaterThanOrEqual(target - 1);
    const moved = spread.columns.map((c, i) => c.x - natural.columns[i].x);
    expect(moved[0]).toBe(0);
    expect(moved[1]).toBeCloseTo(50);
    expect(moved[2]).toBeCloseTo(100);
    expect(moved[3]).toBeCloseTo(150);
    expect(spread.columns.map((c) => c.version)).toEqual(['1.0.5', '1.0.4', '1.0.3', '1.0.2']);
  });

  it('moves each column with its lines, labels and dots, without widening the column', () => {
    const natural = layoutReleaseTree(tree(...columns()));
    const spread = layoutReleaseTree(tree(...columns()), { targetWidth: natural.width + 90 });

    for (const [i, line] of spread.lines.entries()) {
      const was = natural.lines[i];
      const shift = spread.columns.find((c) => c.version === line.baseVersion)!.x - natural.columns.find((c) => c.version === line.baseVersion)!.x;
      expect(line.builds.map((b) => b.x - shift)).toEqual(was.builds.map((b) => b.x));
      expect(line.label.x - shift).toBeCloseTo(was.label.x);
    }
  });

  it('moves the deploy target boxes and shading with their columns', () => {
    live = { '1.0.2': [prodUS] };
    const shaded = (t: ReleaseTreeDetailResponseModel): ReleaseTreeDetailResponseModel => ({
      ...t,
      shading_key: 'branch',
      columns: (t.columns ?? []).map((c) => ({ ...c, release: c.release && { ...c.release, shading_value: 'main' } })),
    });
    const natural = layoutReleaseTree(shaded(tree(...columns())));
    const spread = layoutReleaseTree(shaded(tree(...columns())), { targetWidth: natural.width + 120 });

    const box = spread.boxes[0];
    const wasBox = natural.boxes[0];
    expect(box.x - wasBox.x).toBeCloseTo(120);
    const right = (l: typeof spread) => Math.max(...l.shading.flatMap((a) => a.rects.map((r) => r.right)));
    expect(right(spread) - right(natural)).toBeCloseTo(120);
  });

  it('keeps the older releases control after the last column and the collapsed gap before a pinned one', () => {
    live = { '1.0.0': [prodUS] };
    const t = { ...tree(column('1.0.9', []), column('1.0.8', []), pinned(column('1.0.0', []), 7)), older_releases: 8, older_before: '1.0.8' };
    const natural = layoutReleaseTree(t);
    const spread = layoutReleaseTree(t, { targetWidth: natural.width + 100 });

    const [gap] = spread.gaps;
    expect(gap.x2 - gap.x1).toBe(natural.gaps[0].x2 - natural.gaps[0].x1);
    expect(gap.x1).toBeGreaterThan(spread.columns[1].x);
    expect(gap.x2).toBeLessThan(spread.columns[2].x);
    expect(spread.older!.x1).toBeGreaterThan(spread.columns[2].x);
    expect(spread.baselineEnd).toBe(spread.older!.x1);
    expect(spread.width).toBeLessThanOrEqual(natural.width + 100);
    expect(spread.width).toBeGreaterThanOrEqual(natural.width + 99);
  });

  it('leaves a tree that is already as wide as the target, or wider, alone', () => {
    const natural = layoutReleaseTree(tree(...columns()));

    expect(layoutReleaseTree(tree(...columns()), { targetWidth: natural.width })).toEqual(natural);
    expect(layoutReleaseTree(tree(...columns()), { targetWidth: natural.width - 50 })).toEqual(natural);
  });

  it('leaves a single column where it is', () => {
    const natural = layoutReleaseTree(tree(column('1.0.0', [])));

    expect(layoutReleaseTree(tree(column('1.0.0', [])), { targetWidth: 2000 })).toEqual(natural);
  });

  it('spreads a tree with older releases as far as it takes, the next of them not fitting', () => {
    const t = { ...tree(column('1.0.9', []), column('1.0.8', [])), older_releases: 8, older_before: '1.0.8' };
    const spread = layoutReleaseTree(t, { targetWidth: 1500 });

    expect(spread.width).toBe(1500);
  });

  it('spreads a tree with no older releases no further apart than MAX_SPREAD, so a short tree does not scatter', () => {
    const natural = layoutReleaseTree(tree(column('1.0.1', []), column('1.0.0', [])));
    const spread = layoutReleaseTree(tree(column('1.0.1', []), column('1.0.0', [])), { targetWidth: 3000 });

    expect(spread.columns[1].x - natural.columns[1].x).toBeCloseTo(TREE_GEOMETRY.MAX_SPREAD);
    expect(spread.width).toBeLessThan(3000);
  });
});
