import { Link, useLocation, useParams } from 'react-router-dom';
import { Axis3d, Blocks, Box, Cpu, Settings, Triangle } from 'lucide-react';
import { useMyOrganization } from '../../org/MyOrganizationContext';
import { NavItem } from './NavItem';
import { AppGroupTree } from './AppGroupTree';
import { UserMenu } from './UserMenu';
import { useSidebarStatus } from './useSidebarStatus';

/**
 * The left column of the shell.
 *
 * Applications and Satellites lead; step types and dimensions are consulted while
 * writing a step sequence or planning a deploy, so they sit below the tree;
 * members, keys, connections and backends are configured rarely and live
 * under Administration. Satellites appear here as well as under Administration
 * because whether one is online is operational state. See frontend/CONTEXT.md.
 */
export function Sidebar() {
  const org = useMyOrganization();
  const location = useLocation();
  const { appGroupId, applicationId } = useParams<{ appGroupId?: string; applicationId?: string }>();
  const { satellitesOnline, applicationSignals } = useSidebarStatus(org?.orgId);

  const slug = org?.slug;
  const isAt = (...segments: string[]) =>
    Boolean(slug) &&
    segments.some((segment) => {
      const base = `/orgs/${slug}/${segment}`;
      return location.pathname === base || location.pathname.startsWith(`${base}/`);
    });

  return (
    <aside className="sticky top-0 flex h-screen w-[248px] shrink-0 flex-col border-r border-line bg-panel">
      <Link to="/" className="flex h-[52px] shrink-0 items-center gap-2 border-b border-line px-4">
        <span className="flex h-5 w-5 items-center justify-center rounded-[5px] bg-accent">
          <Triangle size={11} strokeWidth={2.5} className="text-accent-ink" />
        </span>
        <span className="text-ui-lg font-semibold text-ink">LaunchBay</span>
      </Link>

      {slug && (
        <>
          <nav className="flex flex-col gap-px p-2" aria-label="Primary">
            <NavItem
              to={`/orgs/${slug}/application-groups`}
              icon={Box}
              label="Applications"
              active={isAt('application-groups', 'secrets')}
            />
            <NavItem
              to={`/orgs/${slug}/satellites`}
              icon={Cpu}
              label="Satellites"
              active={isAt('satellites')}
              aside={satellitesOnline === undefined ? undefined : String(satellitesOnline)}
            />
          </nav>

          <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain pb-2">
            <AppGroupTree
              orgSlug={slug}
              currentGroupId={appGroupId}
              currentApplicationId={applicationId}
              signals={applicationSignals}
            />
          </div>

          <nav className="flex flex-col gap-px border-t border-line-soft p-2" aria-label="Secondary">
            <NavItem to={`/orgs/${slug}/step-type-registry`} icon={Blocks} label="Step Types" active={isAt('step-type-registry')} />
            <NavItem to={`/orgs/${slug}/dimension-groups`} icon={Axis3d} label="Dimensions" active={isAt('dimension-groups')} />
            <NavItem
              to={`/orgs/${slug}/settings`}
              icon={Settings}
              label="Administration"
              active={isAt('settings', 'users', 'api-keys', 'secret-backends')}
            />
          </nav>
        </>
      )}
      {!slug && <div className="flex-1" />}

      <div className="border-t border-line-soft">
        <UserMenu organizationName={org?.displayName} />
      </div>
    </aside>
  );
}
