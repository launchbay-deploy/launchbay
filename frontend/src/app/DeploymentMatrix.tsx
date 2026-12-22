import { useMemo } from 'react';
import type { ColorOf } from './useValueColors';
import { Link } from 'react-router-dom';
import type {
  ApplicationDetailResponseModel,
  DeployListResponseModel,
} from '../generated/src/models';
import { ValueChip } from '../components/UI/ValueChip';
import { Tag } from '../components/UI/Tag';
import { targetKey } from './deployTargets';
import { buildMatrix, cellStateTag, cellTitle, isReserved, isWholeRow, type Cell } from './matrixModel';
import type { OpenDimensionsByTarget, OpenSummary } from './openTargets';

interface DeploymentMatrixProps {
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
  openDimensions: OpenDimensionsByTarget;
  /** What each such combination's open-valued targets are doing. */
  openSummaries: Map<string, OpenSummary>;
  colorOf: ColorOf;
  basePath: string;
}

/**
 * Which version is live on each of an application's deploy targets.
 *
 * A target is one value on every dimension, so the full set is a grid only when
 * one dimension is pulled out as columns. The last dimension becomes the
 * columns and the rest become the rows, which reproduces the shape the design
 * was drawn for and degrades sensibly: with one dimension the grid is a single
 * column, with two it is an ordinary table.
 *
 * Combinations the group's rules forbid are left blank rather than drawn as
 * undeployed, because nothing could ever go there.
 *
 * A combination an open dimension applies to stands for all of its targets
 * with open values, such as every branch in dev, and is drawn as a count of
 * them linking to the Open Values tab, so a dozen previews do not take the
 * grid over.
 */
