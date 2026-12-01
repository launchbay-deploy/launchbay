import { useState, type FormEvent } from 'react';
import { useAuth } from '../auth/AuthContext';
import { ResponseError } from '../generated/src/runtime';

/**
 * Username/password login, shown when the installation's sign-in method is
 * password. Posts to the API's own /auth/login endpoint.
 */
export default function Login() {
  const { loginWithPassword } = useAuth();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!loginWithPassword) return;

    setError(null);
    setSubmitting(true);
    try {
      await loginWithPassword(username, password);
      // No navigation needed: App re-renders into the routes once the auth
      // context reports an authenticated session.
    } catch (err) {
      // Deliberately not distinguishing unknown user from wrong password.
      setError(
        err instanceof ResponseError && err.response.status === 401
          ? 'Incorrect username or password.'
          : 'Could not sign in. Check that the API is reachable and try again.',
      );
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center bg-canvas px-4">
      <div className="w-full max-w-sm">
        <div className="text-center mb-8">
          <h1 className="text-title font-semibold text-ink">LaunchBay</h1>
          <p className="text-ui text-dim mt-1">Sign in to continue</p>
        </div>

        <form
          onSubmit={handleSubmit}
          className="bg-panel border border-line rounded-panel p-6 space-y-4"
        >
          <div>
            <label htmlFor="username" className="block text-ui font-medium text-dim mb-1">
              Username
            </label>
            <input
              id="username"
              name="username"
              type="text"
              autoComplete="username"
              autoFocus
              required
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              className="w-full rounded-ui-lg border border-line bg-panel-2 px-3 py-2 text-ui text-ink focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent"
            />
          </div>

          <div>
            <label htmlFor="password" className="block text-ui font-medium text-dim mb-1">
              Password
            </label>
            <input
              id="password"
              name="password"
              type="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full rounded-ui-lg border border-line bg-panel-2 px-3 py-2 text-ui text-ink focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent"
            />
          </div>

          {error && (
            <div
              role="alert"
              className="text-ui-sm text-err-text bg-err-bg border border-err-border rounded-ui-lg px-3 py-2"
            >
              {error}
            </div>
          )}

          <button
            type="submit"
            disabled={submitting}
            className="w-full h-[34px] bg-accent text-accent-ink text-ui font-semibold rounded-ui-lg hover:brightness-105 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent disabled:opacity-60 disabled:cursor-not-allowed transition-colors"
          >
            {submitting ? 'Signing in…' : 'Sign in'}
          </button>
        </form>
      </div>
    </div>
  );
}
