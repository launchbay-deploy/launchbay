import type { RolloutDetailResponseModel } from '../generated/src/models';
import { isLive } from '../components/UI/StatusBadge';

/**
 * Rollouts, as the page needs them.
 *
 * A rollout takes one version to several deploy targets, and is the server's:
 * the page asks for one and then only watches. Nothing here creates a deploy.
 * What is here is the little the page decides for itself: which mode to
 * offer first, which rollouts are worth showing, and how to say how far one
 * has got. See "Rollout" in the backend glossary.
 */

/** How a rollout goes through its targets, as the API spells it. */
export type RolloutMode = 'one_at_a_time' | 'all_at_once';

/** The safe one: nobody should get every target at once without choosing it. */
export const DEFAULT_ROLLOUT_MODE: RolloutMode = 'one_at_a_time';

export const ROLLOUT_MODES: { mode: RolloutMode; label: string; title: string }[] = [
  {
    mode: 'one_at_a_time',
    label: 'One at a time',
    title: 'Each deploy finishes before the next starts, in the order listed. Ends at the first that does not succeed.',
  },
  {
    mode: 'all_at_once',
    label: 'All at once',
    title: 'Every deploy starts straight away and they run alongside each other.',
  },
];

const MODE_KEY = 'launchbay.rolloutMode';

/**
 * The mode last chosen for an application, in this browser. A convenience and
 * nothing more: storage that is missing, blocked or holds something else
 * gives the default.
 */
export function rememberedRolloutMode(
  applicationId: string,
  storage: Pick<Storage, 'getItem'> | undefined = safeStorage(),
): RolloutMode {
  try {
    const held = storage?.getItem(`${MODE_KEY}.${applicationId}`);
    return held === 'one_at_a_time' || held === 'all_at_once' ? held : DEFAULT_ROLLOUT_MODE;
  } catch {
    return DEFAULT_ROLLOUT_MODE;
  }
}

export function rememberRolloutMode(
  applicationId: string,
  mode: RolloutMode,
  storage: Pick<Storage, 'setItem'> | undefined = safeStorage(),
): void {
  try {
    storage?.setItem(`${MODE_KEY}.${applicationId}`, mode);
  } catch {
    // Not remembered, then.
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === 'undefined' ? undefined : localStorage;
  } catch {
    return undefined;
  }
}

/** Whether a rollout has not ended: it may still create or be waiting on a deploy. */
export function isUnfinished(rollout: { status: string }): boolean {
  return rollout.status === 'running' || rollout.status === 'stopping';
}

/** How long a rollout that has ended stays on the page, so how it ended is seen. */
export const ENDED_ROLLOUT_SHOWN_MS = 15 * 60 * 1000;

/**
 * Which of an application's rollouts the page shows, newest first as listed:
 * every one that has not ended, and the newest of all if it ended a moment
 * ago, so that someone who started a rollout and looked away finds out what
 * became of it rather than finding nothing.
 */
export function shownRollouts<T extends { status: string; finished?: Date }>(rollouts: T[], now: Date): T[] {
  return rollouts.filter((rollout, index) => {
    if (isUnfinished(rollout)) return true;
    return index === 0 && !!rollout.finished && now.getTime() - rollout.finished.getTime() < ENDED_ROLLOUT_SHOWN_MS;
  });
}

export interface RolloutProgress {
  /** How many deploy targets the rollout names. */
  total: number;
  /** How many it has finished with: deployed to, successfully or not, or refused. */
  done: number;
  /** The targets whose deploy is under way, in the rollout's order. */
  underWay: Record<string, string>[];
  /** How many deploy targets it has yet to start on. */
  waiting: number;
}

/** How far a rollout has got, from what has become of each of its targets. */
export function rolloutProgress(rollout: Pick<RolloutDetailResponseModel, 'targets'>): RolloutProgress {
  const progress: RolloutProgress = { total: rollout.targets.length, done: 0, underWay: [], waiting: 0 };
  for (const target of rollout.targets) {
    if (target.state === 'waiting') {
      progress.waiting += 1;
    } else if (target.state === 'started' && target.deploy && isLive(target.deploy.status)) {
      progress.underWay.push(target.targets);
    } else if (target.state !== 'not_reached') {
      progress.done += 1;
    }
  }
  return progress;
}

/** What a rollout's mode is called on the page. */
export function modeLabel(mode: string): string {
  return ROLLOUT_MODES.find((option) => option.mode === mode)?.label.toLowerCase() ?? mode;
}
