import { useEffect } from 'react';

const QUESTION = 'You have unsaved changes. Leave without saving them?';

interface Link {
  href: string;
  target?: string;
  download?: boolean;
}

interface Click {
  button: number;
  metaKey: boolean;
  ctrlKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
}

/**
 * Whether following a link with this click replaces the current page with
 * another page of the app. A click that opens a new tab or window, or a
 * download, leaves this page where it is; a link to another site unloads it,
 * which the browser's own warning covers.
 */
export function leavesPage(link: Link, currentHref: string, click: Click): boolean {
  if (click.button !== 0 || click.metaKey || click.ctrlKey || click.shiftKey || click.altKey) return false;
  if ((link.target && link.target !== '_self') || link.download) return false;
  const to = new URL(link.href, currentHref);
  const here = new URL(currentHref);
  return to.origin === here.origin && (to.pathname !== here.pathname || to.search !== here.search);
}

/**
 * Asks before unsaved changes are lost, while `dirty` is true: the browser
 * asks when the page is closed or reloaded, and this asks when a link in the
 * app is followed.
 *
 * The app's router is not a data router, so react-router's useBlocker is not
 * available; links are caught instead, before the router sees the click. The
 * back button is not caught.
 */
export function useUnsavedChangesGuard(dirty: boolean): void {
  useEffect(() => {
    if (!dirty) return;

    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      // Older browsers need this set to show their prompt.
      event.returnValue = '';
    };

    // In the capture phase on the document, so it runs before React's own
    // listener on the root and can stop the router from navigating.
    const onClick = (event: MouseEvent) => {
      const anchor = (event.target as Element | null)?.closest?.('a[href]') as HTMLAnchorElement | null;
      if (!anchor) return;
      const link = { href: anchor.href, target: anchor.target, download: anchor.hasAttribute('download') };
      if (!leavesPage(link, window.location.href, event)) return;
      if (window.confirm(QUESTION)) return;
      event.preventDefault();
      event.stopPropagation();
    };

    window.addEventListener('beforeunload', onBeforeUnload);
    document.addEventListener('click', onClick, true);
    return () => {
      window.removeEventListener('beforeunload', onBeforeUnload);
      document.removeEventListener('click', onClick, true);
    };
  }, [dirty]);
}
