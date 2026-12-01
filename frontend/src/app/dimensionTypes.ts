import type { DimensionConfig } from '../generated/src/models';
import { variableNameProblem } from './variableNames';

/**
 * Dimension types, as the dimension group editor authors them.
 *
 * A fixed dimension declares its values. An open one declares none: a deploy
 * names any value, and it becomes an open value of that application (see
 * "Dimension Type" and "Open Dimension" in the backend glossary). Nothing may
 * name a specific open value, so no rule condition can be on an open
 * dimension; an applies rule can still be about one.
 *
 * The problems mirror what the API refuses on save, so the editor can say so
 * before a round trip.
 */

export type DimensionType = 'fixed' | 'rotating' | 'open';

export const DIMENSION_TYPES: { value: DimensionType; label: string }[] = [
  { value: 'fixed', label: 'Fixed' },
  { value: 'rotating', label: 'Rotating' },
  { value: 'open', label: 'Open' },
];

/**
 * How a rotating dimension picks a value when a deploy leaves it out (see
 * "Rotation Mode" in the backend glossary): cycle, the default, takes the
 * value after the last one to succeed; fill takes the first value not already
 * running the version.
 */
export const ROTATION_MODES = [
  { value: 'cycle', label: 'Cycle' },
  { value: 'fill', label: 'Fill' },
] as const;

export type RotationMode = (typeof ROTATION_MODES)[number]['value'];

/** A rotating dimension's mode. One with none recorded, or one this page does not know, is cycle. */
export function rotationModeOf(config: DimensionConfig, dimension: string): RotationMode {
  const mode = config.rotation_modes?.[dimension];
  return ROTATION_MODES.find((m) => m.value === mode)?.value ?? 'cycle';
}

/** The config with a rotating dimension given a mode. */
export function withRotationMode(config: DimensionConfig, dimension: string, mode: RotationMode): DimensionConfig {
  return { ...config, rotation_modes: { ...(config.rotation_modes ?? {}), [dimension]: mode } };
}

/** What every dimension value must look like, as the API words it: a DNS label. */
export const DIMENSION_VALUE_FORMAT =
  "lowercase letters, digits and '-', starting with a letter, ending with a letter or digit, at most 63 characters";

const DNS_LABEL = /^[a-z]([-a-z0-9]*[a-z0-9])?$/;
const MAX_DNS_LABEL_LENGTH = 63;

/** Whether a value is in the form every dimension value takes, fixed, rotating or open. */
export function isDimensionValue(value: string): boolean {
  return value.length <= MAX_DNS_LABEL_LENGTH && DNS_LABEL.test(value);
}

/** The values quoted and joined for a sentence: "a", "b" and "c". */
function quotedList(values: string[]): string {
  const quoted = [...values].sort().map((value) => `"${value}"`);
  return quoted.length < 2 ? quoted.join('') : `${quoted.slice(0, -1).join(', ')} and ${quoted[quoted.length - 1]}`;
}

/**
 * Why a fixed or rotating dimension's values would be refused on save, or
 * undefined when they would not: each must be a DNS label, as an open value
 * is, and listed once.
 */
export function dimensionValuesProblem(dimension: string, values: string[]): string | undefined {
  if (values.some((value) => value === '')) {
    return `"${dimension}" lists an empty value; remove the extra comma.`;
  }
  const invalid = values.filter((value) => !isDimensionValue(value));
  if (invalid.length > 0) {
    return `"${dimension}" lists ${quotedList(invalid)}: a value is ${DIMENSION_VALUE_FORMAT}.`;
  }
  const repeated = [...new Set(values.filter((value, index) => values.indexOf(value) !== index))];
  if (repeated.length > 0) {
    return `"${dimension}" lists ${quotedList(repeated)} more than once; list each value once.`;
  }
  return undefined;
}

/** A dimension's type. One with none recorded, as in an older group, is fixed. */
export function dimensionTypeOf(config: DimensionConfig, dimension: string): DimensionType {
  const type = config.dimension_types?.[dimension];
  return type === 'open' || type === 'rotating' ? type : 'fixed';
}

/**
 * The config with a dimension given a type. An open dimension has no values
 * and no value colors, so both are cleared.
 */
export function withDimensionType(config: DimensionConfig, dimension: string, type: DimensionType): DimensionConfig {
  const next: DimensionConfig = {
    ...config,
    dimension_types: { ...(config.dimension_types ?? {}), [dimension]: type },
  };
  // Only a rotating dimension has a rotation mode; the API refuses one on
  // any other, and fills in cycle for a rotating dimension that has none.
  if (type !== 'rotating' && config.rotation_modes && dimension in config.rotation_modes) {
    const { [dimension]: _mode, ...modes } = config.rotation_modes;
    next.rotation_modes = modes;
  }
  if (type === 'open') {
    next.dimensions = { ...config.dimensions, [dimension]: [] };
    if (config.value_colors && dimension in config.value_colors) {
      const { [dimension]: _dropped, ...colors } = config.value_colors;
      next.value_colors = colors;
    }
  }
  return next;
}

