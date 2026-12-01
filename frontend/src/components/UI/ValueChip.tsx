/**
 * Dimension value colors.
 *
 * A value's color belongs to its dimension group, so everyone in an
 * organization sees the same one. The backend guarantees every value in a
 * dimension group response carries one, choosing a sensible default when nobody
 * has picked; see backend/internal/logic/valuecolor.go for the palette and the
 * rule, which this file must stay in step with.
 */

import { Tag } from './Tag';

export const VALUE_COLORS = ['blue', 'purple', 'amber', 'teal', 'green', 'pink', 'red', 'gray'] as const;

export type ValueColor = (typeof VALUE_COLORS)[number];

/**
 * Tailwind cannot build a class name from a variable, so every swatch appears
 * here in full. A map rather than a template string is also what keeps an
 * unexpected colour from producing a class that silently does not exist.
 */
const TEXT_CLASS: Record<ValueColor, string> = {
  blue: 'text-swatch-blue',
  purple: 'text-swatch-purple',
  amber: 'text-swatch-amber',
  teal: 'text-swatch-teal',
  green: 'text-swatch-green',
  pink: 'text-swatch-pink',
  red: 'text-swatch-red',
  gray: 'text-swatch-gray',
};

const DOT_CLASS: Record<ValueColor, string> = {
  blue: 'bg-swatch-blue',
  purple: 'bg-swatch-purple',
  amber: 'bg-swatch-amber',
  teal: 'bg-swatch-teal',
  green: 'bg-swatch-green',
  pink: 'bg-swatch-pink',
  red: 'bg-swatch-red',
  gray: 'bg-swatch-gray',
};

/** Narrows whatever the API returned to a colour that can actually be drawn. */
export function asValueColor(color: string | undefined): ValueColor {
  return (VALUE_COLORS as readonly string[]).includes(color ?? '') ? (color as ValueColor) : 'gray';
}

export function valueColorTextClass(color: string | undefined): string {
  return TEXT_CLASS[asValueColor(color)];
}

export function valueColorDotClass(color: string | undefined): string {
  return DOT_CLASS[asValueColor(color)];
}

interface ValueChipProps {
  value: string;
  color?: string;
  className?: string;
}

/**
 * One dimension value, as it appears wherever a deploy target is shown.
 *
 * A Tag that knows how to turn a value's stored colour into a class. The shape
 * is Tag's, so a dimension value and a version label look like the same kind
 * of thing, which they are.
 */
export function ValueChip({ value, color, className = '' }: ValueChipProps) {
  return (
    <Tag color={valueColorTextClass(color)} className={className}>
      {value}
    </Tag>
  );
}
