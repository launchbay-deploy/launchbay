import type {
  TargetVariableSecretResponseModel,
  TargetVariablesPreviewCell,
  TargetVariablesPreviewResponseModel,
} from '../generated/src/models';

/**
 * The Variables tab's table of what the document being edited gives every
 * valid combination of the application's dimension group. The API resolves
 * it, the same way a deploy does, so nothing is resolved here: this only
 * shapes its answer for display.
 */

export type PreviewCell =
  | { kind: 'value'; text: string; title: string }
  /** A secret-valued target variable's secret, by name and scope; never a value. */
  | { kind: 'secret'; text: string; title: string }
  /** A secret entry whose secret no scope the application sees gives here, so it cannot be pinned. */
  | { kind: 'unpinnable'; text: string; title: string }
  | { kind: 'none'; text: string; title: string }
  | { kind: 'tie'; text: string; title: string };

export interface PreviewRow {
  /** The combination's value for each dimension, in the table's dimension order. */
  dimensions: string[];
  /** One per variable, in the table's variable order. */
  cells: PreviewCell[];
}

export interface PreviewTable {
  /** What would stop the document from being saved. */
  problems: string[];
  dimensions: string[];
  variables: string[];
  /** Empty when the document has problems of its own other than ties and secrets no scope holds. */
  rows: PreviewRow[];
}

export function previewTable(response: TargetVariablesPreviewResponseModel): PreviewTable {
  const variables = response.variables ?? [];
  return {
    problems: response.problems ?? [],
    dimensions: response.dimensions ?? [],
    variables,
    rows: (response.rows ?? []).map((row) => ({
      dimensions: row.dimensions ?? [],
      cells: (row.cells ?? []).map((cell, i) => previewCell(variables[i] ?? '', cell)),
    })),
  };
}

function previewCell(variable: string, cell: TargetVariablesPreviewCell): PreviewCell {
  if (cell.tied_entries && cell.tied_entries.length > 0) {
    const entries = `entries ${joinWithAnd(cell.tied_entries.map(String))}`;
    return {
      kind: 'tie',
      text: `${entries} tie`,
      title: `${variable}: ${entries} tie here with different values; saving is refused`,
    };
  }
  if (cell.secret) {
    return { kind: 'secret', text: secretText(cell.secret), title: `${variable}: ${secretSource(cell.secret)}, by entry ${cell.entry}` };
  }
  if (cell.unpinnable_secret) {
    return {
      kind: 'unpinnable',
      text: unpinnableText(cell.unpinnable_secret),
      title: `${variable}: ${unpinnableSource(cell.entry, cell.unpinnable_secret, 'here')}; a deploy here is refused`,
    };
  }
  if (cell.value === undefined || cell.value === null) {
    return {
      kind: 'none',
      text: 'no value',
      title: `${variable}: no entry applies here, so a deploy whose steps read it is refused`,
    };
  }
  return { kind: 'value', text: cell.value, title: `${variable}: from entry ${cell.entry}` };
}

/** A secret as previews show it: “DB_CREDS_2 (application group)”. */
export function secretText(secret: TargetVariableSecretResponseModel): string {
  return `${secret.name} (${scopeWords(secret.scope)})`;
}

/** Where a secret comes from, in words: “secret DB_CREDS_2 from the organization scope, backend database”. */
export function secretSource(secret: TargetVariableSecretResponseModel): string {
  return `secret ${secret.name} from the ${scopeWords(secret.scope)} scope, backend ${secret.backend}`;
}

/** A secret entry's secret that cannot be pinned: “DB_CERDS_2 (cannot be pinned)”. */
export function unpinnableText(name: string): string {
  return `${name} (cannot be pinned)`;
}

/** Why a secret entry's secret cannot be pinned, for a place: “here”, “to this deploy target”. */
export function unpinnableSource(entry: number | null | undefined, name: string, place: string): string {
  return `entry ${entry} names secret ${name}, but no scope this application sees holds one that applies ${place}`;
}

function scopeWords(scope: string): string {
  return scope.replace(/_/g, ' ');
}

/** "1", "1 and 2", "1, 2 and 4", the way the API names entries. */
export function joinWithAnd(items: string[]): string {
  if (items.length <= 1) return items.join('');
  return `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`;
}
