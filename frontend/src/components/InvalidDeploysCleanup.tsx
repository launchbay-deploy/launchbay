import { useEffect, useState } from 'react';
import { applicationsApi } from '../api/config';
import { responseDetail } from '../api/responseStatus';
import type { InvalidDeploysResponseModel } from '../generated/src/models';
import { hasInvalidDeploys, invalidDeploysHeadline } from '../app/invalidDeploys';
import { formatTarget, plural } from '../app/reassignPreview';
import { Button } from './UI/Button';
import { Modal } from './UI/Modal';

interface Props {
  orgId: string;
  appGroupId: string;
  applicationId: string;
  /** Called after deploys were deleted, since live versions may have gone with them. */
  onDeleted: () => void;
}

/**
 * Deleting an application's deploys to invalid combinations: targets its
 * dimension group no longer permits, which nothing can deploy to or supersede
 * again. Renders nothing while there are none. The one control in the
 * application that destroys deploy history, so it confirms first. See Invalid
 * Combination in backend/CONTEXT.md.
 */
export default function InvalidDeploysCleanup({ orgId, appGroupId, applicationId, onDeleted }: Props) {
  const [result, setResult] = useState<InvalidDeploysResponseModel | null>(null);
  const [open, setOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [error, setError] = useState<string>('');

  const load = async () => {
    try {
      setResult(await applicationsApi.getInvalidDeploys({ orgId, appGroupId, applicationId }));
    } catch (err) {
      setError(await responseDetail(err));
    }
  };

  useEffect(() => {
    void load();
  }, [orgId, appGroupId, applicationId]);

  const close = () => {
    if (deleting) return;
    setOpen(false);
    setError('');
  };

  const confirm = async () => {
    setDeleting(true);
    setError('');
    try {
      await applicationsApi.deleteInvalidDeploys({ orgId, appGroupId, applicationId });
      setOpen(false);
      onDeleted();
    } catch (err) {
      setError(await responseDetail(err));
    } finally {
      setDeleting(false);
      // Whether or not it went through, show what is invalid now.
      await load();
    }
  };

  if (!result || !hasInvalidDeploys(result)) {
    return null;
  }

  const count = result.invalid_deploy_count;

  return (
    <div className="mb-8 max-w-xl">
      <h2 className="text-ui-lg font-semibold text-ink mb-1">Deploys to invalid targets</h2>
      <p className="text-ui text-ink mb-1">{invalidDeploysHeadline(result)}</p>
      <TargetList targets={result.invalid_combinations} className="mb-2" />
      <p className="text-ui text-muted mb-3">
        Nothing can deploy to those targets again or supersede what is there. Deleting them removes the deploys with
        their steps, satellite jobs, logs and any live version on those targets. Versions are kept.
      </p>
      {error && !open && <p className="text-ui text-err-text mb-2">{error}</p>}
      <Button variant="danger" onClick={() => setOpen(true)}>
        Delete {plural(count, 'deploy')}…
      </Button>

      <Modal
        open={open}
        onClose={close}
        title="Delete deploys to invalid targets"
        width="max-w-[560px]"
        footer={
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={close} disabled={deleting}>
              Cancel
            </Button>
            <Button variant="danger" onClick={confirm} disabled={deleting} isLoading={deleting}>
              Delete permanently
            </Button>
          </div>
        }
      >
        <div className="px-5 py-4 text-ui text-ink space-y-3">
          <p>
            This permanently deletes {plural(count, 'deploy')} to{' '}
            {result.invalid_combinations.length === 1 ? 'this target' : 'these targets'}, with their steps, satellite jobs,
            logs and any live version recorded on them:
          </p>
          <TargetList targets={result.invalid_combinations} />
          <p className="font-medium text-err-text">This cannot be undone.</p>
          {error && <p className="text-err-text">{error}</p>}
        </div>
      </Modal>
    </div>
  );
}

function TargetList({ targets, className = '' }: { targets: Record<string, string>[]; className?: string }) {
  return (
    <ul className={`font-mono text-ui-sm text-dim space-y-0.5 ${className}`}>
      {targets.map((t) => (
        <li key={formatTarget(t)}>{formatTarget(t)}</li>
      ))}
    </ul>
  );
}
