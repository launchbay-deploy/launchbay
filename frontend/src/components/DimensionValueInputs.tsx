import { useEffect, useRef, useState } from 'react';
import { RemovableTag } from './UI/Tag';
import { valueColorTextClass } from './UI/ValueChip';

/**
 * The inputs for picking dimensions and their values into a list of
 * dimension → values entries: a dimension group's rule conditions, and a
 * deployment rule's match. An entry exists only once a dimension is picked
 * from the select, so there is never a blank row standing in for one.
 */

/**
 * The values picked into one entry.
 *
 * Drawn as the chip a dimension value is drawn as everywhere else, in its own
 * colour rather than all in one. A rule about prod should show the same amber
 * "prod" the deploy matrix does; reading a rule means recognising the values in
 * it, and they were hard to recognise when the editor repainted them all the
 * same.
 */
export function ValueTags({
  values,
  colorOf,
  onRemove,
}: {
  values: string[];
  /** The value's own colour, from its dimension group. */
  colorOf: (value: string) => string | undefined;
  onRemove: (value: string) => void;
}) {
  if (values.length === 0) return null;
  return (
    <div className="mb-1 flex flex-wrap gap-1">
      {values.map((value) => (
        <RemovableTag
          key={value}
          color={valueColorTextClass(colorOf(value))}
          removeLabel={`Remove ${value}`}
          onRemove={() => onRemove(value)}
        >
          {value}
        </RemovableTag>
      ))}
    </div>
  );
}

/** A text input that adds a value, suggesting the dimension's values as it is typed. */
export function AutocompleteInput({
  placeholder,
  suggestions,
  onAdd,
  onlySuggestions = false,
  ariaLabel,
  className = '',
}: {
  placeholder: string;
  suggestions: string[];
  onAdd: (value: string) => void;
  /** Add only a suggested value, for where nothing else would be accepted. */
  onlySuggestions?: boolean;
  ariaLabel?: string;
  className?: string;
}) {
  const [inputValue, setInputValue] = useState('');
  const [showSuggestions, setShowSuggestions] = useState(false);
  const containerRef = useRef<HTMLDivElement>(null);

  const filteredSuggestions = suggestions.filter(
    (s) => s.toLowerCase().includes(inputValue.toLowerCase())
  );

  const handleAdd = (value: string) => {
    const trimmed = value.trim();
    if (!trimmed || (onlySuggestions && !suggestions.includes(trimmed))) return;
    onAdd(trimmed);
    setInputValue('');
    setShowSuggestions(false);
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      // With only one suggestion left, Enter takes it.
      handleAdd(onlySuggestions && filteredSuggestions.length === 1 ? filteredSuggestions[0] : inputValue);
    } else if (e.key === 'Escape') {
      setShowSuggestions(false);
    }
  };

  // Close dropdown when clicking outside
  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setShowSuggestions(false);
      }
    };
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, []);

  return (
    <div ref={containerRef} className={`relative ${className}`}>
      <input
        type="text"
        value={inputValue}
        onChange={(e) => {
          setInputValue(e.target.value);
          setShowSuggestions(true);
        }}
        onFocus={() => setShowSuggestions(true)}
        onKeyDown={handleKeyDown}
        placeholder={placeholder}
        aria-label={ariaLabel}
        className="w-full rounded-lg border-line px-2 py-1 text-ui focus:border-accent focus:ring-accent"
      />
      {showSuggestions && filteredSuggestions.length > 0 && (
        <div className="absolute z-10 mt-1 w-full bg-panel border border-line rounded-lg shadow-lg max-h-40 overflow-auto">
          {filteredSuggestions.map((suggestion) => (
            <button
              key={suggestion}
              type="button"
              onClick={() => handleAdd(suggestion)}
              className="w-full px-3 py-1.5 text-left text-ui hover:bg-hover focus:bg-hover"
            >
              {suggestion}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** A select of dimensions. Used with an empty value and a "+ Add …" placeholder, picking one adds an entry for it. */
export function DimensionKeySelect({
  value,
  dimensions,
  onChange,
  placeholder = 'Select dimension',
  ariaLabel,
}: {
  value: string;
  dimensions: string[];
  onChange: (value: string) => void;
  placeholder?: string;
  ariaLabel?: string;
}) {
  return (
    <select
      value={value}
      onChange={(e) => onChange(e.target.value)}
      aria-label={ariaLabel}
      className="w-full rounded-lg border-line px-2 py-1 text-ui focus:border-accent focus:ring-accent"
    >
      <option value="">{placeholder}</option>
      {dimensions.map((dim) => (
        <option key={dim} value={dim}>
          {dim}
        </option>
      ))}
    </select>
  );
}
