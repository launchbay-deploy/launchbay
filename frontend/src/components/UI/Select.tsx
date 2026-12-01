import React, { forwardRef } from 'react';

interface SelectProps extends React.SelectHTMLAttributes<HTMLSelectElement> {
  label?: string;
  error?: string;
}

export const Select = forwardRef<HTMLSelectElement, SelectProps>(
  ({ label, error, className = '', children, ...props }, ref) => {
    return (
      <div className="w-full">
        {label && (
          <label className="block text-ui font-medium text-dim mb-1">
            {label}
          </label>
        )}
        <select
          ref={ref}
          className={`
            block w-full rounded-ui-lg border border-line bg-panel-2 px-3 py-1.5 text-ui text-ink
            focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent
            disabled:bg-canvas disabled:text-faint
            ${error ? 'border-err focus:border-err focus:ring-err' : ''}
            ${className}
          `}
          {...props}
        >
          {children}
        </select>
        {error && (
          <p className="mt-1 text-ui-sm text-err-text">{error}</p>
        )}
      </div>
    );
  }
);

Select.displayName = 'Select';
