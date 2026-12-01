import { ListOrdered } from 'lucide-react';
import type { DeployListResponseModel } from '../generated/src/models';
import { Tag } from '../components/UI/Tag';

/**
 * The marker a deploy made by a rollout carries wherever deploys are listed;
 * nothing for a deploy made on its own.
 */
export function RolloutTag({ deploy }: { deploy: Pick<DeployListResponseModel, 'rollout'> }) {
  if (!deploy.rollout) return null;
  const title = 'Made by a rollout: one version taken to several deploy targets';
  return (
    <span title={title} aria-label={title} className="inline-flex">
      <Tag color="text-info-text">
        <ListOrdered size={10} className="mr-0.5 inline" />
        rollout
      </Tag>
    </span>
  );
}
