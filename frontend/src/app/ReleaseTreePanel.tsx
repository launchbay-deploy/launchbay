import type { ReactNode } from 'react';
import { Link } from 'react-router-dom';
import type { ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDateTime } from '../utils/datetime';
import { ValueChip } from '../components/UI/ValueChip';
import { buttonClassName } from '../components/UI/Button';
import { resolveSelection, selectionChoices, type TreeSelection } from './releaseTreeSelection';
import { ConflictMark } from './ReleaseTree';
import { InfoLink } from './InfoLink';
import { infoLink } from './infoUrl';
import { sortedTargets } from './releaseTreeTargets';
import type { ColorOf } from './useValueColors';

/**
 * The selected version under the release tree: when it was built, the base
 * release it branches from, the release version it will become, the deploy
 * targets it is live on, its value for the shading key when one is set, the
 * release it became by the linkage key, a link to more about it by the info
 * URL key, the
 * versions it is in a linkage conflict with, the versions to move to next,
 * and a way into the
 * deploy dialog with it chosen.
 *
 * The deploy dialog is the one the application overview opens at its
 * new-deploy route; linking there with ?version=<id> opens it with this
 * version chosen, the way a redeploy does.
 */
export function SelectedVersionPanel({
  tree,
  selection,
  colorOf,
  deployPath,
  onSelect,
}: {
  tree: ReleaseTreeDetailResponseModel;
  selection: TreeSelection;
  colorOf: ColorOf;
  /** The application's new-deploy route. */
  deployPath: string;
  onSelect: (version: string) => void;
}) {
  const { settings } = useUserSettings();
  const choices = selectionChoices(tree, selection);
  // A version the linkage names is pickable when the tree as loaded draws it.
  const linked = (version: string) => <VersionLink version={version} onTree={resolveSelection(tree, version) !== undefined} onSelect={onSelect} />;
  const kind =
    selection.kind === 'pre-release'
      ? `pre-release · line ${selection.lineName || '(unnamed)'}`
      : selection.kind === 'release'
        ? 'release version'
        : 'never released · pre-release lines branch from it';

  return (
    <section aria-label="Selected version" className="flex min-w-0 flex-[999_1_560px] flex-col gap-3.5 rounded-panel border border-line bg-panel px-5 py-[18px]">
      <div className="flex flex-wrap items-baseline gap-3">
        <h2 className="m-0 break-all font-mono text-[18px] font-medium text-ink">{selection.version}</h2>
        <span className="text-ui-sm text-dim">{kind}</span>
      </div>

      <dl className="m-0 grid grid-cols-[repeat(auto-fit,minmax(140px,1fr))] gap-3">
        <Fact term="Built">{selection.kind === 'never-released' ? '—' : formatDateTime(selection.createdAt, settings)}</Fact>
        <Fact term="Base release">
          {selection.kind !== 'pre-release' ? '—' : (selection.baseRelease ?? <span className="font-sans text-dim-2">none, nothing released before</span>)}
        </Fact>
        <Fact term="Becomes">{selection.kind === 'pre-release' ? selection.becomes : '—'}</Fact>
        {tree.linkage_key && (
          <Fact term="Became">{selection.kind === 'pre-release' && selection.became ? linked(selection.became) : '—'}</Fact>
        )}
        <Fact term="Deployed to" mono={false}>
          {selection.liveOn.length === 0 ? (
            <span className="text-dim-2">Not deployed</span>
          ) : (
            <span className="flex flex-col items-start gap-1">
              {sortedTargets(selection.liveOn).map((target) => (
                <span key={target.map(({ dimension, value }) => `${dimension}=${value}`).join(',')} className="flex gap-[3px]">
                  {target.map(({ dimension, value }) => (
                    <ValueChip key={dimension} value={value} color={colorOf(dimension, value)} />
                  ))}
                </span>
              ))}
            </span>
          )}
        </Fact>
        {infoLink(selection.infoUrl) && (
          <Fact term="Info" mono={false}>
            <InfoLink url={selection.infoUrl} />
          </Fact>
        )}
        {tree.shading_key && (
          <Fact term={tree.shading_key}>
            {selection.kind === 'never-released' ? '—' : (selection.shade ?? <span className="font-sans text-dim-2">not set</span>)}
          </Fact>
        )}
      </dl>

      {selection.conflicts.length > 0 && (
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 rounded-ui border border-err-border bg-err-bg px-3 py-2 text-ui-sm text-err-text">
          <ConflictMark />
          <span>
            Shares its <span className="font-mono">{tree.linkage_key}</span> value with
          </span>
          {selection.conflicts.map((version, i) => (
            <span key={version} className="font-mono">
              {linked(version)}
              {i < selection.conflicts.length - 1 ? ',' : ''}
            </span>
          ))}
        </div>
      )}

      {choices.versions.length > 0 && (
        <div>
          <div className="mb-2 text-ui-xs uppercase tracking-[0.06em] text-dim-2">{choices.title}</div>
          <div className="flex flex-wrap gap-1.5">
            {choices.versions.map(({ version, selected }) => (
              <button
                key={version}
                type="button"
                aria-pressed={selected}
                onClick={() => onSelect(version)}
                className={`rounded-ui border px-[9px] py-[5px] font-mono text-ui-sm text-ink transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-accent ${
                  selected ? 'border-ink bg-chip' : 'border-line bg-panel hover:bg-hover'
                }`}
              >
                {version}
              </button>
            ))}
          </div>
        </div>
      )}

      {selection.kind !== 'never-released' && (
        <div className="flex flex-wrap gap-2">
          <Link to={`${deployPath}?${new URLSearchParams({ version: selection.id }).toString()}`} className={buttonClassName('primary', 'lg')}>
            Deploy this version…
          </Link>
        </div>
      )}
    </section>
  );
}

