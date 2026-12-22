import type { ReassignDimensionGroupPreviewResponseModel, ReassignStrandedTargetVariable } from '../generated/src/models';

/**
 * How the reassign dialog talks about a preview. Reassigning only changes which
 * dimension group the application points at, so everything listed here stays
 * where it is; the dialog warns, and only a deploy that has not finished stops
 * it. A step sequence read it strands refuses deploys until it is changed.
 */

/** A deploy target as one line: `env=prod · provider=azure`, keys in order. */
export function formatTarget(target: Record<string, string>): string {
  return Object.keys(target)
    .sort()
    .map((key) => `${key}=${target[key]}`)
    .join(' · ');
}

/** Whether reassigning would strand nothing at all. */
export function strandsNothing(preview: ReassignDimensionGroupPreviewResponseModel): boolean {
  return (
    preview.invalid_deploy_count === 0 &&
    (preview.invalid_live_versions?.length ?? 0) === 0 &&
    (preview.deployment_rules?.length ?? 0) === 0 &&
    (preview.deploy_freezes?.length ?? 0) === 0 &&
    (preview.target_variables?.length ?? 0) === 0 &&
    (preview.step_sequence_references?.length ?? 0) === 0
  );
}

/**
 * A stranded target variable entry as one line: `target_server, entry 3`, and
 * for a secret entry the secret it names, `db_creds, entry 2 (secret DB_CREDS_2)`.
 */
export function strandedTargetVariableEntry(entry: ReassignStrandedTargetVariable): string {
  const where = `${entry.name}, entry ${entry.entry}`;
  return entry.secret ? `${where} (secret ${entry.secret})` : where;
}

/** Whether the reassign can go ahead now: a different group, nothing live. */
export function canReassign(preview: ReassignDimensionGroupPreviewResponseModel): boolean {
  return !preview.unchanged && (preview.blocking_deploys?.length ?? 0) === 0;
}

/** "1 deploy" / "3 deploys", for the headline count. */
export function plural(count: number, noun: string): string {
  return `${count} ${noun}${count === 1 ? '' : 's'}`;
}
