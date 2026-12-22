import { isLive } from '../components/UI/StatusBadge';
import { freezeOf, freezeTitle, type DeployFreeze } from './deployFreezes';

/**
 * Deploy targets, and which of them are busy.
 *
 * A target is one value on every dimension. Two deploys to the same target at
 * once would race each other, so every control that can start one - the
 * upgrades panel, the matrix, the deploys table, the deploy form - has to agree
 * about which targets already have one in flight. They agree by asking here.
 */

/** A deploy target as a key that can be compared and used in a map. */
export function targetKey(target: Record<string, string>): string {
  return Object.entries(target)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([dimension, value]) => `${dimension}=${value}`)
    .join(',');
}

/**
 * The targets with a deploy that has not finished.
 *
 * "Not finished" includes cancelling: a deploy being cancelled is still working
 * through the step it is on, and starting another one would race it. It stops
 * including a target the moment its deploy reaches any terminal state, whether
 * that was success, failure or cancellation - a failed deploy is exactly when
 * someone wants to try again.
 */
export function busyTargets(deploys: DeployLike[]): Set<string> {
  const busy = new Set<string>();
  for (const deploy of deploys) {
    if (isLive(deploy.status)) busy.add(targetKey(deploy.targets ?? {}));
  }
  return busy;
}

/**
 * The little of a deploy this needs. Narrow on purpose, so a caller holding
 * something that is not a full deploy - the application's list of what it is
 * executing, say - can answer the question without being cast into shape.
 */
export interface DeployLike {
  targets?: Record<string, string>;
  status: string;
}

/**
 * What is in flight, as a key that changes whenever a deploy starts, moves on
 * or finishes. An answer worked out against what was in flight, such as
 * preflight refusing to pick a slot while a sibling deploys, is only good
 * while this stays the same.
 */
export function liveDeploysKey(deploys: (DeployLike & { id: string })[]): string {
  return deploys
    .filter((deploy) => isLive(deploy.status))
    .map((deploy) => `${deploy.id}:${deploy.status}`)
    .sort()
    .join(',');
}

export function isTargetBusy(busy: Set<string>, target: Record<string, string>): boolean {
  return busy.has(targetKey(target));
}

/**
 * The deploy targets a rollout has locked, by key, with the rollout that has
 * each: the rollout has yet to deploy to them, or is deploying to them now,
 * and until it has finished with them, or has been stopped or ended, the
 * server refuses every other deploy to them. As the API
 * reports them on the application; nothing here works a lock out.
 */
export function lockedTargets(application: {
  locked_targets?: { targets: Record<string, string>; rollout_id: string }[] | null;
}): Map<string, string> {
  const locked = new Map<string, string>();
  for (const target of application.locked_targets ?? []) locked.set(targetKey(target.targets), target.rollout_id);
  return locked;
}

/**
 * What the application itself says holds its deploy targets, apart from the
 * deploys under way: the targets rollouts have locked, and its deploy freezes.
 */
export interface ApplicationHolds {
  locked: Map<string, string>;
  freezes: DeployFreeze[];
}

export const NO_HOLDS: ApplicationHolds = { locked: new Map(), freezes: [] };

export function applicationHolds(
  application: Parameters<typeof lockedTargets>[0] & { deploy_freezes?: DeployFreeze[] | null },
): ApplicationHolds {
  return { locked: lockedTargets(application), freezes: application.deploy_freezes ?? [] };
}

/**
 * Why a deploy target cannot take a deploy right now: one is already under
 * way on it, a deploy freeze covers it, or a rollout has it locked. Undefined
 * when it can.
 */
export type TargetHold =
  | { kind: 'deploying' }
  | { kind: 'frozen'; freeze: DeployFreeze }
  | { kind: 'rollout'; rolloutId: string };

/**
 * What holds a target, if anything. A deploy under way is said first: it is
 * the thing actually happening there. A freeze is said before a lock, which
 * comes free by itself and leaves the target frozen.
 */
export function targetHold(
  busy: Set<string>,
  holds: ApplicationHolds,
  target: Record<string, string>,
): TargetHold | undefined {
  const key = targetKey(target);
  if (busy.has(key)) return { kind: 'deploying' };
  const freeze = freezeOf(holds.freezes, target);
  if (freeze) return { kind: 'frozen', freeze };
  const rolloutId = holds.locked.get(key);
  return rolloutId === undefined ? undefined : { kind: 'rollout', rolloutId };
}

/** What a held target says where a deploy would otherwise be offered. */
export function holdLabel(hold: TargetHold): string {
  switch (hold.kind) {
    case 'deploying':
      return 'Deploying…';
    case 'frozen':
      return 'Frozen';
    case 'rollout':
      return 'In rollout';
  }
}

/** Why a held target offers no deploy, for whoever hovers it. */
export function holdTitle(hold: TargetHold): string {
  switch (hold.kind) {
    case 'deploying':
      return 'This target already has a deploy running';
    case 'frozen':
      return freezeTitle(hold.freeze);
    case 'rollout':
      return 'A rollout has yet to deploy to this target. Nothing else can until it has, or the rollout is stopped.';
  }
}

/**
 * Targets in the order the dimension group declares them.
 *
 * The declared order is the order a rollout is meant to go in - dev before
 * staging before prod - and it is the order the matrix reads in. A list of
 * targets from anywhere else, such as the upgrades the API works out from what
 * is live, arrives in no particular order, so anything that lists targets or
 * deploys to several of them puts them through here first.
 *
 * A target that is not among the declared ones, an open-valued one say, has no
 * declared place: those go last, in the order they came.
 */
export function inDeclaredOrder<T>(
  items: T[],
  targetOf: (item: T) => Record<string, string>,
  declared: Record<string, string>[],
): T[] {
  const place = new Map<string, number>();
  declared.forEach((target, index) => {
    const key = targetKey(target);
    if (!place.has(key)) place.set(key, index);
  });
  const placeOf = (item: T) => place.get(targetKey(targetOf(item))) ?? declared.length;
  // Array.prototype.sort is stable, so ties keep the order they came in.
  return [...items].sort((a, b) => placeOf(a) - placeOf(b));
}
