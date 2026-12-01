import { Fragment } from 'react';
import { Link, useLocation, useParams } from 'react-router-dom';
import { useMyOrganization } from '../../org/MyOrganizationContext';
import { useApplicationGroups } from '../../contexts/ApplicationGroupsContext';

interface Crumb {
  label: string;
  to?: string;
}

// The first path segment under the organization, named the way the sidebar
// names the area it belongs to.
const AREA_LABELS: Record<string, string> = {
  'application-groups': 'Applications',
  secrets: 'Secrets',
  'dimension-groups': 'Dimensions',
  'step-type-registry': 'Step Types',
  settings: 'Administration',
  users: 'Members',
  'api-keys': 'API Keys',
  satellites: 'Satellites',
  'secret-backends': 'Secret Backends',
};

/**
 * The strip above the page: where you are, as a path from the organization.
 *
 * Group and application names come from the application-groups context, which
 * the sidebar has usually already filled; until it has, the crumb is left out
 * rather than shown as an id.
 */
export function TopBar() {
  const org = useMyOrganization();
  const location = useLocation();
  const { orgSlug, appGroupId, applicationId } = useParams<{
    orgSlug?: string;
    appGroupId?: string;
    applicationId?: string;
  }>();
  const { groups, applicationsByGroup } = useApplicationGroups();

  const crumbs: Crumb[] = [];
  if (org) crumbs.push({ label: org.displayName, to: `/orgs/${org.slug}/application-groups` });

  if (orgSlug) {
    const rest = location.pathname.split('/').filter(Boolean).slice(2);
    const area = rest[0];
    if (area === 'application-groups' && appGroupId) {
      const group = groups.find((g) => g.id === appGroupId);
      if (group) crumbs.push({ label: group.name, to: `/orgs/${orgSlug}/application-groups/${group.id}/applications` });
      if (applicationId) {
        const app = applicationsByGroup[appGroupId]?.find((a) => a.id === applicationId);
        if (app) {
          crumbs.push({ label: app.name, to: `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${app.id}` });
        }
      }
    } else if (area && AREA_LABELS[area]) {
      const underAdministration = ['users', 'api-keys', 'secret-backends'].includes(area);
      if (underAdministration) crumbs.push({ label: 'Administration', to: `/orgs/${orgSlug}/settings` });
      crumbs.push({ label: AREA_LABELS[area], to: `/orgs/${orgSlug}/${area}` });
    }
  } else if (location.pathname === '/settings') {
    crumbs.push({ label: 'Preferences' });
  }

  // Sticky over the page as it scrolls: above a page's own popovers (z-10,
  // z-20), below backdrops and dialogs (z-40, z-50).
  return (
    <header className="sticky top-0 z-30flex h-[52px] shrink-0 items-center gap-[7px] border-b border-line bg-canvas px-5">
      <nav aria-label="Breadcrumb" className="flex min-w-0 items-center gap-[7px] text-ui">
        {crumbs.map((crumb, i) => {
          const last = i === crumbs.length - 1;
          return (
            <Fragment key={`${crumb.label}-${i}`}>
              {i > 0 && <span className="text-faintest" aria-hidden>/</span>}
              {last || !crumb.to ? (
                <span className={`truncate ${last ? 'font-medium text-ink' : 'text-faint'}`} aria-current={last ? 'page' : undefined}>
                  {crumb.label}
                </span>
              ) : (
                <Link to={crumb.to} className="truncate text-faint hover:text-ink">
                  {crumb.label}
                </Link>
              )}
            </Fragment>
          );
        })}
      </nav>
    </header>
  );
}
