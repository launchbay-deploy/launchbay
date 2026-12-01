import React from 'react';

interface FormSectionProps {
  label: string;
  description?: string;
  action?: React.ReactNode;
  children: React.ReactNode;
}

export const FormSection: React.FC<FormSectionProps> = ({
  label,
  description,
  action,
  children,
}) => {
  return (
    <div>
      <div className="flex items-center justify-between mb-2">
        <label className="block text-ui font-medium text-dim">{label}</label>
        {action}
      </div>
      {description && (
        <p className="text-ui text-muted mb-3">{description}</p>
      )}
      {children}
    </div>
  );
};
