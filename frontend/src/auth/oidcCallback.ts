// Pure pieces of the OIDC sign-in flow, kept apart from React and the OIDC
// client so they can be tested on their own.

/**
 * Whether the page was loaded by the identity provider redirecting back after
 * sign-in. The redirect URI is the origin, so the callback always lands on
 * "/"; other callbacks with a code and state, such as the GitHub App
 * installation's, land elsewhere and must be left alone.
 */
export function isSignInCallback(location: { pathname: string; search: string }): boolean {
  if (location.pathname !== '/') return false;
  const params = new URLSearchParams(location.search);
  return params.has('state') && (params.has('code') || params.has('error'));
}

export interface SignInFailure {
  /**
   * not-invited: the provider knows the person but launchbay does not, which
   * sending them back to the provider will not change.
   */
  kind: 'not-invited' | 'failed';
  message: string;
  /** The email the person signed in to the identity provider with, when known. */
  email?: string;
}

/** Turns the API's refusal of an ID token into what to tell the person. */
export function describeExchangeFailure(status: number, body: unknown): SignInFailure {
  const detail =
    typeof body === 'object' && body !== null && typeof (body as { detail?: unknown }).detail === 'string'
      ? (body as { detail: string }).detail
      : undefined;

  if (status === 403) {
    return { kind: 'not-invited', message: detail ?? 'You have not been invited to this installation.' };
  }
  return { kind: 'failed', message: detail ?? `Sign-in failed (HTTP ${status}).` };
}
