import type { DeploymentRefusal, TargetRequirementsCheck } from '../generated/src/models';
import { targetKey } from './deployTargets';
import { isBlocked, type Cell, type MatrixModel } from './matrixModel';

/**
 * Deploy targets a version's deployment requirements refuse, which the deploy
 * dialog shows as blocked.
 *
 * The API judges every target (see the deployment-requirements-check
 * endpoint) exactly as creating a deploy would; nothing here re-implements a
 * requirement. This only decides what to ask about and carries the answer to
 * the grid.
 */

/**
 * The deploy targets to ask about for the grid's cells. A cell whose rotating
 * slot is chosen beside the grid is asked about once per slot, since a
 * deployment rule may name a slot; an invalid combination is not a target.
 */
export function checkTargets(model: MatrixModel): Record<string, string>[] {
  return [...model.cells.values()].flatMap((cell) => targetsOf(cell));
}

function targetsOf(cell: Cell): Record<string, string>[] {
  if (cell.state === 'invalid') return [];
  if (cell.slots) return cell.slots.values.map((value) => ({ ...cell.target, [cell.slots!.dimension]: value }));
  return [cell.target];
}

/**
 * The API's answer, by the key of the grid cell it is about, keeping only
 * blocked cells. A cell with slots is blocked only when every slot is
 * refused: otherwise Launchbay may still pick one the version can go to, and
 * preflight says which.
 */
export function refusalsByCell(model: MatrixModel, checks: TargetRequirementsCheck[]): Map<string, DeploymentRefusal[]> {
  const answers = new Map(checks.map((check) => [targetKey(check.targets), check.refusals]));
  const out = new Map<string, DeploymentRefusal[]>();
  for (const [key, cell] of model.cells) {
    const targets = targetsOf(cell);
    const refusals = targets.map((target) => answers.get(targetKey(target)) ?? []);
    if (targets.length === 0 || refusals.some((r) => r.length === 0)) continue;
    const byMessage = new Map(refusals.flat().map((r) => [r.message, r]));
    out.set(key, [...byMessage.values()]);
  }
  return out;
}

/**
 * The grid with each blocked cell carrying its refusals. `forcible` when the
 * application allows forced deploys, so a blocked target can still be chosen
 * for one.
 */
export function withRefusals(
  model: MatrixModel,
  refusals: Map<string, DeploymentRefusal[]>,
  { forcible = false }: { forcible?: boolean } = {},
): MatrixModel {
  if (refusals.size === 0) return model;
  const cells = new Map(model.cells);
  for (const [key, refused] of refusals) {
    const cell = cells.get(key);
    if (cell) cells.set(key, { ...cell, refusals: refused, forcible });
  }
  return { ...model, cells };
}

/** The deployment rules that refuse, each once, in order. An unnamed one is named by its position. */
export function refusedRules(refusals: DeploymentRefusal[]): string[] {
  const names = refusals.map((r) => r.deployment_rule || `Deployment rule ${r.deployment_rule_position}`);
  return [...new Set(names)];
}

/**
 * Every blocked target and why, in grid order: what the dialog lists so the
 * reasons can be read without hovering, and so a target dropped from a
 * prefilled selection says why it went.
 */
export function blockedTargets(model: MatrixModel): { target: Record<string, string>; messages: string[] }[] {
  return [...model.cells.values()]
    .filter(isBlocked)
    .map((cell) => ({ target: cell.target, messages: cell.refusals!.map((r) => r.message) }));
}
