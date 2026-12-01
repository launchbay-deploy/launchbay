import React from 'react';

interface ItemCardProps {
  children: React.ReactNode;
  className?: string;
}

export const ItemCard: React.FC<ItemCardProps> = ({ children, className = '' }) => {
  return (
    <div className={`p-4 border border-line rounded-lg bg-panel-2 ${className}`}>
      {children}
    </div>
  );
};
