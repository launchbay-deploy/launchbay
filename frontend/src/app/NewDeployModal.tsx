import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { ColorOf } from './useValueColors';
import { Info, Rocket } from 'lucide-react';
import { applicationsApi, deploysApi, versionsApi, rolloutsApi } from '../api/config';
import type {
  ApplicationDetailResponseModel,
  DeployListResponseModel,
  OpenValueListResponseModel,
  VersionListResponseModel,
  DeploymentRefusal,
} from '../generated/src/models';
import { Modal } from '../components/UI/Modal';
import { Button } from '../components/UI/Button';
import { Tag } from '../components/UI/Tag';
import { valueColorTextClass } from '../components/UI/ValueChip';
import { readApiError } from '../utils/apiError';
import { responseDetail } from '../api/responseStatus';
import { freezeTitle } from './deployFreezes';
import { applicationHolds, busyTargets, liveDeploysKey, targetHold, targetKey } from './deployTargets';
import { rememberRolloutMode, rememberedRolloutMode, type RolloutMode } from './rollout';
import { RolloutModeChoice } from './RolloutModeChoice';
import { buildMatrix, canDeploy } from './matrixModel';
import { blockedTargets, checkTargets, refusalsByCell, withRefusals } from './requirementRefusals';
import { refusedOnlyByRequirements, rulesToForce } from './forcedDeploys';
import { TargetPicker } from './TargetPicker';
import { VersionChooser } from './VersionChooser';
import { classifyVersions, liveVersionIds, versionTypeIsSemver } from './versionTags';
import { summarise, tallyDimension } from './targetSelection';
import { NewDeployVariables, type NewDeployVariablesState } from './NewDeployVariables';
import { OpenValueFields } from './OpenValueFields';
import { RotationChoiceField } from './RotationChoiceField';
import {
  collapseRotating,
  nextValuePicks,
  offeredValues,
  rotationTargets,
  splitRotating,
  tallyTargets,
  type Preflighted,
  type RotationChoice,
} from './rotationChoice';
import {
  completeTargets,
  allOpenDimensions,
  openDimensionsByTarget,
  openDimensionsToFill,
  openValueProblemFor,
  splitTarget,
  type OpenDimensionsByTarget,
} from './openTargets';

/**
 * Starting a deploy, over the application it deploys.
 *
 * The version goes to a set of targets picked on the same grid the page behind
 * shows them on. The old form asked for a set of values per dimension and
 * deployed the product of them, which could not say "these six" - the normal
 * shape of rolling a release forward, and the shape the matrix already draws.
 *
 * A target an open dimension applies to is picked by its fixed part, such as
 * dev, and the dialog then asks for the open value, such as the branch: one of
 * the application's active values or a new one. Every chosen target taking
 * that dimension gets the same value.
 *
 * One deploy is created per target. The server takes them one at a time; there
 * is no batch endpoint and a partial failure is worth seeing as such.
 */

interface NewDeployModalProps {
  open: boolean;
  onClose: () => void;
  application: ApplicationDetailResponseModel;
  combinations: Record<string, string>[];
  dimensions: string[];
  deploys: DeployListResponseModel[];
  /** The open dimensions applying to each combination that takes any. */
  openDimensions: OpenDimensionsByTarget;
  /** The application's open values, offered for the open dimensions. */
  openValues: OpenValueListResponseModel[];
  /** The dimension group's rotating dimension, when it has one. */
  rotatingDimension?: string;
  /** Recent versions, for the tags on the version chips. */
  versions: VersionListResponseModel[];
  colorOf: ColorOf;
  orgId: string;
  appGroupId: string;
  applicationId: string;
  /**
   * What is being deployed, under the title: the application, its group and
   * its dimension group. Composed by the caller, which is where the names of
   * the other two live.
   */
  subtitle?: string;
  /** How many steps a deploy of this application runs. */
  stepCount?: number;
  /** A target and a version to start from, when opened from a cell or a row. */
  prefill?: { target?: string; version?: string };
  /** Called after deploys have been created, to re-read what is running. */
  onDeployed: () => void | Promise<void>;
}

