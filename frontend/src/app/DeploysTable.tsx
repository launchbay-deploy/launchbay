import type { ReactNode } from 'react';
import type { ColorOf } from './useValueColors';
import { Link } from 'react-router-dom';
import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react';
import { Ellipsis, RotateCcw, ScrollText, Trash2 } from 'lucide-react';
import type { DeployListResponseModel } from '../generated/src/models';
import { DeployListResponseModelStatusEnum } from '../generated/src/models';
import { StatusBadge, isLive } from '../components/UI/StatusBadge';
import { ValueChip } from '../components/UI/ValueChip';
import { duration, timeAgo } from '../utils/datetime';
import { busyTargets, holdLabel, holdTitle, targetHold, type DeployLike, type TargetHold } from './deployTargets';
import { RolloutTag } from './RolloutTag';
import { deployedBy } from './deployedBy';
import { ForcedTag } from './ForcedTag';

/**
 * A list of deploys, at the density the design draws.
 *
 * One component for both places that list deploys - the overview's recent ten
 * and the Deploys tab's full history - because they are the same table and had
 * drifted into looking like different products: one row here was three rows
 * tall on the tab, with the whole header repeated for every version.
 *
 * A deploy says what it did, what it deployed, where, how long it took, who
 * asked, and when. Anything more belongs on the deploy itself.
 */

interface DeploysTableProps {
  deploys: DeployListResponseModel[];
  colorOf: ColorOf;
  basePath: string;
  /** Shown in place of rows when there are none. */
  empty: ReactNode;
  /**
   * Deletes a deploy record. The row menu offers Delete only when this is
   * given: the overview is a window on recent deploys, and pruning the
   * history is the Deploys tab's job.
   */
  onDelete?: (deploy: DeployListResponseModel) => void;
  /** The deploy targets a rollout has locked (see `lockedTargets`); none when left out. */
  locked?: Map<string, string>;
  /**
   * The deploys that say which targets are busy, when the rows are only some
   * of them: a filtered list can leave out the very deploy that is running on
   * a row's target. Defaults to the rows.
   */
  inFlight?: DeployLike[];
}

const NOTHING_LOCKED = new Map<string, string>();

