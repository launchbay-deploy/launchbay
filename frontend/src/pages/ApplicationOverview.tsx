import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { RefreshCw } from 'lucide-react';
import { applicationsApi, deploysApi, dimensionGroupsApi, rolloutsApi, versionsApi } from '../api/config';
import type {
  DeployListResponseModel,
  OpenValueListResponseModel,
  RolloutDetailResponseModel,
  VersionListResponseModel,
} from '../generated/src/models';
import { useApplication } from '../app/ApplicationContext';
import { useApplicationGroups } from '../contexts/ApplicationGroupsContext';
import { DeploymentMatrix } from '../app/DeploymentMatrix';
import { NewDeployModal } from '../app/NewDeployModal';
import { AvailableUpgrades } from '../app/AvailableUpgrades';
import { RecentDeploys } from '../app/RecentDeploys';
import { applicationHolds } from '../app/deployTargets';
import { LiveDeployPanel } from '../app/LiveDeployPanel';
import { isUnfinished, shownRollouts } from '../app/rollout';
import { rotatingDimensionOf } from '../app/rotationChoice';
import {
  fixedTargetCounts,
  openDimensionsByTarget,
  summariseOpenTargets,
  withoutOpenValuedUpgrades,
  type OpenDimensionsByTarget,
} from '../app/openTargets';
import { isLive } from '../components/UI/StatusBadge';
import { useOrgPath } from '../org/OrganizationContext';
import { timeAgo } from '../utils/datetime';

/**
 * How many deploys the overview reads.
 *
 * Enough to fill the recent list, to find which targets last failed, and to
 * catch anything in flight. Deeper history is the Deploys tab's job.
 */
const DEPLOY_WINDOW = 100;

/**
 * How many rollouts to read, newest first. Far more than are ever unfinished
 * at once, so that one still running is not missed behind newer ones that
 * have ended.
 */
const ROLLOUT_WINDOW = 100;

/** How many versions to read, for the publication dates on upgrades and the deploy dialog. */
const VERSION_WINDOW = 100;

/** How often the deploy list is re-read while any deploy or rollout is unfinished. */
const POLL_MS = 5000;

/**
 * What an application looks like right now: a few numbers, which version is
 * live on each of its deploy targets, what has been deployed lately, and what
 * is happening at this moment.
 */
