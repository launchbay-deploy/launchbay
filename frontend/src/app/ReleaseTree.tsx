import type { ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDate, formatDateTime } from '../utils/datetime';
import { layoutReleaseTree, TREE_GEOMETRY } from './releaseTreeLayout';

/**
 * The release tree: the application's release versions along a baseline,
 * newest on the left, with each pre-release line rising from its base release
 * and angling into its dot. Geometry comes from layoutReleaseTree; this only
 * draws it. Lines and the baseline are SVG; dots and text are positioned HTML,
 * so they can become controls and carry value chips beside them.
 *
 * The chart keeps its natural width and the card scrolls sideways on narrow
 * screens rather than squashing it.
 */
export function ReleaseTree({ tree }: { tree: ReleaseTreeDetailResponseModel }) {
  const { settings } = useUserSettings();
  const layout = layoutReleaseTree(tree);
  const { PAD, LABEL_ANGLE, LABEL_LINE, AXIS_HALF } = TREE_GEOMETRY;

  if (layout.columns.length === 0) {
    return (
      <section aria-label="Release tree" className="rounded-panel border border-line bg-panel px-5 py-8 text-center text-ui text-muted">
        No release versions yet. The tree shows versions that parse as semver once the version prefix is removed.
      </section>
    );
  }

  return (
    <section aria-label="Release tree" className="overflow-x-auto rounded-panel border border-line bg-panel">
      <div className="relative" style={{ width: layout.width, height: layout.height }}>
        <div className="absolute text-ui-xs uppercase tracking-[0.08em] text-dim-2" style={{ left: PAD, top: 14 }}>
          Release versions · newest on the left
        </div>

        <svg aria-hidden="true" className="absolute inset-0" width={layout.width} height={layout.height}>
          {layout.lines.map((line) => (
            <polyline
              key={line.key}
              points={line.path.map((p) => `${p.x},${p.y}`).join(' ')}
              fill="none"
              stroke="var(--color-faintest-2)"
              strokeWidth={2}
              strokeLinejoin="round"
            />
          ))}
          <line
            x1={PAD}
            x2={layout.width - PAD}
            y1={layout.baselineY}
            y2={layout.baselineY}
            stroke="var(--color-ink)"
            strokeWidth={2}
          />
        </svg>

        {layout.lines.map((line) => (
          <div
            key={line.key}
            title={`Pre-release line ${line.name || '(unnamed)'} of ${line.releaseVersion}, newest build ${line.label.text}`}
            className="absolute whitespace-nowrap px-0.5 font-mono text-[11px] text-dim-2"
            style={{
              left: line.label.x,
              top: line.label.y,
              lineHeight: `${LABEL_LINE}px`,
              transformOrigin: '0 100%',
              transform: `rotate(-${LABEL_ANGLE}deg)`,
            }}
          >
            {line.label.text}
          </div>
        ))}

        {layout.columns.map((column) => (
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
          const title = column.released
            ? [
                `${column.version}, released ${formatDateTime(column.releasedAt, settings)}`,
                ...(column.metadataVariants.length ? [`Also released as ${column.metadataVariants.join(', ')}`] : []),
              ].join('\n')
            : `${column.version}, never released: pre-release lines branch from it`;
          return (
            <Dot key={column.version} x={column.x} y={layout.baselineY} size={16} title={title} hollow={!column.released} />
          );
        })}

        {layout.lines.flatMap((line) =>
          line.builds.map((build) => (
            <Dot
              key={build.id}
              x={build.x}
              y={build.y}
              size={12}
              title={`${build.version}, built ${formatDateTime(build.createdAt, settings)}`}
            />
          )),
        )}
      </div>
    </section>
  );
}

function Dot({ x, y, size, title, hollow = false }: { x: number; y: number; size: number; title: string; hollow?: boolean }) {
  return (
    <span
      role="img"
      aria-label={title}
      title={title}
      className={`absolute box-border block rounded-full ${hollow ? 'border-2 border-dashed border-faint-2 bg-panel' : 'bg-faintest'}`}
      style={{ left: x - size / 2, top: y - size / 2, width: size, height: size }}
    />
  );
}
