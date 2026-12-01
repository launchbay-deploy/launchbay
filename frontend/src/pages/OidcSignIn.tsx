import { useLocation } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { signInReturnPath } from '../oauth/consentRoute';

const primaryButton =
  'w-full h-[34px] bg-accent text-accent-ink text-ui font-semibold rounded-ui-lg hover:brightness-105 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent transition-colors';
const secondaryButton =
  'w-full h-[34px] border border-line bg-panel-2 text-ink text-ui font-medium rounded-ui-lg hover:bg-panel focus:outline-none focus-visible:ring-2 focus-visible:ring-accent transition-colors';

/**
 * Shown instead of sending the browser to the identity provider: after a
 * sign-in the API refused, and after signing out. Either way the person
 * decides what happens next, so a refused sign-in cannot turn into a loop.
 */
export default function OidcSignIn() {
  const { signInFailure, loginWithRedirect, logout } = useAuth();
  const location = useLocation();
  const notInvited = signInFailure?.kind === 'not-invited';

  return (
    <div className="min-h-screen flex items-center justify-center bg-canvas px-4">
      <div className="w-full max-w-sm">
        <div className="text-center mb-8">
          <h1 className="text-title font-semibold text-ink">LaunchBay</h1>
          <p className="text-ui text-dim mt-1">
            {notInvited
              ? 'You have not been invited to this installation'
              : signInFailure
                ? 'Sign-in did not work'
                : 'You are signed out'}
          </p>
        </div>

        <div className="bg-panel border border-line rounded-panel p-6 space-y-4">
          {signInFailure && (
            <div
              role="alert"
              className="text-ui-sm text-err-text bg-err-bg border border-err-border rounded-ui-lg px-3 py-2 space-y-1"
            >
              {signInFailure.email && (
                <p>
                  Signed in as <span className="font-semibold">{signInFailure.email}</span>.
                </p>
              )}
              <p>{signInFailure.message}</p>
            </div>
          )}

          {notInvited ? (
            <>
              <p className="text-ui text-dim">
                Ask an administrator to add a user with your email, or sign out and use a different
                account.
              </p>
              <button type="button" onClick={logout} className={primaryButton}>
                Sign out
              </button>
            </>
          ) : (
            <>
              <button type="button" onClick={() => loginWithRedirect?.(signInReturnPath(location))} className={primaryButton}>
                Sign in
              </button>
              {signInFailure && (
                <button type="button" onClick={logout} className={secondaryButton}>
                  Sign out
                </button>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
