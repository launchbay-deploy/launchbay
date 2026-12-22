import { describe, expect, it } from 'vitest';
import { freezeOf } from './deployFreezes';

const freeze = (id: string, dimensions: Record<string, string[] | null>) => ({ id, dimensions, reason: id, created_by: 'alice' });

/** The same answers MatchesDeployTarget gives on the server, which has the last word. */
describe('freezeOf', () => {
  const prodUs = { environment: 'prod', region: 'us-east' };

  it('needs every dimension the freeze names, and takes any of its values', () => {
    const one = [freeze('a', { environment: ['staging', 'prod'], region: ['us-east'] })];
    expect(freezeOf(one, prodUs)?.id).toBe('a');
    expect(freezeOf(one, { environment: 'prod', region: 'eu' })).toBeUndefined();
  });

  it('covers every target when the freeze names no dimension', () => {
    expect(freezeOf([freeze('all', {})], prodUs)?.id).toBe('all');
  });

  it('does not cover a target without a dimension the freeze names, or one named with no values', () => {
    expect(freezeOf([freeze('a', { region: ['us-east'] })], { environment: 'prod' })).toBeUndefined();
    expect(freezeOf([freeze('a', { region: null })], prodUs)).toBeUndefined();
  });

  it('gives the first of several, as the server does', () => {
    expect(freezeOf([freeze('a', { environment: ['prod'] }), freeze('b', {})], prodUs)?.id).toBe('a');
    expect(freezeOf(undefined, prodUs)).toBeUndefined();
  });
});
