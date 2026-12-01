import { useEffect, useRef, useState } from 'react';
import { Button } from './Button';

interface CopyButtonProps {
    /** What lands on the clipboard. */
    value: string;
    /** The button's label. It does not change, so it stays addressable. */
    label?: string;
    size?: 'sm' | 'md' | 'lg';
    className?: string;
}

/**
 * Copies one string, and says what happened without a dialog.
 *
 * The clipboard is not always available: `navigator.clipboard` is undefined
 * outside a secure context and rejects when permission is refused. That is why
 * the outcome is reported here rather than raised, and why whatever this sits
 * beside should stay selectable, so a reader can always fall back to doing it
 * by hand.
 *
 * The outcome sits beside the button rather than replacing its label. A button
 * whose name changes is one that cannot be asked for by name, which matters to
 * anyone driving the page by voice.
 */
export function CopyButton({ value, label = 'Copy', size = 'sm', className = '' }: CopyButtonProps) {
    const [outcome, setOutcome] = useState<'' | 'Copied' | 'Copy failed'>('');
    const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
    const mounted = useRef(true);

    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
            if (timer.current) clearTimeout(timer.current);
        };
    }, []);

    // A message about the old value would be a lie about the new one.
    useEffect(() => setOutcome(''), [value]);

    const announce = (next: 'Copied' | 'Copy failed') => {
        if (!mounted.current) return;
        setOutcome(next);
        if (timer.current) clearTimeout(timer.current);
        timer.current = setTimeout(() => {
            if (mounted.current) setOutcome('');
        }, 2000);
    };

    const copy = async () => {
        try {
            if (!navigator.clipboard) throw new Error('no clipboard in this context');
            await navigator.clipboard.writeText(value);
            announce('Copied');
        } catch {
            announce('Copy failed');
        }
    };

    // The outcome sits before the button, not after it. After, it has nowhere
    // to go: these controls are usually flush against the right edge of a card,
    // and the message would be pushed outside it.
    return (
        <span className={`inline-flex items-center gap-2 ${className}`}>
            <span
                role="status"
                className={`whitespace-nowrap text-ui-sm ${outcome === 'Copy failed' ? 'text-err-text' : 'text-ok-text'}`}
            >
                {outcome}
            </span>
            <Button type="button" variant="secondary" size={size} onClick={() => void copy()}>
                {label}
            </Button>
        </span>
    );
}
