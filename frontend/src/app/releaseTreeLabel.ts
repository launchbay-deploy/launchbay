/**
 * A pre-release line's label on the release tree: the full version of its
 * newest build, clipped in the middle when it is long. Every label then fits
 * the same headroom above the lines, so the chart keeps one height from page
 * to page, and a long branch name cannot widen the tree. The full version
 * stays in the label's tooltip and in the selected version panel.
 */

/** The most characters a line label shows, the ellipsis included. */
export const LINE_LABEL_MAX = 30;

/** The most characters kept from the end, so the start keeps most of the room. */
const TAIL_MAX = 10;
/** Kept from the end when the version does not end in a build number. */
const TAIL_PLAIN = 7;

/**
 * The label for a version: as it is when it fits, otherwise its start (the
 * release core and the start of the line name), an ellipsis, and its end (the
 * build number: the trailing numeric identifiers).
 */
export function clipLineLabel(version: string): string {
  if (version.length <= LINE_LABEL_MAX) return version;
  const number = /\.(\d+(?:\.\d+)*)$/.exec(version)?.[1];
  const tail = (number ?? version.slice(-TAIL_PLAIN)).slice(-TAIL_MAX);
  return `${version.slice(0, LINE_LABEL_MAX - 1 - tail.length)}…${tail}`;
}
