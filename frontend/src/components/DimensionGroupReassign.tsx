import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { applicationsApi, dimensionGroupsApi } from '../api/config';
import { responseDetail, responseStatus } from '../api/responseStatus';
import type {
  ApplicationDetailResponseModel,
  DimensionGroupListResponseModel,
  ReassignDimensionGroupPreviewResponseModel,
} from '../generated/src/models';
import { canReassign, formatTarget, plural, strandedTargetVariableEntry, strandsNothing } from '../app/reassignPreview';
import { Button } from './UI/Button';
import { Modal } from './UI/Modal';
import { Select } from './UI/Select';

interface Props {
  orgId: string;
  orgSlug: string;
  appGroupId: string;
  application: ApplicationDetailResponseModel;
  /**
   * The ETag of the application's settings as the page loaded them.
   * Reassigning changes the application, so it is refused when someone else
   * has changed it since.
   */
  etag: string | null;
  /** Called with the application as it is after a reassign, and its new ETag. */
  onReassigned: (application: ApplicationDetailResponseModel, etag: string | null) => void;
}

/**
 * Reassigning an application's dimension group: pointing it at a different
 * group, and nothing else. Deploys, live versions, deployment rules and target
 * variable entries stay exactly as they are, so the dialog shows what the new
 * group would leave stranded before anything is changed. See Reassign in
 * backend/CONTEXT.md.
 */
