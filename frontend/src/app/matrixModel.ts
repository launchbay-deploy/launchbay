import type {
  ApplicationDetailResponseModel,
  DeployListResponseModel,
  DeploymentRefusal,
} from '../generated/src/models';
import { isLive } from '../components/UI/StatusBadge';
import { freezeOf, freezeTitle, type DeployFreeze } from './deployFreezes';
import { lockedTargets, targetKey } from './deployTargets';
import { refusedRules } from './requirementRefusals';
import { allOpenDimensions, emptyOpenSummary, type OpenDimensionsByTarget, type OpenSummary } from './openTargets';

/**
 * What an application's deploy targets are doing, as a grid.
 *
 * A target is one value on every dimension, so the full set is a grid only once
 * one dimension is pulled out as columns. The last dimension becomes the
 * columns and the rest become the rows, which reproduces the shape the design
 * was drawn for and degrades on its own: with two dimensions it is an ordinary
 * table, with one it is a single row of columns.
 *
 * A dimension may apply only to some targets (see "Applies" in the backend
 * glossary), and those targets have no value on it. A row whose targets have
 * no value on the column dimension is a single target spanning the row, and a
 * row dimension a row's targets lack is left out of the row: neither is drawn
 * as an empty cell.
 *
 * A combination an open dimension applies to is not a deploy target itself but
 * the fixed part of one per open value, such as dev for every branch. Its cell
 * summarises those targets instead of showing a version, and the open
 * dimension takes no part in the grid's shape (see openTargets.ts).
 *
 * Kept apart from the components that draw it because two of them do - the
 * overview reads it, the deploy form picks from it - and a grid where the two
 * disagreed about which targets are behind would be worse than either.
 */

export type CellState = 'current' | 'behind' | 'failed' | 'deploying' | 'empty' | 'invalid' | 'open' | 'rotating';

export interface Cell {
  state: CellState;
  target: Record<string, string>;
  /** The version live on this target, or the one being deployed to it. */
  version?: string;
  deployId?: string;
  behindBy?: number;
  /** The newest version this target could move to. */
  upgradeVersionId?: string;
  upgradeVersion?: string;
  /** For an `open` cell: its targets with open values, summarised. */
  open?: OpenSummary;
  /** For a `rotating` cell: the rotating dimension and the target's values on it. */
  slots?: { dimension: string; values: string[] };
  /**
   * The deployment requirements refusing the version being deployed here, as
   * the API judged them (see requirementRefusals.ts). Such a target is blocked.
   */
  refusals?: DeploymentRefusal[];
  /** For a blocked cell: whether the application allows forcing a deploy to it anyway. */
  forcible?: boolean;
  /**
   * The rollout that has this target locked, as the API reports it: it has
   * yet to deploy here, and nothing else can until it has or is stopped. The
   * cell's state still says what is live.
   */
  lockedBy?: string;
  /** The deploy freeze covering this target: nothing can be deployed here until it is lifted. */
  frozenBy?: DeployFreeze;
}

export interface MatrixModel {
  /** The dimension pulled out as columns. */
  columnDimension: string;
  /** The dimensions that make up a row, in order. */
  rowDimensions: string[];
  columns: string[];
  /** Each row's values on the row dimensions that apply to its targets. */
  rows: Record<string, string>[];
  /**
   * The rows that are themselves a target, because the column dimension does
   * not apply to them, by their key. Such a row has one cell, not one per
   * column.
   */
  wholeRows: Set<string>;
  cells: Map<string, Cell>;
}

/** Whether a row is itself one target, spanning every column. */
export function isWholeRow(model: MatrixModel, row: Record<string, string>): boolean {
  return model.wholeRows.has(targetKey(row));
}

/**
 * The keys of a row's targets, in column order: the row itself when it is a
 * whole-row target, otherwise the row in each column. Some of them may have no
 * cell, when the rules do not allow them.
 */
