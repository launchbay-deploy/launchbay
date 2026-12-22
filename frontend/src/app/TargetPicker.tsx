import { ArrowRight, ArrowUp } from 'lucide-react';
import type { ColorOf } from './useValueColors';
import { Checkbox } from '../components/UI/Checkbox';
import { ValueChip } from '../components/UI/ValueChip';
import { Tag } from '../components/UI/Tag';
import { targetKey } from './deployTargets';
import {
  canDeploy,
  cellStateTag,
  cellTitle,
  isBlocked,
  isEligible,
  isForcible,
  isReserved,
  isWholeRow,
  rowTargets,
  type Cell,
  type MatrixModel,
} from './matrixModel';
import {
  columnKeys,
  groupState,
  keysBehind,
  keysWithValue,
  rowKeys,
  tallyDimension,
  tallyValues,
  toggleGroup,
  toggleOne,
} from './targetSelection';

/**
 * Choosing where a version goes, by ticking it on the same grid that shows
 * where it already is.
 *
 * This is the deploy matrix with checkboxes: the same rows, the same columns,
 * the same reading of what each target is doing. Someone looking at the
 * overview and deciding to roll a release forward should be ticking the boxes
 * they were already looking at, not re-describing the selection as a set of
 * dimension values and hoping the product of those values is what they meant.
 */

interface TargetPickerProps {
  model: MatrixModel;
  /** The version being deployed, by name. Nothing is selectable without one. */
  version: string | undefined;
  selected: Set<string>;
  onChange: (selected: Set<string>) => void;
  colorOf: ColorOf;
  /**
   * The targets the chosen version is an available upgrade for, from the
   * application's own upgrade list, behind the "everything behind" quick
   * select.
   */
  upgradeTargets: Record<string, string>[];
  /** How many targets the deploy would go to, counted by the footer. */
  chosen: number;
  /** How many it could go to, so the two numbers cannot disagree. */
  eligible: number;
}

