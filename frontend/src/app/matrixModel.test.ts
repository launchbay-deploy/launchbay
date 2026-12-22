import { describe, expect, it } from 'vitest';
import type {
  ApplicationDetailResponseModel,
  DeployListResponseModel,
} from '../generated/src/models';
import {
  buildMatrix,
  canDeploy,
  cellStateTag,
  cellTitle,
  isEligible,
  rowTargets,
  type BuildMatrixInput,
} from './matrixModel';
import { targetKey } from './deployTargets';

/**
 * The grid of what is live where. Two screens draw it - the overview reads it,
 * the deploy form picks from it - so what a cell means has to be decided in one
 * place, and these are the decisions.
 */

function application(parts: Partial<ApplicationDetailResponseModel> = {}) {
  return parts as ApplicationDetailResponseModel;
}

function deployed(dimensions: Record<string, string>, version: string, deployId = `d-${version}`) {
  return {
    dimensions,
    version,
    deploy_id: deployId,
    version_id: `v-${version}`,
    status: 'success',
    updated_at: new Date('2026-01-01T00:00:00Z'),
  };
}

function upgrade(version: string, targets: Record<string, string>[]) {
  return { version, version_id: `v-${version}`, dimension_combinations: targets };
}

function deploy(
  targets: Record<string, string>,
  status: string,
  version: string,
  started = '2026-01-01T00:00:00Z',
): DeployListResponseModel {
  return { id: `deploy-${version}-${status}`, targets, status, version, started } as unknown as DeployListResponseModel;
}

/** Two dimensions: environment down the side, region across the top. */
const twoDimensions: Pick<BuildMatrixInput, 'combinations' | 'dimensions'> = {
  dimensions: ['environment', 'region'],
  combinations: [
    { environment: 'prod', region: 'us-east' },
    { environment: 'prod', region: 'eu-west' },
    { environment: 'dev', region: 'us-east' },
    { environment: 'dev', region: 'eu-west' },
  ],
};

function cellAt(model: ReturnType<typeof buildMatrix>, target: Record<string, string>) {
  const cell = model.cells.get(targetKey(target));
  if (!cell) throw new Error(`no cell for ${targetKey(target)}`);
  return cell;
}

describe('the shape of the grid', () => {
  it('puts the last dimension across the top and the rest down the side', () => {
    const model = buildMatrix({ ...twoDimensions, application: application(), deploys: [] });

    expect(model.columnDimension).toBe('region');
    expect(model.rowDimensions).toEqual(['environment']);
    expect(model.columns).toEqual(['us-east', 'eu-west']);
    expect(model.rows).toEqual([{ environment: 'prod' }, { environment: 'dev' }]);
  });

  it('keeps the order the combinations arrived in', () => {
    // The API decides the order dimension values are listed in, and a grid that
    // re-sorted them would disagree with every other list of the same values.
    const model = buildMatrix({
      dimensions: ['region'],
      combinations: [{ region: 'us-east' }, { region: 'ap-south' }, { region: 'eu-west' }],
      application: application(),
      deploys: [],
    });

    expect(model.columns).toEqual(['us-east', 'ap-south', 'eu-west']);
  });

  it('draws a single dimension as one row of columns', () => {
    const model = buildMatrix({
      dimensions: ['environment'],
      combinations: [{ environment: 'prod' }, { environment: 'dev' }],
      application: application(),
      deploys: [],
    });

    expect(model.rowDimensions).toEqual([]);
    expect(model.rows).toEqual([{}]);
    expect(model.columns).toEqual(['prod', 'dev']);
    expect(cellAt(model, { environment: 'prod' }).state).toBe('empty');
  });

  it('draws three dimensions with the first two making up a row', () => {
    const model = buildMatrix({
      dimensions: ['environment', 'tier', 'region'],
      combinations: [
        { environment: 'prod', tier: 'web', region: 'us-east' },
        { environment: 'prod', tier: 'db', region: 'us-east' },
        { environment: 'dev', tier: 'web', region: 'us-east' },
      ],
      application: application(),
      deploys: [],
    });

    expect(model.rows).toEqual([
      { environment: 'prod', tier: 'web' },
      { environment: 'prod', tier: 'db' },
      { environment: 'dev', tier: 'web' },
    ]);
    expect(model.columns).toEqual(['us-east']);
  });

  it('has no rows when the group allows no combinations at all', () => {
    const model = buildMatrix({
      dimensions: ['environment'],
      combinations: [],
      application: application(),
      deploys: [],
    });

    expect(model.columns).toEqual([]);
    expect(model.rows).toEqual([]);
    expect(model.cells.size).toBe(0);
  });

  it('marks a combination the rules forbid as no target at all', () => {
    // dev exists and eu-west exists, but dev/eu-west is not allowed. That is
    // not an undeployed target: nothing could ever go there.
    const model = buildMatrix({
      dimensions: ['environment', 'region'],
      combinations: [
        { environment: 'prod', region: 'us-east' },
        { environment: 'prod', region: 'eu-west' },
        { environment: 'dev', region: 'us-east' },
      ],
      application: application(),
      deploys: [],
    });

    expect(cellAt(model, { environment: 'dev', region: 'eu-west' }).state).toBe('invalid');
    expect(cellAt(model, { environment: 'dev', region: 'us-east' }).state).toBe('empty');
  });
});