export function DeploysTable({ deploys, colorOf, basePath, empty, onDelete, locked, inFlight }: DeploysTableProps) {
  // Worked out once for the whole table rather than per row, since every row
  // asks the same question of the same list.
  const busy = busyTargets(inFlight ?? deploys);

  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse">
        <thead>
          <tr className="bg-head">
            <Th className="w-8" />
            <Th>Version</Th>
            <Th>Target</Th>
            <Th>Duration</Th>
            <Th>Triggered by</Th>
            <Th>Started</Th>
            <Th className="w-12" />
          </tr>
        </thead>
        <tbody>
          {deploys.map((deploy) => (
            <tr key={deploy.id} className="border-b border-line-soft last:border-b-0 hover:bg-row-alt">
              <Td>
                <StatusBadge status={deploy.status} />
              </Td>
              <Td>
                <span className="flex items-center gap-1.5">
                  <Link
                    to={`${basePath}/deploys/${deploy.id}`}
                    className="font-mono text-ui-sm text-ink hover:underline"
                  >
                    {deploy.version}
                  </Link>
                  <ForcedTag deploy={deploy} />
                  <RolloutTag deploy={deploy} />
                </span>
              </Td>
              <Td>
                <span className="flex flex-wrap items-center gap-1">
                  {Object.entries(deploy.targets ?? {})
                    .sort(([a], [b]) => a.localeCompare(b))
                    .map(([dimension, value]) => (
                      <ValueChip key={dimension} value={value} color={colorOf(dimension, value)} />
                    ))}
                </span>
              </Td>
              <Td>
                <span className="font-mono text-ui-sm text-dim">
                  {isLive(deploy.status) && !deploy.finished
                    ? duration(deploy.started)
                    : duration(deploy.started, deploy.finished)}
                </span>
              </Td>
              <Td>
                <span className="text-ui-sm text-dim">{deployedBy(deploy)}</span>
              </Td>
              <Td>
                <span className="text-ui-sm text-muted">{timeAgo(deploy.started)}</span>
              </Td>
              <Td>
                <DeployRowMenu
                  deploy={deploy}
                  basePath={basePath}
                  hold={targetHold(busy, locked ?? NOTHING_LOCKED, deploy.targets ?? {})}
                  onDelete={onDelete}
                />
              </Td>
            </tr>
          ))}

          {deploys.length === 0 && (
            <tr>
              <td colSpan={7} className="px-4 py-6 text-center text-ui text-muted">
                {empty}
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}

/**
 * Where redeploying a deploy goes: the deploy form, with its version and
 * target filled in. Carried in the address rather than in router state, so the
 * link can be copied, opened in a new tab, and survives a reload.
 */
export function redeployPath(basePath: string, deploy: DeployListResponseModel): string {
  const params = new URLSearchParams({
    version: deploy.version_id,
    target: Object.entries(deploy.targets ?? {})
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => `${key}=${value}`)
      .join(','),
  });
  return `${basePath}/new-deploy?${params.toString()}`;
}

/**
 * What can be done with one deploy: read its log, run it again, or (where the
 * table allows it) delete its record.
 *
 * Running it again is a redeploy when it succeeded and a retry when it did
 * not; either way it opens the deploy form filled in rather than starting a
 * deploy outright. A target that cannot take a deploy right now - one is in
 * flight, or a rollout has it locked - keeps the item but disables it and
 * says why, rather than leave it out and have the menu look different for no
 * visible reason.
 */
function DeployRowMenu({
  deploy,
  basePath,
  hold,
  onDelete,
}: {
  deploy: DeployListResponseModel;
  basePath: string;
  hold: TargetHold | undefined;
  onDelete?: (deploy: DeployListResponseModel) => void;
}) {
  const again = deploy.status === DeployListResponseModelStatusEnum.Success ? 'Redeploy' : 'Retry';
  const item = 'flex w-full items-center gap-2 rounded-ui px-2 py-1.5 text-left text-ui';
  const enabled = `${item} text-dim data-[focus]:bg-hover data-[focus]:text-ink`;

  return (
    <Menu as="div" className="flex justify-end">
      <MenuButton
        className="rounded-ui p-1 text-faint-2 hover:text-ink data-[open]:bg-hover data-[open]:text-ink"
        aria-label={`Actions for ${deploy.version}`}
        title="Actions"
      >
        <Ellipsis size={13} />
      </MenuButton>
      <MenuItems
        anchor="bottom end"
        className="z-50 w-[200px] rounded-ui-lg border border-line bg-panel p-1 shadow-menu focus:outline-none [--anchor-gap:4px]"
      >
        <MenuItem>
          <Link to={`${basePath}/deploys/${deploy.id}`} className={enabled}>
            <ScrollText size={13} className="text-faint" />
            View log
          </Link>
        </MenuItem>
        {hold ? (
          // A button rather than a link: a disabled item still follows an
          // anchor's href when clicked.
          <MenuItem disabled>
            <button type="button" disabled className={`${item} cursor-not-allowed text-faintest`} title={holdTitle(hold)}>
              <RotateCcw size={13} />
              <span className="flex-1">{again}</span>
              <span className="text-ui-xs">{holdLabel(hold)}</span>
            </button>
          </MenuItem>
        ) : (
          <MenuItem>
            <Link
              to={redeployPath(basePath, deploy)}
              className={enabled}
              title={again === 'Redeploy' ? 'Deploy this version to this target again' : 'Try this deploy again'}
            >
              <RotateCcw size={13} className="text-faint" />
              {again}
            </Link>
          </MenuItem>
        )}
        {onDelete && (
          <MenuItem>
            <button
              type="button"
              onClick={() => onDelete(deploy)}
              className={`${enabled} data-[focus]:text-err-text`}
              title="Delete this deploy record"
            >
              <Trash2 size={13} className="text-faint" />
              Delete
            </button>
          </MenuItem>
        )}
      </MenuItems>
    </Menu>
  );
}

function Th({ children, className = '' }: { children?: ReactNode; className?: string }) {
  return (
    <th
      className={`border-b border-line-soft px-4 py-2 text-left font-mono text-ui-2xs font-normal uppercase text-muted ${className}`}
    >
      {children}
    </th>
  );
}

function Td({ children }: { children?: ReactNode }) {
  return <td className="px-4 py-2 align-middle">{children}</td>;
}
