import { describe, expect, it } from 'vitest';
import { invalidVariableNames, suggestedVariableName, variableNameProblem } from './variableNames';

describe('invalidVariableNames', () => {
  it('accepts letters, digits and underscores', () => {
    expect(invalidVariableNames(['environment', 'cloud_provider', 'Region2', '_x'])).toEqual([]);
  });

  it('returns the offenders sorted', () => {
    expect(invalidVariableNames(['ok', 'has space', 'cloud-provider', 'build.number'])).toEqual([
      'build.number',
      'cloud-provider',
      'has space',
    ]);
  });
});

describe('suggestedVariableName', () => {
  it('replaces every other character with an underscore', () => {
    expect(suggestedVariableName('cloud-provider')).toBe('cloud_provider');
    expect(suggestedVariableName('build.number')).toBe('build_number');
    expect(suggestedVariableName('has space')).toBe('has_space');
  });
});

describe('variableNameProblem', () => {
  it('says nothing about a valid or empty name', () => {
    expect(variableNameProblem('dimension', 'environment')).toBeNull();
    expect(variableNameProblem('dimension', '')).toBeNull();
  });

  it('explains the rule and suggests a name', () => {
    expect(variableNameProblem('dimension', 'cloud-provider')).toBe(
      'Dimension names can only use letters, digits and underscores, because each one becomes a template variable. Try “cloud_provider”.',
    );
  });

  it('names every offending metadata key', () => {
    expect(variableNameProblem('metadata key', ['git-sha', 'commit', 'build.number'])).toBe(
      'Metadata keys can only use letters, digits and underscores, because each one becomes a template variable. Rename “build.number” to “build_number” and “git-sha” to “git_sha”.',
    );
  });
});
