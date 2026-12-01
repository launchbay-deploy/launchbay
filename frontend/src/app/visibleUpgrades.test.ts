import { describe, expect, it } from 'vitest';
import { visibleUpgrades } from './visibleUpgrades';

/**
 * Which Available Upgrades the panel lists before being asked for the rest.
 * An application with a long version history would otherwise push the matrix
 * off the page under hundreds of headline rows.
 */

/** Upgrades in the order the API lists them: newest first. */
function upgrades(...versions: string[]) {
  return versions.map((version) => ({ versionId: `v-${version}`, version }));
}

function names(list: { version: string }[]) {
  return list.map((upgrade) => upgrade.version);
}

describe('visibleUpgrades', () => {
  it('shows every upgrade when there are fewer than the limit', () => {
    const result = visibleUpgrades(upgrades('1.3.0', '1.2.0', '1.1.0'), new Set(), 10);

    expect(names(result.shown)).toEqual(['1.3.0', '1.2.0', '1.1.0']);
    expect(result.hidden).toBe(0);
  });

  it('shows every upgrade when there are exactly as many as the limit', () => {
    const result = visibleUpgrades(upgrades('1.3.0', '1.2.0', '1.1.0'), new Set(), 3);

    expect(names(result.shown)).toEqual(['1.3.0', '1.2.0', '1.1.0']);
    expect(result.hidden).toBe(0);
  });

  it('shows only the newest upgrades past the limit when none of them is live', () => {
    const result = visibleUpgrades(
      upgrades('1.5.0', '1.4.0', '1.3.0', '1.2.0', '1.1.0'),
      new Set(),
      3,
    );

    expect(names(result.shown)).toEqual(['1.5.0', '1.4.0', '1.3.0']);
    expect(result.hidden).toBe(2);
  });

  it('keeps a version live on some target in view, in its place, even past the limit', () => {
    // Staging runs 2.0.0 and prod is further back; 2.0.0 is what gets rolled
    // forward, so it cannot vanish behind newer releases nobody has deployed.
    const result = visibleUpgrades(
      upgrades('2.3.0', '2.2.0', '2.1.0', '2.0.0', '1.1.0'),
      new Set(['v-2.0.0']),
      2,
    );

    expect(names(result.shown)).toEqual(['2.3.0', '2.2.0', '2.0.0']);
    expect(result.hidden).toBe(2);
  });
});