export function rowTargets(model: MatrixModel, row: Record<string, string>): string[] {
  if (isWholeRow(model, row)) return [targetKey(row)];
  return model.columns.map((column) => targetKey({ ...row, [model.columnDimension]: column }));
}

export interface BuildMatrixInput {
  application: ApplicationDetailResponseModel;
  /** Every combination the dimension group's rules allow. */
  combinations: Record<string, string>[];
  /** The dimension names, in the order the API declares them. */
  dimensions: string[];
  /**
   * Recent deploys, newest first. The only source for what a target's latest
   * deploy did, which is how a cell knows it failed or is still going.
   */
  deploys: DeployListResponseModel[];
  /** The open dimensions applying to each combination that takes any. */
  openDimensions?: OpenDimensionsByTarget;
  /** What each of those combinations' open-valued targets are doing. */
  openSummaries?: Map<string, OpenSummary>;
  /**
   * The deploy dialog's grid lists targets with a rotating dimension once,
   * without it, and chooses the value beside the grid: the dimension, and
   * each such target's values on it, by its key.
   */
  rotating?: { dimension: string; slots: Map<string, string[]> };
}

export function buildMatrix({
  application,
  combinations,
  dimensions: allDimensions,
  deploys,
  openDimensions = new Map(),
  openSummaries = new Map(),
  rotating,
}: BuildMatrixInput): MatrixModel {
  // No combination has a value on an open dimension, so it has no place in the
  // grid's rows or columns.
  const open = allOpenDimensions(openDimensions);
  const dimensions = allDimensions.filter((dimension) => !open.has(dimension));

  // The last dimension any target has a value on: one that applies nowhere
  // would give a grid with no columns.
  const columnDimension =
    [...dimensions].reverse().find((dimension) => combinations.some((c) => c[dimension] !== undefined)) ??
    dimensions[dimensions.length - 1];
  const rowDimensions = dimensions.filter((dimension) => dimension !== columnDimension);

  // Columns and rows in the order the combinations arrive, which the API keeps
  // stable, rather than sorted here into some other order.
  const columns: string[] = [];
  const rows: Record<string, string>[] = [];
  const rowSeen = new Set<string>();
  const wholeRows = new Set<string>();
  const valid = new Set<string>();

  for (const combination of combinations) {
    valid.add(targetKey(combination));

    const columnValue = combination[columnDimension];
    if (columnValue !== undefined && !columns.includes(columnValue)) columns.push(columnValue);

    const row: Record<string, string> = {};
    for (const dimension of rowDimensions) {
      if (combination[dimension] !== undefined) row[dimension] = combination[dimension];
    }
    const key = targetKey(row);
    if (columnValue === undefined) wholeRows.add(key);
    if (rowDimensions.length > 0 && !rowSeen.has(key)) {
      rowSeen.add(key);
      rows.push(row);
    }
  }
  // A single-dimension group has no row dimensions: one row, all columns.
  if (rowDimensions.length === 0 && columns.length > 0) rows.push({});

  // What is live where.
  const live = new Map<string, { version: string; deployId: string }>();
  for (const current of application.current_deployed_versions ?? []) {
    live.set(targetKey(current.dimensions), {
      version: current.version,
      deployId: current.deploy_id,
    });
  }

  // How far behind each target is, and what it would move to. The API already
  // works out which newer versions could go where, so this counts them rather
  // than comparing versions itself - the application decides whether that
  // comparison is semver or by creation date.
  const behind = new Map<string, number>();
  const upgradeTo = new Map<string, { id: string; version: string }>();
  for (const upgrade of application.available_upgrades ?? []) {
    for (const target of upgrade.dimension_combinations ?? []) {
      const key = targetKey(target);
      behind.set(key, (behind.get(key) ?? 0) + 1);
      // Upgrades arrive newest first, so the first one seen is the newest.
      if (!upgradeTo.has(key)) {
        upgradeTo.set(key, { id: upgrade.version_id, version: upgrade.version });
      }
    }
  }

  // What a target's newest deploy did. This is the only place a failure or a
  // deploy in flight is visible: the current-version index is written when a
  // deploy succeeds, so a target whose newest deploy failed still reads there
  // as its previous success, and one mid-deploy reads as whatever it was
  // before.
  const newestDeploy = new Map<string, DeployListResponseModel>();
  for (const deploy of deploys) {
    const key = targetKey(deploy.targets ?? {});
    const held = newestDeploy.get(key);
    if (!held || deploy.started > held.started) newestDeploy.set(key, deploy);
  }

  const cells = new Map<string, Cell>();
  for (const row of rows) {
    const targets = wholeRows.has(targetKey(row))
      ? [row]
      : columns.map((column) => ({ ...row, [columnDimension]: column }));
    for (const target of targets) {
      const key = targetKey(target);
      const upgrade = upgradeTo.get(key);

      if (!valid.has(key)) {
        cells.set(key, { state: 'invalid', target });
        continue;
      }

      // Whatever its slots are doing, such a target can be deployed to: the
      // next slot, or one named, is worked out beside the grid.
      const slotValues = rotating?.slots.get(key);
      if (rotating && slotValues) {
        cells.set(key, { state: 'rotating', target, slots: { dimension: rotating.dimension, values: slotValues } });
        continue;
      }

      const takes = openDimensions.get(key);
      if (takes) {
        cells.set(key, {
          state: 'open',
          target,
          open: openSummaries.get(key) ?? emptyOpenSummary(takes),
        });
        continue;
      }

      const newest = newestDeploy.get(key);

      // Anything still running beats everything else a cell could say.
      if (newest && isLive(newest.status)) {
        cells.set(key, {
          state: 'deploying',
          target,
          version: newest.version,
          deployId: newest.id,
        });
        continue;
      }

      const current = live.get(key);
      const failed = newest?.status === 'failure';
      const behindBy = behind.get(key) ?? 0;

      if (failed) {
        cells.set(key, {
          state: 'failed',
          target,
          version: current?.version,
          deployId: newest?.id,
          behindBy,
          upgradeVersionId: upgrade?.id,
          upgradeVersion: upgrade?.version,
        });
      } else if (!current) {
        cells.set(key, {
          state: 'empty',
          target,
          upgradeVersionId: upgrade?.id,
          upgradeVersion: upgrade?.version,
        });
      } else if (behindBy > 0) {
        cells.set(key, {
          state: 'behind',
          target,
          version: current.version,
          deployId: current.deployId,
          behindBy,
          upgradeVersionId: upgrade?.id,
          upgradeVersion: upgrade?.version,
        });
      } else {
        cells.set(key, {
          state: 'current',
          target,
          version: current.version,
          deployId: current.deployId,
        });
      }
    }
  }

  // What a rollout has locked, on top of whatever the target's state is. A
  // lock names a whole target, so it lands on a cell that is one.
  for (const [key, rolloutId] of lockedTargets(application)) {
    const cell = cells.get(key);
    if (cell && cell.state !== 'invalid') cell.lockedBy = rolloutId;
  }
  // And what is frozen. A freeze never names an open dimension, so one
  // covering a fixed part covers every open value there.
  for (const cell of cells.values()) {
    if (cell.state !== 'invalid') cell.frozenBy = freezeOf(application.deploy_freezes, cell.target);
  }

  return { columnDimension, rowDimensions, columns, rows, wholeRows, cells };
}

