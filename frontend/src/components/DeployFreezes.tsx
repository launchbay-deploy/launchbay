import { useEffect, useState } from 'react';
import { deployFreezesApi } from '../api/config';
import { responseDetail } from '../api/responseStatus';
import type { DeployFreezeListResponseModel, DimensionConfig } from '../generated/src/models';
import type { Match } from '../app/deploymentRules';
import DimensionMatchPicker from './DimensionMatchPicker';
import { Button } from './UI/Button';
import { Input } from './UI/Input';
import { ValueChip } from './UI/ValueChip';

interface Props {
  orgId: string;
  appGroupId: string;
  applicationId: string;
  /** The application's dimension group, picked from. Undefined while it loads. */
  dimensionGroupConfig?: DimensionConfig;
  /** Called after a freeze was created or lifted, since the application's pages show them. */
  onChanged: () => void;
}

/**
 * An application's deploy freezes: listed, created and lifted. Each takes
 * effect straight away, apart from the settings form's Save, because a freeze
 * is a thing of its own with its own author and time. See "Deploy Freeze" in
 * backend/CONTEXT.md.
 */
export default function DeployFreezes({ orgId, appGroupId, applicationId, dimensionGroupConfig, onChanged }: Props) {
  const [freezes, setFreezes] = useState<DeployFreezeListResponseModel[]>();
  const [adding, setAdding] = useState(false);
  const [match, setMatch] = useState<Match>({});
  const [reason, setReason] = useState('');
  /** What is being sent: a new freeze, or the lifting of the one with this ID. */
  const [pending, setPending] = useState<string>();
  const [error, setError] = useState('');

  const load = async () => {
    try {
      setFreezes(await deployFreezesApi.listDeployFreezes({ orgId, appGroupId, applicationId }));
    } catch (err) {
      setError(await responseDetail(err));
    }
  };

  useEffect(() => {
    void load();
  }, [orgId, appGroupId, applicationId]);

  const send = async (what: string, request: () => Promise<unknown>): Promise<boolean> => {
    setPending(what);
    setError('');
    try {
      await request();
      onChanged();
      return true;
    } catch (err) {
      setError(await responseDetail(err));
      return false;
    } finally {
      setPending(undefined);
      // Whether or not it went through, show what is frozen now.
      await load();
    }
  };

  const closeForm = () => {
    setAdding(false);
    setMatch({});
    setReason('');
    setError('');
  };

  const create = async () => {
    const created = await send('new', () =>
      deployFreezesApi.createDeployFreeze({
        orgId,
        appGroupId,
        applicationId,
        createDeployFreezeRequestModel: { dimensions: match, reason: reason.trim() },
      }),
    );
    if (created) closeForm();
  };

  const lift = (freeze: DeployFreezeListResponseModel) =>
    send(freeze.id, () =>
      deployFreezesApi.liftDeployFreeze({ orgId, appGroupId, applicationId, deployFreezeId: freeze.id }),
    );

  const unfinished = Object.values(match).some((values) => (values ?? []).length === 0);

  return (
    <div className="mb-8 max-w-xl">
      <h2 className="text-ui-lg font-semibold text-ink mb-1">Deploy Freezes</h2>
      <p className="text-ui text-muted mb-3">
        A freeze stops every deploy to the deploy targets it covers, forced ones included, until someone lifts it.
        Deploys already started run to their end. Freezing and lifting take effect straight away, without Save Changes.
      </p>

      {freezes && freezes.length > 0 && (
        <ul className="mb-3 divide-y divide-line-soft rounded-panel border border-line bg-panel">
          {freezes.map((freeze) => (
            <li key={freeze.id} className="flex items-start gap-3 px-3 py-2.5">
              <div className="min-w-0 flex-1 space-y-1">
                <Covered freeze={freeze} config={dimensionGroupConfig} />
                <p className="break-words text-ui text-ink">{freeze.reason}</p>
                <p className="text-ui-sm text-muted">
                  {freeze.created_by}, {freeze.created_at.toLocaleString()}
                </p>
              </div>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => void lift(freeze)}
                disabled={pending !== undefined}
                isLoading={pending === freeze.id}
                aria-label={`Lift freeze: ${freeze.reason}`}
              >
                Lift
              </Button>
            </li>
          ))}
        </ul>
      )}
      {freezes?.length === 0 && !adding && <p className="mb-3 text-ui text-muted">Nothing is frozen.</p>}

      {error && (
        <p role="alert" className="mb-3 text-ui text-err-text">
          {error}
        </p>
      )}

      {adding ? (
        <div className="space-y-4 rounded-panel border border-line bg-panel p-3">
          <div>
            <p className="mb-1 text-ui-sm font-medium text-muted">Deploy targets to freeze</p>
            <p className="mb-2 text-ui-sm text-faint">
              {Object.keys(match).length === 0
                ? 'With no dimension picked, every deploy target of the application is frozen.'
                : "Values within a dimension are OR'd, dimensions are AND'd."}
            </p>
            <DimensionMatchPicker
              match={match}
              onEdit={setMatch}
              dimensionGroupConfig={dimensionGroupConfig}
              owner="the freeze"
            />
          </div>
          <Input
            label="Reason"
            value={reason}
            maxLength={500}
            placeholder="No prod deploys over Christmas"
            onChange={(e) => setReason(e.target.value)}
            required
          />
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={closeForm} disabled={pending !== undefined}>
              Cancel
            </Button>
            <Button
              onClick={() => void create()}
              disabled={reason.trim() === '' || unfinished || !dimensionGroupConfig || pending !== undefined}
              isLoading={pending === 'new'}
            >
              {Object.keys(match).length === 0 ? 'Freeze every target' : 'Freeze'}
            </Button>
          </div>
        </div>
      ) : (
        <Button variant="secondary" onClick={() => setAdding(true)}>
          Add freeze
        </Button>
      )}
    </div>
  );
}

/** What a freeze covers: each dimension it names with its values, or everything. */
function Covered({ freeze, config }: { freeze: DeployFreezeListResponseModel; config?: DimensionConfig }) {
  const named = Object.entries(freeze.dimensions).sort(([a], [b]) => a.localeCompare(b));
  if (named.length === 0) return <p className="text-ui font-medium text-ink">Every deploy target</p>;
  return (
    <p className="flex flex-wrap items-center gap-x-3 gap-y-1">
      {named.map(([dimension, values]) => (
        <span key={dimension} className="flex flex-wrap items-center gap-1">
          <span className="text-ui-sm text-muted">{dimension}</span>
          {(values ?? []).map((value) => (
            <ValueChip key={value} value={value} color={config?.value_colors?.[dimension]?.[value]} />
          ))}
        </span>
      ))}
    </p>
  );
}
