import type { DeployListResponseModel, OpenValueListResponseModel } from '../generated/src/models';
import { isLive } from '../components/UI/StatusBadge';
import { targetKey } from './deployTargets';
import { DIMENSION_VALUE_FORMAT, isDimensionValue } from './dimensionTypes';

/**
 * Deploy targets that carry open values (see "Open Dimension" and "Open Value"
 * in the backend glossary).
 *
 * The valid combinations list only fixed values, each with the open dimensions
 * that apply to it: a combination such as dev, where branch applies, is the
 * fixed part of as many deploy targets as there are branches. The grid shows
 * that fixed part as one summary rather than a row per branch, and the deploy
 * dialog asks for the branch once the fixed part is picked.
 */

/** What an open value must look like, as the API words it: the form of every dimension value. */
export const OPEN_VALUE_FORMAT = DIMENSION_VALUE_FORMAT;

/** Why a typed value cannot be an open value, or undefined when it can. */
export function openValueProblem(value: string): string | undefined {
  const trimmed = value.trim();
  if (trimmed === '') return 'Give a value.';
  if (!isDimensionValue(trimmed)) {
    return `An open value is ${OPEN_VALUE_FORMAT}.`;
  }
  return undefined;
}

/**
 * Why a value cannot be deployed to on an open dimension of this application,
 * or undefined when it can: one it already has passes whatever its form, since
 * values a dimension had before it was made open keep theirs.
 */
export function openValueProblemFor(
  value: string,
  dimension: string,
  openValues: OpenValueListResponseModel[],
): string | undefined {
  const trimmed = value.trim();
  if (openValues.some((v) => v.dimension === dimension && v.value === trimmed)) return undefined;
  return openValueProblem(value);
}

/** The open dimensions that apply to each combination taking any, by its key. */
export type OpenDimensionsByTarget = Map<string, string[]>;

/**
 * The open dimensions per combination, from the valid-combinations response,
 * which lists them at the same position as the combination they apply to.
 */
export function openDimensionsByTarget(
  combinations: Record<string, string>[],
  openDimensions: (string[] | null)[] | null | undefined,
): OpenDimensionsByTarget {
  const byTarget: OpenDimensionsByTarget = new Map();
  combinations.forEach((combination, i) => {
    const open = openDimensions?.[i] ?? [];
    if (open.length > 0) byTarget.set(targetKey(combination), open);
  });
  return byTarget;
}

/** Every open dimension any combination takes. */
export function allOpenDimensions(byTarget: OpenDimensionsByTarget): Set<string> {
  return new Set([...byTarget.values()].flat());
}

/** Every open dimension any of the chosen fixed parts takes, sorted. */
export function openDimensionsToFill(fixed: Record<string, string>[], byTarget: OpenDimensionsByTarget): string[] {
  const dimensions = new Set<string>();
  for (const target of fixed) {
    for (const dimension of byTarget.get(targetKey(target)) ?? []) dimensions.add(dimension);
  }
  return [...dimensions].sort();
}

/**
 * The deploy targets for the chosen fixed parts: each with the chosen value on
 * every open dimension it takes. One value per dimension for the whole deploy,
 * since a deploy to several targets of one branch is the case worth making
 * easy.
 */
export function completeTargets(
  fixed: Record<string, string>[],
  byTarget: OpenDimensionsByTarget,
  values: Record<string, string>,
): Record<string, string>[] {
  return fixed.map((target) => {
    const complete = { ...target };
    for (const dimension of byTarget.get(targetKey(target)) ?? []) {
      complete[dimension] = (values[dimension] ?? '').trim();
    }
    return complete;
  });
}

/**
 * A full deploy target, as a link names it, split into the fixed part the grid
 * picks and the values on its open dimensions.
 */
export function splitTarget(
  target: Record<string, string>,
  byTarget: OpenDimensionsByTarget,
): { fixed: Record<string, string>; values: Record<string, string> } {
  const allOpen = allOpenDimensions(byTarget);
  const fixed: Record<string, string> = {};
  const values: Record<string, string> = {};
  for (const [dimension, value] of Object.entries(target)) {
    if (allOpen.has(dimension)) values[dimension] = value;
    else fixed[dimension] = value;
  }
  return { fixed, values };
}

/** The active values of one open dimension, sorted. */
export function activeValues(values: OpenValueListResponseModel[], dimension: string): string[] {
  return values
    .filter((v) => v.dimension === dimension && v.status === 'active')
    .map((v) => v.value)
    .sort((a, b) => a.localeCompare(b));
}

/** What the grid says about one fixed part's open-valued targets. */
export interface OpenSummary {
  /** The open dimensions the fixed part takes. */
  dimensions: string[];
  /** How many deploy targets with active open values it has. */
  count: number;
  /** How many of them last failed. */
  failing: number;
  /** How many have a deploy in flight. */
  deploying: number;
  /** "7 branches", or "7 targets" when more than one open dimension applies. */
  label: string;
}

export interface SummariseOpenTargetsInput {
  openDimensions: OpenDimensionsByTarget;
  /** The application's open values; retired ones are left out. */
  openValues: OpenValueListResponseModel[];
  /** Recent deploys, the freshest word on what a target is doing. */
  deploys: DeployListResponseModel[];
}

