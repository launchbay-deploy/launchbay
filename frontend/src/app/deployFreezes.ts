import type { DeployFreezeListResponseModel } from '../generated/src/models';

/**
 * Deploy freezes: while one exists, the server refuses every deploy to the
 * deploy targets it covers, forced or not. See "Deploy Freeze" in
 * backend/CONTEXT.md.
 *
 * Which targets a freeze covers is worked out here, unlike what deployment
 * requirements refuse: it is a plain match on dimension values, and with open
 * dimensions the targets covered cannot be listed by the server.
 */

/** The little of a deploy freeze that says what it covers and why. */
export type DeployFreeze = Pick<DeployFreezeListResponseModel, 'id' | 'dimensions' | 'reason' | 'created_by'>;

/**
 * The oldest freeze covering a target, which is the one the server's refusal
 * names, or undefined when none does. Values within a dimension are
 * alternatives, every dimension named must match, and a target without a
 * dimension the freeze names is not covered. Mirrors MatchesDeployTarget in
 * backend/internal/logic/deploy_target_match.go.
 */
export function freezeOf(
  freezes: DeployFreeze[] | null | undefined,
  target: Record<string, string>,
): DeployFreeze | undefined {
  return (freezes ?? []).find((freeze) =>
    Object.entries(freeze.dimensions).every(
      ([dimension, values]) => target[dimension] !== undefined && (values ?? []).includes(target[dimension]),
    ),
  );
}

/** Why a frozen target takes no deploy, for whoever hovers it. */
export function freezeTitle(freeze: DeployFreeze): string {
  return `Frozen by ${freeze.created_by}: ${freeze.reason}. Nothing can deploy here, forced or not, until the freeze is lifted in Settings.`;
}
