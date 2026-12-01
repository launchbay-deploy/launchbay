import { useCallback, useEffect, useState } from 'react';
import { connectedAppsApi } from '../api/config';
import { responseStatus } from '../api/responseStatus';
import { useUserSettings } from '../contexts/UserSettingsContext';
import type { GrantListResponseModel } from '../generated/src/models';
import { useInstallation } from '../hooks/useInstallation';
import {
  connectedAppsLoadFailure,
  connectedAppsShown,
  describeAccess,
  describeRevokeFailure,
  installationLoadFailure,
  scopeTags,
} from '../oauth/connectedApps';
import { formatDateTime } from '../utils/datetime';
import { CopyButton } from './UI/CopyButton';
import { Tag } from './UI/Tag';

type LoadState =
  | { kind: 'loading' }
  | { kind: 'error'; message: string }
  | { kind: 'loaded'; grants: GrantListResponseModel[] };

const dangerButton =
  'h-[30px] px-3 text-ui font-medium text-err-text bg-err-bg border border-err-border rounded-ui-lg hover:brightness-95 disabled:opacity-50';
const quietButton =
  'h-[30px] px-3 text-ui font-medium text-dim bg-panel-2 border border-line rounded-ui-lg hover:text-ink disabled:opacity-50';

/**
 * The signed-in user's Connected Apps: every app that can act as them through
 * a grant, with a way to revoke each. Not shown at all when the installation
 * has not enabled MCP, because there is then nothing to connect.
 */
export function ConnectedAppsSettings() {
  const { settings } = useUserSettings();
  const installation = useInstallation();
  // Null until the installation has said it has an MCP server; everything
  // below keys off this one value.
  const mcpUrl =
    installation.kind === 'loaded' && connectedAppsShown(installation.installation)
      ? installation.installation.mcp_url
      : null;
  const [state, setState] = useState<LoadState>({ kind: 'loading' });
  const [confirming, setConfirming] = useState<string | undefined>();
  const [revoking, setRevoking] = useState<string | undefined>();
  const [revokeError, setRevokeError] = useState<{ id: string; message: string } | undefined>();

  const load = useCallback(async () => {
    try {
      const grants = await connectedAppsApi.listMyGrants();
      setState({ kind: 'loaded', grants });
    } catch (err) {
      setState(connectedAppsLoadFailure(responseStatus(err)));
    }
  }, []);

  // Grants are only asked for once the installation says it has an MCP server.
  useEffect(() => {
    if (installation.kind === 'error') setState(installationLoadFailure(installation.status));
    if (mcpUrl !== null) void load();
  }, [installation, mcpUrl, load]);

  const revoke = async (grant: GrantListResponseModel) => {
    const name = grant.connected_app.name || 'This app';
    setRevokeError(undefined);
    setRevoking(grant.id);
    try {
      await connectedAppsApi.revokeMyGrant({ grantId: grant.id });
      setConfirming(undefined);
      setState((s) => (s.kind === 'loaded' ? { ...s, grants: s.grants.filter((g) => g.id !== grant.id) } : s));
    } catch (err) {
      setRevokeError({ id: grant.id, message: describeRevokeFailure(responseStatus(err), name) });
    } finally {
      setRevoking(undefined);
    }
  };

  // Nothing until the installation answers, so an installation without an MCP
  // server never flashes the section before hiding it.
  if (installation.kind === 'loading') return null;
  if (installation.kind === 'loaded' && mcpUrl === null) return null;

  return (
    <div className="bg-panel border border-line rounded-panel">
      <div className="px-6 py-4 border-b border-line">
        <h2 className="text-ui-lg font-semibold text-ink">Connected apps</h2>
        <p className="text-ui text-muted mt-1">
          Apps such as Claude that can act as you through LaunchBay's MCP server. An app you don't use for 30 days is
          disconnected.
        </p>
        {mcpUrl !== null && (
          <div className="mt-3 flex flex-wrap items-center gap-2 text-ui text-dim">
            <span>To connect an app, give it this URL:</span>
            <code className="font-mono text-ui text-ink break-all">{mcpUrl}</code>
            <CopyButton value={mcpUrl} className="whitespace-nowrap" />
          </div>
        )}
      </div>

      {state.kind === 'loading' && <p className="px-6 py-4 text-ui text-faint">Loading…</p>}

      {state.kind === 'error' && (
        <p role="alert" className="px-6 py-4 text-ui-sm text-err-text">
          {state.message}
        </p>
      )}

      {state.kind === 'loaded' && state.grants.length === 0 && (
        <p className="px-6 py-4 text-ui text-faint">
          No connected apps. Add LaunchBay as a connector in Claude to connect one.
        </p>
      )}

      {state.kind === 'loaded' && state.grants.length > 0 && (
        <ul className="divide-y divide-line-soft">
          {state.grants.map((grant) => {
            const name = grant.connected_app.name || 'Unnamed app';
            const isConfirming = confirming === grant.id;
            const isRevoking = revoking === grant.id;
            return (
              <li key={grant.id} className="px-6 py-4">
                <div className="flex items-start justify-between gap-4">
                  <div className="min-w-0 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-ui font-semibold text-ink break-words">{name}</span>
                      {scopeTags(grant.scopes).map(({ label, widensRead }) => (
                        <Tag key={label} color={widensRead ? 'text-accent-text' : 'text-dim'}>
                          {label}
                        </Tag>
                      ))}
                    </div>
                    <p className="text-ui-sm text-muted">{describeAccess(grant.scopes)}</p>
                    <dl className="flex flex-wrap gap-x-5 gap-y-1 text-ui-sm">
                      <div className="flex gap-1.5">
                        <dt className="text-faint">Connected</dt>
                        <dd className="font-mono text-dim">{formatDateTime(grant.created_at, settings)}</dd>
                      </div>
                      <div className="flex gap-1.5">
                        <dt className="text-faint">Last used</dt>
                        <dd className="font-mono text-dim">
                          {grant.last_used_at ? formatDateTime(grant.last_used_at, settings) : 'Never'}
                        </dd>
                      </div>
                    </dl>
                  </div>
                  {!isConfirming && (
                    <button
                      type="button"
                      onClick={() => {
                        setRevokeError(undefined);
                        setConfirming(grant.id);
                      }}
                      className={`${dangerButton} shrink-0`}
                    >
                      Revoke
                    </button>
                  )}
                </div>

                {isConfirming && (
                  <div
                    role="group"
                    aria-label={`Revoke ${name}`}
                    className="mt-3 flex flex-wrap items-center justify-between gap-3 rounded-ui-lg border border-err-border bg-err-bg px-3 py-2"
                  >
                    <p className="text-ui-sm text-err-text">
                      {name} will stop working immediately. To use it again you'll have to connect it again.
                    </p>
                    <div className="flex gap-2">
                      <button
                        type="button"
                        onClick={() => setConfirming(undefined)}
                        disabled={isRevoking}
                        className={quietButton}
                      >
                        Cancel
                      </button>
                      <button
                        type="button"
                        onClick={() => void revoke(grant)}
                        disabled={isRevoking}
                        className={dangerButton}
                      >
                        {isRevoking ? 'Revoking…' : `Revoke ${name}`}
                      </button>
                    </div>
                  </div>
                )}

                {revokeError?.id === grant.id && (
                  <p role="alert" className="mt-2 text-ui-sm text-err-text">
                    {revokeError.message}
                  </p>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
