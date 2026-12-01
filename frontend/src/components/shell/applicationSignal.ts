import type { DeploymentItemResponseModel } from '../../generated/src/models';

/** What the sidebar can say about an application from its current deploys. */
export type ApplicationSignal = 'ok' | 'failed';

/** Names a deploy target so two deploys to the same one share a key. */
function targetKey(dimensions: Record<string, string> | undefined): string {
  return JSON.stringify(Object.entries(dimensions ?? {}).sort(([a], [b]) => a.localeCompare(b)));
}

/**
 * An application's signal: failed when the newest deploy to any of its targets
 * failed, ok when every target's newest deploy succeeded, undefined when it has
 * never been deployed.
 *
 * This reads the deploy list rather than the current-version index, because
 * that index is only written when a deploy succeeds: the status it carries is
 * always "success", so a failure would never show. A failed deploy leaves the
 * target on its previous version and is only visible in the deploy history.
 *
 * Deploys to an invalid combination are left out. A deploy keeps the
 * dimensions it ran with, so an application whose dimension group has changed
 * carries deploys to targets the group no longer permits. Nothing can deploy
 * to one again and nothing can supersede what is there, so a failure on one
 * would paint the application red for good. An application with nothing but
 * invalid combinations says nothing, the same as one that never deployed.
 */
export function signalFor(
  deploys: DeploymentItemResponseModel[],
  invalidCombinations?: Array<Record<string, string>> | null,
): ApplicationSignal | undefined {
  const invalidKeys = new Set((invalidCombinations ?? []).map(targetKey));

  const newestPerTarget = new Map<string, DeploymentItemResponseModel>();
  for (const deploy of deploys) {
    const key = targetKey(deploy.dimensions);
    if (invalidKeys.has(key)) continue;
    const held = newestPerTarget.get(key);
    if (!held || deploy.created_at > held.created_at) newestPerTarget.set(key, deploy);
  }

  if (newestPerTarget.size === 0) return undefined;

  for (const deploy of newestPerTarget.values()) {
    if (deploy.status === 'failure') return 'failed';
  }
  return 'ok';
}