export function DeploymentMatrix({
  application,
  combinations,
  dimensions,
  deploys,
  openDimensions,
  openSummaries,
  colorOf,
  basePath,
}: DeploymentMatrixProps) {
  const model = useMemo(
    () => buildMatrix({ application, combinations, dimensions, deploys, openDimensions, openSummaries }),
    [application, combinations, dimensions, deploys, openDimensions, openSummaries],
  );
  const { columnDimension, rowDimensions, columns, rows, cells } = model;

  if (columns.length === 0) {
    return (
      <Panel>
        <p className="px-4 py-6 text-center text-ui text-muted">
          This application's dimension group has no deploy targets.
        </p>
      </Panel>
    );
  }

  // The first row dimension is the one drawn in its color, as the design does:
  // it is what the eye uses to find a row, and coloring all of them is noise.
  const chipDimension = rowDimensions[0];

  // A group with a single dimension has nothing to put in a target column:
  // every column is already the whole target, so the column is dropped rather
  // than filled with a label that says nothing.
  const hasTargetColumn = rowDimensions.length > 0;

  return (
    <Panel>
      <header className="flex items-center gap-2 border-b border-line px-4 py-2.5">
        <h2 className="text-ui font-semibold text-ink">Deployment matrix</h2>
        <span className="text-ui-sm text-muted">version live per target</span>
        <span className="flex-1" />
        <Legend />
      </header>

      <div className="overflow-x-auto">
        <table className="w-full border-collapse">
          <thead>
            <tr className="bg-head">
              {hasTargetColumn && (
                <th className="border-b border-r border-line px-4 py-2 text-left font-mono text-ui-2xs uppercase text-muted">
                  Target
                </th>
              )}
              {columns.map((column) => (
                <th
                  key={column}
                  className="border-b border-r border-line px-4 py-2 text-left font-mono text-[10px] font-normal text-dim-2 last:border-r-0"
                >
                  {column}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => {
              const whole = isWholeRow(model, row);
              const wholeCell = whole ? cells.get(targetKey(row)) : undefined;
              return (
                <tr key={targetKey(row)} className="hover:bg-row-alt">
                  {hasTargetColumn && (
                    <th className="border-b border-r border-line-soft px-4 py-2 text-left font-normal">
                      <span className="flex items-center gap-2">
                        {rowDimensions.map((dimension) =>
                          row[dimension] === undefined ? null : dimension === chipDimension ? (
                            <ValueChip key={dimension} value={row[dimension]} color={colorOf(dimension, row[dimension])} />
                          ) : (
                            <span key={dimension} className="text-[12px] text-dim">
                              {row[dimension]}
                            </span>
                          ),
                        )}
                      </span>
                    </th>
                  )}
                  {whole ? (
                    // The column dimension does not apply here: the row is one
                    // target, not one per column.
                    <td
                      colSpan={columns.length}
                      className="border-b border-line-soft px-4 py-2 align-middle"
                    >
                      {wholeCell && <CellBody cell={wholeCell} basePath={basePath} />}
                    </td>
                  ) : columns.map((column) => {
                    const target = { ...row, [columnDimension]: column };
                    const cell = cells.get(targetKey(target));
                    return (
                      <td
                        key={column}
                        className="border-b border-r border-line-soft px-4 py-2 align-middle last:border-r-0"
                      >
                        {cell && <CellBody cell={cell} basePath={basePath} />}
                      </td>
                    );
                  })}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </Panel>
  );
}

function CellBody({ cell, basePath }: { cell: Cell; basePath: string }) {
  if (cell.state === 'invalid') {
    // Not a gap in the deploys: the rules do not allow anything here.
    return <span className="sr-only">not a valid target</span>;
  }

  if (cell.state === 'open' && cell.open) {
    return (
      <span className="flex items-center gap-2">
        <OpenCell summary={cell.open} basePath={basePath} />
        {cell.frozenBy && <StateTag cell={cell} />}
      </span>
    );
  }

  // A frozen target takes no deploy, and one a rollout has locked takes that
  // rollout's and no other, so it says so where a deploy would be offered.
  const reserved = isReserved(cell);

  if (cell.state === 'empty') {
    return (
      <span className="group/cell flex items-center gap-2">
        <span className="font-mono text-[12px] text-faintest">—</span>
        {reserved ? <StateTag cell={cell} /> : <DeployHere cell={cell} basePath={basePath} />}
      </span>
    );
  }

  const dot = {
    current: 'bg-ok',
    behind: 'bg-accent',
    failed: 'bg-err',
    deploying: 'bg-info',
  }[cell.state];

  const body = (
    <span className="flex items-center gap-2">
      <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${dot}`} aria-hidden />
      <span className={`font-mono text-ui-sm ${cell.state === 'failed' ? 'text-err' : 'text-ink'}`}>
        {cell.version ?? '—'}
      </span>
      {/* "current" is left unsaid: the dot and the legend already carry it,
          and a tag on every healthy cell would bury the ones that need
          reading. */}
      {(cell.state !== 'current' || reserved) && <StateTag cell={cell} />}
    </span>
  );

  return (
    <span className="group/cell flex items-center gap-2">
      {cell.deployId ? (
        <Link to={`${basePath}/deploys/${cell.deployId}`} className="hover:underline">
          {body}
        </Link>
      ) : (
        body
      )}
      {(cell.state === 'behind' || cell.state === 'failed') && !reserved && <DeployHere cell={cell} basePath={basePath} />}
    </span>
  );
}

/** The word for a cell's state, with the reason behind it on hover. */
function StateTag({ cell }: { cell: Cell }) {
  const state = cellStateTag(cell);
  if (!state) return null;
  return (
    <span title={cellTitle(cell)}>
      <Tag color={state.color}>{state.label}</Tag>
    </span>
  );
}

/**
 * A fixed part's targets with open values, as one line: how many, and whether
 * any is failing or deploying, which is what someone scanning the grid needs
 * to know about previews. The list itself is the Open Values tab's job.
 */
function OpenCell({ summary, basePath }: { summary: OpenSummary; basePath: string }) {
  const dot = summary.failing > 0 ? 'bg-err' : summary.deploying > 0 ? 'bg-info' : summary.count > 0 ? 'bg-ok' : 'bg-faintest';
  return (
    <Link to={`${basePath}/open-values`} className="flex items-center gap-2 hover:underline">
      <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${dot}`} aria-hidden />
      <span className="text-ui-sm text-dim">{summary.label}</span>
      {summary.failing > 0 && <Tag color="text-err-text">{summary.failing} failed</Tag>}
      {summary.deploying > 0 && <Tag color="text-info-text">{summary.deploying} deploying</Tag>}
    </Link>
  );
}

/**
 * Turns a cell into a starting point for a deploy, which is what makes the
 * matrix a place to act from rather than only a report.
 */
function DeployHere({ cell, basePath }: { cell: Cell; basePath: string }) {
  const params = new URLSearchParams({ target: targetKey(cell.target) });
  if (cell.upgradeVersionId) params.set('version', cell.upgradeVersionId);

  return (
    <Link
      to={`${basePath}/new-deploy?${params.toString()}`}
      className="whitespace-nowrap text-ui-xs text-faint opacity-0 transition-opacity hover:text-accent group-hover/cell:opacity-100 focus:opacity-100"
    >
      deploy here
    </Link>
  );
}

function Legend() {
  const items: [string, string][] = [
    ['bg-ok', 'current'],
    ['bg-accent', 'behind'],
    ['bg-err', 'failed'],
    ['bg-faintest', 'not deployed'],
  ];
  return (
    <span className="flex items-center gap-3">
      {items.map(([dot, label]) => (
        <span key={label} className="flex items-center gap-1.5">
          <span className={`h-1.5 w-1.5 rounded-full ${dot}`} aria-hidden />
          <span className="text-ui-xs text-muted">{label}</span>
        </span>
      ))}
    </span>
  );
}

function Panel({ children }: { children: React.ReactNode }) {
  return <section className="overflow-hidden rounded-panel border border-line bg-panel">{children}</section>;
}
