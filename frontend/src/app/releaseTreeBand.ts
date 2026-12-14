/**
 * The deploy target band along the top of the release tree.
 *
 * Each version live on a deploy target (a release dot or a pre-release build)
 * gets one box in a band above the lines: a row of value chips per target it
 * is live on, drawn the way the rest of the UI draws a deploy target. A faded
 * accent line joins the box to its dot, straight down from the box and then
 * into the dot at 45 degrees, or straight down only when the box is right
 * over it.
 *
 * Boxes sit over where their links want to run down: over the dot, or beside
 * it when a pre-release line rises from or runs above the dot, so the link
 * does not run along the line (the layout decides; see LiveDot.linkX). Taken
 * left to right, a box that would overlap the one before it moves right,
 * unless the clash is small and the one before can slide left by as much
 * without touching the box before that: then that one slides, so this box
 * keeps its intended line rather than getting a tiny jog.
 *
 * The band has one height, room for MAX_ROWS rows, so the chart does not
 * change height with the number of targets: a version live on more than that
 * shows the first MAX_ROWS - 1 and a "+K more" row; its box's description
 * names every target.
 */

import type { Point } from './releaseTreeLayout';
import { sortedTargets, targetName, type TargetValue } from './releaseTreeTargets';

export const BAND_GEOMETRY = {
  /** From the top of the chart to the top of the band, under the chart's title. */
  TOP: 38,
  /** Most rows of chips a box shows. */
  MAX_ROWS: 3,
  /** Height of a row of value chips. */
  ROW: 18,
  /** Space between the rows of a box. */
  ROW_GAP: 3,
  /** A box's padding and border, on each side. */
  BOX_PAD: 2,
  BOX_BORDER: 1,
  /** Corner radius of a box. */
  BOX_RADIUS: 6,
  /** Least space between neighbouring boxes. */
  GAP: 6,
  /** A clash smaller than this is resolved by sliding the box before left. */
  SOFT: 16,
  /** From the bottom of the band to the room kept for the line labels. */
  CLEAR: 12,
  /** Width of one character of a value chip (10.5px IBM Plex Mono). */
  CHIP_CHAR: 6.4,
  /** A value chip's horizontal padding, both sides together. */
  CHIP_PAD: 12,
  /** Space between the chips of one row. */
  CHIP_GAP: 3,
} as const;

const { TOP, MAX_ROWS, ROW, ROW_GAP, BOX_PAD, BOX_BORDER, GAP, SOFT, CLEAR, CHIP_CHAR, CHIP_PAD, CHIP_GAP } = BAND_GEOMETRY;

/** Height of a box of this many rows. */
function boxHeight(rows: number): number {
  return rows * ROW + Math.max(rows - 1, 0) * ROW_GAP + 2 * (BOX_PAD + BOX_BORDER);
}

/** From the top of the chart to the bottom of the band and the room under it. */
export const BAND_BOTTOM = TOP + boxHeight(MAX_ROWS) + CLEAR;

/** A version live on a deploy target, as drawn on the tree. */
export interface LiveDot {
  /** The release or build id, or the column's version when never released. */
  key: string;
  version: string;
  x: number;
  y: number;
  /**
   * Where the link runs down to the dot, and so where its box wants to be:
   * x, or beside it when a pre-release line is in the way. Defaults to x.
   */
  linkX?: number;
  liveOn: Record<string, string>[];
}

/** One row of a box: a target's value chips, or how many more targets there are. */
export interface BoxRowLayout {
  key: string;
  /** One per dimension value, by dimension name; empty for the "+K more" row. */
  chips: TargetValue[];
  /** For the last row of a box with more targets than rows: how many are not shown. */
  more?: number;
}

export interface TargetBoxLayout {
  /** The dot's key. */
  dot: string;
  version: string;
  /** Top left of the box, its border included. */
  x: number;
  y: number;
  width: number;
  height: number;
  rows: BoxRowLayout[];
  /** Every target the version is live on, by name. */
  targets: string[];
  /** From the bottom centre of the box to the centre of its dot. */
  link: Point[];
}

/** Width of a chip of this text. */
function chipWidth(text: string): number {
  return text.length * CHIP_CHAR + CHIP_PAD;
}

/** Width of a row of chips of these texts. */
function rowWidth(texts: string[]): number {
  return texts.reduce((sum, text) => sum + chipWidth(text), 0) + Math.max(texts.length - 1, 0) * CHIP_GAP;
}

/** The boxes of the band for these live dots, at most one per dot; start is the leftmost x a box may take. */
export function layoutBand(dots: LiveDot[], start: number): TargetBoxLayout[] {
  const wanted = (dot: LiveDot) => dot.linkX ?? dot.x;
  const sorted = dots.filter((d) => d.liveOn.length > 0).sort((a, b) => wanted(a) - wanted(b) || a.y - b.y);
  const contents = sorted.map((dot) => {
    const targets = sortedTargets(dot.liveOn);
    const shown = targets.length > MAX_ROWS ? targets.slice(0, MAX_ROWS - 1) : targets;
    const rows: BoxRowLayout[] = shown.map((chips, i) => ({ key: `${i}`, chips }));
    if (shown.length < targets.length) rows.push({ key: 'more', chips: [], more: targets.length - shown.length });
    const inner = Math.max(...rows.map((r) => (r.more ? chipWidth(moreText(r.more)) : rowWidth(r.chips.map((c) => c.value)))));
    return { dot, rows, targets: targets.map(targetName), width: Math.ceil(inner) + 2 * (BOX_PAD + BOX_BORDER), height: boxHeight(rows.length) };
  });
  const lefts = placeBoxes(start, contents.map(({ dot, width }) => ({ centre: wanted(dot), width })));
  return contents.map(({ dot, rows, targets, width, height }, i) => {
    const x = lefts[i];
    const from = { x: x + width / 2, y: TOP + height };
    const end = { x: dot.x, y: dot.y };
    const run = Math.abs(end.x - from.x);
    const link = run < 0.5 ? [{ x: end.x, y: from.y }, end] : [from, { x: from.x, y: Math.max(from.y, end.y - run) }, end];
    return { dot: dot.key, version: dot.version, x: run < 0.5 ? end.x - width / 2 : x, y: TOP, width, height, rows, targets, link };
  });
}

/** The text of the chip standing for the targets a box does not show. */
export function moreText(more: number): string {
  return `+${more} more`;
}

/**
 * The left edge of each box, for boxes in order of their dots from left to
 * right: centred on its dot where that leaves GAP to the box before it, and
 * never left of start.
 */
export function placeBoxes(start: number, boxes: { centre: number; width: number }[]): number[] {
  const lefts: number[] = [];
  boxes.forEach(({ centre, width }, i) => {
    let left = Math.max(start, centre - width / 2);
    if (i > 0) {
      const prevRight = lefts[i - 1] + boxes[i - 1].width;
      const need = prevRight + GAP - left;
      if (need > 0) {
        const floor = i > 1 ? lefts[i - 2] + boxes[i - 2].width + GAP : start;
        if (need < SOFT && lefts[i - 1] - need >= floor) lefts[i - 1] -= need;
        else left = prevRight + GAP;
      }
    }
    lefts.push(left);
  });
  return lefts;
}
