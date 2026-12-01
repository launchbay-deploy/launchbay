import type { WhereUsed } from '../app/effectiveSecrets';

// How one application uses a secret: the target variable entries naming it
// and where its step sequence references it directly.
export function SecretUses({ targetVariableEntries, references }: { targetVariableEntries: string[]; references: string[] }) {
  return (
    <>
      {targetVariableEntries.length > 0 && (
        <div className="text-ui-sm text-muted mt-1">
          Target variable entries: <span className="font-mono">{targetVariableEntries.join(', ')}</span>
        </div>
      )}
      {references.length > 0 && (
        <div className="text-ui-sm text-muted mt-1 break-all">
          Step sequence references: <span className="font-mono">{references.join(', ')}</span>
        </div>
      )}
    </>
  );
}

// A secret's "where used": each application it resolves for, with the target
// variable entries naming it and the step sequence's direct references to it.
// Shown on the secret and in its delete confirmation.
export function SecretWhereUsed({ usage }: { usage: WhereUsed }) {
  if (usage.applications.length === 0) {
    return <p className="text-ui text-dim">{usage.summary}.</p>;
  }
  return (
    <div>
      <p className="text-ui text-dim mb-2">{usage.summary}:</p>
      <ul className="rounded-lg border border-accent-border bg-accent-bg divide-y divide-accent-border">
        {usage.applications.map((user) => (
          <li key={user.id} className="px-3 py-2 text-ui">
            <span className="font-medium text-ink">{user.application}</span>
            <span className="text-muted"> in {user.group}</span>
            <SecretUses targetVariableEntries={user.targetVariableEntries} references={user.references} />
          </li>
        ))}
      </ul>
    </div>
  );
}