describe('what a cell says', () => {
  it('is current when the live version has no newer version to move to', () => {
    const model = buildMatrix({
      ...twoDimensions,
      application: application({
        current_deployed_versions: [deployed({ environment: 'prod', region: 'us-east' }, '2.1.0')],
      }),
      deploys: [],
    });

    const cell = cellAt(model, { environment: 'prod', region: 'us-east' });
    expect(cell.state).toBe('current');
    expect(cell.version).toBe('2.1.0');
    expect(cell.deployId).toBe('d-2.1.0');
  });

  it('is behind, by however many newer versions could go there', () => {
    // How far behind a target is comes from the upgrades the API worked out,
    // not from comparing version strings here: whether that comparison is
    // semver or by publication date is the application's decision.
    const model = buildMatrix({
      ...twoDimensions,
      application: application({
        current_deployed_versions: [deployed({ environment: 'prod', region: 'us-east' }, '2.1.0')],
        available_upgrades: [
          upgrade('2.3.0', [{ environment: 'prod', region: 'us-east' }]),
          upgrade('2.2.0', [{ environment: 'prod', region: 'us-east' }]),
        ],
      }),
      deploys: [],
    });

    const cell = cellAt(model, { environment: 'prod', region: 'us-east' });
    expect(cell.state).toBe('behind');
    expect(cell.behindBy).toBe(2);
    expect(cell.version).toBe('2.1.0');
  });

  it('offers the newest of the versions a behind target could move to', () => {
    // Upgrades arrive newest first, and a deploy started from the cell should
    // go to the newest rather than one step forward.
    const model = buildMatrix({
      ...twoDimensions,
      application: application({
        current_deployed_versions: [deployed({ environment: 'prod', region: 'us-east' }, '2.1.0')],
        available_upgrades: [
          upgrade('2.3.0', [{ environment: 'prod', region: 'us-east' }]),
          upgrade('2.2.0', [{ environment: 'prod', region: 'us-east' }]),
        ],
      }),
      deploys: [],
    });

    const cell = cellAt(model, { environment: 'prod', region: 'us-east' });
    expect(cell.upgradeVersion).toBe('2.3.0');
    expect(cell.upgradeVersionId).toBe('v-2.3.0');
  });

  it('is empty when nothing has ever been deployed there', () => {
    const model = buildMatrix({
      ...twoDimensions,
      application: application({
        available_upgrades: [upgrade('2.3.0', [{ environment: 'dev', region: 'eu-west' }])],
      }),
      deploys: [],
    });

    const cell = cellAt(model, { environment: 'dev', region: 'eu-west' });
    expect(cell.state).toBe('empty');
    expect(cell.version).toBeUndefined();
    expect(cell.upgradeVersion).toBe('2.3.0');
  });

  it('is failed when the target’s newest deploy failed', () => {
    // The live-version index only records successes, so a failure is visible
    // nowhere but in the deploy history. Without this the cell would go on
    // reporting the previous success as though nothing had gone wrong.
    const model = buildMatrix({
      ...twoDimensions,
      application: application({
        current_deployed_versions: [deployed({ environment: 'prod', region: 'us-east' }, '2.1.0')],
      }),
      deploys: [deploy({ environment: 'prod', region: 'us-east' }, 'failure', '2.2.0')],
    });

    const cell = cellAt(model, { environment: 'prod', region: 'us-east' });
    expect(cell.state).toBe('failed');
    // Still shows what is actually running, which is the older version.
    expect(cell.version).toBe('2.1.0');
    expect(cell.deployId).toBe('deploy-2.2.0-failure');
  });

  it('is deploying while a deploy is in flight, whatever else is true of it', () => {
    const model = buildMatrix({
      ...twoDimensions,
      application: application({
        current_deployed_versions: [deployed({ environment: 'prod', region: 'us-east' }, '2.1.0')],
        available_upgrades: [upgrade('2.3.0', [{ environment: 'prod', region: 'us-east' }])],
      }),
      deploys: [deploy({ environment: 'prod', region: 'us-east' }, 'running', '2.3.0')],
    });

    const cell = cellAt(model, { environment: 'prod', region: 'us-east' });
    expect(cell.state).toBe('deploying');
    // The version going on, not the one already there.
    expect(cell.version).toBe('2.3.0');
  });

  it('goes by the newest deploy, not the first one in the list', () => {
    // A failure followed by a successful retry is a target that is fine.
    const model = buildMatrix({
      ...twoDimensions,
      application: application({
        current_deployed_versions: [deployed({ environment: 'prod', region: 'us-east' }, '2.2.0')],
      }),
      deploys: [
        deploy({ environment: 'prod', region: 'us-east' }, 'failure', '2.2.0', '2026-01-01T00:00:00Z'),
        deploy({ environment: 'prod', region: 'us-east' }, 'success', '2.2.0', '2026-01-02T00:00:00Z'),
      ],
    });

    expect(cellAt(model, { environment: 'prod', region: 'us-east' }).state).toBe('current');
  });

  it('does not let one target’s deploy speak for another', () => {
    const model = buildMatrix({
      ...twoDimensions,
      application: application({
        current_deployed_versions: [
          deployed({ environment: 'prod', region: 'us-east' }, '2.1.0'),
          deployed({ environment: 'prod', region: 'eu-west' }, '2.1.0'),
        ],
      }),
      deploys: [deploy({ environment: 'prod', region: 'us-east' }, 'failure', '2.2.0')],
    });

    expect(cellAt(model, { environment: 'prod', region: 'us-east' }).state).toBe('failed');
    expect(cellAt(model, { environment: 'prod', region: 'eu-west' }).state).toBe('current');
  });
});

