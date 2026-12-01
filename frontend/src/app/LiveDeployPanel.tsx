import { useEffect, useState } from 'react';
import type { ColorOf } from './useValueColors';
import { Link } from 'react-router-dom';
import { ArrowRight, Check, ChevronDown, ChevronLeft, ChevronRight, Timer, X } from 'lucide-react';
import { deploysApi } from '../api/config';
import type {
  DeployDetailResponseModel,
  DeployListResponseModel,
  DeployStepResponseModel,
  RolloutDetailResponseModel,
} from '../generated/src/models';
import { ValueChip } from '../components/UI/ValueChip';
import { isQueued } from '../components/UI/StatusBadge';
import { duration } from '../utils/datetime';
import { readApiError } from '../utils/apiError';
import { deployedBy } from './deployedBy';
import { ForcedTag } from './ForcedTag';
import { RolloutStatus } from './RolloutStatus';
import { RolloutTag } from './RolloutTag';

/** How often a running deploy's steps are re-read. */
const POLL_MS = 5000;

interface LiveDeployPanelProps {
  /** Deploys that have not finished, newest first. */
  live: DeployListResponseModel[];
  /** The rollouts worth showing: the ones that have not ended, and one that just has. */
  rollouts: RolloutDetailResponseModel[];
  orgId: string;
  appGroupId: string;
  applicationId: string;
  colorOf: ColorOf;
  basePath: string;
  onChanged: () => void;
}

/**
 * What this application is doing right now.
 *
 * The column stays whether or not anything is running. It appearing and
 * disappearing would move the deploy matrix sideways every time a deploy
 * starts, which is exactly when someone is looking at it.
 */
export function LiveDeployPanel({
  live,
  rollouts,
  orgId,
  appGroupId,
  applicationId,
  colorOf,
  basePath,
  onChanged,
}: LiveDeployPanelProps) {
  const working = live.filter((deploy) => !isQueued(deploy.status));
  const queued = live.filter((deploy) => isQueued(deploy.status));

  const [index, setIndex] = useState(0);
  const current = working[Math.min(index, working.length - 1)];

  // Staying on the same deploy as the list changes underneath matters more
  // than staying at the same position: finishing one deploy should not silently
  // move you onto another one's steps.
  useEffect(() => {
    if (index > 0 && index >= working.length) setIndex(Math.max(0, working.length - 1));
  }, [working.length, index]);

  return (
    <aside className="flex w-full shrink-0 flex-col border-l border-line bg-panel xl:w-[340px]">
      <header className="flex items-center gap-2 border-b border-line px-4 py-3">
        <h2 className="text-ui font-semibold text-ink">Live deploy</h2>
        {current && (
          <span className="flex items-center gap-1.5 rounded-full bg-info-bg px-2 py-0.5">
            <span className="h-1.5 w-1.5 rounded-full bg-info" aria-hidden />
            <span className="text-ui-xs font-medium text-info-text">{current.status}</span>
          </span>
        )}
        <span className="flex-1" />
        {working.length > 1 && (
          <span className="flex items-center gap-1.5">
            <span className="font-mono text-ui-xs text-muted">
              {index + 1} of {working.length}
            </span>
            <PageButton label="Previous deploy" onClick={() => setIndex((i) => Math.max(0, i - 1))} disabled={index === 0}>
              <ChevronLeft size={12} />
            </PageButton>
            <PageButton
              label="Next deploy"
              onClick={() => setIndex((i) => Math.min(working.length - 1, i + 1))}
              disabled={index >= working.length - 1}
            >
              <ChevronRight size={12} />
            </PageButton>
          </span>
        )}
      </header>

      {/* A rollout above the deploys it is making: what is being rolled out,
          then what is deploying right now. */}
      {rollouts.map((rollout) => (
        <RolloutStatus
          key={rollout.id}
          rollout={rollout}
          orgId={orgId}
          appGroupId={appGroupId}
          applicationId={applicationId}
          colorOf={colorOf}
          onChanged={onChanged}
        />
      ))}

      {current ? (
        <LiveDeploy
          deploy={current}
          orgId={orgId}
          appGroupId={appGroupId}
          applicationId={applicationId}
          colorOf={colorOf}
          basePath={basePath}
          onChanged={onChanged}
        />
      ) : (
        <p className="px-4 py-6 text-ui text-muted">Nothing is deploying.</p>
      )}

      <div className="flex items-center gap-2 border-b border-t border-line-soft bg-head px-4 py-2">
        <span className="font-mono text-ui-2xs uppercase text-dim-2">Queue</span>
        <span className="flex-1" />
        <span className="font-mono text-ui-xs text-muted">
          {queued.length === 0 ? 'empty' : `${queued.length} waiting`}
        </span>
      </div>

      {queued.map((deploy) => (
        <Link
          key={deploy.id}
          to={`${basePath}/deploys/${deploy.id}`}
          className="flex items-center gap-2.5 border-b border-line-soft px-4 py-2.5 hover:bg-hover"
        >
          <Timer size={13} className="shrink-0 text-muted" />
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="font-mono text-[11px] text-dim">
              {deploy.version}
              {`  ·  ${deployedBy(deploy)}`} <ForcedTag deploy={deploy} />
            </span>
            <span className="flex flex-wrap items-center gap-1">
              {Object.entries(deploy.targets ?? {})
                .sort(([a], [b]) => a.localeCompare(b))
                .map(([dimension, value]) => (
                  <ValueChip key={dimension} value={value} color={colorOf(dimension, value)} />
                ))}
            </span>
          </span>
        </Link>
      ))}

      <div className="flex-1" />
    </aside>
  );
}

