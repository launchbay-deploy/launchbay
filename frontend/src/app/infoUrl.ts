/**
 * A version's info URL (the Info URL Key, backend/CONTEXT.md) as a link: the
 * address, and a short label for it, its host. Only an absolute http or https
 * address is linked; the backend checks the same, and this checks again so
 * that nothing else ever reaches an href.
 */
export function infoLink(url: string | undefined): { href: string; label: string } | undefined {
  if (!url) return undefined;
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return undefined;
  }
  if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.hostname) return undefined;
  return { href: parsed.href, label: parsed.hostname.replace(/^www\./, '') };
}