describe('which targets a version can go to', () => {
  const cell = (state: string, version?: string) =>
    ({ state, target: {}, version }) as Parameters<typeof isEligible>[0];

  it('accepts a target that is behind, failed or never deployed', () => {
    expect(isEligible(cell('behind', '2.1.0'), '2.3.0')).toBe(true);
    expect(isEligible(cell('failed', '2.1.0'), '2.3.0')).toBe(true);
    expect(isEligible(cell('empty'), '2.3.0')).toBe(true);
  });

  it('refuses a combination the rules forbid', () => {
    expect(isEligible(cell('invalid'), '2.3.0')).toBe(false);
  });

  it('refuses a target with a deploy already in flight', () => {
    // A second deploy would race the first, and the server refuses it anyway.
    expect(isEligible(cell('deploying', '2.3.0'), '2.3.0')).toBe(false);
  });

  it('does not offer a target already running the version', () => {
    expect(isEligible(cell('current', '2.3.0'), '2.3.0')).toBe(false);
    // Running something else, even if that is newer, is still a target.
    expect(isEligible(cell('current', '2.4.0'), '2.3.0')).toBe(true);
  });

  it('still allows a deploy to a target already running the version', () => {
    // Not offered, but possible: that is what a redeploy is, and the server
    // accepts it. Only the impossible cases are refused outright.
    expect(canDeploy(cell('current', '2.3.0'), '2.3.0')).toBe(true);
    expect(canDeploy(cell('invalid'), '2.3.0')).toBe(false);
    expect(canDeploy(cell('deploying', '2.3.0'), '2.3.0')).toBe(false);
    expect(canDeploy(cell('behind', '2.1.0'), undefined)).toBe(false);
  });

  it('refuses everything until a version has been chosen', () => {
    expect(isEligible(cell('behind', '2.1.0'), undefined)).toBe(false);
  });
});