export interface CellTag {
  label: string;
  /** A Tailwind text colour class, so every use of a label matches. */
  color: string;
}

/**
 * What a cell's state is called, and in what colour.
 *
 * Here rather than in either grid, because two of them draw the same cells -
 * the overview reads them, the deploy dialog picks from them - and a state
 * called "deploying" in one and something else in the other would be two
 * products. Which of these a grid actually shows is its own business: the
 * overview has a dot and a legend and so leaves "current" unsaid, and the
 * picker draws an arrow for a behind target rather than counting it.
 *
 * An undeployed target and a combination that is not a target at all are drawn
 * as blanks, so neither gets a word.
 */
export function cellStateTag(cell: Cell): CellTag | undefined {
  // A freeze outlasts everything but a deploy already under way.
  if (cell.frozenBy !== undefined && cell.state !== 'deploying') return FROZEN;
  // That a rollout is on its way here matters more, to someone about to
  // deploy, than how far behind the target is; a deploy already under way
  // matters more still.
  if (cell.lockedBy !== undefined && cell.state !== 'deploying') return IN_ROLLOUT;
  if (isBlocked(cell)) {
    return { label: `blocked · ${refusedRules(cell.refusals).join(', ')}`, color: 'text-err-text' };
  }
  switch (cell.state) {
    case 'current':
      return { label: 'current', color: 'text-ok-text' };
    case 'behind':
      return { label: `${cell.behindBy ?? 0} behind`, color: 'text-muted' };
    case 'failed':
      return { label: 'failed', color: 'text-err-text' };
    case 'deploying':
      return { label: 'deploying', color: 'text-info-text' };
    default:
      return undefined;
  }
}

