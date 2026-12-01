import { describe, expect, it } from 'vitest';
import type { DimensionConfig } from '../generated/src/models';
import {
  DIMENSION_TYPES,
  ROTATION_MODES,
  rotationModeOf,
  withRotationMode,
  addDimension,
  conditionDimensions,
  dimensionTypeOf,
  dimensionTypeProblem,
  withDimensionType,
  withoutDimension,
  withNewDimensions,
  dimensionValuesProblem,
  DIMENSION_VALUE_FORMAT,
  type NewDimension,
} from './dimensionTypes';

/**
 * Dimension types in the dimension group editor: a dimension is fixed, with a
 * value list, or open, with none (see "Dimension Type" in the backend
 * glossary). The problems mirror what the API refuses on save.
 */

function config(parts: Partial<DimensionConfig> = {}): DimensionConfig {
  return {
    dimensions: { environment: ['dev', 'prod'], branch: [] },
    dimension_types: { environment: 'fixed', branch: 'open' },
    rules: [],
    ...parts,
  };
}

describe('the type of a dimension', () => {
  it('reads a dimension with no type as fixed', () => {
    const old = config({ dimension_types: undefined });
    expect(dimensionTypeOf(old, 'environment')).toBe('fixed');
    expect(dimensionTypeOf(old, 'branch')).toBe('fixed');
    expect(dimensionTypeOf(config(), 'branch')).toBe('open');
  });
});

describe('adding a dimension', () => {
  it('adds a fixed dimension with its values', () => {
    const added = addDimension(config(), 'region', 'fixed', 'us, eu');
    expect(added.problem).toBeUndefined();
    expect(added.config?.dimensions.region).toEqual(['us', 'eu']);
    expect(added.config?.dimension_types?.region).toBe('fixed');
  });

  it('adds an open dimension with no values', () => {
    const added = addDimension(config(), 'tenant', 'open', '');
    expect(added.problem).toBeUndefined();
    expect(added.config?.dimensions.tenant).toEqual([]);
    expect(added.config?.dimension_types?.tenant).toBe('open');
  });

  it('ignores values typed for an open dimension', () => {
    const added = addDimension(config(), 'tenant', 'open', 'a, b');
    expect(added.config?.dimensions.tenant).toEqual([]);
  });

  it('asks for values for a fixed dimension', () => {
    expect(addDimension(config(), 'region', 'fixed', ' ').problem).toMatch(/values/);
  });

  it('refuses a name already in use', () => {
    expect(addDimension(config(), 'branch', 'open', '').problem).toMatch(/already/);
  });
});

describe('changing a type', () => {
  it('clears the values and colors of a dimension made open', () => {
    const fresh = config({
      dimensions: { environment: ['dev', 'prod'], region: ['us'] },
      dimension_types: { environment: 'fixed', region: 'fixed' },
      value_colors: { region: { us: 'blue' }, environment: { dev: 'blue' } },
    });
    const open = withDimensionType(fresh, 'region', 'open');
    expect(open.dimensions.region).toEqual([]);
    expect(open.dimension_types?.region).toBe('open');
    expect(open.value_colors).toEqual({ environment: { dev: 'blue' } });
  });
});

describe('removing a dimension', () => {
  it('drops its type and colors too', () => {
    const removed = withoutDimension(config({ value_colors: { environment: { dev: 'blue' } } }), 'environment');
    expect(removed.dimensions).toEqual({ branch: [] });
    expect(removed.dimension_types).toEqual({ branch: 'open' });
    expect(removed.value_colors).toEqual({});
  });
});

