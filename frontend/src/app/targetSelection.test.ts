import { describe, expect, it } from 'vitest';
import type { ApplicationDetailResponseModel, DeployListResponseModel } from '../generated/src/models';
import { buildMatrix } from './matrixModel';
import { targetKey } from './deployTargets';
import {
  columnKeys,
  eligibleKeys,
  groupState,
  keysBehind,
  keysWithValue,
  rowKeys,
  summarise,
  tallyDimension,
  tallyValues,
  toggleGroup,
  toggleOne,
} from './targetSelection';

/**
 * Which targets a deploy goes to. The rules about what may be picked are the
 * same whether the pick came from a cell, a row, a column or a quick select,
 * and these are the cases where they could quietly differ.
 */

/**
 * Two environments across two regions. prod is on 2.13.4 everywhere and 2.15.0
 * can go to all four of its targets; dev is already on 2.15.0 in us-east and
 * has never been deployed in eu-west.
 */
function fixture({
  deploys = [],
  upgradeTargets = [
    { environment: 'prod', region: 'us-east' },
    { environment: 'prod', region: 'eu-west' },
    { environment: 'dev', region: 'eu-west' },
  ],
}: { deploys?: DeployListResponseModel[]; upgradeTargets?: Record<string, string>[] } = {}) {
  const application = {
    current_deployed_versions: [
      { dimensions: { environment: 'prod', region: 'us-east' }, version: '2.13.4', deploy_id: 'd1' },
      { dimensions: { environment: 'prod', region: 'eu-west' }, version: '2.13.4', deploy_id: 'd2' },
      { dimensions: { environment: 'dev', region: 'us-east' }, version: '2.15.0', deploy_id: 'd3' },
    ],
    available_upgrades: [
      { version: '2.15.0', version_id: 'v-2.15.0', dimension_combinations: upgradeTargets },
    ],
  } as unknown as ApplicationDetailResponseModel;

  return buildMatrix({
    application,
    dimensions: ['environment', 'region'],
    combinations: [
      { environment: 'prod', region: 'us-east' },
      { environment: 'prod', region: 'eu-west' },
      { environment: 'dev', region: 'us-east' },
      { environment: 'dev', region: 'eu-west' },
    ],
    deploys,
  });
}

const running = (target: Record<string, string>) =>
  ({ id: 'live', targets: target, status: 'running', version: '2.15.0', started: '2026-01-01T00:00:00Z' }) as unknown as DeployListResponseModel;

const key = targetKey;

describe('which targets a version may go to', () => {
  it('offers the ones that are behind or have never been deployed', () => {
    const eligible = eligibleKeys(fixture(), '2.15.0');

    expect(eligible.has(key({ environment: 'prod', region: 'us-east' }))).toBe(true);
    expect(eligible.has(key({ environment: 'dev', region: 'eu-west' }))).toBe(true);
  });

  it('refuses a target already running the version', () => {
    const eligible = eligibleKeys(fixture(), '2.15.0');

    expect(eligible.has(key({ environment: 'dev', region: 'us-east' }))).toBe(false);
  });

  it('refuses a target with a deploy in flight', () => {
    const eligible = eligibleKeys(
      fixture({ deploys: [running({ environment: 'prod', region: 'us-east' })] }),
      '2.15.0',
    );

    expect(eligible.has(key({ environment: 'prod', region: 'us-east' }))).toBe(false);
    expect(eligible.has(key({ environment: 'prod', region: 'eu-west' }))).toBe(true);
  });

  it('refuses a combination the group forbids', () => {
    const model = buildMatrix({
      application: {} as ApplicationDetailResponseModel,
      dimensions: ['environment', 'region'],
      combinations: [
        { environment: 'prod', region: 'us-east' },
        { environment: 'dev', region: 'us-east' },
        { environment: 'dev', region: 'eu-west' },
      ],
      deploys: [],
    });

    expect(eligibleKeys(model, '2.15.0').has(key({ environment: 'prod', region: 'eu-west' }))).toBe(
      false,
    );
  });

  it('offers nothing until a version is chosen', () => {
    expect(eligibleKeys(fixture(), undefined).size).toBe(0);
  });
});

