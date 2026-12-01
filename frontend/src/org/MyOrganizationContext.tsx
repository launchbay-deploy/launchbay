import { createContext, useContext, type ReactNode } from 'react';

export interface MyOrganization {
  /** The organization's UUID, which the API is called with. */
  orgId: string;
  /** The slug that appears in the address bar. */
  slug: string;
  displayName: string;
}

const MyOrganizationContext = createContext<MyOrganization | undefined>(undefined);

/**
 * The organization the signed-in user belongs to.
 *
 * A user belongs to exactly one organization, and the shell needs it on every
 * page, including the ones outside the organization's part of the URL such as
 * Preferences. OrganizationProvider is the other way in: it resolves whatever
 * slug the URL names, and is what pages should use, because a URL naming a
 * different organization must not silently show this one's data.
 */
export function MyOrganizationProvider({
  organization,
  children,
}: {
  organization?: MyOrganization;
  children: ReactNode;
}) {
  return <MyOrganizationContext.Provider value={organization}>{children}</MyOrganizationContext.Provider>;
}

/** Undefined only when the organization list could not be loaded. */
export function useMyOrganization(): MyOrganization | undefined {
  return useContext(MyOrganizationContext);
}
