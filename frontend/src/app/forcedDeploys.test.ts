import { describe, expect, it } from 'vitest';
import type { ApplicationDetailResponseModel, DeployListResponseModel } from '../generated/src/models';
import { buildMatrix, canDeploy, isEligible } from './matrixModel';
import { targetKey } from './deployTargets';
import { refusalsByCell, withRefusals } from './requirementRefusals';
import { summarise } from './targetSelection';
import { forcedMarker, refusedOnlyByRequirements, rulesToBreak, rulesToForce } from './forcedDeploys';

/**
 * Forcing a deploy past the deployment requirements from the deploy dialog,
 * and how a forced deploy is marked afterwards.
 */

const prod = { environment: 'prod' };
const dev = { environment: 'dev' };

const refusal = (rule: string) => ({
  deployment_rule: rule,
  deployment_rule_position: 1,
  requirement: 'semver_release_only',
  reason: 'not a release version',
  message: `Deployment rule '${rule}' refuses 2.0.0-rc1: not a release version`,
});

function blockedModel(forcible: boolean) {
  const application = { current_deployed_versions: [], available_upgrades: [] } as unknown as ApplicationDetailResponseModel;
  const model = buildMatrix({ application, dimensions: ['environment'], combinations: [prod, dev], deploys: [] });
  return withRefusals(
    model,
    refusalsByCell(model, [
      { targets: prod, refusals: [refusal('Prod releases only'), refusal('Dated releases')] },
      { targets: dev, refusals: [] },
    ]),
    { forcible },
  );
}

describe('a blocked target', () => {
  it('can be chosen for a forced deploy when the application allows forcing', () => {
    const cell = blockedModel(true).cells.get(targetKey(prod))!;
    expect(canDeploy(cell, '2.0.0-rc1')).toBe(true);
    expect(isEligible(cell, '2.0.0-rc1')).toBe(false);
  });

  it('adds nothing to the eligible count once it is chosen: only dev is eligible', () => {
    const summary = summarise(blockedModel(true), new Set([targetKey(prod)]), '2.0.0-rc1', 'environment');
    expect(summary.cells).toHaveLength(1);
    expect(summary.eligible).toBe(1);
  });

  it('cannot be chosen at all when the application does not', () => {
    expect(canDeploy(blockedModel(false).cells.get(targetKey(prod))!, '2.0.0-rc1')).toBe(false);
  });
});

describe('rulesToBreak', () => {
  it('names every deployment rule a forced deploy to the chosen targets would break', () => {
    const model = blockedModel(true);
    expect(rulesToBreak(model, new Set([targetKey(prod), targetKey(dev)]))).toEqual(['Prod releases only', 'Dated releases']);
    expect(rulesToBreak(model, new Set([targetKey(dev)]))).toEqual([]);
  });
});

describe('forcedMarker', () => {
  it('marks a forced deploy and says who, why and which rules', () => {
    const deploy = {
      forced: { reason: 'prod is down', deployment_rules: ['Prod releases only'], forced_by: 'alice' },
    } as unknown as DeployListResponseModel;
    expect(forcedMarker(deploy)).toEqual({
      label: 'forced',
      title: 'Forced by alice past Prod releases only: prod is down',
    });
  });

  it('leaves any other deploy unmarked', () => {
    expect(forcedMarker({} as DeployListResponseModel)).toBeNull();
  });
});

describe('rulesToForce', () => {
  const preflightRefusals = [refusal('Picked slot rule')];

  it("takes in the grid's and preflight's refusals when the application allows forcing", () => {
    expect(
      rulesToForce({ allowed: true, model: blockedModel(true), selected: new Set([targetKey(prod)]), preflightRefusals }),
    ).toEqual(['Prod releases only', 'Dated releases', 'Picked slot rule']);
  });

  it('is empty when it does not, whatever preflight found, so nothing offers a force', () => {
    expect(
      rulesToForce({ allowed: false, model: blockedModel(false), selected: new Set([targetKey(prod)]), preflightRefusals }),
    ).toEqual([]);
  });
});

describe('refusedOnlyByRequirements', () => {
  it('is a preflight refusal a force would set aside', () => {
    expect(refusedOnlyByRequirements([{ attribute: 'deployment_requirements', error: 'x' }])).toBe(true);
    expect(
      refusedOnlyByRequirements([
        { attribute: 'deployment_requirements', error: 'x' },
        { attribute: 'targets', error: 'y' },
      ]),
    ).toBe(false);
    expect(refusedOnlyByRequirements([])).toBe(false);
  });
});
