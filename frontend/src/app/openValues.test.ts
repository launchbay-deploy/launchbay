import { describe, expect, it } from 'vitest';
import type { DimensionConfig, OpenValueListResponseModel } from '../generated/src/models';
import { currentVersionLabel, hasOpenDimension, partitionOpenValues, retireBlocker } from './openValues';

function value(overrides: Partial<OpenValueListResponseModel> = {}): OpenValueListResponseModel {
  return {
    id: 'v1',
    dimension: 'branch',
    value: 'feature-a',
    status: 'active',
    created_at: new Date('2026-09-01T10:00:00Z'),
    updated_at: new Date('2026-09-01T10:00:00Z'),
    current_versions: [],
    ...overrides,
  };
}

function live(version: string, targets: Record<string, string> = { environment: 'dev', branch: 'feature-a' }) {
  return { targets, version, version_id: version, deploy_id: `d-${version}`, since: new Date('2026-09-02T10:00:00Z') };
}

function lastDeploy(status: NonNullable<OpenValueListResponseModel['last_deploy']>['status']) {
  return {
    id: 'deploy-1',
    status,
    targets: { environment: 'dev', branch: 'feature-a' },
    version: '1.0.0',
    version_id: 'v-1',
    started: new Date('2026-09-02T10:00:00Z'),
  };
}

describe('hasOpenDimension', () => {
  it('is false before the dimension group has loaded', () => {
    expect(hasOpenDimension(undefined)).toBe(false);
  });

  it('is false for a group of fixed dimensions, including one saved before types', () => {
    const config: DimensionConfig = { dimensions: { environment: ['dev', 'prod'] }, rules: [] };
    expect(hasOpenDimension(config)).toBe(false);
  });

  it('is true when one dimension is open', () => {
    const config: DimensionConfig = {
      dimensions: { environment: ['dev'], branch: [] },
      dimension_types: { environment: 'fixed', branch: 'open' },
      rules: [],
    };
    expect(hasOpenDimension(config)).toBe(true);
  });
});

describe('partitionOpenValues', () => {
  it('splits active from retired', () => {
    const { active, retired } = partitionOpenValues([
      value({ id: 'a', value: 'a' }),
      value({ id: 'b', value: 'b', status: 'retired' }),
    ]);
    expect(active.map((v) => v.id)).toEqual(['a']);
    expect(retired.map((v) => v.id)).toEqual(['b']);
  });

  it('orders active values by dimension and then value', () => {
    const { active } = partitionOpenValues([
      value({ id: '3', dimension: 'tenant', value: 'acme' }),
      value({ id: '2', value: 'zeta' }),
      value({ id: '1', value: 'alpha' }),
    ]);
    expect(active.map((v) => v.id)).toEqual(['1', '2', '3']);
  });

  it('orders retired values most recently retired first', () => {
    const { retired } = partitionOpenValues([
      value({ id: 'old', status: 'retired', updated_at: new Date('2026-09-01T00:00:00Z') }),
      value({ id: 'new', status: 'retired', updated_at: new Date('2026-09-03T00:00:00Z') }),
    ]);
    expect(retired.map((v) => v.id)).toEqual(['new', 'old']);
  });
});

describe('currentVersionLabel', () => {
  it('is a dash when nothing is live', () => {
    expect(currentVersionLabel(value())).toBe('—');
    expect(currentVersionLabel(value({ current_versions: null }))).toBe('—');
  });

  it('is the version when every target carrying the value has the same one', () => {
    expect(
      currentVersionLabel(
        value({ current_versions: [live('1.2.0'), live('1.2.0', { environment: 'dev', region: 'us', branch: 'feature-a' })] }),
      ),
    ).toBe('1.2.0');
  });

  it('lists each version, newest-named last, when targets differ', () => {
    expect(
      currentVersionLabel(
        value({ current_versions: [live('1.3.0'), live('1.2.0', { environment: 'dev', region: 'us', branch: 'feature-a' })] }),
      ),
    ).toBe('1.2.0, 1.3.0');
  });
});

describe('retireBlocker', () => {
  it('is nothing for an active value whose last deploy has finished', () => {
    expect(retireBlocker(value({ last_deploy: lastDeploy('success') }))).toBeUndefined();
    expect(retireBlocker(value({ last_deploy: lastDeploy('failure') }))).toBeUndefined();
    expect(retireBlocker(value())).toBeUndefined();
  });

  it('names an unfinished deploy, for every live status', () => {
    for (const status of ['pending', 'accepted', 'running', 'cancelling'] as const) {
      expect(retireBlocker(value({ last_deploy: lastDeploy(status) }))).toBe(
        `A deploy to it is ${status}; it can be retired once that finishes.`,
      );
    }
  });

  it('says a retired value is already retired', () => {
    expect(retireBlocker(value({ status: 'retired' }))).toBe('Already retired.');
  });
});
