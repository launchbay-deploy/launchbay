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
import { sortedTargets, type TargetValue } from './releaseTreeTargets';
import { clipLineLabel, LINE_LABEL_MAX } from './releaseTreeLabel';

export type { ShadeArea, ShadeRect } from './releaseTreeShading';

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
  /** Width of one character of a value chip (10.5px IBM Plex Mono). */
  CHIP_CHAR: 6.4,
  /** A value chip's horizontal padding, both sides together. */
  CHIP_PAD: 12,
  /** Space between the chips of one row. */
  CHIP_GAP: 3,
  /** Height of a row of value chips. */
  CHIP_ROW: 18,
  /** Vertical distance between stacked rows of value chips. */
  CHIP_PITCH: 22,
  /** From a dot's centre to the left of its first row of chips. */
  CHIP_OFFSET: 14,
  /** Least room kept between chips and a line, or other chips. */
  CHIP_CLEAR: 6,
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
}

/** One deploy target a live dot is on, drawn as a row of value chips. */
export interface ChipRowLayout {
  key: string;
  /** The dot's key: the release or build id, or the column's version when never released. */
  dot: string;
  /** Top left of the row. */
  x: number;
  y: number;
  width: number;
  /** One per dimension value, by dimension name. */
  chips: TargetValue[];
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
  chipRows: ChipRowLayout[];
  gaps: GapLayout[];
  stubs: StubLayout[];
  /** Shaded areas behind versions sharing a shading key value, drawn first. */
  shading: ShadeArea[];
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
  PAGE_DASH,
  PAGE_CHAR,
  PAGE_PAD,
  PAGE_DROP,
  PAGE_ROOM,
  PAGE_GAP,
  STUB_LABEL_GAP,
  CHIP_CHAR,
  CHIP_PAD,
  CHIP_GAP,
  CHIP_ROW,
  CHIP_PITCH,
  CHIP_OFFSET,
  CHIP_CLEAR,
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

export function layoutReleaseTree(tree: ReleaseTreeDetailResponseModel, { expanded, minBaseline = 0 }: LayoutOptions = {}): TreeLayout {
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
  const labelRoom = labelReach('x'.repeat(LINE_LABEL_MAX)).up;
  let baselineY: number = Math.max(MIN_BASELINE, minBaseline);
  for (const { lines, stub } of drawn) {
    for (const line of lines) {
      const rise = FIRST_BUILD + ((line.builds ?? []).length - 1) * STEP + LABEL_GAP + labelRoom;
      baselineY = Math.max(baselineY, Math.ceil(PAD + rise));
    }
    if (stub) baselineY = Math.max(baselineY, Math.ceil(PAD + FIRST_BUILD + STUB_LABEL_GAP + labelReach(stub.text).up));
  }

  const columnLayouts: ColumnLayout[] = [];
  const lineLayouts: LineLayout[] = [];
  const gaps: GapLayout[] = [];
  const stubs: StubLayout[] = [];
  const chips = new ChipPlacer();
  let newer: PagingLayout | undefined;
  if (tree.newer_releases > 0) {
    newer = { x1: PAD, x2: PAD + PAGE_DASH, text: '← newer releases', label: { x: PAD, y: 0 }, before: tree.newer_before };
  }
  let left: number = newer ? newer.x2 : PAD;
  let right: number = PAD;
  columns.forEach((column, i) => {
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
      chips.avoidLine({ path, label });
    }

    // Chips go where nothing drawn so far is: the lines and labels of this
    // column and the ones to its left. The next column starts clear of them.
    for (const line of columnLines) {
      chips.avoidLine(line);
    }
    const rightmostLine = cx + span / 2;
    if (columnLayout.live) {
      // Rows stack upwards from just above the baseline, right of every line
      // rising from the dot, so they stay clear of the caption below it.
      const x = (lanes > 0 ? rightmostLine : cx) + CHIP_OFFSET;
      chips.place(column.release?.id ?? column.version, columnLayout.liveOn, x, baselineY - CHIP_CLEAR - CHIP_ROW);
    }
    for (const line of columnLines) {
      for (const b of line.builds) {
        if (b.live) chips.place(b.id, b.liveOn, b.x + CHIP_OFFSET, b.y - CHIP_ROW / 2);
      }
    }

    left += Math.max(MIN_COLUMN, span + 2 * AXIS_HALF + COLUMN_GAP);
    left = Math.max(left, chips.right + COLUMN_GAP);
  });

