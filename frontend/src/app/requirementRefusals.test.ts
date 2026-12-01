import { describe, expect, it } from 'vitest';
import type { ApplicationDetailResponseModel } from '../generated/src/models';
import { buildMatrix, canDeploy, cellStateTag, isEligible } from './matrixModel';
import { targetKey } from './deployTargets';
import { eligibleKeys, summarise } from './targetSelection';
import { blockedTargets, checkTargets, refusalsByCell, refusedRules, withRefusals } from './requirementRefusals';

/**
 * Targets a version's deployment requirements refuse. The API judges them;
 * the dialog only shows the answer, so a refused target is blocked rather
 * than eligible, and says which deployment rule blocks it.
 */

const prod = { environment: 'prod' };
const dev = { environment: 'dev' };

function model() {
  const application = {
    current_deployed_versions: [
      { dimensions: prod, version: '1.0.0', deploy_id: 'd1' },
      { dimensions: dev, version: '1.0.0', deploy_id: 'd2' },
    ],
    available_upgrades: [],
  } as unknown as ApplicationDetailResponseModel;
  return buildMatrix({ application, dimensions: ['environment'], combinations: [prod, dev], deploys: [] });
}

const refusal = {
  deployment_rule: 'Prod releases only',
  deployment_rule_position: 1,
  requirement: 'semver_release_only',
  reason: 'not a release version',
  message: "Deployment rule 'Prod releases only' refuses 2.0.0-rc1: not a release version",
};

describe('withRefusals', () => {
  const refused = withRefusals(model(), refusalsByCell(model(), [
    { targets: prod, refusals: [refusal] },
    { targets: dev, refusals: [] },
  ]));

  it('makes a refused target neither deployable nor eligible', () => {
    const cell = refused.cells.get(targetKey(prod))!;
    expect(canDeploy(cell, '2.0.0-rc1')).toBe(false);
    expect(isEligible(cell, '2.0.0-rc1')).toBe(false);
    expect(isEligible(refused.cells.get(targetKey(dev))!, '2.0.0-rc1')).toBe(true);
  });

  it('does not count a refused target as eligible', () => {
    expect([...eligibleKeys(refused, '2.0.0-rc1')]).toEqual([targetKey(dev)]);
    expect(summarise(refused, new Set(), '2.0.0-rc1', 'environment').eligible).toBe(1);
  });

  it('tags a refused target as blocked, naming the rule', () => {
    expect(cellStateTag(refused.cells.get(targetKey(prod))!)).toEqual({
      label: 'blocked · Prod releases only',
      color: 'text-err-text',
    });
  });
});

describe('refusedRules', () => {
  it('names each deployment rule once, an unnamed one by its position', () => {
    expect(
      refusedRules([
        refusal,
        { ...refusal, requirement: 'version_pattern' },
        { ...refusal, deployment_rule: '', deployment_rule_position: 3 },
      ]),
    ).toEqual(['Prod releases only', 'Deployment rule 3']);
  });
});

describe('a target whose rotating slot is chosen beside the grid', () => {
  function rotatingModel() {
    const application = { current_deployed_versions: [], available_upgrades: [] } as unknown as ApplicationDetailResponseModel;
    return buildMatrix({
      application,
      dimensions: ['environment'],
      combinations: [prod],
      deploys: [],
      rotating: { dimension: 'slot', slots: new Map([[targetKey(prod), ['a', 'b']]]) },
    });
  }

  it('is checked once per slot, since a deployment rule may name one', () => {
    expect(checkTargets(rotatingModel())).toEqual([
      { environment: 'prod', slot: 'a' },
      { environment: 'prod', slot: 'b' },
    ]);
  });

  it('is blocked only when every slot is refused', () => {
    const some = refusalsByCell(rotatingModel(), [
      { targets: { environment: 'prod', slot: 'a' }, refusals: [refusal] },
      { targets: { environment: 'prod', slot: 'b' }, refusals: [] },
    ]);
    expect(some.size).toBe(0);

    const all = refusalsByCell(rotatingModel(), [
      { targets: { environment: 'prod', slot: 'a' }, refusals: [refusal] },
      { targets: { environment: 'prod', slot: 'b' }, refusals: [refusal] },
    ]);
    expect(all.get(targetKey(prod))).toEqual([refusal]);
  });
});

describe('blockedTargets', () => {
  it('lists each blocked target with every reason, so it is readable without hovering', () => {
    const unevaluable = {
      ...refusal,
      deployment_rule: 'Future',
      requirement: 'require_approval',
      reason: "unknown requirement type 'require_approval'",
      message: "Deployment rule 'Future' refuses 2.0.0-rc1: unknown requirement type 'require_approval'",
    };
    const refused = withRefusals(model(), refusalsByCell(model(), [
      { targets: prod, refusals: [refusal, unevaluable] },
      { targets: dev, refusals: [] },
    ]));
    expect(blockedTargets(refused)).toEqual([
      { target: prod, messages: [refusal.message, unevaluable.message] },
    ]);
  });
});
