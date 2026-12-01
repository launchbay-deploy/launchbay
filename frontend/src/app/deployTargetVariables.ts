import type { TargetVariableValueResponseModel } from '../generated/src/models';

/** One target variable a deploy ran with, as its detail page lists it. */
export type DeployTargetVariable =
  | {
      name: string;
      kind: 'value';
      value: string;
      /**
       * Whether the value is the empty string. An empty value is still a value,
       * unlike a target variable with no value for the deploy target, which the
       * deploy does not carry at all.
       */
      empty: boolean;
    }
  | {
      /** A secret-valued target variable: the secret it was pinned to, never a value. */
      name: string;
      kind: 'secret';
      secret: string;
      /** Where the secret was found, in words: “application group”. */
      scope: string;
      backend: string;
      /** The secret as the page shows it: “DB_CREDS_2 (organization, database)”. */
      shown: string;
    };

/**
 * The target variables a deploy was created with, sorted by name. Empty for a
 * deploy made before target variables existed or for an application without
 * any, so the page can show nothing at all.
 */
export function deployTargetVariables(
  values: Record<string, TargetVariableValueResponseModel> | undefined,
): DeployTargetVariable[] {
  return Object.entries(values ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, given]): DeployTargetVariable => {
      if (given.secret) {
        const scope = given.secret.scope.replace(/_/g, ' ');
        return {
          name,
          kind: 'secret',
          secret: given.secret.name,
          scope,
          backend: given.secret.backend,
          shown: `${given.secret.name} (${scope}, ${given.secret.backend})`,
        };
      }
      const value = given.value ?? '';
      return { name, kind: 'value', value, empty: value === '' };
    });
}
