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

export const TREE_GEOMETRY = {
  /** Horizontal distance between neighbouring pre-release lines of a column. */
  LANE: 44,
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
  MIN_COLUMN: 150,
  /** Gap between a column's outermost lines and the next column's caption. */
  COLUMN_GAP: 40,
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
} as const;

export interface Point {
  x: number;
  y: number;
}

export interface ColumnLayout {
  /** The release version, or for one never released the version it would have. */
  version: string;
  released: boolean;
  /** The release version's id; undefined when never released. */
  releaseId?: string;
  /** When the release version was created; undefined when never released. */
  releasedAt?: Date;
  /** Other release versions differing only in build metadata. */
  metadataVariants: string[];
  /** Centre of the release dot, on the baseline. */
  x: number;
}

export interface BuildLayout {
  id: string;
  version: string;
  createdAt: Date;
  x: number;
  y: number;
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
   * The label: the newest build's full version. x and y are the top left of
   * its unrotated box; it rotates by -LABEL_ANGLE about its bottom left.
   */
  label: { text: string; x: number; y: number };
}

export interface TreeLayout {
  width: number;
  height: number;
  baselineY: number;
  columns: ColumnLayout[];
  lines: LineLayout[];
}

const { LANE, STEP, FIRST_BUILD, FORK, PAD, AXIS_HALF, MIN_COLUMN, COLUMN_GAP, AXIS_ROOM, MIN_BASELINE, LABEL_ANGLE, LABEL_CHAR, LABEL_LINE } =
  TREE_GEOMETRY;

const SIN = Math.sin((LABEL_ANGLE * Math.PI) / 180);
const COS = Math.cos((LABEL_ANGLE * Math.PI) / 180);

/** How far a rotated label reaches up from, and right of, its bottom left. */
function labelReach(text: string): { up: number; right: number } {
  const length = text.length * LABEL_CHAR;
  return { up: length * SIN + LABEL_LINE * COS, right: length * COS + LABEL_LINE * SIN };
}

/** Distance from the bottom of a label's box to the line's newest build. */
const LABEL_GAP = 16;

export function layoutReleaseTree(tree: ReleaseTreeDetailResponseModel): TreeLayout {
  const columns = tree.columns ?? [];

  // The baseline sits low enough for the tallest line and its label to fit.
  let baselineY: number = MIN_BASELINE;
  for (const column of columns) {
    for (const line of column.lines ?? []) {
      const builds = line.builds ?? [];
      if (builds.length === 0) continue;
      const rise = FIRST_BUILD + (builds.length - 1) * STEP + LABEL_GAP + labelReach(builds[builds.length - 1].version).up;
      baselineY = Math.max(baselineY, Math.ceil(PAD + rise));
    }
  }

  const columnLayouts: ColumnLayout[] = [];
  const lineLayouts: LineLayout[] = [];
  let left: number = PAD;
  let right: number = PAD;
  for (const column of columns) {
    const lines = (column.lines ?? []).filter((line) => (line.builds ?? []).length > 0);
    const span = Math.max(lines.length - 1, 0) * LANE;
    const cx = left + AXIS_HALF + span / 2;
    columnLayouts.push({
      version: column.version,
      released: column.released,
      releaseId: column.release?.id,
      releasedAt: column.release?.created_at,
      metadataVariants: (column.metadata_variants ?? []).map((v) => v.version),
      x: cx,
    });

    lines.forEach((line, j) => {
      const builds = line.builds ?? [];
      const lx = cx + (j - (lines.length - 1) / 2) * LANE;
      const topY = baselineY - FIRST_BUILD - (builds.length - 1) * STEP;
      const end = { x: cx, y: baselineY };
      const path = lx === cx ? [{ x: lx, y: topY }, end] : [{ x: lx, y: topY }, { x: lx, y: baselineY - FORK }, end];
      const newest = builds[builds.length - 1].version;
      const label = { text: newest, x: lx - 4, y: topY - LABEL_GAP - LABEL_LINE };
      right = Math.max(right, label.x + labelReach(newest).right);
      lineLayouts.push({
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
        })),
        path,
        label,
      });
    });

    left += Math.max(MIN_COLUMN, span + 2 * AXIS_HALF + COLUMN_GAP);
  }

  return {
    width: Math.ceil(Math.max(left, right) + PAD),
    height: baselineY + AXIS_ROOM,
    baselineY,
    columns: columnLayouts,
    lines: lineLayouts,
  };
}
