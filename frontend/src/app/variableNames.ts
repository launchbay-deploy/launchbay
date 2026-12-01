/**
 * Dimension names and top-level version metadata keys become template
 * variables when a version is deployed (target.<dimension> and
 * version.metadata.<key>), and a variable name can only be
 * letters, digits and underscores. The API refuses anything else when it is
 * saved; this is the same rule, so a form can say so before anything is sent.
 * Values are not held to it: a dash in a value is fine.
 */

const VARIABLE_NAME = /^[a-zA-Z0-9_]+$/;

type Kind = 'dimension' | 'metadata key';

const SUBJECT: Record<Kind, string> = {
  dimension: 'Dimension names',
  'metadata key': 'Metadata keys',
};

/** The names that break the rule, sorted. */
export function invalidVariableNames(names: string[]): string[] {
  return names.filter((name) => !VARIABLE_NAME.test(name)).sort();
}

/** The name with every character the rule does not allow made an underscore. */
export function suggestedVariableName(name: string): string {
  return name.replace(/[^a-zA-Z0-9_]/g, '_');
}

/**
 * What to tell someone about a name, or several, that breaks the rule, with
 * the name to use instead. Null when there is nothing wrong, including for a
 * name not typed yet.
 */
export function variableNameProblem(kind: Kind, names: string | string[]): string | null {
  const invalid = invalidVariableNames((Array.isArray(names) ? names : [names]).filter((name) => name !== ''));
  if (invalid.length === 0) return null;

  const rule = `${SUBJECT[kind]} can only use letters, digits and underscores, because each one becomes a template variable.`;
  if (!Array.isArray(names)) {
    return `${rule} Try “${suggestedVariableName(names)}”.`;
  }
  const renames = invalid.map((name) => `“${name}” to “${suggestedVariableName(name)}”`);
  return `${rule} Rename ${renames.join(' and ')}.`;
}
