import { describe, expect, it } from 'vitest';
import type { DeployListResponseModel, OpenValueListResponseModel } from '../generated/src/models';
import { targetKey } from './deployTargets';
import {
  activeValues,
  completeTargets,
  openDimensionsToFill,
  openDimensionsByTarget,
  openValueProblem,
  openValueProblemFor,
  splitTarget,
  fixedTargetCounts,
  withoutOpenValuedUpgrades,
  summariseOpenTargets,
} from './openTargets';

/**
 * Deploy targets that carry open values. The grid and the dialog both know a
 * deploy target only by its fixed part (dev), from the valid combinations;
 * these are how that fixed part grows its open values (dev, branch=x).
 */

const combinations = [{ environment: 'dev' }, { environment: 'prod' }];
const openDimensions = [['branch'], null];

function value(
  name: string,
  overrides: Partial<OpenValueListResponseModel> = {},
  dimension = 'branch',
): OpenValueListResponseModel {
  return {
    id: name,
    dimension,
    value: name,
    status: 'active',
    created_at: new Date('2026-09-01T00:00:00Z'),
    updated_at: new Date('2026-09-01T00:00:00Z'),
    current_versions: [
      {
        targets: { environment: 'dev', [dimension]: name },
        version: '1.0.0',
        version_id: 'v1',
        deploy_id: `d-${name}`,
        since: new Date('2026-09-01T00:00:00Z'),
      },
    ],
    ...overrides,
  };
}

function deploy(targets: Record<string, string>, status: string, started: string): DeployListResponseModel {
  return { id: `${targetKey(targets)}-${status}`, targets, status, version: '1.0.0', started: new Date(started) } as unknown as DeployListResponseModel;
}

describe('openValueProblem', () => {
  it('accepts a DNS label', () => {
    expect(openValueProblem('feature-login')).toBeUndefined();
    expect(openValueProblem('a')).toBeUndefined();
    expect(openValueProblem('pr-123')).toBeUndefined();
  });

  it('flags anything else, naming the format', () => {
    for (const bad of ['Feature/X', 'feature_x', '-x', 'x-', '1x', 'a'.repeat(64)]) {
      expect(openValueProblem(bad), bad).toMatch(/lowercase letters, digits and '-'/);
    }
  });

  it('asks for a value when there is none', () => {
    expect(openValueProblem('')).toBe('Give a value.');
    expect(openValueProblem('   ')).toBe('Give a value.');
  });
});

describe('openDimensionsByTarget', () => {
  it('maps each combination to the open dimensions that apply to it', () => {
    const byTarget = openDimensionsByTarget(combinations, openDimensions);
    expect(byTarget.get(targetKey({ environment: 'dev' }))).toEqual(['branch']);
    expect(byTarget.has(targetKey({ environment: 'prod' }))).toBe(false);
  });

  it('is empty when the API gave no open dimensions, as for an all-fixed group', () => {
    expect(openDimensionsByTarget(combinations, null).size).toBe(0);
  });
});

describe('openDimensionsToFill and completeTargets', () => {
  const byTarget = openDimensionsByTarget(
    [{ environment: 'dev', region: 'eu' }, { environment: 'dev', region: 'us' }, { environment: 'prod', region: 'eu' }],
    [['branch'], ['branch', 'tenant'], null],
  );

  it('asks for every open dimension any chosen target takes, once', () => {
    expect(
      openDimensionsToFill([{ environment: 'dev', region: 'eu' }, { environment: 'dev', region: 'us' }], byTarget),
    ).toEqual(['branch', 'tenant']);
    expect(openDimensionsToFill([{ environment: 'prod', region: 'eu' }], byTarget)).toEqual([]);
  });

  it('gives each target the values of the open dimensions it takes, and no others', () => {
    expect(
      completeTargets(
        [{ environment: 'dev', region: 'eu' }, { environment: 'dev', region: 'us' }, { environment: 'prod', region: 'eu' }],
        byTarget,
        { branch: 'feature-a', tenant: 'acme' },
      ),
    ).toEqual([
      { environment: 'dev', region: 'eu', branch: 'feature-a' },
      { environment: 'dev', region: 'us', branch: 'feature-a', tenant: 'acme' },
      { environment: 'prod', region: 'eu' },
    ]);
  });

  it('trims what was typed', () => {
    expect(completeTargets([{ environment: 'dev', region: 'eu' }], byTarget, { branch: ' feature-a ' })).toEqual([
      { environment: 'dev', region: 'eu', branch: 'feature-a' },
    ]);
  });
});

