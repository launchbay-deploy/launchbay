/**
 * Application settings that name a version metadata key: the Shading Key, by
 * which the release tree shades versions, and the Linkage Key, by which it
 * links versions that are the same build. Each must be one of the keys the
 * application's version metadata requirements declare, optional ones
 * included; '' turns it off.
 */

import type { VersionRequirements } from '../generated/src/models';

/** The keys such a setting can be set to, in declared order. */
export function metadataKeyOptions(requirements: VersionRequirements | undefined): string[] {
  const keys = (requirements?.version_metadata_requirements ?? []).map((r) => r.key).filter((key) => key.trim() !== '');
  return [...new Set(keys)];
}

/**
 * Such a setting once the version requirements change: kept while they still
 * declare its key, otherwise off. The backend refuses requirements that drop
 * the key unless the same save changes the setting, so the form changes both
 * together.
 */
export function keepMetadataKey(key: string, requirements: VersionRequirements | undefined): string {
  return metadataKeyOptions(requirements).includes(key) ? key : '';
}