describe('what the API would refuse', () => {
  it('accepts an open dimension that applies only in dev', () => {
    const group = config({
      rules: [{ rule_type: 'applies', priority: 1, dimension: 'branch', when: { environment: ['dev'] } }],
    });
    expect(dimensionTypeProblem(group, undefined)).toBeUndefined();
  });

  it('refuses an open dimension with values', () => {
    expect(dimensionTypeProblem(config({ dimensions: { environment: ['dev'], branch: ['main'] } }), undefined)).toMatch(
      /"branch" is open/,
    );
  });

  it('refuses a rule naming an open dimension in its when or then', () => {
    const restrict = config({
      rules: [{ rule_type: 'restrict', priority: 1, when: { environment: ['dev'] }, then: { branch: ['main'] } }],
    });
    expect(dimensionTypeProblem(restrict, undefined)).toMatch(/Rule 1.*"branch" is open/);

    const applies = config({
      rules: [{ rule_type: 'applies', priority: 1, dimension: 'environment', when: { branch: ['*'] } }],
    });
    expect(dimensionTypeProblem(applies, undefined)).toMatch(/Rule 1.*"branch" is open/);
  });

  it('lets an existing fixed dimension become open, leaving the rest to the API', () => {
    const saved = config({ dimension_types: { environment: 'fixed', branch: 'fixed' }, dimensions: { environment: ['dev'], branch: ['main'] } });
    expect(dimensionTypeProblem(config(), saved)).toBeUndefined();
  });

  it('leaves rules naming a dimension being made open to the API, which lists them with everything else in the way', () => {
    const saved = config({ dimension_types: { environment: 'fixed', branch: 'fixed' }, dimensions: { environment: ['dev'], branch: ['main'] } });
    const opening = config({
      rules: [{ rule_type: 'forbid', priority: 1, when: { branch: ['main'] }, then: { environment: ['dev'] } }],
    });
    expect(dimensionTypeProblem(opening, saved)).toBeUndefined();
    // A dimension that was open already is still checked here.
    expect(dimensionTypeProblem(opening, config())).toMatch(/Rule 1.*"branch" is open/);
  });

  it('asks for values when an existing open dimension becomes fixed', () => {
    const fixed = config({ dimension_types: { environment: 'fixed', branch: 'fixed' } });
    expect(dimensionTypeProblem(fixed, config())).toMatch(/"branch" is being made fixed, so it needs its values/);
    expect(
      dimensionTypeProblem(config({ dimension_types: { environment: 'fixed', branch: 'fixed' }, dimensions: { environment: ['dev'], branch: ['main'] } }), config()),
    ).toBeUndefined();
  });
});

describe('the dimensions a rule condition can name', () => {
  it('leaves out open dimensions', () => {
    expect(conditionDimensions(config())).toEqual(['environment']);
  });
});

describe('rotating dimensions', () => {
  const slots = (overrides: Partial<DimensionConfig> = {}): DimensionConfig =>
    config({
      dimensions: { environment: ['dev', 'prod'], branch: [], slot: ['a', 'b'] },
      dimension_types: { environment: 'fixed', branch: 'open', slot: 'rotating' },
      rotation_modes: { slot: 'cycle' },
      ...overrides,
    });

  it('reads the type, and keeps the values when a dimension becomes rotating', () => {
    expect(dimensionTypeOf(slots(), 'slot')).toBe('rotating');
    const rotating = withDimensionType(slots({ dimension_types: { environment: 'fixed', branch: 'open', slot: 'fixed' } }), 'slot', 'rotating');
    expect(rotating.dimensions.slot).toEqual(['a', 'b']);
    expect(rotating.dimension_types?.slot).toBe('rotating');
  });

  it('drops the rotation mode when a dimension stops rotating, or goes', () => {
    expect(withDimensionType(slots(), 'slot', 'fixed').rotation_modes).toEqual({});
    expect(withoutDimension(slots(), 'slot').rotation_modes).toEqual({});
  });

  it('accepts one rotating dimension and refuses a second', () => {
    expect(dimensionTypeProblem(slots(), undefined)).toBeUndefined();
    const two = slots({ dimension_types: { environment: 'rotating', branch: 'open', slot: 'rotating' } });
    expect(dimensionTypeProblem(two, undefined)).toMatch(/at most one rotating dimension/);
  });

  it('asks for values when an open dimension becomes rotating', () => {
    const saved = config();
    const rotating = config({ dimension_types: { environment: 'fixed', branch: 'rotating' } });
    expect(dimensionTypeProblem(rotating, saved)).toMatch(/"branch" is being made rotating, so it needs its values/);
  });

  it('is offered by the type selector', () => {
    expect(DIMENSION_TYPES.map((t) => t.value)).toEqual(['fixed', 'rotating', 'open']);
  });

  it('is added with its values, like a fixed one', () => {
    expect(addDimension(config(), 'slot', 'rotating', 'a, b').config?.dimensions.slot).toEqual(['a', 'b']);
    expect(addDimension(config(), 'slot', 'rotating', '').problem).toMatch(/Give "slot" its values/);
  });
});

describe('rotation modes', () => {
  const slots = (overrides: Partial<DimensionConfig> = {}): DimensionConfig =>
    config({
      dimensions: { environment: ['dev', 'prod'], branch: [], slot: ['a', 'b'] },
      dimension_types: { environment: 'fixed', branch: 'open', slot: 'rotating' },
      ...overrides,
    });

  it('offers cycle and fill, cycle first', () => {
    expect(ROTATION_MODES.map((m) => m.value)).toEqual(['cycle', 'fill']);
  });

  it('reads cycle when none is set', () => {
    expect(rotationModeOf(slots(), 'slot')).toBe('cycle');
    expect(rotationModeOf(slots({ rotation_modes: { slot: 'fill' } }), 'slot')).toBe('fill');
  });

  it('sets the mode', () => {
    expect(withRotationMode(slots(), 'slot', 'fill').rotation_modes).toEqual({ slot: 'fill' });
    expect(withRotationMode(slots({ rotation_modes: { slot: 'fill' } }), 'slot', 'cycle').rotation_modes).toEqual({
      slot: 'cycle',
    });
  });
});

