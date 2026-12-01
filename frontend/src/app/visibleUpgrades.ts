/**
 * Which Available Upgrades a list shows before it is asked for the rest.
 *
 * The newest `limit` versions, plus any version live on some target however
 * far down it sits: a version already running on staging is the one most
 * likely to be rolled forward, and newer releases nobody has deployed should
 * not push it out of view. Order is kept, so the list may skip versions.
 *
 * Hiding older versions never hides a target, since a target that an older
 * version is an upgrade for has every newer version as an upgrade too.
 */
export function visibleUpgrades<T extends { versionId: string }>(
  upgrades: T[],
  live: Set<string>,
  limit: number,
): { shown: T[]; hidden: number } {
  const shown = upgrades.filter((upgrade, index) => index < limit || live.has(upgrade.versionId));
  return { shown, hidden: upgrades.length - shown.length };
}
