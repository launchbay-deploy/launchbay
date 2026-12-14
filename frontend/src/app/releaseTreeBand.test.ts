import { describe, expect, it } from 'vitest';
import { placeBoxes } from './releaseTreeBand';

/**
 * Placing the boxes of the deploy target band: each over its dot where it can
 * be, never overlapping the one before it.
 */
describe('placeBoxes', () => {
  it('centres each box over its dot when there is room', () => {
    expect(placeBoxes(0, [{ centre: 100, width: 40 }, { centre: 200, width: 40 }])).toEqual([80, 180]);
  });

  it('shifts a box right to clear the one before it, keeping a gap of 6', () => {
    expect(placeBoxes(0, [{ centre: 100, width: 60 }, { centre: 140, width: 60 }])).toEqual([70, 136]);
  });

  it('slides the box before left instead when the clash is small and there is room behind it', () => {
    // The second box wants 150..210; the first ends at 150, so they clash by 6.
    expect(placeBoxes(0, [{ centre: 120, width: 60 }, { centre: 180, width: 60 }])).toEqual([84, 150]);
  });

  it('does not slide the box before into the one before that', () => {
    // The second box sits right after the first, so it cannot make room for the third.
    expect(placeBoxes(0, [{ centre: 50, width: 40 }, { centre: 85, width: 60 }, { centre: 160, width: 60 }])).toEqual([30, 76, 142]);
  });

  it('shifts rather than slides when the clash is large', () => {
    expect(placeBoxes(0, [{ centre: 100, width: 60 }, { centre: 120, width: 60 }])).toEqual([70, 136]);
  });

  it('keeps a box right of the start of the band, even if that moves it off its dot', () => {
    expect(placeBoxes(24, [{ centre: 30, width: 40 }])).toEqual([24]);
  });
});