describe('what a cell state is called', () => {
  const cell = (state: string, behindBy?: number) =>
    ({ state, target: {}, behindBy }) as Parameters<typeof cellStateTag>[0];

  it('names the states a reader needs a word for', () => {
    // The label and the colour live here rather than in either grid, so the
    // overview and the picker cannot end up calling the same cell different
    // things in different type.
    expect(cellStateTag(cell('current'))?.label).toBe('current');
    expect(cellStateTag(cell('failed'))?.label).toBe('failed');
    expect(cellStateTag(cell('deploying'))?.label).toBe('deploying');
  });

  it('counts how far behind a target is', () => {
    expect(cellStateTag(cell('behind', 3))?.label).toBe('3 behind');
    expect(cellStateTag(cell('behind', 1))?.label).toBe('1 behind');
  });

  it('says nothing for a target with nothing to report', () => {
    // An undeployed target and a combination that is not a target at all are
    // both drawn as blanks; a word would be inventing something to say.
    expect(cellStateTag(cell('empty'))).toBeUndefined();
    expect(cellStateTag(cell('invalid'))).toBeUndefined();
  });

  it('gives every label a colour', () => {
    for (const state of ['current', 'behind', 'failed', 'deploying']) {
      expect(cellStateTag(cell(state, 1))?.color).toBeTruthy();
    }
  });
});

/**
 * region applies only in prod, so dev is a target with no region at all. It is
 * one target, not one per region, and its row has no region cells to fill.
 */
const regionOnlyInProd: Pick<BuildMatrixInput, 'combinations' | 'dimensions'> = {
  dimensions: ['environment', 'region'],
  combinations: [
    { environment: 'dev' },
    { environment: 'prod', region: 'us' },
    { environment: 'prod', region: 'eu' },
  ],
};

describe('targets of differing shapes', () => {
  it('makes a row whose target has no value on the column dimension a single target', () => {
    const model = buildMatrix({ ...regionOnlyInProd, application: application(), deploys: [] });

    expect(model.columnDimension).toBe('region');
    expect(model.columns).toEqual(['us', 'eu']);
    expect(model.rows).toEqual([{ environment: 'dev' }, { environment: 'prod' }]);
    expect(rowTargets(model, { environment: 'dev' })).toEqual([targetKey({ environment: 'dev' })]);
    expect(rowTargets(model, { environment: 'prod' })).toEqual([
      targetKey({ environment: 'prod', region: 'us' }),
      targetKey({ environment: 'prod', region: 'eu' }),
    ]);
  });

  it('gives the whole-row target a cell and draws no invalid cells beside it', () => {
    const model = buildMatrix({
      ...regionOnlyInProd,
      application: application({ current_deployed_versions: [deployed({ environment: 'dev' }, '1.0.0')] }),
      deploys: [],
    });

    expect(cellAt(model, { environment: 'dev' })).toMatchObject({ state: 'current', version: '1.0.0' });
    expect(model.cells.has(targetKey({ environment: 'dev', region: 'us' }))).toBe(false);
    expect(model.cells.has(targetKey({ environment: 'dev', region: 'eu' }))).toBe(false);
  });

  it('leaves a row dimension that does not apply out of the row', () => {
    const model = buildMatrix({
      dimensions: ['environment', 'tenant', 'region'],
      combinations: [
        { environment: 'dev', region: 'us' },
        { environment: 'prod', tenant: 'acme', region: 'us' },
      ],
      application: application(),
      deploys: [],
    });

    expect(model.rows).toEqual([{ environment: 'dev' }, { environment: 'prod', tenant: 'acme' }]);
    expect(cellAt(model, { environment: 'dev', region: 'us' }).state).toBe('empty');
  });

  it('puts across the top the last dimension any target has', () => {
    // No target has a slot, so slot cannot be the columns.
    const model = buildMatrix({
      dimensions: ['environment', 'slot'],
      combinations: [{ environment: 'dev' }, { environment: 'prod' }],
      application: application(),
      deploys: [],
    });

    expect(model.columnDimension).toBe('environment');
    expect(model.columns).toEqual(['dev', 'prod']);
  });
});

