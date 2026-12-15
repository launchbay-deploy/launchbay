import { infoLink } from './infoUrl';

/**
 * A version's info URL as a short link: its host and an external-link glyph,
 * the full address in the title, opening in a new tab. Nothing for a value
 * that is not an http or https address.
 */
export function InfoLink({ url, className = '' }: { url: string | undefined; className?: string }) {
  const link = infoLink(url);
  if (!link) return null;
  return (
    <a
      href={link.href}
      target="_blank"
      rel="noopener noreferrer"
      title={link.href}
      onClick={(e) => e.stopPropagation()}
      className={`inline-flex max-w-full items-center gap-1 text-info hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-accent ${className}`}
    >
      <span className="truncate">{link.label}</span>
      <svg aria-hidden="true" width="11" height="11" viewBox="0 0 12 12" className="flex-none" fill="none" stroke="currentColor" strokeWidth={1.4}>
        <path d="M5 2.5H2.5v7h7V7M7 1.5h3.5V5M10.5 1.5 5.5 6.5" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </a>
  );
}
