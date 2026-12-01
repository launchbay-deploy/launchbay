import React from 'react';

type ButtonVariant = 'primary' | 'secondary' | 'danger' | 'ghost';
type ButtonSize = 'sm' | 'md' | 'lg';

interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
    variant?: ButtonVariant;
    size?: ButtonSize;
    isLoading?: boolean;
}

const baseStyles = 'inline-flex items-center justify-center gap-1.5 font-medium transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent disabled:opacity-50 disabled:cursor-not-allowed rounded-ui-lg';

const variants: Record<ButtonVariant, string> = {
    primary: 'bg-accent text-accent-ink font-semibold hover:brightness-105',
    secondary: 'bg-panel-2 text-dim border border-line hover:bg-hover hover:text-ink',
    danger: 'bg-err-bg text-err-text border border-err-border hover:brightness-95',
    ghost: 'text-dim hover:bg-hover hover:text-ink',
};

const sizes: Record<ButtonSize, string> = {
    sm: 'h-6 px-2 text-ui-sm',
    md: 'h-[30px] px-3 text-ui',
    lg: 'h-9 px-4 text-ui-lg',
};

/**
 * The classes that make something look like a Button, for a link that
 * navigates and should stay a link (middle-click, copy link).
 */
export function buttonClassName(variant: ButtonVariant = 'primary', size: ButtonSize = 'md', className = ''): string {
    return `${baseStyles} ${variants[variant]} ${sizes[size]} ${className}`;
}

export const Button: React.FC<ButtonProps> = ({
    children,
    variant = 'primary',
    size = 'md',
    isLoading = false,
    className = '',
    disabled,
    ...props
}) => {
    return (
        <button
            className={buttonClassName(variant, size, className)}
            disabled={disabled || isLoading}
            {...props}
        >
            {isLoading && (
                <svg className="animate-spin -ml-0.5 h-3.5 w-3.5 text-current" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24">
                    <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4"></circle>
                    <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
                </svg>
            )}
            {children}
        </button>
    );
};
