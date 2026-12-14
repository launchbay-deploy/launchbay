/**
 * Shading on the release tree: a softly tinted area behind the versions that
 * share a value for the application's Shading Key, such as a hash of its
 * database migrations, so it shows where a downgrade would cross a migration.
 *
 * An area is made of rectangles:
 *   - a release rectangle around a release dot with a value, reaching down
 *     past its caption so the area can be labelled underneath;
 *   - a run rectangle around each run of neighbouring builds on one line
 *     with the same value. A run that starts at the line's oldest build and
 *     has its release's value reaches down into the release rectangle, so the
 *     line and its release read as one area; a run with another value stays a
 *     patch of its own above, which is how an area splits a column;
 *   - a bridge between the release rectangles of neighbouring columns with
 *     the same value, so they join into one continuous band. Columns either
 *     side of a collapsed gap are not neighbours and are not joined.
 * Touching rectangles of one value make up one area. A version without a
 * value is in no rectangle, and is left unshaded.
 *
 * Each area is labelled `<key> <value>` once, at its bottom left: under the
 * caption of its leftmost release, or for an area of pre-release builds
 * alone, just below its lowest leftmost run.
 */

import type { ColumnLayout, LineLayout } from './releaseTreeLayout';

export const SHADE_GEOMETRY = {
  /** Half the width of a run rectangle, centred on its line. */
  RUN_HALF: 24,
  /** How far a run rectangle reaches above and below its builds. */
  RUN_PAD: 18,
  /** Least half width of a release rectangle, so it covers the caption. */
  RELEASE_HALF: 66,
  /** From the baseline up to the top of a release rectangle. */
  RELEASE_UP: 22,
  /** From the baseline down to the bottom of a release rectangle. */
  RELEASE_DOWN: 80,
  /** From the baseline down to the top of a label under a release. */
  RELEASE_LABEL: 58,
  /** From the left of the anchoring rectangle to its label. */
  LABEL_INSET: 10,
  /** Room a run rectangle grows by below for its label. */
  RUN_LABEL: 16,
  /** Line height of an area label. */
  LABEL_LINE: 14,
  /** Corner radius of a rectangle. */
  RADIUS: 10,
} as const;

/**
 * How many tints there are. They are very light, low-saturation and never the
 * accent colour, with a light and a dark variant each (--color-shade-N and
 * --color-shade-ink-N in index.css).
 */
export const SHADE_TINTS = 4;

