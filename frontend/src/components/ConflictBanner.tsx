/**
 * Shown when a save was refused with 412: someone else saved the same thing
 * after it was loaded. The editor keeps its contents until the person chooses
 * to load the other version.
 */
export function ConflictBanner({ what, onLoadTheirs }: { what: string; onLoadTheirs: () => void }) {
  return (
    <div className="mb-4 p-4 bg-err-bg border border-err-border rounded-md flex-shrink-0 flex items-center justify-between gap-4">
      <p className="text-ui text-err-text font-medium">
        Someone else saved this {what} after you opened it, so your changes were not saved.
        Loading their version replaces your changes; copy them first to keep them.
      </p>
      <button
        onClick={onLoadTheirs}
        className="px-4 py-2 bg-panel-2 text-dim border border-line rounded-ui-lg hover:bg-hover flex-shrink-0"
      >
        Load their version
      </button>
    </div>
  );
}
