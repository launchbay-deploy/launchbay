import React from 'react';

interface FormFieldProps {
  label: string;
  hint?: string;
  children: React.ReactNode;
  className?: string;
}

export const FormField: React.FC<FormFieldProps> = ({ label, hint, children, className = '' }) => {
  return (
    <div className={className}>
      <div className="flex items-baseline justify-between mb-1">
        <label className="block text-ui-sm font-medium text-muted">{label}</label>
        {hint && <span className="text-ui-sm text-faint italic">{hint}</span>}
      </div>
      {children}
    </div>
  );
};
