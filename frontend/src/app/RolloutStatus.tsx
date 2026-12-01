import { useState } from 'react';
import type { ColorOf } from './useValueColors';
import { rolloutsApi } from '../api/config';
import type { RolloutDetailResponseModel, RolloutTargetResponseModel } from '../generated/src/models';
import { ValueChip } from '../components/UI/ValueChip';
import { isLive } from '../components/UI/StatusBadge';
import { readApiError } from '../utils/apiError';
import { isUnfinished, modeLabel, rolloutProgress } from './rollout';

/**
 * How a rollout is going, in the side column.
 *
 * A rollout is the server's: it goes on whether or not anyone is looking, so
 * this is where whoever opens the page finds it - their own, or someone
 * else's - and where it can be stopped.
 *
 * Stopping a rollout and aborting a deploy are two things and are kept apart:
 * stop starts no more deploys and lets the one under way finish, which is
 * shown, with its own Abort, just below.
 */
export function RolloutStatus({
  rollout,
  orgId,
  appGroupId,
  applicationId,
  colorOf,
  onChanged,
}: {
  rollout: RolloutDetailResponseModel;
  orgId: string;
  appGroupId: string;
  applicationId: string;
  colorOf: ColorOf;
  onChanged: () => void;
}) {
  const [stopping, setStopping] = useState(false);
  const [error, setError] = useState<string | undefined>();

  const progress = rolloutProgress(rollout);
  const unfinished = isUnfinished(rollout);
  // An all-at-once rollout has created every deploy it will: nothing to stop.
  const stoppable = rollout.status === 'running' && rollout.mode === 'one_at_a_time';

  const stop = async () => {
    setStopping(true);
    setError(undefined);
    try {
      await rolloutsApi.stopRollout({ orgId, appGroupId, applicationId, rolloutId: rollout.id });
      onChanged();
    } catch (err) {
      setError(await readApiError(err, 'The server refused to stop it.'));
    } finally {
      setStopping(false);
    }
  };

  return (
    <section className="flex flex-col gap-2 border-b border-line bg-head px-4 py-3" aria-label={`Rollout of ${rollout.version}`}>
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="font-mono text-ui-2xs uppercase text-dim-2">Rollout</span>
        <span className="font-mono text-ui font-medium text-ink">{rollout.version}</span>
        <span className="text-ui-xs text-muted">{modeLabel(rollout.mode)}</span>
        <span className="flex-1" />
        <StatusPill status={rollout.status} />
      </div>

      <div className="flex flex-wrap items-center gap-1" aria-hidden>
        {rollout.targets.map((target, index) => (
          <span
            key={index}
            title={`${targetLabel(target.targets)}: ${targetSaying(target)}`}
            className={`h-1.5 min-w-3 flex-1 rounded-full ${TARGET_BAR[targetLook(target)]}`}
          />
        ))}
      </div>

      <div className="flex flex-wrap items-center gap-1.5 text-ui-sm text-muted">
        <span className="font-mono text-dim">
          {progress.done} of {progress.total}
        </span>
        <span>done</span>
        {unfinished && progress.underWay.length === 1 && (
          <>
            <span className="text-faintest">·</span>
            <span>now</span>
            <TargetChips target={progress.underWay[0]} colorOf={colorOf} />
          </>
        )}
        {unfinished && progress.underWay.length > 1 && (
          <>
            <span className="text-faintest">·</span>
            <span>{progress.underWay.length} under way</span>
          </>
        )}
        <span className="flex-1" />
        {stoppable && (
          <button
            type="button"
            onClick={() => void stop()}
            disabled={stopping}
            className="h-[22px] rounded-ui border border-line bg-panel-2 px-2 text-[11px] font-medium text-dim hover:bg-hover hover:text-ink disabled:opacity-60"
            title="Start no more deploys. The one under way runs to its end, and the targets after it are left as they are."
          >
            {stopping ? 'Stopping…' : 'Stop rollout'}
          </button>
        )}
      </div>

      {rollout.status === 'stopping' && (
        <p className="text-ui-sm text-muted">
          Stopped by {rollout.stopped_by}. It starts nothing more, and ends when the deploy under way has finished.
        </p>
      )}
      {!unfinished && rollout.ended_reason && (
        <p role="status" className={`text-ui-sm ${rollout.status === 'failed' ? 'text-err-text' : 'text-muted'}`}>
          {sentence(rollout.ended_reason)}
        </p>
      )}
      {error && (
        <p role="alert" className="text-ui-sm text-err-text">
          {error}
        </p>
      )}
    </section>
  );
}

type TargetLook = 'ok' | 'failed' | 'underWay' | 'waiting' | 'notReached';

const TARGET_BAR: Record<TargetLook, string> = {
  ok: 'bg-ok',
  failed: 'bg-err',
  underWay: 'bg-info',
  waiting: 'bg-faintest',
  notReached: 'bg-line',
};

function targetLook(target: RolloutTargetResponseModel): TargetLook {
  if (target.state === 'waiting') return 'waiting';
  if (target.state === 'not_reached') return 'notReached';
  if (target.state === 'refused' || !target.deploy) return 'failed';
  if (isLive(target.deploy.status)) return 'underWay';
  return target.deploy.status === 'success' ? 'ok' : 'failed';
}

function targetSaying(target: RolloutTargetResponseModel): string {
  switch (target.state) {
    case 'waiting':
      return 'waiting for its turn';
    case 'not_reached':
      return 'not reached';
    case 'refused':
      return `refused: ${target.refused_reason ?? ''}`;
    default:
      return target.deploy ? `deploy ${target.deploy.status}` : 'its deploy has been deleted';
  }
}

function targetLabel(target: Record<string, string>): string {
  return Object.entries(target)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([, value]) => value)
    .join(' · ');
}

/** The API's reasons start in lower case, to be read after a status; here one stands alone. */
function sentence(reason: string): string {
  return reason.charAt(0).toUpperCase() + reason.slice(1);
}

function TargetChips({ target, colorOf }: { target: Record<string, string>; colorOf: ColorOf }) {
  return (
    <span className="flex flex-wrap items-center gap-1">
      {Object.entries(target)
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([dimension, value]) => (
          <ValueChip key={dimension} value={value} color={colorOf(dimension, value)} />
        ))}
    </span>
  );
}

const PILL: Record<string, { tone: string; dot: string }> = {
  running: { tone: 'bg-info-bg text-info-text', dot: 'bg-info' },
  stopping: { tone: 'bg-chip text-muted', dot: 'bg-faint' },
  stopped: { tone: 'bg-chip text-muted', dot: 'bg-faint' },
  succeeded: { tone: 'bg-ok-bg text-ok', dot: 'bg-ok' },
  failed: { tone: 'bg-err-bg text-err', dot: 'bg-err' },
};

function StatusPill({ status }: { status: string }) {
  const look = PILL[status] ?? PILL.stopped;
  return (
    <span className={`flex items-center gap-1.5 rounded-full px-2 py-0.5 ${look.tone}`}>
      <span className={`h-1.5 w-1.5 rounded-full ${look.dot}`} aria-hidden />
      <span className="text-ui-xs font-medium">{status}</span>
    </span>
  );
}
