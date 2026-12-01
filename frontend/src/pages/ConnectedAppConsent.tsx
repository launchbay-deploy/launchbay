import { useEffect, useState, type ReactNode } from 'react';
import { Check } from 'lucide-react';
import { connectedAppsApi } from '../api/config';
import { useAuth } from '../auth/AuthContext';
import { Checkbox } from '../components/UI/Checkbox';
import { ResponseError } from '../generated/src/runtime';
import type { AuthorizationRequestDetailResponseModel } from '../generated/src/models';
import { CONFIGURE_COVERS } from '../oauth/connectedApps';
import { describeConsentFailure, scopesToApprove, type ConsentScope } from '../oauth/consentRoute';

const primaryButton =
  'flex-1 h-[34px] bg-accent text-accent-ink text-ui font-semibold rounded-ui-lg hover:brightness-105 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent disabled:opacity-60 disabled:cursor-not-allowed transition-colors';
const secondaryButton =
  'flex-1 h-[34px] border border-line bg-panel-2 text-ink text-ui font-medium rounded-ui-lg hover:bg-panel focus:outline-none focus-visible:ring-2 focus-visible:ring-accent disabled:opacity-60 disabled:cursor-not-allowed transition-colors';

async function failureMessage(err: unknown): Promise<string> {
  if (err instanceof ResponseError) {
    const body = await err.response.json().catch(() => undefined);
    return describeConsentFailure(err.response.status, body);
  }
  return 'Could not reach the LaunchBay API. Check your connection and try again.';
}

/** Centred card on the bare canvas, like the sign-in page: no app shell. */
function ConsentFrame({ subtitle, children }: { subtitle: string; children: ReactNode }) {
  return (
    <div className="min-h-screen flex items-center justify-center bg-canvas px-4">
      <div className="w-full max-w-md">
        <div className="text-center mb-8">
          <h1 className="text-title font-semibold text-ink">LaunchBay</h1>
          <p className="text-ui text-dim mt-1">{subtitle}</p>
        </div>
        <div className="bg-panel border border-line rounded-panel p-6 space-y-5">{children}</div>
      </div>
    </div>
  );
}

function ErrorNotice({ message }: { message: string }) {
  return (
    <div role="alert" className="text-ui-sm text-err-text bg-err-bg border border-err-border rounded-ui-lg px-3 py-2">
      {message}
    </div>
  );
}

/** A consent link that names no request: nothing to fetch or decide. */
export function ConsentLinkError({ message }: { message: string }) {
  return (
    <ConsentFrame subtitle="Connect an app">
      <ErrorNotice message={message} />
    </ConsentFrame>
  );
}

/**
 * The checkbox for a scope that is off until ticked, and can only be ticked
 * when the app asked for it.
 */
function ScopeCheckbox({
  scope,
  description,
  requested,
  checked,
  onChange,
  disabled,
  appName,
}: {
  scope: ConsentScope;
  description: string;
  requested: boolean;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled: boolean;
  appName: string;
}) {
  return (
    <label className={`flex items-start gap-2.5 ${requested ? 'cursor-pointer' : 'cursor-not-allowed'}`}>
      <Checkbox
        checked={checked}
        onChange={onChange}
        disabled={!requested || disabled}
        label={scope}
        className="mt-[3px]"
      />
      <div>
        <p className={`text-ui ${requested ? 'text-ink' : 'text-faint'}`}>
          <span className="font-mono">{scope}</span>
          {!requested && <span className="text-ui-sm text-dim"> · not requested by {appName}</span>}
        </p>
        <p className="text-ui-sm text-dim">{description}</p>
      </div>
    </label>
  );
}

type Decision = 'approve' | 'deny';

/**
 * The consent screen: a connected app asks to act as the signed-in user in
 * their organization. Approving creates a grant with the chosen scopes; either
 * way the API says where to send the browser, which is back to the app.
 */
