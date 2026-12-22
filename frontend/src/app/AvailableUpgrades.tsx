import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, ChevronDown, ChevronRight, CircleArrowUp } from 'lucide-react';
import { deploysApi, rolloutsApi } from '../api/config';
import { useApplication } from './ApplicationContext';
import { readApiError } from '../utils/apiError';
import type {
  ApplicationDetailResponseModel,
  DeployListResponseModel,
  VersionListResponseModel,
} from '../generated/src/models';
import {
  applicationHolds,
  busyTargets,
  holdLabel,
  holdTitle,
  inDeclaredOrder,
  targetHold,
  targetKey,
  type TargetHold,
} from './deployTargets';
import { Tag } from '../components/UI/Tag';
import { rememberRolloutMode, rememberedRolloutMode, type RolloutMode } from './rollout';
import { RolloutModeChoice } from './RolloutModeChoice';
import { classifyVersions, liveVersionIds, versionTypeIsSemver, type VersionTag } from './versionTags';
import { age, timeAgo } from '../utils/datetime';
import { visibleUpgrades } from './visibleUpgrades';

/** How many target rows a version shows before asking to be expanded. */
const ROWS_BEFORE_MORE = 6;

/** How many versions the panel lists before asking to be expanded. */
const VERSIONS_BEFORE_MORE = 10;

interface UpgradeTarget {
  target: Record<string, string>;
  label: string;
  from?: string;
  /** What the last deploy to this target did, and when. */
  health?: { state: 'ok' | 'failed'; at: Date };
  /** What keeps this target from taking a deploy now, if anything: one under way, a deploy freeze or a rollout's lock. */
  hold?: TargetHold;
}

interface UpgradeGroup {
  versionId: string;
  version: string;
  publishedAt?: Date;
  tags: VersionTag[];
  targets: UpgradeTarget[];
}

interface AvailableUpgradesProps {
  application: ApplicationDetailResponseModel;
  versions: VersionListResponseModel[];
  deploys: DeployListResponseModel[];
  /**
   * Every deploy target, in the order the dimension group declares them. That
   * is the order each version lists its targets in, and the order "deploy to
   * all" asks a rollout to take them in.
   */
  combinations: Record<string, string>[];
  /** Called once "deploy to all" has started its rollout. */
  onDeployed: () => void;
  basePath: string;
}

/**
 * Which versions are newer than what is live, and where they could go.
 *
 * The deploy matrix says what is where; this says what to do about it. They are
 * two readings of the same facts, and both are worth having on the page: the
 * matrix is organised by target and answers "what is running in prod", while
 * this is organised by version and answers "what is this release still waiting
 * to reach".
 *
 * The API decides what counts as an upgrade, since only it knows whether an
 * application compares versions by semver or by creation date.
 */
