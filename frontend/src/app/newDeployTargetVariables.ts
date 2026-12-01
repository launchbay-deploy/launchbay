import type { TargetVariablesPreviewCell, TargetVariablesPreviewResponseModel } from '../generated/src/models';
import { joinWithAnd, secretSource, secretText, unpinnableSource, unpinnableText } from './targetVariablesPreview';

/**
 * What the new-deploy dialog shows about target variables for one chosen
 * deploy target: every target variable's value for it, and which of them will
 * make the deploy refused. The API resolves the application's saved target
 * variables for every valid combination (the Variables tab's preview, fed the
 * saved document), the same way a deploy does, so nothing is resolved here:
 * this only picks the target's row and says what each cell means for a
 * deploy. The deploy's own refusal stays the source of truth.
 *
 * A secret-valued target variable shows the secret it would be pinned to and
 * the scope it comes from, never a value.
 *
 * A deploy is refused for a conflicting tie or a secret that cannot be pinned
 * whether or not a step reads the variable, for a variable a step reads that
 * has no value, and for a name a step reads that is not a target variable at
 * all. A variable with no value that no step reads refuses nothing, so it is
 * only muted.
 */

export type NewDeployVariableSeverity = 'value' | 'secret' | 'empty' | 'unread' | 'refused';

export interface NewDeployVariableCell {
  name: string;
  text: string;
  severity: NewDeployVariableSeverity;
  /** Says where the value came from, or why it is flagged. */
  title: string;
}

export type NewDeployTargetVariables =
  /** No target variables, and no step reads one: nothing to show. */
  | { kind: 'none' }
  /** The values cannot be given for this target; the deploy will say. */
  | { kind: 'unavailable'; reason: string }
  | {
      kind: 'resolved';
      /** The declared variables in the document's order, then any undeclared name a step reads. */
      cells: NewDeployVariableCell[];
      /** Why the deploy will be refused, one per flagged variable, naming it. Empty when it will not. */
      refusals: string[];
    };

export function newDeployTargetVariables(
  preview: TargetVariablesPreviewResponseModel,
  target: Record<string, string>,
): NewDeployTargetVariables {
  const variables = preview.variables ?? [];
  const undeclared = preview.undeclared_reads ?? [];
  if (variables.length === 0 && undeclared.length === 0) return { kind: 'none' };

  const rows = preview.rows ?? [];
  const problems = preview.problems ?? [];
  if (rows.length === 0 && problems.length > 0) {
    return { kind: 'unavailable', reason: `the saved target variables have problems: ${problems.join('; ')}` };
  }

  const dimensions = preview.dimensions ?? [];
  const row = rows.find((candidate) =>
    dimensions.every((dimension, i) => (candidate.dimensions ?? [])[i] === target[dimension]),
  );
  if (!row) return { kind: 'unavailable', reason: 'this deploy target is not a valid combination' };

  const read = preview.read_by_steps ?? [];
  const cells: NewDeployVariableCell[] = [];
  const refusals: string[] = [];
  variables.forEach((name, i) => {
    const { cell, refusal } = describeCell(name, (row.cells ?? [])[i] ?? {}, read[i] ?? false);
    cells.push(cell);
    if (refusal) refusals.push(refusal);
  });
  for (const name of undeclared) {
    cells.push({
      name,
      text: 'not declared',
      severity: 'refused',
      title: `${name}: a step reads it, but it is not a target variable of this application; the deploy will be refused`,
    });
    refusals.push(`a step reads ${name}, which is not a target variable of this application`);
  }
  return { kind: 'resolved', cells, refusals };
}

function describeCell(
  name: string,
  cell: TargetVariablesPreviewCell,
  read: boolean,
): { cell: NewDeployVariableCell; refusal?: string } {
  if (cell.tied_entries && cell.tied_entries.length > 0) {
    const entries = `entries ${joinWithAnd(cell.tied_entries.map(String))}`;
    return {
      cell: {
        name,
        text: `${entries} tie`,
        severity: 'refused',
        title: `${name}: ${entries} tie here with different values; the deploy will be refused`,
      },
      refusal: `${name}: ${entries} tie with different values on this deploy target`,
    };
  }
  if (cell.secret) {
    return {
      cell: {
        name,
        text: `→ ${secretText(cell.secret)}`,
        severity: 'secret',
        title: `${name}: ${secretSource(cell.secret)}, by entry ${cell.entry}`,
      },
    };
  }
  if (cell.unpinnable_secret) {
    // Every secret-valued target variable with an entry for the target is
    // pinned, read or not, so one that cannot be refuses the deploy.
    return {
      cell: {
        name,
        text: `→ ${unpinnableText(cell.unpinnable_secret)}`,
        severity: 'refused',
        title: `${name}: ${unpinnableSource(cell.entry, cell.unpinnable_secret, 'to this deploy target')}; the deploy will be refused`,
      },
      refusal: `${name}: secret ${cell.unpinnable_secret} cannot be pinned for this deploy target`,
    };
  }
  if (cell.value === undefined || cell.value === null) {
    if (read) {
      return {
        cell: {
          name,
          text: 'no value',
          severity: 'refused',
          title: `${name}: no entry applies to this deploy target and a step reads it; the deploy will be refused`,
        },
        refusal: `${name} has no value for this deploy target, and a step reads it`,
      };
    }
    return {
      cell: {
        name,
        text: 'no value for this target',
        severity: 'unread',
        title: `${name}: no entry applies to this deploy target; no step reads it, so the deploy is not refused`,
      },
    };
  }
  if (cell.value === '') {
    return {
      cell: { name, text: '(empty string)', severity: 'empty', title: `${name}: the empty string, from entry ${cell.entry}` },
    };
  }
  return { cell: { name, text: cell.value, severity: 'value', title: `${name}: from entry ${cell.entry}` } };
}
