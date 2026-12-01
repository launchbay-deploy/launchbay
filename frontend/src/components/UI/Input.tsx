import React, { forwardRef } from 'react';

interface InputProps extends React.InputHTMLAttributes<HTMLInputElement> {
    label?: string;
    error?: string;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(
    ({ label, error, className = '', ...props }, ref) => {
        return (
            <div className="w-full">
                {label && (
                    <label className="block text-ui font-medium text-dim mb-1">
                        {label}
                    </label>
                )}
                <input
                    ref={ref}
                    className={`
            block w-full rounded-ui-lg border border-line bg-panel-2 px-3 py-1.5 text-ui text-ink
            focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent
            disabled:bg-canvas disabled:text-faint
            placeholder:text-faint
            ${error ? 'border-err focus:border-err focus:ring-err' : ''}
            ${className}
          `}
                    {...props}
                />
                {error && (
                    <p className="mt-1 text-ui-sm text-err-text">{error}</p>
                )}
            </div>
        );
    }
);

Input.displayName = 'Input';
