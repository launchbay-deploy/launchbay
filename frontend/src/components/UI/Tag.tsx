import { X } from 'lucide-react';

/**
 * The small mono label the design uses for anything that classifies something:
 * a dimension value, a version, the state of a matrix cell.
 *
 * One shape for all of them, on purpose. The background is always the chip
 * colour and only the text is coloured, which is what keeps a table with a tag
 * in every row readable. A row of fully coloured chips fights the data it
 * sits in.
 *
 * See `UI/TAG` in design/launchbay.pen.
 */

interface TagProps {
  children: React.ReactNode;
  /** A Tailwind text colour class. Defaults to the neutral one. */
  color?: string;
  className?: string;
}

export function Tag({ children, color = 'text-dim', className = '' }: TagProps) {
  return (
    <span
      className={`inline-flex items-center rounded-chip bg-chip px-1.5 py-0.5 font-mono text-ui-xs font-medium ${color} ${className}`}
    >
      {children}
    </span>
  );
}

interface RemovableTagProps extends TagProps {
  /**
   * What removing this is called. The button shows a cross, which reads out as
   * nothing useful on its own, so it needs saying.
   */
  removeLabel: string;
  onRemove: () => void;
}

/**
 * A Tag that can be taken back, for the places a tag is a choice someone made
 * rather than a fact about something: the values picked into a dimension rule,
 * say.
 *
 * The cross is a real button inside the tag, so it is reachable by keyboard and
 * hittable without landing on the tag itself.
 */
export function RemovableTag({
  children,
  color,
  removeLabel,
  onRemove,
  className = '',
}: RemovableTagProps) {
  return (
    <Tag color={color} className={`gap-1 pr-1 ${className}`}>
      {children}
      <button
        type="button"
        onClick={onRemove}
        aria-label={removeLabel}
        className="-my-0.5 flex h-3.5 w-3.5 items-center justify-center rounded-chip text-faint-2 transition-colors hover:bg-hover hover:text-ink"
      >
        <X size={9} strokeWidth={3} />
      </button>
    </Tag>
  );
}