describe('activeValues', () => {
  it('lists the active values of one dimension, sorted', () => {
    expect(
      activeValues(
        [value('zeta'), value('alpha'), value('old', { status: 'retired' }), value('acme', {}, 'tenant')],
        'branch',
      ),
    ).toEqual(['alpha', 'zeta']);
  });
});

describe('summariseOpenTargets', () => {
  const byTarget = openDimensionsByTarget(combinations, openDimensions);
  const devKey = targetKey({ environment: 'dev' });

  it('counts the targets carrying active values under their fixed part', () => {
    const summaries = summariseOpenTargets({
      openDimensions: byTarget,
      openValues: [value('a'), value('b'), value('c')],
      deploys: [],
    });
    expect(summaries.get(devKey)).toEqual({ dimensions: ['branch'], count: 3, failing: 0, deploying: 0, label: '3 branches' });
    expect(summaries.has(targetKey({ environment: 'prod' }))).toBe(false);
  });

  it('says so when there are none yet', () => {
    const summaries = summariseOpenTargets({ openDimensions: byTarget, openValues: [], deploys: [] });
    expect(summaries.get(devKey)).toEqual({ dimensions: ['branch'], count: 0, failing: 0, deploying: 0, label: '0 branches' });
  });

  it('writes one value in the singular', () => {
    const summaries = summariseOpenTargets({ openDimensions: byTarget, openValues: [value('a')], deploys: [] });
    expect(summaries.get(devKey)?.label).toBe('1 branch');
  });

  it('counts a target whose newest deploy failed, or is still going', () => {
    const summaries = summariseOpenTargets({
      openDimensions: byTarget,
      openValues: [value('a'), value('b'), value('c')],
      deploys: [
        deploy({ environment: 'dev', branch: 'a' }, 'failure', '2026-09-02T00:00:00Z'),
        deploy({ environment: 'dev', branch: 'b' }, 'running', '2026-09-02T00:00:00Z'),
        // c failed once, and has succeeded since.
        deploy({ environment: 'dev', branch: 'c' }, 'failure', '2026-09-02T00:00:00Z'),
        deploy({ environment: 'dev', branch: 'c' }, 'success', '2026-09-03T00:00:00Z'),
      ],
    });
    expect(summaries.get(devKey)).toMatchObject({ count: 3, failing: 1, deploying: 1 });
  });

  it('counts a value that has only ever failed, from its last deploy', () => {
    const summaries = summariseOpenTargets({
      openDimensions: byTarget,
      openValues: [
        value('broken', {
          current_versions: [],
          last_deploy: {
            id: 'd1',
            status: 'failure',
            targets: { environment: 'dev', branch: 'broken' },
            version: '1.0.0',
            version_id: 'v1',
            started: new Date('2026-09-01T00:00:00Z'),
          },
        }),
      ],
      deploys: [],
    });
    expect(summaries.get(devKey)).toMatchObject({ count: 1, failing: 1, deploying: 0 });
  });

  it('leaves out retired values, even with recent deploys', () => {
    const summaries = summariseOpenTargets({
      openDimensions: byTarget,
      openValues: [value('old', { status: 'retired', current_versions: [] })],
      deploys: [deploy({ environment: 'dev', branch: 'old' }, 'failure', '2026-09-02T00:00:00Z')],
    });
    expect(summaries.get(devKey)).toMatchObject({ count: 0, failing: 0 });
  });

  it('counts a value deployed to under two fixed parts under each', () => {
    const twoParts = openDimensionsByTarget(
      [{ environment: 'dev' }, { environment: 'staging' }],
      [['branch'], ['branch']],
    );
    const summaries = summariseOpenTargets({
      openDimensions: twoParts,
      openValues: [
        value('a', {
          current_versions: [
            { targets: { environment: 'dev', branch: 'a' }, version: '1', version_id: 'v', deploy_id: 'd1', since: new Date() },
            { targets: { environment: 'staging', branch: 'a' }, version: '1', version_id: 'v', deploy_id: 'd2', since: new Date() },
          ],
        }),
      ],
      deploys: [],
    });
    expect(summaries.get(devKey)?.count).toBe(1);
    expect(summaries.get(targetKey({ environment: 'staging' }))?.count).toBe(1);
  });

  it('calls them targets when more than one open dimension applies', () => {
    const two = openDimensionsByTarget([{ environment: 'dev' }], [['branch', 'tenant']]);
    const summaries = summariseOpenTargets({
      openDimensions: two,
      openValues: [
        value('a', {
          current_versions: [
            { targets: { environment: 'dev', branch: 'a', tenant: 't' }, version: '1', version_id: 'v', deploy_id: 'd', since: new Date() },
          ],
        }),
        value('t', { current_versions: [] }, 'tenant'),
      ],
      deploys: [],
    });
    expect(summaries.get(devKey)?.label).toBe('1 target');
  });
});

