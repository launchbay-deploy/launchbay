import type { DeployDetailResponseModelStatusEnum, DeployLogLineResponseModel } from '../generated/src/models';
import { isLive } from '../components/UI/StatusBadge';

/**
 * Where a deploy's log comes from on its detail page: the websocket for a
 * Live Deploy, which can still write to it, or one REST read of the whole log
 * for a deploy that has finished.
 */
export type DeployLogSource = 'stream' | 'fetch';

export function deployLogSource(status: DeployDetailResponseModelStatusEnum): DeployLogSource {
  return isLive(status) ? 'stream' : 'fetch';
}

/**
 * A log read over REST as the text the websocket would have streamed for it,
 * "[timestamp] line" per line, so a log looks the same however it arrived.
 */
export function deployLogText(lines: DeployLogLineResponseModel[] | null): string {
  return (lines ?? [])
    .map(({ timestamp, line }) => `[${timestamp.toISOString().replace(/\.\d{3}Z$/, 'Z')}] ${line}\n`)
    .join('');
}
