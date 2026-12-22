import { useMemo, useState } from 'react';
import type { ColorOf } from './useValueColors';
import { Link } from 'react-router-dom';
import type { DeployListResponseModel } from '../generated/src/models';
import { DeploysTable } from './DeploysTable';
import type { ApplicationHolds } from './deployTargets';

/** How many rows the overview shows before sending you to the Deploys tab. */
const ROWS = 10;

const STATUS_FILTERS = ['all', 'running', 'success', 'failure', 'cancelled'] as const;

interface RecentDeploysProps {
  deploys: DeployListResponseModel[];
  total?: number;
  colorOf: ColorOf;
  basePath: string;
  /** What the application says holds its targets (see `applicationHolds`). */
  holds?: ApplicationHolds;
}

/**
 * The last few deploys of an application.
 *
 * A summary rather than the whole history: ten rows, with the Deploys tab one
 * click away for anything older. Filtering happens over the deploys already
 * loaded rather than by asking the API again, because this is a window on the
 * recent past and a filter that reached further back would quietly become a
 * different, slower thing.
 */
export function RecentDeploys({ deploys, total, colorOf, basePath, holds }: RecentDeploysProps) {
  const [status, setStatus] = useState<string>('all');
  const [versionQuery, setVersionQuery] = useState('');

  const rows = useMemo(() => {
    const query = versionQuery.trim().toLowerCase();
    return deploys
      .filter((deploy) => {
        if (status !== 'all' && deploy.status !== status) return false;
        if (query && !deploy.version?.toLowerCase().startsWith(query)) return false;
        return true;
      })
      .slice(0, ROWS);
  }, [deploys, status, versionQuery]);

  const filtering = status !== 'all' || versionQuery.trim() !== '';

  return (
    <section className="overflow-hidden rounded-panel border border-line bg-panel">
      <header className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
        <h2 className="text-ui font-semibold text-ink">Recent deploys</h2>
        {total !== undefined && <span className="text-ui-sm text-muted">{total.toLocaleString('en-US')} total</span>}
        <span className="flex-1" />

        <select
          value={status}
          onChange={(e) => setStatus(e.target.value)}
          aria-label="Filter by status"
          className="h-6 rounded-ui border border-line bg-panel-2 px-1.5 text-ui-sm text-dim focus:border-accent focus:outline-none"
        >
          {STATUS_FILTERS.map((option) => (
            <option key={option} value={option}>
              {option === 'all' ? 'All statuses' : option}
            </option>
          ))}
        </select>

        <input
          value={versionQuery}
          onChange={(e) => setVersionQuery(e.target.value)}
          placeholder="version"
          aria-label="Filter by version"
          className="h-6 w-24 rounded-ui border border-line bg-panel-2 px-1.5 font-mono text-ui-sm text-dim placeholder:text-faint focus:border-accent focus:outline-none"
        />
      </header>

      <DeploysTable
        deploys={rows}
        colorOf={colorOf}
        basePath={basePath}
        holds={holds}
        // Judged against every deploy read, not the filtered ten, so a row
        // whose target is busy says so even when the running deploy is
        // filtered out.
        inFlight={deploys}
        empty={filtering ? 'No deploys match that filter.' : 'This application has never been deployed.'}
      />

      {total !== undefined && total > rows.length && (
        <footer className="border-t border-line-soft px-4 py-2">
          <Link to={`${basePath}/deploys`} className="text-ui-sm text-dim hover:text-ink">
            All {total.toLocaleString('en-US')} deploys →
          </Link>
        </footer>
      )}
    </section>
  );
}