export function NewDeployModal({
  open,
  onClose,
  application,
  combinations,
  dimensions,
  deploys,
  openDimensions,
  openValues,
  rotatingDimension,
  versions,
  colorOf,
  orgId,
  appGroupId,
  applicationId,
  subtitle,
  stepCount,
  prefill,
  onDeployed,
}: NewDeployModalProps) {
  const [version, setVersion] = useState<VersionListResponseModel | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  /** The value chosen or typed for each open dimension, untrimmed. */
  const [openChoice, setOpenChoice] = useState<Record<string, string>>({});
  /** How the rotating dimension of the chosen targets is filled in. */
  const [rotationChoice, setRotationChoice] = useState<RotationChoice>({ kind: 'next' });
  /** What preflight said about each target it checked, by the target as sent. */
  const [preflighted, setPreflighted] = useState<Map<string, Preflighted>>(new Map());
  const [invalid, setInvalid] = useState<{ target: Record<string, string>; reasons: string[] }[]>([]);
  /** What preflight said the deployment requirements refuse, across the targets it checked. */
  const [preflightRefusals, setPreflightRefusals] = useState<DeploymentRefusal[]>([]);
  /** Why the deploy is forced, when the selection takes in blocked targets. */
  const [forceReason, setForceReason] = useState('');
  /**
   * The version and targets the preflight result on hand actually describes.
   * A flag saying "checking" is not enough: between a box being ticked and the
   * debounced check starting, no request is in flight and the last result is
   * about a different selection, so a flag would read as checked and let the
   * deploy through unexamined.
   */
  const [checkedKey, setCheckedKey] = useState<string | undefined>();
  const [submitting, setSubmitting] = useState(false);
  // How a deploy to several targets goes: the same choice, remembered in the
  // same place, as "deploy to all" on the overview.
  const [rolloutMode, setRolloutMode] = useState<RolloutMode>(() => rememberedRolloutMode(applicationId));
  const chooseRolloutMode = (mode: RolloutMode) => {
    setRolloutMode(mode);
    rememberRolloutMode(applicationId, mode);
  };
  const [error, setError] = useState<string | undefined>();
  /** A version named in the link that no longer exists. */
  const [prefillVersionGone, setPrefillVersionGone] = useState(false);

  // The grid lists a target with a rotating dimension once, without it: its
  // slot is chosen beside the grid. Open dimensions are worked out for the
  // targets as the grid lists them.
  const grid = useMemo(
    () =>
      collapseRotating(
        combinations,
        combinations.map((combination) => openDimensions.get(targetKey(combination)) ?? null),
        rotatingDimension,
      ),
    [combinations, openDimensions, rotatingDimension],
  );
  const gridOpenDimensions = useMemo(
    () => (rotatingDimension ? openDimensionsByTarget(grid.combinations, grid.openDimensions) : openDimensions),
    [grid, openDimensions, rotatingDimension],
  );
  const gridDimensions = useMemo(
    () => (rotatingDimension ? dimensions.filter((dimension) => dimension !== rotatingDimension) : dimensions),
    [dimensions, rotatingDimension],
  );

  const gridModel = useMemo(
    () =>
      buildMatrix({
        application,
        combinations: grid.combinations,
        dimensions: gridDimensions,
        deploys,
        openDimensions: gridOpenDimensions,
        rotating: rotatingDimension ? { dimension: rotatingDimension, slots: grid.slots } : undefined,
      }),
    [application, grid, gridDimensions, deploys, gridOpenDimensions, rotatingDimension],
  );

  // Which targets the chosen version's deployment requirements refuse. The
  // API judges every target in the grid, as creating a deploy would; until it
  // answers for this version, nothing is marked.
  const [refusals, setRefusals] = useState<{ versionId: string; byCell: Map<string, DeploymentRefusal[]> }>();
  const [refusalsError, setRefusalsError] = useState<string>();
  const gridTargets = useMemo(() => checkTargets(gridModel), [gridModel]);
  const gridTargetsKey = gridTargets.map(targetKey).sort().join(';');
  useEffect(() => {
    if (!open || !version || gridTargets.length === 0) return;
    setRefusalsError(undefined);
    let current = true;
    applicationsApi
      .checkDeploymentRequirements({
        orgId,
        appGroupId,
        applicationId,
        versionId: version.id,
        deploymentRequirementsCheckRequestModel: { targets: gridTargets },
      })
      .then((res) => {
        if (!current) return;
        setRefusals({ versionId: version.id, byCell: refusalsByCell(gridModel, res.targets) });
        setRefusalsError(undefined);
      })
      .catch(async (err) => {
        // Preflight still refuses a blocked target once it is ticked, but the
        // grid can no longer say which are blocked, so it says that instead.
        if (current) setRefusalsError(await readApiError(err));
      });
    return () => {
      current = false;
    };
    // gridTargetsKey stands in for gridTargets, rebuilt with every model.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, version?.id, gridTargetsKey, orgId, appGroupId, applicationId]);

  const model = useMemo(
    () =>
      refusals && refusals.versionId === version?.id
        ? withRefusals(gridModel, refusals.byCell, { forcible: application.allow_forced_deploys })
        : gridModel,
    [gridModel, refusals, version?.id, application.allow_forced_deploys],
  );

  const blocked = useMemo(() => blockedTargets(model), [model]);
  const grouping = tallyDimension(model);
  const summary = summarise(model, selected, version?.version, grouping);

  // The targets the chosen version is an available upgrade for, which is what
  // "everything behind" means and where a cell's own version comes from.
  const upgradeTargets = useMemo(
    () =>
      (application.available_upgrades ?? []).find((u) => u.version_id === version?.id)
        ?.dimension_combinations ?? [],
    [application, version],
  );

  const tags = useMemo(
    () =>
      classifyVersions({
        versions: versions.map((v) => ({ id: v.id, version: v.version })),
        latestVersionId: application.latest_version?.version_id,
        liveVersionIds: liveVersionIds(application.current_deployed_versions),
        usesSemver: versionTypeIsSemver(application),
      }),
    [versions, application],
  );

  // Opening fresh each time: a selection left over from a dialog that was
  // closed is not something anyone is still holding in their head.
  const wasOpen = useRef(false);
  useEffect(() => {
    if (open && !wasOpen.current) {
      setSelected(new Set());
      setForceReason('');
      setOpenChoice({});
      setRotationChoice({ kind: 'next' });
      setPreflighted(new Map());
      setVersion(null);
      setInvalid([]);
      setCheckedKey(undefined);
      setPrefillVersionGone(false);
      setError(undefined);
      // The dialog stays mounted between uses, and a deploy that went through
      // closes it without clearing this; left set, the next opening would
      // have the deploy button disabled until the page was reloaded.
      setSubmitting(false);
    }
    wasOpen.current = open;
  }, [open]);

  // The saved target variables, resolved by the API for every valid
  // combination, read once when the dialog opens rather than per tick: the
  // chosen targets only pick rows out of it. A failure is a quiet note, since
  // the deploy checks them itself.
  const [variablesState, setVariablesState] = useState<NewDeployVariablesState | undefined>();
  useEffect(() => {
    if (!open) {
      setVariablesState(undefined);
      return;
    }
    let cancelled = false;
    setVariablesState({ status: 'loading' });
    applicationsApi
      .getTargetVariables({ orgId, appGroupId, applicationId })
      .then((saved) =>
        applicationsApi.previewTargetVariables({
          orgId,
          appGroupId,
          applicationId,
          replaceTargetVariablesRequestModel: { variables: saved.variables ?? [] },
        }),
      )
      .then((preview) => {
        if (!cancelled) setVariablesState({ status: 'loaded', preview });
      })
      .catch(async (err) => {
        const detail = await responseDetail(err);
        if (!cancelled) setVariablesState({ status: 'failed', detail });
      });
    return () => {
      cancelled = true;
    };
  }, [open, orgId, appGroupId, applicationId]);

  // Opened from a matrix cell or an upgrades row: that target, and usually the
  // version it is behind on.
  const prefillTarget = prefill?.target;
  const prefillVersion = prefill?.version;
  const prefilled = useRef<string | undefined>();
  useEffect(() => {
    if (!open) {
      prefilled.current = undefined;
      return;
    }

    // The open dimensions arrive with the combinations, which may be after the
    // dialog opens, and a target with an open value can only be split once
    // they have.
    const token = `${prefillTarget ?? ''}|${prefillVersion ?? ''}|${gridOpenDimensions.size}|${grid.slots.size}`;
    if (prefilled.current === token) return;
    prefilled.current = token;

    if (prefillTarget) {
      const { fixed, values } = splitTarget(parseTarget(prefillTarget), gridOpenDimensions);
      // A link naming a slot, such as a redeploy, picks the target with that
      // slot chosen.
      const { target, slot } = splitRotating(fixed, rotatingDimension, grid.slots);
      setSelected(new Set([targetKey(target)]));
      setOpenChoice(values);
      if (slot) setRotationChoice({ kind: 'value', value: slot });
    }
    if (!prefillVersion) return;
    setPrefillVersionGone(false);

    versionsApi
      .getVersion({ orgId, appGroupId, applicationId, versionId: prefillVersion })
      .then((detail) =>
        setVersion({
          id: detail.id,
          version: detail.version,
          created_at: detail.created_at,
          draft: detail.draft,
        }),
      )
      .catch(() => {
        // The version in the link is gone. Say so, so that the newest version
        // is offered instead rather than the dialog sitting with a target
        // ticked and no version it will admit to having.
        setPrefillVersionGone(true);
      });
  }, [open, prefillTarget, prefillVersion, gridOpenDimensions, grid, rotatingDimension, orgId, appGroupId, applicationId]);

  // Nothing in the link says which version, so start on the newest one. It is
  // what almost every deploy is of, and until there is a version nothing in the
  // grid can be ticked at all, which reads as a broken dialog rather than a
  // first step.
  const latestId = application.latest_version?.version_id;
  useEffect(() => {
    if (!open || version || !latestId) return;
    if (prefillVersion && !prefillVersionGone) return;
    const latest = versions.find((v) => v.id === latestId);
    if (latest) setVersion(latest);
  }, [open, version, prefillVersion, prefillVersionGone, latestId, versions]);

  // The grid picks fixed parts; each grows the chosen values on the open
  // dimensions it takes.
  const fixedTargets = summary.cells.map((cell) => cell.target);
  const toFill = openDimensionsToFill(fixedTargets, gridOpenDimensions);
  const openValuesReady = toFill.every(
    (dimension) => (openChoice[dimension] ?? '').trim() !== '' && openValueProblemFor(openChoice[dimension], dimension, openValues) === undefined,
  );
  const completed = completeTargets(fixedTargets, gridOpenDimensions, openChoice);
  // Then the rotating dimension: left out for Launchbay to pick, a given
  // value, or every value. A target without it is left alone.
  const offered = offeredValues(fixedTargets, grid.slots);
  const rotating = offered.length > 0;
  const choice: RotationChoice =
    rotationChoice.kind === 'value' && !offered.includes(rotationChoice.value) ? { kind: 'next' } : rotationChoice;
  const openNames = allOpenDimensions(gridOpenDimensions);
  const targets = rotationTargets(completed, rotatingDimension, grid.slots, choice, openNames);
  // The grid can only say a fixed part is busy, never one of its open values,
  // so a branch already being deployed is caught here rather than refused by
  // the server on submit.
  const busy = useMemo(() => busyTargets(deploys), [deploys]);
  // Nor can it say that a rollout has one of them locked, or that a freeze
  // names a slot.
  const holds = useMemo(() => applicationHolds(application), [application]);
  // A target the dialog built, from an open value or a slot, can already
  // have a deploy in flight, which the grid cannot show. Caught here rather
  // than refused by the server on submit.
  const fixedKeys = new Set(fixedTargets.map(targetKey));
  const heldBuiltTargets = openValuesReady
    ? targets
        .filter((target) => !fixedKeys.has(targetKey(target)))
        .flatMap((target) => {
          const hold = targetHold(busy, holds, target);
          return hold ? [{ target, hold }] : [];
        })
    : [];
  // A stable description of the selection, so the preflight effect re-runs when
  // the targets change rather than on every render that rebuilds the array.
  const targetsKey = targets.map(targetKey).sort().join(';');

  // A target can stop being deployable while the dialog is open: a deploy
  // starts on it, or the group's rules change under it. Dropping it from the
  // selection keeps one answer to what is selected - otherwise the grid would
  // draw a ticked box for a target the footer does not count and the deploy
  // will not include, and only "clear selection" could get rid of it.
  const chosenVersion = version?.version;
  useEffect(() => {
    if (!chosenVersion) return;
    // Only targets the grid actually has and refuses. A key with no cell at
    // all is a grid that has not loaded yet as often as it is a bad target
    // from a link, and dropping it would throw away a prefilled selection
    // before the combinations arrive. `summarise` declines to count those.
    const stale = [...selected].filter((key) => {
      const cell = model.cells.get(key);
      return cell !== undefined && !canDeploy(cell, chosenVersion);
    });
    if (stale.length === 0) return;
    setSelected((current) => {
      const next = new Set(current);
      for (const key of stale) next.delete(key);
      return next;
    });
  }, [model, selected, chosenVersion]);

  /**
   * What a preflight result would have to describe to be about this state:
   * the version, the targets, and what is in flight. Preflight's answer can
   * hang on a deploy still running, such as a slot that cannot be picked while
   * a sibling deploys, so a deploy starting or finishing asks it again rather
   * than leaving the dialog on an answer that no longer holds.
   */
  const inFlight = liveDeploysKey(deploys);
  const checkKey = version ? `${version.id}|${targetsKey}|${inFlight}` : undefined;

  // Preflight applies the dimension group's rules without reimplementing them.
  // It creates nothing, so it can run on every change of the selection.
  //
  // Answers are matched against the request that asked for them. Ticking two
  // boxes quickly starts two checks, and the first can come back last; without
  // this the older answer, about a selection that is no longer on screen, would
  // be the one the deploy button believed.
  const latest = useRef(0);
  const check = useCallback(
    async (versionId: string, chosen: Record<string, string>[], key: string) => {
      const id = ++latest.current;
      try {
        const results = await Promise.all(
          chosen.map(async (target) => ({
            target,
            result: (
              await deploysApi.createDeploy({
                orgId,
                appGroupId,
                applicationId,
                createDeployRequestModel: { version_id: versionId, targets: target },
                preflight: true,
              })
            ).preflight!,
          })),
        );
        if (id !== latest.current) return;
        // On an application that allows forcing, a target only the
        // deployment requirements refuse can still be deployed to: forced,
        // with the reason asked for below, rather than invalid.
        const forcible = (result: (typeof results)[number]['result']) =>
          !!application.allow_forced_deploys && refusedOnlyByRequirements(result.errors ?? []);
        setPreflighted(
          new Map(
            results.map(({ target, result }) => [
              targetKey(target),
              {
                picked: result.targets as Record<string, string> | undefined,
                refusal:
                  result.valid || forcible(result) ? undefined : (result.errors ?? []).map((e) => e.error).join('; '),
              },
            ]),
          ),
        );
        setPreflightRefusals(results.flatMap(({ result }) => result.refusals ?? []));
        setInvalid(
          results
            .filter(({ result }) => !result.valid && !forcible(result))
            .map(({ target, result }) => ({
              target,
              reasons: (result.errors ?? []).map((e) => `${e.attribute}: ${e.error}`),
            })),
        );
        setCheckedKey(key);
        setError(undefined);
      } catch (err) {
        if (id !== latest.current) return;
        setError('Could not check these targets. ' + (await readApiError(err)));
        setInvalid([]);
      }
    },
    [orgId, appGroupId, applicationId, application.allow_forced_deploys],
  );

  useEffect(() => {
    if (!open || !version || !checkKey || targets.length === 0 || !openValuesReady) {
      latest.current += 1;
      setInvalid([]);
      setCheckedKey(undefined);
      return;
    }

    // Nothing on hand describes this selection yet, and will not until the
    // debounce elapses and a check comes back. Said before the wait rather
    // than when the request starts, so the button cannot be pressed during it.
    setCheckedKey(undefined);
    const timer = setTimeout(() => void check(version.id, targets, checkKey), 150);
    return () => clearTimeout(timer);
    // targetsKey, inside checkKey, stands in for targets, which is rebuilt on
    // every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, checkKey, check, openValuesReady]);

  const checking = targets.length > 0 && openValuesReady && checkedKey !== checkKey;

  // The deployment rules a deploy of the selection breaks, as the grid and
  // preflight found them. Any at all makes it a forced deploy, which needs a
  // reason.
  const toBreak = rulesToForce({
    allowed: !!application.allow_forced_deploys,
    model,
    selected,
    preflightRefusals: checkedKey === checkKey ? preflightRefusals : [],
  });
  const forcing = toBreak.length > 0;

  // Checked, and checked about this exact selection.
  const canSubmit =
    (!forcing || forceReason.trim() !== '') &&
    !!version &&
    targets.length > 0 &&
    openValuesReady &&
    heldBuiltTargets.length === 0 &&
    invalid.length === 0 &&
    checkedKey === checkKey &&
    !submitting;

  const submit = async () => {
    if (!canSubmit || !version) return;

    setSubmitting(true);
    setError(undefined);
    const force = forcing ? { force: { reason: forceReason.trim() } } : {};
    try {
      if (targets.length === 1) {
        await deploysApi.createDeploy({
          orgId,
          appGroupId,
          applicationId,
          createDeployRequestModel: { version_id: version.id, targets: targets[0], ...force },
        });
      } else {
        // Several targets are a rollout, which the server runs, in the order
        // the grid lists them. A rollout names every value, so a slot left
        // for Launchbay to pick goes as the one preflight said it would pick.
        // The force goes with the rollout: the API sends it with each deploy
        // and marks forced only those whose requirements it set aside.
        await rolloutsApi.createRollout({
          orgId,
          appGroupId,
          applicationId,
          createRolloutRequestModel: {
            version_id: version.id,
            targets: targets.map((target) => preflighted.get(targetKey(target))?.picked ?? target),
            mode: rolloutMode,
            ...force,
          },
        });
      }
      await onDeployed();
      onClose();
    } catch (err) {
      setError('Could not start the deploy. ' + (await readApiError(err)));
      setSubmitting(false);
    }
  };

  // A target leaving its slot to Launchbay has its refusal shown beside the
  // slot choice, so it is not listed again here.
  const leftToPick = new Set(
    rotatingDimension && choice.kind === 'next'
      ? nextValuePicks(targets, rotatingDimension, grid.slots, undefined, openNames).map((pick) => pick.target)
      : [],
  );
  const otherInvalid = invalid.filter(({ target }) => !leftToPick.has(targetKey(target)));

  const typical = typicalDuration(deploys);

  const facts: ReactNode[] = [];
  if (summary.from.length === 1) {
    facts.push(<span className="font-mono">all from {summary.from[0]}</span>);
  } else if (summary.from.length > 1) {
    facts.push(<span className="font-mono">from {summary.from.length} different versions</span>);
  }
  if (stepCount !== undefined && stepCount > 0) {
    facts.push(
      <span>
        {stepCount} step{stepCount === 1 ? '' : 's'} per target{typical ? `, ~${typical} each` : ''}
      </span>,
    );
  }
  if (checking) {
    facts.push(<span>checking {targets.length === 1 ? 'this target' : 'these targets'}…</span>);
  }
  if (summary.blocked > 0) {
    facts.push(
      <span className="flex items-center gap-1.5 text-info-text">
        <Info size={11} />
        {summary.blocked} target{summary.blocked === 1 ? '' : 's'} skipped, deploy in progress
      </span>,
    );
  }

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="New deploy"
      subtitle={subtitle}
      footer={
        <div className="flex items-center gap-3.5">
          <div className="flex min-w-0 flex-col gap-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-ui font-semibold text-ink">
                {targets.length} target{targets.length === 1 ? '' : 's'} selected
              </span>
              {tallyTargets(targets, grouping).map(({ value, count }) => (
                <Tag key={value} color={valueColorTextClass(colorOf(grouping, value))}>
                  {value} <span className="text-muted">×{count}</span>
                </Tag>
              ))}
            </div>

            {/* One line of qualifications, separated by dots. Built as a list
                so that a missing part - no common version, no step count -
                takes its separator with it rather than leaving a stray dot. */}
            <div className="flex flex-wrap items-center gap-2 text-ui-sm text-muted">
              {facts.map((fact, i) => (
                <span key={i} className="flex items-center gap-2">
                  {i > 0 && <span className="text-faintest">·</span>}
                  {fact}
                </span>
              ))}
            </div>
          </div>

          <span className="flex-1" />

          {/* Several targets go as a rollout, and how is the deployer's to
              say. With one target there is nothing to put in order. */}
          {targets.length > 1 && <RolloutModeChoice mode={rolloutMode} onChange={chooseRolloutMode} disabled={submitting} />}

          <Button type="button" variant="secondary" onClick={onClose} disabled={submitting}>
            Cancel
          </Button>
          <Button type="button" onClick={submit} disabled={!canSubmit} isLoading={submitting}>
            <Rocket size={14} />
            {version && targets.length > 0
              ? `${forcing ? 'Force deploy' : 'Deploy'} ${version.version} to ${targets.length} target${targets.length === 1 ? '' : 's'}`
              : 'Deploy'}
          </Button>
        </div>
      }
    >
      <VersionChooser
        orgId={orgId}
        appGroupId={appGroupId}
        applicationId={applicationId}
        value={version}
        onChange={setVersion}
        tags={tags}
        disabled={submitting}
      />

      {dimensions.length === 0 ? (
        <p className="px-5 py-8 text-center text-ui text-muted">
          This application's dimension group has no deploy targets.
        </p>
      ) : (
        <TargetPicker
          model={model}
          version={version?.version}
          selected={selected}
          onChange={setSelected}
          colorOf={colorOf}
          upgradeTargets={upgradeTargets}
          chosen={targets.length}
          eligible={summary.eligible}
        />
      )}

      <OpenValueFields
        dimensions={toFill}
        openValues={openValues}
        values={openChoice}
        onChange={setOpenChoice}
        disabled={submitting}
      />

      {/* Said apart, since what to do about each differs: a deploy finishes
          by itself, a rollout can be stopped, and a freeze is lifted. */}
      {heldBuiltTargets.some(({ hold }) => hold.kind === 'deploying') && (
        <p role="alert" className="mx-5 mb-4 rounded-panel border border-err-border bg-err-bg px-3 py-2 text-ui text-err-text">
          A deploy is already in progress to{' '}
          {heldBuiltTargets
            .filter(({ hold }) => hold.kind === 'deploying')
            .map(({ target }) => targetKey(target))
            .join('; ')}
          . Wait for it to finish, or pick another value.
        </p>
      )}
      {heldBuiltTargets.map(({ target, hold }) =>
        hold.kind === 'frozen' ? (
          <p
            key={targetKey(target)}
            role="alert"
            className="mx-5 mb-4 rounded-panel border border-err-border bg-err-bg px-3 py-2 text-ui text-err-text"
          >
            {targetKey(target)}: {freezeTitle(hold.freeze)}
          </p>
        ) : null,
      )}
      {heldBuiltTargets.some(({ hold }) => hold.kind === 'rollout') && (
        <p role="alert" className="mx-5 mb-4 rounded-panel border border-err-border bg-err-bg px-3 py-2 text-ui text-err-text">
          In rollout:{' '}
          {heldBuiltTargets
            .filter(({ hold }) => hold.kind === 'rollout')
            .map(({ target }) => targetKey(target))
            .join('; ')}
          . A rollout has yet to finish with it, and nothing else can deploy there until it has or is stopped. Pick
          another value.
        </p>
      )}

      {rotating && rotatingDimension && (
        <RotationChoiceField
          dimension={rotatingDimension}
          value={choice}
          offered={offered}
          onChange={setRotationChoice}
          disabled={submitting}
          picks={nextValuePicks(targets, rotatingDimension, grid.slots, checkedKey === checkKey ? preflighted : undefined, openNames)}
        />
      )}

      {/* Until the open values are given, the fixed part stands in: no target
          variable entry names an open value, so the values shown are the same.
          A target leaving its slot to Launchbay shows the slot preflight picked. */}
      <NewDeployVariables
        state={variablesState}
        targets={
          openValuesReady
            ? targets.map(
                (target) => (checkedKey === checkKey ? preflighted.get(targetKey(target))?.picked : undefined) ?? target,
              )
            : fixedTargets
        }
      />

      {otherInvalid.length > 0 && (
        <section className="mx-5 mb-4 flex flex-col gap-2 rounded-panel border border-err-border bg-err-bg p-3">
          <h4 className="text-ui font-semibold text-err-text">
            {otherInvalid.length} of these target{otherInvalid.length === 1 ? '' : 's'} cannot be deployed to
          </h4>
          <ul className="flex flex-col gap-1">
            {otherInvalid.map(({ target, reasons }, i) => (
              <li key={i} className="text-ui-sm text-err-text">
                <span className="font-mono">{targetKey(target)}</span>
                {reasons.length > 0 && <span> — {reasons.join('; ')}</span>}
              </li>
            ))}
          </ul>
        </section>
      )}

      {blocked.length > 0 && (
        <section className="mx-5 mb-4 flex flex-col gap-2 rounded-panel border border-line bg-panel-2 p-3">
          <h4 className="text-ui font-semibold text-ink">
            {blocked.length} target{blocked.length === 1 ? ' is' : 's are'} blocked by deployment rules for {version?.version}
          </h4>
          <ul className="flex flex-col gap-1">
            {blocked.map(({ target, messages }) => (
              <li key={targetKey(target)} className="text-ui-sm text-dim">
                <span className="font-mono">{targetKey(target)}</span> — {messages.join('; ')}
              </li>
            ))}
          </ul>
        </section>
      )}

      {forcing && (
        <section className="mx-5 mb-4 flex flex-col gap-2 rounded-panel border border-err-border bg-err-bg p-3">
          <h4 className="text-ui font-semibold text-err-text">Force deploy past {toBreak.length === 1 ? 'a deployment rule' : 'deployment rules'}</h4>
          <p className="text-ui-sm text-err-text">
            This deploy breaks {toBreak.map((rule) => `'${rule}'`).join(', ')}. It is recorded as forced, with your name and
            the reason.
          </p>
          <label className="flex flex-col gap-1 text-ui-sm text-err-text">
            Reason
            <input
              type="text"
              value={forceReason}
              onChange={(e) => setForceReason(e.target.value)}
              disabled={submitting}
              placeholder="Why this has to go out now"
              className="rounded-lg border-line px-3 py-2 text-ui text-ink focus:border-accent focus:ring-accent"
            />
          </label>
        </section>
      )}

      {refusalsError && (
        <p role="alert" className="mx-5 mb-4 rounded-panel border border-err-border bg-err-bg px-3 py-2 text-ui text-err-text">
          Could not check which targets the deployment rules block: {refusalsError}. A blocked target is still refused
          when it is checked.
        </p>
      )}

      {error && (
        <p
          role="alert"
          className="mx-5 mb-4 rounded-panel border border-err-border bg-err-bg px-3 py-2 text-ui text-err-text"
        >
          {error}
        </p>
      )}
    </Modal>
  );
}

/**
 * How long a deploy of this application usually takes, from the ones already
 * run. The middle of the finished deploys rather than the mean, so that one
 * deploy that sat waiting for an approval does not set the expectation.
 */
function typicalDuration(deploys: DeployListResponseModel[]): string | undefined {
  const seconds = deploys
    .filter((deploy) => deploy.status === 'success' && deploy.finished)
    .map((deploy) => (new Date(deploy.finished!).getTime() - new Date(deploy.started).getTime()) / 1000)
    .filter((s) => s > 0)
    .sort((a, b) => a - b);

  if (seconds.length === 0) return undefined;

  const middle = seconds[Math.floor(seconds.length / 2)];
  const minutes = Math.floor(middle / 60);
  const rest = Math.round(middle % 60);
  return minutes > 0 ? `${minutes}m ${rest}s` : `${rest}s`;
}

/**
 * A deploy target from a link, written the way the rest of the API writes one:
 * `environment=prod,region=us-east`.
 */
function parseTarget(raw: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const pair of raw.split(',')) {
    const at = pair.indexOf('=');
    if (at <= 0) continue;
    out[pair.slice(0, at).trim()] = pair.slice(at + 1).trim();
  }
  return out;
}