describe('a fill dimension made fixed', () => {
  it('loses its rotation mode, which only a rotating dimension may have', () => {
    const fill = config({
      dimensions: { environment: ['dev'], branch: [], slot: ['a', 'b'] },
      dimension_types: { environment: 'fixed', branch: 'open', slot: 'rotating' },
      rotation_modes: { slot: 'fill' },
    });
    expect(withDimensionType(fill, 'slot', 'fixed').rotation_modes).toEqual({});
  });
});

describe('new dimension rows', () => {
  const row = (parts: Partial<NewDimension>): NewDimension => ({ name: 'region', type: 'fixed', values: 'us, eu', ...parts });
  const problemOf = (rows: NewDimension[], index = 0) => withNewDimensions(config(), rows).problems[index];

  it('can be saved once they have a name and, unless open, values', () => {
    expect(problemOf([row({})])).toBeUndefined();
    expect(problemOf([row({ type: 'open', values: '' })])).toBeUndefined();
  });

  it('need a name', () => {
    expect(problemOf([row({ name: ' ' })])).toMatch(/name/);
  });

  it('need values unless open', () => {
    expect(problemOf([row({ values: ' , ' })])).toMatch(/values/);
  });

  it('need a name that can be a template variable', () => {
    expect(problemOf([row({ name: 'the-region' })])).toMatch(/the_region/);
  });

  it('cannot take a name the group or an earlier row already has', () => {
    expect(problemOf([row({ name: 'environment' })])).toMatch(/already/);
    const rows = [row({}), row({ values: 'ap' })];
    expect(problemOf(rows, 0)).toBeUndefined();
    expect(problemOf(rows, 1)).toMatch(/already/);
  });

  it('go into the group with their type and trimmed name', () => {
    const { config: saved, problems } = withNewDimensions(config(), [
      { name: ' region ', type: 'fixed', values: 'us, eu' },
      { name: 'tenant', type: 'open', values: '' },
    ]);
    expect(problems).toEqual([undefined, undefined]);
    expect(saved.dimensions).toEqual({ environment: ['dev', 'prod'], branch: [], region: ['us', 'eu'], tenant: [] });
    expect(saved.dimension_types).toMatchObject({ region: 'fixed', tenant: 'open' });
  });

  it('leave an unfinished row out, while the finished ones can already be named by rules', () => {
    const { config: saved, problems } = withNewDimensions(config(), [
      { name: 'region', type: 'fixed', values: '' },
      { name: 'tier', type: 'fixed', values: 'gold' },
    ]);
    expect(problems[0]).toMatch(/values/);
    expect(problems[1]).toBeUndefined();
    expect(Object.keys(saved.dimensions)).toEqual(['environment', 'branch', 'tier']);
  });
});

describe("a fixed or rotating dimension's values", () => {
  it('are DNS labels, like an open value', () => {
    expect(dimensionValuesProblem('region', ['eu-west-1', 'us-east'])).toBeUndefined();
    expect(dimensionValuesProblem('tier', ['dunk', 'My Value', 'x_y'])).toBe(
      `"tier" lists "My Value" and "x_y": a value is ${DIMENSION_VALUE_FORMAT}.`,
    );
  });

  it('are listed once', () => {
    expect(dimensionValuesProblem('tier', ['dunk', 'dunk', 'dink', 'dink'])).toBe(
      '"tier" lists "dink" and "dunk" more than once; list each value once.',
    );
  });

  it('cannot be empty, as between two commas', () => {
    expect(dimensionValuesProblem('tier', ['dunk', ''])).toMatch(/an empty value/);
  });

  it('flag a new dimension row, whose typed values are trimmed around the commas', () => {
    const problems = withNewDimensions(config(), [
      { name: 'tier', type: 'fixed', values: 'dunk, dunk , dink' },
      { name: 'size', type: 'fixed', values: 'Big, small' },
    ]).problems;
    expect(problems[0]).toMatch(/"dunk" more than once/);
    expect(problems[1]).toMatch(/"Big"/);
  });

  it('block saving an existing dimension', () => {
    expect(dimensionTypeProblem(config({ dimensions: { environment: ['dev', 'dev'], branch: [] } }), undefined)).toMatch(
      /"environment" lists "dev" more than once/,
    );
  });
});
