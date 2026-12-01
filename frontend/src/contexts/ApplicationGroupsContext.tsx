import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import type {
  ApplicationGroupListResponseModel,
  ApplicationListResponseModel,
} from '../generated/src/models';
import { applicationGroupsApi, applicationsApi } from '../api/config';

interface ApplicationGroupsContextType {
  /** The organization's application groups. Empty until the first load resolves. */
  groups: ApplicationGroupListResponseModel[];
  isLoading: boolean;
  /** Message from the last failed load, if any. Cleared by a successful refresh. */
  error?: string;
  /** The organization these groups belong to. */
  orgId?: string;
  /** Re-read the list from the API. Call after creating or deleting a group. */
  refresh: () => Promise<void>;
  /**
   * Applications by group id, for the groups that have been loaded. A group
   * absent from the map has not been asked for yet; ask with loadApplications.
   */
  applicationsByGroup: Record<string, ApplicationListResponseModel[]>;
  /** Load a group's applications if they are not already held. */
  loadApplications: (groupId: string) => Promise<void>;
  /** Re-read a group's applications. Call after creating or deleting one. */
  refreshApplications: (groupId: string) => Promise<void>;
}

const ApplicationGroupsContext = createContext<ApplicationGroupsContextType>({
  groups: [],
  isLoading: false,
  refresh: async () => {},
  applicationsByGroup: {},
  loadApplications: async () => {},
  refreshApplications: async () => {},
});

/**
 * Loads an organization's application groups once and shares them, along with
 * the applications of whichever groups have been opened.
 *
 * The group list is small and changes rarely, but several things need it on
 * every navigation - the sidebar tree, the breadcrumb, and which group an
 * application belongs to. The frontend has no query cache, so without this
 * each of those becomes its own request per page.
 *
 * Applications are held per group and loaded on demand, because there is no
 * organization-wide application list in the API and fetching every group's
 * applications up front would cost one request per group on every load.
 *
 * Nothing is persisted. A stored group id goes stale as soon as the group set
 * changes in another tab, and deriving the answer per page load costs one cheap
 * query against a handful of rows.
 */
export function ApplicationGroupsProvider({
  orgId,
  children,
}: {
  orgId?: string;
  children: ReactNode;
}) {
  const [groups, setGroups] = useState<ApplicationGroupListResponseModel[]>([]);
  const [isLoading, setIsLoading] = useState(Boolean(orgId));
  const [error, setError] = useState<string | undefined>();
  const [applicationsByGroup, setApplicationsByGroup] = useState<
    Record<string, ApplicationListResponseModel[]>
  >({});

  // Guards against a response from a superseded organization overwriting a
  // newer one, and against StrictMode's double effect invocation in dev.
  const requestIdRef = useRef(0);
  // Groups whose applications are being fetched, so two components asking for
  // the same group in the same render share one request.
  const inFlightRef = useRef(new Map<string, Promise<void>>());

  const load = useCallback(async () => {
    if (!orgId) {
      setGroups([]);
      setApplicationsByGroup({});
      setIsLoading(false);
      return;
    }

    const requestId = ++requestIdRef.current;
    setIsLoading(true);
    try {
      const data = await applicationGroupsApi.listApplicationGroups({ orgId });
      if (requestId !== requestIdRef.current) return;
      setGroups(data ?? []);
      setError(undefined);
    } catch (err) {
      if (requestId !== requestIdRef.current) return;
      setError((err as Error).message);
    } finally {
      if (requestId === requestIdRef.current) setIsLoading(false);
    }
  }, [orgId]);

  useEffect(() => {
    void load();
  }, [load]);

  const refreshApplications = useCallback(
    async (groupId: string) => {
      if (!orgId) return;
      const pending = inFlightRef.current.get(groupId);
      if (pending) return pending;
      const request = (async () => {
        try {
          const apps = await applicationsApi.listApplications({ orgId, appGroupId: groupId });
          setApplicationsByGroup((prev) => ({ ...prev, [groupId]: apps ?? [] }));
        } catch {
          // Left absent so a later loadApplications tries again. The tree shows
          // the group without children rather than an error, since the page
          // the user is on reports its own failures.
        } finally {
          inFlightRef.current.delete(groupId);
        }
      })();
      inFlightRef.current.set(groupId, request);
      return request;
    },
    [orgId],
  );

  const loadApplications = useCallback(
    async (groupId: string) => {
      if (groupId in applicationsByGroup) return;
      await refreshApplications(groupId);
    },
    [applicationsByGroup, refreshApplications],
  );

  return (
    <ApplicationGroupsContext.Provider
      value={{
        groups,
        isLoading,
        error,
        orgId,
        refresh: load,
        applicationsByGroup,
        loadApplications,
        refreshApplications,
      }}
    >
      {children}
    </ApplicationGroupsContext.Provider>
  );
}

export function useApplicationGroups() {
  return useContext(ApplicationGroupsContext);
}