describe('targets with open dimensions', () => {
  // branch is open and applies only in dev: the combinations list dev as the
  // fixed part of every branch's target, and prod as a target of its own.
  const branchInDev: Pick<BuildMatrixInput, 'combinations' | 'dimensions' | 'openDimensions'> = {
    dimensions: ['environment', 'branch'],
    combinations: [{ environment: 'dev' }, { environment: 'prod' }],
    openDimensions: new Map([[targetKey({ environment: 'dev' }), ['branch']]]),
  };
  const summary = { dimensions: ['branch'], count: 7, failing: 1, deploying: 2, label: '7 branches' };

  it('leaves the open dimension out of the grid’s shape', () => {
    const model = buildMatrix({ ...branchInDev, application: application(), deploys: [] });

    expect(model.columnDimension).toBe('environment');
    expect(model.rowDimensions).toEqual([]);
    expect(model.columns).toEqual(['dev', 'prod']);
  });

  it('draws the fixed part as one summary of its open-valued targets', () => {
    const model = buildMatrix({
      ...branchInDev,
      openSummaries: new Map([[targetKey({ environment: 'dev' }), summary]]),
      application: application({
        current_deployed_versions: [deployed({ environment: 'dev', branch: 'a' }, '1.0.0')],
      }),
      deploys: [],
    });

    expect(cellAt(model, { environment: 'dev' })).toEqual({ state: 'open', target: { environment: 'dev' }, open: summary });
  });

  it('gives a fixed part with nothing deployed yet an empty summary', () => {
    const model = buildMatrix({ ...branchInDev, application: application(), deploys: [] });

    expect(cellAt(model, { environment: 'dev' }).open).toEqual({
      dimensions: ['branch'],
      count: 0,
      failing: 0,
      deploying: 0,
      label: '0 branches',
    });
  });

  it('leaves targets the open dimension does not apply to as they were', () => {
    const model = buildMatrix({
      ...branchInDev,
      application: application({ current_deployed_versions: [deployed({ environment: 'prod' }, '1.0.0')] }),
      deploys: [],
    });

    expect(cellAt(model, { environment: 'prod' })).toMatchObject({ state: 'current', version: '1.0.0' });
  });

  it('can always be deployed to, even while one of its targets is deploying', () => {
    const model = buildMatrix({
      ...branchInDev,
      openSummaries: new Map([[targetKey({ environment: 'dev' }), summary]]),
      application: application(),
      deploys: [],
    });
    const cell = cellAt(model, { environment: 'dev' });

    expect(canDeploy(cell, '1.0.0')).toBe(true);
    expect(isEligible(cell, '1.0.0')).toBe(true);
    expect(cellStateTag(cell)).toBeUndefined();
  });
});

describe('targets whose slot is chosen beside the grid', () => {
  // The deploy dialog shows prod/us once, without its slot.
  const collapsed: Pick<BuildMatrixInput, 'combinations' | 'dimensions' | 'rotating'> = {
    dimensions: ['environment', 'region'],
    combinations: [
      { environment: 'prod', region: 'us' },
      { environment: 'dev', region: 'us' },
    ],
    rotating: { dimension: 'slot', slots: new Map([[targetKey({ environment: 'prod', region: 'us' }), ['a', 'b']]]) },
  };

  it('draws the target as one cell naming its slots, deployable even while a slot is deploying', () => {
    const model = buildMatrix({
      ...collapsed,
      application: application(),
      deploys: [deploy({ environment: 'prod', region: 'us', slot: 'a' }, 'running', '1.0.0')],
    });
    const cell = cellAt(model, { environment: 'prod', region: 'us' });

    expect(cell).toEqual({ state: 'rotating', target: { environment: 'prod', region: 'us' }, slots: { dimension: 'slot', values: ['a', 'b'] } });
    expect(canDeploy(cell, '1.0.0')).toBe(true);
    expect(isEligible(cell, '1.0.0')).toBe(true);
  });

  it('leaves targets without a slot as they were', () => {
    const model = buildMatrix({
      ...collapsed,
      application: application({ current_deployed_versions: [deployed({ environment: 'dev', region: 'us' }, '1.0.0')] }),
      deploys: [],
    });
    expect(cellAt(model, { environment: 'dev', region: 'us' })).toMatchObject({ state: 'current' });
  });
});

