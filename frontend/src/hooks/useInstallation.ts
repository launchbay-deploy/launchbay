import { useEffect, useState } from 'react';
import { installationApi } from '../api/config';
import { responseStatus } from '../api/responseStatus';
import type { InstallationResponseModel } from '../generated/src/models';

export type InstallationState =
  | { kind: 'loading' }
  /** status is undefined when the API could not be reached at all. */
  | { kind: 'error'; status: number | undefined }
  | { kind: 'loaded'; installation: InstallationResponseModel };

/**
 * The installation's version and MCP server, asked afresh whenever `enabled`
 * turns true rather than cached: a dialog opened after an upgrade must not
 * show what was running before it.
 */
export function useInstallation(enabled = true): InstallationState {
  const [state, setState] = useState<InstallationState>({ kind: 'loading' });

  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    setState({ kind: 'loading' });
    installationApi
      .getInstallation()
      .then((installation) => !cancelled && setState({ kind: 'loaded', installation }))
      .catch((err: unknown) => !cancelled && setState({ kind: 'error', status: responseStatus(err) }));
    return () => {
      cancelled = true;
    };
  }, [enabled]);

  return state;
}
