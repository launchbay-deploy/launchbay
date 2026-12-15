import { describe, expect, it } from 'vitest';
import { keepMetadataKey, metadataKeyOptions } from './metadataKeySetting';

const declaring = (...keys: string[]) => ({
  version_metadata_requirements: keys.map((key, i) => ({ key, type: 'string' as const, optional: i % 2 === 1 })),
});

describe('metadataKeyOptions', () => {
  it('offers every declared metadata key, optional ones included, in declared order', () => {
    expect(metadataKeyOptions(declaring('db', 'chart', 'git_commit'))).toEqual(['db', 'chart', 'git_commit']);
  });

  it('leaves out keys not yet typed and repeated keys', () => {
    expect(metadataKeyOptions(declaring('db', '', ' ', 'db'))).toEqual(['db']);
  });

  it('offers nothing without version requirements', () => {
    expect(metadataKeyOptions(undefined)).toEqual([]);
  });
});

describe('keepMetadataKey', () => {
  it('keeps a key the requirements still declare', () => {
    expect(keepMetadataKey('chart', declaring('db', 'chart'))).toBe('chart');
  });

  it('turns the setting off when the requirements stop declaring the key', () => {
    expect(keepMetadataKey('chart', declaring('db'))).toBe('');
    expect(keepMetadataKey('db', undefined)).toBe('');
  });

  it('keeps a setting that is off as it is', () => {
    expect(keepMetadataKey('', declaring('db'))).toBe('');
  });
});
