import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { applicationsApi } from '../api/config';
import { responseDetail } from '../api/responseStatus';
import type { OpenValueListResponseModel } from '../generated/src/models';
import { useApplication } from '../app/ApplicationContext';
import type { ColorOf } from '../app/useValueColors';
import { currentVersionLabel, hasOpenDimension, partitionOpenValues, retireBlocker } from '../app/openValues';
import { Button } from '../components/UI/Button';
import { Modal } from '../components/UI/Modal';
import { StatusBadge } from '../components/UI/StatusBadge';
import { ValueChip } from '../components/UI/ValueChip';
import { useOrganization } from '../org/OrganizationContext';
import { timeAgo } from '../utils/datetime';

/**
 * The Open Values tab: the values of the application's open dimensions that
 * something has deployed to, such as its branches. Active ones can be retired,
 * which drops their current version and keeps their deploys; a retired one
 * comes back the next time it is deployed to. See "Retire (an open value)" in
 * backend/CONTEXT.md.
 */
export default function OpenValues() {
  const { orgId, appGroupId, applicationId, dimensionGroup, colorOf } = useApplication();
  const { slug } = useOrganization();
  const basePath = `/orgs/${slug}/application-groups/${appGroupId}/applications/${applicationId}`;

  const [values, setValues] = useState<OpenValueListResponseModel[] | undefined>();
  const [loadError, setLoadError] = useState('');
  const [retiring, setRetiring] = useState<OpenValueListResponseModel | undefined>();
  const [busy, setBusy] = useState(false);
  const [retireError, setRetireError] = useState('');

  const load = useCallback(async () => {
    try {
      setValues(await applicationsApi.listOpenValues({ orgId, appGroupId, applicationId }));
      setLoadError('');
    } catch (err) {
      setLoadError(await responseDetail(err));
    }
  }, [orgId, appGroupId, applicationId]);

  useEffect(() => {
    void load();
  }, [load]);

  const close = () => {
    if (busy) return;
    setRetiring(undefined);
    setRetireError('');
  };

  const confirm = async () => {
    if (!retiring) return;
    setBusy(true);
    setRetireError('');
    try {
      await applicationsApi.retireOpenValue({ orgId, appGroupId, applicationId, openValueId: retiring.id });
      setRetiring(undefined);
    } catch (err) {
      setRetireError(await responseDetail(err));
    } finally {
      setBusy(false);
      // Whether or not it went through, show where things stand now.
      await load();
    }
  };

  if (loadError) {
    return (
      <div className="rounded-panel border border-err-border bg-err-bg px-4 py-3 text-ui text-err-text" role="alert">
        Could not load the open values. {loadError}
      </div>
    );
  }
  if (!values) {
    return <div className="py-8 text-center text-ui text-muted">Loading…</div>;
  }

  const { active, retired } = partitionOpenValues(values);
  const noOpenDimension = dimensionGroup && !hasOpenDimension(dimensionGroup.config);

  return (
    <div className="flex flex-col gap-8">
      <section>
        <h2 className="mb-1 text-ui-lg font-semibold text-ink">Active</h2>
        <p className="mb-3 max-w-2xl text-ui text-muted">
          Values of an open dimension, such as a branch, that something has deployed to. Retiring one removes its
          current version and keeps its deploys; deploying to it again makes it active.
        </p>
        <OpenValuesTable
          values={active}
          colorOf={colorOf}
          basePath={basePath}
          empty={
            noOpenDimension
              ? 'This application’s dimension group has no open dimension.'
              : 'No active open values. Deploying to a new value of an open dimension adds one.'
          }
          action={(value) => {
            const blocker = retireBlocker(value);
            return (
              <Button variant="secondary" onClick={() => setRetiring(value)} disabled={!!blocker} title={blocker}>
                Retire…
              </Button>
            );
          }}
        />
      </section>

      <section>
        <h2 className="mb-3 text-ui-lg font-semibold text-ink">Retired</h2>
        <OpenValuesTable
          values={retired}
          colorOf={colorOf}
          basePath={basePath}
          retiredColumn
          empty="No retired open values."
        />
      </section>

      <Modal
        open={!!retiring}
        onClose={close}
        title="Retire an open value"
        width="max-w-[520px]"
        footer={
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={close} disabled={busy}>
              Cancel
            </Button>
            <Button variant="danger" onClick={confirm} disabled={busy} isLoading={busy}>
              Retire
            </Button>
          </div>
        }
      >
        {retiring && (
          <div className="space-y-3 px-5 py-4 text-ui text-ink">
            <p>
              Retire <span className="font-mono">{retiring.dimension}={retiring.value}</span>? It loses its current
              version on every deploy target carrying it. Its deploys stay in the history, and nothing runs against
              the infrastructure.
            </p>
            <p className="text-muted">Deploying to it again makes it active.</p>
            {retireError && <p className="text-err-text">{retireError}</p>}
          </div>
        )}
      </Modal>
    </div>
  );
}

interface OpenValuesTableProps {
  values: OpenValueListResponseModel[];
  colorOf: ColorOf;
  basePath: string;
  empty: ReactNode;
  /** Show when each value was retired. */
  retiredColumn?: boolean;
  action?: (value: OpenValueListResponseModel) => ReactNode;
}

function OpenValuesTable({ values, colorOf, basePath, empty, retiredColumn, action }: OpenValuesTableProps) {
  const columns = 4 + (retiredColumn ? 1 : 0) + (action ? 1 : 0);
  return (
    <div className="overflow-x-auto rounded-panel border border-line">
      <table className="w-full border-collapse">
        <thead>
          <tr className="bg-head">
            <Th>Value</Th>
            <Th>Current version</Th>
            <Th>Last deploy</Th>
            <Th>First deployed</Th>
            {retiredColumn && <Th>Retired</Th>}
            {action && <Th className="w-24" />}
          </tr>
        </thead>
        <tbody>
          {values.map((value) => (
            <tr key={value.id} className="border-b border-line-soft last:border-b-0 hover:bg-row-alt">
              <Td>
                <span className="flex items-center gap-1.5">
                  <span className="font-mono text-ui-sm text-muted">{value.dimension}</span>
                  <ValueChip value={value.value} color={colorOf(value.dimension, value.value)} />
                </span>
              </Td>
              <Td>
                <span className="font-mono text-ui-sm text-ink">{currentVersionLabel(value)}</span>
              </Td>
              <Td>
                {value.last_deploy ? (
                  <Link
                    to={`${basePath}/deploys/${value.last_deploy.id}`}
                    className="inline-flex items-center gap-2 hover:underline"
                  >
                    <StatusBadge status={value.last_deploy.status} />
                    <span className="font-mono text-ui-sm text-ink">{value.last_deploy.version}</span>
                    <span className="text-ui-sm text-muted">{timeAgo(value.last_deploy.started)}</span>
                  </Link>
                ) : (
                  <span className="text-ui-sm text-muted">—</span>
                )}
              </Td>
              <Td>
                <span className="text-ui-sm text-muted">{timeAgo(value.created_at)}</span>
              </Td>
              {retiredColumn && (
                <Td>
                  <span className="text-ui-sm text-muted">{timeAgo(value.updated_at)}</span>
                </Td>
              )}
              {action && (
                <Td>
                  <span className="flex justify-end">{action(value)}</span>
                </Td>
              )}
            </tr>
          ))}
          {values.length === 0 && (
            <tr>
              <td colSpan={columns} className="px-4 py-6 text-center text-ui text-muted">
                {empty}
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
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
