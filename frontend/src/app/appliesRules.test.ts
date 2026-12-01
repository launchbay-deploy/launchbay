import { describe, expect, it } from 'vitest';
import type { DimensionRule } from '../generated/src/models';
import { appliesRuleProblem, changeRuleType, dimensionsAnAppliesRuleCanBeAbout } from './appliesRules';

/**
 * Authoring an applies rule in the dimension group editor: a rule saying one
 * dimension applies only to the deploy targets its "when" matches.
 */

const dimensions = { environment: ['dev', 'prod'], region: ['us', 'eu'] };

function applies(parts: Partial<DimensionRule> = {}): DimensionRule {
  return { rule_type: 'applies', priority: 1, when: {}, ...parts };
}

describe('changing a rule to or from applies', () => {
  it('drops then and asks for a dimension when it becomes an applies rule', () => {
    const rule: DimensionRule = {
      rule_type: 'restrict',
      priority: 2,
      when: { environment: ['prod'] },
      then: { region: ['us'] },
    };

    expect(changeRuleType(rule, 'applies')).toEqual({
      rule_type: 'applies',
      priority: 2,
      when: { environment: ['prod'] },
      dimension: '',
    });
  });

  it('drops the dimension and starts an empty then when it stops being one', () => {
    const rule = applies({ dimension: 'region', when: { environment: ['prod'] } });

    expect(changeRuleType(rule, 'forbid')).toEqual({
      rule_type: 'forbid',
      priority: 1,
      when: { environment: ['prod'] },
      then: {},
    });
  });

  it('keeps then when switching between restrict and forbid', () => {
    const rule: DimensionRule = { rule_type: 'restrict', priority: 1, when: {}, then: { region: ['us'] } };

    expect(changeRuleType(rule, 'forbid').then).toEqual({ region: ['us'] });
  });
});

describe('what is wrong with an applies rule', () => {
  it('accepts one naming a declared dimension and a condition on another', () => {
    expect(appliesRuleProblem(applies({ dimension: 'region', when: { environment: ['prod'] } }), dimensions)).toBeUndefined();
  });

  it('asks for the dimension it is about', () => {
    expect(appliesRuleProblem(applies({ when: { environment: ['prod'] } }), dimensions)).toMatch(/which dimension/i);
  });

  it('refuses a dimension the group does not declare', () => {
    expect(
      appliesRuleProblem(applies({ dimension: 'tenant', when: { environment: ['prod'] } }), dimensions),
    ).toMatch(/tenant.*does not exist/);
  });

  it('asks where it applies', () => {
    expect(appliesRuleProblem(applies({ dimension: 'region' }), dimensions)).toMatch(/where/i);
    expect(appliesRuleProblem(applies({ dimension: 'region', when: { environment: [] } }), dimensions)).toMatch(
      /where/i,
    );
  });

  it('refuses a condition on the dimension itself', () => {
    expect(appliesRuleProblem(applies({ dimension: 'region', when: { region: ['us'] } }), dimensions)).toMatch(
      /itself/,
    );
  });

  it('refuses a condition on a dimension the group does not declare', () => {
    expect(appliesRuleProblem(applies({ dimension: 'region', when: { stage: ['prod'] } }), dimensions)).toMatch(
      /stage.*does not exist/,
    );
  });

  it('has nothing to say about other kinds of rule', () => {
    expect(appliesRuleProblem({ rule_type: 'restrict', priority: 1, when: {}, then: {} }, dimensions)).toBeUndefined();
  });
});

describe('which dimensions an applies rule can be about', () => {
  it('offers every dimension not already in its condition', () => {
    expect(dimensionsAnAppliesRuleCanBeAbout(applies({ when: { environment: ['prod'] } }), ['environment', 'region'])).toEqual([
      'region',
    ]);
  });
});
