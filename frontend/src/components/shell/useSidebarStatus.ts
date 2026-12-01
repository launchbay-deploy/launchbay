import { useEffect, useState } from 'react';
import { agentsApi, deploysApi } from '../../api/config';
import { signalFor, type ApplicationSignal } from './applicationSignal';

export interface SidebarStatus {
  /** Agents currently connected. Undefined until the first response. */
  agentsOnline?: number;
  /**
   * One signal per application that has deployed at least once: failed when
   * the last deploy to any of its targets failed, ok otherwise. Applications
   * that never deployed are absent.
   */
  applicationSignals: Record<string, ApplicationSignal>;
}

const POLL_MS = 30_000;

/**
 * The live numbers the sidebar shows: online agents and each application's
 * deploy signal.
 *
 * Both come from single organization-wide requests, so polling them is cheap
 * and keeps the tree honest while deploys run. Failures are swallowed: the
 * sidebar shows what it last knew rather than an error, because the page the
 * user is on reports its own.
 */
export function useSidebarStatus(orgId?: string): SidebarStatus {
  const [status, setStatus] = useState<SidebarStatus>({ applicationSignals: {} });

  useEffect(() => {
    if (!orgId) {
      setStatus({ applicationSignals: {} });
      return;
    }
    let cancelled = false;

    const tick = async () => {
      const [agents, overview] = await Promise.allSettled([
        agentsApi.listAgents({ organizationId: orgId }),
        deploysApi.getDeploymentsOverview({ organizationId: orgId }),
      ]);
      if (cancelled) return;
      setStatus((prev) => {
        const next = { ...prev };
        if (agents.status === 'fulfilled') {
          next.agentsOnline = (agents.value ?? []).filter((a) => a.is_active).length;
        }
        if (overview.status === 'fulfilled') {
          const signals: Record<string, ApplicationSignal> = {};
          for (const item of overview.value.deployments ?? []) {
            const signal = signalFor(item.deploys ?? [], item.invalid_combinations);
            if (signal) signals[item.id] = signal;
          }
          next.applicationSignals = signals;
        }
        return next;
      });
    };

    void tick();
    const timer = setInterval(() => void tick(), POLL_MS);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [orgId]);

  return status;
}
