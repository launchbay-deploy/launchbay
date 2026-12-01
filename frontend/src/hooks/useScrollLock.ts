import { useEffect } from 'react';

/**
 * Stops the page scrolling while `active`, for anything drawn over it.
 *
 * The document is what scrolls a page (adr/frontend-shell/scrolling.md), so an
 * overlay that does not lock it lets the page move underneath. Locks nest:
 * each one restores what it found, and effects unwind innermost first.
 */
export function useScrollLock(active: boolean) {
  useEffect(() => {
    if (!active) return;
    const overflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = overflow;
    };
  }, [active]);
}