export function TargetPicker({
  model,
  version,
  selected,
  onChange,
  colorOf,
  upgradeTargets,
  chosen,
  eligible,
}: TargetPickerProps) {
  const grouping = tallyDimension(model);
  const values = tallyValues(model);
  const behind = keysBehind(model, upgradeTargets, version);

  // With one dimension every column is itself a target, so there is nothing to
  // put in a target column and the column headers are the only headers.
  const hasTargetColumn = model.rowDimensions.length > 0;
  const chipDimension = model.rowDimensions[0];

  // Every target the grid offers, for the corner checkbox that takes the lot.
  const allKeys: string[] = [];
  for (const [key, cell] of model.cells) {
    if (isEligible(cell, version)) allKeys.push(key);
  }
  const allChosen = allKeys.filter((key) => selected.has(key)).length;

  return (
    <section className="flex flex-col gap-2.5 px-5 pb-4 pt-3.5">
      <div className="flex items-center gap-2">
        <h3 className="font-mono text-ui-2xs uppercase tracking-[0.8px] text-dim-2">Targets</h3>
        <p className="text-ui-sm text-faint-2">invalid dimension combinations are not shown</p>
        <span className="flex-1" />
        <p className="text-ui-sm font-medium text-dim">
          {chosen} of {eligible} eligible selected
        </p>
      </div>

      <div className="flex flex-wrap items-center gap-[7px]">
        <span className="text-ui-sm text-faint-2">Quick select</span>

        {version && behind.length > 0 && (
          <QuickSelect
            accent
            onClick={() => onChange(new Set([...selected, ...behind]))}
            label={`Everything behind ${version}`}
          />
        )}

        {values.map((value) => {
          const keys = keysWithValue(model, grouping, value, version);
          if (keys.length === 0) return null;
          return (
            <QuickSelect
              key={value}
              onClick={() => onChange(new Set([...selected, ...keys]))}
              label={`All ${value}`}
            />
          );
        })}

        <span className="flex-1" />

        {selected.size > 0 && (
          <button
            type="button"
            onClick={() => onChange(new Set())}
            className="text-ui-sm text-info hover:underline"
          >
            clear selection
          </button>
        )}
      </div>

      <div className="overflow-hidden rounded-panel border border-line bg-canvas">
        <div className="overflow-x-auto">
          <table className="w-full border-collapse">
            <thead>
              <tr className="h-8 bg-head">
                {hasTargetColumn && (
                  <th className="w-[186px] border-b border-r border-line px-3 text-left font-normal">
                    <span className="flex items-center gap-[9px]">
                      <Checkbox
                        label="Select every eligible target"
                        checked={allKeys.length > 0 && allChosen === allKeys.length}
                        indeterminate={allChosen > 0 && allChosen < allKeys.length}
                        disabled={allKeys.length === 0}
                        onChange={() => onChange(toggleGroup(selected, allKeys))}
                      />
                      <span className="font-mono text-ui-2xs uppercase tracking-[0.8px] text-muted">
                        Target
                      </span>
                    </span>
                  </th>
                )}
                {model.columns.map((column) => {
                  const keys = columnKeys(model, column, version);
                  const state = groupState(keys, selected);
                  return (
                    <th
                      key={column}
                      className="border-b border-r border-line px-3 text-left font-normal last:border-r-0"
                    >
                      <span className="flex items-center gap-[9px]">
                        <Checkbox
                          label={`Select every eligible target in ${column}`}
                          checked={state === 'all'}
                          indeterminate={state === 'some'}
                          disabled={keys.length === 0}
                          onChange={() => onChange(toggleGroup(selected, keys))}
                        />
                        <span className="font-mono text-ui-xs tracking-[0.4px] text-dim-2">
                          {column}
                        </span>
                      </span>
                    </th>
                  );
                })}
              </tr>
            </thead>
            <tbody>
              {model.rows.map((row) => {
                const keys = rowKeys(model, row, version);
                const state = groupState(keys, selected);
                // The whole row is tinted when all of it is going, which is how
                // the design shows a release rolling across an environment.
                const tinted = state === 'all' && keys.length > 0;
                // A whole-row target spans every column: the column dimension
                // does not apply to it.
                const whole = isWholeRow(model, row);

                return (
                  <tr
                    key={targetKey(row)}
                    className={`h-[34px] border-b border-line-soft last:border-b-0 ${
                      tinted ? 'bg-accent-bg' : ''
                    }`}
                  >
                    {hasTargetColumn && (
                      <th className="w-[186px] border-r border-line-soft px-3 text-left font-normal">
                        <span className="flex items-center gap-[9px]">
                          <Checkbox
                            label={`Select every eligible target in ${Object.values(row).join(' ')}`}
                            checked={state === 'all'}
                            indeterminate={state === 'some'}
                            disabled={keys.length === 0}
                            onChange={() => onChange(toggleGroup(selected, keys))}
                          />
                          {model.rowDimensions.map((dimension) =>
                            row[dimension] === undefined ? null : dimension === chipDimension ? (
                              <ValueChip
                                key={dimension}
                                value={row[dimension]}
                                color={colorOf(dimension, row[dimension])}
                              />
                            ) : (
                              <span key={dimension} className="text-ui text-dim">
                                {row[dimension]}
                              </span>
                            ),
                          )}
                        </span>
                      </th>
                    )}
                    {rowTargets(model, row).map((key, i) => {
                      const cell = model.cells.get(key);
                      return (
                        <td
                          key={whole ? key : model.columns[i]}
                          colSpan={whole ? model.columns.length : undefined}
                          className="border-r border-line-soft px-3 last:border-r-0"
                        >
                          {cell && (
                            <PickerCell
                              cell={cell}
                              version={version}
                              selected={selected.has(key)}
                              onToggle={() => onChange(toggleOne(selected, key))}
                            />
                          )}
                        </td>
                      );
                    })}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    </section>
  );
}

/**
 * One target, as somewhere a deploy could go.
 *
 * A cell says what is there now and, once ticked, what it would become. The
 * before-and-after is the whole point of picking on the grid: the selection can
 * be read back as a list of upgrades rather than a count.
 */
function PickerCell({
  cell,
  version,
  selected,
  onToggle,
}: {
  cell: Cell;
  version: string | undefined;
  selected: boolean;
  onToggle: () => void;
}) {
  if (cell.state === 'invalid') {
    return <span className="sr-only">not a valid target</span>;
  }

  // Offered by the grid, or already in the selection and still possible - a
  // redeploy arrives that way and has to be visible and untickable - or
  // blocked on an application that allows forcing, ticked only on purpose.
  const selectable =
    isEligible(cell, version) || ((selected || isForcible(cell)) && canDeploy(cell, version));
  const state = cellStateTag(cell);
  const where = Object.values(cell.target).join(' ');
  // A fixed part that takes open dimensions has no version of its own: the
  // version is per open value, which the dialog asks for once it is ticked.
  // Nor has a target whose slot is chosen beside the grid.
  const openLabel =
    cell.state === 'open' ? (
      <span className="font-mono text-ui-sm text-muted">+ {cell.open?.dimensions.join(', ')}</span>
    ) : cell.state === 'rotating' ? (
      <span className="font-mono text-ui-sm text-muted">+ {cell.slots?.dimension}</span>
    ) : undefined;

  return (
    <span className="flex items-center gap-[7px]">
      {selectable || cell.state === 'deploying' || isReserved(cell) ? (
        <Checkbox
          label={`Deploy to ${where}`}
          checked={selected}
          disabled={!selectable}
          onChange={onToggle}
        />
      ) : (
        // Keeps the version text on the same line as its neighbours in rows
        // where some cells have a box and some do not.
        <span className="h-px w-3.5 shrink-0" aria-hidden />
      )}

      {selected ? (
        <>
          {openLabel ?? <span className="font-mono text-ui-sm text-faint-2">{cell.version ?? '—'}</span>}
          <ArrowRight size={10} className="shrink-0 text-faint-2" />
          <span className="font-mono text-ui-sm font-medium text-ink">{version}</span>
        </>
      ) : openLabel ? (
        <>
          {openLabel}
          {state && (
            <span title={cellTitle(cell)}>
              <Tag color={state.color}>{state.label}</Tag>
            </span>
          )}
        </>
      ) : (
        <>
          <span
            className={`font-mono text-ui-sm ${
              cell.state === 'current' ? 'text-muted' : cell.version ? 'text-dim' : 'text-faintest'
            }`}
          >
            {cell.version ?? '—'}
          </span>
          {/* A behind target gets an arrow rather than a count: the count is
              only useful next to the version it is counting from, which the
              cell shows once it is ticked. */}
          {cell.state === 'behind' && !isBlocked(cell) && !isReserved(cell) ? (
            <ArrowUp size={10} className="shrink-0 text-accent" />
          ) : (
            state && (
              <span title={cellTitle(cell)}>
                <Tag color={state.color}>{state.label}</Tag>
              </span>
            )
          )}
        </>
      )}
    </span>
  );
}

function QuickSelect({
  label,
  onClick,
  accent = false,
}: {
  label: string;
  onClick: () => void;
  accent?: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`flex h-6 items-center rounded-ui border bg-panel-2 px-[9px] text-ui-sm font-medium transition-colors hover:bg-hover ${
        accent ? 'border-accent-border text-accent-text' : 'border-line text-dim'
      }`}
    >
      {label}
    </button>
  );
}
