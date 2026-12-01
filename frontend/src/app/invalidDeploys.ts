import type { InvalidDeploysResponseModel } from '../generated/src/models';
import { plural } from './reassignPreview';

/**
 * How the Settings tab talks about an application's deploys to invalid
 * combinations: deploy targets its dimension group no longer permits. The
 * section exists only while there are some, so it never reads as a chore that
 * is always outstanding.
 */

/** Whether there is anything to clean out. */
export function hasInvalidDeploys(result: InvalidDeploysResponseModel | null): boolean {
  return (result?.invalid_deploy_count ?? 0) > 0;
}

/** "3 deploys are to 2 deploy targets this application's dimension group no longer permits:" */
export function invalidDeploysHeadline(result: InvalidDeploysResponseModel): string {
  const count = result.invalid_deploy_count;
  const targets = result.invalid_combinations.length;
  const targetPhrase = targets === 1 ? 'a deploy target' : plural(targets, 'deploy target');
  return `${plural(count, 'deploy')} ${count === 1 ? 'is' : 'are'} to ${targetPhrase} this application’s dimension group no longer permits:`;
}
