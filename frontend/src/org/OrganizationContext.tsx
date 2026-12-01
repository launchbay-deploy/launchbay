import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { useParams } from 'react-router-dom';
import { organizationsApi } from '../api/config';
import { useMyOrganization } from './MyOrganizationContext';

export interface OrganizationContextValue {
  /** The organization's UUID. This is what the API is called with. */
  orgId: string;
  /** The organization's slug. This only ever appears in the address bar. */
  slug: string;
  displayName: string;
}

const OrganizationContext = createContext<OrganizationContextValue | undefined>(undefined);

/**
 * The organization the current route names.
 *
 * Pages call this instead of reading an id out of the URL, because the URL
 * carries the slug and the API wants the UUID. Keeping the translation in one
 * place is what allows the address bar to be friendly without the API knowing
 * anything about slugs.
 */
export function useOrganization(): OrganizationContextValue {
  const ctx = useContext(OrganizationContext);
  if (!ctx) {
    throw new Error('useOrganization must be used inside an organization route');
  }
  return ctx;
}

/** Build a path under the current organization. */
export function useOrgPath(): (rest?: string) => string {
  const { slug } = useOrganization();
  return (rest?: string) => (rest ? `/orgs/${slug}/${rest}` : `/orgs/${slug}`);
}

type Reread =
  | { state: 'loading' }
  | { state: 'resolved'; value: OrganizationContextValue }
  | { state: 'not-found' };

/**
 * Resolves the `:orgSlug` route parameter to the caller's organization.
 *
 * A user belongs to exactly one organization and the app bootstrap has already
 * loaded it, so resolution is normally a comparison and costs no request. The
 * bootstrap's organization is missing only when that load failed, and a failed
 * load must not read as "no such organization", so the list is read again
 * rather than the URL blamed.
 *
 * A slug naming any other organization is a not-found rather than an error, so
 * it cannot be used to probe for the existence of organizations the caller
 * cannot see.
 */
export function OrganizationProvider({ children }: { children: ReactNode }) {
  const { orgSlug } = useParams<{ orgSlug: string }>();
  const mine = useMyOrganization();
  const [reread, setReread] = useState<Reread>({ state: 'loading' });

  useEffect(() => {
    if (mine || !orgSlug) return;
    let cancelled = false;

    (async () => {
      try {
        const me = await organizationsApi.getMyOrgs();
        const match = (me.organizations ?? []).find((o) => o.name === orgSlug);
        if (cancelled) return;
        setReread(
          match
            ? {
                state: 'resolved',
                value: {
                  orgId: match.id,
                  slug: match.name,
                  displayName: match.display_name || match.name,
                },
              }
            : { state: 'not-found' },
        );
      } catch {
        if (!cancelled) setReread({ state: 'not-found' });
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [mine, orgSlug]);

  const resolved = mine
    ? orgSlug === mine.slug
      ? mine
      : undefined
    : reread.state === 'resolved'
      ? reread.value
      : undefined;

  // Organization-scoped pages must not call the API before the id is known, so
  // children are withheld rather than rendered against an empty organization.
  if (!resolved) {
    if (!mine && reread.state === 'loading') {
      return <div className="text-center py-8 text-slate-500">Loading...</div>;
    }
    return (
      <div className="text-center py-16">
        <h1 className="text-xl font-semibold text-slate-900">Organization not found</h1>
        <p className="text-slate-500 mt-2">
          No organization named <span className="font-mono">{orgSlug}</span> is available to you.
        </p>
      </div>
    );
  }

  return <OrganizationContext.Provider value={resolved}>{children}</OrganizationContext.Provider>;
}
