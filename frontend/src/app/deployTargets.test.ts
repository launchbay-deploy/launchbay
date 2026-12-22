import { describe, expect, it } from 'vitest';
import {
  busyTargets,
  holdLabel,
  holdTitle,
  inDeclaredOrder,
  isTargetBusy,
  liveDeploysKey,
  applicationHolds,
  lockedTargets,
  targetHold,
  targetKey,
} from './deployTargets';

/**
 * A target that already has a deploy in flight cannot take another. Every
 * control that starts a deploy has to agree about which targets those are, or
 * one of them will offer a deploy the server is about to refuse.
 */

const deploy = (targets: Record<string, string>, status: string) =>
  ({ targets, status }) as Parameters<typeof busyTargets>[0][number];

describe('targetKey', () => {
  it('does not depend on the order the dimensions were written in', () => {
    expect(targetKey({ region: 'us-east', environment: 'prod' })).toBe(
      targetKey({ environment: 'prod', region: 'us-east' }),
    );
  });

  it('tells different targets apart', () => {
    expect(targetKey({ environment: 'prod' })).not.toBe(targetKey({ environment: 'dev' }));
    // One dimension is not the same target as two, even if they share a value.
    expect(targetKey({ environment: 'prod' })).not.toBe(
      targetKey({ environment: 'prod', region: 'us-east' }),
    );
  });
});

describe('busyTargets', () => {
  it('counts a target as busy while its deploy is unfinished', () => {
    const busy = busyTargets([
      deploy({ environment: 'prod' }, 'running'),
      deploy({ environment: 'staging' }, 'pending'),
      deploy({ environment: 'dev' }, 'accepted'),
    ]);

    expect(busy.size).toBe(3);
    expect(isTargetBusy(busy, { environment: 'prod' })).toBe(true);
  });

  it('counts a target being cancelled as still busy', () => {
    // Cancelling is not cancelled: the deploy is still working through the
    // step it is on, and a second deploy would race it.
    const busy = busyTargets([deploy({ environment: 'prod' }, 'cancelling')]);

    expect(isTargetBusy(busy, { environment: 'prod' })).toBe(true);
  });

  it('frees a target once its deploy has finished, however it ended', () => {
    const busy = busyTargets([
      deploy({ environment: 'prod' }, 'success'),
      deploy({ environment: 'staging' }, 'failure'),
      deploy({ environment: 'dev' }, 'cancelled'),
    ]);

    expect(busy.size).toBe(0);
  });

  it('keeps a target busy when an older deploy finished but a newer one runs', () => {
    const busy = busyTargets([
      deploy({ environment: 'prod' }, 'success'),
      deploy({ environment: 'prod' }, 'running'),
    ]);

    expect(isTargetBusy(busy, { environment: 'prod' })).toBe(true);
  });

  it('does not confuse two targets that share a dimension value', () => {
    const busy = busyTargets([
      deploy({ environment: 'prod', region: 'us-east' }, 'running'),
    ]);

    expect(isTargetBusy(busy, { environment: 'prod', region: 'us-east' })).toBe(true);
    expect(isTargetBusy(busy, { environment: 'prod', region: 'eu-west' })).toBe(false);
  });

  it('copes with no deploys and with a deploy that names no target', () => {
    expect(busyTargets([]).size).toBe(0);
    expect(busyTargets([deploy({}, 'running')]).size).toBe(1);
  });
});

describe('liveDeploysKey', () => {
  const live = (id: string, status: string, slot: string) => ({ id, status, targets: { environment: 'staging', slot } });

  it('changes when a deploy in flight finishes, so a preflight answer about it is asked again', () => {
    const before = liveDeploysKey([live('d1', 'running', 'a'), live('d0', 'success', 'b')]);
    const after = liveDeploysKey([live('d1', 'success', 'a'), live('d0', 'success', 'b')]);
    expect(after).not.toBe(before);
  });

  it('changes when one starts, or moves on to another status', () => {
    expect(liveDeploysKey([live('d1', 'pending', 'a')])).not.toBe(liveDeploysKey([live('d1', 'running', 'a')]));
    expect(liveDeploysKey([])).not.toBe(liveDeploysKey([live('d1', 'pending', 'a')]));
  });

  it('stays the same when nothing in flight changed, whatever the order or the finished deploys', () => {
    expect(liveDeploysKey([live('d1', 'running', 'a'), live('d2', 'pending', 'b'), live('d0', 'failure', 'a')])).toBe(
      liveDeploysKey([live('d2', 'pending', 'b'), live('d1', 'running', 'a')]),
    );
  });
});

