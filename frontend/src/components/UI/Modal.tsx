import { useEffect, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { useScrollLock } from '../../hooks/useScrollLock';

/**
 * A dialog over a dimmed page.
 *
 * Over rather than instead of: the design puts the new-deploy form on top of
 * the application it deploys, because what is already live is the thing you
 * check the selection against. Navigating away to a form and back loses that.
 *
 * Escape and the page behind both close it, which is the behaviour anyone
 * expects of a dialog and cheaper to honour than to explain.
 */

/** What counts as a stop on the way round the dialog. */
const FOCUSABLE =
  'a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"])';

interface ModalProps {
  open: boolean;
  onClose: () => void;
  /** Shown in the header, and read out as the dialog's name. */
  title: string;
  /** A quieter second line under the title, naming what is being acted on. */
  subtitle?: ReactNode;
  children: ReactNode;
  /** Pinned below the body, out of the scroll. */
  footer?: ReactNode;
  /** Tailwind max-width for the panel. The design draws 1040px. */
  width?: string;
}

export function Modal({
  open,
  onClose,
  title,
  subtitle,
  children,
  footer,
  width = 'max-w-[1040px]',
}: ModalProps) {
  const panel = useRef<HTMLDivElement>(null);

  // The page behind stops scrolling under the dialog.
  useScrollLock(open);

  // Escape closes.
  useEffect(() => {
    if (!open) return;

    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
        return;
      }

      // Tab stays inside. The page behind is still there and still focusable,
      // and tabbing off the last button into it leaves someone on a keyboard
      // with no way back to the dialog they are in the middle of.
      if (e.key !== 'Tab' || !panel.current) return;
      const focusable = [...panel.current.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(
        (element) => !element.hasAttribute('disabled') && element.tabIndex !== -1,
      );
      if (focusable.length === 0) return;

      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const active = document.activeElement;

      if (e.shiftKey && (active === first || active === panel.current)) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && active === last) {
        e.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  // Move the keyboard into the dialog, so that tabbing continues from here and
  // not from wherever on the page behind the focus happened to be.
  useEffect(() => {
    if (!open) return;
    const previous = document.activeElement as HTMLElement | null;
    panel.current?.focus();
    return () => previous?.focus?.();
  }, [open]);

  if (!open) return null;

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-scrim p-4 sm:p-8"
      // Only a click that both starts and ends on the backdrop closes: a drag
      // that began on a grid row and ended outside it is a selection gesture,
      // not a decision to throw the selection away.
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        tabIndex={-1}
        className={`my-auto flex max-h-full w-full flex-col overflow-hidden rounded-modal border border-line bg-panel shadow-modal outline-none ${width}`}
      >
        <header className="flex h-14 shrink-0 items-center gap-2.5 border-b border-line px-5">
          <div className="flex flex-col gap-[3px]">
            <h2 className="text-ui-lg font-semibold tracking-[-0.2px] text-ink">{title}</h2>
            {subtitle && <p className="font-mono text-ui-sm text-muted">{subtitle}</p>}
          </div>
          <span className="flex-1" />
          <span className="font-mono text-ui-xs text-faint-2">esc</span>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="flex h-[26px] w-[26px] items-center justify-center rounded-ui-lg border border-line bg-panel-2 text-dim hover:text-ink"
          >
            <X size={13} />
          </button>
        </header>

        <div className="min-h-0 flex-1 overflow-y-auto">{children}</div>

        {footer && (
          <div className="shrink-0 border-t border-line bg-head px-5 py-3">{footer}</div>
        )}
      </div>
    </div>,
    document.body,
  );
}
