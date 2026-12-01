import type { DimensionRule, DimensionRuleRuleTypeEnum } from '../generated/src/models';

/**
 * Applies rules, as the dimension group editor authors them.
 *
 * An applies rule says one dimension applies only to the deploy targets its
 * "when" matches; elsewhere a target has no value on it (see "Applies" in the
 * backend glossary). It has a dimension and no "then", where restrict and
 * forbid rules have a "then" and no dimension, so changing a rule's type
 * reshapes it rather than only relabelling it.
 *
 * The problems mirror what the API refuses on save, so the editor can say so
 * beside the rule instead of after a round trip.
 */

export function changeRuleType(rule: DimensionRule, type: DimensionRuleRuleTypeEnum): DimensionRule {
  const { then, dimension, ...rest } = rule;
  if (type === 'applies') return { ...rest, rule_type: type, dimension: dimension ?? '' };
  return { ...rest, rule_type: type, then: then ?? {} };
}

/** Why an applies rule would be refused, or undefined when it would not. */
export function appliesRuleProblem(
  rule: DimensionRule,
  dimensions: Record<string, unknown>,
): string | undefined {
  if (rule.rule_type !== 'applies') return undefined;

  if (!rule.dimension) return 'Choose which dimension this rule is about.';
  if (!(rule.dimension in dimensions)) return `Dimension "${rule.dimension}" does not exist.`;

  const conditions = Object.entries(rule.when ?? {}).filter(([, values]) => (values ?? []).length > 0);
  if (conditions.length === 0) return `Say where "${rule.dimension}" applies: add a condition.`;

  for (const [dimension] of conditions) {
    if (dimension === rule.dimension) return `"${rule.dimension}" cannot depend on itself.`;
    if (!(dimension in dimensions)) return `The condition on "${dimension}" names a dimension that does not exist.`;
  }
  return undefined;
}

/**
 * The dimensions an applies rule could be about: any not already in its
 * condition, since a dimension cannot decide whether it applies itself.
 */
export function dimensionsAnAppliesRuleCanBeAbout(rule: DimensionRule, dimensions: string[]): string[] {
  return dimensions.filter((dimension) => !(dimension in (rule.when ?? {})));
}