export function AvailableUpgrades({
  application,
  versions,
  deploys,
  combinations,
  onDeployed,
  basePath,
}: AvailableUpgradesProps) {
  const groups = useMemo(
    () => buildGroups(application, versions, deploys, combinations),
    [application, versions, deploys, combinations],
  );

  // The newest version is open; the rest are a list of headlines until asked
  // for. A release that is behind everywhere would otherwise push everything
  // else off the page.
  const [open, setOpen] = useState<Record<string, boolean>>({});

  // A release published while this page is open should open itself, rather
  // than arriving collapsed under whichever version used to be newest. Only
  // the first sighting of a version opens it, so a group someone has closed
  // stays closed through the next refresh.
  const newestId = groups[0]?.versionId;
  const [seen, setSeen] = useState<string | undefined>();
  if (newestId && newestId !== seen) {
    setSeen(newestId);
    setOpen((prev) => ({ ...prev, [newestId]: true }));
  }
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [showAllVersions, setShowAllVersions] = useState(false);

  if (groups.length === 0) return null;

  const versionList = showAllVersions
    ? { shown: groups, hidden: 0 }
    : visibleUpgrades(
        groups,
        liveVersionIds(application.current_deployed_versions),
        VERSIONS_BEFORE_MORE,
      );

  // The same version the "latest" tag marks, so the headline and the tag row
  // cannot contradict each other.
  const newest = application.latest_version?.version ?? groups[0].version;

  return (
    <section className="overflow-hidden rounded-panel border border-line bg-panel">
      <header className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
        <CircleArrowUp size={14} className="text-accent" />
        <h2 className="text-ui font-semibold text-ink">Available upgrades</h2>
        <span className="text-ui-sm text-muted">
          {groups.length} version{groups.length === 1 ? '' : 's'} newer than what is live · {newest} is
          latest
        </span>
      </header>

      {versionList.shown.map((group) => {
        const isOpen = Boolean(open[group.versionId]);
        const showAll = Boolean(expanded[group.versionId]);
        const rows = showAll ? group.targets : group.targets.slice(0, ROWS_BEFORE_MORE);
        const hidden = group.targets.length - rows.length;
        const Chevron = isOpen ? ChevronDown : ChevronRight;

        return (
          <div key={group.versionId}>
            <div className="flex flex-wrap items-center gap-2 bg-head px-4 py-1.5">
              <button
                type="button"
                onClick={() => setOpen((prev) => ({ ...prev, [group.versionId]: !isOpen }))}
                className="flex items-center gap-2 text-left"
                aria-expanded={isOpen}
              >
                <Chevron size={11} className="text-faint" />
                <span className="font-mono text-ui font-medium text-ink">{group.version}</span>
              </button>
              {group.tags.map((tag) => (
                <Tag key={tag.label} color={tag.color}>
                  {tag.label}
                </Tag>
              ))}
              {group.publishedAt && (
                <span className="text-ui-sm text-faint-2">published {timeAgo(group.publishedAt)}</span>
              )}
              <span className="flex-1" />
              <span className="text-ui-sm text-dim-2">
                {group.targets.length} target{group.targets.length === 1 ? '' : 's'} behind
              </span>
              <DeployToAll group={group} onDone={onDeployed} />
            </div>

            {isOpen &&
              rows.map((row) => (
                <div
                  key={targetKey(row.target)}
                  className="flex flex-wrap items-center gap-3 border-b border-line-soft px-4 py-1.5 last:border-b-0 hover:bg-row-alt"
                >
                  <span className="w-3" aria-hidden />
                  <span className="font-mono text-ui-sm text-dim">{row.label}</span>

                  <span className="flex items-center gap-1.5">
                    <span className="font-mono text-ui-sm text-faint-2">{row.from ?? '—'}</span>
                    <ArrowRight size={10} className="text-faint-2" />
                    <span className="font-mono text-ui-sm font-medium text-ink">{group.version}</span>
                  </span>

                  {row.health && (
                    <span className="flex items-center gap-1.5">
                      <span
                        className={`h-[5px] w-[5px] rounded-full ${row.health.state === 'ok' ? 'bg-ok' : 'bg-err'}`}
                        aria-hidden
                      />
                      <span className="text-ui-xs text-muted">
                        {row.health.state === 'ok' ? 'healthy' : 'failed'} · {age(row.health.at)}
                      </span>
                    </span>
                  )}

                  <span className="flex-1" />

                  {row.hold ? (
                    <span className="rounded-ui bg-chip px-2 py-0.5 text-ui-sm font-medium text-muted" title={holdTitle(row.hold)}>
                      {holdLabel(row.hold)}
                    </span>
                  ) : (
                    <Link
                      to={deployLink(basePath, group.versionId, row.target)}
                      className="rounded-ui bg-panel-2 px-2 py-0.5 text-ui-sm font-semibold text-accent-text hover:bg-hover"
                    >
                      Deploy
                    </Link>
                  )}
                </div>
              ))}

            {isOpen && hidden > 0 && (
              <button
                type="button"
                onClick={() => setExpanded((prev) => ({ ...prev, [group.versionId]: true }))}
                className="w-full px-4 py-1.5 pl-[28px] text-left text-ui-sm text-info-text hover:underline"
              >
                Show {hidden} more target{hidden === 1 ? '' : 's'}
              </button>
            )}
          </div>
        );
      })}

      {versionList.hidden > 0 && (
        <button
          type="button"
          onClick={() => setShowAllVersions(true)}
          className="w-full border-t border-line px-4 py-1.5 text-left text-ui-sm text-info-text hover:underline"
        >
          Show {versionList.hidden} more version{versionList.hidden === 1 ? '' : 's'}
        </button>
      )}
    </section>
  );
}