function LiveDeploy({
  deploy,
  orgId,
  appGroupId,
  applicationId,
  colorOf,
  basePath,
  onChanged,
}: {
  deploy: DeployListResponseModel;
  orgId: string;
  appGroupId: string;
  applicationId: string;
  colorOf: ColorOf;
  basePath: string;
  onChanged: () => void;
}) {
  const [detail, setDetail] = useState<DeployDetailResponseModel | undefined>();
  const [cancelling, setCancelling] = useState(false);
  const [confirmHard, setConfirmHard] = useState(false);
  const [error, setError] = useState<string | undefined>();

  // The steps are the point of this panel, and they only arrive on the deploy's
  // own detail. Polled rather than pushed: the only push channel is the log
  // stream, which carries lines and not step state.
  useEffect(() => {
    let cancelled = false;
    setDetail(undefined);

    const read = async () => {
      try {
        const next = await deploysApi.getDeploy({ orgId, appGroupId, applicationId, deployId: deploy.id });
        if (!cancelled) setDetail(next);
      } catch {
        // Keep whatever was last shown. A failed poll is not worth replacing a
        // working panel with an error.
      }
    };

    void read();
    const timer = setInterval(read, POLL_MS);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [orgId, appGroupId, applicationId, deploy.id]);

  const cancel = async (mode: 'soft' | 'hard') => {
    setCancelling(true);
    setError(undefined);
    try {
      await deploysApi.cancelDeploy({
        orgId,
        appGroupId,
        applicationId,
        deployId: deploy.id,
        cancelDeployRequestModel: { mode },
      });
      setConfirmHard(false);
      onChanged();
    } catch (err) {
      setError(await readApiError(err, 'The server refused to stop it.'));
    } finally {
      setCancelling(false);
    }
  };

  const steps = detail?.steps ?? [];

  return (
    <>
      <div className="flex flex-col gap-2 border-b border-line-soft px-4 py-3">
        <div className="flex flex-wrap items-center gap-1.5">
          <Link to={`${basePath}/deploys/${deploy.id}`} className="font-mono text-ui-lg font-medium text-ink hover:underline">
            {deploy.version}
          </Link>
          <ForcedTag deploy={deploy} />
          <RolloutTag deploy={deploy} />
          <ArrowRight size={13} className="text-faint-2" />
          {Object.entries(deploy.targets ?? {})
            .sort(([a], [b]) => a.localeCompare(b))
            .map(([dimension, value]) => (
              <ValueChip key={dimension} value={value} color={colorOf(dimension, value)} />
            ))}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <Kv label="ran" value={duration(deploy.started)} />
          <Kv label="steps" value={steps.length ? `${steps.filter((s) => s.status === 'success').length}/${steps.length}` : '—'} />
          <span className="flex-1" />

          {/* Abort asks the deploy to stop after the step it is on. Killing it
              mid-step can leave whatever that step started half-done, so the
              hard version is one confirmation further away. */}
          {!confirmHard ? (
            <span className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => void cancel('soft')}
                disabled={cancelling}
                className="h-[22px] rounded-ui border border-err-border bg-err-bg px-2 text-[11px] font-medium text-err-text hover:brightness-95 disabled:opacity-60"
              >
                {cancelling ? 'Aborting…' : 'Abort'}
              </button>
              <button
                type="button"
                onClick={() => setConfirmHard(true)}
                disabled={cancelling}
                className="h-[22px] rounded-ui px-1 text-[11px] text-faint hover:text-err-text disabled:opacity-60"
                title="Stop immediately, without letting the current step finish"
              >
                force
              </button>
            </span>
          ) : (
            <span className="flex items-center gap-1">
              <span className="text-[11px] text-muted">Stop mid-step?</span>
              <button
                type="button"
                onClick={() => void cancel('hard')}
                disabled={cancelling}
                className="h-[22px] rounded-ui border border-err-border bg-err-bg px-2 text-[11px] font-medium text-err-text hover:brightness-95"
              >
                Force stop
              </button>
              <button
                type="button"
                onClick={() => setConfirmHard(false)}
                className="h-[22px] rounded-ui px-1 text-[11px] text-faint hover:text-ink"
              >
                no
              </button>
            </span>
          )}
        </div>

        {error && (
          <p role="alert" className="text-ui-sm text-err-text">
            Could not stop this deploy. {error}
          </p>
        )}
      </div>

      <div className="flex flex-col px-4 py-2">
        {steps.length === 0 && (
          <p className="py-1 text-ui-sm text-muted">
            {detail ? 'This deploy has no steps yet.' : 'Loading steps…'}
          </p>
        )}
        {groupByHook(steps).map((hook) => (
          <Hook key={hook.name} hook={hook} />
        ))}
      </div>
    </>
  );
}

