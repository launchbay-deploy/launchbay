import { createContext, useContext } from 'react';
import type { SignInFailure } from './oidcCallback';

export interface AuthUser {
  name?: string;
  email?: string;
  picture?: string;
}

export interface AuthContextValue {
  /** The installation's sign-in method, from GET /auth/config. */
  signInMethod: 'password' | 'oidc';
  isAuthenticated: boolean;
  isLoading: boolean;
  user?: AuthUser;

  /**
   * A currently-valid launchbay access token, refreshing it first if needed.
   * Both sign-in methods end in the same launchbay session, so this does not
   * depend on which one is active.
   */
  getToken: () => Promise<string>;

  /** Password only: exchange credentials for tokens. Throws on failure. */
  loginWithPassword?: (username: string, password: string) => Promise<void>;

  /** OIDC only: send the browser to the identity provider. */
  loginWithRedirect?: (returnTo?: string) => void;

  /**
   * OIDC only: why the last sign-in did not work. While set, the app must not
   * send the browser back to the identity provider on its own, or a person
   * the provider knows but launchbay does not would go round in a loop.
   */
  signInFailure?: SignInFailure;

  /** OIDC only: false after signing out, so the app waits to be asked. */
  autoRedirect?: boolean;

  logout: () => void;
}

export const AuthContext = createContext<AuthContextValue | undefined>(undefined);

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth must be used inside an auth provider');
  }
  return ctx;
}
