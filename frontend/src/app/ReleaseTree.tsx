import { useEffect, type Ref } from 'react';
import type { ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDate, formatDateTime } from '../utils/datetime';
import { ValueChip } from '../components/UI/ValueChip';
import { Tag } from '../components/UI/Tag';
import { layoutReleaseTree, TREE_GEOMETRY, type LinkageLink } from './releaseTreeLayout';
import { SHADE_GEOMETRY } from './releaseTreeShading';
import { BAND_GEOMETRY, moreText } from './releaseTreeBand';
import { onSelectedLine, type TreeSelection } from './releaseTreeSelection';
import { sortedTargets, targetName } from './releaseTreeTargets';
import type { ColorOf } from './useValueColors';

/**
 * The release tree: the application's release versions along a baseline,
 * newest on the left, with each pre-release line rising from its base release
 * and angling into its dot. Geometry comes from layoutReleaseTree; this only
 * draws it. Lines and the baseline are SVG; dots and text are positioned HTML,
 * so they can become controls.
 *
 * A version live on a deploy target has an accent dot, joined by a faded accent
 * line to its box in the band along the top, which lists each target as a row
 * of value chips, drawn the way the rest of the UI draws a deploy target (see
 * releaseTreeBand). Clicking a box selects its version. A column older than the window is still shown when it holds a live
 * version, after a collapsed gap saying how many releases it leaves out.
 *
 * Pre-release lines with no build in 14 days and none live are folded into a
 * dashed "+N older lines" stub on their base release; its label opens them
 * (expanded holds the columns opened) and folds them again.
 *
 * When there are older release versions, an "N older releases →" control
 * ends the baseline on the right, and when the window is not the newest a
 * "← newer releases" control starts it on the left. Each calls onPage with the
 * before to load, undefined for the first page.
 *
 * Dots and line labels are buttons. Selecting one calls onSelect with the
 * version to select (a label selects its line's newest build); the selected
 * dot gets a ring, and every pre-release line of the selected build's line
 * name is drawn darker and its label bolder, on every base release.
 *
 * With a shading key, versions sharing a value for it sit on one softly
 * tinted area, labelled with the key and value; versions without a value are
 * left unshaded.
 *
 * The tree is fitted to the card before it gets here (see fitReleaseTree),
 * measured through cardRef, and its columns are spread apart to fill the
 * card's width (fillWidth). The card only scrolls sideways when even the
 * newest column does not fit, or when opened folded lines widen it.
 *
 * Line labels are clipped to one length (clipLineLabel) and the chart keeps
 * room above the lines for a label of that length, and for the tallest line
 * any page of it had so far (minBaseline), so paging does not make it jump.
 */
