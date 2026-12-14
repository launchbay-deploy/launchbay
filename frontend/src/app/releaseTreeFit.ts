/**
 * Fitting the release tree to the width of its card, so the default view
 * never scrolls sideways.
 *
 * The endpoint returns a window of six release versions. When they do not fit,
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
import { layoutReleaseTree, type LayoutOptions } from './releaseTreeLayout';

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
