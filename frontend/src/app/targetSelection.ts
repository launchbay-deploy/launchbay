import { targetKey } from './deployTargets';
import { canDeploy, isBlocked, isEligible, isWholeRow, rowTargets, type Cell, type MatrixModel } from './matrixModel';

/**
 * Choosing which targets a version goes to.
 *
 * Picking six specific targets is the normal case when rolling a release
 * forward, and the rules for what may be picked are not obvious: a target
 * already on the version has nowhere to go, one mid-deploy would be raced, and
 * a combination the group forbids is not a target at all. Every control in the
 * picker - a cell, a row, a column, a quick select - has to apply the same
 * rules, so they all ask here rather than each deciding for itself.
 *
 * Selections are sets of target keys, which is what a deploy is finally
 * addressed by.
 */

/** Every target the chosen version could actually be deployed to. */
export function eligibleKeys(model: MatrixModel, version: string | undefined): Set<string> {
  const out = new Set<string>();
  for (const [key, cell] of model.cells) {
    if (isEligible(cell, version)) out.add(key);
  }
  return out;
}

/** The eligible targets in one row of the grid. */
export function rowKeys(
  model: MatrixModel,
  row: Record<string, string>,
  version: string | undefined,
): string[] {
  return rowTargets(model, row).filter((key) => isEligibleKey(model, key, version));
}

/**
 * The eligible targets in one column of the grid. A whole-row target is in no
 * column.
 */
export function columnKeys(
  model: MatrixModel,
  column: string,
  version: string | undefined,
): string[] {
  return model.rows
    .filter((row) => !isWholeRow(model, row))
    .map((row) => targetKey({ ...row, [model.columnDimension]: column }))
    .filter((key) => isEligibleKey(model, key, version));
}

function isEligibleKey(model: MatrixModel, key: string, version: string | undefined): boolean {
  const cell = model.cells.get(key);
  return cell ? isEligible(cell, version) : false;
}

export type GroupState = 'none' | 'some' | 'all';

/**
 * How much of a row or column is selected, which is what its header checkbox
 * draws. A group with nothing eligible in it reads as none, so its header is
 * off and disabled rather than ticked by vacuous truth.
 */
export function groupState(keys: string[], selected: Set<string>): GroupState {
  if (keys.length === 0) return 'none';
  const chosen = keys.filter((key) => selected.has(key)).length;
  if (chosen === 0) return 'none';
  return chosen === keys.length ? 'all' : 'some';
}

/**
 * Ticking a row or column header. Partly selected becomes fully selected
 * rather than empty, because the header is read as "give me this row" and
 * clearing a selection someone built by hand would be the surprising half.
 */
export function toggleGroup(selected: Set<string>, keys: string[]): Set<string> {
  const next = new Set(selected);
  if (groupState(keys, selected) === 'all') {
    for (const key of keys) next.delete(key);
  } else {
    for (const key of keys) next.add(key);
  }
  return next;
}

export function toggleOne(selected: Set<string>, key: string): Set<string> {
  const next = new Set(selected);
  if (next.has(key)) next.delete(key);
  else next.add(key);
  return next;
}

/**
 * Every target the chosen version is an available upgrade for.
 *
 * The combinations come from the application's own upgrade list, so this picks
 * exactly the targets the upgrades panel names for that version - the two
 * cannot drift into disagreeing about what "behind" means.
 */
export function keysBehind(
  model: MatrixModel,
  combinations: Record<string, string>[],
  version: string | undefined,
): string[] {
  return combinations
    .map((target) => targetKey(target))
    .filter((key) => isEligibleKey(model, key, version));
}

/** Every eligible target with a given value on a given dimension. */
export function keysWithValue(
  model: MatrixModel,
  dimension: string,
  value: string,
  version: string | undefined,
): string[] {
  const out: string[] = [];
  for (const [key, cell] of model.cells) {
    if (cell.target[dimension] === value && isEligible(cell, version)) out.push(key);
  }
  return out;
}

export interface SelectionSummary {
  /** The chosen targets, in the grid's own order. */
  cells: Cell[];
  /**
   * How many targets the version could go to: the ones the grid offers, plus
   * any the selection already holds that it would not have offered.
   */
  eligible: number;
  /** How many chosen targets carry each value of the tallied dimension. */
  tally: { value: string; count: number }[];
  /**
   * The versions the chosen targets are on now. One entry means the footer can
   * say "all from 2.13.4"; several means it cannot.
   */
  from: string[];
  /** Targets the version could have gone to but for a deploy already running. */
  blocked: number;
}

/**
 * What the footer says about a selection.
 *
 * `tallyDimension` is the one the grid draws in colour - the first row
 * dimension, or the columns when there is only one dimension - because that is
 * the one someone is counting in their head as they tick boxes.
 */
export function summarise(
  model: MatrixModel,
  selected: Set<string>,
  version: string | undefined,
  tallyDimension: string,
): SelectionSummary {
  // Only what a deploy could still be created for. A target can leave the
  // selection without being unticked - a deploy starts on it, or the group's
  // rules change under it - and its cell then draws no checkbox at all, so
  // counting it would promise a deploy nobody can see or take back. A target
  // already on the version stays: the picker does not offer those, but a
  // redeploy asked for by name is a real thing to do.
  const cells: Cell[] = [];
  for (const row of model.rows) {
    for (const key of rowTargets(model, row)) {
      const cell = model.cells.get(key);
      if (cell && selected.has(key) && canDeploy(cell, version)) cells.push(cell);
    }
  }

  const counts = new Map<string, number>();
  for (const cell of cells) {
    const value = cell.target[tallyDimension];
    if (value !== undefined) counts.set(value, (counts.get(value) ?? 0) + 1);
  }

  const from = [...new Set(cells.map((cell) => cell.version).filter((v): v is string => !!v))];

  // Counted over the whole grid rather than the selection, since a target that
  // is busy can never be in the selection to be counted there.
  let blocked = 0;
  for (const cell of model.cells.values()) {
    if (cell.state === 'deploying' && cell.version !== version) blocked += 1;
  }

  // A blocked target chosen for a forced deploy stays uncounted: it is not
  // eligible, only forcible.
  const eligible = eligibleKeys(model, version);
  for (const cell of cells) if (!isBlocked(cell)) eligible.add(targetKey(cell.target));

  return {
    cells,
    eligible: eligible.size,
    tally: [...counts].map(([value, count]) => ({ value, count })),
    from,
    blocked,
  };
}

/**
 * The dimension whose values the footer tallies and the quick selects offer.
 *
 * The rows are grouped by their first dimension, so that is what someone reads
 * the grid by. A single-dimension group has no row dimensions at all, and then
 * the columns are the only thing to count.
 */
export function tallyDimension(model: MatrixModel): string {
  return model.rowDimensions[0] ?? model.columnDimension;
}

/** The values of the tallied dimension, in the order the grid shows them. */
export function tallyValues(model: MatrixModel): string[] {
  const dimension = tallyDimension(model);
  const seen: string[] = [];
  for (const cell of model.cells.values()) {
    const value = cell.target[dimension];
    if (value !== undefined && cell.state !== 'invalid' && !seen.includes(value)) seen.push(value);
  }
  return seen;
}
