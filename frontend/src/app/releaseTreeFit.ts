/**
 * Fitting the release tree to the width of its card, so the default view
 * fills it and never scrolls sideways.
 *
 * The tree asks the endpoint for a window of more release versions than the
 * card could hold (releasesToRequest), and spreads what is kept over the
 * card's width when it lays it out (LayoutOptions.targetWidth). When they do not fit,
 * the oldest of them are left out here, in the frontend, and counted with the
 * older releases: "N older releases →" then pages to before=<the oldest
 * release version kept>, so the ones left out come next. That is the same
 * page boundary the backend draws, so every column still belongs to exactly
 * one page:
 *
 * - a base release that was never released goes with the release version
 *   below it, the one the next page starts from, so it is left out with that
 *   release version and kept with it;
 * - the start, at the oldest end, goes as soon as anything is left out;
 * - a pinned column (outside the window but holding a live version) always
 *   stays, its collapsed gap growing by the release versions left out in
 *   front of it;
 * - the width measured is the whole layout's, deploy target boxes included,
 *   so a box pushed right past the last column counts too;
 * - the newest release version of the window always stays, even when the
 *   card cannot fit it: then, and only then, the card scrolls.
 */

import type { ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { layoutReleaseTree, TREE_GEOMETRY, type LayoutOptions } from './releaseTreeLayout';

/** The window the endpoint gives when not asked for another, and the most it gives. */
const DEFAULT_RELEASES = 6;
const MAX_RELEASES = 30;
/** Release versions asked for beyond what the narrowest columns could fit. */
const RELEASES_MARGIN = 3;
/** Windows are asked for in steps of this many, so resizing seldom reloads. */
const RELEASES_STEP = 4;

/**
 * How many release versions to ask the endpoint for to fill a card this wide:
 * as many as columns of the narrowest width could fit, a few more, rounded up
 * to a step; at least the default six and at most the endpoint's thirty.
 * fitReleaseTree then leaves out what does not fit.
 */
export function releasesToRequest(cardWidth: number): number {
  const { PAD, MIN_COLUMN } = TREE_GEOMETRY;
  const fits = Math.max(0, Math.floor((cardWidth - 2 * PAD) / MIN_COLUMN));
  const step = Math.ceil((fits + RELEASES_MARGIN) / RELEASES_STEP) * RELEASES_STEP;
  return Math.min(MAX_RELEASES, Math.max(DEFAULT_RELEASES, step));
}

/**
 * The window to ask for now that the card is this wide, having asked for
 * current: more when the card has grown past current's step, otherwise
 * current, so narrowing or resizing within a step does not reload the tree.
 */
export function releasesFor(current: number, cardWidth: number): number {
  return Math.max(current, releasesToRequest(cardWidth));
}

export function fitReleaseTree(
  tree: ReleaseTreeDetailResponseModel,
  availableWidth: number,
  options: LayoutOptions = {},
): ReleaseTreeDetailResponseModel {
  const columns = tree.columns ?? [];
  // The window's release versions, newest first, by index.
  const released = columns.flatMap((c, i) => (!c.pinned && c.released ? [i] : []));
  for (let keep = released.length; keep >= 1; keep--) {
    const candidate = keep === released.length ? tree : leaveOut(tree, released[keep - 1], released.length - keep);
    if (keep === 1 || layoutReleaseTree(candidate, options).width <= availableWidth) return candidate;
  }
  return tree;
}

/**
 * The tree with the window cut after the column at last, count release
 * versions left out of it.
 */
function leaveOut(tree: ReleaseTreeDetailResponseModel, last: number, count: number): ReleaseTreeDetailResponseModel {
  const columns = tree.columns ?? [];
  let widened = false;
  const kept = columns.flatMap((c, i) => {
    if (i <= last) return [c];
    if (!c.pinned) return [];
    if (widened) return [c];
    widened = true;
    return [{ ...c, hidden_releases: c.hidden_releases + count }];
  });
  return { ...tree, columns: kept, older_releases: tree.older_releases + count, older_before: columns[last].version };
}
