import type { DimensionConfig } from '../generated/src/models';
import {
  matchableDimensions,
  type Match,
  withMatchDimension,
  withMatchValue,
  withoutMatchDimension,
  withoutMatchValue,
} from '../app/deploymentRules';
import { AutocompleteInput, DimensionKeySelect, ValueTags } from './DimensionValueInputs';
import { Button } from './UI/Button';

interface Props {
  match: Match;
  /**
   * Given an edit of the match rather than the new one, so an edit always
   * applies to the match as it is by then.
   */
  onEdit: (edit: (match: Match) => Match) => void;
  /** The dimension group picked from. Undefined while it loads. */
  dimensionGroupConfig?: DimensionConfig;
  /** What the match belongs to, as labels and hints name it, such as "rule 2". */
  owner: string;
}

/**
 * Picks the deploy targets something covers, by dimension values: a
 * deployment rule's match, or a deploy freeze's. Values within a dimension
 * are alternatives and every dimension named must match.
 */
export default function DimensionMatchPicker({ match, onEdit, dimensionGroupConfig, owner }: Props) {
  const matchable = dimensionGroupConfig ? matchableDimensions(dimensionGroupConfig, match) : [];
  return (
    <div className="space-y-3">
      {Object.entries(match).map(([dimension, values]) => {
        const picked = values ?? [];
        return (
          <div
            key={dimension}
            className={`p-3 bg-panel-2 rounded-lg border ${picked.length === 0 ? 'border-err-border' : 'border-line'}`}
          >
            <div className="flex items-center justify-between mb-2">
              <span className="text-ui font-medium text-dim">{dimension}</span>
              <Button
                variant="ghost"
                size="sm"
                className="text-err-text hover:bg-err-bg px-2 py-0"
                aria-label={`Remove ${dimension} from ${owner}`}
                onClick={() => onEdit((m) => withoutMatchDimension(m, dimension))}
              >
                Remove
              </Button>
            </div>
            <ValueTags
              values={picked}
              colorOf={(v) => dimensionGroupConfig?.value_colors?.[dimension]?.[v]}
              onRemove={(v) => onEdit((m) => withoutMatchValue(m, dimension, v))}
            />
            <AutocompleteInput
              placeholder="Type to add value..."
              ariaLabel={`Add a value for ${dimension} to ${owner}`}
              onlySuggestions
              suggestions={(dimensionGroupConfig?.dimensions[dimension] ?? []).filter((v) => !picked.includes(v))}
              onAdd={(v) => onEdit((m) => withMatchValue(m, dimension, v))}
            />
            {picked.length === 0 && (
              <p className="mt-1 text-ui-sm text-err-text">
                Pick at least one value, or remove {dimension}: with none, {owner} matches no deploy target.
              </p>
            )}
          </div>
        );
      })}
      {matchable.length > 0 && (
        <DimensionKeySelect
          value=""
          dimensions={matchable}
          onChange={(dimension) => dimension && onEdit((m) => withMatchDimension(m, dimension))}
          placeholder="+ Add dimension"
          ariaLabel={`Add a dimension to match in ${owner}`}
        />
      )}
    </div>
  );
}
