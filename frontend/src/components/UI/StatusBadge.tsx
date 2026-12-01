import { Check, CircleDashed, Loader, Minus, X } from 'lucide-react';

/**
 * A deploy's status, as one badge.
 *
 * The design draws deploy progress as a row of segments, one per step. That
 * needs per-step data the deploy list does not carry, and a table of a hundred
 * rows is not where step-level detail belongs anyway: a deploy that is running
 * has its steps shown in the side column. So a deploy in a list gets a single
 * mark, and the seven statuses collapse into the five distinctions that change
 * what a reader would do.
 */
export type DeployStatus =
  | 'pending'
  | 'accepted'
  | 'running'
  | 'success'
  | 'failure'
  | 'cancelling'
  | 'cancelled'
  | string;

const APPEARANCE: Record<string, { icon: typeof Check; tone: string; label: string }> = {
  pending: { icon: CircleDashed, tone: 'bg-chip text-muted', label: 'queued' },
  accepted: { icon: CircleDashed, tone: 'bg-chip text-muted', label: 'queued' },
  running: { icon: Loader, tone: 'bg-info-bg text-info', label: 'running' },
  cancelling: { icon: Loader, tone: 'bg-info-bg text-info', label: 'cancelling' },
  success: { icon: Check, tone: 'bg-ok-bg text-ok', label: 'success' },
  failure: { icon: X, tone: 'bg-err-bg text-err', label: 'failed' },
  cancelled: { icon: Minus, tone: 'bg-chip text-muted', label: 'cancelled' },
};

/** Whether a deploy in this status is still going to change. */
export function isLive(status: string): boolean {
  return status === 'pending' || status === 'accepted' || status === 'running' || status === 'cancelling';
}

/** Whether a deploy in this status is waiting rather than working. */
export function isQueued(status: string): boolean {
  return status === 'pending' || status === 'accepted';
}

export function StatusBadge({ status, withLabel = false }: { status: DeployStatus; withLabel?: boolean }) {
  const appearance = APPEARANCE[status] ?? { icon: CircleDashed, tone: 'bg-chip text-muted', label: status };
  const Icon = appearance.icon;
  const spinning = status === 'running' || status === 'cancelling';

  return (
    <span className="inline-flex items-center gap-1.5" title={appearance.label}>
      <span className={`flex h-4 w-4 items-center justify-center rounded-ui ${appearance.tone}`}>
        <Icon size={10} strokeWidth={2.5} className={spinning ? 'animate-spin' : ''} />
      </span>
      {withLabel && <span className="text-ui-sm text-dim">{appearance.label}</span>}
      <span className="sr-only">{appearance.label}</span>
    </span>
  );
}
