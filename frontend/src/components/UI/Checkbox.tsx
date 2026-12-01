import { useEffect, useRef } from 'react';
import { Check } from 'lucide-react';

/**
 * A 14px checkbox, drawn rather than the browser's own.
 *
 * The design puts these in grid cells at the same size as the text beside
 * them, which a native checkbox cannot be talked into. The real input is still
 * there, just invisible, so that clicking the label, tabbing to it and reading
 * it out all keep working.
 */

interface CheckboxProps {
  checked: boolean;
  onChange?: (checked: boolean) => void;
  disabled?: boolean;
  /** Read out in place of a visible label, since the box has none. */
  label: string;
  /**
   * Some but not all of what this box stands for, as a row or column header
   * whose cells disagree. Drawn as a dash.
   */
  indeterminate?: boolean;
  className?: string;
}

export function Checkbox({
  checked,
  onChange,
  disabled = false,
  label,
  indeterminate = false,
  className = '',
}: CheckboxProps) {
  // "Partly" is a property of the element, not an attribute, so React cannot
  // set it from JSX. Without it a row header holding some of its row is read
  // out as simply unchecked, which is the one thing it is not.
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (input.current) input.current.indeterminate = indeterminate;
  }, [indeterminate]);

  const box = disabled
    ? 'border-faintest-2 bg-chip'
    : checked || indeterminate
      ? 'border-transparent bg-accent'
      : 'border-faintest-2 bg-transparent';

  return (
    <span className={`relative inline-flex h-3.5 w-3.5 shrink-0 ${className}`}>
      <input
        ref={input}
        type="checkbox"
        checked={checked}
        disabled={disabled}
        aria-label={label}
        onChange={(e) => onChange?.(e.target.checked)}
        className="peer absolute inset-0 z-10 m-0 cursor-pointer opacity-0 disabled:cursor-not-allowed"
      />
      <span
        aria-hidden
        className={`pointer-events-none inline-flex h-3.5 w-3.5 items-center justify-center rounded-chip border transition-colors peer-focus-visible:ring-1 peer-focus-visible:ring-accent peer-focus-visible:ring-offset-1 peer-focus-visible:ring-offset-canvas ${box}`}
      >
        {checked && !indeterminate && <Check size={10} className="text-accent-ink" strokeWidth={3} />}
        {indeterminate && <span className="h-0.5 w-2 rounded-full bg-accent-ink" />}
      </span>
    </span>
  );
}
