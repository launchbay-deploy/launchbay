// Pure pieces of the consent route, where the API's /oauth/authorize sends the
// browser so the signed-in user can approve or deny a connected app. Kept apart
// from React and the API client so they can be tested on their own.

/** The SPA route the API sends the browser to. Must match the API's ConsentPath. */
export const CONSENT_PATH = '/oauth/consent';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

interface RouteLocation {
  pathname: string;
  search: string;
}

/** Whether the location is the consent route, with or without a trailing slash. */
export function isConsentRoute(location: Pick<RouteLocation, 'pathname'>): boolean {
  return location.pathname.replace(/\/+$/, '') === CONSENT_PATH;
}

/**
 * The authorization request the consent route is for, from its ?request=
 * parameter. Undefined when it is missing or is not an ID the API could have
 * issued.
 */
export function parseAuthorizationRequestId(search: string): string | undefined {
  const id = new URLSearchParams(search).get('request')?.trim();
  return id && UUID.test(id) ? id.toLowerCase() : undefined;
}

export type ConsentRouteDecision =
  /** Run the installation's sign-in, which comes back to this same URL. */
  | { kind: 'sign-in' }
  | { kind: 'consent'; authorizationRequestId: string }
  /** No request to decide on; nothing to sign in for. */
  | { kind: 'error'; message: string };

/**
 * What the consent route shows, or undefined when the location is not the
 * consent route at all. A malformed link is an error whether or not anyone is
 * signed in, so a bad link does not send people through sign-in first.
 */
export function decideConsentRoute(location: RouteLocation, isAuthenticated: boolean): ConsentRouteDecision | undefined {
  if (!isConsentRoute(location)) return undefined;
  const authorizationRequestId = parseAuthorizationRequestId(location.search);
  if (!authorizationRequestId) {
    return {
      kind: 'error',
      message: 'This link does not name a request to connect an app. Start connecting again from the app.',
    };
  }
  if (!isAuthenticated) return { kind: 'sign-in' };
  return { kind: 'consent', authorizationRequestId };
}

/**
 * Where to come back to after signing in when the person starts sign-in by
 * hand (after signing out, or after a failed attempt). The consent route keeps
 * its request, so connecting an app carries on; anywhere else goes home, as it
 * always has.
 */
export function signInReturnPath(location: RouteLocation): string {
  if (isConsentRoute(location) && parseAuthorizationRequestId(location.search)) {
    return location.pathname + location.search;
  }
  return '/';
}

/** The scopes the consent screen offers, in the order it shows them. */
export type ConsentScope = 'read' | 'deploy' | 'configure';

/** Which of the scopes the person can tick are ticked; read is always granted. */
export type TickedScopes = Record<Exclude<ConsentScope, 'read'>, boolean>;

/**
 * The scopes to approve with. read is always granted, so it is always sent;
 * the others only when the person ticked them.
 */
export function scopesToApprove(ticked: TickedScopes): ConsentScope[] {
  const scopes: ConsentScope[] = ['read'];
  if (ticked.deploy) scopes.push('deploy');
  if (ticked.configure) scopes.push('configure');
  return scopes;
}

/** Why the API would not show or decide a request, in words for the person. */
export function describeConsentFailure(status: number, body: unknown): string {
  const detail =
    typeof body === 'object' && body !== null && typeof (body as { detail?: unknown }).detail === 'string'
      ? (body as { detail: string }).detail
      : undefined;

  if (status === 404) {
    if (detail?.includes('MCP is not enabled')) {
      return 'Connecting apps is not enabled on this installation.';
    }
    return 'This request has expired, has already been approved or denied, or does not exist. Start connecting again from the app.';
  }
  if (status === 401 || status === 403) {
    return 'Your session has ended. Reload the page to sign in again.';
  }
  return detail ?? `Something went wrong (HTTP ${status}). Try again, or start connecting again from the app.`;
}