  let older: TreeLayout['older'];
  let end = Math.max(left, right, chips.right + PAD);
  if (tree.older_releases > 0 && tree.older_before) {
    const count = tree.older_releases;
    const x1 = left - COLUMN_GAP;
    const text = `${count} older ${count === 1 ? 'release' : 'releases'} →`;
    // Right-aligned under the end of the baseline, clear of the newer control.
    const x2 = Math.max(x1 + PAGE_DASH, (newer ? newer.label.x + pageWidth(newer.text) + PAGE_GAP : PAD) + pageWidth(text));
    older = { x1, x2, text, label: { x: x2, y: 0 }, count, before: tree.older_before };
    end = Math.max(end, older.x2);
  }
  const width = Math.ceil(end + PAD);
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
    chipRows: chips.rows,
    gaps,
    stubs,
    shading,
    baselineStart: newer ? newer.x2 : PAD,
    baselineEnd: older ? older.x1 : width - PAD,
    newer,
    older,
  };
}

interface Rect {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

/**
 * Places rows of value chips beside live dots, each where it touches no line,
 * no line label and no other row: a row starts beside its dot and moves right
 * past whatever is in its way.
 */
class ChipPlacer {
  readonly rows: ChipRowLayout[] = [];
  /** The right edge of the rightmost row so far. */
  right = 0;
  private segments: [Point, Point][] = [];
  private placed: Rect[] = [];

  avoidLine(line: { path: Point[]; label: { text: string; x: number; y: number } }): void {
    for (let i = 1; i < line.path.length; i++) this.segments.push([line.path[i - 1], line.path[i]]);
    // The label's two long edges, rotated about its bottom left.
    const length = line.label.text.length * LABEL_CHAR;
    const pivot = { x: line.label.x, y: line.label.y + LABEL_LINE };
    const along = { x: length * COS, y: -length * SIN };
    const up = { x: -LABEL_LINE * SIN, y: -LABEL_LINE * COS };
    const top = { x: pivot.x + up.x, y: pivot.y + up.y };
    this.segments.push([pivot, { x: pivot.x + along.x, y: pivot.y + along.y }]);
    this.segments.push([top, { x: top.x + along.x, y: top.y + along.y }]);
  }

  /**
   * One row per target, the first with its top at y, the rest stacked above it.
   * A dot's rows share one left edge: they move right together until none of
   * them touches anything.
   */
  place(dot: string, targets: Record<string, string>[], x: number, y: number): void {
    const rows = sortedTargets(targets).map((values, i) => ({
      values,
      top: y - i * CHIP_PITCH,
      width:
        values.reduce((sum, { value }) => sum + value.length * CHIP_CHAR + CHIP_PAD, 0) + Math.max(values.length - 1, 0) * CHIP_GAP,
    }));
    let left = x;
    for (let settled = false; !settled; ) {
      settled = true;
      for (const row of rows) {
        const clear = this.clearX(left, row.top, row.width);
        if (clear > left) {
          left = clear;
          settled = false;
        }
      }
    }
    rows.forEach(({ values, top, width }, i) => {
      this.placed.push({ left, top, right: left + width, bottom: top + CHIP_ROW });
      this.right = Math.max(this.right, left + width);
      this.rows.push({ key: `${dot}/${i}`, dot, x: left, y: top, width, chips: values });
    });
  }

  /** The first x at or right of x where a row of width at top touches nothing. */
  private clearX(x: number, top: number, width: number): number {
    const bottom = top + CHIP_ROW;
    for (let moved = true; moved; ) {
      moved = false;
      const box = { left: x - CHIP_CLEAR, top: top - CHIP_CLEAR, right: x + width + CHIP_CLEAR, bottom: bottom + CHIP_CLEAR };
      for (const [a, b] of this.segments) {
        const reach = segmentReach(a, b, box.top, box.bottom);
        if (reach && reach.min <= box.right && reach.max >= box.left) {
          x = reach.max + CHIP_CLEAR + 1;
          moved = true;
          break;
        }
      }
      if (moved) continue;
      for (const r of this.placed) {
        if (r.left < box.right && box.left < r.right && r.top < box.bottom && box.top < r.bottom) {
          x = r.right + CHIP_CLEAR + 1;
          moved = true;
          break;
        }
      }
    }
    return x;
  }
}

/** The x range of the part of segment a-b between top and bottom, if any. */
function segmentReach(a: Point, b: Point, top: number, bottom: number): { min: number; max: number } | undefined {
  const lo = Math.max(Math.min(a.y, b.y), top);
  const hi = Math.min(Math.max(a.y, b.y), bottom);
  if (lo > hi) return undefined;
  if (a.y === b.y) return { min: Math.min(a.x, b.x), max: Math.max(a.x, b.x) };
  const xAt = (y: number) => a.x + ((b.x - a.x) * (y - a.y)) / (b.y - a.y);
  const x1 = xAt(lo);
  const x2 = xAt(hi);
  return { min: Math.min(x1, x2), max: Math.max(x1, x2) };
}