/**
 * One summary per fixed part that takes open dimensions, by the fixed part's
 * key.
 *
 * The targets are those carrying only active open values: where each value has
 * something live, or its last deploy went. What one is doing comes from its
 * newest deploy among the recent ones, or failing that from its value's last
 * deploy.
 */
export function summariseOpenTargets({
  openDimensions,
  openValues,
  deploys,
}: SummariseOpenTargetsInput): Map<string, OpenSummary> {
  const allOpen = allOpenDimensions(openDimensions);
  const active = new Set(
    openValues.filter((v) => v.status === 'active').map((v) => `${v.dimension}=${v.value}`),
  );

  // The fixed part a target belongs to, when every open value on it is
  // active and it carries exactly the open dimensions its fixed part takes.
  const fixedKeyOf = (target: Record<string, string>): string | undefined => {
    const fixed: Record<string, string> = {};
    const carried: string[] = [];
    for (const [dimension, value] of Object.entries(target)) {
      if (!allOpen.has(dimension)) fixed[dimension] = value;
      else if (active.has(`${dimension}=${value}`)) carried.push(dimension);
      else return undefined;
    }
    const key = targetKey(fixed);
    const takes = openDimensions.get(key);
    if (!takes || takes.length !== carried.length || !takes.every((d) => carried.includes(d))) return undefined;
    return key;
  };

  // Each target, with its status where one is known.
  const status = new Map<string, string | undefined>();
  const fixedOf = new Map<string, string>();
  const record = (target: Record<string, string>, known?: string) => {
    const fixed = fixedKeyOf(target);
    if (!fixed) return;
    const key = targetKey(target);
    fixedOf.set(key, fixed);
    if (!status.has(key) || (known && status.get(key) === undefined)) status.set(key, known);
  };

  // Newest first wins, so the recent deploys go in newest first.
  const newestFirst = [...deploys].sort((a, b) => new Date(b.started).getTime() - new Date(a.started).getTime());
  for (const deploy of newestFirst) record(deploy.targets ?? {}, deploy.status);
  for (const value of openValues) {
    if (value.status !== 'active') continue;
    if (value.last_deploy) record(value.last_deploy.targets, value.last_deploy.status);
    for (const current of value.current_versions ?? []) record(current.targets);
  }

  const summaries = new Map<string, OpenSummary>();
  for (const [key, dimensions] of openDimensions) summaries.set(key, emptyOpenSummary(dimensions));
  for (const [target, fixed] of fixedOf) {
    const summary = summaries.get(fixed)!;
    summary.count += 1;
    const known = status.get(target);
    if (known === 'failure') summary.failing += 1;
    else if (known && isLive(known)) summary.deploying += 1;
  }
  for (const summary of summaries.values()) summary.label = openSummaryLabel(summary.dimensions, summary.count);
  return summaries;
}

/** The summary of a fixed part none of whose open-valued targets is known yet. */
export function emptyOpenSummary(dimensions: string[]): OpenSummary {
  return { dimensions, count: 0, failing: 0, deploying: 0, label: openSummaryLabel(dimensions, 0) };
}

function openSummaryLabel(dimensions: string[], count: number): string {
  const noun = dimensions.length === 1 ? dimensions[0] : 'target';
  return `${count} ${count === 1 ? noun : pluralNoun(noun)}`;
}

/** A dimension name in the plural, as English writes most of them. */
function pluralNoun(noun: string): string {
  if (/(s|x|z|ch|sh)$/.test(noun)) return `${noun}es`;
  if (/[^aeiou]y$/.test(noun)) return `${noun.slice(0, -1)}ies`;
  return `${noun}s`;
}

/**
 * Available upgrades without the targets that carry open values. A preview
 * running last week's build is behind by design, and listing every branch
 * there would turn "what is waiting to go out" into a list of previews, with
 * "deploy to all" redeploying each of them.
 */
export function withoutOpenValuedUpgrades<T extends { dimension_combinations?: Record<string, string>[] | null }>(
  upgrades: T[],
  byTarget: OpenDimensionsByTarget,
): T[] {
  if (byTarget.size === 0) return upgrades;
  const allOpen = allOpenDimensions(byTarget);
  const fixedOnly = (target: Record<string, string>) => Object.keys(target).every((d) => !allOpen.has(d));
  return upgrades
    .map((upgrade) => ({ ...upgrade, dimension_combinations: (upgrade.dimension_combinations ?? []).filter(fixedOnly) }))
    .filter((upgrade) => upgrade.dimension_combinations.length > 0);
}

/**
 * How many deploy targets have something live, of how many there are, over
 * the targets that are a valid combination of their own. A fixed part taking
 * open dimensions is not a target, and its open-valued targets are counted by
 * its summary instead.
 */
export function fixedTargetCounts(
  combinations: Record<string, string>[],
  byTarget: OpenDimensionsByTarget,
  current: { dimensions: Record<string, string> }[],
): { live: number; valid: number } {
  const targets = new Set(combinations.map(targetKey).filter((key) => !byTarget.has(key)));
  return {
    live: current.filter((cv) => targets.has(targetKey(cv.dimensions))).length,
    valid: targets.size,
  };
}
