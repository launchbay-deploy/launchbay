/**
 * What is selected on the release tree.
 *
 * The selection lives in the URL as the selected version's full version
 * string (`&version=1.4.1-feat-c.4`), so a link opens the tree with it
 * selected. Nothing is selected when the URL names no version, or one the
 * tree as loaded does not draw.
 */

import type { ReleaseTreeDetailResponseModel } from '../generated/src/models';

interface SelectionBase {
  /** The full version, as the URL carries it. */
  version: string;
  /**
   * The key of the dot drawn for it: a build or release id, or the column's
   * version for a base release that was never released. A metadata variant
   * of a release version has no dot of its own and lights up its column's.
   */
  dot: string;
  /** The deploy targets it is live on, each as its dimension values. */
  liveOn: Record<string, string>[];
  /** Its value for the shading key; undefined when it has none. */
  shade?: string;
  /**
   * The other versions it shares its linkage key value with, when that is a
   * linkage conflict, newest first; empty when it is not.
   */
  conflicts: string[];
  /** Its info URL, by the info URL key; undefined when it has none. */
  infoUrl?: string;
}

/** A pre-release version, on its pre-release line. */
export interface PreReleaseSelection extends SelectionBase {
  kind: 'pre-release';
  id: string;
  createdAt: Date;
  /** The pre-release line's name; every line of that name lights up. */
  lineName: string;
  /**
   * The base release: the column the line branches from. Undefined when it
   * has none, nothing having been released before it: the line rises from
   * the start.
   */
  baseRelease?: string;
  /** The release version it will become. */
  becomes: string;
  /** The release version it became, by the linkage key; undefined when none. */
  became?: string;
}

/** A release version, or one differing from it only in build metadata. */
export interface ReleaseSelection extends SelectionBase {
  kind: 'release';
  id: string;
  createdAt: Date;
  /** The pre-release version it was built as, by the linkage key; undefined when none. */
  builtAs?: string;
}

/** A base release that was never released, with pre-release lines on it. */
export interface NeverReleasedSelection extends SelectionBase {
  kind: 'never-released';
}

export type TreeSelection = PreReleaseSelection | ReleaseSelection | NeverReleasedSelection;

export function resolveSelection(tree: ReleaseTreeDetailResponseModel, version: string | null): TreeSelection | undefined {
  if (!version) return undefined;
  for (const column of tree.columns ?? []) {
    if (!column.release) {
      if (column.version === version) return { kind: 'never-released', version, dot: column.version, liveOn: [], conflicts: [] };
    } else {
      const release = [column.release, ...(column.metadata_variants ?? [])].find((b) => b.version === version);
      if (release) {
        return {
          kind: 'release',
          version,
          id: release.id,
          createdAt: release.created_at,
          dot: column.release.id,
          liveOn: release.live_on ?? [],
          shade: release.shading_value || undefined,
          conflicts: release.linkage_conflicts ?? [],
          builtAs: release.built_as || undefined,
          infoUrl: release.info_url || undefined,
        };
      }
    }
    for (const line of column.lines ?? []) {
      const build = (line.builds ?? []).find((b) => b.version === version);
      if (build) {
        return {
          kind: 'pre-release',
          version,
          id: build.id,
          createdAt: build.created_at,
          dot: build.id,
          liveOn: build.live_on ?? [],
          shade: build.shading_value || undefined,
          lineName: line.name,
          baseRelease: column.start ? undefined : column.version,
          becomes: line.release_version,
          became: build.became || undefined,
          conflicts: build.linkage_conflicts ?? [],
          infoUrl: build.info_url || undefined,
        };
      }
    }
  }
  return undefined;
}

/**
 * Whether a pre-release line of this name lights up. The same branch often
 * reappears on another base release after a rebase, so every line of the
 * selected build's line name does, not only the one it is on.
 */
export function onSelectedLine(selection: TreeSelection | undefined, lineName: string): boolean {
  return selection?.kind === 'pre-release' && selection.lineName === lineName;
}

/** What the panel offers to select next, as chips. */
export interface SelectionChoices {
  title: string;
  versions: { version: string; selected: boolean }[];
}

/**
 * For a pre-release version, every build on the lines of its name, newest
 * first. For a release version, or a base release never released, the
 * release versions in view, newest first.
 */
export function selectionChoices(tree: ReleaseTreeDetailResponseModel, selection: TreeSelection): SelectionChoices {
  const choice = (version: string) => ({ version, selected: version === selection.version });
  const columns = tree.columns ?? [];
  if (selection.kind === 'pre-release') {
    const versions = columns.flatMap((column) =>
      (column.lines ?? [])
        .filter((line) => line.name === selection.lineName)
        .flatMap((line) => [...(line.builds ?? [])].reverse().map((b) => choice(b.version))),
    );
    return { title: `All builds on ${selection.lineName || 'this line'}`, versions };
  }
  return {
    title: 'Release versions',
    versions: columns.flatMap((column) => (column.release ? [choice(column.release.version)] : [])),
  };
}
