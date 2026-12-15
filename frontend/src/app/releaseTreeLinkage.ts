/**
 * The line from a pre-release build to the release version it became: the
 * one other version sharing its value for the application's Linkage Key
 * (backend/CONTEXT.md). The backend works out which build became which
 * release; this only routes the line.
 */

import type { ColumnLayout, LineLayout, Point } from './releaseTreeLayout';

export const LINK_GEOMETRY = {
  /**
   * From the baseline down to the lane the line runs along, clear above the
   * version captions; also how far beside the release dot it turns up into
   * it at 45 degrees.
   */
  DROP: 12,
} as const;

/** A drawn line from a build to the release version it became. */
export interface LinkageLink {
  key: string;
  /** The pre-release version. */
  build: string;
  /** The release version it became. */
  release: string;
  /** The build's pre-release line name, which lights the line up with it. */
  lineName: string;
  path: Point[];
}

/**
 * The route from a build's dot to its release's dot on the baseline. Every
 * way into a release dot from above is taken by pre-release lines and deploy
 * target links, so it comes in from under the baseline: down at 45 degrees
 * towards the release, along a lane just under the baseline, and up at 45
 * degrees into the dot. A build so high that the drop would pass the release
 * turns straight down once it is beside it.
 */
export function linkageRoute(build: Point, release: Point, baselineY: number): Point[] {
  const { DROP } = LINK_GEOMETRY;
  const laneY = baselineY + DROP;
  const dir = release.x < build.x ? -1 : 1;
  const entryX = release.x - dir * DROP;
  const natural = build.x + dir * (laneY - build.y);
  // Past the turn up into the dot, or already beside it: turn down there.
  const dropX = dir * (natural - entryX) > 0 ? (dir * (entryX - build.x) > 0 ? entryX : build.x) : natural;
  const points = [
    build,
    { x: dropX, y: build.y + Math.abs(dropX - build.x) },
    { x: dropX, y: laneY },
    { x: entryX, y: laneY },
    release,
  ];
  return points.filter((p, i) => i === 0 || p.x !== points[i - 1].x || p.y !== points[i - 1].y);
}

/**
 * The lines from each build on the page to the release version it became,
 * when that release is on the page too: as a column's release or one of its
 * metadata variants, whose dot is the column's.
 */
export function linkageLinks(columns: ColumnLayout[], lines: LineLayout[], baselineY: number): LinkageLink[] {
  const releaseAt = new Map<string, ColumnLayout>();
  for (const column of columns) {
    if (!column.released) continue;
    for (const version of [column.version, ...column.metadataVariants]) releaseAt.set(version, column);
  }
  return lines.flatMap((line) =>
    line.builds.flatMap((build) => {
      const column = build.became === undefined ? undefined : releaseAt.get(build.became);
      if (!column || build.became === undefined) return [];
      return [
        {
          key: `${build.id}→${build.became}`,
          build: build.version,
          release: build.became,
          lineName: line.name,
          path: linkageRoute({ x: build.x, y: build.y }, { x: column.x, y: baselineY }, baselineY),
        },
      ];
    }),
  );
}