/**
 * A version named by the linkage, as a button that selects it when the tree
 * as loaded draws it, plain text when it is on another page.
 */
function VersionLink({ version, onTree, onSelect }: { version: string; onTree: boolean; onSelect: (version: string) => void }) {
  if (!onTree) {
    return (
      <span title="Not on this page of the tree">
        {version}
      </span>
    );
  }
  return (
    <button
      type="button"
      onClick={() => onSelect(version)}
      className="cursor-pointer rounded-ui p-0 font-mono text-ink underline decoration-dotted underline-offset-2 hover:decoration-solid focus:outline-none focus-visible:ring-2 focus-visible:ring-accent"
    >
      {version}
    </button>
  );
}

function Fact({ term, mono = true, children }: { term: string; mono?: boolean; children: ReactNode }) {
  return (
    <div>
      <dt className="text-ui-xs uppercase tracking-[0.06em] text-dim-2">{term}</dt>
      <dd className={`m-0 mt-1 text-ui text-ink ${mono ? 'font-mono' : ''}`}>{children}</dd>
    </div>
  );
}

/** What each mark on the release tree means. */
export function ReleaseTreeLegend({ shadingKey, linkageKey, start = false }: { shadingKey?: string; linkageKey?: string; start?: boolean }) {
  return (
    <section aria-label="Legend" className="flex flex-[1_1_240px] flex-col gap-3 rounded-panel border border-line bg-panel px-5 py-[18px] text-ui text-dim">
      <h2 className="m-0 text-ui font-semibold text-ink">Reading the tree</h2>
      <LegendItem
        mark={
          <svg width="18" height="20" viewBox="0 0 18 20">
            <rect x="2.5" y="0.5" width="13" height="6" rx="2" fill="var(--color-panel)" stroke="var(--color-faintest-2)" />
            <line x1="9" y1="7" x2="9" y2="12" stroke="var(--color-accent)" strokeOpacity={0.4} strokeWidth={1.5} />
            <circle cx="9" cy="14" r="5" fill="var(--color-accent)" />
          </svg>
        }
      >
        Live on a deploy target, linked to its box along the top
      </LegendItem>
      <LegendItem mark={<span className="h-3 w-3 rounded-full bg-faintest" />}>Built, not deployed</LegendItem>
      <LegendItem mark={<span className="h-3 w-3 rounded-full bg-dim" />}>Same pre-release line as the selection, on any base release</LegendItem>
      <LegendItem mark={<span className="box-border h-3 w-3 rounded-full border-2 border-dashed border-faint-2" />}>Base release that was never released</LegendItem>
      {start && (
        <LegendItem mark={<span className="box-border h-3 w-3 rounded-full border-2 border-dashed border-faint-2" />}>
          Unlabelled, at the right end: the start, nothing released before. Pre-release lines of a first release rise from it
        </LegendItem>
      )}
      <LegendItem mark={<span className="w-[18px] border-t-2 border-dashed border-faint-2" />}>
        Releases left out before a release outside the window that is still live
      </LegendItem>
      <LegendItem mark={<span className="h-3.5 border-l-2 border-dashed border-faint-2" />}>
        <span className="italic">+N older lines</span>: pre-release lines with no build in 14 days and none live, folded; click to show them
      </LegendItem>
      {shadingKey && (
        <LegendItem mark={<span className="h-3 w-[18px] rounded-[4px] bg-[var(--color-shade-1)]" />}>
          Shaded area: versions with the same <span className="font-mono">{shadingKey}</span> value, labelled with it. No value, no
          shading
        </LegendItem>
      )}
      {linkageKey && (
        <>
          <LegendItem
            mark={
              <svg width="18" height="12" viewBox="0 0 18 12">
                <path d="M1 6 H17" stroke="var(--color-faint-2)" strokeWidth={1.5} strokeDasharray="4 4" strokeLinecap="round" />
              </svg>
            }
          >
            The build that became the release: the two versions with the same <span className="font-mono">{linkageKey}</span> value
          </LegendItem>
          <LegendItem mark={<ConflictMark />}>
            Shares its <span className="font-mono">{linkageKey}</span> value with another release, or with two versions or more: not linked
          </LegendItem>
        </>
      )}
      <p className="m-0 text-ui-sm leading-normal text-dim-2">
        The line along the bottom is the release versions, newest on the left. Each pre-release line branches from its base release, the
        release before the one it will become, its builds stacked oldest at the bottom. It shows up to six releases at a time, as many
        as fit: older and newer ones are a click away at either end of the line.
      </p>
    </section>
  );
}

function LegendItem({ mark, children }: { mark: ReactNode; children: ReactNode }) {
  return (
    <div className="flex items-center gap-2.5">
      <span aria-hidden="true" className="flex w-[18px] flex-none justify-center">
        {mark}
      </span>
      <span>{children}</span>
    </div>
  );
}
