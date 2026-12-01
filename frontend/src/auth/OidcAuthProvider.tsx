import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { OidcClient, UserManager, WebStorageStateStore, type UserManagerSettings } from 'oidc-client-ts';
import { AuthContext, type AuthContextValue } from './AuthContext';
import { publicAuthenticationApi } from '../api/config';
import { ResponseError } from '../generated/src/runtime';
import type { AuthConfigResponseModel, LoginResponseModel } from '../generated/src/models';
import { tokenSession, useSessionUser } from './session';
import { describeExchangeFailure, isSignInCallback, type SignInFailure } from './oidcCallback';

// Set when the person signs out, so the app does not send them straight back
// to the identity provider; cleared when they choose to sign in again.
const SIGNED_OUT_KEY = 'launchbay.signedOut';

function readSignedOut(): boolean {
  try {
    return sessionStorage.getItem(SIGNED_OUT_KEY) === '1';
  } catch {
    return false;
  }
}

function writeSignedOut(signedOut: boolean) {
  try {
    if (signedOut) sessionStorage.setItem(SIGNED_OUT_KEY, '1');
    else sessionStorage.removeItem(SIGNED_OUT_KEY);
  } catch {
    // Non-fatal: at worst the app redirects to the provider after sign-out.
  }
}

function returnToFrom(state: unknown): string {
  return (state as { returnTo?: string } | undefined)?.returnTo ?? '/';
}

/**
 * Sign-in through the installation's identity provider: authorization code
 * with PKCE, then the ID token is exchanged once for launchbay tokens. From
 * there on the session is the same as a password sign-in's.
 *
 * When the installation has a client secret (code_redemption "api", which
 * Google needs), the browser does not redeem the code itself: it hands the
 * code and its PKCE verifier to the API, which redeems them with the secret.
 */
export function OidcAuthProvider({
  config,
  children,
}: {
  config: AuthConfigResponseModel;
  children: React.ReactNode;
}) {
  const navigate = useNavigate();
  const { user, isLoading: sessionLoading } = useSessionUser();

  const redeemOnApi = config.code_redemption === 'api';

  const settings = useMemo<UserManagerSettings>(
    () => ({
      authority: config.issuer ?? '',
      client_id: config.client_id ?? '',
      // The same redirect URI the Auth0 SPA used, so existing provider
      // registrations need no change.
      redirect_uri: window.location.origin,
      post_logout_redirect_uri: window.location.origin,
      response_type: 'code',
      scope: (config.scopes ?? ['openid', 'email', 'profile']).join(' '),
      // Only the ID token is used, once. Provider tokens are not renewed or
      // sent to the API.
      loadUserInfo: false,
      automaticSilentRenew: false,
      userStore: new WebStorageStateStore({ store: window.sessionStorage }),
    }),
    [config.issuer, config.client_id, config.scopes],
  );
  const userManager = useMemo(() => new UserManager(settings), [settings]);
  // Reads back the code and the PKCE state the UserManager stored when it
  // sent the person to the provider, without redeeming the code.
  const oidcClient = useMemo(() => new OidcClient(settings), [settings]);

  const [handlingCallback, setHandlingCallback] = useState(() => isSignInCallback(window.location));
  const [failure, setFailure] = useState<SignInFailure | undefined>();
  const [autoRedirect, setAutoRedirect] = useState(() => !readSignedOut());
  const callbackStarted = useRef(false);
  const redirectStarted = useRef(false);

  useEffect(() => {
    // The authorization code can be redeemed once; StrictMode runs effects twice.
    if (!handlingCallback || callbackStarted.current) return;
    callbackStarted.current = true;

    (async () => {
      let email: string | undefined;
      let returnTo = '/';
      try {
        let signIn: () => Promise<LoginResponseModel>;
        if (redeemOnApi) {
          const { state, response } = await oidcClient.readSigninResponseState(window.location.href, true);
          returnTo = returnToFrom(state.data);
          if (response.error) {
            throw new Error(response.error_description ?? response.error);
          }
          if (!response.code || !state.code_verifier) {
            throw new Error('The identity provider did not return an authorization code.');
          }
          const exchangeCodeRequestModel = {
            code: response.code,
            code_verifier: state.code_verifier,
            redirect_uri: state.redirect_uri,
          };
          signIn = () => publicAuthenticationApi.exchangeAuthorizationCode({ exchangeCodeRequestModel });
        } else {
          const oidcUser = await userManager.signinRedirectCallback();
          // Entra sends email only as an optional claim; fall back to the
          // name the person signed in with.
          email = oidcUser.profile.email ?? oidcUser.profile.preferred_username ?? (oidcUser.profile.upn as string | undefined);
          returnTo = returnToFrom(oidcUser.state);
          const idToken = oidcUser.id_token;
          if (!idToken) {
            throw new Error('The identity provider did not return an ID token.');
          }
          signIn = () => publicAuthenticationApi.exchangeIdToken({ exchangeIDTokenRequestModel: { id_token: idToken } });
        }

        try {
          const tokens = await signIn();
          writeSignedOut(false);
          tokenSession.signIn(tokens);
        } catch (err) {
          if (!(err instanceof ResponseError)) throw err;
          const body = await err.response.json().catch(() => undefined);
          setFailure({ ...describeExchangeFailure(err.response.status, body), email });
        }
      } catch (err) {
        setFailure({ kind: 'failed', message: (err as Error).message, email });
      } finally {
        // Drop the code and state from the address bar either way, so a
        // reload does not try to redeem them again.
        navigate(returnTo, { replace: true });
        setHandlingCallback(false);
      }
    })();
  }, [handlingCallback, redeemOnApi, oidcClient, userManager, navigate]);

  const loginWithRedirect = useCallback(
    (returnTo?: string) => {
      // Once the browser is on its way to the provider, a second redirect
      // (StrictMode runs effects twice) would race it with a second login.
      if (redirectStarted.current) return;
      redirectStarted.current = true;
      writeSignedOut(false);
      setFailure(undefined);
      void userManager.signinRedirect({
        state: { returnTo: returnTo ?? window.location.pathname + window.location.search },
      });
    },
    [userManager],
  );

  const logout = useCallback(async () => {
    tokenSession.signOut();
    setFailure(undefined);
    writeSignedOut(true);
    setAutoRedirect(false);

    // End the session at the provider too, when it offers a way to, so the
    // next sign-in can pick a different account.
    const oidcUser = await userManager.getUser();
    let endSessionEndpoint: string | undefined;
    try {
      endSessionEndpoint = await userManager.metadataService.getEndSessionEndpoint();
    } catch {
      endSessionEndpoint = undefined;
    }
    if (endSessionEndpoint) {
      await userManager.signoutRedirect({ id_token_hint: oidcUser?.id_token });
    } else {
      await userManager.removeUser();
    }
  }, [userManager]);

  const value = useMemo<AuthContextValue>(
    () => ({
      signInMethod: 'oidc',
      isAuthenticated: Boolean(user),
      isLoading: handlingCallback || sessionLoading,
      user,
      getToken: () => tokenSession.getToken(),
      loginWithRedirect,
      signInFailure: failure,
      autoRedirect,
      logout: () => void logout(),
    }),
    [user, handlingCallback, sessionLoading, loginWithRedirect, failure, autoRedirect, logout],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
