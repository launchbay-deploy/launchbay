import type { NextValuePick, RotationChoice } from './rotationChoice';

interface RotationChoiceFieldProps {
  /** The rotating dimension, such as slot. */
  dimension: string;
  value: RotationChoice;
  /** The values every chosen target has, in declared order. */
  offered: string[];
  onChange: (choice: RotationChoice) => void;
  /**
   * For the next value: each target with the value preflight picked for it,
   * or why nothing could be picked.
   */
  picks: NextValuePick[];
  disabled?: boolean;
}

/**
 * Which value of the rotating dimension the chosen targets get: the next one,
 * which Launchbay picks; one given here; or every one. For the next one it
 * says which value each target gets, or why it gets none, and the others stay
 * available.
 */
export function RotationChoiceField({ dimension, value, offered, onChange, picks, disabled }: RotationChoiceFieldProps) {
  const options: { choice: RotationChoice; label: string }[] = [
    { choice: { kind: 'next' }, label: `Next ${dimension}` },
    ...offered.map((v) => ({ choice: { kind: 'value', value: v } as RotationChoice, label: v })),
    { choice: { kind: 'all' }, label: `Every ${dimension}` },
  ];
  const same = (a: RotationChoice, b: RotationChoice) =>
    a.kind === b.kind && (a.kind !== 'value' || (b.kind === 'value' && a.value === b.value));

  return (
    <section className="mx-5 mb-4 flex flex-col gap-2 rounded-panel border border-line bg-panel-2 p-3">
      <div className="flex flex-wrap items-center gap-3">
        <span className="text-ui font-semibold text-ink">{dimension}</span>
        <div role="radiogroup" aria-label={`Which ${dimension} to deploy to`} className="flex flex-wrap gap-1">
          {options.map(({ choice, label }) => (
            <button
              key={label}
              type="button"
              role="radio"
              aria-checked={same(value, choice)}
              disabled={disabled}
              onClick={() => onChange(choice)}
              className={`h-6 rounded-ui border px-2 text-ui-sm transition-colors ${
                choice.kind === 'value' ? 'font-mono' : ''
              } ${
                same(value, choice)
                  ? 'border-accent-border bg-accent-bg text-accent-text'
                  : 'border-line bg-panel text-dim hover:bg-hover'
              }`}
            >
              {label}
            </button>
          ))}
        </div>
      </div>

      <p className="text-ui-sm text-muted">
        {value.kind === 'next' && `Launchbay picks the next ${dimension} for each target.`}
        {value.kind === 'value' && `Every target is deployed to ${dimension}=${value.value}.`}
        {value.kind === 'all' && `One deploy to every ${dimension} of each target.`}
      </p>

      {value.kind === 'next' && picks.length > 0 && (
        <ul className="flex flex-col gap-0.5 font-mono text-ui-sm">
          {picks.map((pick) => (
            <li key={pick.target} className={pick.refusal ? 'text-err-text' : 'text-dim'}>
              {pick.target} → {pick.refusal ?? (pick.slot ? `${dimension}=${pick.slot}` : 'checking…')}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