describe('selecting a whole row or column', () => {
  it('takes only the eligible targets in the row', () => {
    // dev/us-east is already on 2.15.0, so ticking the dev row takes one target.
    expect(rowKeys(fixture(), { environment: 'dev' }, '2.15.0')).toEqual([
      key({ environment: 'dev', region: 'eu-west' }),
    ]);
  });

  it('takes only the eligible targets in the column', () => {
    expect(columnKeys(fixture(), 'us-east', '2.15.0')).toEqual([
      key({ environment: 'prod', region: 'us-east' }),
    ]);
  });

  it('leaves out a target that is mid-deploy', () => {
    const model = fixture({ deploys: [running({ environment: 'prod', region: 'eu-west' })] });

    expect(rowKeys(model, { environment: 'prod' }, '2.15.0')).toEqual([
      key({ environment: 'prod', region: 'us-east' }),
    ]);
  });

  it('reads as none, some or all', () => {
    const keys = ['a', 'b'];

    expect(groupState(keys, new Set())).toBe('none');
    expect(groupState(keys, new Set(['a']))).toBe('some');
    expect(groupState(keys, new Set(['a', 'b']))).toBe('all');
  });

  it('reads a group with nothing eligible in it as none, not all', () => {
    // Otherwise a row of already-current targets would draw a ticked header.
    expect(groupState([], new Set())).toBe('none');
  });

  it('fills a partly selected group rather than emptying it', () => {
    const next = toggleGroup(new Set(['a']), ['a', 'b']);

    expect([...next].sort()).toEqual(['a', 'b']);
  });

  it('empties a group that was already full', () => {
    expect([...toggleGroup(new Set(['a', 'b']), ['a', 'b'])]).toEqual([]);
  });

  it('leaves the rest of the selection alone', () => {
    const next = toggleGroup(new Set(['elsewhere', 'a', 'b']), ['a', 'b']);

    expect([...next]).toEqual(['elsewhere']);
  });

  it('toggles one target at a time', () => {
    expect([...toggleOne(new Set(), 'a')]).toEqual(['a']);
    expect([...toggleOne(new Set(['a']), 'a')]).toEqual([]);
  });
});

describe('quick selects', () => {
  it('takes exactly the targets the upgrades list names for the version', () => {
    const model = fixture();
    const combinations = [
      { environment: 'prod', region: 'us-east' },
      { environment: 'prod', region: 'eu-west' },
      { environment: 'dev', region: 'eu-west' },
    ];

    expect(keysBehind(model, combinations, '2.15.0').sort()).toEqual(
      [
        key({ environment: 'prod', region: 'us-east' }),
        key({ environment: 'prod', region: 'eu-west' }),
        key({ environment: 'dev', region: 'eu-west' }),
      ].sort(),
    );
  });

  it('drops a target from the upgrades list that is mid-deploy', () => {
    // The upgrade is still available there; a second deploy is not.
    const model = fixture({ deploys: [running({ environment: 'prod', region: 'us-east' })] });

    const keys = keysBehind(model, [{ environment: 'prod', region: 'us-east' }], '2.15.0');
    expect(keys).toEqual([]);
  });

  it('takes every eligible target with one dimension value', () => {
    expect(keysWithValue(fixture(), 'environment', 'prod', '2.15.0').sort()).toEqual(
      [
        key({ environment: 'prod', region: 'us-east' }),
        key({ environment: 'prod', region: 'eu-west' }),
      ].sort(),
    );
  });

  it('offers the values of the dimension the grid is read by', () => {
    const model = fixture();

    expect(tallyDimension(model)).toBe('environment');
    expect(tallyValues(model)).toEqual(['prod', 'dev']);
  });

  it('falls back to the columns when there is only one dimension', () => {
    const model = buildMatrix({
      application: {} as ApplicationDetailResponseModel,
      dimensions: ['environment'],
      combinations: [{ environment: 'prod' }, { environment: 'dev' }],
      deploys: [],
    });

    expect(tallyDimension(model)).toBe('environment');
    expect(tallyValues(model)).toEqual(['prod', 'dev']);
  });

  it('does not offer a value that exists only in forbidden combinations', () => {
    const model = buildMatrix({
      application: {} as ApplicationDetailResponseModel,
      dimensions: ['environment', 'region'],
      combinations: [
        { environment: 'prod', region: 'us-east' },
        { environment: 'dev', region: 'eu-west' },
      ],
      deploys: [],
    });

    // prod/eu-west and dev/us-east are drawn as blanks; both values are still
    // real, because each appears in a combination that is allowed.
    expect(tallyValues(model)).toEqual(['prod', 'dev']);
  });
});