/** The tag of a cell a deploy freeze covers and has no deploy under way on. */
const FROZEN: CellTag = { label: 'frozen', color: 'text-info-text' };

/** The tag of a cell a rollout has locked and has no deploy under way on. */
const IN_ROLLOUT: CellTag = { label: 'in rollout', color: 'text-info-text' };

/**
 * Whether a deploy of `version` to this target could be created at all.
 *
 * A combination the rules forbid is not a target, one with a deploy in
 * flight would be raced by a second, a frozen one takes none until the freeze
 * is lifted, one a rollout has locked takes only that rollout's deploy, forced
 * or not, and a blocked one is refused by the application's deployment
 * requirements unless forced - the server refuses all five.
 * Nothing else is impossible, including deploying the version a target
 * already runs, which is what a redeploy is.
 */
export function canDeploy(cell: Cell, version: string | undefined): boolean {
  if (version === undefined) return false;
  if (isBlocked(cell) && !isForcible(cell)) return false;
  if (isReserved(cell)) return false;
  return cell.state !== 'invalid' && cell.state !== 'deploying';
}

/**
 * Whether the picker offers this target for `version` of its own accord.
 *
 * Narrower than what is possible: a target already running the version has
 * nowhere to go, so the grid draws it as current with no checkbox and does not
 * count it among the eligible. An explicit request - a redeploy, arriving as a
 * target in the link - is still honoured; see `canDeploy`.
 */
export function isEligible(cell: Cell, version: string | undefined): boolean {
  return canDeploy(cell, version) && !isBlocked(cell) && cell.version !== version;
}

/**
 * Whether a freeze or a rollout's lock keeps every deploy off this target,
 * whatever its state and the version.
 */
export function isReserved(cell: Cell): boolean {
  return cell.frozenBy !== undefined || cell.lockedBy !== undefined;
}

/** Why a cell's tag says what it does, for whoever hovers it, when there is more to say. */
export function cellTitle(cell: Cell): string | undefined {
  if (cell.frozenBy !== undefined) return freezeTitle(cell.frozenBy);
  return cell.refusals?.map((refusal) => refusal.message).join('\n');
}

/**
 * Whether the application's deployment requirements refuse the version being
 * deployed for this target, as the API judged it.
 */
export function isBlocked(cell: Cell): boolean {
  return (cell.refusals?.length ?? 0) > 0;
}

/**
 * Whether a blocked target can still be chosen for a forced deploy, on an
 * application that allows them. Never eligible: it is ticked only on purpose.
 */
export function isForcible(cell: Cell): boolean {
  return isBlocked(cell) && !!cell.forcible;
}
