import type {
  EffectiveSecretResponseModel,
  SecretEntryUseResponseModel,
  SecretReferencedByResponseModel,
} from '../generated/src/models';
import { SCOPE_LABELS, type Scope } from '../lib/secrets';

/** One name an application can reference as `secrets.NAME`, as the Effective Secrets page lists it. */
export type EffectiveSecret = {
  name: string;
  /** The scope the name resolves from, in words: “application group”. */
  scope: string;
  backend: string;
  /** The wider secrets of the same name it hides, narrowest first: “organization (database)”. */
  shadows: string[];
  /** The application's target variable entries naming it: “db_creds (environment: prod)”. */
  targetVariableEntries: string[];
  /** Where the step sequence references it directly, as `{{ secrets.NAME }}`. */
  references: string[];
  /** Whether the application uses it at all, either way. */
  used: boolean;
};

/** One application a secret is used by, split by how it uses it. */
export type ApplicationUse = {
  id: string;
  application: string;
  group: string;
  targetVariableEntries: string[];
  references: string[];
};

export type WhereUsed = {
  /** A sentence saying how many applications use the secret. */
  summary: string;
  /** Sorted by application name. */
  applications: ApplicationUse[];
};

const scopeLabel = (scope: string): string => SCOPE_LABELS[scope as Scope] ?? scope;

/**
 * A secret entry as prose: its target variable and the dimension values it
 * applies to, “db_creds (environment: prod; region: eu, us)”, or “(default)”
 * for an entry naming no dimensions.
 */
export function secretEntryLabel(entry: SecretEntryUseResponseModel): string {
  const dimensions = Object.entries(entry.dimensions ?? {})
    .filter(([, values]) => values && values.length > 0)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([dimension, values]) => `${dimension}: ${(values ?? []).join(', ')}`);
  return `${entry.target_variable} (${dimensions.length > 0 ? dimensions.join('; ') : 'default'})`;
}

/** The Effective Secrets page's rows, in the order the API gives them (by name). */
export function effectiveSecrets(rows: EffectiveSecretResponseModel[]): EffectiveSecret[] {
  return rows.map((row) => {
    const targetVariableEntries = (row.target_variable_entries ?? []).map(secretEntryLabel);
    const references = row.paths ?? [];
    return {
      name: row.name,
      scope: scopeLabel(row.scope),
      backend: row.backend,
      shadows: (row.shadows ?? []).map((shadowed) => `${scopeLabel(shadowed.scope)} (${shadowed.backend})`),
      targetVariableEntries,
      references,
      used: targetVariableEntries.length > 0 || references.length > 0,
    };
  });
}

/** A secret's “where used”, for the secret's page and its delete confirmation. */
export function whereUsed(rows: SecretReferencedByResponseModel[]): WhereUsed {
  const applications = rows
    .map(
      (row): ApplicationUse => ({
        id: row.application_id,
        application: row.application_name,
        group: row.application_group_name,
        targetVariableEntries: (row.target_variable_entries ?? []).map(secretEntryLabel),
        references: row.paths ?? [],
      }),
    )
    .sort((a, b) => a.application.localeCompare(b.application));

  const summary =
    applications.length === 0
      ? 'No application uses this secret'
      : applications.length === 1
        ? 'One application uses this secret'
        : `${applications.length} applications use this secret`;
  return { summary, applications };
}
