import { describe, expect, it } from 'vitest';
import type { DimensionConfig } from '../generated/src/models';
import { targetKey } from './deployTargets';
import {
  collapseRotating,
  nextValuePicks,
  offeredValues,
  pickedValue,
  rotatingDimensionOf,
  rotationTargets,
  splitRotating,
  tallyTargets,
} from './rotationChoice';

/**
 * Which deploys the dialog creates for targets with a rotating dimension. The
 * dialog's grid shows each target once, without its slot; the slot is chosen
 * beside it: the next one, a given one, or every one.
 */

// slot rotates in prod only; eu has no c; dev has no slot.
const combinations = [
  { environment: 'prod', region: 'us', slot: 'a' },
  { environment: 'prod', region: 'us', slot: 'b' },
  { environment: 'prod', region: 'us', slot: 'c' },
  { environment: 'prod', region: 'eu', slot: 'a' },
  { environment: 'prod', region: 'eu', slot: 'b' },
  { environment: 'dev', region: 'us' },
];
const openDimensions = [null, null, null, ['branch'], ['branch'], null];
const prodUS = { environment: 'prod', region: 'us' };
const prodEU = { environment: 'prod', region: 'eu' };
const devUS = { environment: 'dev', region: 'us' };

describe('rotatingDimensionOf', () => {
  it('finds the rotating dimension', () => {
    const config: DimensionConfig = {
      dimensions: { environment: ['dev'], slot: ['a'] },
      dimension_types: { environment: 'fixed', slot: 'rotating' },
      rules: [],
    };
    expect(rotatingDimensionOf(config)).toBe('slot');
  });

  it('is undefined without one, or before the group has loaded', () => {
    expect(rotatingDimensionOf({ dimensions: { environment: ['dev'] }, rules: [] })).toBeUndefined();
    expect(rotatingDimensionOf(undefined)).toBeUndefined();
  });
});

describe('collapseRotating', () => {
  const collapsed = collapseRotating(combinations, openDimensions, 'slot');

  it('lists each target once without its slot, in the order first seen', () => {
    expect(collapsed.combinations).toEqual([prodUS, prodEU, devUS]);
  });

  it('keeps each target’s slots and open dimensions', () => {
    expect(collapsed.slots.get(targetKey(prodUS))).toEqual(['a', 'b', 'c']);
    expect(collapsed.slots.get(targetKey(prodEU))).toEqual(['a', 'b']);
    expect(collapsed.slots.has(targetKey(devUS))).toBe(false);
    expect(collapsed.openDimensions).toEqual([null, ['branch'], null]);
  });

  it('changes nothing without a rotating dimension', () => {
    const none = collapseRotating(combinations, openDimensions, undefined);
    expect(none.combinations).toBe(combinations);
    expect(none.openDimensions).toBe(openDimensions);
    expect(none.slots.size).toBe(0);
  });
});

describe('offeredValues', () => {
  const { slots } = collapseRotating(combinations, openDimensions, 'slot');

  it('offers the slots every chosen target has', () => {
    expect(offeredValues([prodUS], slots)).toEqual(['a', 'b', 'c']);
    expect(offeredValues([prodUS, prodEU, devUS], slots)).toEqual(['a', 'b']);
  });

  it('offers none when no chosen target rotates', () => {
    expect(offeredValues([devUS], slots)).toEqual([]);
  });
});

describe('rotationTargets', () => {
  const { slots } = collapseRotating(combinations, openDimensions, 'slot');
  const chosen = [prodUS, { ...prodEU, branch: 'feature-x' }, devUS];
  const open = new Set(['branch']);

  it('leaves the slot out for the next one', () => {
    expect(rotationTargets(chosen, 'slot', slots, { kind: 'next' }, open)).toEqual(chosen);
  });

  it('names the given slot', () => {
    expect(rotationTargets(chosen, 'slot', slots, { kind: 'value', value: 'b' }, open)).toEqual([
      { ...prodUS, slot: 'b' },
      { ...prodEU, branch: 'feature-x', slot: 'b' },
      devUS,
    ]);
  });

  it('names every slot of each target, keeping open values', () => {
    expect(rotationTargets(chosen, 'slot', slots, { kind: 'all' }, open)).toEqual([
      { ...prodUS, slot: 'a' },
      { ...prodUS, slot: 'b' },
      { ...prodUS, slot: 'c' },
      { ...prodEU, branch: 'feature-x', slot: 'a' },
      { ...prodEU, branch: 'feature-x', slot: 'b' },
      devUS,
    ]);
  });

  it('leaves everything as it is without a rotating dimension', () => {
    expect(rotationTargets(chosen, undefined, slots, { kind: 'all' })).toEqual(chosen);
  });
});

describe('splitRotating', () => {
  const { slots } = collapseRotating(combinations, openDimensions, 'slot');

  it('splits a target from a link into the target and its slot', () => {
    expect(splitRotating({ ...prodUS, slot: 'b' }, 'slot', slots)).toEqual({ target: prodUS, slot: 'b' });
  });

  it('leaves a target without a slot whole', () => {
    expect(splitRotating(devUS, 'slot', slots)).toEqual({ target: devUS });
    expect(splitRotating(prodUS, 'slot', slots)).toEqual({ target: prodUS });
  });
});

describe('pickedValue', () => {
  it('is the slot preflight filled in', () => {
    expect(pickedValue(prodUS, { ...prodUS, slot: 'b' }, 'slot')).toBe('b');
  });

  it('is undefined when the slot was named, or nothing was picked', () => {
    expect(pickedValue({ ...prodUS, slot: 'a' }, { ...prodUS, slot: 'a' }, 'slot')).toBeUndefined();
    expect(pickedValue(prodUS, prodUS, 'slot')).toBeUndefined();
  });
});

describe('nextValuePicks', () => {
  const { slots } = collapseRotating(combinations, openDimensions, 'slot');

  it('says, for each target that rotates, what preflight picked or why it could not', () => {
    const preflighted = new Map([
      [targetKey(prodUS), { picked: { ...prodUS, slot: 'b' } }],
      [targetKey(prodEU), { refusal: 'slot=a has a deploy that has not finished' }],
    ]);
    expect(nextValuePicks([prodUS, prodEU, devUS], 'slot', slots, preflighted)).toEqual([
      { target: targetKey(prodUS), slot: 'b', refusal: undefined },
      { target: targetKey(prodEU), slot: undefined, refusal: 'slot=a has a deploy that has not finished' },
    ]);
  });

  it('says nothing yet before preflight answers', () => {
    expect(nextValuePicks([prodUS], 'slot', slots, undefined)).toEqual([
      { target: targetKey(prodUS), slot: undefined, refusal: undefined },
    ]);
  });
});

describe('tallyTargets', () => {
  it('counts the deploys by a dimension’s value, in the order first seen', () => {
    expect(tallyTargets([{ ...prodUS, slot: 'a' }, { ...prodUS, slot: 'b' }, devUS], 'environment')).toEqual([
      { value: 'prod', count: 2 },
      { value: 'dev', count: 1 },
    ]);
  });
});
