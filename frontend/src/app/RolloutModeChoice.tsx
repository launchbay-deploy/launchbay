import { ROLLOUT_MODES, type RolloutMode } from './rollout';

/**
 * How a rollout should go through its targets: one at a time or all at once.
 *
 * Asked wherever a deploy to several targets is confirmed, since it depends
 * on the release more than on the application. With one target there is
 * nothing to put in order, so whoever renders this leaves it out.
 */
export function RolloutModeChoice({
  mode,
  onChange,
  disabled = false,
}: {
  mode: RolloutMode;
  onChange: (mode: RolloutMode) => void;
  disabled?: boolean;
}) {
  return (
    <span role="radiogroup" aria-label="How to deploy" className="flex shrink-0 overflow-hidden rounded-ui border border-line">
      {ROLLOUT_MODES.map((option) => (
        <button
          key={option.mode}
          type="button"
          role="radio"
          aria-checked={mode === option.mode}
          onClick={() => onChange(option.mode)}
          disabled={disabled}
          title={option.title}
          className={`px-2 py-0.5 text-ui-sm font-medium ${
            mode === option.mode ? 'bg-chip text-ink' : 'bg-panel-2 text-faint hover:bg-hover hover:text-ink'
          }`}
        >
          {option.label}
        </button>
      ))}
    </span>
  );
}
