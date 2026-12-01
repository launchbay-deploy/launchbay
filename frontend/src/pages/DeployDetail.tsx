import { Fragment, useState, useEffect, useRef } from 'react';
import { useParams, Link } from 'react-router-dom';
import { deploysApi, applicationsApi } from '../api/config';
import type { DeployDetailResponseModel, ApplicationDetailResponseModel } from '../generated/src/models';
import { CancelDeployRequestModelModeEnum, DeployDetailResponseModelStatusEnum } from '../generated/src/models';
import DeployLogViewer from '../components/DeployLogViewer';
import { deployLogSource } from '../app/deployLog';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDateTime } from '../utils/datetime';
import { useOrganization } from '../org/OrganizationContext';
import { viaConnectedApp } from '../app/deployedBy';
import { deployTargetVariables } from '../app/deployTargetVariables';

export default function DeployDetail() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { appGroupId, applicationId, deployId } = useParams<{ appGroupId: string; applicationId: string; deployId: string }>();

  if (!orgId || !appGroupId || !applicationId || !deployId) {
    return <div className="text-center py-8">Invalid parameters</div>;
  }

  const { settings } = useUserSettings();
  const [deploy, setDeploy] = useState<DeployDetailResponseModel | null>(null);
  const [application, setApplication] = useState<ApplicationDetailResponseModel | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [error, setError] = useState<string | null>(null);
  const [cancelling, setCancelling] = useState<boolean>(false);
  const pollingIntervalRef = useRef<NodeJS.Timeout | null>(null);

  const isRunningOrPending = deploy?.status === DeployDetailResponseModelStatusEnum.Running || deploy?.status === DeployDetailResponseModelStatusEnum.Pending;
  const logSource = deploy ? deployLogSource(deploy.status) : null;

  useEffect(() => {
    loadData();
  }, [orgId, appGroupId, applicationId, deployId]);

  // Poll a deploy that is still live, so the page notices it ending even when
  // the websocket does not say so (it only reports success and failure).
  useEffect(() => {
    if (logSource === 'stream') {
      // Poll every 5 seconds (without showing loading spinner)
      pollingIntervalRef.current = setInterval(() => {
        console.log('Polling deploy status...');
        loadData(false);
      }, 5000);
    }

    // Cleanup interval on unmount or when deploy finishes
    return () => {
      if (pollingIntervalRef.current) {
        clearInterval(pollingIntervalRef.current);
        pollingIntervalRef.current = null;
      }
    };
  }, [logSource]);

  const loadData = async (showLoading = true): Promise<void> => {
    try {
      if (showLoading) {
        setLoading(true);
      }
      const [deployData, appData] = await Promise.all([
        deploysApi.getDeploy({ orgId, appGroupId, applicationId, deployId }),
        applicationsApi.getApplication({ orgId, appGroupId, applicationId }),
      ]);
      setDeploy(deployData);
      setApplication(appData);
      setError(null);
    } catch (err: any) {
      setError('Failed to load deploy: ' + err.message);
    } finally {
      if (showLoading) {
        setLoading(false);
      }
    }
  };

  const handleCancelDeploy = async (mode: CancelDeployRequestModelModeEnum): Promise<void> => {
    const modeDescription = mode === CancelDeployRequestModelModeEnum.Soft
      ? 'wait for the current step to complete'
      : 'immediately cancel all jobs';

    if (!confirm(`Are you sure you want to cancel this deploy? This will ${modeDescription}.`)) {
      return;
    }

    try {
      setCancelling(true);
      await deploysApi.cancelDeploy({
        orgId,
        appGroupId,
        applicationId,
        deployId,
        cancelDeployRequestModel: { mode },
      });
      await loadData(false);
    } catch (err: any) {
      alert('Failed to cancel deploy: ' + err.message);
    } finally {
      setCancelling(false);
    }
  };

  if (loading) {
    return <div className="text-center py-8">Loading...</div>;
  }

  if (error) {
    return (
      <div className="text-center py-8">
        <p className="text-err-text">{error}</p>
      </div>
    );
  }

  if (!deploy) {
    return <div className="text-center py-8">Deploy not found</div>;
  }

  const targetVariables = deployTargetVariables(deploy.target_variables);

  return (
    // The log is what the page is for. At desktop widths the page fills the
    // viewport (see Layout), the log takes the main column and is the one
    // thing that scrolls, and the facts about the deploy sit beside it. Below
    // that the facts come first and the log keeps most of a viewport.
    <div data-fill-viewport className="flex flex-col xl:min-h-0 xl:flex-1">
      {/* Breadcrumb */}
      <div className="mb-4 flex-shrink-0">
        <Link
          to={`/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}`}
          className="text-info-text hover:text-info-text text-ui"
        >
          ← Back to Application
        </Link>
      </div>

      {/* Header */}
      <div className="mb-4 flex-shrink-0 flex justify-between items-start">
        <div>
          <h1 className="text-title font-semibold text-ink">Deploy Details</h1>
          <p className="text-dim mt-1 text-ui">
            {application?.name} / {deploy.version}
          </p>
        </div>
        {isRunningOrPending && (
          <div className="flex gap-2">
            <button
              onClick={() => handleCancelDeploy(CancelDeployRequestModelModeEnum.Soft)}
              disabled={cancelling}
              className="px-4 py-2 bg-accent text-accent-ink rounded-md hover:brightness-105 disabled:opacity-50 disabled:cursor-not-allowed text-ui"
              title="Wait for the current step to complete before cancelling"
            >
              {cancelling ? 'Cancelling...' : 'Cancel (Soft)'}
            </button>
            <button
              onClick={() => handleCancelDeploy(CancelDeployRequestModelModeEnum.Hard)}
              disabled={cancelling}
              className="px-4 py-2 bg-err-bg text-err-text border border-err-border rounded-md hover:brightness-95 disabled:opacity-50 disabled:cursor-not-allowed text-ui"
              title="Immediately cancel all queued jobs"
            >
              {cancelling ? 'Cancelling...' : 'Cancel (Hard)'}
            </button>
          </div>
        )}
      </div>

      <div className="grid gap-4 xl:min-h-0 xl:flex-1 xl:grid-cols-[minmax(0,1fr)_22rem] xl:grid-rows-[minmax(0,1fr)]">
      <div className="h-[70vh] xl:h-auto xl:min-h-[50vh]">
        <DeployLogViewer
          key={deployId}
          orgId={orgId}
          appGroupId={appGroupId}
          applicationId={applicationId}
          deployId={deployId}
          source={logSource!}
          onStreamFinished={() => loadData(false)}
        />
      </div>

      {/* Deploy Info. Scrolls on its own only when a deploy has more facts
          than fit beside the log. */}
      <aside className="order-first bg-panel shadow rounded-lg p-5 xl:order-none xl:overflow-y-auto xl:overscroll-contain">
        <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-2 gap-x-6 gap-y-4">
          <div>
            <h3 className="text-ui font-medium text-muted">Status</h3>
            <div className="mt-1">
              <span
                className={`px-3 py-1 text-ui rounded ${
                  deploy.status === DeployDetailResponseModelStatusEnum.Success
                    ? 'bg-ok-bg text-ok-text'
                    : deploy.status === DeployDetailResponseModelStatusEnum.Failure
                    ? 'bg-err-bg text-err-text'
                    : deploy.status === DeployDetailResponseModelStatusEnum.Running
                    ? 'bg-info-bg text-info-text'
                    : deploy.status === DeployDetailResponseModelStatusEnum.Cancelled
                    ? 'bg-chip text-ink'
                    : 'bg-accent-bg text-accent-text'
                }`}
              >
                {deploy.status}
              </span>
            </div>
          </div>

          <div>
            <h3 className="text-ui font-medium text-muted">Version</h3>
            <p className="mt-1 text-ui text-ink">{deploy.version}</p>
          </div>

          <div>
            <h3 className="text-ui font-medium text-muted">Deploy ID</h3>
            <p className="mt-1 text-ink font-mono text-ui-sm break-all">{deploy.id}</p>
          </div>

          <div>
            <h3 className="text-ui font-medium text-muted">Started</h3>
            <p className="mt-1 text-ui text-ink">
              {formatDateTime(deploy.started, settings)}
            </p>
          </div>

          <div>
            <h3 className="text-ui font-medium text-muted">Finished</h3>
            <p className="mt-1 text-ui text-ink">
              {formatDateTime(deploy.finished, settings)}
            </p>
          </div>

          <div>
            <h3 className="text-ui font-medium text-muted">Duration</h3>
            <p className="mt-1 text-ui text-ink">
              {deploy.started && deploy.finished
                ? `${Math.round(
                    (new Date(deploy.finished).getTime() - new Date(deploy.started).getTime()) / 1000
                  )}s`
                : deploy.started
                ? `${Math.round((Date.now() - new Date(deploy.started).getTime()) / 1000)}s (ongoing)`
                : '-'}
            </p>
          </div>

          {deploy.created_by && (
            <div>
              <h3 className="text-ui font-medium text-muted">Deployed By</h3>
              <p className="mt-1 text-ui text-ink">
                {deploy.created_by.name}
                <span className="text-muted ml-1">({deploy.created_by.username})</span>
                {viaConnectedApp(deploy) && (
                  <span className="text-muted ml-1">{viaConnectedApp(deploy)}</span>
                )}
              </p>
            </div>
          )}
        </div>

        {deploy.forced && (
          <div className="mt-6 rounded-panel border border-err-border bg-err-bg p-3">
            <h3 className="text-ui font-semibold text-err-text">Forced deploy</h3>
            <dl className="mt-2 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-ui-sm">
              <dt className="text-muted">Forced by</dt>
              <dd className="text-ink">{deploy.forced.forced_by}</dd>
              <dt className="text-muted">Reason</dt>
              <dd className="text-ink">{deploy.forced.reason}</dd>
              <dt className="text-muted">Deployment rules broken</dt>
              <dd className="text-ink">{deploy.forced.deployment_rules.join(', ')}</dd>
            </dl>
          </div>
        )}

        {/* Targets */}
        {deploy.targets && Object.keys(deploy.targets).length > 0 && (
          <div className="mt-6">
            <h3 className="text-ui font-medium text-muted mb-2">Targets</h3>
            <div className="flex flex-wrap gap-2">
              {Object.entries(deploy.targets).map(([key, value]) => (
                <span key={key} className="px-3 py-1 bg-chip rounded text-ui">
                  <span className="font-medium">{key}:</span> {String(value)}
                </span>
              ))}
            </div>
          </div>
        )}

        {/* Target variable values the deploy was created with. Nothing at all,
            not even the heading, for a deploy without any. */}
        {targetVariables.length > 0 && (
          <div className="mt-6">
            <h3 className="text-ui font-medium text-muted mb-2">Target variables</h3>
            <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 font-mono text-ui-sm">
              {targetVariables.map((variable) => (
                <Fragment key={variable.name}>
                  <dt className="text-muted">{variable.name}</dt>
                  <dd className="text-ink break-all">
                    {variable.kind === 'secret' ? (
                      <span title={`Secret, pinned from the ${variable.scope} scope, stored in ${variable.backend}`}>
                        <span className="text-dim">→ </span>
                        {variable.shown}
                      </span>
                    ) : variable.empty ? (
                      <span className="text-dim italic" title="The value is the empty string">
                        (empty string)
                      </span>
                    ) : (
                      variable.value
                    )}
                  </dd>
                </Fragment>
              ))}
            </dl>
          </div>
        )}

        {/* Secrets the step sequence referenced, and where each resolved from.
            Names and sources only: the value never reaches the browser. */}
        {deploy.secret_references && deploy.secret_references.length > 0 && (
          <div className="mt-6">
            <h3 className="text-ui font-medium text-muted mb-2">Secrets</h3>
            <div className="flex flex-wrap gap-2">
              {deploy.secret_references.map((ref) => (
                <span
                  key={`${ref.name}/${ref.target_variable ?? ''}`}
                  className="px-3 py-1 bg-accent-bg border border-accent-border rounded text-ui"
                  title={`Resolved from the ${ref.scope.replace('_', ' ')} scope, stored in ${ref.backend}${
                    ref.target_variable ? `, for the target variable ${ref.target_variable}` : ''
                  }`}
                >
                  <span className="font-medium">{ref.name}</span>{' '}
                  <span className="text-muted">from {ref.scope.replace('_', ' ')}</span>
                  {ref.target_variable && <span className="text-muted"> via vars.{ref.target_variable}</span>}
                </span>
              ))}
            </div>
          </div>
        )}

        {/* Hook Statuses */}
        {deploy.hookStatuses && Object.keys(deploy.hookStatuses).length > 0 && (
          <div className="mt-6">
            <h3 className="text-ui font-medium text-muted mb-2">Hook Statuses</h3>
            <div className="flex flex-wrap gap-2">
              {['pre', 'execute', 'post', 'onFailure']
                .filter((hook) => deploy.hookStatuses && hook in deploy.hookStatuses)
                .map((hook) => {
                  const status = deploy.hookStatuses![hook];
                  return (
                    <span
                      key={hook}
                      className={`px-3 py-1 rounded text-ui ${
                        status === 'success' || status === 'succeeded'
                          ? 'bg-ok-bg text-ok-text'
                          : status === 'failed'
                          ? 'bg-err-bg text-err-text'
                          : status === 'running'
                          ? 'bg-info-bg text-info-text'
                          : status === 'skipped'
                          ? 'bg-chip text-dim'
                          : 'bg-accent-bg text-accent-text'
                      }`}
                    >
                      <span className="font-medium">{hook}:</span> {String(status)}
                    </span>
                  );
                })}
            </div>
          </div>
        )}

        {/* Every variable the deploy ran with, raw. Collapsed: target
            variables and secrets already have their own sections above. */}
        {deploy.variables && Object.keys(deploy.variables).length > 0 && (
          <details className="mt-6">
            <summary className="text-ui font-medium text-muted cursor-pointer select-none hover:text-ink">
              Raw variables
            </summary>
            <div className="mt-2 bg-panel-2 rounded p-3 font-mono text-ui-sm overflow-x-auto">
              <pre>{JSON.stringify(deploy.variables, null, 2)}</pre>
            </div>
          </details>
        )}
      </aside>
      </div>
    </div>
  );
}
