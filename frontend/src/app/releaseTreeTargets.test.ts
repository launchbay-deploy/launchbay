import { describe, expect, it } from 'vitest';
import { sortedTargets, targetName } from './releaseTreeTargets';

describe('sortedTargets', () => {
  it('reads each target by dimension name', () => {
    expect(sortedTargets([{ stage: 'prod', region: 'eu' }])).toEqual([
      [
        { dimension: 'region', value: 'eu' },
        { dimension: 'stage', value: 'prod' },
      ],
    ]);
  });

  it('sorts the targets by their values read that way', () => {
    const targets = sortedTargets([
      { stage: 'prod', region: 'us' },
      { stage: 'dev', region: 'us' },
      { stage: 'prod', region: 'eu' },
    ]);
    expect(targets.map(targetName)).toEqual(['eu prod', 'us dev', 'us prod']);
  });

  it('leaves no targets as none', () => {
    expect(sortedTargets([])).toEqual([]);
  });

  it('does not change the targets it is given', () => {
    const targets = [{ b: '2', a: '1' }, { b: '1', a: '0' }];
    sortedTargets(targets);
    expect(targets).toEqual([{ b: '2', a: '1' }, { b: '1', a: '0' }]);
  });
});
