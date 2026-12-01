import { Fragment } from 'react';
import type { TargetVariablesPreviewResponseModel } from '../generated/src/models';
import { targetKey } from './deployTargets';
import {
  newDeployTargetVariables,
  type NewDeployVariableCell,
  type NewDeployVariableSeverity,
} from './newDeployTargetVariables';

/**
 * The target variable values the chosen deploy targets would get, under the
 * target picker of the new-deploy dialog: where "wait, prod gets *that*
 * server?" is cheapest to ask. One target is a list of name and value; several
 * are a table with a row per target. A deploy that will be refused says so,
 * naming the variable, but the Deploy button is left to the preflight check:
 * the deploy's own refusal is the source of truth, and these values were read
 * when the dialog opened.
 *
 * Nothing at all for an application without target variables.
 */

export type NewDeployVariablesState =
  | { status: 'loading' }
  | { status: 'loaded'; preview: TargetVariablesPreviewResponseModel }
  | { status: 'failed'; detail: string };

interface NewDeployVariablesProps {
  state: NewDeployVariablesState | undefined;
  targets: Record<string, string>[];
}

export function NewDeployVariables({ state, targets }: NewDeployVariablesProps) {
  if (!state || state.status === 'loading' || targets.length === 0) return null;

  if (state.status === 'failed') {
    return (
      <p className="mx-5 mb-4 text-ui-sm text-muted" role="status">
        Could not load target variable values: {state.detail}. The deploy still checks them.
      </p>
    );
  }

  const resolved = targets.map((target) => ({ target, result: newDeployTargetVariables(state.preview, target) }));
  if (resolved.every(({ result }) => result.kind === 'none')) return null;

  const unavailable = resolved.flatMap(({ target, result }) =>
    result.kind === 'unavailable' ? [{ target, reason: result.reason }] : [],
  );
  const rows = resolved.flatMap(({ target, result }) =>
    result.kind === 'resolved' ? [{ target, cells: result.cells, refusals: result.refusals }] : [],
  );
  const refused = rows.filter((row) => row.refusals.length > 0);

  return (
    <section className="mx-5 mb-4 flex flex-col gap-2">
      <h4 className="text-ui font-medium text-muted">Target variables</h4>

      {rows.length === 1 && targets.length === 1 && <VariableList cells={rows[0].cells} />}
      {rows.length > 0 && targets.length > 1 && <VariableTable rows={rows} />}

      {unavailable.map(({ target, reason }, i) => (
        <p key={i} className="text-ui-sm text-muted">
          {targets.length > 1 && <span className="font-mono">{targetKey(target)}: </span>}
          Cannot show target variable values: {reason}.
        </p>
      ))}

      {refused.length > 0 && (
        <div className="rounded-panel border border-err-border bg-err-bg p-3 text-ui-sm text-err-text" role="status">
          <p className="font-semibold">
            {targets.length === 1
              ? 'This deploy will be refused'
              : `The deploy to ${refused.length} of these targets will be refused`}
          </p>
          <ul className="mt-1 flex flex-col gap-1">
            {refused.map(({ target, refusals }, i) => (
              <li key={i}>
                {targets.length > 1 && <span className="font-mono">{targetKey(target)} — </span>}
                {refusals.join('; ')}
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}

const severityStyle: Record<NewDeployVariableSeverity, string> = {
  value: 'text-ink',
  secret: 'text-ink',
  empty: 'text-dim italic',
  unread: 'text-faint italic',
  refused: 'text-err-text font-medium',
};

function VariableList({ cells }: { cells: NewDeployVariableCell[] }) {
  return (
    <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 font-mono text-ui-sm">
      {cells.map((cell) => (
        <Fragment key={cell.name}>
          <dt className="text-muted">{cell.name}</dt>
          <dd className={`break-all ${severityStyle[cell.severity]}`} title={cell.title}>
            {cell.text}
          </dd>
        </Fragment>
      ))}
    </dl>
  );
}

function VariableTable({ rows }: { rows: { target: Record<string, string>; cells: NewDeployVariableCell[] }[] }) {
  // Every resolved row has the same variables, in the same order.
  const names = rows[0].cells.map((cell) => cell.name);
  return (
    <div className="max-h-64 overflow-auto rounded-panel border border-line bg-panel">
      <table className="w-full border-collapse font-mono text-ui-sm">
        <thead>
          <tr className="bg-head">
            <th className="border-b border-line-soft px-3 py-1.5 text-left text-ui-2xs font-normal uppercase whitespace-nowrap text-muted">
              target
            </th>
            {names.map((name) => (
              <th
                key={name}
                className="border-b border-line-soft px-3 py-1.5 text-left text-ui-2xs font-normal whitespace-nowrap text-ink"
              >
                {name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map(({ target, cells }) => (
            <tr key={targetKey(target)} className="border-b border-line-soft last:border-b-0">
              <td className="px-3 py-1 whitespace-nowrap text-dim">{targetKey(target)}</td>
              {cells.map((cell) => (
                <td
                  key={cell.name}
                  className={`px-3 py-1 whitespace-nowrap ${severityStyle[cell.severity]}`}
                  title={cell.title}
                >
                  {cell.text}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
