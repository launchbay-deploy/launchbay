import { useEffect, useState } from 'react';
import { Navigate, useLocation, useParams } from 'react-router-dom';
import { organizationsApi } from '../api/config';

/**
 * Translates a UUID-shaped organization URL into the slug-shaped one.
 *
 * This is not a deprecation shim and should not be removed once old bookmarks
 * have aged out. It is the standing translation between an API that speaks
 * UUIDs and an address bar that speaks slugs, and there is live traffic through
 * it by design: the API redirects the browser to a UUID-shaped frontend URL
 * after a GitHub App installation, and deliberately knows nothing about the
 * slug scheme. Keeping that knowledge on one side of the boundary is the reason
 * this exists.
 *
 * The whole remainder of the path and the query string are carried across, so
 * any future backend-generated redirect flows through unchanged.
 */
export function LegacyOrgRedirect() {
  const { orgId } = useParams<{ orgId: string }>();
  const location = useLocation();
  const [slug, setSlug] = useState<string | null | undefined>(undefined);

  useEffect(() => {
    let cancelled = false;

    (async () => {
      try {
        const me = await organizationsApi.getMyOrgs();
        const match = (me.organizations ?? []).find((o) => o.id === orgId);
        if (!cancelled) setSlug(match ? match.name : null);
      } catch {
        if (!cancelled) setSlug(null);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [orgId]);

  if (slug === undefined) {
    return <div className="text-center py-8 text-slate-500">Loading...</div>;
  }

  // A UUID naming an organization the caller cannot see is left to behave as it
  // did before rather than being redirected somewhere misleading.
  if (slug === null) {
    return (
      <div className="text-center py-16">
        <h1 className="text-xl font-semibold text-slate-900">Organization not found</h1>
      </div>
    );
  }

  const rest = location.pathname.replace(`/organizations/${orgId}`, '').replace(/^\//, '');
  const target = rest ? `/orgs/${slug}/${rest}` : `/orgs/${slug}`;

  return <Navigate to={`${target}${location.search}${location.hash}`} replace />;
}