export function ReleaseTree({
  tree,
  colorOf,
  selection,
  onSelect,
  expanded,
  onToggleLines,
  onPage,
  cardRef,
  fillWidth,
  minBaseline,
  onBaseline,
}: {
  tree: ReleaseTreeDetailResponseModel;
  colorOf: ColorOf;
  selection?: TreeSelection;
  onSelect: (version: string) => void;
  /** Versions of the columns whose folded lines are open. */
  expanded: ReadonlySet<string>;
  /** Opens or folds the folded lines of the column of this version. */
  onToggleLines: (column: string) => void;
  onPage: (before: string | undefined) => void;
  /** The card, for measuring the width the tree has. */
  cardRef?: Ref<HTMLElement>;
  /** The card's width, which the columns are spread apart to fill. */
  fillWidth?: number;
  /** The least baseline: the lowest an earlier page had, so paging keeps the height. */
  minBaseline?: number;
  /** Told the baseline the tree is drawn with. */
  onBaseline?: (baselineY: number) => void;
}) {
  const { settings } = useUserSettings();
  const layout = layoutReleaseTree(tree, { expanded, minBaseline, targetWidth: fillWidth });
  useEffect(() => onBaseline?.(layout.baselineY), [layout.baselineY]);
  const { LABEL_ANGLE, LABEL_LINE, AXIS_HALF } = TREE_GEOMETRY;
  const baseline = baselineSegments(layout.baselineStart, layout.baselineEnd, layout.gaps);

  if (layout.columns.length === 0) {
    return (
      <section ref={cardRef} aria-label="Release tree" className="rounded-panel border border-line bg-panel px-5 py-8 text-center text-ui text-muted">
        {tree.newer_releases > 0 ? (
          <>
            No older release versions.{' '}
            <button type="button" className={pageButton} onClick={() => onPage(tree.newer_before)}>
              ← newer releases
            </button>
          </>
        ) : (
          'No release versions yet. The tree shows versions that parse as semver once the version prefix is removed.'
        )}
      </section>
    );
  }

  return (
    <section ref={cardRef} aria-label="Release tree" className="overflow-x-auto rounded-panel border border-line bg-panel">
      <div className="relative" style={{ width: layout.width, height: layout.height }}>
        {layout.shading.flatMap((area) =>
          area.rects.map((r, i) => (
            <div
              key={`${area.key}/${i}`}
              aria-hidden="true"
              className="absolute"
              style={{
                left: r.left,
                top: r.top,
                width: r.right - r.left,
                height: r.bottom - r.top,
                background: `var(--color-shade-${area.tint + 1})`,
                borderRadius: SHADE_GEOMETRY.RADIUS,
              }}
            />
          )),
        )}

        <div className="absolute text-ui-xs uppercase tracking-[0.08em] text-dim-2" style={{ left: TREE_GEOMETRY.PAD, top: 14 }}>
          Release versions · newest on the left{tree.shading_key ? ` · shaded by ${tree.shading_key}` : ''}
        </div>

        <svg aria-hidden="true" className="absolute inset-0" width={layout.width} height={layout.height}>
          {layout.lines.map((line) => {
            const lit = onSelectedLine(selection, line.name);
            return (
              <polyline
                key={line.key}
                points={line.path.map((p) => `${p.x},${p.y}`).join(' ')}
                fill="none"
                stroke={lit ? 'var(--color-dim)' : 'var(--color-faintest-2)'}
                strokeWidth={lit ? 2.5 : 2}
                strokeLinejoin="round"
              />
            );
          })}
          {layout.stubs.map((stub) => (
            <polyline
              key={stub.column}
              points={stub.path.map((p) => `${p.x},${p.y}`).join(' ')}
              fill="none"
              stroke="var(--color-faint-2)"
              strokeWidth={2}
              strokeDasharray="3 4"
              strokeLinejoin="round"
            />
          ))}
          {layout.links.map((link) => {
            const lit = linkLit(selection, link);
            return (
              <polyline
                key={link.key}
                points={link.path.map((p) => `${p.x},${p.y}`).join(' ')}
                fill="none"
                stroke={lit ? 'var(--color-dim)' : 'var(--color-faint-2)'}
                strokeWidth={1.5}
                strokeDasharray="4 4"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            );
          })}
          {layout.boxes.map((box) => (
            <polyline
              key={box.dot}
              points={box.link.map((p) => `${p.x},${p.y}`).join(' ')}
              fill="none"
              stroke="var(--color-accent)"
              strokeOpacity={0.4}
              strokeWidth={1.5}
              strokeLinejoin="round"
            />
          ))}
          {[layout.newer, layout.older].map(
            (page) =>
              page && (
                <line
                  key={page.text}
                  x1={page.x1}
                  x2={page.x2}
                  y1={layout.baselineY}
                  y2={layout.baselineY}
                  stroke="var(--color-faint-2)"
                  strokeWidth={2}
                  strokeDasharray="4 4"
                />
              ),
          )}
          {baseline.map(([x1, x2]) => (
            <line key={x1} x1={x1} x2={x2} y1={layout.baselineY} y2={layout.baselineY} stroke="var(--color-ink)" strokeWidth={2} />
          ))}
          {layout.gaps.map((gap) => (
            <line
              key={gap.x1}
              x1={gap.x1}
              x2={gap.x2}
              y1={layout.baselineY}
              y2={layout.baselineY}
              stroke="var(--color-faint-2)"
              strokeWidth={2}
              strokeDasharray="4 4"
            />
          ))}
        </svg>

        {layout.gaps.map((gap) => (
          <div
            key={gap.x1}
            className="absolute whitespace-nowrap bg-panel px-1 text-center text-ui-xs text-dim-2"
            style={{ left: gap.x1, width: gap.x2 - gap.x1, top: layout.baselineY - 8, lineHeight: '16px' }}
            title={`${gap.hidden} ${gap.hidden === 1 ? 'release' : 'releases'} left out here; a release outside the window is shown because a version on it is live`}
          >
            ⋯ {gap.hidden} {gap.hidden === 1 ? 'release' : 'releases'} ⋯
          </div>
        ))}

        {layout.newer && (
          <button
            type="button"
            className={`absolute ${pageButton}`}
            style={{ left: layout.newer.label.x, top: layout.newer.label.y }}
            onClick={() => onPage(layout.newer?.before)}
            title="Show the release versions newer than these"
          >
            {layout.newer.text}
          </button>
        )}
        {layout.older && (
          <button
            type="button"
            className={`absolute ${pageButton}`}
            style={{ right: layout.width - layout.older.label.x, top: layout.older.label.y }}
            onClick={() => onPage(layout.older?.before)}
            title="Show the release versions older than these"
          >
            {layout.older.text}
          </button>
        )}

        {layout.stubs.map((stub) => (
          <button
            key={stub.column}
            type="button"
            onClick={() => onToggleLines(stub.column)}
            aria-expanded={stub.expanded}
            title={
              stub.expanded
                ? `Fold the pre-release lines of ${stub.column || 'the start'} with no build in 14 days`
                : `${stub.count} pre-release ${stub.count === 1 ? 'line' : 'lines'} of ${stub.column || 'the start'} with no build in 14 days and none live. Show them`
            }
            className="absolute cursor-pointer whitespace-nowrap rounded-chip px-0.5 text-[11px] italic text-dim-2 hover:text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            style={{
              left: stub.label.x,
              top: stub.label.y,
              lineHeight: `${LABEL_LINE}px`,
              transformOrigin: '0 100%',
              transform: `rotate(-${LABEL_ANGLE}deg)`,
            }}
          >
            {stub.label.text}
          </button>
        ))}

        {layout.lines.map((line) => (
          <button
            key={line.key}
            type="button"
            onClick={() => onSelect(line.label.version)}
            aria-pressed={selection?.version === line.label.version}
            title={`Pre-release line ${line.name || '(unnamed)'} of ${line.releaseVersion}, newest build ${line.label.version}`}
            aria-label={`Select ${line.label.version}, the newest build on pre-release line ${line.name || '(unnamed)'} of ${line.releaseVersion}`}
            className={`absolute cursor-pointer whitespace-nowrap rounded-chip px-0.5 font-mono text-[11px] hover:text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-accent ${
              onSelectedLine(selection, line.name) ? 'font-semibold text-ink' : 'text-dim-2'
            }`}
            style={{
              left: line.label.x,
              top: line.label.y,
              lineHeight: `${LABEL_LINE}px`,
              transformOrigin: '0 100%',
              transform: `rotate(-${LABEL_ANGLE}deg)`,
            }}
          >
            {line.label.text}
          </button>
        ))}

        {layout.columns.filter((column) => !column.start).map((column) => (
          <div
            key={column.version}
            className="absolute text-center"
            style={{ left: column.x - AXIS_HALF, top: layout.baselineY + 18, width: AXIS_HALF * 2 }}
          >
            <div className={`truncate font-mono text-[13px] font-medium ${column.released ? 'text-ink' : 'text-dim-2'}`} title={column.version}>
              {column.version}
            </div>
            <div className="mt-0.5 text-ui-xs text-dim-2">
              {column.released ? `released ${formatDate(column.releasedAt, settings)}` : 'never released'}
            </div>
          </div>
        ))}

        {layout.columns.map((column) => {
          if (column.start) {
            return (
              <span
                key="start"
                role="img"
                aria-label="Start: nothing released before"
                title="Start: nothing released before. Pre-release lines of a first release rise from here"
                className="absolute box-border rounded-full border-2 border-dashed border-faint-2 bg-panel"
                style={{ left: column.x - 8, top: layout.baselineY - 8, width: 16, height: 16 }}
              />
            );
          }
          const title = column.released
            ? [
                `${column.version}, released ${formatDateTime(column.releasedAt, settings)}`,
                ...(column.metadataVariants.length ? [`Also released as ${column.metadataVariants.join(', ')}`] : []),
              ].join('\n')
            : `${column.version}, never released: pre-release lines branch from it`;
          const dot = column.releaseId ?? column.version;
          return (
            <Dot
              key={column.version}
              x={column.x}
              y={layout.baselineY}
              size={16}
              title={withConflicts(withTargets(title, column.liveOn), tree.linkage_key, column.conflicts)}
              hollow={!column.released}
              live={column.live}
              conflict={column.conflicts.length > 0}
              selected={selection?.dot === dot}
              onSelect={() => onSelect(column.version)}
            />
          );
        })}

        {layout.lines.flatMap((line) =>
          line.builds.map((build) => (
            <Dot
              key={build.id}
              x={build.x}
              y={build.y}
              size={12}
              title={withConflicts(
                withTargets(`${build.version}, built ${formatDateTime(build.createdAt, settings)}`, build.liveOn),
                tree.linkage_key,
                build.conflicts,
              )}
              live={build.live}
              conflict={build.conflicts.length > 0}
              lit={onSelectedLine(selection, line.name)}
              selected={selection?.dot === build.id}
              onSelect={() => onSelect(build.version)}
            />
          )),
        )}

        {layout.shading.map((area) => (
          <div
            key={area.key}
            className="absolute truncate whitespace-nowrap rounded-chip px-0.5 font-mono text-[11px]"
            title={`Versions with ${tree.shading_key} ${area.value}`}
            style={{
              left: area.label.x,
              top: area.label.y,
              maxWidth: area.underRelease ? area.rects[0].right - area.label.x - 4 : 220,
              lineHeight: `${SHADE_GEOMETRY.LABEL_LINE}px`,
              color: `var(--color-shade-ink-${area.tint + 1})`,
              background: `var(--color-shade-${area.tint + 1})`,
            }}
          >
            <span className="opacity-80">{tree.shading_key}</span> <strong className="font-semibold">{area.value}</strong>
          </div>
        ))}

        {layout.boxes.map((box) => (
          <button
            key={box.dot}
            type="button"
            onClick={() => onSelect(box.version)}
            title={`${box.version} is live on ${box.targets.join(', ')}`}
            aria-label={`Select ${box.version}, live on ${box.targets.join(', ')}`}
            className="absolute box-border flex cursor-pointer flex-col items-start border border-faintest-2 bg-panel focus:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            style={{
              left: box.x,
              top: box.y,
              width: box.width,
              height: box.height,
              padding: BAND_GEOMETRY.BOX_PAD,
              gap: BAND_GEOMETRY.ROW_GAP,
              borderRadius: BAND_GEOMETRY.BOX_RADIUS,
            }}
          >
            {box.rows.map((row) => (
              <span key={row.key} className="flex whitespace-nowrap" style={{ height: BAND_GEOMETRY.ROW, gap: BAND_GEOMETRY.CHIP_GAP }}>
                {row.more ? (
                  <Tag>{moreText(row.more)}</Tag>
                ) : (
                  row.chips.map((chip) => <ValueChip key={chip.dimension} value={chip.value} color={colorOf(chip.dimension, chip.value)} />)
                )}
              </span>
            ))}
          </button>
        ))}
      </div>
    </section>
  );
}

