import type { DeploymentRequirement, DeploymentRequirements, DeploymentRule, DeploymentRequirementTypeEnum, DimensionConfig, VersionRequirements } from '../generated/src/models';
import { conditionDimensions } from './dimensionTypes';
import type { LocatedProblem } from '../api/responseStatus';

const ruleLocation = /^body\.deployment_requirements\.rules\[(\d+)\]/;

/**
 * Sorts the problems an application save was refused with by the deployment
 * rule each one is about, so the settings editor can show them on that rule.
 * Those about no deployment rule, such as the version type, are `other`.
 */
export function problemsByRule(problems: LocatedProblem[]): { byRule: Map<number, string[]>; other: string[] } {
  const byRule = new Map<number, string[]>();
  const other: string[] = [];
  for (const problem of problems) {
    const match = ruleLocation.exec(problem.location);
    if (!match) {
      other.push(problem.message);
      continue;
    }
    const index = Number(match[1]);
    byRule.set(index, [...(byRule.get(index) ?? []), problem.message]);
  }
  return { byRule, other };
}

/** A deployment rule's match: the values it applies to, by dimension. */
export type Match = DeploymentRule['match']['dimensions'];

/** A deployment rule's match naming one more dimension, with no values picked yet. */
export function withMatchDimension(match: Match, dimension: string): Match {
  return { ...match, [dimension]: [] };
}

/** A deployment rule's match without a dimension and its values. */
export function withoutMatchDimension(match: Match, dimension: string): Match {
  const { [dimension]: _values, ...rest } = match;
  return rest;
}

/** A deployment rule's match with one more value picked for a dimension. */
export function withMatchValue(match: Match, dimension: string, value: string): Match {
  const values = match[dimension] ?? [];
  return values.includes(value) ? match : { ...match, [dimension]: [...values, value] };
}

/**
 * A deployment rule's match with a value taken back. The dimension stays even with none
 * left, so it shows as incomplete instead of disappearing from under the cursor.
 */
export function withoutMatchValue(match: Match, dimension: string, value: string): Match {
  return { ...match, [dimension]: (match[dimension] ?? []).filter((v) => v !== value) };
}

/**
 * The dimensions of the application's group a deployment rule's match can add: those it
 * does not name yet, and none that is open, since nothing may name an open
 * dimension's values.
 */
export function matchableDimensions(groupConfig: DimensionConfig, match: Match): string[] {
  return conditionDimensions(groupConfig).filter((dimension) => !(dimension in match));
}

/**
 * Each dimension a deployment rule names without a value picked, as the
 * reason the settings cannot be saved yet: such a rule matches no deploy
 * target. Rules are named the way the API names them in its refusals.
 */
export function unfinishedMatches(requirements: DeploymentRequirements | null | undefined): string[] {
  return (requirements?.rules ?? []).flatMap((rule, index) => {
    const label = rule.name ? `'${rule.name}'` : `${index + 1}`;
    return Object.entries(rule.match.dimensions)
      .filter(([, values]) => (values ?? []).length === 0)
      .map(([dimension]) => `Deployment rule ${label}: pick a value for ${dimension}, or remove it`);
  });
}

/** What trying a version against a version pattern found, as the editor shows it. */
export function describePatternTry(
  version: string,
  result: { valid: boolean; matches: boolean; problem?: string },
): { ok: boolean; text: string } {
  if (!result.valid) return { ok: false, text: result.problem ?? 'the pattern cannot be used' };
  if (result.matches) return { ok: true, text: `${version} matches` };
  return { ok: false, text: `${version} does not match, so this rule would refuse it` };
}

/**
 * Every requirement type the editor offers: what it is called, and what a
 * fresh one holds for someone to fill in. One list, so the type picker and
 * the defaults cannot disagree.
 */
export const requirementTypes: {
  type: DeploymentRequirementTypeEnum;
  label: string;
  create: () => DeploymentRequirement;
}[] = [
  {
    type: 'semver_release_only',
    label: 'Release versions only (semver)',
    create: () => ({ type: 'semver_release_only' }),
  },
  {
    type: 'version_pattern',
    label: 'Version pattern',
    create: () => ({ type: 'version_pattern', config: { pattern: '' } }),
  },
  {
    type: 'no_downgrade',
    label: 'No downgrades',
    create: () => ({ type: 'no_downgrade' }),
  },
];

/** A fresh requirement of the given type, with whatever config the type needs to be filled in. */
export function newRequirement(type: DeploymentRequirementTypeEnum): DeploymentRequirement {
  return requirementTypes.find((t) => t.type === type)?.create() ?? { type };
}

/** A version pattern requirement's pattern, or '' when it has none. */
export function patternOf(requirement: DeploymentRequirement): string {
  const pattern = (requirement.config as Record<string, unknown> | undefined)?.pattern;
  return typeof pattern === 'string' ? pattern : '';
}

/** A no_downgrade requirement's compatibility key, or '' when it has none. */
export function compatibilityKeyOf(requirement: DeploymentRequirement): string {
  const key = (requirement.config as Record<string, unknown> | undefined)?.compatibility_key;
  return typeof key === 'string' ? key : '';
}

/**
 * The change giving a no_downgrade requirement a compatibility key. A blank
 * key drops the config, since the API refuses an empty one: no key at all
 * refuses every downgrade.
 */
export function withCompatibilityKey(key: string): Pick<DeploymentRequirement, 'config'> {
  return key.trim() === '' ? { config: undefined } : { config: { compatibility_key: key } };
}

/**
 * Why a compatibility key ought to be a required version metadata key, or
 * undefined when it is one (or there is no key). Saving is allowed either
 * way; a version without the key just cannot be downgraded to or from.
 */
export function compatibilityKeyHint(key: string, versionRequirements: VersionRequirements | null | undefined): string | undefined {
  if (key.trim() === '') return undefined;
  const required = (versionRequirements?.version_metadata_requirements ?? []).some((r) => r.key === key && !r.optional);
  if (required) return undefined;
  return `Versions are not required to have ${key}, and a downgrade to or from a version without it is refused. Require it under the application's version metadata requirements.`;
}
