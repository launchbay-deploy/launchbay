import { Link, NavLink, Outlet, useLocation } from 'react-router-dom';
import { Rocket } from 'lucide-react';
import DefaultStarButton from '../components/DefaultStarButton';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { useApplicationGroups } from '../contexts/ApplicationGroupsContext';
import { useOrganization } from '../org/OrganizationContext';
import { ApplicationProvider, sequenceName, useApplication } from './ApplicationContext';
import { hasOpenDimension } from './openValues';

/**
 * The application page: a header naming what you are looking at, a row of tabs,
 * and whichever tab is open.
 *
 * Every tab is a route, so a tab can be linked to and the back button moves
 * between them. The header stays put across all of them.
 */
export default function ApplicationLayout() {
  return (
    <ApplicationProvider>
      <ApplicationChrome />
    </ApplicationProvider>
  );
}

function ApplicationChrome() {
  const { application, dimensionGroupName, dimensionGroup, counts, isLoading, error, appGroupId, applicationId } =
    useApplication();
  const { slug } = useOrganization();
  const { groups } = useApplicationGroups();
  const { settings, setDefaultLocation } = useUserSettings();
  const location = useLocation();
  // The deploy dialog is a route over the overview, so the overview's tab is
  // still the one you are on while it is open.
  const composing = location.pathname.endsWith('/new-deploy');

  const base = `/orgs/${slug}/application-groups/${appGroupId}/applications/${applicationId}`;
  const group = groups.find((g) => g.id === appGroupId);
  const isDefault = settings.default_location === `app:${applicationId}`;

  // What stands in for the header until the application arrives, or instead of
  // it when it cannot be read.
  const status = error ? (
    <div className="rounded-panel border border-err-border bg-err-bg px-4 py-3 text-ui text-err-text" role="alert">
      Could not load this application. {error}
    </div>
  ) : (
    <div className="py-8 text-center text-ui text-muted">
      {isLoading ? 'Loading…' : 'Application not found.'}
    </div>
  );

  return (
    <div className="-mx-6 -my-6 flex flex-1 flex-col">
      {!application && <div className="px-5 pt-4">{status}</div>}

      {application && (
      <header className="border-b border-line px-5 pb-0 pt-4">
        <div className="flex items-start gap-3">
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex items-center gap-2">
              <h1 className="truncate text-title font-semibold text-ink">{application.name}</h1>
              <DefaultStarButton
                isDefault={isDefault}
                onClick={() => setDefaultLocation(isDefault ? null : `app:${applicationId}`)}
              />
            </div>
            {/* What this application is wired to, in the order someone asks:
                which group it belongs to, what it can be deployed along, what
                it runs when it is, and finally its id. */}
            <div className="flex flex-wrap items-center gap-4 text-ui-sm">
              {group && <Meta label="group" value={group.name} mono />}
              {dimensionGroupName && <Meta label="dimensions" value={dimensionGroupName} mono />}
              {sequenceName(application.step_sequence_definition) && (
                <Meta label="sequence" value={sequenceName(application.step_sequence_definition)!} mono />
              )}
              <Meta label="id" value={application.id} mono />
            </div>
          </div>

          <span className="flex-1" />

          {/* Only New Deploy. The design also draws Settings, Secrets and Step
              Sequence buttons here, but each of those is a tab as well, and two
              controls to the same place side by side is a coin toss for the
              reader every time. The tabs are the more discoverable half. */}
          <div className="flex shrink-0 items-center gap-2">
            <Link
              to={`${base}/new-deploy`}
              className="inline-flex h-[30px] items-center gap-1.5 rounded-ui-lg bg-accent px-3 text-ui font-semibold text-accent-ink hover:brightness-105"
            >
              <Rocket size={13} strokeWidth={2} />
              New Deploy
            </Link>
          </div>
        </div>

        {/* The tabs stay put while the deploy dialog is open: it sits over
            this page, and the page underneath is half the point of it. */}
        <nav className="mt-3 flex gap-0.5" aria-label="Application sections">
          <Tab to={base} end label="Overview" forceActive={composing} />
          <Tab to={`${base}/deploys`} label="Deploys" count={counts.deploys} />
          <Tab to={`${base}/versions`} label="Versions" count={counts.versions} />
          <Tab to={`${base}/step-sequence`} label="Step Sequence" />
          <Tab to={`${base}/variables`} label="Variables" />
          {/* Only where there is something to list: a group with an open dimension. */}
          {hasOpenDimension(dimensionGroup?.config) && <Tab to={`${base}/open-values`} label="Open Values" />}
          <Tab to={`${base}/secrets`} label="Secrets" count={counts.secrets} />
          <Tab to={`${base}/settings`} label="Settings" />
        </nav>
      </header>
      )}

      {/* The tab is mounted while the application is still loading, because
          what a tab reads needs only the ids in the URL: its requests and the
          application's then run together instead of one after the other. It
          stays out of view until there is a header to sit under, so the page
          does not assemble itself in pieces.

          Padding lives here so that every tab gets it, including the pages
          that predate this layout. A tab that wants to bleed to the edges
          cancels it with a negative margin. */}
      <div className={application ? 'flex flex-1 flex-col px-5 py-5' : 'hidden'}>
        <Outlet />
      </div>
    </div>
  );
}

function Meta({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <span className="flex items-center gap-1.5">
      <span className="text-faint-2">{label}</span>
      <span className={`text-dim ${mono ? 'font-mono' : ''}`}>{value}</span>
    </span>
  );
}

function Tab({
  to,
  label,
  count,
  end,
  forceActive,
}: {
  to: string;
  label: string;
  count?: number;
  end?: boolean;
  /** Active even though the path is not this tab's, for a dialog over it. */
  forceActive?: boolean;
}) {
  return (
    <NavLink
      to={to}
      end={end}
      className={({ isActive }) =>
        `flex h-[34px] items-center gap-1.5 border-b-2 px-3 text-ui transition-colors ${
          isActive || forceActive
            ? 'border-accent font-semibold text-ink'
            : 'border-transparent text-dim hover:text-ink'
        }`
      }
    >
      {label}
      {count !== undefined && <span className="font-mono text-ui-xs text-faint-2">{formatCount(count)}</span>}
    </NavLink>
  );
}

/** Thousands separated, because a deploy count reaches four digits quickly. */
function formatCount(count: number): string {
  return count.toLocaleString('en-US');
}
