/**
 * The deploy targets a version on the release tree is live on, as the tree,
 * its dot descriptions and the selected-version panel all list them.
 *
 * A target's values are read in order of dimension name, the order every
 * other list of a deploy target's value chips uses (the deploys table, the
 * live deploy panel, rollouts, upgrades), so a target reads the same here as
 * there. The targets themselves are sorted by their values read that way.
 */

/** One dimension value of a deploy target. */
export interface TargetValue {
  dimension: string;
  value: string;
}

/** Each target's values by dimension name, the targets sorted by those values. */
export function sortedTargets(targets: Record<string, string>[]): TargetValue[][] {
  return targets
    .map((target) =>
      Object.entries(target)
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([dimension, value]) => ({ dimension, value })),
    )
    .sort((a, b) => targetName(a).localeCompare(targetName(b)));
}

/** A target's values joined into one name, such as `prod eu`. */
export function targetName(values: TargetValue[]): string {
  return values.map(({ value }) => value).join(' ');
}