/** A dot's description, naming the deploy targets it is live on. */
function withTargets(title: string, targets: Record<string, string>[]): string {
  if (targets.length === 0) return title;
  return `${title}\nLive on ${sortedTargets(targets).map(targetName).join(', ')}`;
}

/** A dot's description, naming the versions it is in a linkage conflict with. */
function withConflicts(title: string, linkageKey: string | undefined, conflicts: string[]): string {
  if (conflicts.length === 0) return title;
  return `${title}\nShares its ${linkageKey ?? 'linkage'} value with ${conflicts.join(', ')}`;
}

/**
 * Whether the line from a build to the release it became lights up: when
 * either end is selected, or anything on the build's pre-release line.
 */
function linkLit(selection: TreeSelection | undefined, link: LinkageLink): boolean {
  if (!selection) return false;
  if (selection.version === link.build || selection.version === link.release) return true;
  if (selection.kind === 'release' && selection.builtAs === link.build) return true;
  return onSelectedLine(selection, link.lineName);
}

/** The solid stretches of the baseline: from start to end, less the gaps. */
function baselineSegments(start: number, end: number, gaps: { x1: number; x2: number }[]): [number, number][] {
  const segments: [number, number][] = [];
  let from = start;
  for (const gap of gaps) {
    segments.push([from, gap.x1]);
    from = gap.x2;
  }
  segments.push([from, end]);
  return segments;
}

