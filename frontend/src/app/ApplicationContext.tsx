import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useParams } from 'react-router-dom';
import { applicationsApi, deploysApi, dimensionGroupsApi, secretsApi, versionsApi } from '../api/config';
import type { ApplicationDetailResponseModel, DimensionGroupDetailResponseModel } from '../generated/src/models';
import { useOrganization } from '../org/OrganizationContext';
import { valueColorLookup, type ColorOf } from './useValueColors';

/** How many of each thing an application has, for the tab bar and the metrics. */
export interface ApplicationCounts {
  deploys?: number;
  versions?: number;
  secrets?: number;
  steps?: number;
}

interface ApplicationContextValue {
  application?: ApplicationDetailResponseModel;
  /** The name of the application's dimension group, which it carries only as an id. */
  dimensionGroupName?: string;
  /** The application's dimension group, once it has loaded. */
  dimensionGroup?: DimensionGroupDetailResponseModel;
  /**
   * The color of a dimension value, from the same dimension group. Neutral
   * until the group has loaded.
   */
  colorOf: ColorOf;
  counts: ApplicationCounts;
  isLoading: boolean;
  /** Message from the last failed load. Rendered by the page, not alerted. */
  error?: string;
  /** Re-read the application. Call after anything that changes its deploys. */
  refresh: () => Promise<void>;
  orgId: string;
  appGroupId: string;
  applicationId: string;
}

const ApplicationContext = createContext<ApplicationContextValue | undefined>(undefined);

/**
 * The application the current route names, loaded once for every tab.
 *
 * The tab bar needs counts, the overview needs the application itself, and
 * several tabs need its dimension group. Without this each of them is a
 * separate request on every navigation between tabs, because the frontend has
 * no query cache.
 *
 * Nothing here polls. The overview owns the one timer this page has, and calls
 * refresh as part of it, so there is a single answer on screen to what is
 * running rather than two that can disagree.
 */
export function ApplicationProvider({ children }: { children: ReactNode }) {
  const { orgId } = useOrganization();
  const { appGroupId, applicationId } = useParams<{ appGroupId: string; applicationId: string }>();

  const [application, setApplication] = useState<ApplicationDetailResponseModel | undefined>();
  const [counts, setCounts] = useState<ApplicationCounts>({});
  const [dimensionGroup, setDimensionGroup] = useState<DimensionGroupDetailResponseModel | undefined>();
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | undefined>();

  // Guards against a response for a previous application overwriting a newer
  // one when you move between applications quickly.
  const requestIdRef = useRef(0);

  const load = useCallback(async () => {
    if (!orgId || !appGroupId || !applicationId) return;
    const requestId = ++requestIdRef.current;

    // Counts come from the cheapest thing that knows them: a one-row page of
    // each list, read for its total rather than its contents. They need only
    // the ids in the URL, so they are in flight while the application loads
    // rather than queued behind it.
    const countRequests = Promise.allSettled([
      deploysApi.listDeploys({ orgId, appGroupId, applicationId, limit: 1 }),
      versionsApi.listVersions({ orgId, appGroupId, applicationId, limit: 1 }),
      secretsApi.listSecrets({ orgId, appGroupId, applicationId }),
    ]);

    try {
      const app = await applicationsApi.getApplication({ orgId, appGroupId, applicationId });
      if (requestId !== requestIdRef.current) return;
      setApplication(app);
      setError(undefined);
    } catch (err) {
      if (requestId !== requestIdRef.current) return;
      setError((err as Error).message);
    } finally {
      if (requestId === requestIdRef.current) setIsLoading(false);
    }

    const [deploys, versions, secrets] = await countRequests;
    if (requestId !== requestIdRef.current) return;

    setCounts((prev) => ({
      ...prev,
      deploys: deploys.status === 'fulfilled' ? deploys.value.pagination?.total : prev.deploys,
      versions: versions.status === 'fulfilled' ? versions.value.pagination?.total : prev.versions,
      secrets: secrets.status === 'fulfilled' ? (secrets.value ?? []).length : prev.secrets,
    }));
  }, [orgId, appGroupId, applicationId]);

  // The dimension group, which the application carries only as an id. Read
  // once for everything that needs it: the header wants its name, and every
  // deploy target drawn on any tab wants its value colors.
  const dimensionGroupId = application?.dimension_group_id;
  useEffect(() => {
    if (!orgId || !dimensionGroupId) return;
    let cancelled = false;
    dimensionGroupsApi
      .getDimensionGroup({ orgId, dimensionGroupId })
      .then((group) => {
        if (!cancelled) setDimensionGroup(group);
      })
      .catch(() => {
        // The header leaves the dimension group out and targets draw in the
        // neutral swatch. The page around them is about deploys, not about how
        // they are painted.
      });
    return () => {
      cancelled = true;
    };
  }, [orgId, dimensionGroupId]);

  const colorOf = useMemo(() => valueColorLookup(dimensionGroup?.config?.value_colors), [dimensionGroup]);

  // A different application means the old one's data must not linger on screen.
  useEffect(() => {
    setApplication(undefined);
    setCounts({});
    setDimensionGroup(undefined);
    setIsLoading(true);
    void load();
  }, [load]);

  // Steps are not a list endpoint: they are the step sequence the application
  // carries, so counting them is reading it.
  useEffect(() => {
    setCounts((prev) => ({ ...prev, steps: countSteps(application?.step_sequence_definition) }));
  }, [application?.step_sequence_definition]);

  if (!orgId || !appGroupId || !applicationId) {
    return <div className="py-8 text-center text-ui text-muted">Invalid application address.</div>;
  }

  return (
    <ApplicationContext.Provider
      value={{
        application,
        dimensionGroupName: dimensionGroup?.name,
        dimensionGroup,
        colorOf,
        counts,
        isLoading,
        error,
        refresh: load,
        orgId,
        appGroupId,
        applicationId,
      }}
    >
      {children}
    </ApplicationContext.Provider>
  );
}

export function useApplication(): ApplicationContextValue {
  const ctx = useContext(ApplicationContext);
  if (!ctx) throw new Error('useApplication must be used inside an application route');
  return ctx;
}

/**
 * How many steps a step sequence has, across every hook of its deploy side.
 *
 * The definition is free-form JSON on the application rather than a typed
 * model, so this walks it defensively: a sequence that is missing, malformed or
 * shaped differently counts as no steps rather than throwing inside a tab bar.
 */
export function countSteps(definition: unknown): number | undefined {
  const hooks = (definition as any)?.spec?.deploy?.hooks;
  if (!hooks || typeof hooks !== 'object') return undefined;

  let total = 0;
  for (const hook of Object.values(hooks as Record<string, any>)) {
    const steps = hook?.steps;
    if (Array.isArray(steps)) total += steps.length;
  }
  return total;
}

/** The name a step sequence gives itself, shown in the application header. */
export function sequenceName(definition: unknown): string | undefined {
  const name = (definition as any)?.name;
  return typeof name === 'string' && name.length > 0 ? name : undefined;
}