export interface ShadeRect {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

export interface ShadeArea {
  /** Unique within the tree. */
  key: string;
  /** The shading key value the versions in it share. */
  value: string;
  /** Which tint, from 0: by the order values first appear, newest first. */
  tint: number;
  /** Drawn in order: release rectangles and bridges first, runs over them. */
  rects: ShadeRect[];
  /** Top left of the label. */
  label: { text: string; x: number; y: number };
  /** The label sits under a release, rather than beside builds. */
  underRelease: boolean;
}

const { RUN_HALF, RUN_PAD, RELEASE_HALF, RELEASE_UP, RELEASE_DOWN, RELEASE_LABEL, LABEL_INSET, RUN_LABEL } = SHADE_GEOMETRY;

interface Piece {
  rect: ShadeRect;
  value: string;
  kind: 'release' | 'bridge' | 'run';
  /** A run that starts at its line's oldest build, with bare line below it. */
  fromOldest?: boolean;
}

/**
 * The shaded areas of a laid-out tree. columns and lines are as the layout
 * placed them, each version with its shade (its shading key value, if any);
 * joined[i] says whether columns[i] continues the baseline from
 * columns[i - 1], with no collapsed gap between them.
 */
export function shadeAreas(
  shadingKey: string | undefined,
  columns: ColumnLayout[],
  lines: LineLayout[],
  joined: boolean[],
  baselineY: number,
): ShadeArea[] {
  if (!shadingKey) return [];

  const pieces: Piece[] = [];
  const releaseOf: (Piece | undefined)[] = columns.map((column) => {
    if (!column.released || column.shade === undefined) return undefined;
    const columnLines = lines.filter((l) => l.baseVersion === column.version);
    const reach = Math.max(0, ...columnLines.map((l) => Math.abs((l.builds[0]?.x ?? column.x) - column.x)));
    const half = Math.max(RELEASE_HALF, reach + RUN_HALF);
    const piece: Piece = {
      rect: { left: column.x - half, right: column.x + half, top: baselineY - RELEASE_UP, bottom: baselineY + RELEASE_DOWN },
      value: column.shade,
      kind: 'release',
    };
    pieces.push(piece);
    return piece;
  });

  columns.forEach((_, i) => {
    const before = releaseOf[i - 1];
    const here = releaseOf[i];
    if (i === 0 || !joined[i] || !before || !here || before.value !== here.value) return;
    pieces.push({ rect: { ...before.rect, left: before.rect.right - 1, right: here.rect.left + 1 }, value: here.value, kind: 'bridge' });
  });

  for (const line of lines) {
    const release = releaseOf[columns.findIndex((c) => c.version === line.baseVersion)];
    let start = 0;
    while (start < line.builds.length) {
      const value = line.builds[start].shade;
      let end = start;
      while (end + 1 < line.builds.length && line.builds[end + 1].shade === value) end++;
      if (value !== undefined) {
        // Builds are oldest first, lowest on the line.
        // Where the line's value changes, runs meet halfway between builds.
        const lowest = line.builds[start];
        const highest = line.builds[end];
        const below = line.builds[start - 1];
        const above = line.builds[end + 1];
        const intoRelease = start === 0 && release?.value === value;
        pieces.push({
          rect: {
            left: lowest.x - RUN_HALF,
            right: lowest.x + RUN_HALF,
            top: above ? (highest.y + above.y) / 2 : highest.y - RUN_PAD,
            bottom: intoRelease ? baselineY - RELEASE_UP + 1 : below ? (lowest.y + below.y) / 2 : lowest.y + RUN_PAD,
          },
          value,
          kind: 'run',
          fromOldest: start === 0,
        });
      }
      start = end + 1;
    }
  }

  // Touching pieces of one value are one area.
  const parent = pieces.map((_, i) => i);
  const find = (i: number): number => (parent[i] === i ? i : (parent[i] = find(parent[i])));
  pieces.forEach((a, i) =>
    pieces.forEach((b, j) => {
      if (j > i && a.value === b.value && touch(a.rect, b.rect)) parent[find(j)] = find(i);
    }),
  );

  const tints = new Map<string, number>();
  for (const value of firstAppearance(pieces)) tints.set(value, tints.size % SHADE_TINTS);

  const groups = new Map<number, Piece[]>();
  pieces.forEach((piece, i) => {
    const root = find(i);
    groups.set(root, [...(groups.get(root) ?? []), piece]);
  });

  const areas: ShadeArea[] = [...groups.values()].map((group) => {
    group.sort((a, b) => order(a) - order(b));
    const value = group[0].value;
    const rects = group.map((p) => ({ ...p.rect }));
    const releases = group.filter((p) => p.kind === 'release').sort((a, b) => a.rect.left - b.rect.left);
    let label: ShadeArea['label'];
    if (releases.length > 0) {
      label = { text: `${shadingKey} ${value}`, x: releases[0].rect.left + LABEL_INSET, y: baselineY + RELEASE_LABEL };
    } else {
      // The leftmost run with bare line below it grows down to hold the
      // label. An area whose runs all have builds below them, on another
      // value, is labelled beside its leftmost run instead.
      const runs = group.map((p, i) => ({ p, rect: rects[i] }));
      const leftmost = (a: (typeof runs)[number], b: (typeof runs)[number]) => (b.rect.left < a.rect.left ? b : a);
      const open = runs.filter(({ p }) => p.fromOldest);
      if (open.length > 0) {
        const anchor = open.reduce(leftmost).rect;
        label = { text: `${shadingKey} ${value}`, x: anchor.left + 4, y: anchor.bottom };
        anchor.bottom += RUN_LABEL;
      } else {
        const anchor = runs.reduce(leftmost).rect;
        label = { text: `${shadingKey} ${value}`, x: anchor.right + 4, y: (anchor.top + anchor.bottom) / 2 - SHADE_GEOMETRY.LABEL_LINE / 2 };
      }
    }
    return {
      key: `${value}@${Math.round(rects[0].left)},${Math.round(rects[0].top)}`,
      value,
      tint: tints.get(value) ?? 0,
      rects,
      label,
      underRelease: releases.length > 0,
    };
  });

  // Areas with a release first, so patches of builds sit on top of them.
  return areas.sort((a, b) => Number(b.underRelease) - Number(a.underRelease) || a.rects[0].left - b.rects[0].left);
}

function order(p: Piece): number {
  return p.kind === 'run' ? 1 : 0;
}

/** Values in the order they first appear, left to right. */
function firstAppearance(pieces: Piece[]): string[] {
  const sorted = [...pieces].sort((a, b) => a.rect.left - b.rect.left);
  return [...new Set(sorted.map((p) => p.value))];
}

function touch(a: ShadeRect, b: ShadeRect): boolean {
  return a.left <= b.right && b.left <= a.right && a.top <= b.bottom && b.top <= a.bottom;
}

/** The room a tree needs below its baseline for its shading. */
export function shadeRoom(areas: ShadeArea[]): number {
  return areas.some((a) => a.underRelease) ? RELEASE_DOWN + 8 : 0;
}
