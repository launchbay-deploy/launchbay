import { responseStatus } from './responseStatus';

/**
 * Whether a delete sent with the etag a list showed was refused because the
 * thing changed after the list loaded. When it was, the person is told and
 * the list reloaded; any other failure is left to the caller.
 */
export function refusedAsChanged(err: unknown, name: string, reload: () => void): boolean {
  if (responseStatus(err) !== 412) return false;
  alert(`${name} was changed by someone else after this list loaded, so it was not deleted. The list now shows it as it is.`);
  reload();
  return true;
}
