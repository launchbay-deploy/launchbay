import type { DimensionConfig, OpenValueListResponseModel } from '../generated/src/models';
import { isLive } from '../components/UI/StatusBadge';
import { dimensionTypeOf } from './dimensionTypes';

/**
 * How the Open Values tab reads an application's open values: values of an
 * open dimension, such as a branch, that something has deployed to. Each is
 * active until retired, and active again once deployed to (see "Open Value"
 * and "Retire (an open value)" in the backend glossary).
 */

/** Whether the dimension group has an open dimension, so the tab has anything to show. */
export function hasOpenDimension(config: DimensionConfig | undefined): boolean {
  if (!config) return false;
  return Object.keys(config.dimensions ?? {}).some((dimension) => dimensionTypeOf(config, dimension) === 'open');
}

/**
 * Active values by dimension and then value, as they are looked up; retired
 * ones most recently retired first, as they are remembered.
 */
export function partitionOpenValues(values: OpenValueListResponseModel[]): {
  active: OpenValueListResponseModel[];
  retired: OpenValueListResponseModel[];
} {
  const active = values
    .filter((v) => v.status === 'active')
    .sort((a, b) => a.dimension.localeCompare(b.dimension) || a.value.localeCompare(b.value));
  const retired = values
    .filter((v) => v.status === 'retired')
    .sort((a, b) => b.updated_at.getTime() - a.updated_at.getTime());
  return { active, retired };
}

/**
 * The version live on the value: one version when every deploy target carrying
 * it agrees, each version in order when they differ, a dash when none.
 */
export function currentVersionLabel(value: OpenValueListResponseModel): string {
  const versions = [...new Set((value.current_versions ?? []).map((cv) => cv.version))];
  if (versions.length === 0) return '—';
  return versions.sort((a, b) => a.localeCompare(b, undefined, { numeric: true })).join(', ');
}

/**
 * Why the value cannot be retired, or undefined when it can. Only the last
 * deploy is known here, so the API has the final word: a deploy to another
 * target carrying the value can still refuse it.
 */
export function retireBlocker(value: OpenValueListResponseModel): string | undefined {
  if (value.status === 'retired') return 'Already retired.';
  const status = value.last_deploy?.status;
  if (status && isLive(status)) {
    return `A deploy to it is ${status}; it can be retired once that finishes.`;
  }
  return undefined;
}
