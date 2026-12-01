import type { DimensionConfig } from '../generated/src/models';
import { targetKey } from './deployTargets';
import { dimensionTypeOf } from './dimensionTypes';

/**
 * Which deploys the dialog creates for targets with a rotating dimension (see
 * "Rotating Dimension" in the backend glossary).
 *
 * The dialog's grid shows each such target once, without its slot, so it can
 * be picked whatever its slots are doing. The slot is chosen beside the grid,
 * for every chosen target at once:
 *
 * - the next one, which leaves the dimension out for Launchbay to pick;
 * - a given one, named exactly as for a fixed dimension;
 * - every one, one deploy each, as the dialog already creates several at once.
 *   Nothing rotates.
 */

export type RotationChoice = { kind: 'next' } | { kind: 'value'; value: string } | { kind: 'all' };

/** The group's rotating dimension, if it has one. */
export function rotatingDimensionOf(config: DimensionConfig | undefined): string | undefined {
  if (!config) return undefined;
  return Object.keys(config.dimensions ?? {}).find((dimension) => dimensionTypeOf(config, dimension) === 'rotating');
}

/** The valid combinations as the dialog's grid shows them. */
export interface CollapsedCombinations {
  /** Each target once, without its slot, in the order first seen. */
  combinations: Record<string, string>[];
  /** For each, at the same position, the open dimensions that apply to it. */
  openDimensions: (string[] | null)[] | null | undefined;
  /** The slots of each target that rotates, by its key, in declared order. */
  slots: Map<string, string[]>;
}

/**
 * The valid combinations with the rotating dimension taken out of each, and
 * the targets that differ only on it listed once.
 */
export function collapseRotating(
  combinations: Record<string, string>[],
  openDimensions: (string[] | null)[] | null | undefined,
  dimension: string | undefined,
): CollapsedCombinations {
  if (dimension === undefined) return { combinations, openDimensions, slots: new Map() };

  const out: Record<string, string>[] = [];
  const open: (string[] | null)[] = [];
  const slots = new Map<string, string[]>();
  const seen = new Set<string>();
  combinations.forEach((combination, i) => {
    const { [dimension]: slot, ...rest } = combination;
    const key = targetKey(rest);
    if (!seen.has(key)) {
      seen.add(key);
      out.push(rest);
      open.push(openDimensions?.[i] ?? null);
    }
    if (slot !== undefined) slots.set(key, [...(slots.get(key) ?? []), slot]);
  });
  return { combinations: out, openDimensions: open, slots };
}

/** The slots every chosen target that rotates has, in declared order. */
export function offeredValues(chosen: Record<string, string>[], slots: Map<string, string[]>): string[] {
  const rotating = chosen.map((target) => slots.get(targetKey(target))).filter((s): s is string[] => !!s);
  if (rotating.length === 0) return [];
  return rotating[0].filter((slot) => rotating.every((s) => s.includes(slot)));
}

/**
 * The deploy targets for the chosen ones, by the choice. A target that does
 * not rotate is left as it is. Targets are matched to their slots without
 * their open values, which are kept.
 */
export function rotationTargets(
  chosen: Record<string, string>[],
  dimension: string | undefined,
  slots: Map<string, string[]>,
  choice: RotationChoice,
  openDimensionNames: Set<string> = new Set(),
): Record<string, string>[] {
  if (dimension === undefined) return chosen;
  return chosen.flatMap((target) => {
    const own = slots.get(targetKey(withoutDimensions(target, openDimensionNames)));
    if (!own) return [target];
    switch (choice.kind) {
      case 'next':
        return [target];
      case 'value':
        return [{ ...target, [dimension]: choice.value }];
      case 'all':
        return own.map((slot) => ({ ...target, [dimension]: slot }));
    }
  });
}

/** A target from a link, split into the target the grid shows and its slot. */
export function splitRotating(
  target: Record<string, string>,
  dimension: string | undefined,
  slots: Map<string, string[]>,
): { target: Record<string, string>; slot?: string } {
  if (dimension === undefined || target[dimension] === undefined) return { target };
  const { [dimension]: slot, ...rest } = target;
  return slots.has(targetKey(rest)) ? { target: rest, slot } : { target };
}

/** The slot preflight filled in for a target that left it out, if it did. */
export function pickedValue(
  requested: Record<string, string>,
  picked: Record<string, string> | undefined,
  dimension: string | undefined,
): string | undefined {
  if (dimension === undefined || requested[dimension] !== undefined) return undefined;
  return picked?.[dimension];
}

/** What preflight said about one target it checked. */
export interface Preflighted {
  picked?: Record<string, string>;
  refusal?: string;
}

/** One target leaving its slot to Launchbay, and what preflight picked or why it could not. */
export interface NextValuePick {
  target: string;
  slot?: string;
  refusal?: string;
}

/**
 * For each target that rotates and leaves its slot out, the slot preflight
 * picked, or why it could not. preflighted is undefined while no preflight
 * answer describes these targets.
 */
export function nextValuePicks(
  targets: Record<string, string>[],
  dimension: string,
  slots: Map<string, string[]>,
  preflighted: Map<string, Preflighted> | undefined,
  openDimensionNames: Set<string> = new Set(),
): NextValuePick[] {
  return targets
    .filter(
      (target) =>
        target[dimension] === undefined && slots.has(targetKey(withoutDimensions(target, openDimensionNames))),
    )
    .map((target) => {
      const checked = preflighted?.get(targetKey(target));
      return { target: targetKey(target), slot: pickedValue(target, checked?.picked, dimension), refusal: checked?.refusal };
    });
}

/** How many deploys carry each value of a dimension, in the order first seen. */
export function tallyTargets(targets: Record<string, string>[], dimension: string): { value: string; count: number }[] {
  const counts = new Map<string, number>();
  for (const target of targets) {
    const value = target[dimension];
    if (value !== undefined) counts.set(value, (counts.get(value) ?? 0) + 1);
  }
  return [...counts].map(([value, count]) => ({ value, count }));
}

function withoutDimensions(target: Record<string, string>, dimensions: Set<string>): Record<string, string> {
  if (dimensions.size === 0) return target;
  return Object.fromEntries(Object.entries(target).filter(([d]) => !dimensions.has(d)));
}