/** The config without a dimension, its type or its colors. */
export function withoutDimension(config: DimensionConfig, dimension: string): DimensionConfig {
  const { [dimension]: _values, ...dimensions } = config.dimensions;
  const { [dimension]: _type, ...types } = config.dimension_types ?? {};
  const { [dimension]: _colors, ...colors } = config.value_colors ?? {};
  const { [dimension]: _mode, ...modes } = config.rotation_modes ?? {};
  return { ...config, dimensions, dimension_types: types, value_colors: colors, rotation_modes: modes };
}

/**
 * The config with a new dimension added, or why it cannot be. A fixed
 * dimension takes the comma-separated values typed for it; an open one takes
 * none, whatever was typed.
 */
export function addDimension(
  config: DimensionConfig,
  name: string,
  type: DimensionType,
  valuesText: string,
): { config?: DimensionConfig; problem?: string } {
  if (name in config.dimensions) return { problem: `A dimension called "${name}" already exists.` };
  const values =
    type === 'open'
      ? []
      : valuesText
          .split(',')
          .map((value) => value.trim())
          .filter(Boolean);
  if (type !== 'open' && values.length === 0) {
    return { problem: `Give "${name}" its values, or make it open.` };
  }
  const valuesProblem = type === 'open' ? undefined : dimensionValuesProblem(name, values);
  if (valuesProblem) return { problem: valuesProblem };
  return {
    config: withDimensionType({ ...config, dimensions: { ...config.dimensions, [name]: values } }, name, type),
  };
}

/**
 * A dimension added in the editor but not saved yet: its name is still
 * editable, and its values are typed as a comma-separated list.
 */
export interface NewDimension {
  name: string;
  type: DimensionType;
  values: string;
}

/**
 * The config with every finished new dimension row added, and why each row
 * that is not finished cannot be yet (undefined for one that is). Rows before
 * a row count as added, so a second row repeating a name is the one flagged.
 * The group saves only once every row is finished; until then, rules can
 * already name the finished ones.
 */
export function withNewDimensions(
  config: DimensionConfig,
  rows: NewDimension[],
): { config: DimensionConfig; problems: (string | undefined)[] } {
  let next = config;
  const problems = rows.map((row) => {
    const name = row.name.trim();
    if (!name) return 'Give the new dimension a name, or remove it.';
    const nameProblem = variableNameProblem('dimension', name);
    if (nameProblem) return nameProblem;
    const added = addDimension(next, name, row.type, row.values);
    if (!added.config) return added.problem;
    next = added.config;
    return undefined;
  });
  return { config: next, problems };
}

/** The dimensions a rule's when or then may name: every one but the open ones. */
export function conditionDimensions(config: DimensionConfig): string[] {
  return Object.keys(config.dimensions).filter((dimension) => dimensionTypeOf(config, dimension) !== 'open');
}

/**
 * Why the dimension types would be refused on save, or undefined when they
 * would not. saved is the group as it was loaded, when editing one.
 */
export function dimensionTypeProblem(config: DimensionConfig, saved: DimensionConfig | undefined): string | undefined {
  for (const [dimension, values] of Object.entries(config.dimensions)) {
    if (dimensionTypeOf(config, dimension) === 'open' && (values ?? []).length > 0) {
      return `"${dimension}" is open, so it declares no values; they come from deploys.`;
    }
    const valuesProblem = dimensionTypeOf(config, dimension) === 'open' ? undefined : dimensionValuesProblem(dimension, values ?? []);
    if (valuesProblem) return valuesProblem;
    // An existing dimension may change type; what stands in the way, such as
    // a target variable naming a value, only the API can see, and it lists it.
    // Making one fixed needs its values, which the editor can say up front.
    if (
      saved &&
      dimension in saved.dimensions &&
      dimensionTypeOf(saved, dimension) === 'open' &&
      dimensionTypeOf(config, dimension) !== 'open' &&
      (values ?? []).length === 0
    ) {
      return `"${dimension}" is being made ${dimensionTypeOf(config, dimension)}, so it needs its values listed.`;
    }
  }

  const rotating = Object.keys(config.dimensions).filter((d) => dimensionTypeOf(config, d) === 'rotating');
  if (rotating.length > 1) {
    return `A group has at most one rotating dimension, not ${rotating.map((d) => `"${d}"`).join(', ')}.`;
  }

  // A dimension being made open is left to the API, which lists every rule,
  // target variable and deployment requirement naming its values at once,
  // rather than stopping here at the first rule.
  const beingOpened = (dimension: string) =>
    !!saved && dimension in saved.dimensions && dimensionTypeOf(saved, dimension) !== 'open';
  for (const [index, rule] of (config.rules ?? []).entries()) {
    const named = [...Object.keys(rule.when ?? {}), ...Object.keys(rule.then ?? {})];
    const open = named.find(
      (dimension) =>
        dimension in config.dimensions && dimensionTypeOf(config, dimension) === 'open' && !beingOpened(dimension),
    );
    if (open) {
      return `Rule ${index + 1}: "${open}" is open, so no rule can name its values. Leave it out to match every value.`;
    }
  }
  return undefined;
}
