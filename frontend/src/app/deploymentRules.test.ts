import { describe, expect, it } from 'vitest';
import type { DimensionConfig } from '../generated/src/models';
import { compatibilityKeyHint, compatibilityKeyOf, describePatternTry, matchableDimensions, newRequirement, patternOf, problemsByRule, unfinishedMatches, withMatchDimension, withMatchValue, withCompatibilityKey, withoutMatchDimension, withoutMatchValue } from './deploymentRules';

describe('problemsByRule', () => {
  const problems = [
    { message: 'Deployment rule 1: a name is required', location: 'body.deployment_requirements.rules[0].name' },
    { message: "Deployment rule 'Prod': unknown requirement type 'x'", location: 'body.deployment_requirements.rules[2].requirements[0].type' },
    { message: "Deployment rule 'Prod': another", location: 'body.deployment_requirements.rules[2].requirements[1].type' },
    { message: 'the version type cannot change away from semver', location: 'body.version_requirements.version_type' },
  ];

  it('files each refusal under the deployment rule it is about', () => {
    const { byRule } = problemsByRule(problems);
    expect(byRule.get(0)).toEqual(['Deployment rule 1: a name is required']);
    expect(byRule.get(1)).toBeUndefined();
    expect(byRule.get(2)).toEqual(["Deployment rule 'Prod': unknown requirement type 'x'", "Deployment rule 'Prod': another"]);
  });

  it('keeps refusals about no deployment rule apart', () => {
    expect(problemsByRule(problems).other).toEqual(['the version type cannot change away from semver']);
  });
});

describe("editing a rule's match", () => {
  it('adds a dimension with no values yet, for values to be picked into', () => {
    expect(withMatchDimension({ region: ['eu'] }, 'environment')).toEqual({ region: ['eu'], environment: [] });
  });

  it('adds a picked value once', () => {
    const match = withMatchValue(withMatchValue({ environment: [] }, 'environment', 'prod'), 'environment', 'prod');
    expect(match).toEqual({ environment: ['prod'] });
  });

  it('keeps a dimension whose last value is removed, so it shows as incomplete rather than vanishing', () => {
    expect(withoutMatchValue({ environment: ['prod', 'dev'] }, 'environment', 'prod')).toEqual({ environment: ['dev'] });
    expect(withoutMatchValue({ environment: ['prod'] }, 'environment', 'prod')).toEqual({ environment: [] });
  });

  it('removes a dimension and its values', () => {
    expect(withoutMatchDimension({ region: ['eu'], environment: ['prod'] }, 'region')).toEqual({ environment: ['prod'] });
  });
});

describe('unfinishedMatches', () => {
  it('names each rule dimension added without a value, which would match no deploy target', () => {
    expect(
      unfinishedMatches({
        rules: [
          { name: 'Prod', match: { dimensions: { environment: ['prod'], region: [] } }, requirements: [] },
          { name: '', match: { dimensions: { environment: null } }, requirements: [] },
        ],
      }),
    ).toEqual(["Deployment rule 'Prod': pick a value for region, or remove it", 'Deployment rule 2: pick a value for environment, or remove it']);
  });

  it('finds nothing in finished rules, or in none', () => {
    expect(unfinishedMatches({ rules: [{ name: 'Prod', match: { dimensions: { environment: ['prod'] } }, requirements: [] }] })).toEqual([]);
    expect(unfinishedMatches(undefined)).toEqual([]);
  });
});

const group: DimensionConfig = {
  dimensions: { environment: ['dev', 'prod'], region: ['eu', 'us'], branch: [] },
  dimension_types: { environment: 'fixed', region: 'fixed', branch: 'open' },
  rules: [],
};

describe('matchableDimensions', () => {
  it("offers the group's dimensions the match does not name yet, leaving out open ones", () => {
    expect(matchableDimensions(group, { environment: ['prod'] })).toEqual(['region']);
    expect(matchableDimensions(group, {})).toEqual(['environment', 'region']);
  });
});

describe('describePatternTry', () => {
  it('says whether the version matched, or why the pattern cannot be used', () => {
    expect(describePatternTry('1.2.3', { valid: true, matches: true })).toEqual({ ok: true, text: '1.2.3 matches' });
    expect(describePatternTry('1.2.3-rc1', { valid: true, matches: false })).toEqual({
      ok: false,
      text: '1.2.3-rc1 does not match, so this rule would refuse it',
    });
    expect(describePatternTry('1.2.3', { valid: false, matches: false, problem: 'it does not compile' })).toEqual({
      ok: false,
      text: 'it does not compile',
    });
  });
});

describe('newRequirement', () => {
  it('gives a version pattern an empty pattern to fill in', () => {
    expect(newRequirement('version_pattern')).toEqual({ type: 'version_pattern', config: { pattern: '' } });
    expect(newRequirement('semver_release_only')).toEqual({ type: 'semver_release_only' });
  });
});

describe('patternOf', () => {
  it("reads a version pattern requirement's pattern", () => {
    expect(patternOf({ type: 'version_pattern', config: { pattern: '\\d+' } })).toBe('\\d+');
    expect(patternOf({ type: 'version_pattern', config: { pattern: 4 } })).toBe('');
    expect(patternOf({ type: 'version_pattern' })).toBe('');
  });
});

describe('compatibilityKeyHint', () => {
  const required = { version_metadata_requirements: [{ key: 'migrationHash' }] };

  it('says nothing without a compatibility key', () => {
    expect(compatibilityKeyHint('', undefined)).toBeUndefined();
  });

  it('says nothing when version requirements make the key required', () => {
    expect(compatibilityKeyHint('migrationHash', required)).toBeUndefined();
    expect(compatibilityKeyHint('migrationHash', { version_metadata_requirements: [{ key: 'migrationHash', optional: false }] })).toBeUndefined();
  });

  it('suggests requiring a key versions may leave out', () => {
    const hint = "Versions are not required to have migrationHash, and a downgrade to or from a version without it is refused. Require it under the application's version metadata requirements.";
    expect(compatibilityKeyHint('migrationHash', undefined)).toBe(hint);
    expect(compatibilityKeyHint('migrationHash', { version_metadata_requirements: [{ key: 'other' }] })).toBe(hint);
    expect(compatibilityKeyHint('migrationHash', { version_metadata_requirements: [{ key: 'migrationHash', optional: true }] })).toBe(hint);
  });
});

describe('a no_downgrade requirement', () => {
  it('starts without a compatibility key', () => {
    expect(newRequirement('no_downgrade')).toEqual({ type: 'no_downgrade' });
    expect(compatibilityKeyOf(newRequirement('no_downgrade'))).toBe('');
  });

  it('reads its compatibility key', () => {
    expect(compatibilityKeyOf({ type: 'no_downgrade', config: { compatibility_key: 'migrationHash' } })).toBe('migrationHash');
  });

  it('drops the config when the key is cleared, rather than saving an empty key', () => {
    expect(withCompatibilityKey('migrationHash')).toEqual({ config: { compatibility_key: 'migrationHash' } });
    expect(withCompatibilityKey('  ')).toEqual({ config: undefined });
  });
});