describe('splitTarget', () => {
  const byTarget = openDimensionsByTarget(combinations, openDimensions);

  it('splits a full target into its fixed part and its open values', () => {
    expect(splitTarget({ environment: 'dev', branch: 'feature-a' }, byTarget)).toEqual({
      fixed: { environment: 'dev' },
      values: { branch: 'feature-a' },
    });
  });

  it('leaves a target with no open dimension whole', () => {
    expect(splitTarget({ environment: 'prod' }, byTarget)).toEqual({ fixed: { environment: 'prod' }, values: {} });
  });

  it('leaves a fixed part given without its open value as it is', () => {
    expect(splitTarget({ environment: 'dev' }, byTarget)).toEqual({ fixed: { environment: 'dev' }, values: {} });
  });
});

describe('withoutOpenValuedUpgrades', () => {
  const byTarget = openDimensionsByTarget(combinations, openDimensions);

  it('drops targets carrying an open value, and upgrades left with none', () => {
    const upgrades = [
      { version: '2.0.0', version_id: 'v2', dimension_combinations: [{ environment: 'prod' }, { environment: 'dev', branch: 'a' }] },
      { version: '1.5.0', version_id: 'v15', dimension_combinations: [{ environment: 'dev', branch: 'b' }] },
    ];
    expect(withoutOpenValuedUpgrades(upgrades, byTarget)).toEqual([
      { version: '2.0.0', version_id: 'v2', dimension_combinations: [{ environment: 'prod' }] },
    ]);
  });

  it('keeps everything for a group with no open dimension', () => {
    const upgrades = [{ version: '2.0.0', version_id: 'v2', dimension_combinations: [{ environment: 'prod' }] }];
    expect(withoutOpenValuedUpgrades(upgrades, new Map())).toBe(upgrades);
  });
});

describe('fixedTargetCounts', () => {
  const byTarget = openDimensionsByTarget(combinations, openDimensions);

  it('counts only targets that are a combination of their own, leaving fixed parts and their open values out', () => {
    expect(
      fixedTargetCounts(combinations, byTarget, [
        { dimensions: { environment: 'prod' } },
        { dimensions: { environment: 'dev', branch: 'a' } },
        { dimensions: { environment: 'dev', branch: 'b' } },
      ]),
    ).toEqual({ live: 1, valid: 1 });
  });
});

describe('openValueProblemFor', () => {
  it('accepts a value the application already has, whatever its form', () => {
    // Feature_X was deployed to while branch was fixed, and kept its form.
    expect(openValueProblemFor('Feature_X', 'branch', [value('Feature_X')])).toBeUndefined();
    expect(openValueProblemFor('Feature_X', 'branch', [value('Feature_X', { status: 'retired' })])).toBeUndefined();
  });

  it('holds anything new to the format', () => {
    expect(openValueProblemFor('Feature_Y', 'branch', [value('Feature_X')])).toMatch(/lowercase letters/);
    expect(openValueProblemFor('Feature_X', 'tenant', [value('Feature_X')])).toMatch(/lowercase letters/);
  });
});
