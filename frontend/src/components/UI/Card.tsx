import React from 'react';

interface CardProps {
    children: React.ReactNode;
    className?: string;
    noPadding?: boolean;
}

export const Card: React.FC<CardProps> = ({ children, className = '', noPadding = false }) => {
    return (
        <div className={`bg-panel rounded-panel border border-line overflow-hidden ${className}`}>
            <div className={noPadding ? '' : 'p-5'}>
                {children}
            </div>
        </div>
    );
};
