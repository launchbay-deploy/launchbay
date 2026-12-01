import { describe, expect, it } from 'vitest';
import { hasInvalidDeploys, invalidDeploysHeadline } from './invalidDeploys';

describe('hasInvalidDeploys', () => {
  it('is false before the count has loaded', () => {
    expect(hasInvalidDeploys(null)).toBe(false);
  });

  it('is false when there are none', () => {
    expect(hasInvalidDeploys({ invalid_deploy_count: 0, invalid_combinations: [] })).toBe(false);
  });

  it('is true when there are some', () => {
    expect(hasInvalidDeploys({ invalid_deploy_count: 2, invalid_combinations: [{ env: 'staging' }] })).toBe(true);
  });
});

describe('invalidDeploysHeadline', () => {
  it('names one deploy to one target', () => {
    expect(invalidDeploysHeadline({ invalid_deploy_count: 1, invalid_combinations: [{ env: 'staging' }] })).toBe(
      '1 deploy is to a deploy target this application’s dimension group no longer permits:',
    );
  });

  it('names several deploys to several targets', () => {
    expect(
      invalidDeploysHeadline({
        invalid_deploy_count: 3,
        invalid_combinations: [{ env: 'staging' }, { env: 'qa' }],
      }),
    ).toBe('3 deploys are to 2 deploy targets this application’s dimension group no longer permits:');
  });
});
