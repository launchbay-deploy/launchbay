import type { OpenValueListResponseModel } from '../generated/src/models';
import { activeValues, openValueProblemFor } from './openTargets';

interface OpenValueFieldsProps {
  /** The open dimensions the chosen targets take, in order. */
  dimensions: string[];
  openValues: OpenValueListResponseModel[];
  values: Record<string, string>;
  onChange: (values: Record<string, string>) => void;
  disabled?: boolean;
}

/**
 * The value on each open dimension the chosen targets take, such as the branch
 * a preview is deployed for: one of the application's active values, picked,
 * or a new one, typed. A typed value is checked against the format as it is
 * typed, so a bad one never reaches the deploy button.
 */
export function OpenValueFields({ dimensions, openValues, values, onChange, disabled }: OpenValueFieldsProps) {
  if (dimensions.length === 0) return null;

  return (
    <section className="mx-5 mb-4 flex flex-col gap-3 rounded-panel border border-line bg-panel-2 p-3">
      {dimensions.map((dimension) => {
        const value = values[dimension] ?? '';
        const existing = activeValues(openValues, dimension);
        // Said once something has been typed: an empty field is a question
        // still to answer, not a mistake.
        const problem = value === '' ? undefined : openValueProblemFor(value, dimension, openValues);
        const set = (next: string) => onChange({ ...values, [dimension]: next });
        const id = `open-value-${dimension}`;

        return (
          <div key={dimension} className="flex flex-col gap-1.5">
            <label htmlFor={id} className="text-ui font-semibold text-ink">
              {dimension}
              <span className="ml-2 font-normal text-muted">an existing value, or a new one</span>
            </label>

            {existing.length > 0 && (
              <div className="flex flex-wrap gap-1.5" role="group" aria-label={`Active values of ${dimension}`}>
                {existing.map((candidate) => (
                  <button
                    key={candidate}
                    type="button"
                    disabled={disabled}
                    onClick={() => set(candidate)}
                    aria-pressed={candidate === value.trim()}
                    className={`h-6 rounded-ui border px-2 font-mono text-ui-sm transition-colors ${
                      candidate === value.trim()
                        ? 'border-accent-border bg-accent-bg text-accent-text'
                        : 'border-line bg-panel text-dim hover:bg-hover'
                    }`}
                  >
                    {candidate}
                  </button>
                ))}
              </div>
            )}

            <input
              id={id}
              type="text"
              value={value}
              disabled={disabled}
              onChange={(e) => set(e.target.value)}
              placeholder={existing.length > 0 ? 'or type a new value' : 'for example feature-login'}
              aria-invalid={problem !== undefined}
              aria-describedby={problem ? `${id}-problem` : undefined}
              spellCheck={false}
              autoComplete="off"
              className={`h-8 max-w-sm rounded-ui border bg-panel px-2 font-mono text-ui text-ink outline-none focus:border-accent-border ${
                problem ? 'border-err-border' : 'border-line'
              }`}
            />
            {problem && (
              <p id={`${id}-problem`} className="text-ui-sm text-err-text">
                {problem}
              </p>
            )}
          </div>
        );
      })}
    </section>
  );
}