/** The hooks a deploy runs, in the order it runs them. */
const HOOK_ORDER = ['pre', 'execute', 'post', 'onFailure'] as const;

interface HookGroup {
  name: string;
  steps: DeployStepResponseModel[];
  /** What this hook is doing, as the header's right-hand line. */
  state: string;
  tone: string;
  /** Open by default: the hook with work in it. */
  open: boolean;
}

/**
 * A deploy's steps, grouped the way the deploy runs them.
 *
 * Which hook is running is most of what "where has this got to" means, and a
 * flat list loses it: a deploy whose onFailure hook is working reads the same
 * as one making normal progress. A hook with nothing to do is collapsed rather
 * than hidden, because "post ran nothing" and "post is not in this sequence"
 * are different facts and both are worth being able to see.
 */
function groupByHook(steps: DeployStepResponseModel[]): HookGroup[] {
  const byHook = new Map<string, DeployStepResponseModel[]>();
  for (const step of steps) {
    const list = byHook.get(step.hook) ?? [];
    list.push(step);
    byHook.set(step.hook, list);
  }

  // Any hook the API named that this list does not know about still shows,
  // after the ones it does.
  const names = [
    ...HOOK_ORDER.filter((name) => byHook.has(name)),
    ...[...byHook.keys()].filter((name) => !HOOK_ORDER.includes(name as never)),
  ];

  return names.map((name) => {
    const hookSteps = byHook.get(name) ?? [];
    const done = hookSteps.filter((s) => s.status === 'success').length;
    const running = hookSteps.some((s) => s.status === 'running');
    const failed = hookSteps.some((s) => s.status === 'failure');
    const started = hookSteps.some((s) => s.started_at);
    const allSkipped = hookSteps.length > 0 && hookSteps.every((s) => s.status === 'skipped');

    let state: string;
    let tone = 'text-faint-2';
    if (hookSteps.length === 0) {
      state = 'skipped · no steps';
    } else if (running) {
      state = `running · ${done + 1} of ${hookSteps.length}`;
      tone = 'text-info';
    } else if (failed) {
      state = `failed · ${done} of ${hookSteps.length}`;
      tone = 'text-err-text';
    } else if (allSkipped) {
      state = `skipped · ${hookSteps.length} step${hookSteps.length === 1 ? '' : 's'}`;
    } else if (done === hookSteps.length) {
      state = `done · ${done} of ${hookSteps.length}`;
      tone = 'text-ok-text';
    } else if (!started) {
      state = `not run · ${hookSteps.length} step${hookSteps.length === 1 ? '' : 's'}`;
    } else {
      state = `pending · ${done} of ${hookSteps.length}`;
    }

    return {
      name,
      steps: hookSteps,
      state,
      tone,
      // Everything except the hooks that did nothing and are not going to.
      open: hookSteps.length > 0 && !allSkipped && started,
    };
  });
}