export default function ConnectedAppConsent({ authorizationRequestId }: { authorizationRequestId: string }) {
  const { user } = useAuth();
  const [request, setRequest] = useState<AuthorizationRequestDetailResponseModel | undefined>();
  const [loadError, setLoadError] = useState<string | undefined>();
  const [decisionError, setDecisionError] = useState<string | undefined>();
  const [deploy, setDeploy] = useState(false);
  const [configure, setConfigure] = useState(false);
  const [deciding, setDeciding] = useState<Decision | undefined>();
  const [redirecting, setRedirecting] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setRequest(undefined);
    setLoadError(undefined);
    connectedAppsApi
      .getAuthorizationRequest({ authorizationRequestId })
      .then((res) => {
        if (!cancelled) setRequest(res);
      })
      .catch(async (err) => {
        const message = await failureMessage(err);
        if (!cancelled) setLoadError(message);
      });
    return () => {
      cancelled = true;
    };
  }, [authorizationRequestId]);

  const decide = async (decision: Decision) => {
    setDecisionError(undefined);
    setDeciding(decision);
    try {
      const res =
        decision === 'approve'
          ? await connectedAppsApi.approveAuthorizationRequest({
              authorizationRequestId,
              approveAuthorizationRequestRequestModel: { scopes: scopesToApprove({ deploy, configure }) },
            })
          : await connectedAppsApi.denyAuthorizationRequest({ authorizationRequestId });
      setRedirecting(true);
      // The connected app's redirect URI: another origin, often a loopback
      // address or a custom scheme, so the router cannot go there.
      window.location.assign(res.redirect_to);
    } catch (err) {
      setDecisionError(await failureMessage(err));
      setDeciding(undefined);
    }
  };

  if (loadError) {
    return (
      <ConsentFrame subtitle="Connect an app">
        <ErrorNotice message={loadError} />
      </ConsentFrame>
    );
  }

  if (!request) {
    return (
      <ConsentFrame subtitle="Connect an app">
        <p className="text-ui text-dim text-center">Loading…</p>
      </ConsentFrame>
    );
  }

  const appName = request.connected_app.name || 'An unnamed app';
  const orgName = request.organization.display_name || request.organization.name;

  if (redirecting) {
    return (
      <ConsentFrame subtitle="Connect an app">
        <p className="text-ui text-dim text-center">Returning you to {appName}…</p>
      </ConsentFrame>
    );
  }

  return (
    <ConsentFrame subtitle="Connect an app">
      <div className="space-y-1">
        <h2 className="text-ui-lg font-semibold text-ink">
          <span className="font-semibold">{appName}</span> wants to act as you in{' '}
          <span className="font-semibold">{orgName}</span>
        </h2>
        {user?.email && (
          <p className="text-ui-sm text-dim">
            Signed in as <span className="text-ink">{user.email}</span>
          </p>
        )}
      </div>

      <p className="text-ui text-dim">
        Anything {appName} does is done as you, and recorded as done through {appName}. You can revoke its access
        at any time. Only approve apps you started connecting yourself.
      </p>

      <fieldset className="space-y-3">
        <legend className="text-ui font-medium text-dim mb-2">Allow {appName} to</legend>

        <div className="flex items-start gap-2.5">
          <span
            aria-hidden
            className="mt-[3px] inline-flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-chip bg-chip"
          >
            <Check size={10} className="text-dim" strokeWidth={3} />
          </span>
          <div>
            <p className="text-ui text-ink">
              <span className="font-mono">read</span>{' '}
              <span className="text-ui-sm text-dim">· always included</span>
            </p>
            <p className="text-ui-sm text-dim">Look at applications, deploy targets, deploys and their logs.</p>
          </div>
        </div>

        <ScopeCheckbox
          scope="deploy"
          description="Start and cancel deploys."
          requested={request.requested_scopes.includes('deploy')}
          checked={deploy}
          onChange={setDeploy}
          disabled={deciding !== undefined}
          appName={appName}
        />
        <ScopeCheckbox
          scope="configure"
          description={`Change ${CONFIGURE_COVERS}.`}
          requested={request.requested_scopes.includes('configure')}
          checked={configure}
          onChange={setConfigure}
          disabled={deciding !== undefined}
          appName={appName}
        />
      </fieldset>

      {decisionError && <ErrorNotice message={decisionError} />}

      <div className="flex gap-3">
        <button
          type="button"
          onClick={() => void decide('deny')}
          disabled={deciding !== undefined}
          className={secondaryButton}
        >
          {deciding === 'deny' ? 'Denying…' : 'Deny'}
        </button>
        <button
          type="button"
          onClick={() => void decide('approve')}
          disabled={deciding !== undefined}
          className={primaryButton}
        >
          {deciding === 'approve' ? 'Approving…' : 'Approve'}
        </button>
      </div>
    </ConsentFrame>
  );
}
