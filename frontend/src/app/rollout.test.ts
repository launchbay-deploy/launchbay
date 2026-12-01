import { describe, expect, it } from 'vitest';
import {
  ENDED_ROLLOUT_SHOWN_MS,
  isUnfinished,
  rememberRolloutMode,
  rememberedRolloutMode,
  rolloutProgress,
  shownRollouts,
} from './rollout';

describe('the remembered mode', () => {
  function storage(initial: Record<string, string> = {}) {
    const held = new Map(Object.entries(initial));
    return {
      getItem: (key: string) => held.get(key) ?? null,
      setItem: (key: string, value: string) => void held.set(key, value),
    };
  }

  it('is one at a time until someone chooses otherwise', () => {
    expect(rememberedRolloutMode('app-1', storage())).toBe('one_at_a_time');
  });

  it('is what was last chosen for that application, and only that one', () => {
    const store = storage();
    rememberRolloutMode('app-1', 'all_at_once', store);
    expect(rememberedRolloutMode('app-1', store)).toBe('all_at_once');
    expect(rememberedRolloutMode('app-2', store)).toBe('one_at_a_time');
  });

  it('falls back to one at a time when storage is broken or holds something else', () => {
    expect(rememberedRolloutMode('app-1', storage({ 'launchbay.rolloutMode.app-1': 'sideways' }))).toBe('one_at_a_time');
    const broken = {
      getItem: () => {
        throw new Error('blocked');
      },
      setItem: () => {
        throw new Error('blocked');
      },
    };
    expect(rememberedRolloutMode('app-1', broken)).toBe('one_at_a_time');
    expect(() => rememberRolloutMode('app-1', 'all_at_once', broken)).not.toThrow();
  });
});

/**
 * The side column shows the rollouts worth looking at: the ones still going,
 * and one that has only just ended.
 */
describe('shownRollouts', () => {
  const now = new Date('2026-11-12T12:00:00Z');
  const ago = (ms: number) => new Date(now.getTime() - ms);
  const rollout = (id: string, status: string, finished?: Date) => ({ id, status, finished });
  const ids = (list: { id: string }[]) => list.map((r) => r.id);

  it('shows every rollout that has not ended', () => {
    const list = [rollout('c', 'running'), rollout('b', 'succeeded', ago(60 * 60 * 1000)), rollout('a', 'stopping')];
    expect(ids(shownRollouts(list, now))).toEqual(['c', 'a']);
  });

  it('shows the newest one for a while after it has ended, however it ended', () => {
    for (const status of ['succeeded', 'failed', 'stopped']) {
      expect(ids(shownRollouts([rollout('a', status, ago(60 * 1000))], now))).toEqual(['a']);
    }
  });

  it('but not for ever, and not an older one that ended', () => {
    expect(shownRollouts([rollout('a', 'failed', ago(ENDED_ROLLOUT_SHOWN_MS + 1))], now)).toEqual([]);
    const list = [rollout('b', 'running'), rollout('a', 'failed', ago(60 * 1000))];
    expect(ids(shownRollouts(list, now))).toEqual(['b']);
  });

  it('tells a rollout that has ended from one that has not', () => {
    expect(isUnfinished({ status: 'running' })).toBe(true);
    expect(isUnfinished({ status: 'stopping' })).toBe(true);
    for (const status of ['stopped', 'succeeded', 'failed']) expect(isUnfinished({ status })).toBe(false);
  });
});

/** "2 of 5", and which target is under way. */
describe('rolloutProgress', () => {
  type Target = Parameters<typeof rolloutProgress>[0]['targets'][number];
  const target = (env: string, state: string, deployStatus?: string): Target =>
    ({
      targets: { env },
      state,
      deploy: deployStatus ? { id: `d-${env}`, status: deployStatus } : undefined,
    }) as Target;

  it('counts what a one-at-a-time rollout has finished with, and names the target under way', () => {
    const progress = rolloutProgress({
      targets: [
        target('dev', 'started', 'success'),
        target('staging', 'started', 'running'),
        target('prod', 'waiting'),
      ],
    });
    expect(progress).toEqual({ total: 3, done: 1, underWay: [{ env: 'staging' }], waiting: 1 });
  });

  it('counts a failed or cancelled deploy and a refused target as finished with', () => {
    const progress = rolloutProgress({
      targets: [target('dev', 'started', 'failure'), target('staging', 'refused'), target('prod', 'started', 'cancelled')],
    });
    expect(progress).toMatchObject({ done: 3, underWay: [], waiting: 0 });
  });

  it('does not count what a rollout that ended early never reached', () => {
    const progress = rolloutProgress({
      targets: [target('dev', 'started', 'failure'), target('staging', 'not_reached'), target('prod', 'not_reached')],
    });
    expect(progress).toMatchObject({ total: 3, done: 1, waiting: 0 });
  });

  it('has every target under way at once in an all-at-once rollout', () => {
    const progress = rolloutProgress({
      targets: [target('dev', 'started', 'pending'), target('prod', 'started', 'running')],
    });
    expect(progress.underWay).toEqual([{ env: 'dev' }, { env: 'prod' }]);
  });

  it('counts a started target whose deploy has since been deleted as finished with', () => {
    expect(rolloutProgress({ targets: [target('dev', 'started')] })).toMatchObject({ done: 1, underWay: [] });
  });
});
