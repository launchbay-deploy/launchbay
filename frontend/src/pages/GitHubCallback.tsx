import { useEffect, useState } from 'react';
import { useParams, useSearchParams, useNavigate } from 'react-router-dom';
import { githubApi } from '../api/config';
import { useOrganization } from '../org/OrganizationContext';

export default function GitHubCallback() {
  const { orgId, slug: orgSlug } = useOrganization();
  
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const [status, setStatus] = useState<'processing' | 'success' | 'error'>('processing');
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    handleCallback();
  }, []);

  const handleCallback = async () => {
    if (!orgId) {
      setStatus('error');
      setError('Organization ID is missing');
      return;
    }

    const installationId = searchParams.get('installation_id');
    const setupAction = searchParams.get('setup_action');
    const state = searchParams.get('state');

    if (!installationId || !setupAction || !state) {
      setStatus('error');
      setError('Missing required callback parameters');
      return;
    }

    try {
      await githubApi.githubCallback({
        installationId: parseInt(installationId, 10),
        setupAction,
        state,
      });
      setStatus('success');
      // Redirect to organization page after 2 seconds
      setTimeout(() => {
        navigate(`/orgs/${orgSlug}`);
      }, 2000);
    } catch (err) {
      setStatus('error');
      setError((err as Error).message || 'Failed to complete GitHub App installation');
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center bg-panel-2">
      <div className="max-w-md w-full bg-panel shadow-lg rounded-lg p-8">
        {status === 'processing' && (
          <div className="text-center">
            <div className="animate-spin rounded-full h-12 w-12 border-b-2 border-ink mx-auto mb-4"></div>
            <h2 className="text-title font-semibold text-ink mb-2">Processing GitHub Installation</h2>
            <p className="text-dim">Please wait while we complete the setup...</p>
          </div>
        )}

        {status === 'success' && (
          <div className="text-center">
            <div className="mx-auto flex items-center justify-center h-12 w-12 rounded-full bg-ok-bg mb-4">
              <svg className="h-6 w-6 text-ok-text" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M5 13l4 4L19 7" />
              </svg>
            </div>
            <h2 className="text-title font-semibold text-ink mb-2">Installation Complete!</h2>
            <p className="text-dim">GitHub App has been successfully installed. Redirecting...</p>
          </div>
        )}

        {status === 'error' && (
          <div className="text-center">
            <div className="mx-auto flex items-center justify-center h-12 w-12 rounded-full bg-err-bg mb-4">
              <svg className="h-6 w-6 text-err-text" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M6 18L18 6M6 6l12 12" />
              </svg>
            </div>
            <h2 className="text-title font-semibold text-ink mb-2">Installation Failed</h2>
            <p className="text-dim mb-4">{error}</p>
            <button
              onClick={() => navigate(`/orgs/${orgSlug}`)}
              className="h-[30px] inline-flex items-center rounded-ui-lg bg-accent px-3 text-ui font-semibold text-accent-ink hover:brightness-105"
            >
              Return to Organization
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