/**
 * Deploying one version everywhere it is missing.
 *
 * To several targets that is a rollout, which the server runs: the targets
 * that are behind, in the order they are listed, which is the order the
 * dimension group declares them, dev first and prod last. This only asks for
 * it. Once asked, the rollout is the server's, and the side column shows how
 * it is going to everyone, whether or not this page stays open.
 *
 * How is asked in the confirmation, since it depends on the release more than
 * on the application. One at a time, the default, has each deploy finish and
 * succeed before the next starts; all at once starts them all. The last
 * choice is remembered per application.
 *
 * The confirmation is there because the count is the whole point - moving a
 * release onto twelve production targets should be a decision, not a reflex.
 *
 * To one target it is a deploy, as it always was.
 */
function DeployToAll({ group, onDone }: { group: UpgradeGroup; onDone: () => void }) {
  const { orgId, appGroupId, applicationId } = useApplication();
  const [confirming, setConfirming] = useState(false);
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [mode, setMode] = useState<RolloutMode>(() => rememberedRolloutMode(applicationId));
  const chooseMode = (chosen: RolloutMode) => {
    setMode(chosen);
    rememberRolloutMode(applicationId, chosen);
  };

  // Targets with a deploy under way, or that another rollout has locked, are
  // not offered: the server would refuse them, and a count that included
  // them would promise more than it delivers.
  const deployable = group.targets.filter((row) => !row.hold);
  const count = deployable.length;
  const held = group.targets.length - count;

  const start = async () => {
    setStarting(true);
    setError(undefined);
    try {
      if (count === 1) {
        await deploysApi.createDeploy({
          orgId,
          appGroupId,
          applicationId,
          createDeployRequestModel: { version_id: group.versionId, targets: deployable[0].target },
        });
      } else {
        // The server refuses the rollout whole if any target would be refused
        // a deploy, and says which and why.
        await rolloutsApi.createRollout({
          orgId,
          appGroupId,
          applicationId,
          createRolloutRequestModel: {
            version_id: group.versionId,
            targets: deployable.map((row) => row.target),
            mode,
          },
        });
      }
      setConfirming(false);
      onDone();
    } catch (err) {
      setError(await readApiError(err));
      // What refused it may have changed what is offered.
      onDone();
    } finally {
      setStarting(false);
    }
  };

  if (!confirming) {
    return (
      <button
        type="button"
        onClick={() => setConfirming(true)}
        disabled={count === 0}
        className="flex items-center gap-1 rounded-ui bg-panel-2 px-2 py-0.5 text-ui-sm font-medium text-dim hover:bg-hover hover:text-ink disabled:opacity-50"
        title={
          count === 0
            ? 'Every target that is behind is already deploying or in a rollout'
            : `Deploy ${group.version} to every target that is behind and free`
        }
      >
        {count === 0 ? 'All under way' : 'Deploy to all'}
      </button>
    );
  }

  return (
    <span className="flex flex-wrap items-center justify-end gap-1.5">
      {error ? (
        <span role="alert" className="max-w-[520px] text-ui-sm text-err-text">
          {error}
        </span>
      ) : (
        <span className="text-ui-sm text-muted">
          Deploy {group.version} to {count} target{count === 1 ? '' : 's'}?
          {held > 0 && ` ${held} already under way.`}
        </span>
      )}
      {/* With one target there is nothing to put in order. */}
      {count > 1 && <RolloutModeChoice mode={mode} onChange={chooseMode} disabled={starting} />}
      <button
        type="button"
        onClick={() => void start()}
        disabled={count === 0 || starting}
        className="rounded-ui bg-accent px-2 py-0.5 text-ui-sm font-semibold text-accent-ink hover:brightness-105 disabled:opacity-60"
      >
        {starting ? 'Starting…' : error ? 'Try again' : `Deploy ${count}`}
      </button>
      <button
        type="button"
        onClick={() => {
          setConfirming(false);
          setError(undefined);
        }}
        disabled={starting}
        className="rounded-ui px-1.5 py-0.5 text-ui-sm text-faint hover:text-ink"
      >
        {error ? 'Close' : 'Cancel'}
      </button>
    </span>
  );
}

