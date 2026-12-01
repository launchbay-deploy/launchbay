import { useCallback, useMemo } from 'react';
import { AuthContext, type AuthContextValue } from './AuthContext';
import { publicAuthenticationApi } from '../api/config';
import { tokenSession, useSessionUser } from './session';

/**
 * Username/password sign-in against the API's own /auth/login, for an
 * installation whose sign-in method is password. Nothing here talks to a
 * third party.
 */
export function PasswordAuthProvider({ children }: { children: React.ReactNode }) {
  const { user, isLoading } = useSessionUser();

  const loginWithPassword = useCallback(async (username: string, password: string) => {
    const res = await publicAuthenticationApi.login({ loginRequestModel: { username, password } });
    tokenSession.signIn(res);
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({
      signInMethod: 'password',
      isAuthenticated: Boolean(user),
      isLoading,
      user,
      getToken: () => tokenSession.getToken(),
      loginWithPassword,
      logout: () => tokenSession.signOut(),
    }),
    [user, isLoading, loginWithPassword],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
