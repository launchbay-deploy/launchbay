import { useEffect, useState } from 'react';
import { authenticationApi, publicAuthenticationApi, setTokenProvider } from '../api/config';
import { ResponseError } from '../generated/src/runtime';
import { localTokenStorage, TokenSession } from './tokenSession';
import type { AuthUser } from './AuthContext';

/**
 * Whether the API turned the session down, as opposed to not answering: only
 * that should end it.
 */
function isRefusal(error: unknown): boolean {
  return error instanceof ResponseError && (error.response.status === 401 || error.response.status === 403);
}

/** The one launchbay session, whichever sign-in method started it. */
export const tokenSession = new TokenSession({
  storage: localTokenStorage('launchbay.auth'),
  refresh: (refreshToken) =>
    publicAuthenticationApi.refreshToken({ refreshTokenRequestModel: { refresh_token: refreshToken } }),
  isRefusal,
});

setTokenProvider(() => tokenSession.getToken());

/**
 * Tracks the session and who it belongs to. Also ends a stored session the
 * API no longer accepts, rather than surfacing it as an error, so a stale
 * entry just leads to signing in again.
 */
export function useSessionUser(): { user?: AuthUser; isLoading: boolean } {
  const [signedIn, setSignedIn] = useState(tokenSession.isSignedIn);
  const [user, setUser] = useState<AuthUser | undefined>();

  useEffect(() => tokenSession.subscribe(setSignedIn), []);

  useEffect(() => {
    if (!signedIn) {
      setUser(undefined);
      return;
    }

    let cancelled = false;
    authenticationApi
      .getMe()
      .then((me) => {
        if (!cancelled) setUser({ name: me.name || me.username, email: me.username });
      })
      .catch((error) => {
        if (!cancelled && isRefusal(error)) tokenSession.signOut();
      });
    return () => {
      cancelled = true;
    };
  }, [signedIn]);

  // Derived rather than set in the effect: the render between signing in and
  // the effect running must already count as loading, or the app would treat
  // it as signed out and start another sign-in.
  return { user, isLoading: signedIn && user === undefined };
}