describe('what the footer says', () => {
  it('counts the selection by the dimension the grid is read by', () => {
    const model = fixture();
    const selected = new Set([
      key({ environment: 'prod', region: 'us-east' }),
      key({ environment: 'prod', region: 'eu-west' }),
      key({ environment: 'dev', region: 'eu-west' }),
    ]);

    const summary = summarise(model, selected, '2.15.0', 'environment');

    expect(summary.cells).toHaveLength(3);
    expect(summary.tally).toEqual([
      { value: 'prod', count: 2 },
      { value: 'dev', count: 1 },
    ]);
  });

  it('names the one version everything is coming from', () => {
    const model = fixture();
    const selected = new Set([
      key({ environment: 'prod', region: 'us-east' }),
      key({ environment: 'prod', region: 'eu-west' }),
    ]);

    expect(summarise(model, selected, '2.15.0', 'environment').from).toEqual(['2.13.4']);
  });

  it('names every version when they differ', () => {
    const model = fixture();
    const selected = new Set([
      key({ environment: 'prod', region: 'us-east' }),
      key({ environment: 'dev', region: 'eu-west' }),
    ]);

    // dev/eu-west has never been deployed, so it contributes no version.
    expect(summarise(model, selected, '2.15.0', 'environment').from).toEqual(['2.13.4']);
  });

  it('counts the targets held back by a deploy already running', () => {
    const model = fixture({ deploys: [running({ environment: 'prod', region: 'us-east' })] });

    expect(summarise(model, new Set(), '2.14.0', 'environment').blocked).toBe(1);
  });

  it('does not count a target already deploying the chosen version as held back', () => {
    // It is on its way to exactly what was asked for. Nothing was skipped.
    const model = fixture({ deploys: [running({ environment: 'prod', region: 'us-east' })] });

    expect(summarise(model, new Set(), '2.15.0', 'environment').blocked).toBe(0);
  });

  it('drops a selected target a deploy could no longer be created for', () => {
    // Ticked before a deploy started on it, or prefilled from a stale link:
    // the cell draws a disabled box, so counting it would promise a deploy
    // nobody can see in the grid or take back.
    const model = fixture({ deploys: [running({ environment: 'prod', region: 'us-east' })] });
    const selected = new Set([
      key({ environment: 'prod', region: 'us-east' }),
      key({ environment: 'prod', region: 'eu-west' }),
    ]);

    const summary = summarise(model, selected, '2.14.0', 'environment');

    expect(summary.cells.map((c) => c.target)).toEqual([{ environment: 'prod', region: 'eu-west' }]);
    expect(summary.tally).toEqual([{ value: 'prod', count: 1 }]);
  });

  it('keeps a target asked for by name that is already on the version', () => {
    // A redeploy. The grid does not offer these, but a link that names one -
    // the redeploy control on the deploys table - means it on purpose.
    const model = fixture();
    const selected = new Set([key({ environment: 'dev', region: 'us-east' })]);

    const summary = summarise(model, selected, '2.15.0', 'environment');

    expect(summary.cells.map((c) => c.target)).toEqual([
      { environment: 'dev', region: 'us-east' },
    ]);
  });

  it('counts a redeploy among the targets the version could go to', () => {
    // Otherwise the picker would read "1 of 0 eligible selected".
    const model = fixture();
    const offered = summarise(model, new Set(), '2.15.0', 'environment').eligible;
    const withRedeploy = summarise(
      model,
      new Set([key({ environment: 'dev', region: 'us-east' })]),
      '2.15.0',
      'environment',
    ).eligible;

    expect(withRedeploy).toBe(offered + 1);
  });

  it('lists the selection in the order the grid draws it', () => {
    const model = fixture();
    const selected = new Set([
      key({ environment: 'dev', region: 'eu-west' }),
      key({ environment: 'prod', region: 'us-east' }),
    ]);

    expect(summarise(model, selected, '2.15.0', 'environment').cells.map((c) => c.target)).toEqual([
      { environment: 'prod', region: 'us-east' },
      { environment: 'dev', region: 'eu-west' },
    ]);
  });
});