export default function ApplicationOverview() {
  const { application, dimensionGroupName, dimensionGroup, colorOf, counts, orgId, appGroupId, applicationId, refresh } =
    useApplication();
  const orgPath = useOrgPath();
  const { groups } = useApplicationGroups();
  const location = useLocation();
  const navigate = useNavigate();
  const [search] = useSearchParams();

  const [combinations, setCombinations] = useState<Record<string, string>[]>([]);
  const [dimensions, setDimensions] = useState<string[]>([]);
  const [openDimensions, setOpenDimensions] = useState<OpenDimensionsByTarget>(new Map());
  const [openValues, setOpenValues] = useState<OpenValueListResponseModel[]>([]);
  const [deploys, setDeploys] = useState<DeployListResponseModel[]>([]);
  const [rollouts, setRollouts] = useState<RolloutDetailResponseModel[]>([]);
  const [versions, setVersions] = useState<VersionListResponseModel[]>([]);
  // When the deploy list was last read, which is what "checked" reports.
  const [checkedAt, setCheckedAt] = useState(() => new Date());
  const [error, setError] = useState<string | undefined>();

  const basePath = orgPath(`application-groups/${appGroupId}/applications/${applicationId}`);
  const dimensionGroupId = application?.dimension_group_id;

  useEffect(() => {
    if (!dimensionGroupId) return;
    let cancelled = false;

    (async () => {
      try {
        const valid = await dimensionGroupsApi.getAllValidCombinations({ orgId, dimensionGroupId });
        if (cancelled) return;
        const listed = (valid.combinations as Record<string, string>[]) ?? [];
        setCombinations(listed);
        setDimensions(valid.dimensions ?? []);
        setOpenDimensions(openDimensionsByTarget(listed, valid.open_dimensions));
      } catch (err) {
        if (!cancelled) setError('Could not load this application’s deploy targets. ' + (err as Error).message);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [orgId, dimensionGroupId]);

  // The rollouts worth showing, each with its targets: the ones that have not
  // ended, and the newest if it only just did. A rollout is the server's, so
  // this is read, never remembered: whoever opens the page sees the same.
  const loadRollouts = useCallback(async () => {
    const page = await rolloutsApi.listRollouts({ orgId, appGroupId, applicationId, limit: ROLLOUT_WINDOW });
    return Promise.all(
      shownRollouts(page.data ?? [], new Date()).map((rollout) =>
        rolloutsApi.getRollout({ orgId, appGroupId, applicationId, rolloutId: rollout.id }),
      ),
    );
  }, [orgId, appGroupId, applicationId]);

  const loadDeploys = useCallback(async () => {
    try {
      // Open values are re-read with the deploys: a deploy to a new one adds
      // it, and both feed the matrix's summary of open-valued targets.
      const [page, values, shown] = await Promise.all([
        deploysApi.listDeploys({ orgId, appGroupId, applicationId, limit: DEPLOY_WINDOW }),
        applicationsApi.listOpenValues({ orgId, appGroupId, applicationId }).catch(() => undefined),
        loadRollouts().catch(() => undefined),
      ]);
      setDeploys(page.data ?? []);
      if (values) setOpenValues(values);
      // Kept as they were when they cannot be read: a rollout that vanished
      // from the page for one failed request would look like one that ended.
      if (shown) setRollouts(shown);
      setCheckedAt(new Date());
    } catch {
      // The rest of the page is still worth showing. A deploy list that could
      // not be read leaves the matrix without failure marks and the recent
      // list empty, both of which say less rather than something untrue.
    }
  }, [orgId, appGroupId, applicationId, loadRollouts]);

  useEffect(() => {
    void loadDeploys();
  }, [loadDeploys]);

  // Versions, for when each upgrade was published. Read when the page opens
  // and again on refresh, which is how a version published since shows up.
  // Only the newest request may set them, so a slow answer for an application
  // left behind never lands on this one.
  const versionsRequestIdRef = useRef(0);
  const loadVersions = useCallback(async () => {
    const requestId = ++versionsRequestIdRef.current;
    try {
      const page = await versionsApi.listVersions({ orgId, appGroupId, applicationId, limit: VERSION_WINDOW });
      if (requestId === versionsRequestIdRef.current) setVersions(page.data ?? []);
    } catch {
      // Upgrades still list without a published date.
    }
  }, [orgId, appGroupId, applicationId]);

  useEffect(() => {
    void loadVersions();
  }, [loadVersions]);

  // One list, one poll. Everything that moves on this page - the matrix's
  // deploying cells, the recent list, the side column - is derived from it, so
  // they cannot disagree with each other about what is running.
  const live = useMemo(() => deploys.filter((deploy) => isLive(deploy.status)), [deploys]);
  const openSummaries = useMemo(
    () => summariseOpenTargets({ openDimensions, openValues, deploys }),
    [openDimensions, openValues, deploys],
  );
  // A one-at-a-time rollout has moments with no deploy under way, between one
  // finishing and the next being created, and the page has to keep looking
  // through them.
  const anythingLive = live.length > 0 || rollouts.some(isUnfinished);

  // Held in a ref so re-reading the list does not restart the timer.
  const refreshApplication = useRef(refresh);
  refreshApplication.current = refresh;

  useEffect(() => {
    if (!anythingLive) return;
    const timer = setInterval(() => {
      void loadDeploys();
      // The application carries which version is live per target, which is what
      // the matrix turns green when a deploy finishes.
      void refreshApplication.current();
    }, POLL_MS);
    return () => clearInterval(timer);
  }, [anythingLive, loadDeploys]);

  const onChanged = useCallback(async () => {
    await Promise.all([loadDeploys(), refreshApplication.current()]);
  }, [loadDeploys]);

  // Everything the page reads, read again: what polling does while something
  // is running, plus the versions, for whoever wants to see what changed
  // without reloading the page.
  const [refreshing, setRefreshing] = useState(false);
  const refreshAll = useCallback(async () => {
    setRefreshing(true);
    try {
      await Promise.all([onChanged(), loadVersions()]);
    } finally {
      setRefreshing(false);
    }
  }, [onChanged, loadVersions]);

  // With open dimensions, a fixed part such as dev is not a target and each
  // branch under it is one the matrix summarises, so both numbers count only
  // the targets that are a combination of their own.
  const { live: liveTargets, valid: validTargets } =
    openDimensions.size > 0
      ? fixedTargetCounts(combinations, openDimensions, application?.current_deployed_versions ?? [])
      : { live: application?.current_deployed_versions?.length ?? 0, valid: combinations.length };

  // Previews are behind by design; the upgrades panel is about the rest.
  const upgradesApplication = useMemo(
    () =>
      application && openDimensions.size > 0
        ? {
            ...application,
            available_upgrades: withoutOpenValuedUpgrades(application.available_upgrades ?? [], openDimensions),
          }
        : application,
    [application, openDimensions],
  );

  const lastDeploy = useMemo(() => {
    let newest: DeployListResponseModel | undefined;
    for (const deploy of deploys) {
      if (!newest || deploy.started > newest.started) newest = deploy;
    }
    return newest;
  }, [deploys]);

  if (!application) return null;

  // The deploy form is a dialog over this page rather than a page of its own,
  // so that what is already live stays on screen while targets are picked. It
  // is still a route: a link to it from anywhere lands here with it open.
  const composing = location.pathname.endsWith('/new-deploy');
  const subtitle = [
    application.name,
    groups.find((g) => g.id === appGroupId)?.name,
    dimensionGroupName,
  ]
    .filter(Boolean)
    .join(' · ');

  return (
    <div className="-mx-5 -my-5 flex flex-1 flex-col xl:flex-row">
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex flex-wrap border-b border-line">
          <Metric
            label="Live targets"
            value={String(liveTargets)}
            aside={validTargets ? `of ${validTargets}` : undefined}
          />
          <Metric
            label="Last deploy"
            value={lastDeploy ? timeAgo(lastDeploy.started) : '—'}
            aside={lastDeploy?.version}
          />
          <Metric label="Versions" value={counts.versions === undefined ? '—' : counts.versions.toLocaleString('en-US')} />
          <Metric label="Deploys" value={counts.deploys === undefined ? '—' : counts.deploys.toLocaleString('en-US')} />
          <div className="flex items-center gap-2 px-5 py-3">
            <span className="font-mono text-ui-xs text-faint-2">checked {timeAgo(checkedAt)}</span>
            <button
              type="button"
              onClick={() => void refreshAll()}
              disabled={refreshing}
              className="rounded-ui p-1 text-faint hover:bg-hover hover:text-ink disabled:cursor-default disabled:opacity-60"
              aria-label="Refresh"
              title="Refresh deploys, versions and live versions"
            >
              <RefreshCw size={14} className={refreshing ? 'animate-spin' : undefined} />
            </button>
          </div>
        </div>

        <div className="flex flex-col gap-4 px-5 py-5">
          {error && (
            <p role="alert" className="rounded-panel border border-err-border bg-err-bg px-3 py-2 text-ui text-err-text">
              {error}
            </p>
          )}

          {/* Two readings of the same facts, deliberately both here: this one
              is organised by version and says what a release is still waiting
              to reach, the matrix is organised by target. */}
          <AvailableUpgrades
            application={upgradesApplication ?? application}
            versions={versions}
            deploys={deploys}
            combinations={combinations}
            onDeployed={() => void onChanged()}
            basePath={basePath}
          />

          {dimensions.length > 0 && (
            <DeploymentMatrix
              application={application}
              combinations={combinations}
              dimensions={dimensions}
              deploys={deploys}
              openDimensions={openDimensions}
              openSummaries={openSummaries}
              colorOf={colorOf}
              basePath={basePath}
            />
          )}

          <RecentDeploys
            deploys={deploys}
            total={counts.deploys}
            colorOf={colorOf}
            basePath={basePath}
            holds={applicationHolds(application)}
          />
        </div>
      </div>

      <NewDeployModal
        open={composing}
        onClose={() => navigate(basePath)}
        application={application}
        combinations={combinations}
        dimensions={dimensions}
        deploys={deploys}
        openDimensions={openDimensions}
        openValues={openValues}
        rotatingDimension={rotatingDimensionOf(dimensionGroup?.config)}
        versions={versions}
        colorOf={colorOf}
        orgId={orgId}
        appGroupId={appGroupId}
        applicationId={applicationId}
        subtitle={subtitle}
        stepCount={counts.steps}
        prefill={{ target: search.get('target') ?? undefined, version: search.get('version') ?? undefined }}
        onDeployed={onChanged}
      />

      <LiveDeployPanel
        live={live}
        rollouts={rollouts}
        orgId={orgId}
        appGroupId={appGroupId}
        applicationId={applicationId}
        colorOf={colorOf}
        basePath={basePath}
        onChanged={onChanged}
      />
    </div>
  );
}

function Metric({ label, value, aside }: { label: string; value: string; aside?: string }) {
  return (
    <div className="flex min-w-[170px] flex-1 flex-col gap-1 border-r border-line-soft px-5 py-3 last:border-r-0">
      <span className="text-[11px] text-muted">{label}</span>
      <span className="flex items-baseline gap-2">
        <span className="font-mono text-metric font-medium text-ink">{value}</span>
        {aside && <span className="font-mono text-[11px] text-faint">{aside}</span>}
      </span>
    </div>
  );
}
