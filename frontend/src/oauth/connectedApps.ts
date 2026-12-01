// Pure pieces of the "Connected apps" section on the settings page. Kept apart
// from React and the API client so they can be tested on their own.

import type { InstallationResponseModel } from '../generated/src/models';

/** How the settings page words a grant's scopes. */
const SCOPE_LABELS: Record<string, string> = {
  read: 'Read',
  deploy: 'Deploy',
  configure: 'Configure',
};

/** What the configure scope lets an app change, in words for the person. */
export const CONFIGURE_COVERS = 'applications, their deployment rules and target variables, dimension groups, step sequences and step types';

/** The order scopes are shown in: read first, then anything wider. */
const SCOPE_ORDER = ['read', 'deploy', 'configure'];

/** A scope as the settings page shows it, and whether it allows more than read. */
export interface ScopeTag {
  label: string;
  widensRead: boolean;
}

/**
 * A grant's scopes as tags, in a stable order. Unknown scopes are shown as
 * they are rather than dropped, so a newer API never hides what an app can do.
 */
export function scopeTags(scopes: readonly string[] | null | undefined): ScopeTag[] {
  const unique = [...new Set(scopes ?? [])];
  const rank = (scope: string) => {
    const i = SCOPE_ORDER.indexOf(scope);
    return i === -1 ? SCOPE_ORDER.length : i;
  };
  return unique
    .sort((a, b) => rank(a) - rank(b) || a.localeCompare(b))
    .map((scope) => ({ label: SCOPE_LABELS[scope] ?? scope, widensRead: scope !== 'read' }));
}

/** One line on what a grant lets its app do. */
export function describeAccess(scopes: readonly string[] | null | undefined): string {
  const granted = scopes ?? [];
  const can = ['look at applications and deploys'];
  if (granted.includes('deploy')) can.push('start or cancel deploys');
  if (granted.includes('configure')) can.push(`change ${CONFIGURE_COVERS}`);
  const last = can.pop();
  return can.length === 0 ? `Can ${last}` : `Can ${can.join(', ')}, and ${last}`;
}

/**
 * Whether the section is shown at all. Without an MCP server there is nothing
 * to connect, so there are no apps to manage.
 */
export function connectedAppsShown(installation: InstallationResponseModel): boolean {
  return installation.mcp_url !== null;
}

export type ConnectedAppsLoadResult = { kind: 'error'; message: string };

/**
 * Failures that read the same whichever call hit them: the session ended, or
 * the API could not be reached.
 */
function sharedLoadFailure(status: number | undefined): ConnectedAppsLoadResult | undefined {
  if (status === 401 || status === 403) {
    return { kind: 'error', message: 'Your session has ended. Reload the page to sign in again.' };
  }
  if (status === undefined) {
    return { kind: 'error', message: 'Could not reach the LaunchBay API. Check your connection and try again.' };
  }
  return undefined;
}

/**
 * What a failed load of the caller's grants means for the section. Every
 * failure is shown rather than hidden, including a 404, because hiding the
 * section would take away the way to revoke an app.
 */
export function connectedAppsLoadFailure(status: number | undefined): ConnectedAppsLoadResult {
  return sharedLoadFailure(status) ?? { kind: 'error', message: `Could not load your connected apps (HTTP ${status}).` };
}

/**
 * What a failed load of the installation means for the section: it cannot
 * tell whether there is an MCP server, so it says so rather than hiding.
 */
export function installationLoadFailure(status: number | undefined): ConnectedAppsLoadResult {
  return (
    sharedLoadFailure(status) ?? {
      kind: 'error',
      message: `Could not check whether this installation has an MCP server (HTTP ${status}).`,
    }
  );
}

/** Why revoking failed, in words for the person. */
export function describeRevokeFailure(status: number | undefined, appName: string): string {
  if (status === 404) {
    return `${appName} was already disconnected. Reload to see your current connected apps.`;
  }
  if (status === 401 || status === 403) {
    return 'Your session has ended. Reload the page to sign in again.';
  }
  if (status === undefined) {
    return 'Could not reach the LaunchBay API. Check your connection and try again.';
  }
  return `Could not revoke ${appName} (HTTP ${status}). Try again.`;
}