export default function DimensionGroupReassign({ orgId, orgSlug, appGroupId, application, etag, onReassigned }: Props) {
  const [groups, setGroups] = useState<DimensionGroupListResponseModel[]>([]);
  const [selected, setSelected] = useState<string>('');
  const [open, setOpen] = useState(false);
  const [preview, setPreview] = useState<ReassignDimensionGroupPreviewResponseModel | null>(null);
  const [loadingPreview, setLoadingPreview] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string>('');

  useEffect(() => {
    dimensionGroupsApi
      .listDimensionGroups({ orgId })
      .then(setGroups)
      .catch(async (err) => setError(await responseDetail(err)));
  }, [orgId]);

  const current = groups.find((g) => g.id === application.dimension_group_id);
  const target = groups.find((g) => g.id === selected);
  const others = groups.filter((g) => g.id !== application.dimension_group_id);
  const appPath = `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${application.id}`;

  const openPreview = async () => {
    if (!selected) return;
    setOpen(true);
    setPreview(null);
    setError('');
    setLoadingPreview(true);
    try {
      setPreview(
        await applicationsApi.previewReassignDimensionGroup({
          orgId,
          appGroupId,
          applicationId: application.id,
          dimensionGroupId: selected,
        }),
      );
    } catch (err) {
      setError(await responseDetail(err));
    } finally {
      setLoadingPreview(false);
    }
  };

  const close = () => {
    if (submitting) return;
    setOpen(false);
    setError('');
  };

  const confirm = async () => {
    setSubmitting(true);
    setError('');
    try {
      const response = await applicationsApi.reassignDimensionGroupRaw({
        orgId,
        appGroupId,
        applicationId: application.id,
        ifMatch: etag ?? undefined,
        reassignDimensionGroupRequestModel: { dimension_group_id: selected },
      });
      const updated = await response.value();
      setOpen(false);
      setSelected('');
      onReassigned(updated, response.raw.headers.get('ETag'));
    } catch (err) {
      setError(
        responseStatus(err) === 412
          ? 'Someone else changed this application after you opened it, so it was not reassigned. Reload the page to see their changes, then try again.'
          : await responseDetail(err),
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="mb-8">
      <h2 className="text-ui-lg font-semibold text-ink mb-1">Dimension Group</h2>
      <p className="text-ui text-muted mb-3">
        Uses <span className="font-medium text-ink">{current?.name ?? '…'}</span>. Reassigning to another group changes
        which deploy targets are valid for this application and nothing else: deploy history, live versions,
        deployment rules, target variables and secrets are left as they are.
      </p>

      <div className="flex items-end gap-2 max-w-xl">
        <Select
          label="Reassign to"
          value={selected}
          onChange={(e) => setSelected(e.target.value)}
          disabled={others.length === 0}
        >
          <option value="">{others.length === 0 ? 'No other dimension groups' : 'Choose a dimension group'}</option>
          {others.map((g) => (
            <option key={g.id} value={g.id}>
              {g.name}
            </option>
          ))}
        </Select>
        <Button variant="secondary" onClick={openPreview} disabled={!selected}>
          Review…
        </Button>
      </div>

      <Modal
        open={open}
        onClose={close}
        title="Reassign dimension group"
        subtitle={`${current?.name ?? ''} → ${target?.name ?? ''}`}
        width="max-w-[640px]"
        footer={
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={close} disabled={submitting}>
              Cancel
            </Button>
            <Button onClick={confirm} disabled={!preview || !canReassign(preview) || submitting} isLoading={submitting}>
              Reassign
            </Button>
          </div>
        }
      >
        <div className="px-5 py-4 text-ui text-ink space-y-4">
          {loadingPreview && <p className="text-muted">Working out what would change…</p>}
          {error && <p className="text-err-text">{error}</p>}

          {preview && (preview.blocking_deploys?.length ?? 0) > 0 && (
            <section className="rounded-ui-lg border border-err-border bg-err-bg p-3">
              <p className="font-medium text-err-text mb-1">
                {plural(preview.blocking_deploys!.length, 'deploy')} ha{preview.blocking_deploys!.length === 1 ? 's' : 've'}{' '}
                not finished. Reassigning is not possible until {preview.blocking_deploys!.length === 1 ? 'it has' : 'they have'}.
              </p>
              <ul className="space-y-0.5">
                {preview.blocking_deploys!.map((d) => (
                  <li key={d.deploy_id}>
                    <Link className="underline" to={`${appPath}/deploys/${d.deploy_id}`}>
                      {d.version} to {formatTarget(d.dimensions)}
                    </Link>{' '}
                    <span className="text-muted">({d.status})</span>
                  </li>
                ))}
              </ul>
            </section>
          )}

          {preview && !preview.unchanged && strandsNothing(preview) && (
            <p>Nothing would become invalid. Every deploy target this application has used is permitted by the new group.</p>
          )}

          {preview && preview.invalid_deploy_count > 0 && (
            <section>
              <p className="font-medium mb-1">
                {plural(preview.invalid_deploy_count, 'deploy')} would be to deploy targets the new group does not
                permit:
              </p>
              <ul className="font-mono text-ui-sm text-dim space-y-0.5">
                {preview.invalid_combinations.map((c) => (
                  <li key={formatTarget(c)}>{formatTarget(c)}</li>
                ))}
              </ul>
              <p className="text-muted mt-1">
                They stay in the deploy history as invalid combinations. Nothing can deploy to those targets again
                unless the application is reassigned back.
              </p>
            </section>
          )}

          {preview && (preview.invalid_live_versions?.length ?? 0) > 0 && (
            <section>
              <p className="font-medium mb-1">Live versions on those targets:</p>
              <ul className="font-mono text-ui-sm text-dim space-y-0.5">
                {preview.invalid_live_versions.map((v) => (
                  <li key={formatTarget(v.dimensions)}>
                    {v.version} on {formatTarget(v.dimensions)}
                  </li>
                ))}
              </ul>
            </section>
          )}

          {preview && (preview.deployment_rules?.length ?? 0) > 0 && (
            <section>
              <p className="font-medium mb-1">Deployment rules that would match nothing it declares:</p>
              <ul className="space-y-0.5">
                {preview.deployment_rules.map((r) => (
                  <li key={r.index}>
                    <span className="font-medium">{r.name || `Rule ${r.index + 1}`}</span>{' '}
                    <span className="text-muted">— {r.reason}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}

          {preview && (preview.deploy_freezes?.length ?? 0) > 0 && (
            <section>
              <p className="font-medium mb-1">Deploy freezes that would no longer freeze all they name:</p>
              <ul className="space-y-0.5">
                {preview.deploy_freezes.map((f) => (
                  <li key={f.id}>
                    <span className="font-medium">{f.freeze_reason}</span>{' '}
                    <span className="text-muted">— {f.reason}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}

          {preview && (preview.target_variables?.length ?? 0) > 0 && (
            <section>
              <p className="font-medium mb-1">Target variable entries that would match nothing it declares:</p>
              <ul className="space-y-0.5">
                {preview.target_variables.map((v) => (
                  <li key={`${v.name}:${v.entry}`}>
                    <span className="font-mono">{strandedTargetVariableEntry(v)}</span>{' '}
                    <span className="text-muted">— {v.reason}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}

          {preview && (preview.step_sequence_references?.length ?? 0) > 0 && (
            <section>
              <p className="font-medium mb-1">
                Step sequence reads of a dimension it does not declare (deploys are refused until they are changed):
              </p>
              <ul className="space-y-0.5">
                {preview.step_sequence_references.map((r) => (
                  <li key={`${r.location}:${r.reference}`}>
                    <span className="font-mono">{`{{ ${r.reference} }}`}</span>{' '}
                    <span className="text-muted">
                      in {r.location} — {r.reason}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          )}

          {preview && !strandsNothing(preview) && canReassign(preview) && (
            <p className="text-muted">These are warnings. Nothing listed here is changed or deleted.</p>
          )}
        </div>
      </Modal>
    </div>
  );
}