function Hook({ hook }: { hook: HookGroup }) {
  const [open, setOpen] = useState(hook.open);
  // A hook that starts working while you are looking at it opens itself.
  const [wasOpen, setWasOpen] = useState(hook.open);
  if (hook.open && !wasOpen) {
    setWasOpen(true);
    setOpen(true);
  }

  const Chevron = open ? ChevronDown : ChevronRight;
  const empty = hook.steps.length === 0;

  return (
    <div className="flex flex-col">
      <button
        type="button"
        onClick={() => !empty && setOpen(!open)}
        disabled={empty}
        aria-expanded={empty ? undefined : open}
        className="flex h-[26px] items-center gap-1.5 text-left disabled:cursor-default"
      >
        <Chevron size={11} className={empty ? 'text-faintest' : 'text-faint-2'} />
        <span className={`font-mono text-ui-2xs uppercase ${open ? 'text-dim-2' : 'text-faint-2'}`}>
          {hook.name}
        </span>
        <span className="flex-1" />
        <span className={`text-ui-xs ${hook.tone}`}>{hook.state}</span>
      </button>

      {open &&
        hook.steps.map((step, i) => (
          <Step key={step.id} step={step} last={i === hook.steps.length - 1} />
        ))}
    </div>
  );
}

function Step({ step, last }: { step: DeployStepResponseModel; last: boolean }) {
  const done = step.status === 'success';
  const failed = step.status === 'failure';
  const running = step.status === 'running';
  const skipped = step.status === 'skipped';

  return (
    <li className="flex gap-2.5">
      <span className="flex w-4 shrink-0 flex-col items-center">
        {done ? (
          <span className="flex h-3 w-3 items-center justify-center rounded-full bg-ok">
            <Check size={8} strokeWidth={3} className="text-check-ink" />
          </span>
        ) : failed ? (
          <span className="flex h-3 w-3 items-center justify-center rounded-full bg-err">
            <X size={8} strokeWidth={3} className="text-check-ink" />
          </span>
        ) : running ? (
          <span className="h-3 w-3 rounded-full bg-info" />
        ) : (
          <span className="h-2 w-2 rounded-full border border-faintest-2 bg-chip" />
        )}
        {!last && <span className="w-px flex-1 bg-line" />}
      </span>

      <span className={`flex min-w-0 flex-1 flex-col gap-0.5 ${last ? '' : 'pb-3'}`}>
        <span className="flex items-baseline gap-2">
          <span className={`truncate text-[12px] ${running ? 'font-semibold text-ink' : skipped ? 'text-muted' : 'text-ink'}`}>
            {step.step_name || step.step_type}
          </span>
          <span className="flex-1" />
          <span className="shrink-0 font-mono text-ui-xs text-faint-2">
            {step.started_at ? duration(step.started_at, step.completed_at) : '—'}
          </span>
        </span>
        {failed && step.error_message && (
          <span className="truncate font-mono text-ui-xs text-err-text" title={step.error_message}>
            {step.error_message}
          </span>
        )}
        {!failed && (skipped || (!step.started_at && !done)) && (
          <span className="font-mono text-ui-xs text-faintest">{skipped ? 'skipped' : 'waiting'}</span>
        )}
      </span>
    </li>
  );
}

function Kv({ label, value }: { label: string; value: string }) {
  return (
    <span className="flex items-center gap-1.5">
      <span className="text-[11px] text-faint-2">{label}</span>
      <span className="font-mono text-[11px] text-dim">{value}</span>
    </span>
  );
}

function PageButton({
  children,
  label,
  onClick,
  disabled,
}: {
  children: React.ReactNode;
  label: string;
  onClick: () => void;
  disabled: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-label={label}
      className="flex h-[22px] w-[22px] items-center justify-center rounded-ui border border-line bg-panel-2 text-dim hover:bg-hover disabled:opacity-40"
    >
      {children}
    </button>
  );
}