/**
 * A rollout locks the targets it has not reached. Such a target is still
 * whatever it was - current, behind, never deployed to - and on top of that
 * cannot take a deploy, which both grids have to say.
 */
describe('a target a rollout has locked', () => {
  const prodUs = { environment: 'prod', region: 'us-east' };
  const model = buildMatrix({
    ...twoDimensions,
    application: application({
      current_deployed_versions: [deployed(prodUs, '2.0.0'), deployed({ environment: 'dev', region: 'us-east' }, '2.0.0')],
      locked_targets: [{ targets: { region: 'us-east', environment: 'prod' }, rollout_id: 'r-1' }],
    }),
    deploys: [],
  });

  it('keeps its state and names the rollout that has it', () => {
    const cell = cellAt(model, prodUs);
    expect(cell.state).toBe('current');
    expect(cell.version).toBe('2.0.0');
    expect(cell.lockedBy).toBe('r-1');
    expect(cellAt(model, { environment: 'dev', region: 'us-east' }).lockedBy).toBeUndefined();
  });

  it('cannot be deployed to, whatever the version', () => {
    expect(canDeploy(cellAt(model, prodUs), '2.1.0')).toBe(false);
    expect(isEligible(cellAt(model, prodUs), '2.1.0')).toBe(false);
    expect(canDeploy(cellAt(model, { environment: 'dev', region: 'us-east' }), '2.1.0')).toBe(true);
  });

  it('is tagged as in a rollout rather than as what is live on it', () => {
    expect(cellStateTag(cellAt(model, prodUs))?.label).toBe('in rollout');
  });

  it('says deploying while the rollout has a deploy under way there', () => {
    const deploying = buildMatrix({
      ...twoDimensions,
      application: application({ locked_targets: [{ targets: prodUs, rollout_id: 'r-1' }] }),
      deploys: [deploy(prodUs, 'running', '2.1.0')],
    });
    expect(cellStateTag(cellAt(deploying, prodUs))?.label).toBe('deploying');
  });
});

/**
 * A deploy freeze keeps every deploy off the targets it covers, and both grids
 * have to say so and why, whatever is live there.
 */
describe('a frozen target', () => {
  const prodUs = { environment: 'prod', region: 'us-east' };
  const freeze = {
    id: 'f-1',
    dimensions: { environment: ['prod'], region: ['us-east'] },
    reason: 'Christmas',
    created_by: 'alice',
    created_at: new Date(),
  };
  const frozen = application({ current_deployed_versions: [deployed(prodUs, '2.0.0')], deploy_freezes: [freeze] });
  const model = buildMatrix({ ...twoDimensions, application: frozen, deploys: [] });

  it('keeps what is live, is tagged frozen, and says why', () => {
    const cell = cellAt(model, prodUs);
    expect(cell.version).toBe('2.0.0');
    expect(cellStateTag(cell)?.label).toBe('frozen');
    expect(cellTitle(cell)).toContain('Christmas');
  });

  it('cannot be deployed to, and other targets can', () => {
    expect(canDeploy(cellAt(model, prodUs), '2.1.0')).toBe(false);
    expect(canDeploy(cellAt(model, { environment: 'dev', region: 'us-east' }), '2.1.0')).toBe(true);
  });

  it('says deploying while a deploy from before the freeze is under way', () => {
    const deploying = buildMatrix({ ...twoDimensions, application: frozen, deploys: [deploy(prodUs, 'running', '2.1.0')] });
    expect(cellStateTag(cellAt(deploying, prodUs))?.label).toBe('deploying');
  });

  it('freezes a combination an open dimension applies to, for every open value', () => {
    const dev = { environment: 'dev' };
    const open = buildMatrix({
      combinations: [dev, { environment: 'prod' }],
      dimensions: ['environment', 'branch'],
      openDimensions: new Map([[targetKey(dev), ['branch']]]),
      application: application({ deploy_freezes: [{ ...freeze, dimensions: { environment: ['dev'] } }] }),
      deploys: [],
    });
    expect(cellAt(open, dev).state).toBe('open');
    expect(cellStateTag(cellAt(open, dev))?.label).toBe('frozen');
    expect(canDeploy(cellAt(open, dev), '2.1.0')).toBe(false);
  });
});
