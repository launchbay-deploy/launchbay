import { ShieldAlert } from 'lucide-react';
import type { DeployListResponseModel } from '../generated/src/models';
import { Tag } from '../components/UI/Tag';
import { forcedMarker } from './forcedDeploys';

/**
 * The marker a forced deploy carries wherever deploys are listed; nothing for
 * any other deploy. Hovering it says who forced it, past which deployment
 * rules, and why.
 */
export function ForcedTag({ deploy }: { deploy: Pick<DeployListResponseModel, 'forced'> }) {
  const marker = forcedMarker(deploy);
  if (!marker) return null;
  return (
    <span title={marker.title} aria-label={marker.title} className="inline-flex">
      <Tag color="text-err-text">
        <ShieldAlert size={10} className="mr-0.5 inline" />
        {marker.label}
      </Tag>
    </span>
  );
}