function deployLink(basePath: string, versionId: string, target?: Record<string, string>): string {
  const params = new URLSearchParams({ version: versionId });
  if (target) params.set('target', targetKey(target));
  return `${basePath}/new-deploy?${params.toString()}`;
}

/**
 * Turns the API's upgrade list into one group per version.
 *
 * available_upgrades already answers the hard question - which newer versions
 * could go to which targets - so this only adds what each target is coming
 * from, how that target is doing, and when the version was published.
 */
function buildGroups(
  application: ApplicationDetailResponseModel,
  versions: VersionListResponseModel[],
  deploys: DeployListResponseModel[],
  combinations: Record<string, string>[],
): UpgradeGroup[] {
  const upgrades = application.available_upgrades ?? [];
  if (upgrades.length === 0) return [];

  const liveVersion = new Map<string, string>();
  for (const current of application.current_deployed_versions ?? []) {
    liveVersion.set(targetKey(current.dimensions), current.version);
  }

  const newestDeploy = new Map<string, DeployListResponseModel>();
  for (const deploy of deploys) {
    const key = targetKey(deploy.targets ?? {});
    const held = newestDeploy.get(key);
    if (!held || deploy.started > held.started) newestDeploy.set(key, deploy);
  }

  // A target already deploying, frozen, or that a rollout has locked, cannot
  // take another deploy, so nothing here offers one.
  const busy = busyTargets(deploys);
  const holds = applicationHolds(application);

  const publishedAt = new Map<string, Date>();
  for (const version of versions) publishedAt.set(version.id, version.created_at);

  // Newest first, which is the order the API lists upgrades in and the order
  // someone reads them: the newest release is the one being rolled out.
  const groups = upgrades.map((upgrade) => {
    // The API lists a version's targets in no particular order. The declared
    // order is the one a rollout goes in, so it is the one shown and the one
    // "deploy to all" follows.
    const declared = inDeclaredOrder(upgrade.dimension_combinations ?? [], (target) => target, combinations);
    const targets: UpgradeTarget[] = declared.map((target) => {
      const key = targetKey(target);
      const deploy = newestDeploy.get(key);
      const health =
        deploy && deploy.finished
          ? {
              state: deploy.status === 'failure' ? ('failed' as const) : ('ok' as const),
              at: deploy.finished,
            }
          : undefined;

      return {
        target,
        label: Object.entries(target)
          .sort(([a], [b]) => a.localeCompare(b))
          .map(([, value]) => value)
          .join(' · '),
        from: liveVersion.get(key),
        health,
        hold: targetHold(busy, holds, target),
      };
    });

    return {
      versionId: upgrade.version_id,
      version: upgrade.version,
      publishedAt: publishedAt.get(upgrade.version_id),
      targets,
    };
  });

  // Which version is newest, and whether a string is a prerelease, is decided
  // in one place for the whole app, from the application's own answer rather
  // than from the order the version list happens to arrive in.
  const classified = classifyVersions({
    versions: versions.map((v) => ({ id: v.id, version: v.version })),
    latestVersionId: application.latest_version?.version_id,
    liveVersionIds: liveVersionIds(application.current_deployed_versions),
    usesSemver: versionTypeIsSemver(application),
  });

  return groups.map((group) => ({
    ...group,
    tags: classified.get(group.versionId) ?? [],
  }));
}
