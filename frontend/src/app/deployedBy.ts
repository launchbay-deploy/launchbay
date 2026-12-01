import type { DeployListResponseModel } from '../generated/src/models';

type Starter = Pick<DeployListResponseModel, 'created_by' | 'connected_app'>;

/**
 * "via Claude" for a deploy a user started through a connected app, or null
 * for one started in the UI, the API or with an API key.
 */
export function viaConnectedApp(deploy: Starter): string | null {
  return deploy.connected_app ? `via ${deploy.connected_app.name}` : null;
}

/**
 * Who started a deploy, as the deploy lists show it: the username and
 * the connected app they went through, if any.
 *
 * A deploy with no user was made with an API key. The API records which user
 * started a deploy but not which key, so that is as specific as it can
 * honestly be.
 */
export function deployedBy(deploy: Starter): string {
  if (!deploy.created_by) return 'API key';
  const name = deploy.created_by.username;
  const via = viaConnectedApp(deploy);
  return via ? `${name} ${via}` : name;
}