/** region applies only in prod: dev is one target, prod is one per region. */
function regionOnlyInProd() {
  return buildMatrix({
    application: { current_deployed_versions: [], available_upgrades: [] } as unknown as ApplicationDetailResponseModel,
    dimensions: ['environment', 'region'],
    combinations: [
      { environment: 'dev' },
      { environment: 'prod', region: 'us' },
      { environment: 'prod', region: 'eu' },
    ],
    deploys: [],
  });
}

describe('targets of differing shapes', () => {
  const dev = targetKey({ environment: 'dev' });
  const prodUS = targetKey({ environment: 'prod', region: 'us' });
  const prodEU = targetKey({ environment: 'prod', region: 'eu' });

  it('offers the target without a region', () => {
    expect(eligibleKeys(regionOnlyInProd(), '1.0.0')).toEqual(new Set([dev, prodUS, prodEU]));
  });

  it('takes a whole-row target as its row', () => {
    const model = regionOnlyInProd();
    expect(rowKeys(model, { environment: 'dev' }, '1.0.0')).toEqual([dev]);
    expect(rowKeys(model, { environment: 'prod' }, '1.0.0')).toEqual([prodUS, prodEU]);
  });

  it('leaves a whole-row target out of every column', () => {
    expect(columnKeys(regionOnlyInProd(), 'us', '1.0.0')).toEqual([prodUS]);
  });

  it('quick-selects it by its value', () => {
    expect(keysWithValue(regionOnlyInProd(), 'environment', 'dev', '1.0.0')).toEqual([dev]);
    expect(tallyValues(regionOnlyInProd())).toEqual(['dev', 'prod']);
  });

  it('summarises a selection holding it, in the grid order', () => {
    const model = regionOnlyInProd();
    const summary = summarise(model, new Set([prodEU, dev]), '1.0.0', tallyDimension(model));
    expect(summary.cells.map((cell) => cell.target)).toEqual([
      { environment: 'dev' },
      { environment: 'prod', region: 'eu' },
    ]);
    expect(summary.tally).toEqual([
      { value: 'dev', count: 1 },
      { value: 'prod', count: 1 },
    ]);
  });
});

describe('fixed parts that take open dimensions', () => {
  // branch is open and applies only in dev.
  const model = buildMatrix({
    application: {} as ApplicationDetailResponseModel,
    dimensions: ['environment', 'branch'],
    combinations: [{ environment: 'dev' }, { environment: 'prod' }],
    openDimensions: new Map([[key({ environment: 'dev' }), ['branch']]]),
    deploys: [],
  });

  it('offers the fixed part for any version', () => {
    expect(eligibleKeys(model, '1.0.0')).toEqual(new Set([key({ environment: 'dev' }), key({ environment: 'prod' })]));
  });

  it('counts a chosen fixed part as one target, still without its open value', () => {
    const summary = summarise(model, new Set([key({ environment: 'dev' })]), '1.0.0', tallyDimension(model));
    expect(summary.cells.map((cell) => cell.target)).toEqual([{ environment: 'dev' }]);
    expect(summary.tally).toEqual([{ value: 'dev', count: 1 }]);
  });
});