/** A paging control at an end of the baseline. */
const pageButton =
  'cursor-pointer whitespace-nowrap rounded-ui border border-line bg-panel px-2.5 py-1.5 text-ui-sm text-dim transition-colors hover:bg-hover hover:text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-accent';

/** Side of a dot's square hit area, larger than the dot so it is easy to click. */
const HIT = 24;

/**
 * A version on the tree, as a button. Accent when live, darker when on a line
 * of the selected line name, dashed when never released; the selected one
 * gets a ring.
 */
function Dot({
  x,
  y,
  size,
  title,
  hollow = false,
  live = false,
  lit = false,
  selected = false,
  conflict = false,
  onSelect,
}: {
  x: number;
  y: number;
  size: number;
  title: string;
  hollow?: boolean;
  live?: boolean;
  lit?: boolean;
  selected?: boolean;
  /** In a linkage conflict: marked with a warning. */
  conflict?: boolean;
  onSelect: () => void;
}) {
  const fill = hollow
    ? 'border-2 border-dashed border-faint-2 bg-panel'
    : live
      ? 'bg-accent'
      : lit
        ? 'bg-dim'
        : 'bg-faintest';
  const ring = selected ? 'shadow-[0_0_0_3px_var(--color-panel),0_0_0_5px_var(--color-ink)]' : '';
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-label={`Select ${title.replace(/\n/g, '. ')}`}
      aria-pressed={selected}
      title={title}
      className="group absolute flex cursor-pointer items-center justify-center rounded-full p-0 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent"
      style={{ left: x - HIT / 2, top: y - HIT / 2, width: HIT, height: HIT }}
    >
      <span
        aria-hidden="true"
        className={`box-border block rounded-full transition-transform group-hover:scale-125 ${fill} ${ring}`}
        style={{ width: size, height: size }}
      />
      {conflict && <ConflictMark className="absolute right-0 top-0" />}
    </button>
  );
}

/** The warning mark on a version in a linkage conflict, also used in the legend. */
export function ConflictMark({ className = '' }: { className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={`pointer-events-none flex h-[11px] w-[11px] items-center justify-center rounded-full bg-err font-sans text-[9px] font-bold leading-none text-panel ring-2 ring-panel ${className}`}
    >
      !
    </span>
  );
}
