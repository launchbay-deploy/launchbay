/**
 * Geometry of the release tree on the Versions tab.
 *
 * The backend decides what is on the tree and in what order (see
 * backend/internal/logic/release_tree.go): the columns newest first, each
 * column's pre-release lines with the most builds first, each line's builds
 * oldest first. This file only decides where each of those is drawn, so the
 * component that renders it stays a plain mapping from positions to elements.
 *
 * Every coordinate is in pixels from the top left of the chart.
 */

import type { ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { shadeAreas, shadeRoom, type ShadeArea } from './releaseTreeShading';
import { BAND_BOTTOM, layoutBand, type LiveDot, type TargetBoxLayout } from './releaseTreeBand';
import { clipLineLabel, LINE_LABEL_MAX } from './releaseTreeLabel';
import { linkageLinks, type LinkageLink } from './releaseTreeLinkage';

export type { ShadeArea, ShadeRect } from './releaseTreeShading';
export type { TargetBoxLayout, BoxRowLayout } from './releaseTreeBand';
export type { LinkageLink } from './releaseTreeLinkage';

export const TREE_GEOMETRY = {
  /** Horizontal distance between neighbouring pre-release lines of a column. */
  LANE: 36,
  /** Vertical distance between neighbouring builds on a line. */
  STEP: 34,
  /** From the baseline up to a line's oldest build. */
  FIRST_BUILD: 64,
  /** From the baseline up to where a line turns to angle into its release dot. */
  FORK: 40,
  /** Outer padding of the chart. */
  PAD: 24,
  /** Half the width set aside under a release dot for its version and caption. */
  AXIS_HALF: 55,
  /** Narrowest a column gets, so neighbouring version captions never touch. */
  MIN_COLUMN: 134,
  /** Gap between a column's outermost lines and the next column's caption. */
  COLUMN_GAP: 24,
  /** Room under the baseline for the version and its caption. */
  AXIS_ROOM: 64,
  /** Lowest the baseline sits, so an empty tree still has a shape. */
  MIN_BASELINE: 120,
  /** How far line labels lean back from horizontal, in degrees. */
  LABEL_ANGLE: 55,
  /** Width of one character of a line label (11px IBM Plex Mono). */
  LABEL_CHAR: 6.7,
  /** Line height of a line label. */
  LABEL_LINE: 14,
  /** Width of the collapsed gap before a pinned column. */
  GAP: 110,
  /**
   * The most room added between neighbouring columns to spread a tree that
   * has no older releases over the width of its card, so a tree of a few
   * columns does not scatter. A tree with older releases left out spreads as
   * far as it takes: the next of them did not fit.
   */
  MAX_SPREAD: 134,
  /** Length of the dashed stretch of baseline at an end with a paging control. */
  PAGE_DASH: 40,
  /** Width of one character of a paging control (12px IBM Plex Sans), and its padding. */
  PAGE_CHAR: 7,
  PAGE_PAD: 24,
  /**
   * From the baseline down to the top of the paging controls, in a row of
   * their own under the version captions, so they take no width.
   */
  PAGE_DROP: 62,
  /** Height of the row of paging controls, with the room under it. */
  PAGE_ROOM: 44,
  /** Least room between the two paging controls. */
  PAGE_GAP: 12,
  /** From the top of an older-lines stub to the bottom of its label. */
  STUB_LABEL_GAP: 6,
  /**
   * How far right of a dot a deploy target link runs down when straight down
   * is taken by a pre-release line: half a lane, midway to the next lane.
   */
  LINK_ASIDE: 18,
} as const;

export interface Point {
  x: number;
  y: number;
}

export interface ColumnLayout {
  /**
   * The release version, or for one never released the version it would
   * have; empty for the start.
   */
  version: string;
  released: boolean;
  /**
   * The start: the oldest end of the baseline, nothing released before. The
   * pre-release lines with no base release rise from it. Drawn as a dashed
   * dot without a caption, and not selectable.
   */
  start: boolean;
  /** The release version's id; undefined when never released. */
  releaseId?: string;
  /** When the release version was created; undefined when never released. */
  releasedAt?: Date;
  /** Other release versions differing only in build metadata. */
  metadataVariants: string[];
  /** Centre of the release dot, on the baseline. */
  x: number;
  /**
   * The deploy targets the release version, or one of its metadata variants,
   * is live on.
   */
  liveOn: Record<string, string>[];
  live: boolean;
  /** Shown, though older than the window, because it holds a live version. */
  pinned: boolean;
  /** The release version's shading key value; undefined when it has none. */
  shade?: string;
  /**
   * The other versions the release version shares its linkage key value with,
   * when that is a linkage conflict; empty when it is not.
   */
  conflicts: string[];
}

export interface BuildLayout {
  id: string;
  version: string;
  createdAt: Date;
  x: number;
  y: number;
  /** The deploy targets this build is live on. */
  liveOn: Record<string, string>[];
  live: boolean;
  /** The build's shading key value; undefined when it has none. */
  shade?: string;
  /** The release version this build became, by the linkage key; undefined when none. */
  became?: string;
  /**
   * The other versions the build shares its linkage key value with, when that
   * is a linkage conflict; empty when it is not.
   */
  conflicts: string[];
}

/**
 * The stub on a release dot that stands for its folded pre-release lines:
 * lines with no build in 14 days and none live. Drawn like a short line in
 * the lane after the column's lines, its rotated label the control that opens
 * or folds them.
 */
export interface StubLayout {
  /** The column's version. */
  column: string;
  /** How many lines are folded. */
  count: number;
  /** Whether the folded lines are drawn. */
  expanded: boolean;
  path: Point[];
  /** Placed and rotated like a line label. */
  label: { text: string; x: number; y: number };
}

/**
 * A paging control at one end of the baseline, which ends in a dashed stretch
 * from x1 to x2. The control sits in a row under the version captions, lined
 * up with the outer end of that stretch: label is the top left of the newer
 * releases control and the top right of the older releases control.
 */
export interface PagingLayout {
  x1: number;
  x2: number;
  text: string;
  label: Point;
  /** The before to load; undefined for the first page, which takes none. */
  before?: string;
}

/** A collapsed stretch of baseline before a pinned column. */
export interface GapLayout {
  x1: number;
  x2: number;
  /** How many release versions it hides. */
  hidden: number;
}

export interface LineLayout {
  /** Unique within the tree: the same name on another release is another line. */
  key: string;
  name: string;
  /** The release version the line's builds will become. */
  releaseVersion: string;
  /** The column the line branches from. */
  baseVersion: string;
  /** Builds, oldest (lowest) first. */
  builds: BuildLayout[];
  /** From the top of the line down into its release dot. */
  path: Point[];
  /**
   * The label: the newest build's version, clipped in the middle when long
   * (clipLineLabel); version is the full one. x and y are the top left of its
   * unrotated box; it rotates by -LABEL_ANGLE about its bottom left.
   */
  label: { text: string; version: string; x: number; y: number };
}

export interface TreeLayout {
  width: number;
  height: number;
  baselineY: number;
  columns: ColumnLayout[];
  lines: LineLayout[];
  /** The deploy target band: one box per live version, linked to its dot. */
  boxes: TargetBoxLayout[];
  gaps: GapLayout[];
  stubs: StubLayout[];
  /** Shaded areas behind versions sharing a shading key value, drawn first. */
  shading: ShadeArea[];
  /** Lines from builds to the release versions they became, both on the page. */
  links: LinkageLink[];
  /** Where the solid baseline starts and ends, between the paging controls. */
  baselineStart: number;
  baselineEnd: number;
  /** "← newer releases", when the window is not the newest. */
  newer?: PagingLayout;
  /** "N older releases →", when there are older release versions. */
  older?: PagingLayout & { count: number };
}

export interface LayoutOptions {
  /** Versions of the columns whose folded lines are drawn. */
  expanded?: ReadonlySet<string>;
  /**
   * The least baseline, to keep the chart as tall as an earlier page of the
   * same tree so it does not jump when paging.
   */
  minBaseline?: number;
  /**
   * The width to fill: when the tree is narrower, the room between its
   * columns grows evenly until it is as wide, never wider; up to MAX_SPREAD
   * each when it has no older releases. Columns keep their own width; everything drawn for a column moves
   * with it.
   */
  targetWidth?: number;
}

const {
  LANE,
  STEP,
  FIRST_BUILD,
  FORK,
  PAD,
  AXIS_HALF,
  MIN_COLUMN,
  COLUMN_GAP,
  AXIS_ROOM,
  MIN_BASELINE,
  LABEL_ANGLE,
  LABEL_CHAR,
  LABEL_LINE,
  GAP,
  MAX_SPREAD,
  PAGE_DASH,
  PAGE_CHAR,
  PAGE_PAD,
  PAGE_DROP,
  PAGE_ROOM,
  PAGE_GAP,
  STUB_LABEL_GAP,
  LINK_ASIDE,
} = TREE_GEOMETRY;

const SIN = Math.sin((LABEL_ANGLE * Math.PI) / 180);
const COS = Math.cos((LABEL_ANGLE * Math.PI) / 180);

/** How far a rotated label reaches up from, and right of, its bottom left. */
function labelReach(text: string): { up: number; right: number } {
  const length = text.length * LABEL_CHAR;
  return { up: length * SIN + LABEL_LINE * COS, right: length * COS + LABEL_LINE * SIN };
}

/** Distance from the bottom of a label's box to the line's newest build. */
const LABEL_GAP = 16;

/** The stub's label: what opening or folding it does. */
function stubText(count: number, expanded: boolean): string {
  const lines = count === 1 ? 'line' : 'lines';
  return expanded ? `Fold ${count} older ${lines}` : `+${count} older ${lines}`;
}

/** Estimated width of a paging control. */
function pageWidth(text: string): number {
  return text.length * PAGE_CHAR + PAGE_PAD;
}

export function layoutReleaseTree(tree: ReleaseTreeDetailResponseModel, { targetWidth, ...options }: LayoutOptions = {}): TreeLayout {
  let layout = layoutSpread(tree, options, 0);
  const between = (tree.columns ?? []).length - 1;
  if (targetWidth === undefined || between < 1) return layout;
  // Spreading by s moves the last column, and so whatever sets the width, by
  // at most between * s: the first guess cannot overshoot, and the loop only
  // makes up for what did not move all the way (a box held back, say).
  const most = tree.older_releases > 0 ? Infinity : MAX_SPREAD;
  let spread = 0;
  for (let tries = 0; tries < 4 && layout.width < targetWidth; tries++) {
    const next = Math.min(most, spread + (targetWidth - layout.width) / between);
    if (next <= spread) break;
    const candidate = layoutSpread(tree, options, next);
    if (candidate.width > targetWidth) break;
    spread = next;
    layout = candidate;
  }
  return layout;
}

/** The layout with spread pixels added between each pair of neighbouring columns. */
function layoutSpread(tree: ReleaseTreeDetailResponseModel, { expanded, minBaseline = 0 }: LayoutOptions, spread: number): TreeLayout {
  const columns = tree.columns ?? [];

  // Each column's lines as drawn: folded ones only when the column is
  // expanded, the stub counting them in the lane after the rest.
  const drawn = columns.map((column) => {
    const all = (column.lines ?? []).filter((line) => (line.builds ?? []).length > 0);
    const folded = all.filter((line) => line.folded).length;
    const open = folded > 0 && (expanded?.has(column.version) ?? false);
    return {
      lines: open ? all : all.filter((line) => !line.folded),
      stub: folded > 0 ? { count: folded, expanded: open, text: stubText(folded, open) } : undefined,
    };
  });

  // The baseline sits low enough for the tallest line and a label of the
  // longest length a label is clipped to, whatever the labels on this page,
  // so a page with longer labels is no taller.
  // When anything is live, the deploy target band takes the top of the chart.
  const labelRoom = labelReach('x'.repeat(LINE_LABEL_MAX)).up;
  const anyLive = columns.some(
    (c) =>
      [c.release, ...(c.metadata_variants ?? [])].some((v) => (v?.live_on ?? []).length > 0) ||
      (c.lines ?? []).some((l) => (l.builds ?? []).some((b) => (b.live_on ?? []).length > 0)),
  );
  const top = anyLive ? BAND_BOTTOM : PAD;
  let baselineY: number = Math.max(MIN_BASELINE, minBaseline);
  for (const { lines, stub } of drawn) {
    for (const line of lines) {
      const rise = FIRST_BUILD + ((line.builds ?? []).length - 1) * STEP + LABEL_GAP + labelRoom;
      baselineY = Math.max(baselineY, Math.ceil(top + rise));
    }
    if (stub) baselineY = Math.max(baselineY, Math.ceil(top + FIRST_BUILD + STUB_LABEL_GAP + labelReach(stub.text).up));
  }

  const columnLayouts: ColumnLayout[] = [];
  const lineLayouts: LineLayout[] = [];
  const gaps: GapLayout[] = [];
  const stubs: StubLayout[] = [];
  const liveDots: LiveDot[] = [];
  let newer: PagingLayout | undefined;
  if (tree.newer_releases > 0) {
    newer = { x1: PAD, x2: PAD + PAGE_DASH, text: '← newer releases', label: { x: PAD, y: 0 }, before: tree.newer_before };
  }
  let left: number = newer ? newer.x2 : PAD;
  let right: number = PAD;
  columns.forEach((column, i) => {
    if (i > 0) left += spread;
    if (column.hidden_releases > 0) {
      gaps.push({ x1: left, x2: left + GAP, hidden: column.hidden_releases });
      left += GAP;
    }
    const { lines, stub } = drawn[i];
    const lanes = lines.length + (stub ? 1 : 0);
    const span = Math.max(lanes - 1, 0) * LANE;
    const cx = left + AXIS_HALF + span / 2;
    const releaseLiveOn = [column.release, ...(column.metadata_variants ?? [])].flatMap((v) => v?.live_on ?? []);
    const columnLayout: ColumnLayout = {
      version: column.version,
      released: column.released,
      start: column.start,
      releaseId: column.release?.id,
      releasedAt: column.release?.created_at,
      metadataVariants: (column.metadata_variants ?? []).map((v) => v.version),
      x: cx,
      liveOn: releaseLiveOn,
      live: releaseLiveOn.length > 0,
      pinned: column.pinned,
      shade: column.release?.shading_value || undefined,
      conflicts: column.release?.linkage_conflicts ?? [],
    };
    columnLayouts.push(columnLayout);
    const columnLines: LineLayout[] = [];

    lines.forEach((line, j) => {
      const builds = line.builds ?? [];
      const lx = cx + (j - (lanes - 1) / 2) * LANE;
      const topY = baselineY - FIRST_BUILD - (builds.length - 1) * STEP;
      const end = { x: cx, y: baselineY };
      const path = lx === cx ? [{ x: lx, y: topY }, end] : [{ x: lx, y: topY }, { x: lx, y: baselineY - FORK }, end];
      const newest = builds[builds.length - 1].version;
      const label = { text: clipLineLabel(newest), version: newest, x: lx - 4, y: topY - LABEL_GAP - LABEL_LINE };
      right = Math.max(right, label.x + labelReach(label.text).right);
      columnLines.push({
        key: `${column.version}/${line.release_version}/${line.name}`,
        name: line.name,
        releaseVersion: line.release_version,
        baseVersion: column.version,
        builds: builds.map((b, k) => ({
          id: b.id,
          version: b.version,
          createdAt: b.created_at,
          x: lx,
          y: baselineY - FIRST_BUILD - k * STEP,
          liveOn: b.live_on ?? [],
          live: (b.live_on ?? []).length > 0,
          shade: b.shading_value || undefined,
          became: b.became || undefined,
          conflicts: b.linkage_conflicts ?? [],
        })),
        path,
        label,
      });
    });
    lineLayouts.push(...columnLines);

    if (stub) {
      const lx = cx + (lines.length - (lanes - 1) / 2) * LANE;
      const topY = baselineY - FIRST_BUILD;
      const end = { x: cx, y: baselineY };
      const path = lx === cx ? [{ x: lx, y: topY }, end] : [{ x: lx, y: topY }, { x: lx, y: baselineY - FORK }, end];
      const label = { text: stub.text, x: lx - 4, y: topY - STUB_LABEL_GAP - LABEL_LINE };
      right = Math.max(right, label.x + labelReach(stub.text).right);
      stubs.push({ column: column.version, count: stub.count, expanded: stub.expanded, path, label });
    }

    // A deploy target link runs straight down into its dot unless a
    // pre-release line is in the way: then it runs down half a lane right of
    // the lines and comes in at 45 degrees. Into a release dot with lines,
    // that is right of the rightmost lane, past the fork; into a build below
    // the top of its line, right of that line.
    if (columnLayout.live) {
      const rightmost = lanes > 0 ? cx + ((lanes - 1) / 2) * LANE : undefined;
      const linkX = rightmost === undefined ? cx : rightmost + LINK_ASIDE;
      liveDots.push({ key: column.release?.id ?? column.version, version: column.version, x: cx, y: baselineY, linkX, liveOn: columnLayout.liveOn });
    }
    for (const line of columnLines) {
      line.builds.forEach((b, k) => {
        const linkX = k === line.builds.length - 1 ? b.x : b.x + LINK_ASIDE;
        if (b.live) liveDots.push({ key: b.id, version: b.version, x: b.x, y: b.y, linkX, liveOn: b.liveOn });
      });
    }

    left += Math.max(MIN_COLUMN, span + 2 * AXIS_HALF + COLUMN_GAP);
  });

  let older: TreeLayout['older'];
  // Boxes may reach into the padding on the left, so the first one can sit
  // over a dot near the left end rather than just off it.
  const boxes = layoutBand(liveDots, PAD / 2);
  let end = Math.max(left, right, ...boxes.map((box) => box.x + box.width));
  if (tree.older_releases > 0 && tree.older_before) {
    const count = tree.older_releases;
    const x1 = left - COLUMN_GAP;
    const text = `${count} older ${count === 1 ? 'release' : 'releases'} →`;
    // Right-aligned under the end of the baseline, clear of the newer control.
    const x2 = Math.max(x1 + PAGE_DASH, (newer ? newer.label.x + pageWidth(newer.text) + PAGE_GAP : PAD) + pageWidth(text));
    older = { x1, x2, text, label: { x: x2, y: 0 }, count, before: tree.older_before };
    end = Math.max(end, older.x2);
  }
  // Spread is fractional, so its sums carry rounding error: shed it before
  // rounding up, or a tree spread to exactly fit would come out a pixel over.
  const width = Math.ceil(end + PAD - 1e-6);
  const shading = shadeAreas(
    tree.shading_key,
    columnLayouts,
    lineLayouts,
    columns.map((c) => c.hidden_releases === 0),
    baselineY,
  );

  // The paging controls go under the captions, and under any shading there.
  const axisRoom = Math.max(AXIS_ROOM, shadeRoom(shading));
  const pageY = baselineY + Math.max(PAGE_DROP, shadeRoom(shading));
  if (newer) newer.label.y = pageY;
  if (older) older.label.y = pageY;

  return {
    width,
    height: newer || older ? Math.max(baselineY + axisRoom, pageY + PAGE_ROOM) : baselineY + axisRoom,
    baselineY,
    columns: columnLayouts,
    lines: lineLayouts,
    boxes,
    gaps,
    stubs,
    shading,
    links: linkageLinks(columnLayouts, lineLayouts, baselineY),
    baselineStart: newer ? newer.x2 : PAD,
    baselineEnd: older ? older.x1 : width - PAD,
    newer,
    older,
  };
}
