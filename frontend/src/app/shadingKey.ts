/**
 * The Shading Key setting: the version metadata key the release tree shades
 * versions by. It must be one of the keys the application's version metadata
 * requirements declare, optional ones included; '' is no shading.
 */

import type { VersionRequirements } from '../generated/src/models';

/** The keys the Shading Key can be set to, in declared order. */
export function shadingKeyOptions(requirements: VersionRequirements | undefined): string[] {
  const keys = (requirements?.version_metadata_requirements ?? []).map((r) => r.key).filter((key) => key.trim() !== '');
  return [...new Set(keys)];
}

/**
 * The shading key once the version requirements change: kept while they
 * still declare it, otherwise no shading. The backend refuses requirements
 * that drop the shading key unless the same save changes it, so the form
 * changes both together.
 */
export function keepShadingKey(shadingKey: string, requirements: VersionRequirements | undefined): string {
  return shadingKeyOptions(requirements).includes(shadingKey) ? shadingKey : '';
}