describe('inDeclaredOrder', () => {
  // The dimension group's own order: dev before staging before prod.
  const declared = [
    { environment: 'dev', region: 'eu' },
    { environment: 'dev', region: 'us' },
    { environment: 'staging', region: 'eu' },
    { environment: 'prod', region: 'eu' },
    { environment: 'prod', region: 'us' },
  ];
  const self = (target: Record<string, string>) => target;
  const labels = (targets: Record<string, string>[]) =>
    targets.map((t) => `${t.environment}/${t.region ?? t.branch}`);

  it('puts targets in the order the dimension group declares them', () => {
    const arrived = [
      { environment: 'prod', region: 'us' },
      { environment: 'dev', region: 'us' },
      { environment: 'staging', region: 'eu' },
      { environment: 'dev', region: 'eu' },
    ];
    expect(labels(inDeclaredOrder(arrived, self, declared))).toEqual(['dev/eu', 'dev/us', 'staging/eu', 'prod/us']);
  });

  it('does not depend on the order a target writes its dimensions in', () => {
    const arrived = [
      { region: 'eu', environment: 'prod' },
      { region: 'eu', environment: 'dev' },
    ];
    expect(labels(inDeclaredOrder(arrived, self, declared))).toEqual(['dev/eu', 'prod/eu']);
  });

  it('puts targets with no declared place last, in the order they came', () => {
    const arrived = [
      { environment: 'dev', branch: 'b' },
      { environment: 'prod', region: 'eu' },
      { environment: 'dev', branch: 'a' },
      { environment: 'dev', region: 'eu' },
    ];
    expect(labels(inDeclaredOrder(arrived, self, declared))).toEqual(['dev/eu', 'prod/eu', 'dev/b', 'dev/a']);
  });

  it('leaves the list as it came when nothing is declared yet, and does not change the list it was given', () => {
    const arrived = [
      { environment: 'prod', region: 'eu' },
      { environment: 'dev', region: 'eu' },
    ];
    expect(inDeclaredOrder(arrived, self, [])).toEqual(arrived);
    inDeclaredOrder(arrived, self, declared);
    expect(labels(arrived)).toEqual(['prod/eu', 'dev/eu']);
  });
});

/**
 * A target a rollout has locked cannot take a deploy any more than one with a
 * deploy under way can, and every control that offers a deploy has to say so.
 */
describe('held targets', () => {
  const application = {
    locked_targets: [
      { targets: { environment: 'prod', region: 'eu' }, rollout_id: 'r-1' },
      { targets: { environment: 'staging', region: 'eu' }, rollout_id: 'r-1' },
    ],
  };
  const busy = busyTargets([deploy({ environment: 'dev', region: 'eu' }, 'running')]);
  const locked = lockedTargets(application);
  const holds = applicationHolds(application);

  it('reads the locks the application reports, whatever order a target writes its dimensions in', () => {
    expect(locked.get(targetKey({ region: 'eu', environment: 'prod' }))).toBe('r-1');
    expect(lockedTargets({}).size).toBe(0);
    expect(lockedTargets({ locked_targets: null }).size).toBe(0);
  });

  it('says a locked target is held by its rollout', () => {
    const hold = targetHold(busy, holds, { environment: 'prod', region: 'eu' });
    expect(hold).toEqual({ kind: 'rollout', rolloutId: 'r-1' });
    expect(holdLabel(hold!)).toBe('In rollout');
  });

  it('says a target with a deploy under way is deploying', () => {
    const hold = targetHold(busy, holds, { environment: 'dev', region: 'eu' });
    expect(hold).toEqual({ kind: 'deploying' });
    expect(holdLabel(hold!)).toBe('Deploying…');
  });

  it('says the deploy rather than the lock when a target has both', () => {
    const both = busyTargets([deploy({ environment: 'prod', region: 'eu' }, 'pending')]);
    expect(targetHold(both, holds, { environment: 'prod', region: 'eu' })).toEqual({ kind: 'deploying' });
  });

  it('says a frozen target is frozen, and why, before a rollout having it locked', () => {
    const freeze = { id: 'f-1', dimensions: { environment: ['prod'] }, reason: 'Christmas', created_by: 'alice' };
    const frozen = applicationHolds({ ...application, deploy_freezes: [freeze] });
    const hold = targetHold(busy, frozen, { environment: 'prod', region: 'eu' });
    expect(hold).toEqual({ kind: 'frozen', freeze });
    expect(holdLabel(hold!)).toBe('Frozen');
    expect(holdTitle(hold!)).toContain('alice: Christmas');
    expect(targetHold(busy, frozen, { environment: 'staging', region: 'eu' })?.kind).toBe('rollout');
    const both = busyTargets([deploy({ environment: 'prod', region: 'eu' }, 'pending')]);
    expect(targetHold(both, frozen, { environment: 'prod', region: 'eu' })).toEqual({ kind: 'deploying' });
  });

  it('holds nothing else', () => {
    expect(targetHold(busy, holds, { environment: 'prod', region: 'us' })).toBeUndefined();
  });
});
