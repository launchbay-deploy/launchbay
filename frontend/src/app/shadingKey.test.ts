import { describe, expect, it } from 'vitest';
import { keepShadingKey, shadingKeyOptions } from './shadingKey';

const declaring = (...keys: string[]) => ({
  version_metadata_requirements: keys.map((key, i) => ({ key, type: 'string' as const, optional: i % 2 === 1 })),
});

describe('shadingKeyOptions', () => {
  it('offers every declared metadata key, optional ones included, in declared order', () => {
    expect(shadingKeyOptions(declaring('db', 'chart', 'git_commit'))).toEqual(['db', 'chart', 'git_commit']);
  });

  it('leaves out keys not yet typed and repeated keys', () => {
    expect(shadingKeyOptions(declaring('db', '', ' ', 'db'))).toEqual(['db']);
  });

  it('offers nothing without version requirements', () => {
    expect(shadingKeyOptions(undefined)).toEqual([]);
  });
});

describe('keepShadingKey', () => {
  it('keeps a key the requirements still declare', () => {
    expect(keepShadingKey('chart', declaring('db', 'chart'))).toBe('chart');
  });

  it('turns shading off when the requirements stop declaring the key', () => {
    expect(keepShadingKey('chart', declaring('db'))).toBe('');
    expect(keepShadingKey('db', undefined)).toBe('');
  });

  it('keeps no shading as it is', () => {
    expect(keepShadingKey('', declaring('db'))).toBe('');
  });
});
