import type { DeploymentRefusal, DeployListResponseModel, ValidationError } from '../generated/src/models';
import { isForcible, type MatrixModel } from './matrixModel';
import { refusedRules } from './requirementRefusals';

/**
 * Forced deploys in the UI: what forcing the chosen targets would break, and
 * how a deploy that was forced is marked wherever deploys are listed.
 *
 * Whether a deploy is actually forced is the API's call (see Forced Deploy in
 * the backend glossary): the dialog sends the force with every deploy it
 * starts, and only those whose deployment requirements refused are marked.
 */

/** Every deployment rule a forced deploy to the chosen targets would break, each once. */
export function rulesToBreak(model: MatrixModel, selected: Set<string>): string[] {
  const refusals = [...selected].flatMap((key) => {
    const cell = model.cells.get(key);
    return cell && isForcible(cell) ? cell.refusals! : [];
  });
  return refusedRules(refusals);
}

/**
 * The deployment rules a deploy of the selection would be forced past: what
 * the grid marked blocked among the chosen targets, and what preflight found
 * on them, such as for a slot it picked. None at all when the application does
 * not allow forcing, so nothing offers a force there.
 */
export function rulesToForce({
  allowed,
  model,
  selected,
  preflightRefusals,
}: {
  allowed: boolean;
  model: MatrixModel;
  selected: Set<string>;
  preflightRefusals: DeploymentRefusal[];
}): string[] {
  if (!allowed) return [];
  return [...new Set([...rulesToBreak(model, selected), ...refusedRules(preflightRefusals)])];
}

/**
 * Whether preflight refused a target for its deployment requirements and
 * nothing else: a refusal a force sets aside, rather than a target that
 * cannot be deployed to at all.
 */
export function refusedOnlyByRequirements(errors: Pick<ValidationError, 'attribute' | 'error'>[]): boolean {
  return errors.length > 0 && errors.every((e) => e.attribute === 'deployment_requirements');
}

/** The marker a forced deploy carries, with who forced it, past which rules and why; null for any other. */
export function forcedMarker(deploy: Pick<DeployListResponseModel, 'forced'>): { label: string; title: string } | null {
  if (!deploy.forced) return null;
  const { forced_by, deployment_rules, reason } = deploy.forced;
  return { label: 'forced', title: `Forced by ${forced_by} past ${deployment_rules.join(', ')}: ${reason}` };
}
